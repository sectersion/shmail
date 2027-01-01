package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/sectersion/shmail/internal/config"
	"github.com/sectersion/shmail/internal/presence"
	"github.com/sectersion/shmail/internal/store"
)

type statusMailbox struct {
	Threads int `json:"threads"`
	Unread  int `json:"unread"`
	Spam    int `json:"spam"`
}

type statusUserOutput struct {
	Service          string         `json:"service"`
	Domain           string         `json:"domain"`
	SSHPort          string         `json:"ssh_port"`
	OnlineUsers      int            `json:"online_users"`
	GlobalSendsToday int            `json:"global_sends_today"`
	GlobalDailyLimit int            `json:"global_daily_limit"`
	KeyEnrolled      bool           `json:"key_enrolled"`
	Account          string         `json:"account,omitempty"`
	Email            string         `json:"email,omitempty"`
	Owner            bool           `json:"owner,omitempty"`
	Mailbox          *statusMailbox `json:"mailbox,omitempty"`
	SendsToday       int            `json:"sends_today,omitempty"`
	SendsThisMinute  int            `json:"sends_this_minute,omitempty"`
	DailyLimit       int            `json:"daily_limit,omitempty"`
	MinuteLimit      int            `json:"minute_limit,omitempty"`
}

func sshPortFromAddr(addr string) string {
	if _, port, err := net.SplitHostPort(addr); err == nil && port != "" && port != "0" {
		return port
	}
	if p, ok := strings.CutPrefix(strings.TrimSpace(addr), ":"); ok && p != "" && p != "0" {
		return p
	}
	return "2222"
}

func statusUserHelp(domain, port string) string {
	return fmt.Sprintf(`shmail status@ — read-only service status

usage:
  ssh status@%s -p %s "status [--json]"

Prints service health, online presence, and the global send budget. If the
offered SSH key is enrolled on an account, the response also includes that
account's mailbox summary and per-user send limits. Public keys only — no
passwords; status@ never changes mail or account state.
`, domain, port)
}

func runStatusUserCommand(w io.Writer, st *store.Store, cfg config.Config, reg *presence.Registry, fingerprint string, args []string) error {
	jsonOut, rest := takeJSONFlag(args)
	for _, arg := range rest {
		switch strings.ToLower(arg) {
		case "status":
		case "help", "-h", "--help":
			_, err := io.WriteString(w, statusUserHelp(cfg.Domain, sshPortFromAddr(cfg.SSHAddr)))
			return err
		default:
			return fmt.Errorf("unknown command %q — try 'status', 'status --json', or 'help'", arg)
		}
	}

	now := time.Now()
	port := sshPortFromAddr(cfg.SSHAddr)
	globalUsage, err := st.SendUsage(0, now)
	if err != nil {
		return fmt.Errorf("status: %w", err)
	}
	out := statusUserOutput{
		Service:          "ok",
		Domain:           cfg.Domain,
		SSHPort:          port,
		OnlineUsers:      0,
		GlobalSendsToday: globalUsage.GlobalDay,
		GlobalDailyLimit: cfg.DailySendBudget,
	}
	if reg != nil {
		out.OnlineUsers = len(reg.Users())
	}

	if strings.TrimSpace(fingerprint) != "" {
		u, err := st.UserByKeyFingerprint(fingerprint)
		switch {
		case err == nil:
			stats, err := st.MailboxStats(u.ID)
			if err != nil {
				return fmt.Errorf("status: %w", err)
			}
			usage, err := st.SendUsage(u.ID, now)
			if err != nil {
				return fmt.Errorf("status: %w", err)
			}
			out.KeyEnrolled = true
			out.Account = u.Username
			out.Email = u.Username + "@" + cfg.Domain
			out.Owner = u.IsOwner
			out.Mailbox = &statusMailbox{Threads: stats.Threads, Unread: stats.Unread, Spam: stats.Spam}
			out.SendsToday = usage.UserDay
			out.SendsThisMinute = usage.UserMinute
			out.DailyLimit = perUserDayLimit
			out.MinuteLimit = perUserMinLimit
		case errors.Is(err, store.ErrNotFound):
		default:
			return fmt.Errorf("status: %w", err)
		}
	}

	if jsonOut {
		return writeJSON(w, out)
	}
	if _, err := fmt.Fprintf(w, "shmail status\nservice: %s\ndomain: %s\nssh port: %s\nonline: %d user(s)\nglobal sends today: %d/%d\n",
		out.Service, out.Domain, out.SSHPort, out.OnlineUsers, out.GlobalSendsToday, out.GlobalDailyLimit); err != nil {
		return err
	}
	if !out.KeyEnrolled {
		_, err := fmt.Fprintln(w, "key: not enrolled (public status only — use an enrolled account key for your mailbox summary)")
		return err
	}
	if _, err := fmt.Fprintf(w, "key: enrolled (%s)\naccount: %s\nemail: %s\nowner: %t\nmailbox: %d threads · %d unread · %d spam\nsends today: %d/%d\nsends this minute: %d/%d\n",
		out.Account, out.Account, out.Email, out.Owner,
		out.Mailbox.Threads, out.Mailbox.Unread, out.Mailbox.Spam,
		out.SendsToday, out.DailyLimit, out.SendsThisMinute, out.MinuteLimit); err != nil {
		return err
	}
	return nil
}

func runHelpUserCommand(w io.Writer, cfg config.Config) error {
	port := sshPortFromAddr(cfg.SSHAddr)
	domain := cfg.Domain
	text := fmt.Sprintf(`shmail — email over SSH
domain: %s · ssh port: %s · public keys only, no passwords

start:
  ssh register@%s -p %s        create an account with a one-time invite code
  ssh <user>@%s -p %s          open your inbox and chat (TUI)
  ssh recover@%s -p %s         enroll a new key with a recovery code

public:
  ssh who@%s -p %s             who is online right now (add "who --json" for JSON)
  ssh status@%s -p %s          read-only service status and send budget
  ssh status@%s -p %s "status --json"   same status as JSON
  ssh finger@%s -p %s          public user directory and presence (add "finger --json")
  ssh whois@%s -p %s           public channel directory and lookups (add "whois #channel")
  ssh help@%s -p %s            this help

command mode (no TUI):
  ssh <user>@%s -p %s "help"   full command reference
  ssh <user>@%s -p %s "search maya"
  ssh <user>@%s -p %s "read 12"
  ssh <user>@%s -p %s "send --to friend@example.com --subject hi" < message.txt
  ssh <user>@%s -p %s "export" > inbox.mbox
  ssh <user>@%s -p %s "send --at \"YYYY-MM-DD HH:MM\" --to friend@example.com --subject hi" < message.txt
  ssh <user>@%s -p %s "schedule list"
  ssh <user>@%s -p %s "chat list"

auth: register@, recover@, who@, status@, help@, finger@, and whois@ accept
any key; every other username must present an enrolled public key. Password
and keyboard-interactive auth are refused.
`, domain, port,
		domain, port, domain, port, domain, port,
		domain, port, domain, port, domain, port, domain, port,
		domain, port, domain, port, domain, port, domain, port, domain, port, domain, port, domain, port, domain, port, domain, port, domain, port)
	_, err := io.WriteString(w, text)
	return err
}
