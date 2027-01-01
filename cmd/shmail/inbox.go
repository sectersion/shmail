package main

import (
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
	"github.com/sectersion/shmail/internal/presence"
	"github.com/sectersion/shmail/internal/resend"
	"github.com/sectersion/shmail/internal/spam"
	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
)

const (
	perUserDayLimit         = 10
	perUserMinLimit         = 3
	maxRecipientsPerMessage = 10
)

var errNoResendKey = errors.New("Resend isn't configured on this server — set RESEND_API_KEY")

// inboxBackend implements tui.InboxBackend on top of the SQLite store.
type inboxBackend struct {
	st        *store.Store
	user      store.User
	cfg       config.Config
	sessionFP string
	presence  *presence.Registry
	sessionID string
	mailer    *resend.Client
	limits    store.SendLimits
}

// TouchPresence records interactive activity for the live session.
func (b inboxBackend) TouchPresence() {
	if b.presence != nil && b.sessionID != "" {
		b.presence.Touch(b.sessionID)
	}
}

func (b inboxBackend) email() string { return b.user.Username + "@" + b.cfg.Domain }

func (b inboxBackend) Port() string { return sshPortFromAddr(b.cfg.SSHAddr) }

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
	loc := time.Local
	if settings, err := b.st.GetUserSettings(b.user.ID); err == nil && settings.Timezone != "" {
		if l, err := time.LoadLocation(settings.Timezone); err == nil {
			loc = l
		}
	}
	now := time.Now()
	out := make([]tui.Thread, 0, len(threads))
	for _, th := range threads {
		smsgs := byThread[th.ID]
		if len(smsgs) == 0 {
			continue
		}
		ut := tui.Thread{
			ID:           strconv.FormatInt(th.ID, 10),
			Subject:      th.Subject,
			Time:         tui.FormatListTimeIn(th.LastMessageAt, now, loc),
			Unread:       th.UnreadCount > 0,
			UnreadCount:  th.UnreadCount,
			IsSpam:       th.IsSpam,
			MatchSnippet: mail.Snippet(th.MatchSnippet, 92),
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
			last := smsgs[len(smsgs)-1]
			if last.FromName != "" {
				ut.FromName = last.FromName
			}
			if len(last.ToAddrs) > 0 {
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
				ID:            strconv.FormatInt(m.ID, 10),
				FromName:      m.FromName,
				FromEmail:     m.FromAddr,
				To:            strings.Join(m.ToAddrs, ", "),
				CC:            strings.Join(m.CCAddrs, ", "),
				BCC:           strings.Join(m.BCCAddrs, ", "),
				Date:          tui.FormatMessageTimeIn(m.CreatedAt, loc),
				Body:          m.BodyText,
				Status:        m.Status,
				Error:         m.ErrorText,
				Delivery:      m.DeliveryStatus,
				DeliveryError: m.DeliveryError,
				Raw:           rawMessageText(m, loc),
				SpamScore:     m.SpamScore,
				SpamReason:    m.SpamReason,
				ScheduledAt:   m.ScheduledAt,
				Unread:        m.Direction == "in" && m.ReadAt.IsZero(),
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
		return b.st.MarkThreadUnread(b.user.ID, threadID)
	}
	return b.st.MarkThreadRead(b.user.ID, threadID)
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
		info := tui.SSHKeyInfo{
			ID:          strconv.FormatInt(k.ID, 10),
			Label:       k.Comment,
			Type:        keyTypeLabel(k.KeyType),
			Fingerprint: k.Fingerprint,
			Added:       k.CreatedAt,
			Current:     k.Fingerprint == b.sessionFP,
		}
		if k.LastUsedAt != nil {
			info.LastUsed = *k.LastUsedAt
		}
		out = append(out, info)
	}
	return out, nil
}

