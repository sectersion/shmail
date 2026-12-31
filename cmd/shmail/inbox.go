package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sectersion/shmail/internal/config"
	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/resend"
	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
)

const (
	perUserDayLimit = 10
	perUserMinLimit = 3
)

var errNoResendKey = errors.New("Resend isn't configured on this server — set RESEND_API_KEY")

// inboxBackend implements tui.InboxBackend on top of the SQLite store.
type inboxBackend struct {
	st        *store.Store
	user      store.User
	cfg       config.Config
	sessionFP string
	mailer    *resend.Client
	limits    store.SendLimits
}

func (b inboxBackend) email() string { return b.user.Username + "@" + b.cfg.Domain }

func (b inboxBackend) LoadThreads(query string) ([]tui.Thread, error) {
	threads, err := b.st.SearchThreads(b.user.ID, query)
	if err != nil {
		return nil, err
	}
	msgs, err := b.st.ListUserMessages(b.user.ID)
	if err != nil {
		return nil, err
	}
	byThread := make(map[int64][]store.Message, len(threads))
	for _, m := range msgs {
		byThread[m.ThreadID] = append(byThread[m.ThreadID], m)
	}
	now := time.Now()
	out := make([]tui.Thread, 0, len(threads))
	for _, th := range threads {
		smsgs := byThread[th.ID]
		if len(smsgs) == 0 {
			continue
		}
		ut := tui.Thread{
			ID:      strconv.FormatInt(th.ID, 10),
			Subject: th.Subject,
			Time:    tui.FormatListTime(th.LastMessageAt, now),
			Unread:  th.UnreadCount > 0,
		}
		sent := true
		for _, m := range smsgs {
			if m.Direction == "in" {
				sent = false
				break
			}
		}
		if sent {
			ut.FromName = b.user.Username
			ut.FromEmail = b.email()
			if last := smsgs[len(smsgs)-1]; len(last.ToAddrs) > 0 {
				ut.To = strings.Join(last.ToAddrs, ", ")
			}
		} else {
			for i := len(smsgs) - 1; i >= 0; i-- {
				if smsgs[i].Direction == "in" {
					ut.FromName = smsgs[i].FromName
					ut.FromEmail = smsgs[i].FromAddr
					break
				}
			}
		}
		for _, m := range smsgs {
			ut.Messages = append(ut.Messages, tui.Message{
				ID:        strconv.FormatInt(m.ID, 10),
				FromName:  m.FromName,
				FromEmail: m.FromAddr,
				To:        strings.Join(m.ToAddrs, ", "),
				Date:      tui.FormatMessageTime(m.CreatedAt),
				Body:      m.BodyText,
				Status:    m.Status,
				Error:     m.ErrorText,
			})
		}
		out = append(out, ut)
	}
	return out, nil
}

func (b inboxBackend) SetThreadUnread(id string, unread bool) error {
	threadID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return fmt.Errorf("bad thread id %q: %w", id, err)
	}
	if unread {
		return b.st.MarkThreadUnread(threadID)
	}
	return b.st.MarkThreadRead(threadID)
}

func (b inboxBackend) MintInvite() (tui.InviteInfo, error) {
	if !b.user.IsOwner {
		return tui.InviteInfo{}, tui.ErrOwnerOnly
	}
	now := time.Now()
	for attempt := 0; attempt < 5; attempt++ {
		code, err := mail.MintInviteCode(rand.Reader)
		if err != nil {
			return tui.InviteInfo{}, fmt.Errorf("mint invite code: %w", err)
		}
		inv, err := b.st.CreateInvite(code, b.user.ID, now, mail.InviteTTL)
		if err == nil {
			return tui.InviteInfo{Code: inv.Code, Expires: inv.ExpiresAt}, nil
		}
		if errors.Is(err, store.ErrInviteExists) {
			continue
		}
		return tui.InviteInfo{}, fmt.Errorf("create invite: %w", err)
	}
	return tui.InviteInfo{}, errors.New("could not find a free invite code")
}

func (b inboxBackend) Keys() ([]tui.SSHKeyInfo, error) {
	keys, err := b.st.ListKeys(b.user.ID)
	if err != nil {
		return nil, err
	}
	out := make([]tui.SSHKeyInfo, 0, len(keys))
	for _, k := range keys {
		out = append(out, tui.SSHKeyInfo{
			Label:       k.Comment,
			Type:        keyTypeLabel(k.KeyType),
			Fingerprint: k.Fingerprint,
			Added:       k.CreatedAt,
			Current:     k.Fingerprint == b.sessionFP,
		})
	}
	return out, nil
}

