package main

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/sectersion/shmail/internal/presence"
	"github.com/sectersion/shmail/internal/store"
)

type directoryUserOutput struct {
	Username string   `json:"username"`
	Status   string   `json:"status"`
	Online   bool     `json:"online"`
	Idle     bool     `json:"idle"`
	Away     string   `json:"away,omitempty"`
	Channels []string `json:"channels"`
}

func publicDirectoryUser(username string, channels []string, reg *presence.Registry) directoryUserOutput {
	out := directoryUserOutput{
		Username: username,
		Status:   "offline",
		Channels: append([]string{}, channels...),
	}
	if reg != nil {
		u := reg.UserStatus(username)
		if u.Sessions > 0 {
			out.Online = true
			out.Status = "online"
			if u.Idle {
				out.Status = "idle"
				out.Idle = true
			}
			out.Away = u.Away
		}
	}
	return out
}

func directoryUserLine(u directoryUserOutput, reg *presence.Registry) string {
	status := u.Status
	idle := "0s"
	if u.Online && reg != nil {
		if info := reg.UserStatus(u.Username); info.Idle {
			idle = formatPresenceDuration(info.IdleFor)
		}
	}
	channels := "-"
	if len(u.Channels) > 0 {
		channels = whoField(strings.Join(u.Channels, ","))
	}
	return fmt.Sprintf("%s\t%s\t%s\t%s\t%s", whoField(u.Username), status, idle, whoField(u.Away), channels)
}

func runFingerCommand(w io.Writer, st *store.Store, reg *presence.Registry, domain, port string, args []string) error {
	if len(args) > 0 && strings.EqualFold(args[0], "finger") {
		args = args[1:]
	}
	jsonOut, rest := takeJSONFlag(args)
	if len(rest) > 1 {
		return errors.New("usage: finger [--json] [username]")
	}
	if len(rest) == 1 {
		switch strings.ToLower(rest[0]) {
		case "help", "-h", "--help":
			_, err := fmt.Fprintf(w, "usage: ssh finger@%s -p %s \"finger [--json] [username]\"\n\nLists public directory users and their presence. Accounts can opt out with :settings public directory off.\n", domain, port)
			return err
		}
		user, err := st.PublicUserByName(rest[0])
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("no public directory entry for %q", strings.TrimSpace(rest[0]))
		}
		if err != nil {
			return fmt.Errorf("finger: %w", err)
		}
		out := publicDirectoryUser(user.Username, user.Channels, reg)
		if jsonOut {
			return writeJSON(w, out)
		}
		if _, err := fmt.Fprintf(w, "user: %s\nstatus: %s\naway: %s\nchannels: %s\n",
			out.Username, out.Status, whoField(out.Away), whoField(strings.Join(out.Channels, ", "))); err != nil {
			return err
		}
		return nil
	}
	dir, err := st.ListPublicDirectory()
	if err != nil {
		return fmt.Errorf("finger: %w", err)
	}
	out := make([]directoryUserOutput, 0, len(dir))
	for _, user := range dir {
		out = append(out, publicDirectoryUser(user.Username, user.Channels, reg))
	}
	if jsonOut {
		return writeJSON(w, out)
	}
	if len(out) == 0 {
		_, err := fmt.Fprintln(w, "no public directory users")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "USER\tSTATUS\tIDLE\tAWAY\tCHANNELS"); err != nil {
		return err
	}
	for _, u := range out {
		if _, err := fmt.Fprintln(tw, directoryUserLine(u, reg)); err != nil {
			return err
		}
	}
	return tw.Flush()
}

type whoisMemberOutput struct {
	Username string `json:"username"`
	Rank     int    `json:"rank"`
	Prefix   string `json:"prefix,omitempty"`
	Status   string `json:"status"`
	Online   bool   `json:"online"`
	Idle     bool   `json:"idle"`
	Away     string `json:"away,omitempty"`
}

type whoisChannelOutput struct {
	Name       string              `json:"name"`
	Topic      string              `json:"topic,omitempty"`
	Modes      string              `json:"modes,omitempty"`
	InviteOnly bool                `json:"invite_only,omitempty"`
	Members    []whoisMemberOutput `json:"members"`
}

func whoisMember(username string, rank int, reg *presence.Registry) whoisMemberOutput {
	out := whoisMemberOutput{
		Username: username,
		Rank:     rank,
		Prefix:   store.ChatRankPrefix(rank),
		Status:   "offline",
	}
	if reg != nil {
		u := reg.UserStatus(username)
		if u.Sessions > 0 {
			out.Online = true
			out.Status = "online"
			if u.Idle {
				out.Status = "idle"
				out.Idle = true
			}
			out.Away = u.Away
		}
	}
	return out
}