// buildOutboundRequest validates a compose/send request and builds the stored
// outbound message, applying the user's signature and reply threading headers.
func (b inboxBackend) buildOutboundRequest(req tui.SendRequest) (store.OutboundRequest, []string, error) {
	toAddrs, err := parseRecipientField(req.To)
	if err != nil {
		return store.OutboundRequest{}, nil, err
	}
	if len(toAddrs) == 0 {
		return store.OutboundRequest{}, nil, errors.New("add a recipient")
	}
	ccAddrs, err := parseRecipientField(req.CC)
	if err != nil {
		return store.OutboundRequest{}, nil, errors.New("Cc: " + err.Error())
	}
	bccAddrs, err := parseRecipientField(req.BCC)
	if err != nil {
		return store.OutboundRequest{}, nil, errors.New("Bcc: " + err.Error())
	}
	if total := len(toAddrs) + len(ccAddrs) + len(bccAddrs); total > maxRecipientsPerMessage {
		return store.OutboundRequest{}, nil, fmt.Errorf("too many recipients — max %d per message", maxRecipientsPerMessage)
	}
	subject := strings.TrimSpace(mail.SanitizeHeader(req.Subject))
	body := strings.TrimSpace(mail.SanitizeText(req.Body))
	if subject == "" {
		return store.OutboundRequest{}, nil, errors.New("add a subject")
	}
	if body == "" {
		return store.OutboundRequest{}, nil, errors.New("write a message first")
	}
	settings, err := b.st.GetUserSettings(b.user.ID)
	if err != nil {
		return store.OutboundRequest{}, nil, errors.New("couldn't load account settings right now — try again")
	}
	fromName := mail.SanitizeHeader(settings.DisplayName)
	if fromName == "" {
		fromName = b.user.Username
	}
	if settings.Signature != "" {
		body += "\n\n-- \n" + settings.Signature
	}

	outReq := store.OutboundRequest{
		UserID:   b.user.ID,
		FromName: fromName,
		FromAddr: b.email(),
		ToAddrs:  toAddrs,
		CCAddrs:  ccAddrs,
		BCCAddrs: bccAddrs,
		Subject:  subject,
		BodyText: body,
	}
	if req.Mode == "reply" || req.Mode == "reply-all" {
		tid, err := strconv.ParseInt(req.ThreadID, 10, 64)
		if err != nil {
			return store.OutboundRequest{}, nil, errors.New("that thread is gone — try :refresh")
		}
		outReq.ThreadID = tid
		last, err := b.st.LastThreadMessage(b.user.ID, tid)
		switch {
		case err == nil:
			applyReplyHeaders(&outReq, last)
		case errors.Is(err, store.ErrNotFound):
			return store.OutboundRequest{}, nil, errors.New("that thread is gone — try :refresh")
		default:
			return store.OutboundRequest{}, nil, errors.New("couldn't load that thread — try :refresh")
		}
	}
	return outReq, toAddrs, nil
}

// SetMessageUnread persists one inbound message's read/unread marker and
// keeps the thread's unread count in sync.
func (b inboxBackend) SetMessageUnread(threadID, messageID string, unread bool) error {
	tid, err := strconv.ParseInt(threadID, 10, 64)
	if err != nil {
		return errors.New("that message can't be updated — try :refresh")
	}
	mid, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return errors.New("that message can't be updated — try :refresh")
	}
	gotThread, _, err := b.st.SetMessageRead(b.user.ID, mid, !unread)
	if err != nil || gotThread != tid {
		return errors.New("that message can't be updated — try :refresh")
	}
	return nil
}

// Send stores the message as queued and delivers it through Resend. The
// outbound From is always the signed-in user's own address.
func (b inboxBackend) Send(req tui.SendRequest) (tui.SendOutcome, error) {
	outReq, toAddrs, err := b.buildOutboundRequest(req)
	if err != nil {
		return tui.SendOutcome{}, err
	}
	if !b.mailer.Configured() {
		return tui.SendOutcome{}, errNoResendKey
	}

	now := time.Now()
	msg, th, err := b.st.ReserveOutbound(outReq, b.limits, now)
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
		To:        strings.Join(toAddrs, ", "),
	}
	queued, err := b.attemptDelivery(msg, now)
	if err != nil {
		return out, err
	}
	if queued {
		out.Queued = true
	}
	return out, nil
}

