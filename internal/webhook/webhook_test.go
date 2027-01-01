package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sectersion/shmail/internal/resend"
	"github.com/sectersion/shmail/internal/store"
)

var (
	testKey    = []byte("shmail-webhook-test-secret-key!")
	testSecret = "whsec_" + base64.StdEncoding.EncodeToString(testKey)
)

type fakeFetcher struct {
	configured bool
	email      resend.ReceivedEmail
	err        error
	onFetch    func(id string) (resend.ReceivedEmail, error)
	calls      []string
}

func (f *fakeFetcher) Configured() bool { return f.configured }

func (f *fakeFetcher) FetchReceived(ctx context.Context, id string) (resend.ReceivedEmail, error) {
	f.calls = append(f.calls, id)
	if f.onFetch != nil {
		return f.onFetch(id)
	}
	if f.err != nil {
		return resend.ReceivedEmail{}, f.err
	}
	out := f.email
	if out.ID == "" {
		out.ID = id
	}
	return out, nil
}

var webhookNow = time.Date(2026, 12, 31, 18, 0, 5, 0, time.UTC)

func newWebhookFixture(t *testing.T, fetcher *fakeFetcher, secret string) (*Handler, *store.Store, store.User) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "shmail.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	owner, err := st.RegisterOwner("oliver", "oliver", store.KeyInput{
		Fingerprint: "SHA256:owner",
		PublicKey:   "ssh-ed25519 AAAAowner",
		KeyType:     "ssh-ed25519",
	}, webhookNow.Add(-time.Hour))
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	if fetcher == nil {
		fetcher = &fakeFetcher{configured: true}
	}
	h := NewHandler(Config{
		Store:  st,
		Mailer: fetcher,
		Secret: secret,
		Domain: "shmail.test",
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:    func() time.Time { return webhookNow },
	})
	return h, st, owner
}

func eventPayload(emailID string, mutate func(data map[string]any)) []byte {
	data := map[string]any{
		"email_id":     emailID,
		"created_at":   "2026-12-31T18:00:00Z",
		"from":         "Maya Chen <maya@chen.dev>",
		"to":           []string{"oliver@shmail.test"},
		"cc":           []string{},
		"bcc":          []string{},
		"received_for": []string{"oliver@shmail.test"},
		"message_id":   "<" + emailID + "@mail.example>",
		"subject":      "hello",
	}
	if mutate != nil {
		mutate(data)
	}
	evt := map[string]any{
		"type":       "email.received",
		"created_at": "2026-12-31T18:00:05Z",
		"data":       data,
	}
	b, _ := json.Marshal(evt)
	return b
}

func signHeader(id string, ts int64, body []byte, key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + strconv.FormatInt(ts, 10) + "." + string(body)))
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

var signedPostSeq atomic.Int64

func signedPost(t *testing.T, h http.Handler, body []byte, ts time.Time) *httptest.ResponseRecorder {
	t.Helper()
	return signedPostID(t, h, body, ts, "msg_test_"+strconv.FormatInt(signedPostSeq.Add(1), 10))
}