func runWhoisCommand(w io.Writer, st *store.Store, reg *presence.Registry, domain, port string, args []string) error {
	if len(args) > 0 && strings.EqualFold(args[0], "whois") {
		args = args[1:]
	}
	jsonOut, rest := takeJSONFlag(args)
	if len(rest) > 1 {
		return errors.New("usage: whois [--json] [#channel|username]")
	}
	if len(rest) == 1 && strings.HasPrefix(rest[0], "#") {
		name, err := store.NormalizeChatChannelName(rest[0])
		if err != nil {
			return errors.New("usage: whois [--json] [#channel|username]")
		}
		dir, err := st.ListChatDirectory()
		if err != nil {
			return fmt.Errorf("whois: %w", err)
		}
		var entry *store.ChatDirectoryEntry
		for i := range dir {
			if dir[i].Name == name {
				entry = &dir[i]
				break
			}
		}
		if entry == nil || entry.InviteOnly || strings.Contains(entry.Modes, "k") {
			return fmt.Errorf("no public channel %q", name)
		}
		members, err := st.ChatChannelMembers(name)
		if err != nil {
			if errors.Is(err, store.ErrChatChannelNotFound) {
				return fmt.Errorf("no public channel %q", name)
			}
			return fmt.Errorf("whois: %w", err)
		}
		dirUsers, err := st.ListPublicDirectory()
		if err != nil {
			return fmt.Errorf("whois: %w", err)
		}
		visible := make(map[string]bool, len(dirUsers))
		for _, u := range dirUsers {
			visible[u.Username] = true
		}
		out := whoisChannelOutput{
			Name:       entry.Name,
			Topic:      entry.Topic,
			Modes:      entry.Modes,
			InviteOnly: entry.InviteOnly,
			Members:    make([]whoisMemberOutput, 0, len(members)),
		}
		for _, m := range members {
			if !visible[m.Username] {
				continue
			}
			out.Members = append(out.Members, whoisMember(m.Username, m.Rank, reg))
		}
		if jsonOut {
			return writeJSON(w, out)
		}
		if _, err := fmt.Fprintf(w, "channel: %s\ntopic: %s\nmodes: %s\nmembers: %d\n",
			out.Name, whoField(out.Topic), whoField(out.Modes), len(out.Members)); err != nil {
			return err
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, m := range out.Members {
			if _, err := fmt.Fprintf(tw, "  %s%s\t%s\t%s\n", m.Prefix, m.Username, m.Status, whoField(m.Away)); err != nil {
				return err
			}
		}
		return tw.Flush()
	}
	if len(rest) == 1 && !strings.EqualFold(rest[0], "help") && rest[0] != "-h" && rest[0] != "--help" {
		user, err := st.PublicUserByName(rest[0])
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("no public directory entry for %q", strings.TrimSpace(rest[0]))
		}
		if err != nil {
			return fmt.Errorf("whois: %w", err)
		}
		out := publicDirectoryUser(user.Username, user.Channels, reg)
		if jsonOut {
			return writeJSON(w, out)
		}
		if _, err := fmt.Fprintf(w, "user: %s\nstatus: %s\naway: %s\nchannels: %s\n",
			out.Username, out.Status, whoField(out.Away), whoField(strings.Join(out.Channels, ", "))); err != nil {
			return err
		}
		return nil
	}
	if len(rest) == 1 {
		_, err := fmt.Fprintf(w, "usage: ssh whois@%s -p %s \"whois [--json] [#channel|username]\"\n\nLists public channels, or shows a public channel's topic/modes/members or a visible user's presence.\n", domain, port)
		return err
	}
	dir, err := st.ListChatDirectory()
	if err != nil {
		return fmt.Errorf("whois: %w", err)
	}
	publicDir := make([]store.ChatDirectoryEntry, 0, len(dir))
	for _, ch := range dir {
		if ch.InviteOnly || strings.Contains(ch.Modes, "k") {
			continue
		}
		publicDir = append(publicDir, ch)
	}
	if jsonOut {
		return writeJSON(w, publicDir)
	}
	if len(publicDir) == 0 {
		_, err := fmt.Fprintln(w, "no public channels")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "CHANNEL\tTOPIC\tMODES\tMEMBERS"); err != nil {
		return err
	}
	for _, ch := range publicDir {
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%d\n", ch.Name, whoField(ch.Topic), whoField(ch.Modes), ch.MemberCount); err != nil {
			return err
		}
	}
	return tw.Flush()
}
