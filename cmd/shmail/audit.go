package main

import (
	"errors"
	"fmt"
	"io"
	"time"

	sshserver "github.com/sectersion/shmail/internal/ssh"
	"github.com/sectersion/shmail/internal/tui"
)

// OwnerAudit builds the owner-only read-only operational snapshot: global send
// budget, live SSH sessions, suspicious auth incidents, and recent account
// events across all accounts.
func (b inboxBackend) OwnerAudit() (tui.AuditInfo, error) {
	if !b.user.IsOwner {
		return tui.AuditInfo{}, tui.ErrOwnerOnly
	}
	now := time.Now()
	usage, err := b.st.SendUsage(b.user.ID, now)
	if err != nil {
		return tui.AuditInfo{}, errors.New("couldn't load the audit console — try again")
	}
	limit := b.limits.GlobalDay
	if limit <= 0 {
		limit = b.cfg.DailySendBudget
	}
	info := tui.AuditInfo{GlobalSends: usage.GlobalDay, GlobalLimit: limit}
	events, err := b.st.ListRecentAccountEvents(50)
	if err != nil {
		return tui.AuditInfo{}, errors.New("couldn't load the audit console — try again")
	}
	for _, ev := range events {
		info.RecentEvents = append(info.RecentEvents, tui.AuditEvent{
			Username: ev.Username,
			Kind:     ev.Kind,
			Detail:   ev.Detail,
			Actor:    ev.Actor,
			At:       ev.CreatedAt,
		})
	}
	if b.presence != nil {
		for _, s := range b.presence.List() {
			info.ActiveSessions = append(info.ActiveSessions, tui.AuditSession{
				Username:    s.Username,
				Remote:      s.RemoteAddr,
				Fingerprint: s.Fingerprint,
				Channel:     s.ChatChannel,
				Away:        s.Away,
				ConnectedAt: s.ConnectedAt,
				Idle:        s.Idle,
				IdleFor:     s.IdleFor,
				Current:     s.ID == b.sessionID,
			})
		}
	}
	for _, inc := range sshserver.RecentAuthIncidents(20) {
		info.AuthIncidents = append(info.AuthIncidents, tui.AuditIncident{
			Remote:      inc.Remote,
			User:        inc.User,
			Fingerprint: inc.Fingerprint,
			Reason:      inc.Reason,
			At:          inc.At,
			Blocked:     inc.Blocked,
		})
	}
	return info, nil
}

type jsonAuditSession struct {
	Username    string `json:"username"`
	Remote      string `json:"remote"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Channel     string `json:"channel,omitempty"`
	Away        string `json:"away,omitempty"`
	ConnectedAt string `json:"connected_at"`
	Idle        bool   `json:"idle"`
	Current     bool   `json:"current"`
}

type jsonAuditIncident struct {
	Remote      string `json:"remote"`
	User        string `json:"user,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Reason      string `json:"reason"`
	At          string `json:"at"`
	Blocked     bool   `json:"blocked"`
}

type jsonAuditEvent struct {
	Username string `json:"username"`
	Kind     string `json:"kind"`
	Detail   string `json:"detail"`
	Actor    string `json:"actor,omitempty"`
	At       string `json:"at"`
}

func runAuditCommand(w io.Writer, b inboxBackend, args []string) error {
	jsonOut, _ := takeJSONFlag(args)
	info, err := b.OwnerAudit()
	if err != nil {
		if errors.Is(err, tui.ErrOwnerOnly) {
			return errors.New("owner only")
		}
		return fmt.Errorf("audit: %w", err)
	}
	loc := userLocation(b.st, b.user.ID)
	if jsonOut {
		sessions := make([]jsonAuditSession, 0, len(info.ActiveSessions))
		for _, s := range info.ActiveSessions {
			sessions = append(sessions, jsonAuditSession{
				Username: s.Username, Remote: s.Remote, Fingerprint: s.Fingerprint,
				Channel: s.Channel, Away: s.Away, ConnectedAt: s.ConnectedAt.UTC().Format(time.RFC3339),
				Idle: s.Idle, Current: s.Current,
			})
		}
		incidents := make([]jsonAuditIncident, 0, len(info.AuthIncidents))
		for _, inc := range info.AuthIncidents {
			incidents = append(incidents, jsonAuditIncident{
				Remote: inc.Remote, User: inc.User, Fingerprint: inc.Fingerprint,
				Reason: inc.Reason, At: inc.At.UTC().Format(time.RFC3339), Blocked: inc.Blocked,
			})
		}
		events := make([]jsonAuditEvent, 0, len(info.RecentEvents))
		for _, ev := range info.RecentEvents {
			events = append(events, jsonAuditEvent{
				Username: ev.Username, Kind: ev.Kind, Detail: ev.Detail,
				Actor: ev.Actor, At: ev.At.UTC().Format(time.RFC3339),
			})
		}
		return writeJSON(w, struct {
			GlobalSends    int                 `json:"global_sends_today"`
			GlobalLimit    int                 `json:"global_limit"`
			ActiveSessions []jsonAuditSession  `json:"active_sessions"`
			AuthIncidents  []jsonAuditIncident `json:"auth_incidents"`
			RecentEvents   []jsonAuditEvent    `json:"recent_events"`
		}{info.GlobalSends, info.GlobalLimit, sessions, incidents, events})
	}
	if _, err := fmt.Fprintf(w, "global sends today: %d/%d\n", info.GlobalSends, info.GlobalLimit); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "active sessions: %d\n", len(info.ActiveSessions)); err != nil {
		return err
	}
	for _, s := range info.ActiveSessions {
		state := "active"
		if s.Idle {
			state = "idle"
		}
		line := fmt.Sprintf("  %s %s %s connected %s", s.Username, s.Remote, state, s.ConnectedAt.In(loc).Format("2006-01-02 15:04"))
		if s.Channel != "" {
			line += " " + s.Channel
		}
		if s.Away != "" {
			line += " away: " + s.Away
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(w, "suspicious auth: %d\n", len(info.AuthIncidents)); err != nil {
		return err
	}
	for _, inc := range info.AuthIncidents {
		line := fmt.Sprintf("  %s %s %s", inc.At.In(loc).Format("2006-01-02 15:04"), inc.Remote, inc.Reason)
		if inc.User != "" {
			line += " user " + inc.User
		}
		if inc.Blocked {
			line += " blocked"
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(w, "recent account events: %d\n", len(info.RecentEvents)); err != nil {
		return err
	}
	for _, ev := range info.RecentEvents {
		line := fmt.Sprintf("  %s %s %s %s", ev.At.In(loc).Format("2006-01-02 15:04"), ev.Username, ev.Kind, ev.Detail)
		if ev.Actor != "" && ev.Actor != ev.Username {
			line += " by " + ev.Actor
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}
