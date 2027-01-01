package main

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/sectersion/shmail/internal/presence"
)

// runWhoCommand prints the live presence directory: one row per connected
// account, with idle state, away message, chat channels, and session count.
func runWhoCommand(w io.Writer, reg *presence.Registry) error {
	if reg == nil {
		_, err := fmt.Fprintln(w, "no one is online")
		return err
	}
	users := reg.Users()
	if len(users) == 0 {
		_, err := fmt.Fprintln(w, "no one is online")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "USER\tSTATUS\tIDLE\tAWAY\tCHANNEL\tCONNECTED\tSESSIONS"); err != nil {
		return err
	}
	for _, u := range users {
		status := "online"
		idle := "0s"
		if u.Idle {
			status = "idle"
			idle = formatPresenceDuration(u.IdleFor)
		}
		away := whoField(u.Away)
		channel := "-"
		if len(u.Channels) > 0 {
			channel = whoField(strings.Join(u.Channels, ","))
		}
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%d\n",
			whoField(u.Username),
			status,
			idle,
			away,
			channel,
			u.ConnectedAt.UTC().Format("2006-01-02 15:04 UTC"),
			u.Sessions,
		); err != nil {
			return err
		}
	}
	return tw.Flush()
}

func whoField(s string) string {
	s = strings.Join(strings.Fields(s), " ")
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
