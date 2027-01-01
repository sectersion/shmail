package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// AuditSession is one live SSH session in the owner's read-only audit view.
type AuditSession struct {
	Username    string
	Remote      string
	Fingerprint string
	Channel     string
	Away        string
	ConnectedAt time.Time
	Idle        bool
	IdleFor     time.Duration
	Current     bool
}

// AuditEvent is one account event across all accounts.
type AuditEvent struct {
	Username string
	Kind     string
	Detail   string
	Actor    string
	At       time.Time
}

// AuditIncident is one suspicious SSH auth or connection event.
type AuditIncident struct {
	Remote      string
	User        string
	Fingerprint string
	Reason      string
	At          time.Time
	Blocked     bool
}

// AuditInfo is the owner's read-only operational snapshot.
type AuditInfo struct {
	GlobalSends    int
	GlobalLimit    int
	ActiveSessions []AuditSession
	RecentEvents   []AuditEvent
	AuthIncidents  []AuditIncident
}

// AuditStore exposes the owner-only audit snapshot for live sessions.
type AuditStore interface {
	OwnerAudit() (AuditInfo, error)
}

type auditLoadedMsg struct {
	info AuditInfo
	err  error
}

func (m Model) auditStore() (AuditStore, bool) {
	store, ok := m.inboxBackend.(AuditStore)
	return store, ok
}

func (m Model) loadAuditCmd() tea.Cmd {
	store, ok := m.auditStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		info, err := store.OwnerAudit()
		return auditLoadedMsg{info: info, err: err}
	}
}

func (m Model) finishAuditLoaded(msg auditLoadedMsg) (tea.Model, tea.Cmd) {
	m.auditLoaded = true
	if msg.err != nil {
		m.auditErr = "couldn't load the audit console — try :audit again"
		return m, nil
	}
	m.auditErr = ""
	m.audit = msg.info
	return m, nil
}

func (m Model) updateAuditKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.modal = modalNone
	case "r":
		m.auditLoaded = false
		m.auditErr = ""
		if cmd := m.loadAuditCmd(); cmd != nil {
			return m, cmd
		}
		m.audit = labAudit()
		m.auditLoaded = true
	}
	return m, nil
}

func labAudit() AuditInfo {
	now := time.Date(2027, 1, 1, 7, 0, 0, 0, time.UTC)
	return AuditInfo{
		GlobalSends: 3,
		GlobalLimit: 60,
		ActiveSessions: []AuditSession{
			{Username: "oliver", Remote: "203.0.113.1:2200", Fingerprint: "SHA256:owner", Channel: "#general", ConnectedAt: now.Add(-42 * time.Minute), Current: true},
			{Username: "maya", Remote: "203.0.113.2:2200", Fingerprint: "SHA256:maya", ConnectedAt: now.Add(-12 * time.Minute), Idle: true, IdleFor: 3 * time.Minute, Away: "lunch"},
		},
		RecentEvents: []AuditEvent{
			{Username: "maya", Kind: "login", Detail: "signed in with ed25519 SHA256:maya", Actor: "maya", At: now.Add(-12 * time.Minute)},
			{Username: "oliver", Kind: "key_added", Detail: "added key laptop", Actor: "oliver", At: now.Add(-30 * time.Minute)},
			{Username: "arjun", Kind: "account_created", Detail: "registered with invite", Actor: "arjun", At: now.Add(-3 * time.Hour)},
		},
		AuthIncidents: []AuditIncident{
			{Remote: "198.51.100.7", User: "oliver", Fingerprint: "SHA256:unknown", Reason: "unknown key", At: now.Add(-8 * time.Minute)},
			{Remote: "198.51.100.9", User: "root", Reason: "password auth refused", At: now.Add(-25 * time.Minute), Blocked: true},
		},
	}
}