// ScheduleSend stores a message for the background worker to send at sendAt.
func (b inboxBackend) ScheduleSend(req tui.SendRequest, sendAt time.Time) (tui.SendOutcome, error) {
	outReq, toAddrs, err := b.buildOutboundRequest(req)
	if err != nil {
		return tui.SendOutcome{}, err
	}
	if !b.mailer.Configured() {
		return tui.SendOutcome{}, errNoResendKey
	}
	now := time.Now()
	sendAt = sendAt.UTC().Truncate(time.Second)
	if !sendAt.After(now) {
		return tui.SendOutcome{}, errors.New("pick a time in the future (UTC)")
	}
	msg, th, err := b.st.ReserveScheduledOutbound(outReq, b.limits, now, sendAt)
	if err != nil {
		var rl *store.RateLimitError
		switch {
		case errors.As(err, &rl):
			return tui.SendOutcome{}, friendlyScheduleErr(err)
		case errors.Is(err, store.ErrNotFound):
			return tui.SendOutcome{}, errors.New("that thread is gone — try :refresh")
		default:
			return tui.SendOutcome{}, errors.New("couldn't schedule your message — try again")
		}
	}
	return tui.SendOutcome{
		MessageID: strconv.FormatInt(msg.ID, 10),
		ThreadID:  strconv.FormatInt(th.ID, 10),
		To:        strings.Join(toAddrs, ", "),
	}, nil
}

// Scheduled lists the account's pending scheduled messages.
func (b inboxBackend) Scheduled() ([]tui.ScheduledMessageInfo, error) {
	msgs, err := b.st.ListScheduledOutbound(b.user.ID)
	if err != nil {
		return nil, errors.New("couldn't load scheduled messages — try again")
	}
	out := make([]tui.ScheduledMessageInfo, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, tui.ScheduledMessageInfo{
			ID:       strconv.FormatInt(m.ID, 10),
			ThreadID: strconv.FormatInt(m.ThreadID, 10),
			To:       strings.Join(m.ToAddrs, ", "),
			Subject:  m.Subject,
			SendAt:   m.ScheduledAt,
			Attempts: m.Attempts,
		})
	}
	return out, nil
}

// CancelScheduled removes an unattempted scheduled message.
func (b inboxBackend) CancelScheduled(messageID string) error {
	id, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return errors.New("that scheduled message can't be changed — try :scheduled")
	}
	if err := b.st.CancelScheduledOutbound(id, b.user.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("that scheduled message can't be cancelled — it's already sending or gone")
		}
		return errors.New("couldn't cancel that scheduled message — try again")
	}
	return nil
}

// Reschedule moves an unattempted scheduled message to a new send time.
func (b inboxBackend) Reschedule(messageID string, sendAt time.Time) error {
	id, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return errors.New("that scheduled message can't be changed — try :scheduled")
	}
	now := time.Now()
	sendAt = sendAt.UTC().Truncate(time.Second)
	if !sendAt.After(now) {
		return errors.New("pick a time in the future (UTC)")
	}
	if _, err := b.st.RescheduleScheduledOutbound(id, b.user.ID, b.limits, now, sendAt); err != nil {
		var rl *store.RateLimitError
		switch {
		case errors.As(err, &rl):
			return friendlyScheduleErr(err)
		case errors.Is(err, store.ErrNotFound):
			return errors.New("that scheduled message can't be changed — it's already sending or gone")
		default:
			return errors.New("couldn't reschedule that message — try again")
		}
	}
	return nil
}