func signedPostID(t *testing.T, h http.Handler, body []byte, ts time.Time, id string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhooks/resend", bytes.NewReader(body))
	tsStr := strconv.FormatInt(ts.Unix(), 10)
	req.Header.Set("svix-id", id)
	req.Header.Set("svix-timestamp", tsStr)
	req.Header.Set("svix-signature", signHeader(id, ts.Unix(), body, testKey))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWebhookStoresReceivedEmail(t *testing.T) {
	fetcher := &fakeFetcher{
		configured: true,
		email: resend.ReceivedEmail{
			From:      "Maya Chen <maya@chen.dev>",
			To:        []string{"oliver@shmail.test"},
			CC:        []string{"arjun@patel.codes"},
			Subject:   "hello",
			Text:      "\x1b[31mhi\x1b[0m there\x07",
			HTML:      "<p>hi there</p>",
			MessageID: "<email_in_1@mail.example>",
			Headers:   map[string]string{"from": "Maya Chen <maya@chen.dev>"},
			CreatedAt: "2026-12-31T18:00:00.000Z",
		},
	}
	h, st, owner := newWebhookFixture(t, fetcher, testSecret)
	body := eventPayload("email_in_1", func(d map[string]any) {
		d["cc"] = []string{"arjun@patel.codes"}
	})

	rec := signedPost(t, h, body, webhookNow)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"received"`) {
		t.Fatalf("response = %s", rec.Body.String())
	}
	if len(fetcher.calls) != 1 || fetcher.calls[0] != "email_in_1" {
		t.Fatalf("fetch calls = %v", fetcher.calls)
	}

	msgs, err := st.ListUserMessages(owner.ID)
	if err != nil {
		t.Fatalf("ListUserMessages: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("messages = %d, want 1", len(msgs))
	}
	m := msgs[0]
	if m.Direction != "in" || m.Status != "received" || m.ResendID != "email_in_1" {
		t.Fatalf("stored message = %+v", m)
	}
	if m.FromName != "Maya Chen" || m.FromAddr != "maya@chen.dev" {
		t.Fatalf("from = %q <%q>", m.FromName, m.FromAddr)
	}
	if len(m.ToAddrs) != 1 || m.ToAddrs[0] != "oliver@shmail.test" || len(m.CCAddrs) != 1 || m.CCAddrs[0] != "arjun@patel.codes" {
		t.Fatalf("recipients = %+v / %+v", m.ToAddrs, m.CCAddrs)
	}
	if m.Subject != "hello" || m.MessageIDHeader != "<email_in_1@mail.example>" {
		t.Fatalf("subject/header = %q / %q", m.Subject, m.MessageIDHeader)
	}
	if m.BodyText != "hi there" || m.Snippet != "hi there" {
		t.Fatalf("body = %q snippet = %q", m.BodyText, m.Snippet)
	}
	if strings.ContainsAny(m.BodyText, "\x1b\x07") {
		t.Fatalf("body still has control bytes: %q", m.BodyText)
	}
	if m.BodyHTML != "<p>hi there</p>" {
		t.Fatalf("body html = %q", m.BodyHTML)
	}

	threads, err := st.ListThreads(owner.ID)
	if err != nil {
		t.Fatalf("ListThreads: %v", err)
	}
	if len(threads) != 1 {
		t.Fatalf("threads = %d, want 1", len(threads))
	}
	th := threads[0]
	if th.Subject != "hello" || th.MessageCount != 1 || th.UnreadCount != 1 {
		t.Fatalf("thread = %+v", th)
	}
	if !th.LastMessageAt.Equal(time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC)) {
		t.Fatalf("last_message_at = %v", th.LastMessageAt)
	}
	if len(th.Participants) != 3 {
		t.Fatalf("participants = %v", th.Participants)
	}
}

func TestWebhookSanitizesMalformedSenderAndSubject(t *testing.T) {
	fetcher := &fakeFetcher{
		configured: true,
		email: resend.ReceivedEmail{
			From:      "Maya\nChen <maya@chen.dev>",
			To:        []string{"oliver@shmail.test"},
			Subject:   "hello\nworld\x1b[31m",
			Text:      "body",
			MessageID: "<sanitize\n@chen.dev>\x1b[31m",
			Headers: map[string]string{
				"In-Reply-To": "<parent\r\n@chen.dev>",
				"References":  "<ref1@chen.dev>\x1b[2J <ref2@chen.dev>",
			},
		},
	}
	h, st, owner := newWebhookFixture(t, fetcher, testSecret)
	rec := signedPost(t, h, eventPayload("email_sanitize_1", nil), webhookNow)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	msgs, err := st.ListUserMessages(owner.ID)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("messages = %+v, %v", msgs, err)
	}
	m := msgs[0]
	if m.FromName != "Maya Chen" || m.FromAddr != "maya@chen.dev" {
		t.Fatalf("from = %q <%q>", m.FromName, m.FromAddr)
	}
	if m.Subject != "hello world" {
		t.Fatalf("subject = %q, want hello world", m.Subject)
	}
	for name, got := range map[string]string{
		"message_id":  m.MessageIDHeader,
		"in_reply_to": m.InReplyTo,
		"references":  m.Refs,
	} {
		if got == "" || strings.ContainsAny(got, "\r\n\x1b") {
			t.Fatalf("%s = %q, want non-empty and sanitized", name, got)
		}
	}

	// A completely malformed sender is still sanitized to one line.
	fetcher.email = resend.ReceivedEmail{
		From:      "not-an-email\r\nBcc: evil@example.com",
		To:        []string{"oliver@shmail.test"},
		Subject:   "second",
		Text:      "body",
		MessageID: "<sanitize2@chen.dev>",
	}
	rec = signedPost(t, h, eventPayload("email_sanitize_2", nil), webhookNow)
	if rec.Code != http.StatusOK {
		t.Fatalf("second status = %d %s", rec.Code, rec.Body.String())
	}
	msgs, _ = st.ListUserMessages(owner.ID)
	if len(msgs) != 2 {
		t.Fatalf("messages after second = %d", len(msgs))
	}
	var bad store.Message
	for _, msg := range msgs {
		if msg.ResendID == "email_sanitize_2" {
			bad = msg
		}
	}
	if strings.ContainsAny(bad.FromAddr, "\r\n\x1b") || bad.FromAddr == "" {
		t.Fatalf("malformed from addr = %q", bad.FromAddr)
	}
}

func TestWebhookDuplicateIsIdempotent(t *testing.T) {
	fetcher := &fakeFetcher{configured: true, email: resend.ReceivedEmail{
		From: "maya@chen.dev", To: []string{"oliver@shmail.test"}, Subject: "hello", Text: "hi",
		MessageID: "<email_in_1@mail.example>",
	}}
	h, st, owner := newWebhookFixture(t, fetcher, testSecret)
	body := eventPayload("email_in_1", nil)

	first := signedPost(t, h, body, webhookNow)
	if first.Code != http.StatusOK || !strings.Contains(first.Body.String(), `"received"`) {
		t.Fatalf("first = %d %s", first.Code, first.Body.String())
	}
	second := signedPost(t, h, body, webhookNow)
	if second.Code != http.StatusOK || !strings.Contains(second.Body.String(), `"duplicate"`) {
		t.Fatalf("second = %d %s", second.Code, second.Body.String())
	}
	if len(fetcher.calls) != 1 {
		t.Fatalf("duplicate webhook should not fetch again: %v", fetcher.calls)
	}
	msgs, _ := st.ListUserMessages(owner.ID)
	threads, _ := st.ListThreads(owner.ID)
	if len(msgs) != 1 || len(threads) != 1 || threads[0].MessageCount != 1 || threads[0].UnreadCount != 1 {
		t.Fatalf("messages=%d threads=%+v", len(msgs), threads)
	}
}

func TestWebhookThreadsReplyUnderSentMessage(t *testing.T) {
	fetcher := &fakeFetcher{configured: true}
	h, st, owner := newWebhookFixture(t, fetcher, testSecret)

	now := webhookNow.Add(-10 * time.Minute)
	out, th, err := st.ReserveOutbound(store.OutboundRequest{
		UserID: owner.ID, FromName: "oliver", FromAddr: "oliver@shmail.test",
		ToAddrs: []string{"maya@chen.dev"}, Subject: "hello", BodyText: "first",
	}, store.SendLimits{}, now)
	if err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}
	if err := st.UpdateOutbound(out.ID, "sent", "email_out_1", "<orig@shmail.test>", ""); err != nil {
		t.Fatalf("UpdateOutbound: %v", err)
	}

	fetcher.email = resend.ReceivedEmail{
		From:      "maya@chen.dev",
		To:        []string{"oliver@shmail.test"},
		Subject:   "Re: hello",
		Text:      "reply body",
		MessageID: "<reply1@chen.dev>",
		Headers: map[string]string{
			"in-reply-to": "<orig@shmail.test>",
			"references":  "<orig@shmail.test>",
		},
		CreatedAt: "2026-12-31T18:00:00Z",
	}
	rec := signedPost(t, h, eventPayload("email_in_reply", func(d map[string]any) {
		d["subject"] = "Re: hello"
		d["from"] = "maya@chen.dev"
	}), webhookNow)
	if rec.Code != http.StatusOK {
		t.Fatalf("reply webhook = %d %s", rec.Code, rec.Body.String())
	}
	threads, _ := st.ListThreads(owner.ID)
	if len(threads) != 1 || threads[0].ID != th.ID || threads[0].MessageCount != 2 || threads[0].UnreadCount != 1 {
		t.Fatalf("threads after reply = %+v", threads)
	}
	msgs, _ := st.ListUserMessages(owner.ID)
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want 2", len(msgs))
	}
	last := msgs[1]
	if last.Direction != "in" || last.BodyText != "reply body" || last.InReplyTo != "<orig@shmail.test>" || last.ThreadID != th.ID {
		t.Fatalf("reply message = %+v", last)
	}

	// A second reply threaded only by References joins the same thread.
	fetcher.email = resend.ReceivedEmail{
		From:      "maya@chen.dev",
		To:        []string{"oliver@shmail.test"},
		Subject:   "Re: hello",
		Text:      "second reply",
		MessageID: "<reply2@chen.dev>",
		Headers:   map[string]string{"references": "<reply1@chen.dev> <orig@shmail.test>"},
	}
	rec = signedPost(t, h, eventPayload("email_in_reply2", func(d map[string]any) {
		d["subject"] = "Re: hello"
	}), webhookNow)
	if rec.Code != http.StatusOK {
		t.Fatalf("second reply webhook = %d %s", rec.Code, rec.Body.String())
	}
	threads, _ = st.ListThreads(owner.ID)
	if len(threads) != 1 || threads[0].MessageCount != 3 || threads[0].UnreadCount != 2 {
		t.Fatalf("threads after second reply = %+v", threads)
	}
}

func TestWebhookSubjectFallbackAndHTMLOnly(t *testing.T) {
	fetcher := &fakeFetcher{configured: true}
	h, st, owner := newWebhookFixture(t, fetcher, testSecret)

	now := webhookNow.Add(-10 * time.Minute)
	if _, _, err := st.ReserveOutbound(store.OutboundRequest{
		UserID: owner.ID, FromName: "oliver", FromAddr: "oliver@shmail.test",
		ToAddrs: []string{"maya@chen.dev"}, Subject: "hello", BodyText: "first",
	}, store.SendLimits{}, now); err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}

	fetcher.email = resend.ReceivedEmail{
		From:      "Maya Chen <maya@chen.dev>",
		To:        []string{"oliver@shmail.test"},
		Subject:   "Re: hello",
		Text:      "",
		HTML:      "<p>Hello <b>world</b></p><script>alert('xss')</script>",
		MessageID: "<htmlreply@chen.dev>",
	}
	rec := signedPost(t, h, eventPayload("email_in_html", func(d map[string]any) {
		d["subject"] = "Re: hello"
	}), webhookNow)
	if rec.Code != http.StatusOK {
		t.Fatalf("html reply = %d %s", rec.Code, rec.Body.String())
	}
	threads, _ := st.ListThreads(owner.ID)
	if len(threads) != 1 || threads[0].MessageCount != 2 {
		t.Fatalf("subject fallback threads = %+v", threads)
	}
	msgs, _ := st.ListUserMessages(owner.ID)
	if len(msgs) != 2 || msgs[1].BodyText != "Hello world" {
		t.Fatalf("html fallback messages = %+v", msgs)
	}
	if strings.Contains(msgs[1].BodyText, "alert") {
		t.Fatalf("script leaked into stored text body: %+v", msgs[1])
	}
	if strings.ContainsAny(msgs[1].BodyHTML, "\x1b\x07") {
		t.Fatalf("html body has control bytes: %q", msgs[1].BodyHTML)
	}
}

func TestWebhookRecipientResolutionAndUnknown(t *testing.T) {
	fetcher := &fakeFetcher{configured: true, email: resend.ReceivedEmail{
		From: "maya@chen.dev", Subject: "hello", Text: "hi", MessageID: "<m1@chen.dev>",
	}}
	h, st, owner := newWebhookFixture(t, fetcher, testSecret)

	// Unknown recipient: acknowledged, not fetched or stored.
	unknown := signedPost(t, h, eventPayload("email_unknown", func(d map[string]any) {
		d["to"] = []string{"nobody@shmail.test"}
		d["received_for"] = []string{"nobody@shmail.test"}
	}), webhookNow)
	if unknown.Code != http.StatusOK || !strings.Contains(unknown.Body.String(), `"ignored"`) {
		t.Fatalf("unknown recipient = %d %s", unknown.Code, unknown.Body.String())
	}
	if len(fetcher.calls) != 0 {
		t.Fatalf("unknown recipient fetched: %v", fetcher.calls)
	}

	// External recipient mixed with the local one still resolves locally,
	// case-insensitively.
	rec := signedPost(t, h, eventPayload("email_multi", func(d map[string]any) {
		d["to"] = []string{"someone@gmail.com", "Oliver@Shmail.Test"}
		d["received_for"] = []string{"Oliver@Shmail.Test"}
	}), webhookNow)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"received"`) {
		t.Fatalf("multi recipient = %d %s", rec.Code, rec.Body.String())
	}
	msgs, _ := st.ListUserMessages(owner.ID)
	if len(msgs) != 1 {
		t.Fatalf("messages = %d, want 1", len(msgs))
	}
	if len(msgs[0].ToAddrs) != 2 || msgs[0].ToAddrs[0] != "someone@gmail.com" || msgs[0].ToAddrs[1] != "oliver@shmail.test" {
		t.Fatalf("stored to = %v", msgs[0].ToAddrs)
	}
}

