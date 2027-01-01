package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"charm.land/ssh"

	"github.com/sectersion/shmail/internal/config"
	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/resend"
	sshserver "github.com/sectersion/shmail/internal/ssh"
	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
)

const commandUsage = `shmail command mode

usage:
  ssh <user>@shmail.vaultless.dev -p 2222 "search [query]"
  ssh <user>@shmail.vaultless.dev -p 2222 "read <thread-id>"
  ssh <user>@shmail.vaultless.dev -p 2222 "send --to <addr> [--cc <addr>] [--bcc <addr>] --subject <subject>" < message.txt
  ssh <user>@shmail.vaultless.dev -p 2222 "export [query]" > inbox.mbox

search   list matching threads with their ids
read     print one thread's messages
send     send a new message; the body is read from stdin
export   write matching threads as an mbox stream (alias: mbox)
who      list who is online right now (also: ssh who@shmail.vaultless.dev -p 2222)
`

// runCommand serves non-interactive SSH commands after public-key auth.
func runCommand(s ssh.Session, st *store.Store, cfg config.Config) {
	args := s.Command()
	if s.User() == sshserver.WhoUser {
		if len(args) == 0 || args[0] == "who" || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
			if err := runWhoCommand(s, activePresence); err != nil {
				commandFail(s, err)
			}
			return
		}
		commandFail(s, fmt.Errorf("unknown command %q — try 'who'", args[0]))
		return
	}
	if len(args) == 0 {
		commandFail(s, errors.New("missing command — try 'help'"))
		return
	}
	if s.User() == sshserver.RegisterUser || s.User() == sshserver.RecoverUser {
		commandFail(s, errors.New("command mode is for registered accounts"))
		return
	}
	u, err := st.UserByUsername(s.User())
	if err != nil {
		commandFail(s, errors.New("account not found"))
		return
	}
	remote := ""
	if addr := s.RemoteAddr(); addr != nil {
		remote = addr.String()
	}
	sessionID := activePresence.Add(u.Username, "", remote)
	defer activePresence.Remove(sessionID)
	backend := inboxBackend{
		st:        st,
		user:      u,
		cfg:       cfg,
		presence:  activePresence,
		sessionID: sessionID,
		mailer:    resend.New(cfg.ResendAPIKey),
		limits: store.SendLimits{
			PerUserDay: perUserDayLimit,
			PerUserMin: perUserMinLimit,
			GlobalDay:  cfg.DailySendBudget,
		},
	}

	switch args[0] {
	case "help", "-h", "--help":
		_, _ = io.WriteString(s, commandUsage)
	case "search":
		err = runSearchCommand(s, backend, args[1:])
	case "read":
		err = runReadCommand(s, backend, args[1:])
	case "send":
		err = runSendCommand(s, backend, args[1:])
	case "export", "mbox":
		err = runExportCommand(s, backend, args[1:])
	case "who":
		err = runWhoCommand(s, activePresence)
	default:
		err = fmt.Errorf("unknown command %q — try 'help'", args[0])
	}
	if err != nil {
		commandFail(s, err)
	}
}

func commandFail(s ssh.Session, err error) {
	_, _ = fmt.Fprintln(s.Stderr(), "shmail: "+err.Error())
	_ = s.Exit(1)
}

func runSearchCommand(w io.Writer, b inboxBackend, args []string) error {
	threads, err := b.LoadThreads(strings.Join(args, " "))
	if err != nil {
		return fmt.Errorf("search: %w", err)
	}
	for _, th := range threads {
		who, addr := "from", th.FromEmail
		if th.IsSent() {
			who, addr = "to", th.To
		}
		status := "read"
		if th.Unread {
			status = "unread"
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s: %s\t%s\n", th.ID, status, th.Time, who, addr, th.Subject); err != nil {
			return err
		}
		snippet := th.MatchSnippet
		if snippet == "" {
			snippet = th.Snippet()
		}
		if snippet != "" {
			if _, err := fmt.Fprintf(w, "  %s\n", snippet); err != nil {
				return err
			}
		}
	}
	return nil
}

func runReadCommand(w io.Writer, b inboxBackend, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: read <thread-id>")
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return errors.New("usage: read <thread-id>")
	}
	if _, err := b.st.ThreadForUser(b.user.ID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("thread not found")
		}
		return fmt.Errorf("read thread: %w", err)
	}
	msgs, err := b.st.ListThreadMessages(b.user.ID, id)
	if err != nil {
		return fmt.Errorf("read thread: %w", err)
	}
	loc := userLocation(b.st, b.user.ID)
	for i, m := range msgs {
		if i > 0 {
			if _, err := fmt.Fprintln(w); err != nil {
				return err
			}
		}
		if err := writeReadableMessage(w, m, loc); err != nil {
			return err
		}
	}
	return nil
}

