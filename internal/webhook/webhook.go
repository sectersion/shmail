// Package webhook is the only HTTP surface in shmail: Resend's email.received
// webhook. It verifies the Svix signature, fetches the received message body,
// dedupes on the Resend email id, and stores the mail in the recipient's inbox.
package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/resend"
	"github.com/sectersion/shmail/internal/spam"
	"github.com/sectersion/shmail/internal/store"
)

const (
	maxBodyBytes    = 1 << 20
	webhookPathHint = "POST /webhooks/resend"
)

// Fetcher retrieves a received email's content from Resend.
type Fetcher interface {
	Configured() bool
	FetchReceived(ctx context.Context, id string) (resend.ReceivedEmail, error)
}

// Config wires the webhook handler to the store and Resend.
type Config struct {
	Store  *store.Store
	Mailer Fetcher
	Secret string
	Domain string
	Logger *slog.Logger
	Now    func() time.Time
}

// Handler serves the Resend email.received webhook.
type Handler struct {
	cfg  Config
	mu   sync.Mutex
	seen map[string]time.Time
}

// NewHandler builds the webhook handler.
func NewHandler(cfg Config) *Handler {
	return &Handler{cfg: cfg}
}

type eventEnvelope struct {
	Type string    `json:"type"`
	Data eventData `json:"data"`
}

type eventData struct {
	EmailID     string   `json:"email_id"`
	From        string   `json:"from"`
	To          []string `json:"to"`
	CC          []string `json:"cc"`
	BCC         []string `json:"bcc"`
	ReceivedFor []string `json:"received_for"`
	MessageID   string   `json:"message_id"`
	Subject     string   `json:"subject"`
	CreatedAt   string   `json:"created_at"`
	Bounce      *struct {
		Message string `json:"message"`
		SubType string `json:"subType"`
		Type    string `json:"type"`
	} `json:"bounce"`
	Failed *struct {
		Reason string `json:"reason"`
	} `json:"failed"`
}

func (d eventData) recipientAddrs() []string {
	var out []string
	out = append(out, d.To...)
	out = append(out, d.CC...)
	out = append(out, d.BCC...)
	out = append(out, d.ReceivedFor...)
	return out
}

func (h *Handler) logger() *slog.Logger {
	if h.cfg.Logger != nil {
		return h.cfg.Logger
	}
	return slog.Default()
}

func (h *Handler) now() time.Time {
	if h.cfg.Now != nil {
		return h.cfg.Now()
	}
	return time.Now()
}

// seenBefore reports whether this svix-id was already accepted inside the
// signature tolerance window. markSeen records it only after the event has
// been handled, so a transient failure can still be retried by Resend.
func (h *Handler) seenBefore(id string, now time.Time) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.seen == nil {
		h.seen = make(map[string]time.Time)
	}
	cutoff := now.Add(-2 * resend.DefaultWebhookTolerance)
	for key, at := range h.seen {
		if at.Before(cutoff) {
			delete(h.seen, key)
		}
	}
	_, ok := h.seen[id]
	return ok
}