// Send stores the message as queued and delivers it through Resend. The
// outbound From is always the signed-in user's own address.
func (b inboxBackend) Send(req tui.SendRequest) (tui.SendOutcome, error) {
	to := mail.NormalizeAddress(req.To)
	if err := mail.ValidateAddress(to); err != nil {
		return tui.SendOutcome{}, errors.New("that doesn't look like an email address")
	}
	subject := strings.TrimSpace(req.Subject)
	body := strings.TrimSpace(req.Body)
	if subject == "" {
		return tui.SendOutcome{}, errors.New("add a subject")
	}
	if body == "" {
		return tui.SendOutcome{}, errors.New("write a message first")
	}

	outReq := store.OutboundRequest{
		UserID:   b.user.ID,
		FromName: b.user.Username,
		FromAddr: b.email(),
		ToAddrs:  []string{to},
		Subject:  subject,
		BodyText: body,
	}
	if req.Mode == "reply" {
		tid, err := strconv.ParseInt(req.ThreadID, 10, 64)
		if err != nil {
			return tui.SendOutcome{}, errors.New("that thread is gone — try :refresh")
		}
		outReq.ThreadID = tid
		last, err := b.st.LastThreadMessage(b.user.ID, tid)
		switch {
		case err == nil:
			applyReplyHeaders(&outReq, last)
		case errors.Is(err, store.ErrNotFound):
			return tui.SendOutcome{}, errors.New("that thread is gone — try :refresh")
		default:
			return tui.SendOutcome{}, errors.New("couldn't load that thread — try :refresh")
		}
	}

	if !b.mailer.Configured() {
		return tui.SendOutcome{}, errNoResendKey
	}

	msg, th, err := b.st.ReserveOutbound(outReq, b.limits, time.Now())
	if err != nil {
		var rl *store.RateLimitError
		switch {
		case errors.As(err, &rl):
			return tui.SendOutcome{}, friendlySendErr(err)
		case errors.Is(err, store.ErrNotFound):
			return tui.SendOutcome{}, errors.New("that thread is gone — try :refresh")
		default:
			return tui.SendOutcome{}, errors.New("couldn't save your message — try again")
		}
	}
	out := tui.SendOutcome{
		MessageID: strconv.FormatInt(msg.ID, 10),
		ThreadID:  strconv.FormatInt(th.ID, 10),
		To:        to,
	}
	if err := b.deliver(context.Background(), msg, outReq); err != nil {
		return out, err
	}
	return out, nil
}

// Retry resends a failed outbound message, reusing its stored row.
func (b inboxBackend) Retry(messageID string) (tui.SendOutcome, error) {
	id, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return tui.SendOutcome{}, errors.New("that message can't be retried — try :refresh")
	}
	if !b.mailer.Configured() {
		return tui.SendOutcome{MessageID: messageID}, errNoResendKey
	}
	m, err := b.st.ReserveRetry(id, b.user.ID, b.limits, time.Now())
	if err != nil {
		var rl *store.RateLimitError
		switch {
		case errors.As(err, &rl):
			return tui.SendOutcome{MessageID: messageID}, friendlySendErr(err)
		case errors.Is(err, store.ErrNotFound):
			return tui.SendOutcome{}, errors.New("that message can't be retried — try :refresh")
		default:
			return tui.SendOutcome{}, errors.New("couldn't retry that message — try again")
		}
	}
	out := tui.SendOutcome{
		MessageID: strconv.FormatInt(m.ID, 10),
		ThreadID:  strconv.FormatInt(m.ThreadID, 10),
		To:        strings.Join(m.ToAddrs, ", "),
	}
	req := store.OutboundRequest{
		UserID:    b.user.ID,
		FromName:  b.user.Username,
		FromAddr:  b.email(),
		ThreadID:  m.ThreadID,
		ToAddrs:   m.ToAddrs,
		CCAddrs:   m.CCAddrs,
		Subject:   m.Subject,
		BodyText:  m.BodyText,
		MessageID: m.MessageIDHeader,
		InReplyTo: m.InReplyTo,
		Refs:      m.Refs,
	}
	if err := b.deliver(context.Background(), m, req); err != nil {
		return out, err
	}
	return out, nil
}

