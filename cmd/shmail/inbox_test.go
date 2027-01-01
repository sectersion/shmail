package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sectersion/shmail/internal/config"
	"github.com/sectersion/shmail/internal/resend"
	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
)

type resendCapture struct {
	mu     sync.Mutex
	sends  []map[string]any
	auths  []string
	idem   []string
	gets   []string
	sendFn func(w http.ResponseWriter, payload map[string]any)
	getFn  func(w http.ResponseWriter, id string)
	srv    *httptest.Server
}

func newResendCapture(t *testing.T) *resendCapture {
	t.Helper()
	rc := &resendCapture{}
	rc.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc.mu.Lock()
		rc.auths = append(rc.auths, r.Header.Get("Authorization"))
		sendFn, getFn := rc.sendFn, rc.getFn
		rc.mu.Unlock()

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/emails":
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode send payload: %v", err)
			}
			rc.mu.Lock()
			rc.sends = append(rc.sends, payload)
			rc.idem = append(rc.idem, r.Header.Get("Idempotency-Key"))
			rc.mu.Unlock()
			if sendFn != nil {
				sendFn(w, payload)
				return
			}
			rc.mu.Lock()
			id := fmt.Sprintf("email_%d", len(rc.sends))
			rc.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `"}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/emails/"):
			id := strings.TrimPrefix(r.URL.Path, "/emails/")
			rc.mu.Lock()
			rc.gets = append(rc.gets, id)
			rc.mu.Unlock()
			if getFn != nil {
				getFn(w, id)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","message_id":"<` + id + `@resend.dev>"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(rc.srv.Close)
	return rc
}

func (rc *resendCapture) setSendFn(fn func(w http.ResponseWriter, payload map[string]any)) {
	rc.mu.Lock()
	rc.sendFn = fn
	rc.mu.Unlock()
}

func (rc *resendCapture) client(apiKey string) *resend.Client {
	c := resend.New(apiKey)
	c.BaseURL = rc.srv.URL
	return c
}

func (rc *resendCapture) sendCount() int {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return len(rc.sends)
}

func (rc *resendCapture) sendAt(i int) map[string]any {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return rc.sends[i]
}

func (rc *resendCapture) lastSend() map[string]any {
	return rc.sendAt(rc.sendCount() - 1)
}

func (rc *resendCapture) getCalls() []string {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return append([]string(nil), rc.gets...)
}

func (rc *resendCapture) authHeaders() []string {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return append([]string(nil), rc.auths...)
}

func (rc *resendCapture) idempotencyKeys() []string {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return append([]string(nil), rc.idem...)
}

func newOutboundBackend(t *testing.T, rc *resendCapture, apiKey string) (config.Config, *store.Store, inboxBackend) {
	t.Helper()
	cfg := testConfig(t)
	st, err := store.Open(cfg.DB)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	u, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput("SHA256:owner"), time.Now())
	if err != nil {
		t.Fatalf("register owner: %v", err)
	}
	mailer := resend.New(apiKey)
	if rc != nil {
		mailer = rc.client(apiKey)
	}
	b := inboxBackend{
		st:        st,
		user:      u,
		cfg:       cfg,
		sessionFP: "SHA256:owner",
		mailer:    mailer,
		limits: store.SendLimits{
			PerUserDay: perUserDayLimit,
			PerUserMin: perUserMinLimit,
			GlobalDay:  cfg.DailySendBudget,
		},
	}
	return cfg, st, b
}

func TestSendStoresAndDeliversThroughResend(t *testing.T) {
	rc := newResendCapture(t)
	cfg, st, b := newOutboundBackend(t, rc, "re_live_key")

	out, err := b.Send(tui.SendRequest{Mode: "new", To: "Maya@Chen.dev", Subject: "hello", Body: "hi from ssh"})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if out.MessageID == "" || out.ThreadID == "" || out.To != "maya@chen.dev" {
		t.Fatalf("outcome = %+v", out)
	}
	if rc.sendCount() != 1 {
		t.Fatalf("send count = %d, want 1", rc.sendCount())
	}
	payload := rc.lastSend()
	if payload["from"] != "oliver <oliver@"+cfg.Domain+">" {
		t.Fatalf("from = %v, want the signed-in user's address", payload["from"])
	}
	if payload["subject"] != "hello" || payload["text"] != "hi from ssh" {
		t.Fatalf("payload = %v", payload)
	}
	to, _ := payload["to"].([]any)
	if len(to) != 1 || to[0] != "maya@chen.dev" {
		t.Fatalf("payload to = %v", payload["to"])
	}
	if _, ok := payload["headers"]; ok {
		t.Fatalf("new message should carry no threading headers: %v", payload["headers"])
	}
	for _, auth := range rc.authHeaders() {
		if auth != "Bearer re_live_key" {
			t.Fatalf("Authorization = %q", auth)
		}
	}
	if gets := rc.getCalls(); len(gets) != 1 || gets[0] != "email_1" {
		t.Fatalf("message id lookups = %v, want [email_1]", gets)
	}

	msgs, err := st.ListUserMessages(b.user.ID)
	if err != nil {
		t.Fatalf("ListUserMessages: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("messages = %d, want 1", len(msgs))
	}
	m := msgs[0]
	if m.Status != "sent" || m.ResendID != "email_1" || m.MessageIDHeader != "<email_1@resend.dev>" {
		t.Fatalf("stored message = %+v", m)
	}
	if m.Direction != "out" || m.FromAddr != "oliver@"+cfg.Domain || m.ErrorText != "" {
		t.Fatalf("stored message = %+v", m)
	}

	ths, err := b.LoadThreads("")
	if err != nil {
		t.Fatalf("LoadThreads: %v", err)
	}
	if len(ths) != 1 || ths[0].To != "maya@chen.dev" || ths[0].Subject != "hello" {
		t.Fatalf("threads = %+v", ths)
	}
	if ths[0].Messages[0].Status != "sent" || ths[0].Messages[0].ID == "" || ths[0].Messages[0].Error != "" {
		t.Fatalf("thread message = %+v", ths[0].Messages[0])
	}
}

func TestSettingsApplyToOutboundMail(t *testing.T) {
	rc := newResendCapture(t)
	cfg, st, b := newOutboundBackend(t, rc, "re_live_key")

	if got, err := b.Settings(); err != nil || got != (tui.SettingsInfo{Theme: "auto"}) {
		t.Fatalf("default Settings = %+v, %v", got, err)
	}
	if err := b.SaveSettings(tui.SettingsInfo{
		DisplayName: "  Oliver\r\nBigbee\x1b[31m ",
		Signature:   "Sent from\tshmail\x1b[0m",
		Timezone:    " America/Chicago ",
		Theme:       " LIGHT ",
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	got, err := b.Settings()
	if err != nil {
		t.Fatalf("Settings: %v", err)
	}
	if got.DisplayName != "Oliver Bigbee" || got.Signature != "Sent from shmail" || got.Timezone != "America/Chicago" || got.Theme != "light" {
		t.Fatalf("sanitized settings = %+v", got)
	}
	if err := b.SaveSettings(tui.SettingsInfo{DisplayName: strings.Repeat("a", maxDisplayNameRunes+1)}); err == nil || !strings.Contains(err.Error(), "display name") {
		t.Fatalf("long display name error = %v", err)
	}
	if err := b.SaveSettings(tui.SettingsInfo{Signature: strings.Repeat("a", maxSignatureRunes+1)}); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("long signature error = %v", err)
	}
	if err := b.SaveSettings(tui.SettingsInfo{Timezone: "Mars/Olympus"}); err == nil || !strings.Contains(err.Error(), "unknown timezone") {
		t.Fatalf("invalid timezone error = %v", err)
	}
	if err := b.SaveSettings(tui.SettingsInfo{Timezone: strings.Repeat("a", maxTimezoneRunes+1)}); err == nil || !strings.Contains(err.Error(), "timezone name") {
		t.Fatalf("long timezone error = %v", err)
	}
	if err := b.SaveSettings(tui.SettingsInfo{Theme: "neon"}); err == nil || !strings.Contains(err.Error(), "theme must be") {
		t.Fatalf("invalid theme error = %v", err)
	}

	if _, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hello", Body: "hi from ssh"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	payload := rc.lastSend()
	if payload["from"] != "Oliver Bigbee <oliver@"+cfg.Domain+">" {
		t.Fatalf("from = %v, want display name with the authenticated address", payload["from"])
	}
	wantText := "hi from ssh\n\n-- \nSent from shmail"
	if payload["text"] != wantText {
		t.Fatalf("text = %q, want %q", payload["text"], wantText)
	}
	msgs, err := st.ListUserMessages(b.user.ID)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("messages = %+v, %v", msgs, err)
	}
	if msgs[0].FromName != "Oliver Bigbee" || msgs[0].BodyText != wantText {
		t.Fatalf("stored message = %+v", msgs[0])
	}
	ths, err := b.LoadThreads("")
	if err != nil || len(ths) != 1 {
		t.Fatalf("threads = %+v, %v", ths, err)
	}
	if ths[0].FromName != "Oliver Bigbee" {
		t.Fatalf("sent thread FromName = %q, want display name", ths[0].FromName)
	}

	// Clearing settings restores the username and removes the signature.
	if err := b.SaveSettings(tui.SettingsInfo{}); err != nil {
		t.Fatalf("clear settings: %v", err)
	}
	if got, err := b.Settings(); err != nil || got != (tui.SettingsInfo{Theme: "auto"}) {
		t.Fatalf("cleared Settings = %+v, %v", got, err)
	}
	if _, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "again", Body: "plain"}); err != nil {
		t.Fatalf("Send after clear: %v", err)
	}
	payload = rc.lastSend()
	if payload["from"] != "oliver <oliver@"+cfg.Domain+">" || payload["text"] != "plain" {
		t.Fatalf("payload after clear = %v", payload)
	}
}

func TestSettingsTimezoneFormatsLoadedMail(t *testing.T) {
	rc := newResendCapture(t)
	_, st, b := newOutboundBackend(t, rc, "re_live_key")
	at := time.Date(2020, 1, 1, 2, 0, 0, 0, time.UTC)
	th, err := st.InsertThread(b.user.ID, "new year", []string{"oliver@shmail.test", "maya@chen.dev"}, at)
	if err != nil {
		t.Fatalf("InsertThread: %v", err)
	}
	if _, err := st.InsertMessage(store.Message{
		ThreadID: th.ID, UserID: b.user.ID, Direction: "in", FromName: "Maya",
		FromAddr: "maya@chen.dev", Subject: "new year", BodyText: "hi", CreatedAt: at,
	}); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}
	if err := b.SaveSettings(tui.SettingsInfo{Timezone: "America/Chicago"}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	threads, err := b.LoadThreads("")
	if err != nil || len(threads) != 1 {
		t.Fatalf("LoadThreads = %+v, %v", threads, err)
	}
	if threads[0].Time != "Dec 31" {
		t.Fatalf("thread list time = %q, want Dec 31", threads[0].Time)
	}
	if threads[0].Messages[0].Date != "Dec 31, 2019 · 20:00" {
		t.Fatalf("message date = %q", threads[0].Messages[0].Date)
	}
	if !strings.Contains(threads[0].Messages[0].Raw, "Date: Tue, 31 Dec 2019 20:00:00 -0600") {
		t.Fatalf("raw date missing timezone offset:\n%s", threads[0].Messages[0].Raw)
	}
}

func TestRetryKeepsDisplayNameAndSignature(t *testing.T) {
	rc := newResendCapture(t)
	cfg, _, b := newOutboundBackend(t, rc, "re_live_key")
	if err := b.SaveSettings(tui.SettingsInfo{DisplayName: "Oliver Bigbee", Signature: "Sent from shmail"}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	rc.setSendFn(func(w http.ResponseWriter, payload map[string]any) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"statusCode":422,"name":"validation_error","message":"Invalid to field"}`))
	})
	out, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hello", Body: "first try"})
	if err == nil {
		t.Fatal("expected first send to fail")
	}
	rc.setSendFn(nil)
	if _, err := b.Retry(out.MessageID); err != nil {
		t.Fatalf("Retry: %v", err)
	}
	payload := rc.lastSend()
	if payload["from"] != "Oliver Bigbee <oliver@"+cfg.Domain+">" {
		t.Fatalf("retry from = %v", payload["from"])
	}
	if payload["text"] != "first try\n\n-- \nSent from shmail" {
		t.Fatalf("retry text = %q", payload["text"])
	}
}