// friendlyScheduleErr explains why a scheduled send slot is unavailable.
func friendlyScheduleErr(err error) error {
	var rl *store.RateLimitError
	if errors.As(err, &rl) {
		switch rl.Scope {
		case "user-day":
			return fmt.Errorf("you've already scheduled %d messages for that day — pick another time", rl.Limit)
		case "user-minute":
			return errors.New("that minute is full — pick another time")
		case "global-day":
			return errors.New("the server's send budget is full for that day — pick another time")
		}
	}
	return friendlySendErr(err)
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
	now := time.Now()
	m, err := b.st.ReserveRetry(id, b.user.ID, b.limits, now)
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
	queued, err := b.attemptDelivery(m, now)
	if err != nil {
		return out, err
	}
	if queued {
		out.Queued = true
	}
	return out, nil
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

// rawMessageText renders the stored headers and body text for :raw.
func rawMessageText(m store.Message, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	var b strings.Builder
	add := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			b.WriteString(k + ": " + v + "\n")
		}
	}
	add("From", mail.FormatAddress(m.FromName, m.FromAddr))
	add("To", strings.Join(m.ToAddrs, ", "))
	add("Cc", strings.Join(m.CCAddrs, ", "))
	add("Bcc", strings.Join(m.BCCAddrs, ", "))
	add("Subject", m.Subject)
	add("Date", m.CreatedAt.In(loc).Format(time.RFC1123Z))
	add("Message-ID", m.MessageIDHeader)
	add("In-Reply-To", m.InReplyTo)
	add("References", m.Refs)
	add("Status", m.Status)
	if m.DeliveryStatus != "" {
		delivery := m.DeliveryStatus
		if m.DeliveryError != "" {
			delivery += " — " + m.DeliveryError
		}
		add("Delivery", delivery)
	}
	add("Resend-ID", m.ResendID)
	add("Error", m.ErrorText)
	if m.SpamScore > 0 || m.IsSpam {
		spamLine := fmt.Sprintf("score %d", m.SpamScore)
		if m.SpamReason != "" {
			spamLine += " — " + m.SpamReason
		}
		add("Spam", spamLine)
	}
	if strings.TrimSpace(m.BodyText) != "" {
		b.WriteString("\n" + m.BodyText)
	}
	return strings.TrimRight(b.String(), "\n")
}

// parseRecipientField parses a comma-separated address list from compose,
// normalizes every address, and rejects anything malformed.
func parseRecipientField(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	addrs, err := mail.SplitAddressList(raw)
	if err != nil {
		return nil, errors.New("that doesn't look like an email address")
	}
	out := make([]string, 0, len(addrs))
	seen := make(map[string]bool, len(addrs))
	for _, a := range addrs {
		addr := mail.NormalizeAddress(a.Addr)
		if err := mail.ValidateAddress(addr); err != nil {
			return nil, errors.New("that doesn't look like an email address")
		}
		if seen[addr] {
			continue
		}
		seen[addr] = true
		out = append(out, addr)
	}
	if len(out) == 0 {
		return nil, errors.New("that doesn't look like an email address")
	}
	if len(out) > maxRecipientsPerMessage {
		return nil, fmt.Errorf("too many recipients — max %d per message", maxRecipientsPerMessage)
	}
	return out, nil
}

// BlockSender adds or removes an address or domain from the signed-in user's
// blocked list.
func (b inboxBackend) BlockSender(addr string, blocked bool) error {
	invalid := func(err error) bool {
		return errors.Is(err, mail.ErrAddressInvalid) || strings.Contains(err.Error(), "invalid email address")
	}
	if blocked {
		if err := b.st.BlockSender(b.user.ID, addr, time.Now()); err != nil {
			if invalid(err) {
				return errors.New("that doesn't look like an email address or domain")
			}
			return errors.New("couldn't block that sender — try again")
		}
		return nil
	}
	if err := b.st.UnblockSender(b.user.ID, addr); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("that sender isn't blocked")
		}
		if invalid(err) {
			return errors.New("that doesn't look like an email address or domain")
		}
		return errors.New("couldn't unblock that sender — try again")
	}
	return nil
}

func draftInfoFromStore(d store.Draft) tui.DraftInfo {
	return tui.DraftInfo{
		ID:       strconv.FormatInt(d.ID, 10),
		Mode:     d.Mode,
		ThreadID: strconv.FormatInt(d.ThreadID, 10),
		To:       d.To,
		CC:       d.CC,
		BCC:      d.BCC,
		Subject:  d.Subject,
		Body:     d.Body,
		Updated:  d.UpdatedAt,
	}
}

// SaveDraft creates or updates a compose draft for the signed-in user.
func (b inboxBackend) SaveDraft(d tui.DraftInfo) (tui.DraftInfo, error) {
	var id int64
	if d.ID != "" {
		parsed, err := strconv.ParseInt(d.ID, 10, 64)
		if err != nil {
			return tui.DraftInfo{}, errors.New("that draft is gone — try again")
		}
		id = parsed
	}
	var threadID int64
	if d.ThreadID != "" {
		if parsed, err := strconv.ParseInt(d.ThreadID, 10, 64); err == nil {
			threadID = parsed
		}
	}
	draft := store.Draft{
		ID:       id,
		UserID:   b.user.ID,
		ThreadID: threadID,
		Mode:     d.Mode,
		To:       d.To,
		CC:       d.CC,
		BCC:      d.BCC,
		Subject:  d.Subject,
		Body:     d.Body,
	}
	saved, err := b.st.SaveDraft(draft, time.Now())
	if errors.Is(err, store.ErrNotFound) && id != 0 {
		// The draft was deleted elsewhere; save it as a fresh one.
		draft.ID = 0
		saved, err = b.st.SaveDraft(draft, time.Now())
	}
	if err != nil {
		return tui.DraftInfo{}, errors.New("couldn't save draft")
	}
	return draftInfoFromStore(saved), nil
}