func (h *Handler) markSeen(id string, now time.Time) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	h.mu.Lock()
	if h.seen == nil {
		h.seen = make(map[string]time.Time)
	}
	h.seen[id] = now
	h.mu.Unlock()
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if strings.TrimSpace(h.cfg.Secret) == "" {
		h.logger().Error("resend webhook rejected: RESEND_WEBHOOK_SECRET is not configured", "path", webhookPathHint)
		http.Error(w, "webhook not configured", http.StatusServiceUnavailable)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		http.Error(w, "could not read body", http.StatusBadRequest)
		return
	}
	now := h.now()
	if err := resend.VerifyWebhook(h.cfg.Secret, r.Header, body, now, resend.DefaultWebhookTolerance); err != nil {
		h.logger().Warn("resend webhook signature rejected", "err", err)
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	var evt eventEnvelope
	if err := json.Unmarshal(body, &evt); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	if evt.Type != "email.received" {
		h.handleDeliveryEvent(w, evt, r.Header.Get("svix-id"), now)
		return
	}
	emailID := strings.TrimSpace(evt.Data.EmailID)
	if emailID == "" {
		http.Error(w, "missing email_id", http.StatusBadRequest)
		return
	}

	seen, err := h.cfg.Store.HasResendID(emailID)
	if err != nil {
		h.logger().Error("resend webhook duplicate check failed", "email_id", emailID, "err", err)
		http.Error(w, "could not store email", http.StatusInternalServerError)
		return
	}
	if seen {
		h.logger().Info("resend webhook duplicate ignored", "email_id", emailID)
		writeJSON(w, http.StatusOK, map[string]string{"status": "duplicate"})
		return
	}

	user, ok, err := h.resolveRecipient(evt.Data.recipientAddrs())
	if err != nil {
		h.logger().Error("resend webhook recipient lookup failed", "email_id", emailID, "err", err)
		http.Error(w, "could not store email", http.StatusInternalServerError)
		return
	}
	if !ok {
		h.logger().Info("resend webhook ignored: no local recipient", "email_id", emailID)
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
		return
	}
	if _, fromAddr := parseFrom(evt.Data.From); fromAddr != "" {
		blocked, err := h.cfg.Store.IsSenderBlocked(user.ID, fromAddr)
		if err != nil {
			h.logger().Error("resend webhook blocklist check failed", "email_id", emailID, "err", err)
			http.Error(w, "could not store email", http.StatusInternalServerError)
			return
		}
		if blocked {
			h.logger().Info("resend webhook ignored: sender blocked", "email_id", emailID, "user", user.Username)
			writeJSON(w, http.StatusOK, map[string]string{"status": "blocked"})
			return
		}
	}

	if h.cfg.Mailer == nil || !h.cfg.Mailer.Configured() {
		h.logger().Error("resend webhook cannot fetch body: RESEND_API_KEY is not configured", "email_id", emailID)
		http.Error(w, "resend is not configured", http.StatusServiceUnavailable)
		return
	}
	fetched, err := h.cfg.Mailer.FetchReceived(r.Context(), emailID)
	if err != nil {
		h.logger().Error("resend webhook fetch received failed", "email_id", emailID, "err", err)
		if errors.Is(err, resend.ErrNoAPIKey) {
			http.Error(w, "resend is not configured", http.StatusServiceUnavailable)
		} else {
			http.Error(w, "could not fetch received email", http.StatusBadGateway)
		}
		return
	}

	inbound := h.buildInbound(user, emailID, evt.Data, fetched)
	if inbound.FromAddr != "" {
		blocked, err := h.cfg.Store.IsSenderBlocked(user.ID, inbound.FromAddr)
		if err != nil {
			h.logger().Error("resend webhook blocklist check failed", "email_id", emailID, "err", err)
			http.Error(w, "could not store email", http.StatusInternalServerError)
			return
		}
		if blocked {
			h.logger().Info("resend webhook ignored: sender blocked", "email_id", emailID, "user", user.Username)
			writeJSON(w, http.StatusOK, map[string]string{"status": "blocked"})
			return
		}
	}
	trusted, err := h.cfg.Store.IsTrustedSender(user.ID, inbound.FromAddr)
	if err != nil {
		h.logger().Error("resend webhook trust check failed", "email_id", emailID, "err", err)
		http.Error(w, "could not store email", http.StatusInternalServerError)
		return
	}
	recent, err := h.cfg.Store.RecentInboundCount(user.ID, inbound.FromAddr, h.now().Add(-time.Hour))
	if err != nil {
		h.logger().Error("resend webhook recent count failed", "email_id", emailID, "err", err)
		http.Error(w, "could not store email", http.StatusInternalServerError)
		return
	}
	model, err := h.cfg.Store.SpamModel(user.ID)
	if err != nil {
		h.logger().Error("resend webhook spam model failed", "email_id", emailID, "err", err)
		http.Error(w, "could not store email", http.StatusInternalServerError)
		return
	}
	verdict := spam.Evaluate(spam.Input{
		FromName:     inbound.FromName,
		FromAddr:     inbound.FromAddr,
		ReplyTo:      fetched.ReplyTo,
		Subject:      inbound.Subject,
		BodyText:     inbound.BodyText,
		BodyHTML:     inbound.BodyHTML,
		Headers:      fetched.Headers,
		Auth:         spam.Authentication{SPF: fetched.Authentication.SPF, DKIM: fetched.Authentication.DKIM, DMARC: fetched.Authentication.DMARC},
		SenderRecent: recent,
		Trusted:      trusted,
		UserDomain:   h.cfg.Domain,
	}, model)
	inbound.IsSpam = verdict.Spam
	inbound.SpamScore = verdict.Score
	inbound.SpamReason = strings.Join(verdict.Reasons, "; ")

	msg, th, err := h.cfg.Store.InsertInbound(inbound)
	if errors.Is(err, store.ErrDuplicateMessage) {
		h.logger().Info("resend webhook duplicate ignored", "email_id", emailID)
		writeJSON(w, http.StatusOK, map[string]string{"status": "duplicate"})
		return
	}
	if err != nil {
		h.logger().Error("resend webhook store failed", "email_id", emailID, "err", err)
		http.Error(w, "could not store email", http.StatusInternalServerError)
		return
	}
	if !inbound.IsSpam && trusted {
		tokens := spam.Tokens(inbound.FromAddr, inbound.Subject, inbound.BodyText)
		if err := h.cfg.Store.TrainSpamTokens(user.ID, tokens, false); err != nil {
			h.logger().Warn("train ham tokens failed", "email_id", emailID, "err", err)
		}
	}
	status := "received"
	if inbound.IsSpam {
		status = "spam"
	}
	h.logger().Info("stored received email", "email_id", emailID, "user", user.Username, "thread_id", th.ID, "message_id", msg.ID, "spam", inbound.IsSpam, "spam_score", inbound.SpamScore)
	writeJSON(w, http.StatusOK, map[string]string{"status": status})
}