func TestWebhookRejectsAndRetries(t *testing.T) {
	t.Run("method not allowed", func(t *testing.T) {
		h, _, _ := newWebhookFixture(t, nil, testSecret)
		req := httptest.NewRequest(http.MethodGet, "/webhooks/resend", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
			t.Fatalf("GET = %d allow=%q", rec.Code, rec.Header().Get("Allow"))
		}
	})

	t.Run("missing secret", func(t *testing.T) {
		fetcher := &fakeFetcher{configured: true}
		h, _, _ := newWebhookFixture(t, fetcher, "")
		rec := signedPost(t, h, eventPayload("e1", nil), webhookNow)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
		if len(fetcher.calls) != 0 {
			t.Fatal("fetch called without configured secret")
		}
	})

	t.Run("bad signature and headers", func(t *testing.T) {
		fetcher := &fakeFetcher{configured: true}
		h, st, owner := newWebhookFixture(t, fetcher, testSecret)
		body := eventPayload("e1", nil)

		// Wrong signing key.
		req := httptest.NewRequest(http.MethodPost, "/webhooks/resend", bytes.NewReader(body))
		req.Header.Set("svix-id", "msg_1")
		req.Header.Set("svix-timestamp", strconv.FormatInt(webhookNow.Unix(), 10))
		req.Header.Set("svix-signature", signHeader("msg_1", webhookNow.Unix(), body, []byte("wrong-key-wrong-key-wrong-key-32")))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong signature = %d, want 401", rec.Code)
		}

		// Missing svix headers.
		req = httptest.NewRequest(http.MethodPost, "/webhooks/resend", bytes.NewReader(body))
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("missing headers = %d, want 401", rec.Code)
		}

		// Stale timestamp.
		rec = signedPost(t, h, body, webhookNow.Add(-10*time.Minute))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("stale timestamp = %d, want 401", rec.Code)
		}

		if len(fetcher.calls) != 0 {
			t.Fatalf("rejected webhooks fetched: %v", fetcher.calls)
		}
		if msgs, _ := st.ListUserMessages(owner.ID); len(msgs) != 0 {
			t.Fatalf("rejected webhooks stored messages: %+v", msgs)
		}
	})

	t.Run("invalid payload", func(t *testing.T) {
		h, _, _ := newWebhookFixture(t, nil, testSecret)
		badJSON := signedPost(t, h, []byte("not json"), webhookNow)
		if badJSON.Code != http.StatusBadRequest {
			t.Fatalf("bad JSON = %d, want 400", badJSON.Code)
		}
		noID := signedPost(t, h, []byte(`{"type":"email.received","data":{}}`), webhookNow)
		if noID.Code != http.StatusBadRequest {
			t.Fatalf("missing email_id = %d, want 400", noID.Code)
		}
	})

	t.Run("other event types ignored", func(t *testing.T) {
		fetcher := &fakeFetcher{configured: true}
		h, _, _ := newWebhookFixture(t, fetcher, testSecret)
		rec := signedPost(t, h, []byte(`{"type":"email.delivered","data":{"email_id":"e1"}}`), webhookNow)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ignored"`) {
			t.Fatalf("delivered event = %d %s", rec.Code, rec.Body.String())
		}
		if len(fetcher.calls) != 0 {
			t.Fatal("non-received event fetched content")
		}
	})

	t.Run("fetch failure retries", func(t *testing.T) {
		fetcher := &fakeFetcher{configured: true, err: errors.New("resend down")}
		h, st, owner := newWebhookFixture(t, fetcher, testSecret)
		body := eventPayload("e_retry", nil)
		rec := signedPost(t, h, body, webhookNow)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("fetch failure = %d, want 502", rec.Code)
		}
		if msgs, _ := st.ListUserMessages(owner.ID); len(msgs) != 0 {
			t.Fatalf("failed fetch stored messages: %+v", msgs)
		}

		fetcher.err = nil
		fetcher.email = resend.ReceivedEmail{From: "maya@chen.dev", Subject: "hello", Text: "hi", MessageID: "<m1@chen.dev>"}
		rec = signedPost(t, h, body, webhookNow)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"received"`) {
			t.Fatalf("retry = %d %s", rec.Code, rec.Body.String())
		}
		if msgs, _ := st.ListUserMessages(owner.ID); len(msgs) != 1 {
			t.Fatalf("retry messages = %d, want 1", len(msgs))
		}
	})

	t.Run("mailer not configured", func(t *testing.T) {
		fetcher := &fakeFetcher{configured: false}
		h, _, _ := newWebhookFixture(t, fetcher, testSecret)
		rec := signedPost(t, h, eventPayload("e1", nil), webhookNow)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("unconfigured mailer = %d, want 503", rec.Code)
		}
		if len(fetcher.calls) != 0 {
			t.Fatal("unconfigured mailer should not be called")
		}

		h2, _, _ := newWebhookFixture(t, nil, testSecret)
		h2.cfg.Mailer = nil
		rec = signedPost(t, h2, eventPayload("e2", nil), webhookNow)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("nil mailer = %d, want 503", rec.Code)
		}
	})
}