// ListDrafts returns the signed-in user's saved drafts, newest first.
func (b inboxBackend) ListDrafts() ([]tui.DraftInfo, error) {
	drafts, err := b.st.ListDrafts(b.user.ID)
	if err != nil {
		return nil, err
	}
	out := make([]tui.DraftInfo, 0, len(drafts))
	for _, d := range drafts {
		out = append(out, draftInfoFromStore(d))
	}
	return out, nil
}

// DeleteDraft removes a saved draft by its id.
func (b inboxBackend) DeleteDraft(id string) error {
	draftID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return errors.New("that draft is already gone")
	}
	if err := b.st.DeleteDraft(b.user.ID, draftID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("that draft is already gone")
		}
		return errors.New("couldn't delete that draft — try again")
	}
	return nil
}

// SetThreadSpam marks or unmarks a conversation as spam and trains the user's
// classifier with its tokens.
func (b inboxBackend) SetThreadSpam(id string, isSpam bool) error {
	threadID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return errors.New("that conversation is gone — try :refresh")
	}
	if err := b.st.SetThreadSpam(b.user.ID, threadID, isSpam); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("that conversation is gone — try :refresh")
		}
		return errors.New("couldn't update spam state — try again")
	}
	msgs, err := b.st.ListThreadMessages(b.user.ID, threadID)
	if err != nil {
		return nil
	}
	var tokens []string
	for _, m := range msgs {
		if m.Direction != "in" {
			continue
		}
		tokens = append(tokens, spam.Tokens(m.FromAddr, m.Subject, m.BodyText)...)
	}
	if err := b.st.TrainSpamTokens(b.user.ID, tokens, isSpam); err != nil {
		slog.Default().Warn("train spam tokens failed", "user", b.user.Username, "thread_id", threadID, "err", err)
	}
	return nil
}

// DeleteThread permanently deletes a conversation owned by the user.
func (b inboxBackend) DeleteThread(id string) error {
	threadID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return errors.New("that conversation is gone — try :refresh")
	}
	if err := b.st.DeleteThread(b.user.ID, threadID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("that conversation is already gone")
		}
		return errors.New("couldn't delete that conversation — try again")
	}
	return nil
}

// AllowSender adds or removes an address or domain from the user's allowlist.
func (b inboxBackend) AllowSender(addr string, allow bool) error {
	if allow {
		if err := b.st.AllowSender(b.user.ID, addr, time.Now()); err != nil {
			if errors.Is(err, mail.ErrAddressInvalid) || strings.Contains(err.Error(), "invalid email address") {
				return errors.New("that doesn't look like an email address or domain")
			}
			return errors.New("couldn't allow that sender — try again")
		}
		return nil
	}
	if err := b.st.UnallowSender(b.user.ID, addr); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("that sender isn't on the allowlist")
		}
		if errors.Is(err, mail.ErrAddressInvalid) || strings.Contains(err.Error(), "invalid email address") {
			return errors.New("that doesn't look like an email address or domain")
		}
		return errors.New("couldn't unallow that sender — try again")
	}
	return nil
}

// SpamCount returns how many hidden spam threads the account has.
func (b inboxBackend) SpamCount() (int, error) {
	return b.st.SpamCount(b.user.ID)
}