// handleDeliveryEvent records Resend delivery events for outbound mail. The
// same webhook endpoint can be subscribed to delivered, bounced, complained,
// delivery_delayed, and failed events in addition to email.received.
func (h *Handler) handleDeliveryEvent(w http.ResponseWriter, evt eventEnvelope, svixID string, now time.Time) {
	status, ok := deliveryStatus(evt.Type)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
		return
	}
	if h.seenBefore(svixID, now) {
		h.logger().Info("resend delivery replay ignored", "svix_id", strings.TrimSpace(svixID))
		writeJSON(w, http.StatusOK, map[string]string{"status": "duplicate"})
		return
	}
	emailID := strings.TrimSpace(evt.Data.EmailID)
	if emailID == "" {
		http.Error(w, "missing email_id", http.StatusBadRequest)
		return
	}
	detail := deliveryDetail(evt.Data, status)
	if r := []rune(detail); len(r) > 500 {
		detail = strings.TrimSpace(string(r[:500])) + "…"
	}
	if err := h.cfg.Store.UpdateDelivery(emailID, status, detail); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			h.markSeen(svixID, now)
			h.logger().Info("resend delivery event ignored: unknown email", "email_id", emailID, "type", evt.Type)
			writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
			return
		}
		h.logger().Error("resend delivery event store failed", "email_id", emailID, "type", evt.Type, "err", err)
		http.Error(w, "could not store delivery event", http.StatusInternalServerError)
		return
	}
	h.markSeen(svixID, now)
	h.logger().Info("recorded delivery event", "email_id", emailID, "type", evt.Type, "status", status)
	writeJSON(w, http.StatusOK, map[string]string{"status": "recorded"})
}

func deliveryStatus(eventType string) (string, bool) {
	switch eventType {
	case "email.delivered":
		return "delivered", true
	case "email.bounced":
		return "bounced", true
	case "email.complained":
		return "complained", true
	case "email.delivery_delayed":
		return "delayed", true
	case "email.failed":
		return "failed", true
	default:
		return "", false
	}
}

func deliveryDetail(data eventData, status string) string {
	switch status {
	case "bounced":
		if data.Bounce == nil {
			return ""
		}
		parts := make([]string, 0, 2)
		if msg := strings.TrimSpace(data.Bounce.Message); msg != "" {
			parts = append(parts, msg)
		}
		kind := strings.TrimSpace(strings.TrimSpace(data.Bounce.Type) + " " + strings.TrimSpace(data.Bounce.SubType))
		if kind != "" {
			parts = append(parts, kind)
		}
		return mail.SanitizeHeader(strings.Join(parts, " — "))
	case "failed":
		if data.Failed == nil {
			return ""
		}
		return mail.SanitizeHeader(strings.TrimSpace(data.Failed.Reason))
	default:
		return ""
	}
}