func runSendCommand(s ssh.Session, b inboxBackend, args []string) error {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	fs.SetOutput(s.Stderr())
	to := fs.String("to", "", "recipient address(es), comma-separated")
	cc := fs.String("cc", "", "cc address(es), comma-separated")
	bcc := fs.String("bcc", "", "bcc address(es), comma-separated")
	subject := fs.String("subject", "", "message subject")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	toVal, ccVal, bccVal, subjectVal := *to, *cc, *bcc, *subject
	rest := fs.Args()
	if toVal == "" && len(rest) > 0 {
		toVal = rest[0]
		rest = rest[1:]
	}
	if subjectVal == "" && len(rest) > 0 {
		subjectVal = strings.Join(rest, " ")
	}
	if toVal == "" {
		return errors.New("usage: send --to <addr> --subject <subject> (body on stdin)")
	}
	if subjectVal == "" {
		return errors.New("send: add --subject")
	}
	body, err := io.ReadAll(io.LimitReader(s, 1<<20))
	if err != nil {
		return fmt.Errorf("read message body: %w", err)
	}
	out, err := b.Send(tui.SendRequest{
		Mode:    "new",
		To:      toVal,
		CC:      ccVal,
		BCC:     bccVal,
		Subject: subjectVal,
		Body:    string(body),
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(s, "sent to %s (message %s, thread %s)\n", out.To, out.MessageID, out.ThreadID)
	return err
}

func runExportCommand(w io.Writer, b inboxBackend, args []string) error {
	threads, err := b.st.SearchThreads(b.user.ID, strings.Join(args, " "))
	if err != nil {
		return fmt.Errorf("export: %w", err)
	}
	loc := userLocation(b.st, b.user.ID)
	for _, th := range threads {
		msgs, err := b.st.ListThreadMessages(b.user.ID, th.ID)
		if err != nil {
			return fmt.Errorf("export thread %d: %w", th.ID, err)
		}
		for _, m := range msgs {
			if err := writeMboxMessage(w, m, loc); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeReadableMessage(w io.Writer, m store.Message, loc *time.Location) error {
	headers := [][2]string{
		{"From", mail.FormatAddress(m.FromName, m.FromAddr)},
		{"To", strings.Join(m.ToAddrs, ", ")},
		{"Cc", strings.Join(m.CCAddrs, ", ")},
		{"Bcc", strings.Join(m.BCCAddrs, ", ")},
		{"Subject", m.Subject},
		{"Date", m.CreatedAt.In(loc).Format(time.RFC1123Z)},
		{"Message-ID", m.MessageIDHeader},
		{"In-Reply-To", m.InReplyTo},
		{"References", m.Refs},
	}
	if err := writeHeaders(w, headers); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	body := strings.TrimRight(strings.ReplaceAll(strings.ReplaceAll(m.BodyText, "\r\n", "\n"), "\r", "\n"), "\n")
	if body != "" {
		if _, err := fmt.Fprintln(w, body); err != nil {
			return err
		}
	}
	return nil
}

func writeMboxMessage(w io.Writer, m store.Message, loc *time.Location) error {
	date := m.CreatedAt.In(loc)
	from := m.FromAddr
	if strings.TrimSpace(from) == "" {
		from = "MAILER-DAEMON"
	}
	if _, err := fmt.Fprintf(w, "From %s %s\n", from, date.Format(time.ANSIC)); err != nil {
		return err
	}
	headers := [][2]string{
		{"From", mail.FormatAddress(m.FromName, m.FromAddr)},
		{"To", strings.Join(m.ToAddrs, ", ")},
		{"Cc", strings.Join(m.CCAddrs, ", ")},
		{"Bcc", strings.Join(m.BCCAddrs, ", ")},
		{"Subject", m.Subject},
		{"Date", date.Format(time.RFC1123Z)},
		{"Message-ID", m.MessageIDHeader},
		{"In-Reply-To", m.InReplyTo},
		{"References", m.Refs},
	}
	if err := writeHeaders(w, headers); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	body := strings.ReplaceAll(strings.ReplaceAll(m.BodyText, "\r\n", "\n"), "\r", "\n")
	body = strings.TrimRight(body, "\n")
	if body != "" {
		for _, line := range strings.Split(body, "\n") {
			if strings.HasPrefix(line, "From ") {
				line = ">" + line
			}
			if _, err := fmt.Fprintln(w, line); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprintln(w)
	return err
}

func writeHeaders(w io.Writer, headers [][2]string) error {
	for _, h := range headers {
		if strings.TrimSpace(h[1]) == "" {
			continue
		}
		if _, err := fmt.Fprintf(w, "%s: %s\n", h[0], h[1]); err != nil {
			return err
		}
	}
	return nil
}

func userLocation(st *store.Store, userID int64) *time.Location {
	loc := time.Local
	if settings, err := st.GetUserSettings(userID); err == nil && settings.Timezone != "" {
		if l, err := time.LoadLocation(settings.Timezone); err == nil {
			loc = l
		}
	}
	return loc
}
