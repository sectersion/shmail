package main

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/presence"
	"github.com/sectersion/shmail/internal/store"
)

func whoHelpText(domain, port string) string {
	return fmt.Sprintf("usage: ssh who@%s -p %s \"who [--json]\"\n\nLists who is online right now with idle state, away message, channels, connected time, and session count. Accounts can opt out with :settings public directory off.\n", domain, port)
}

// whoOutput is one account's live presence as JSON.
type whoOutput struct {
	Username    string    `json:"username"`
	Status      string    `json:"status"`
	Idle        bool      `json:"idle"`
	IdleSeconds int64     `json:"idle_seconds,omitempty"`
	Away        string    `json:"away,omitempty"`
	Channels    []string  `json:"channels"`
	ConnectedAt time.Time `json:"connected_at"`
	Sessions    int       `json:"sessions"`
}

// runWhoCommand prints the live presence directory: one row per connected
// account, with idle state, away message, chat channels, and session count.
func runWhoCommand(w io.Writer, reg *presence.Registry) error {
	return runWhoFilteredCommand(w, reg, nil, false)
}

// runWhoDirectoryCommand applies the public directory opt-out to who@ and
// supports --json output.
func runWhoDirectoryCommand(w io.Writer, reg *presence.Registry, st *store.Store, jsonOut bool) error {
	if st == nil {
		return runWhoFilteredCommand(w, reg, nil, jsonOut)
	}
	dir, err := st.ListPublicDirectory()
	if err != nil {
		return fmt.Errorf("who: %w", err)
	}
	visible := make(map[string]bool, len(dir))
	for _, u := range dir {
		visible[u.Username] = true
	}
	return runWhoFilteredCommand(w, reg, visible, jsonOut)
}

func whoEntries(reg *presence.Registry, visible map[string]bool) []whoOutput {
	out := make([]whoOutput, 0)
	if reg == nil {
		return out
	}
	for _, u := range reg.Users() {
		if visible != nil && !visible[u.Username] {
			continue
		}
		entry := whoOutput{
			Username:    u.Username,
			Status:      "online",
			Channels:    append([]string{}, u.Channels...),
			ConnectedAt: u.ConnectedAt.UTC(),
			Sessions:    u.Sessions,
		}
		if u.Idle {
			entry.Status = "idle"
			entry.Idle = true
			entry.IdleSeconds = int64(u.IdleFor / time.Second)
		}
		if u.Away != "" {
			entry.Away = u.Away
		}
		out = append(out, entry)
	}
	return out
}

func runWhoFilteredCommand(w io.Writer, reg *presence.Registry, visible map[string]bool, jsonOut bool) error {
	entries := whoEntries(reg, visible)
	if jsonOut {
		return writeJSON(w, entries)
	}
	if len(entries) == 0 {
		_, err := fmt.Fprintln(w, "no one is online")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "USER\tSTATUS\tIDLE\tAWAY\tCHANNEL\tCONNECTED\tSESSIONS"); err != nil {
		return err
	}
	for _, entry := range entries {
		idle := "0s"
		if entry.Idle {
			idle = formatPresenceDuration(time.Duration(entry.IdleSeconds) * time.Second)
		}
		away := whoField(entry.Away)
		channel := "-"
		if len(entry.Channels) > 0 {
			channel = whoField(strings.Join(entry.Channels, ","))
		}
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%d\n",
			whoField(entry.Username),
			entry.Status,
			idle,
			away,
			channel,
			entry.ConnectedAt.UTC().Format("2006-01-02 15:04 UTC"),
			entry.Sessions,
		); err != nil {
			return err
		}
	}
	return tw.Flush()
}

func whoField(s string) string {
	s = strings.Join(strings.Fields(mail.SanitizeHeader(s)), " ")
	if s == "" {
		return "-"
	}
	return s
}

func formatPresenceDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%dm", h, m)
}