// deliver hands a reserved message to Resend and records the result on it.
func (b inboxBackend) deliver(ctx context.Context, msg store.Message, req store.OutboundRequest) error {
	payload := resend.SendRequest{
		From:    mail.FormatAddress(req.FromName, req.FromAddr),
		To:      req.ToAddrs,
		CC:      req.CCAddrs,
		Subject: req.Subject,
		Text:    req.BodyText,
	}
	if req.InReplyTo != "" || req.Refs != "" {
		payload.Headers = map[string]string{}
		if req.InReplyTo != "" {
			payload.Headers["In-Reply-To"] = req.InReplyTo
		}
		if req.Refs != "" {
			payload.Headers["References"] = req.Refs
		}
	}
	res, err := b.mailer.Send(ctx, payload)
	if err != nil {
		friendly := friendlySendErr(err)
		if uerr := b.st.UpdateOutbound(msg.ID, "failed", "", "", friendly.Error()); uerr != nil {
			slog.Default().Error("record failed outbound", "message_id", msg.ID, "err", uerr)
		}
		return friendly
	}
	messageID := res.MessageID
	if messageID == "" && res.ID != "" {
		messageID = b.lookupMessageID(ctx, res.ID)
	}
	if uerr := b.st.UpdateOutbound(msg.ID, "sent", res.ID, messageID, ""); uerr != nil {
		slog.Default().Error("record sent outbound", "message_id", msg.ID, "resend_id", res.ID, "err", uerr)
	}
	return nil
}

// lookupMessageID asks Resend for the RFC Message-ID it assigned. The send
// response only carries the email id and the Message-ID can take a moment to
// appear, so a few short retries keep replies threaded by header.
func (b inboxBackend) lookupMessageID(ctx context.Context, resendID string) string {
	for attempt := 0; attempt < 5; attempt++ {
		mid, err := b.mailer.MessageID(ctx, resendID)
		if err == nil && mid != "" {
			return mid
		}
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(200 * time.Millisecond):
		}
	}
	slog.Default().Warn("resend message id not available after send", "resend_id", resendID)
	return ""
}

// applyReplyHeaders threads a reply under the newest message in its thread.
func applyReplyHeaders(req *store.OutboundRequest, last store.Message) {
	h := strings.TrimSpace(last.MessageIDHeader)
	if h == "" {
		return
	}
	if !strings.HasPrefix(h, "<") {
		h = "<" + h
	}
	if !strings.HasSuffix(h, ">") {
		h += ">"
	}
	req.InReplyTo = h
	refs := strings.TrimSpace(last.Refs)
	switch {
	case refs == "":
		req.Refs = h
	case strings.Contains(refs, h):
		req.Refs = refs
	default:
		req.Refs = refs + " " + h
	}
}

// friendlySendErr turns store and Resend failures into one-line messages a
// person can act on in the compose modal or a toast.
func friendlySendErr(err error) error {
	var rl *store.RateLimitError
	if errors.As(err, &rl) {
		switch rl.Scope {
		case "user-day":
			return fmt.Errorf("you've hit today's send limit (%d/day) — try again after 00:00 UTC", rl.Limit)
		case "user-minute":
			secs := int((rl.RetryAfter + time.Second - 1) / time.Second)
			if secs < 1 {
				secs = 1
			}
			return fmt.Errorf("slow down — max %d sends per minute, try again in %ds", rl.Limit, secs)
		case "global-day":
			return errors.New("Resend daily limit reached — try again after 00:00 UTC")
		}
	}
	if errors.Is(err, resend.ErrNoAPIKey) {
		return errNoResendKey
	}
	var ae *resend.APIError
	if errors.As(err, &ae) {
		switch {
		case ae.Name == "daily_quota_exceeded":
			return errors.New("Resend daily limit reached — try again after 00:00 UTC")
		case ae.Name == "monthly_quota_exceeded":
			return errors.New("Resend monthly limit reached — sending resumes next month")
		case ae.StatusCode == http.StatusTooManyRequests || ae.Name == "rate_limit_exceeded":
			return errors.New("Resend is rate limiting sends — try again in a moment")
		case ae.StatusCode == http.StatusUnauthorized || ae.StatusCode == http.StatusForbidden:
			return errors.New("Resend rejected the API key — check RESEND_API_KEY")
		case ae.StatusCode >= 500:
			return errors.New("Resend had a server error — try again in a moment")
		default:
			return errors.New("Resend rejected the message — check the recipient address")
		}
	}
	return errors.New("couldn't reach Resend — try again")
}

func keyTypeLabel(t string) string {
	t = strings.TrimPrefix(t, "ssh-")
	if strings.HasPrefix(t, "ecdsa-sha2-") {
		return "ecdsa"
	}
	return t
}

func shortFingerprint(fp string) string {
	if len(fp) <= 20 {
		return fp
	}
	return fp[:13] + "…" + fp[len(fp)-4:]
}
