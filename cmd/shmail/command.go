package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"

	"github.com/sectersion/shmail/internal/config"
	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/resend"
	sshserver "github.com/sectersion/shmail/internal/ssh"
	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
)

const commandUsage = `shmail command mode

usage:
  ssh <user>@shmail.vaultless.dev -p 2222 "search [--json] [query]"
  ssh <user>@shmail.vaultless.dev -p 2222 "read [--json] <thread-id>"
  ssh <user>@shmail.vaultless.dev -p 2222 "send --to <addr> [--cc <addr>] [--bcc <addr>] --subject <subject> [--at "YYYY-MM-DD HH:MM"]" < message.txt
  ssh <user>@shmail.vaultless.dev -p 2222 "export [--json] [query]" > inbox.mbox
  ssh <user>@shmail.vaultless.dev -p 2222 "import [--json]" < inbox.mbox
  ssh <user>@shmail.vaultless.dev -p 2222 "raw <thread-id>"
  ssh <user>@shmail.vaultless.dev -p 2222 "status [--json]"
  ssh <user>@shmail.vaultless.dev -p 2222 "contacts [--json]"
  ssh <user>@shmail.vaultless.dev -p 2222 "rules [--json]"
  ssh <user>@shmail.vaultless.dev -p 2222 "retry <message-id>"
  ssh <user>@shmail.vaultless.dev -p 2222 "schedule list [--json] | cancel <id> | reschedule <id> "YYYY-MM-DD HH:MM""
  ssh <user>@shmail.vaultless.dev -p 2222 "chat list|send|log|who|export ... [--json]"
  ssh <user>@shmail.vaultless.dev -p 2222 "audit [--json]"
  ssh status@shmail.vaultless.dev -p 2222 "status [--json]"
  ssh who@shmail.vaultless.dev -p 2222 "who [--json]"
  ssh help@shmail.vaultless.dev -p 2222

search   list matching threads with their ids
read     print one thread's messages
send     send a new message; the body is read from stdin (--at schedules it in UTC)
export   write matching threads as an mbox stream (alias: mbox)
import   read an mbox stream from stdin and import it (dedupes by Message-ID)
raw      print one thread's stored messages with full headers
status   show account, mailbox, and send-limit status
contacts people you've mailed with
rules    show allowlist and blocklist entries
retry    resend a failed outbound message
schedule list, cancel, or reschedule future sends (UTC)
chat     list/send/log/who/export chat channels and DMs (see chat help)
audit    owner-only read-only snapshot: send budget, sessions, auth incidents, events
who      list who is online right now (also: ssh who@shmail.vaultless.dev -p 2222 "who [--json]")
status@  read-only service status and send budget (enrolled keys also see mailbox summary)
help@    how to reach shmail over SSH and command mode
finger@  public user directory with presence (respects directory opt-out)
whois@   public channel directory and visible-user lookups
`

// commandUsageText renders commandUsage with the configured domain and SSH
// port so help stays accurate when the deployment domain changes.
func commandUsageText(domain, port string) string {
	return strings.NewReplacer("shmail.vaultless.dev", domain, "-p 2222", "-p "+port).Replace(commandUsage)
}