func TestSendRecipientCapAndSanitization(t *testing.T) {
	rc := newResendCapture(t)
	_, _, b := newOutboundBackend(t, rc, "re_live_key")
	var many []string
	for i := 0; i < maxRecipientsPerMessage+1; i++ {
		many = append(many, fmt.Sprintf("friend%d@example.com", i))
	}
	if _, err := b.Send(tui.SendRequest{Mode: "new", To: strings.Join(many, ", "), Subject: "hi", Body: "body"}); err == nil || !strings.Contains(err.Error(), "too many recipients") {
		t.Fatalf("oversized recipient list err = %v", err)
	}
	if _, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi\x1b[31m", Body: "body\x1b[31m\x07"}); err != nil {
		t.Fatalf("Send sanitized: %v", err)
	}
	payload := rc.lastSend()
	if subj, _ := payload["subject"].(string); strings.ContainsAny(subj, "\x1b\x07") {
		t.Fatalf("subject was not sanitized: %q", subj)
	}
	if text, _ := payload["text"].(string); strings.ContainsAny(text, "\x1b\x07") {
		t.Fatalf("body was not sanitized: %q", text)
	}
}

func TestSendCCBCCAndReplyAll(t *testing.T) {
	rc := newResendCapture(t)
	_, st, b := newOutboundBackend(t, rc, "re_live_key")

	out, err := b.Send(tui.SendRequest{
		Mode:    "new",
		To:      "Maya@Chen.dev, arjun@patel.codes",
		CC:      "friend@example.com",
		BCC:     "Hidden@Example.com",
		Subject: "hello all",
		Body:    "hi",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if out.To != "maya@chen.dev, arjun@patel.codes" {
		t.Fatalf("outcome to = %q", out.To)
	}
	payload := rc.lastSend()
	to, _ := payload["to"].([]any)
	cc, _ := payload["cc"].([]any)
	bcc, _ := payload["bcc"].([]any)
	if len(to) != 2 || to[0] != "maya@chen.dev" || to[1] != "arjun@patel.codes" {
		t.Fatalf("payload to = %v", payload["to"])
	}
	if len(cc) != 1 || cc[0] != "friend@example.com" {
		t.Fatalf("payload cc = %v", payload["cc"])
	}
	if len(bcc) != 1 || bcc[0] != "hidden@example.com" {
		t.Fatalf("payload bcc = %v", payload["bcc"])
	}
	msgs, err := st.ListUserMessages(b.user.ID)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("ListUserMessages = %+v, %v", msgs, err)
	}
	if len(msgs[0].ToAddrs) != 2 || len(msgs[0].CCAddrs) != 1 || len(msgs[0].BCCAddrs) != 1 {
		t.Fatalf("stored recipients = %+v", msgs[0])
	}

	// reply-all threads under the original and keeps the recipients.
	reply, err := b.Send(tui.SendRequest{
		Mode:     "reply-all",
		ThreadID: out.ThreadID,
		To:       "maya@chen.dev",
		CC:       "arjun@patel.codes, friend@example.com",
		Subject:  "Re: hello all",
		Body:     "reply all",
	})
	if err != nil {
		t.Fatalf("Send reply-all: %v", err)
	}
	if reply.ThreadID != out.ThreadID {
		t.Fatalf("reply-all thread = %q, want %q", reply.ThreadID, out.ThreadID)
	}
	replyPayload := rc.lastSend()
	headers, _ := replyPayload["headers"].(map[string]any)
	if headers["In-Reply-To"] != "<email_1@resend.dev>" {
		t.Fatalf("reply-all headers = %v", replyPayload["headers"])
	}
	ths, err := b.LoadThreads("")
	if err != nil || len(ths) != 1 {
		t.Fatalf("LoadThreads = %+v, %v", ths, err)
	}
	if len(ths[0].Messages) != 2 {
		t.Fatalf("thread messages = %d, want 2", len(ths[0].Messages))
	}
	if ths[0].Messages[1].CC != "arjun@patel.codes, friend@example.com" {
		t.Fatalf("loaded reply cc = %q", ths[0].Messages[1].CC)
	}

	// Invalid CC/BCC are rejected with a clear field error.
	for _, tc := range []struct {
		name string
		req  tui.SendRequest
		want string
	}{
		{"bad cc", tui.SendRequest{Mode: "new", To: "maya@chen.dev", CC: "nope", Subject: "s", Body: "b"}, "Cc:"},
		{"bad bcc", tui.SendRequest{Mode: "new", To: "maya@chen.dev", BCC: "nope", Subject: "s", Body: "b"}, "Bcc:"},
		{"empty to", tui.SendRequest{Mode: "new", To: " ", Subject: "s", Body: "b"}, "add a recipient"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := b.Send(tc.req); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestSpamBackendCommands(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "re_live_key")
	now := time.Now()
	_, th, err := st.InsertInbound(store.InboundRequest{
		UserID: b.user.ID, ResendID: "spam_in_1", FromName: "Spammer", FromAddr: "spam@evil.example",
		ToAddrs: []string{"oliver@shmail.test"}, Subject: "claim your prize",
		BodyText: "claim your prize click here", ReceivedAt: now,
		IsSpam: true, SpamScore: 80, SpamReason: "SPF failed",
	})
	if err != nil {
		t.Fatalf("InsertInbound: %v", err)
	}
	threads, err := b.LoadThreads("")
	if err != nil || len(threads) != 0 {
		t.Fatalf("inbox should hide spam: %+v, %v", threads, err)
	}
	spamThreads, err := b.LoadThreads("is:spam")
	if err != nil || len(spamThreads) != 1 || !spamThreads[0].IsSpam || spamThreads[0].Messages[0].SpamScore != 80 {
		t.Fatalf("spam threads = %+v, %v", spamThreads, err)
	}
	id := strconv.FormatInt(th.ID, 10)
	if err := b.SetThreadSpam(id, false); err != nil {
		t.Fatalf("SetThreadSpam false: %v", err)
	}
	model, err := st.SpamModel(b.user.ID)
	if err != nil || model.HamTotal == 0 {
		t.Fatalf("restoring should train ham tokens: %+v, %v", model, err)
	}
	threads, err = b.LoadThreads("")
	if err != nil || len(threads) != 1 || threads[0].IsSpam {
		t.Fatalf("restored threads = %+v, %v", threads, err)
	}
	if err := b.SetThreadSpam(id, true); err != nil {
		t.Fatalf("SetThreadSpam true: %v", err)
	}
	model, _ = st.SpamModel(b.user.ID)
	if model.SpamTotal == 0 {
		t.Fatalf("marking spam should train spam tokens: %+v", model)
	}
	if err := b.SetThreadSpam("9999", true); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Fatalf("missing thread error = %v", err)
	}
	if err := b.DeleteThread("nope"); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Fatalf("invalid delete id error = %v", err)
	}
	if err := b.DeleteThread(id); err != nil {
		t.Fatalf("DeleteThread: %v", err)
	}
	if spamThreads, err := b.LoadThreads("is:spam"); err != nil || len(spamThreads) != 0 {
		t.Fatalf("spam threads after delete = %+v, %v", spamThreads, err)
	}
	if err := b.DeleteThread(id); err == nil || !strings.Contains(err.Error(), "already gone") {
		t.Fatalf("DeleteThread missing error = %v", err)
	}

	if err := b.AllowSender("Maya@Chen.dev", true); err != nil {
		t.Fatalf("AllowSender: %v", err)
	}
	if allowed, _ := st.IsSenderAllowed(b.user.ID, "maya@chen.dev"); !allowed {
		t.Fatal("maya should be allowed")
	}
	if err := b.AllowSender("@example.com", true); err != nil {
		t.Fatalf("AllowSender domain: %v", err)
	}
	if err := b.AllowSender("maya@chen.dev", false); err != nil {
		t.Fatalf("UnallowSender: %v", err)
	}
	if err := b.AllowSender("maya@chen.dev", false); err == nil || !strings.Contains(err.Error(), "isn't on the allowlist") {
		t.Fatalf("unallow missing error = %v", err)
	}
	if err := b.AllowSender("not a domain", true); err == nil || !strings.Contains(err.Error(), "email address or domain") {
		t.Fatalf("invalid allow error = %v", err)
	}
	if err := b.BlockSender("@evil.example", true); err != nil {
		t.Fatalf("BlockSender: %v", err)
	}
	allowed, blocked, err := b.Rules()
	if err != nil || len(allowed) != 1 || allowed[0] != "@example.com" || len(blocked) != 1 || blocked[0] != "@evil.example" {
		t.Fatalf("Rules = %v / %v, %v", allowed, blocked, err)
	}
}

func TestDraftsBackend(t *testing.T) {
	_, _, b := newOutboundBackend(t, nil, "re_live_key")
	saved, err := b.SaveDraft(tui.DraftInfo{Mode: "new", To: "maya@chen.dev", Subject: "hello", Body: "half"})
	if err != nil || saved.ID == "" || saved.Updated.IsZero() {
		t.Fatalf("SaveDraft insert = %+v, %v", saved, err)
	}
	saved.Body = "finished"
	updated, err := b.SaveDraft(saved)
	if err != nil || updated.ID != saved.ID || updated.Body != "finished" {
		t.Fatalf("SaveDraft update = %+v, %v", updated, err)
	}
	list, err := b.ListDrafts()
	if err != nil || len(list) != 1 || list[0].Body != "finished" || list[0].Subject != "hello" {
		t.Fatalf("ListDrafts = %+v, %v", list, err)
	}
	if err := b.DeleteDraft(saved.ID); err != nil {
		t.Fatalf("DeleteDraft: %v", err)
	}
	if err := b.DeleteDraft(saved.ID); err == nil || !strings.Contains(err.Error(), "already gone") {
		t.Fatalf("DeleteDraft missing = %v", err)
	}
	// A draft whose row was deleted elsewhere is recreated instead of failing.
	recreated, err := b.SaveDraft(saved)
	if err != nil || recreated.ID == saved.ID || recreated.Body != "finished" {
		t.Fatalf("SaveDraft recreate = %+v, %v", recreated, err)
	}
}

func TestBlockSenderBackend(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "re_live_key")
	if err := b.BlockSender("Maya@Chen.dev", true); err != nil {
		t.Fatalf("BlockSender: %v", err)
	}
	if blocked, err := st.IsSenderBlocked(b.user.ID, "maya@chen.dev"); err != nil || !blocked {
		t.Fatalf("blocked = %v, %v", blocked, err)
	}
	if err := b.BlockSender("maya@chen.dev", false); err != nil {
		t.Fatalf("UnblockSender: %v", err)
	}
	if err := b.BlockSender("maya@chen.dev", false); err == nil || !strings.Contains(err.Error(), "isn't blocked") {
		t.Fatalf("unblock missing = %v", err)
	}
	if err := b.BlockSender("@evil.example", true); err != nil {
		t.Fatalf("BlockSender domain: %v", err)
	}
	if blocked, _ := st.IsSenderBlocked(b.user.ID, "x@evil.example"); !blocked {
		t.Fatal("domain block should match addresses")
	}
	if err := b.BlockSender("evil.example", false); err != nil {
		t.Fatalf("unblock domain: %v", err)
	}
	if err := b.BlockSender("not-an-email", true); err == nil || !strings.Contains(err.Error(), "email address") {
		t.Fatalf("invalid block = %v", err)
	}
}

func TestReplyThreadsUnderLastMessage(t *testing.T) {
	rc := newResendCapture(t)
	_, st, b := newOutboundBackend(t, rc, "re_live_key")

	first, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hello", Body: "first"})
	if err != nil {
		t.Fatalf("Send new: %v", err)
	}
	reply, err := b.Send(tui.SendRequest{Mode: "reply", ThreadID: first.ThreadID, To: "maya@chen.dev", Subject: "Re: hello", Body: "second"})
	if err != nil {
		t.Fatalf("Send reply: %v", err)
	}
	if reply.ThreadID != first.ThreadID {
		t.Fatalf("reply thread = %q, want %q", reply.ThreadID, first.ThreadID)
	}
	if rc.sendCount() != 2 {
		t.Fatalf("send count = %d, want 2", rc.sendCount())
	}
	headers, _ := rc.lastSend()["headers"].(map[string]any)
	if headers["In-Reply-To"] != "<email_1@resend.dev>" || headers["References"] != "<email_1@resend.dev>" {
		t.Fatalf("reply headers = %v", headers)
	}
	if rc.lastSend()["subject"] != "Re: hello" || rc.lastSend()["text"] != "second" {
		t.Fatalf("reply payload = %v", rc.lastSend())
	}
	threads, err := st.ListThreads(b.user.ID)
	if err != nil {
		t.Fatalf("ListThreads: %v", err)
	}
	if len(threads) != 1 || threads[0].MessageCount != 2 {
		t.Fatalf("threads after reply = %+v", threads)
	}

	// Replying to a thread that isn't there fails before calling Resend.
	if _, err := b.Send(tui.SendRequest{Mode: "reply", ThreadID: "999", To: "maya@chen.dev", Subject: "Re: gone", Body: "hi"}); err == nil || !strings.Contains(err.Error(), "thread is gone") {
		t.Fatalf("reply to missing thread = %v", err)
	}
	if rc.sendCount() != 2 {
		t.Fatalf("missing-thread reply should not call Resend, sends=%d", rc.sendCount())
	}
}

func TestSendFailureMarksFailedAndRetryResends(t *testing.T) {
	rc := newResendCapture(t)
	_, st, b := newOutboundBackend(t, rc, "re_live_key")
	rc.setSendFn(func(w http.ResponseWriter, payload map[string]any) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"statusCode":422,"name":"daily_quota_exceeded","message":"You have reached your daily email sending quota."}`))
	})

	out, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hello", Body: "first try"})
	if err == nil || err.Error() != "Resend daily limit reached — try again after 00:00 UTC" {
		t.Fatalf("Send error = %v", err)
	}
	if out.MessageID == "" || out.ThreadID == "" || out.To != "maya@chen.dev" {
		t.Fatalf("failed outcome should still identify the stored message: %+v", out)
	}
	msgs, _ := st.ListUserMessages(b.user.ID)
	if len(msgs) != 1 {
		t.Fatalf("messages = %d, want 1", len(msgs))
	}
	if msgs[0].Status != "failed" || msgs[0].ErrorText != "Resend daily limit reached — try again after 00:00 UTC" || msgs[0].ResendID != "" {
		t.Fatalf("failed message = %+v", msgs[0])
	}

	// Retry with Resend healthy again: same row, now sent.
	rc.setSendFn(nil)
	retryOut, err := b.Retry(out.MessageID)
	if err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if retryOut.MessageID != out.MessageID || retryOut.ThreadID != out.ThreadID || retryOut.To != "maya@chen.dev" {
		t.Fatalf("retry outcome = %+v", retryOut)
	}
	if rc.sendCount() != 2 {
		t.Fatalf("send count = %d, want 2", rc.sendCount())
	}
	msgs, _ = st.ListUserMessages(b.user.ID)
	if len(msgs) != 1 {
		t.Fatalf("retry duplicated the message: %d rows", len(msgs))
	}
	if msgs[0].Status != "sent" || msgs[0].ResendID != "email_2" || msgs[0].MessageIDHeader != "<email_2@resend.dev>" || msgs[0].ErrorText != "" {
		t.Fatalf("message after retry = %+v", msgs[0])
	}

	// A sent message can't be retried, and an unknown id errors cleanly.
	if _, err := b.Retry(out.MessageID); err == nil || !strings.Contains(err.Error(), "can't be retried") {
		t.Fatalf("retry sent message = %v", err)
	}
	if _, err := b.Retry("nope"); err == nil || !strings.Contains(err.Error(), "can't be retried") {
		t.Fatalf("retry bad id = %v", err)
	}
}

func TestSendRateLimits(t *testing.T) {
	t.Run("per-minute", func(t *testing.T) {
		rc := newResendCapture(t)
		_, st, b := newOutboundBackend(t, rc, "re_live_key")
		for i := 0; i < perUserMinLimit; i++ {
			if _, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi", Body: "msg"}); err != nil {
				t.Fatalf("send %d: %v", i, err)
			}
		}
		_, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi", Body: "too fast"})
		if err == nil || !strings.Contains(err.Error(), "slow down — max 3 sends per minute, try again in") {
			t.Fatalf("minute limit error = %v", err)
		}
		if rc.sendCount() != perUserMinLimit {
			t.Fatalf("rate-limited send reached Resend: sends=%d", rc.sendCount())
		}
		msgs, _ := st.ListUserMessages(b.user.ID)
		if len(msgs) != perUserMinLimit {
			t.Fatalf("rate-limited send was stored: %d rows", len(msgs))
		}
	})

	t.Run("per-day", func(t *testing.T) {
		rc := newResendCapture(t)
		_, st, b := newOutboundBackend(t, rc, "re_live_key")
		b.limits = store.SendLimits{PerUserDay: 1}
		if _, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi", Body: "one"}); err != nil {
			t.Fatalf("first send: %v", err)
		}
		_, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi", Body: "two"})
		if err == nil || err.Error() != "you've hit today's send limit (1/day) — try again after 00:00 UTC" {
			t.Fatalf("day limit error = %v", err)
		}
		if msgs, _ := st.ListUserMessages(b.user.ID); len(msgs) != 1 {
			t.Fatalf("day-limited send was stored: %d rows", len(msgs))
		}
	})

	t.Run("global", func(t *testing.T) {
		rc := newResendCapture(t)
		_, _, b := newOutboundBackend(t, rc, "re_live_key")
		b.limits = store.SendLimits{GlobalDay: 1}
		if _, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi", Body: "one"}); err != nil {
			t.Fatalf("first send: %v", err)
		}
		_, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi", Body: "two"})
		if err == nil || err.Error() != "Resend daily limit reached — try again after 00:00 UTC" {
			t.Fatalf("global limit error = %v", err)
		}
		if rc.sendCount() != 1 {
			t.Fatalf("global-limited send reached Resend: sends=%d", rc.sendCount())
		}
	})
}

func TestSendResendErrorMapping(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		want      string
		retryable bool
	}{
		{
			name:   "daily quota",
			status: http.StatusUnprocessableEntity,
			body:   `{"statusCode":422,"name":"daily_quota_exceeded","message":"You have reached your daily email sending quota."}`,
			want:   "Resend daily limit reached — try again after 00:00 UTC",
		},
		{
			name:   "monthly quota",
			status: http.StatusUnprocessableEntity,
			body:   `{"statusCode":422,"name":"monthly_quota_exceeded","message":"You have reached your monthly email sending quota."}`,
			want:   "Resend monthly limit reached — sending resumes next month",
		},
		{
			name:      "rate limited",
			status:    http.StatusTooManyRequests,
			body:      `{"statusCode":429,"name":"rate_limit_exceeded","message":"Too many requests"}`,
			want:      "Resend is rate limiting sends — try again in a moment",
			retryable: true,
		},
		{
			name:   "bad api key",
			status: http.StatusUnauthorized,
			body:   `{"statusCode":401,"name":"validation_error","message":"API key is invalid"}`,
			want:   "Resend rejected the API key — check RESEND_API_KEY",
		},
		{
			name:      "server error",
			status:    http.StatusInternalServerError,
			body:      `{"statusCode":500,"name":"application_error","message":"Something went wrong"}`,
			want:      "Resend had a server error — try again in a moment",
			retryable: true,
		},
		{
			name:   "rejected message",
			status: http.StatusUnprocessableEntity,
			body:   `{"statusCode":422,"name":"validation_error","message":"Invalid to field"}`,
			want:   "Resend rejected the message — check the recipient address",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rc := newResendCapture(t)
			_, st, b := newOutboundBackend(t, rc, "re_live_key")
			rc.setSendFn(func(w http.ResponseWriter, payload map[string]any) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			before := time.Now()
			out, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi", Body: "msg"})
			msgs, _ := st.ListUserMessages(b.user.ID)
			if len(msgs) != 1 || msgs[0].ErrorText != tc.want {
				t.Fatalf("stored failure = %+v", msgs)
			}
			if tc.retryable {
				if err != nil {
					t.Fatalf("transient Send error = %v, want queued", err)
				}
				if !out.Queued {
					t.Fatalf("transient Send outcome = %+v, want Queued", out)
				}
				if msgs[0].Status != "queued" || msgs[0].Attempts != 1 {
					t.Fatalf("transient failure should stay queued: %+v", msgs[0])
				}
				if msgs[0].NextAttemptAt.Before(before.Add(outboundBaseBackoff - time.Second)) {
					t.Fatalf("next attempt = %v, want ~%v backoff", msgs[0].NextAttemptAt, outboundBaseBackoff)
				}
				return
			}
			if err == nil || err.Error() != tc.want {
				t.Fatalf("Send error = %v, want %q", err, tc.want)
			}
			if out.Queued {
				t.Fatalf("terminal failure outcome = %+v, want not queued", out)
			}
			if msgs[0].Status != "failed" {
				t.Fatalf("terminal failure status = %q, want failed", msgs[0].Status)
			}
		})
	}

	t.Run("network", func(t *testing.T) {
		rc := newResendCapture(t)
		_, st, b := newOutboundBackend(t, rc, "re_live_key")
		b.mailer.BaseURL = "http://127.0.0.1:1"
		out, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi", Body: "msg"})
		if err != nil {
			t.Fatalf("network error = %v, want queued", err)
		}
		if !out.Queued {
			t.Fatalf("network outcome = %+v, want Queued", out)
		}
		msgs, _ := st.ListUserMessages(b.user.ID)
		if len(msgs) != 1 || msgs[0].Status != "queued" || msgs[0].ErrorText != "couldn't reach Resend — try again" {
			t.Fatalf("stored network failure = %+v", msgs)
		}
	})
}

func TestSendWithoutAPIKeyAndValidation(t *testing.T) {
	rc := newResendCapture(t)
	_, st, b := newOutboundBackend(t, rc, "")

	// No API key: no Resend call, no stored row, clear message.
	if _, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi", Body: "msg"}); err == nil || err.Error() != "Resend isn't configured on this server — set RESEND_API_KEY" {
		t.Fatalf("no-key Send error = %v", err)
	}
	if rc.sendCount() != 0 {
		t.Fatalf("no-key send called Resend: %d", rc.sendCount())
	}
	if msgs, _ := st.ListUserMessages(b.user.ID); len(msgs) != 0 {
		t.Fatalf("no-key send stored rows: %+v", msgs)
	}

	// Validation guards the backend even if the TUI is bypassed.
	for _, tc := range []struct {
		name string
		req  tui.SendRequest
		want string
	}{
		{"bad address", tui.SendRequest{Mode: "new", To: "not-an-email", Subject: "s", Body: "b"}, "that doesn't look like an email address"},
		{"empty subject", tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "  ", Body: "b"}, "add a subject"},
		{"empty body", tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "s", Body: "  "}, "write a message first"},
	} {
		if _, err := b.Send(tc.req); err == nil || err.Error() != tc.want {
			t.Fatalf("%s error = %v, want %q", tc.name, err, tc.want)
		}
	}
	if rc.sendCount() != 0 {
		t.Fatalf("invalid sends called Resend: %d", rc.sendCount())
	}

	// A failed message can't be retried without a key, and stays failed.
	rc2 := newResendCapture(t)
	_, st2, b2 := newOutboundBackend(t, rc2, "re_live_key")
	rc2.setSendFn(func(w http.ResponseWriter, payload map[string]any) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"statusCode":422,"name":"validation_error","message":"Invalid to field"}`))
	})
	out, err := b2.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi", Body: "msg"})
	if err == nil || out.MessageID == "" {
		t.Fatalf("failed send = %+v, %v", out, err)
	}
	b2.mailer = resend.New("")
	retryOut, err := b2.Retry(out.MessageID)
	if err == nil || err.Error() != "Resend isn't configured on this server — set RESEND_API_KEY" {
		t.Fatalf("no-key Retry error = %v", err)
	}
	if retryOut.MessageID != out.MessageID {
		t.Fatalf("no-key Retry outcome = %+v, want message id preserved", retryOut)
	}
	msgs, _ := st2.ListUserMessages(b2.user.ID)
	if len(msgs) != 1 || msgs[0].Status != "failed" {
		t.Fatalf("message after no-key retry = %+v", msgs)
	}
}

func TestSendRetriesMessageIDLookup(t *testing.T) {
	rc := newResendCapture(t)
	var gets atomic.Int32
	rc.getFn = func(w http.ResponseWriter, id string) {
		w.Header().Set("Content-Type", "application/json")
		if gets.Add(1) == 1 {
			// Resend can briefly return a null message_id right after send.
			_, _ = w.Write([]byte(`{"id":"` + id + `","message_id":null}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"` + id + `","message_id":"<` + id + `@resend.dev>"}`))
	}
	_, st, b := newOutboundBackend(t, rc, "re_live_key")
	if _, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi", Body: "msg"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if n := gets.Load(); n != 2 {
		t.Fatalf("message id lookups = %d, want 2", n)
	}
	msgs, _ := st.ListUserMessages(b.user.ID)
	if len(msgs) != 1 || msgs[0].MessageIDHeader != "<email_1@resend.dev>" || msgs[0].Status != "sent" {
		t.Fatalf("stored message = %+v", msgs)
	}
}