func (h *Handler) resolveRecipient(addrs []string) (store.User, bool, error) {
	domain := strings.ToLower(strings.TrimSpace(h.cfg.Domain))
	if domain == "" {
		return store.User{}, false, nil
	}
	for _, raw := range addrs {
		addr := parseAddr(raw)
		if addr == "" {
			continue
		}
		at := strings.LastIndex(addr, "@")
		if at <= 0 || addr[at+1:] != domain {
			continue
		}
		u, err := h.cfg.Store.UserByUsername(addr[:at])
		if err == nil {
			return u, true, nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return store.User{}, false, fmt.Errorf("lookup recipient %q: %w", addr, err)
		}
	}
	return store.User{}, false, nil
}

func (h *Handler) buildInbound(user store.User, emailID string, evt eventData, fetched resend.ReceivedEmail) store.InboundRequest {
	subject := strings.TrimSpace(fetched.Subject)
	if subject == "" {
		subject = strings.TrimSpace(evt.Subject)
	}
	subject = mail.SanitizeHeader(subject)
	if subject == "" {
		subject = "(no subject)"
	}

	bodyText := mail.SanitizeText(fetched.Text)
	if strings.TrimSpace(bodyText) == "" {
		bodyText = mail.HTMLToText(fetched.HTML)
	}
	bodyHTML := mail.SanitizeText(fetched.HTML)

	fromRaw := strings.TrimSpace(fetched.From)
	if fromRaw == "" {
		fromRaw = strings.TrimSpace(evt.From)
	}
	fromName, fromAddr := parseFrom(fromRaw)

	toAddrs := normalizeAddrs(fetched.To, evt.To)
	ccAddrs := normalizeAddrs(fetched.CC, evt.CC)
	bccAddrs := normalizeAddrs(fetched.BCC, evt.BCC)

	messageID := strings.TrimSpace(fetched.MessageID)
	if messageID == "" {
		messageID = strings.TrimSpace(fetched.Header("Message-ID"))
	}
	if messageID == "" {
		messageID = strings.TrimSpace(evt.MessageID)
	}
	messageID = mail.SanitizeHeader(messageID)

	receivedAt := parseTimestamp(fetched.CreatedAt)
	if receivedAt.IsZero() {
		receivedAt = parseTimestamp(evt.CreatedAt)
	}
	if receivedAt.IsZero() {
		receivedAt = h.now()
	}

	return store.InboundRequest{
		UserID:          user.ID,
		ResendID:        emailID,
		MessageIDHeader: messageID,
		InReplyTo:       mail.SanitizeHeader(strings.TrimSpace(fetched.Header("In-Reply-To"))),
		Refs:            mail.SanitizeHeader(strings.TrimSpace(fetched.Header("References"))),
		FromName:        fromName,
		FromAddr:        fromAddr,
		ToAddrs:         toAddrs,
		CCAddrs:         ccAddrs,
		BCCAddrs:        bccAddrs,
		Subject:         subject,
		BodyText:        bodyText,
		BodyHTML:        bodyHTML,
		ReceivedAt:      receivedAt,
	}
}

// parseAddr extracts a normalized addr-spec from "Name <addr>" or a bare
// address, returning "" when it isn't a valid address.
func parseAddr(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if a, err := mail.ParseAddress(raw); err == nil {
		return mail.NormalizeAddress(a.Addr)
	}
	addr := mail.NormalizeAddress(raw)
	if mail.ValidateAddress(addr) != nil {
		return ""
	}
	return addr
}

func parseFrom(raw string) (name, addr string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if a, err := mail.ParseAddress(raw); err == nil {
		return mail.SanitizeHeader(strings.TrimSpace(a.Name)), mail.NormalizeAddress(a.Addr)
	}
	if a := parseAddr(raw); a != "" {
		return "", a
	}
	// Keep a malformed sender visible in the UI, but never let control
	// characters or line breaks into stored headers.
	return "", mail.SanitizeHeader(raw)
}

func normalizeAddrs(lists ...[]string) []string {
	var out []string
	seen := map[string]bool{}
	for _, list := range lists {
		for _, raw := range list {
			addr := parseAddr(raw)
			if addr == "" || seen[addr] {
				continue
			}
			seen[addr] = true
			out = append(out, addr)
		}
	}
	return out
}

func parseTimestamp(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Time{}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