// runCommand serves non-interactive SSH commands after public-key auth.
func runCommand(s ssh.Session, st *store.Store, cfg config.Config) {
	args := s.Command()
	if s.User() == sshserver.WhoUser {
		jsonOut, rest := takeJSONFlag(args)
		if len(rest) == 1 && (rest[0] == "help" || rest[0] == "-h" || rest[0] == "--help") {
			if _, err := io.WriteString(s, whoHelpText(cfg.Domain, sshPortFromAddr(cfg.SSHAddr))); err != nil {
				commandFail(s, err)
			}
			return
		}
		if len(rest) == 0 || (len(rest) == 1 && strings.EqualFold(rest[0], "who")) {
			if err := runWhoDirectoryCommand(s, activePresence, st, jsonOut); err != nil {
				commandFail(s, err)
			}
			return
		}
		commandFail(s, fmt.Errorf("unknown command %q — try 'who' or 'who --json'", rest[0]))
		return
	}
	if s.User() == sshserver.FingerUser {
		if err := runFingerCommand(s, st, activePresence, cfg.Domain, sshPortFromAddr(cfg.SSHAddr), args); err != nil {
			commandFail(s, err)
		}
		return
	}
	if s.User() == sshserver.WhoisUser {
		if err := runWhoisCommand(s, st, activePresence, cfg.Domain, sshPortFromAddr(cfg.SSHAddr), args); err != nil {
			commandFail(s, err)
		}
		return
	}
	if s.User() == sshserver.HelpUser {
		if err := runHelpUserCommand(s, cfg); err != nil {
			commandFail(s, err)
		}
		return
	}
	if s.User() == sshserver.StatusUser {
		fp := ""
		if key := s.PublicKey(); key != nil {
			fp = gossh.FingerprintSHA256(key)
		}
		if err := runStatusUserCommand(s, st, cfg, activePresence, fp, args); err != nil {
			commandFail(s, err)
		}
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
	fp := ""
	if key := s.PublicKey(); key != nil {
		fp = gossh.FingerprintSHA256(key)
	}
	sessionID := activePresence.Add(u.Username, fp, remote)
	activePresence.SetRevoke(sessionID, func() { _ = s.Close() })
	defer activePresence.Remove(sessionID)
	loginDetail := "signed in via command mode"
	if fp != "" {
		loginDetail += " with " + shortFingerprint(fp)
	}
	if err := st.AddAccountEvent(u.ID, "login", loginDetail, u.Username, time.Now()); err != nil {
		slog.Default().Error("record command login event", "user", u.Username, "err", err)
	}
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
		_, _ = io.WriteString(s, commandUsageText(cfg.Domain, sshPortFromAddr(cfg.SSHAddr)))
	case "search":
		err = runSearchCommand(s, backend, args[1:])
	case "read":
		err = runReadCommand(s, backend, args[1:])
	case "send":
		err = runSendCommand(s, backend, args[1:])
	case "export", "mbox":
		err = runExportCommand(s, backend, args[1:])
	case "import":
		err = runImportCommand(s, backend, args[1:], s)
	case "raw":
		err = runRawCommand(s, backend, args[1:])
	case "status":
		err = runStatusCommand(s, backend, args[1:])
	case "contacts":
		err = runContactsCommand(s, backend, args[1:])
	case "rules":
		err = runRulesCommand(s, backend, args[1:])
	case "retry":
		err = runRetryCommand(s, backend, args[1:])
	case "schedule":
		err = runScheduleCommand(s, backend, args[1:])
	case "chat":
		err = runChatCommand(s, backend, args[1:])
	case "audit":
		err = runAuditCommand(s, backend, args[1:])
	case "who":
		jsonOut, _ := takeJSONFlag(args[1:])
		err = runWhoDirectoryCommand(s, activePresence, st, jsonOut)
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

func takeJSONFlag(args []string) (bool, []string) {
	jsonOut := false
	rest := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--json" || a == "-json" {
			jsonOut = true
			continue
		}
		rest = append(rest, a)
	}
	return jsonOut, rest
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

type jsonSearchResult struct {
	ID        int64  `json:"id"`
	Status    string `json:"status"`
	Time      string `json:"time"`
	From      string `json:"from"`
	FromEmail string `json:"from_email"`
	To        string `json:"to,omitempty"`
	Subject   string `json:"subject"`
	Snippet   string `json:"snippet,omitempty"`
	Spam      bool   `json:"spam,omitempty"`
}

func runSearchCommand(w io.Writer, b inboxBackend, args []string) error {
	jsonOut, args := takeJSONFlag(args)
	threads, err := b.LoadThreads(strings.Join(args, " "))
	if err != nil {
		return fmt.Errorf("search: %w", err)
	}
	if jsonOut {
		out := make([]jsonSearchResult, 0, len(threads))
		for _, th := range threads {
			status := "read"
			if th.Unread {
				status = "unread"
			}
			id, _ := strconv.ParseInt(th.ID, 10, 64)
			snippet := th.MatchSnippet
			if snippet == "" {
				snippet = th.Snippet()
			}
			out = append(out, jsonSearchResult{
				ID: id, Status: status, Time: th.Time,
				From: th.FromName, FromEmail: th.FromEmail, To: th.To,
				Subject: th.Subject, Snippet: snippet, Spam: th.IsSpam,
			})
		}
		return writeJSON(w, out)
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

type jsonMessage struct {
	ID             int64  `json:"id"`
	ThreadID       int64  `json:"thread_id,omitempty"`
	Direction      string `json:"direction,omitempty"`
	From           string `json:"from"`
	FromName       string `json:"from_name,omitempty"`
	FromEmail      string `json:"from_email"`
	To             string `json:"to,omitempty"`
	CC             string `json:"cc,omitempty"`
	BCC            string `json:"bcc,omitempty"`
	Subject        string `json:"subject"`
	Date           string `json:"date"`
	MessageID      string `json:"message_id,omitempty"`
	InReplyTo      string `json:"in_reply_to,omitempty"`
	References     string `json:"references,omitempty"`
	Body           string `json:"body"`
	Status         string `json:"status,omitempty"`
	DeliveryStatus string `json:"delivery_status,omitempty"`
	DeliveryError  string `json:"delivery_error,omitempty"`
	SpamScore      int    `json:"spam_score,omitempty"`
	SpamReason     string `json:"spam_reason,omitempty"`
}

func jsonMessageFromStore(m store.Message, includeThread bool) jsonMessage {
	out := jsonMessage{
		ID: m.ID, Direction: m.Direction,
		From:     mail.FormatAddress(m.FromName, m.FromAddr),
		FromName: m.FromName, FromEmail: m.FromAddr,
		To: strings.Join(m.ToAddrs, ", "), CC: strings.Join(m.CCAddrs, ", "), BCC: strings.Join(m.BCCAddrs, ", "),
		Subject: m.Subject, Date: m.CreatedAt.UTC().Format(time.RFC3339),
		MessageID: m.MessageIDHeader, InReplyTo: m.InReplyTo, References: m.Refs,
		Body: m.BodyText, Status: m.Status,
		DeliveryStatus: m.DeliveryStatus, DeliveryError: m.DeliveryError,
		SpamScore: m.SpamScore, SpamReason: m.SpamReason,
	}
	if includeThread {
		out.ThreadID = m.ThreadID
	}
	return out
}

func runReadCommand(w io.Writer, b inboxBackend, args []string) error {
	jsonOut, args := takeJSONFlag(args)
	if len(args) != 1 {
		return errors.New("usage: read [--json] <thread-id>")
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return errors.New("usage: read [--json] <thread-id>")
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
	if jsonOut {
		out := make([]jsonMessage, 0, len(msgs))
		for _, m := range msgs {
			out = append(out, jsonMessageFromStore(m, false))
		}
		return writeJSON(w, struct {
			ThreadID int64         `json:"thread_id"`
			Messages []jsonMessage `json:"messages"`
		}{ThreadID: id, Messages: out})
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
	at := fs.String("at", "", "schedule send at UTC time (YYYY-MM-DD HH:MM)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	toVal, ccVal, bccVal, subjectVal, atVal := *to, *cc, *bcc, *subject, strings.TrimSpace(*at)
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
	req := tui.SendRequest{
		Mode:    "new",
		To:      toVal,
		CC:      ccVal,
		BCC:     bccVal,
		Subject: subjectVal,
		Body:    string(body),
	}
	if atVal != "" {
		sendAt, perr := mail.ParseScheduleTime(atVal, time.Now())
		if perr != nil {
			return fmt.Errorf("send --at: %w", perr)
		}
		out, err := b.ScheduleSend(req, sendAt)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(s, "scheduled to %s for %s (message %s, thread %s)\n", out.To, mail.FormatScheduleTime(sendAt), out.MessageID, out.ThreadID)
		return err
	}
	out, err := b.Send(req)
	if err != nil {
		return err
	}
	if out.Queued {
		_, err = fmt.Fprintf(s, "queued to %s (message %s, thread %s) — retrying automatically\n", out.To, out.MessageID, out.ThreadID)
		return err
	}
	_, err = fmt.Fprintf(s, "sent to %s (message %s, thread %s)\n", out.To, out.MessageID, out.ThreadID)
	return err
}

func runExportCommand(w io.Writer, b inboxBackend, args []string) error {
	jsonOut, args := takeJSONFlag(args)
	threads, err := b.st.SearchThreads(b.user.ID, strings.Join(args, " "))
	if err != nil {
		return fmt.Errorf("export: %w", err)
	}
	loc := userLocation(b.st, b.user.ID)
	var all []jsonMessage
	for _, th := range threads {
		msgs, err := b.st.ListThreadMessages(b.user.ID, th.ID)
		if err != nil {
			return fmt.Errorf("export thread %d: %w", th.ID, err)
		}
		if jsonOut {
			for _, m := range msgs {
				all = append(all, jsonMessageFromStore(m, true))
			}
			continue
		}
		for _, m := range msgs {
			if err := writeMboxMessage(w, m, loc); err != nil {
				return err
			}
		}
	}
	if jsonOut {
		if all == nil {
			all = []jsonMessage{}
		}
		return writeJSON(w, all)
	}
	return nil
}

func runRawCommand(w io.Writer, b inboxBackend, args []string) error {
	_, args = takeJSONFlag(args)
	if len(args) != 1 {
		return errors.New("usage: raw <thread-id>")
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return errors.New("usage: raw <thread-id>")
	}
	if _, err := b.st.ThreadForUser(b.user.ID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("thread not found")
		}
		return fmt.Errorf("raw thread: %w", err)
	}
	msgs, err := b.st.ListThreadMessages(b.user.ID, id)
	if err != nil {
		return fmt.Errorf("raw thread: %w", err)
	}
	loc := userLocation(b.st, b.user.ID)
	for i, m := range msgs {
		if i > 0 {
			if _, err := fmt.Fprintln(w); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(w, rawMessageText(m, loc)); err != nil {
			return err
		}
	}
	return nil
}

type jsonStatus struct {
	Account         string `json:"account"`
	Email           string `json:"email"`
	Owner           bool   `json:"owner"`
	Threads         int    `json:"threads"`
	Unread          int    `json:"unread"`
	Spam            int    `json:"spam"`
	SendsToday      int    `json:"sends_today"`
	SendsThisMinute int    `json:"sends_this_minute"`
	GlobalSends     int    `json:"global_sends_today"`
	DailyLimit      int    `json:"daily_limit"`
	MinuteLimit     int    `json:"minute_limit"`
	GlobalLimit     int    `json:"global_limit"`
	Online          bool   `json:"online"`
	OnlineSessions  int    `json:"online_sessions"`
}

func runStatusCommand(w io.Writer, b inboxBackend, args []string) error {
	jsonOut, _ := takeJSONFlag(args)
	stats, err := b.st.MailboxStats(b.user.ID)
	if err != nil {
		return fmt.Errorf("status: %w", err)
	}
	usage, err := b.st.SendUsage(b.user.ID, time.Now())
	if err != nil {
		return fmt.Errorf("status: %w", err)
	}
	online := false
	sessions := 0
	if activePresence != nil {
		st := activePresence.UserStatus(b.user.Username)
		sessions = st.Sessions
		online = sessions > 0
	}
	if jsonOut {
		return writeJSON(w, jsonStatus{
			Account: b.user.Username, Email: b.email(), Owner: b.user.IsOwner,
			Threads: stats.Threads, Unread: stats.Unread, Spam: stats.Spam,
			SendsToday: usage.UserDay, SendsThisMinute: usage.UserMinute, GlobalSends: usage.GlobalDay,
			DailyLimit: b.limits.PerUserDay, MinuteLimit: b.limits.PerUserMin, GlobalLimit: b.limits.GlobalDay,
			Online: online, OnlineSessions: sessions,
		})
	}
	_, err = fmt.Fprintf(w, "account: %s\nemail: %s\nowner: %t\nthreads: %d\nunread: %d\nspam: %d\nsends today: %d/%d\nsends this minute: %d/%d\nglobal sends today: %d/%d\nonline: %t (%d sessions)\n",
		b.user.Username, b.email(), b.user.IsOwner,
		stats.Threads, stats.Unread, stats.Spam,
		usage.UserDay, b.limits.PerUserDay,
		usage.UserMinute, b.limits.PerUserMin,
		usage.GlobalDay, b.limits.GlobalDay,
		online, sessions)
	return err
}

type jsonContact struct {
	Addr  string `json:"addr"`
	Name  string `json:"name,omitempty"`
	Count int    `json:"count"`
}

func runContactsCommand(w io.Writer, b inboxBackend, args []string) error {
	jsonOut, _ := takeJSONFlag(args)
	threads, err := b.LoadThreads("")
	if err != nil {
		return fmt.Errorf("contacts: %w", err)
	}
	contacts := tui.ContactsFromThreads(threads, b.email())
	if jsonOut {
		out := make([]jsonContact, 0, len(contacts))
		for _, c := range contacts {
			out = append(out, jsonContact{Addr: c.Addr, Name: c.Name, Count: c.Count})
		}
		return writeJSON(w, out)
	}
	for _, c := range contacts {
		if c.Name != "" {
			if _, err := fmt.Fprintf(w, "%s\t%s\t%d\n", c.Addr, c.Name, c.Count); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(w, "%s\t%d\n", c.Addr, c.Count); err != nil {
				return err
			}
		}
	}
	return nil
}

func runRulesCommand(w io.Writer, b inboxBackend, args []string) error {
	jsonOut, _ := takeJSONFlag(args)
	allowed, blocked, err := b.Rules()
	if err != nil {
		return fmt.Errorf("rules: %w", err)
	}
	if jsonOut {
		return writeJSON(w, struct {
			Allow []string `json:"allow"`
			Block []string `json:"block"`
		}{Allow: nonNilStrings(allowed), Block: nonNilStrings(blocked)})
	}
	for _, a := range allowed {
		if _, err := fmt.Fprintf(w, "allow\t%s\n", a); err != nil {
			return err
		}
	}
	for _, a := range blocked {
		if _, err := fmt.Fprintf(w, "block\t%s\n", a); err != nil {
			return err
		}
	}
	return nil
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func runRetryCommand(w io.Writer, b inboxBackend, args []string) error {
	jsonOut, args := takeJSONFlag(args)
	if len(args) != 1 {
		return errors.New("usage: retry <message-id>")
	}
	out, err := b.Retry(args[0])
	if err != nil {
		return fmt.Errorf("retry: %w", err)
	}
	if jsonOut {
		return writeJSON(w, struct {
			MessageID string `json:"message_id"`
			ThreadID  string `json:"thread_id"`
			To        string `json:"to"`
		}{MessageID: out.MessageID, ThreadID: out.ThreadID, To: out.To})
	}
	_, err = fmt.Fprintf(w, "retried message %s to %s (thread %s)\n", out.MessageID, out.To, out.ThreadID)
	return err
}

type jsonScheduledMessage struct {
	ID       string `json:"id"`
	ThreadID string `json:"thread_id"`
	To       string `json:"to"`
	Subject  string `json:"subject"`
	SendAt   string `json:"send_at"`
	Attempts int    `json:"attempts"`
}

func runScheduleCommand(w io.Writer, b inboxBackend, args []string) error {
	jsonOut, args := takeJSONFlag(args)
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, err := io.WriteString(w, "usage: schedule list [--json] | schedule cancel <id> | schedule reschedule <id> \"YYYY-MM-DD HH:MM\"\n")
		return err
	}
	switch args[0] {
	case "list", "ls":
		items, err := b.Scheduled()
		if err != nil {
			return fmt.Errorf("schedule: %w", err)
		}
		if jsonOut {
			out := make([]jsonScheduledMessage, 0, len(items))
			for _, it := range items {
				out = append(out, jsonScheduledMessage{
					ID: it.ID, ThreadID: it.ThreadID, To: it.To, Subject: it.Subject,
					SendAt: it.SendAt.UTC().Format(time.RFC3339), Attempts: it.Attempts,
				})
			}
			return writeJSON(w, out)
		}
		if len(items) == 0 {
			_, err := io.WriteString(w, "no scheduled messages\n")
			return err
		}
		if _, err := fmt.Fprintf(w, "%-4s %-21s %-24s %s\n", "ID", "SEND AT (UTC)", "TO", "SUBJECT"); err != nil {
			return err
		}
		for _, it := range items {
			note := it.Subject
			if it.Attempts > 0 {
				note += " (retrying)"
			}
			if _, err := fmt.Fprintf(w, "%-4s %-21s %-24s %s\n", it.ID, it.SendAt.UTC().Format("2006-01-02 15:04 UTC"), it.To, note); err != nil {
				return err
			}
		}
		return nil
	case "cancel", "rm", "delete":
		if len(args) != 2 {
			return errors.New("usage: schedule cancel <id>")
		}
		if err := b.CancelScheduled(args[1]); err != nil {
			return fmt.Errorf("schedule cancel: %w", err)
		}
		if jsonOut {
			return writeJSON(w, struct {
				Cancelled string `json:"cancelled"`
			}{Cancelled: args[1]})
		}
		_, err := fmt.Fprintf(w, "cancelled scheduled message %s\n", args[1])
		return err
	case "reschedule", "move":
		if len(args) < 3 {
			return errors.New("usage: schedule reschedule <id> \"YYYY-MM-DD HH:MM\"")
		}
		when := strings.Join(args[2:], " ")
		sendAt, err := mail.ParseScheduleTime(when, time.Now())
		if err != nil {
			return fmt.Errorf("schedule reschedule: %w", err)
		}
		if err := b.Reschedule(args[1], sendAt); err != nil {
			return fmt.Errorf("schedule reschedule: %w", err)
		}
		if jsonOut {
			return writeJSON(w, struct {
				MessageID string `json:"message_id"`
				SendAt    string `json:"send_at"`
			}{MessageID: args[1], SendAt: sendAt.UTC().Format(time.RFC3339)})
		}
		_, err = fmt.Fprintf(w, "rescheduled message %s for %s\n", args[1], mail.FormatScheduleTime(sendAt))
		return err
	default:
		return fmt.Errorf("unknown schedule subcommand %q — try 'schedule list'", args[0])
	}
}

type jsonChatMessage struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	Kind      string `json:"kind"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
}

func jsonChatMessages(msgs []tui.ChatMessage) []jsonChatMessage {
	out := make([]jsonChatMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, jsonChatMessage{
			ID: m.ID, Username: m.Username, Kind: m.Kind, Body: m.Body,
			CreatedAt: m.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	return out
}

func runChatCommand(w io.Writer, b inboxBackend, args []string) error {
	jsonOut, args := takeJSONFlag(args)
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, err := io.WriteString(w, "usage: chat list|send <channel> <text>|log [channel]|who [channel]|export [channel] [--json]\n")
		return err
	}
	sub := args[0]
	switch sub {
	case "list":
		channels, err := b.ChatChannels()
		if err != nil {
			return fmt.Errorf("chat list: %w", err)
		}
		if jsonOut {
			type jsonChatChannel struct {
				Name         string `json:"name"`
				Kind         string `json:"kind"`
				Topic        string `json:"topic,omitempty"`
				Modes        string `json:"modes,omitempty"`
				MemberCount  int    `json:"member_count"`
				UnreadCount  int    `json:"unread_count"`
				MentionCount int    `json:"mention_count"`
			}
			out := make([]jsonChatChannel, 0, len(channels))
			for _, ch := range channels {
				out = append(out, jsonChatChannel{
					Name: ch.Name, Kind: ch.Kind, Topic: ch.Topic, Modes: ch.Modes,
					MemberCount: ch.MemberCount, UnreadCount: ch.UnreadCount, MentionCount: ch.MentionCount,
				})
			}
			return writeJSON(w, out)
		}
		for _, ch := range channels {
			if _, err := fmt.Fprintf(w, "%s\t%s\t%d members\t%d unread\t%d mentions\t%s\n",
				ch.Name, ch.Kind, ch.MemberCount, ch.UnreadCount, ch.MentionCount, ch.Topic); err != nil {
				return err
			}
		}
		return nil
	case "send":
		if len(args) < 3 {
			return errors.New("usage: chat send <channel> <text>")
		}
		channel := args[1]
		body := strings.TrimSpace(strings.Join(args[2:], " "))
		if body == "" {
			return errors.New("usage: chat send <channel> <text>")
		}
		if err := b.ChatSend(channel, "msg", body); err != nil {
			return fmt.Errorf("chat send: %w", err)
		}
		if jsonOut {
			return writeJSON(w, struct {
				Channel string `json:"channel"`
				Body    string `json:"body"`
				Sent    bool   `json:"sent"`
			}{Channel: channel, Body: body, Sent: true})
		}
		_, err := fmt.Fprintf(w, "sent to %s\n", channel)
		return err
	case "log", "export":
		channel := "#general"
		if len(args) > 1 {
			channel = args[1]
		}
		exp, err := b.ChatExport(channel)
		if err != nil {
			return fmt.Errorf("chat %s: %w", sub, err)
		}
		if jsonOut {
			return writeJSON(w, struct {
				Channel  string            `json:"channel"`
				Topic    string            `json:"topic"`
				Modes    string            `json:"modes"`
				Messages []jsonChatMessage `json:"messages"`
			}{Channel: exp.Channel, Topic: exp.Topic, Modes: exp.Modes, Messages: jsonChatMessages(exp.Messages)})
		}
		_, err = io.WriteString(w, tui.FormatChatExport(exp))
		return err
	case "who":
		channel := "#general"
		if len(args) > 1 {
			channel = args[1]
		}
		members, err := b.ChatWho(channel)
		if err != nil {
			return fmt.Errorf("chat who: %w", err)
		}
		if jsonOut {
			type jsonChatWho struct {
				Username string `json:"username"`
				Rank     int    `json:"rank"`
				Online   bool   `json:"online"`
				Idle     bool   `json:"idle"`
				Away     string `json:"away,omitempty"`
			}
			out := make([]jsonChatWho, 0, len(members))
			for _, m := range members {
				out = append(out, jsonChatWho{Username: m.Username, Rank: m.Rank, Online: m.Online, Idle: m.Idle, Away: m.Away})
			}
			return writeJSON(w, out)
		}
		for _, m := range members {
			status := "offline"
			switch {
			case m.Online && m.Idle:
				status = "idle"
			case m.Online:
				status = "online"
			}
			if m.Away != "" {
				status += " (away: " + m.Away + ")"
			}
			if _, err := fmt.Fprintf(w, "%s\t%s\t%s\n", m.Username, store.ChatRankPrefix(m.Rank), status); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown chat subcommand %q — try 'chat list', 'chat send', 'chat log', 'chat who', or 'chat export'", sub)
	}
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
			if mboxFromLine(line) {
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

// mboxFromLine reports whether a body line needs mboxrd quoting before it is
// written to an mbox stream.
func mboxFromLine(line string) bool {
	trimmed := line
	for strings.HasPrefix(trimmed, ">") {
		trimmed = trimmed[1:]
	}
	return strings.HasPrefix(trimmed, "From ")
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