func (m Model) auditModalView() string {
	st := m.styles
	w := 82
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Owner audit"))
	b.WriteString("  " + st.Dim.Render("· read-only") + "\n\n")
	switch {
	case !m.liveInbox():
		b.WriteString(st.Dim.Render("The owner audit console is available in live sessions."))
	case !m.auditLoaded && m.auditErr == "":
		b.WriteString(st.Dim.Render("loading audit snapshot…"))
	case m.auditErr != "":
		b.WriteString(st.ErrorText.Width(inner).Render("! " + m.auditErr))
	default:
		loc := m.location()
		maxRows := (m.height - 18) / 3
		if maxRows < 2 {
			maxRows = 2
		}
		if maxRows > 6 {
			maxRows = 6
		}
		limit := m.audit.GlobalLimit
		budget := fmt.Sprintf("%d / %d global sends today", m.audit.GlobalSends, limit)
		if limit > 0 {
			left := limit - m.audit.GlobalSends
			if left < 0 {
				left = 0
			}
			budget += fmt.Sprintf(" · %d remaining", left)
		}
		b.WriteString(st.FieldLabelOn.Render("Send budget") + "  " + st.PreviewBody.Render(budget) + "\n")

		b.WriteString(st.FieldLabelOn.Render(fmt.Sprintf("Active sessions (%d)", len(m.audit.ActiveSessions))) + "\n")
		if len(m.audit.ActiveSessions) == 0 {
			b.WriteString("  " + st.Dim.Render("(none)") + "\n")
		}
		for i, s := range m.audit.ActiveSessions {
			if i >= maxRows {
				b.WriteString("  " + st.Dim.Render(fmt.Sprintf("… and %d more", len(m.audit.ActiveSessions)-maxRows)) + "\n")
				break
			}
			status := "active"
			if s.Idle {
				status = "idle " + sessionDuration(s.IdleFor)
			}
			if s.Current {
				status += " · current"
			}
			line := fmt.Sprintf("%s · %s · %s · since %s", s.Username, s.Remote, status, s.ConnectedAt.In(loc).Format("15:04"))
			if s.Channel != "" {
				line += " · " + s.Channel
			}
			if s.Away != "" {
				line += " · away: " + s.Away
			}
			b.WriteString("  " + st.PreviewBody.Render(ansi.Truncate(line, inner-2, "…")) + "\n")
		}

		b.WriteString(st.FieldLabelOn.Render(fmt.Sprintf("Suspicious auth (%d)", len(m.audit.AuthIncidents))) + "\n")
		if len(m.audit.AuthIncidents) == 0 {
			b.WriteString("  " + st.Dim.Render("(none)") + "\n")
		}
		for i, inc := range m.audit.AuthIncidents {
			if i >= maxRows {
				b.WriteString("  " + st.Dim.Render(fmt.Sprintf("… and %d more", len(m.audit.AuthIncidents)-maxRows)) + "\n")
				break
			}
			line := fmt.Sprintf("%s · %s · %s", inc.At.In(loc).Format("Jan 2 15:04"), inc.Remote, inc.Reason)
			if inc.User != "" {
				line += " · user " + inc.User
			}
			if inc.Blocked {
				line += " · blocked"
			}
			b.WriteString("  " + st.PreviewBody.Render(ansi.Truncate(line, inner-2, "…")) + "\n")
		}

		b.WriteString(st.FieldLabelOn.Render(fmt.Sprintf("Recent account events (%d)", len(m.audit.RecentEvents))) + "\n")
		if len(m.audit.RecentEvents) == 0 {
			b.WriteString("  " + st.Dim.Render("(none)") + "\n")
		}
		for i, ev := range m.audit.RecentEvents {
			if i >= maxRows {
				b.WriteString("  " + st.Dim.Render(fmt.Sprintf("… and %d more", len(m.audit.RecentEvents)-maxRows)) + "\n")
				break
			}
			line := fmt.Sprintf("%s · %s · %s · %s", ev.At.In(loc).Format("Jan 2 15:04"), ev.Username, ev.Kind, ev.Detail)
			if ev.Actor != "" && ev.Actor != ev.Username {
				line += " · by " + ev.Actor
			}
			b.WriteString("  " + st.PreviewBody.Render(ansi.Truncate(line, inner-2, "…")) + "\n")
		}
	}
	b.WriteString("\n")
	b.WriteString(st.ModalHint.Render("r refresh · esc close"))
	return st.ModalBox.Width(w).Render(b.String())
}