// DraftRevisions lists a draft's previous versions, newest first.
func (b inboxBackend) DraftRevisions(draftID string) ([]tui.DraftRevisionInfo, error) {
	id, err := strconv.ParseInt(draftID, 10, 64)
	if err != nil {
		return nil, errors.New("that draft is already gone")
	}
	if _, err := b.st.GetDraft(b.user.ID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, errors.New("that draft is already gone")
		}
		return nil, errors.New("couldn't load draft history — try again")
	}
	revisions, err := b.st.ListDraftRevisions(b.user.ID, id)
	if err != nil {
		return nil, errors.New("couldn't load draft history — try again")
	}
	out := make([]tui.DraftRevisionInfo, 0, len(revisions))
	for _, rev := range revisions {
		threadID := ""
		if rev.ThreadID != 0 {
			threadID = strconv.FormatInt(rev.ThreadID, 10)
		}
		out = append(out, tui.DraftRevisionInfo{
			ID: strconv.FormatInt(rev.ID, 10), DraftID: draftID, Mode: rev.Mode, ThreadID: threadID,
			To: rev.To, CC: rev.CC, BCC: rev.BCC, Subject: rev.Subject, Body: rev.Body, SavedAt: rev.SavedAt,
		})
	}
	return out, nil
}

// RestoreDraftRevision restores one previous version into the draft.
func (b inboxBackend) RestoreDraftRevision(draftID, revisionID string) (tui.DraftInfo, error) {
	did, err := strconv.ParseInt(draftID, 10, 64)
	if err != nil {
		return tui.DraftInfo{}, errors.New("that draft is already gone")
	}
	rid, err := strconv.ParseInt(revisionID, 10, 64)
	if err != nil {
		return tui.DraftInfo{}, errors.New("that draft version is already gone")
	}
	draft, err := b.st.RestoreDraftRevision(b.user.ID, did, rid, time.Now())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return tui.DraftInfo{}, errors.New("that draft version is already gone")
		}
		return tui.DraftInfo{}, errors.New("couldn't restore that draft version — try again")
	}
	return draftInfoFromStore(draft), nil
}

// DeleteDraftRevision removes one previous version of a draft.
func (b inboxBackend) DeleteDraftRevision(draftID, revisionID string) error {
	did, err := strconv.ParseInt(draftID, 10, 64)
	if err != nil {
		return errors.New("that draft is already gone")
	}
	rid, err := strconv.ParseInt(revisionID, 10, 64)
	if err != nil {
		return errors.New("that draft version is already gone")
	}
	if err := b.st.DeleteDraftRevision(b.user.ID, did, rid); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("that draft version is already gone")
		}
		return errors.New("couldn't delete that draft version — try again")
	}
	return nil
}

// Sessions lists the signed-in account's live SSH sessions, marking this one.
func (b inboxBackend) Sessions() ([]tui.SessionInfo, error) {
	if b.presence == nil {
		return nil, nil
	}
	infos := b.presence.List()
	out := make([]tui.SessionInfo, 0, len(infos))
	for _, info := range infos {
		if info.Username != b.user.Username {
			continue
		}
		out = append(out, tui.SessionInfo{
			ID:          info.ID,
			Remote:      info.RemoteAddr,
			Fingerprint: info.Fingerprint,
			Channel:     info.ChatChannel,
			Away:        info.Away,
			ConnectedAt: info.ConnectedAt,
			LastActive:  info.LastActive,
			Idle:        info.Idle,
			IdleFor:     info.IdleFor,
			Current:     info.ID == b.sessionID,
		})
	}
	return out, nil
}

// RevokeSession disconnects another live SSH session owned by the account.
func (b inboxBackend) RevokeSession(id string) error {
	if b.presence == nil {
		return errors.New("session registry is unavailable")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("that session already ended")
	}
	if id == b.sessionID {
		return errors.New("can't disconnect your current session — close this SSH client instead")
	}
	found := false
	for _, info := range b.presence.List() {
		if info.ID != id {
			continue
		}
		if info.Username != b.user.Username {
			return errors.New("that session belongs to another account")
		}
		found = true
		break
	}
	if !found || !b.presence.Revoke(id) {
		return errors.New("that session already ended")
	}
	return nil
}

// ComposeTemplates returns the account's reusable compose bodies.
func (b inboxBackend) ComposeTemplates() ([]tui.ComposeTemplateInfo, error) {
	templates, err := b.st.ListComposeTemplates(b.user.ID)
	if err != nil {
		return nil, errors.New("couldn't load templates — try again")
	}
	out := make([]tui.ComposeTemplateInfo, 0, len(templates))
	for _, tpl := range templates {
		out = append(out, tui.ComposeTemplateInfo{Name: tpl.Name, Body: tpl.Body})
	}
	return out, nil
}

// SaveComposeTemplate stores a sanitized reusable compose body.
func (b inboxBackend) SaveComposeTemplate(name, body string) error {
	name = strings.TrimSpace(name)
	body = strings.TrimSpace(mail.SanitizeText(body))
	if name == "" {
		return errors.New("give the template a name")
	}
	if len(name) > 40 {
		return errors.New("template name is too long (max 40 characters)")
	}
	if body == "" {
		return errors.New("write a template body first")
	}
	if len(body) > 8000 {
		return errors.New("template body is too long (max 8000 characters)")
	}
	if err := b.st.SaveComposeTemplate(b.user.ID, name, body, time.Now()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("account not found — reconnect and try again")
		}
		if strings.Contains(err.Error(), "too long") || strings.Contains(err.Error(), "required") {
			return err
		}
		return errors.New("couldn't save that template — try again")
	}
	return nil
}

// DeleteComposeTemplate removes a named compose template from the account.
func (b inboxBackend) DeleteComposeTemplate(name string) error {
	if err := b.st.DeleteComposeTemplate(b.user.ID, name); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("that template is already gone")
		}
		return errors.New("couldn't delete that template — try again")
	}
	return nil
}

// SearchHistory returns the account's recent search queries, newest first.
func (b inboxBackend) SearchHistory() ([]string, error) {
	history, err := b.st.SearchHistory(b.user.ID, store.MaxSearchHistory)
	if err != nil {
		return nil, errors.New("couldn't load search history — try again")
	}
	return history, nil
}

// RecordSearch remembers a submitted query for the account.
func (b inboxBackend) RecordSearch(query string) error {
	if err := b.st.RecordSearch(b.user.ID, query, time.Now()); err != nil {
		return errors.New("couldn't save search history — try again")
	}
	return nil
}

// SavedSearches returns the account's named search queries.
func (b inboxBackend) SavedSearches() ([]tui.SavedSearchInfo, error) {
	saved, err := b.st.ListSavedSearches(b.user.ID)
	if err != nil {
		return nil, errors.New("couldn't load saved searches — try again")
	}
	out := make([]tui.SavedSearchInfo, 0, len(saved))
	for _, ss := range saved {
		out = append(out, tui.SavedSearchInfo{Name: ss.Name, Query: ss.Query})
	}
	return out, nil
}

// SaveSearch stores or replaces a named search query for the account.
func (b inboxBackend) SaveSearch(name, query string) error {
	name = strings.TrimSpace(name)
	query = strings.TrimSpace(query)
	if name == "" {
		return errors.New("give the saved search a name")
	}
	if len(name) > 40 {
		return errors.New("search name is too long (max 40 characters)")
	}
	if query == "" {
		return errors.New("search for something first, then :save-search <name>")
	}
	if err := b.st.SaveSearch(b.user.ID, name, query, time.Now()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("account not found — reconnect and try again")
		}
		if strings.Contains(err.Error(), "too long") || strings.Contains(err.Error(), "required") {
			return err
		}
		return errors.New("couldn't save that search — try again")
	}
	return nil
}

// DeleteSavedSearch removes a named search query from the account.
func (b inboxBackend) DeleteSavedSearch(name string) error {
	if err := b.st.DeleteSavedSearch(b.user.ID, name); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("that saved search is already gone")
		}
		return errors.New("couldn't delete that saved search — try again")
	}
	return nil
}

// Rules returns the account's allowlist and blocklist entries.
func (b inboxBackend) Rules() ([]string, []string, error) {
	allowed, err := b.st.ListAllowedSenders(b.user.ID)
	if err != nil {
		return nil, nil, err
	}
	blocked, err := b.st.ListBlockedSenders(b.user.ID)
	if err != nil {
		return nil, nil, err
	}
	return allowed, blocked, nil
}

// MarkAllRead clears every unread count for the signed-in user.
func (b inboxBackend) MarkAllRead() error {
	if err := b.st.MarkAllThreadsRead(b.user.ID); err != nil {
		return err
	}
	return nil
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
