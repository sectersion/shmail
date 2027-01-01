package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sectersion/shmail/internal/resend"
	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestWorker(st *store.Store, mailer *resend.Client, policy outboundPolicy, now func() time.Time) *outboundWorker {
	logger := discardLogger()
	return &outboundWorker{
		delivery: outboundDelivery{
			st:     st,
			mailer: mailer,
			policy: policy,
			logger: logger,
		},
		pollInterval: 10 * time.Millisecond,
		now:          now,
		wake:         make(chan struct{}, 1),
		logger:       logger,
	}
}

func onlyMessage(t *testing.T, st *store.Store, userID int64) store.Message {
	t.Helper()
	msgs, err := st.ListUserMessages(userID)
	if err != nil {
		t.Fatalf("ListUserMessages: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("messages = %d, want 1: %+v", len(msgs), msgs)
	}
	return msgs[0]
}

func TestOutboundBackoff(t *testing.T) {
	policy := outboundPolicy{BaseBackoff: 30 * time.Second, MaxBackoff: 5 * time.Minute}
	want := []time.Duration{
		30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute,
		5 * time.Minute, 5 * time.Minute, 5 * time.Minute,
	}
	for i, w := range want {
		if got := outboundBackoff(policy, i+1); got != w {
			t.Fatalf("backoff(%d) = %v, want %v", i+1, got, w)
		}
	}
	if got := outboundBackoff(outboundPolicy{}, 0); got != outboundBaseBackoff {
		t.Fatalf("zero policy backoff(0) = %v, want %v", got, outboundBaseBackoff)
	}
}

func TestOutboundWorkerRetriesWithExponentialBackoff(t *testing.T) {
	rc := newResendCapture(t)
	_, st, b := newOutboundBackend(t, rc, "re_live_key")
	rc.setSendFn(func(w http.ResponseWriter, payload map[string]any) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"statusCode":500,"name":"application_error","message":"boom"}`))
	})
	out, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hello", Body: "retry me"})
	if err != nil || !out.Queued {
		t.Fatalf("Send = %+v, %v; want queued", out, err)
	}
	first := onlyMessage(t, st, b.user.ID)
	if first.Status != "queued" || first.Attempts != 1 {
		t.Fatalf("after first failure = %+v", first)
	}

	now := first.NextAttemptAt
	worker := newTestWorker(st, rc.client("re_live_key"), outboundPolicy{
		Lease: time.Minute, BaseBackoff: 10 * time.Second, MaxBackoff: time.Minute, MaxAttempts: 5,
	}, func() time.Time { return now })

	// Before the backoff elapses, nothing is claimed.
	now = first.NextAttemptAt.Add(-time.Second)
	if n, err := worker.runOnce(context.Background(), now); err != nil || n != 0 {
		t.Fatalf("runOnce before due = %d, %v", n, err)
	}
	if rc.sendCount() != 1 {
		t.Fatalf("send count before due = %d", rc.sendCount())
	}

	// Due attempt fails again; delay doubles from 10s to 20s for attempt 2.
	now = first.NextAttemptAt
	if n, err := worker.runOnce(context.Background(), now); err != nil || n != 1 {
		t.Fatalf("runOnce due = %d, %v", n, err)
	}
	second := onlyMessage(t, st, b.user.ID)
	if second.Status != "queued" || second.Attempts != 2 || second.ErrorText != "Resend had a server error — try again in a moment" {
		t.Fatalf("after worker retry = %+v", second)
	}
	if !second.NextAttemptAt.Equal(now.Add(20 * time.Second)) {
		t.Fatalf("second next attempt = %v, want %v", second.NextAttemptAt, now.Add(20*time.Second))
	}

	// Resend recovers; the next due attempt succeeds and clears the error.
	rc.setSendFn(nil)
	now = second.NextAttemptAt
	if n, err := worker.runOnce(context.Background(), now); err != nil || n != 1 {
		t.Fatalf("runOnce recovery = %d, %v", n, err)
	}
	final := onlyMessage(t, st, b.user.ID)
	if final.Status != "sent" || final.Attempts != 3 || final.ResendID != "email_3" || final.ErrorText != "" || !final.NextAttemptAt.IsZero() {
		t.Fatalf("recovered message = %+v", final)
	}
	if rc.sendCount() != 3 {
		t.Fatalf("send count = %d, want 3", rc.sendCount())
	}
	keys := rc.idempotencyKeys()
	if len(keys) != 3 {
		t.Fatalf("idempotency keys = %v", keys)
	}
	wantKey := "shmail-msg-" + strconv.FormatInt(first.ID, 10)
	for i, k := range keys {
		if k != wantKey {
			t.Fatalf("idempotency key %d = %q, want %q", i, k, wantKey)
		}
	}
	if n, err := worker.runOnce(context.Background(), now.Add(time.Hour)); err != nil || n != 0 {
		t.Fatalf("runOnce after sent = %d, %v", n, err)
	}
}

func TestOutboundWorkerGivesUpAfterMaxAttempts(t *testing.T) {
	rc := newResendCapture(t)
	_, st, b := newOutboundBackend(t, rc, "re_live_key")
	rc.setSendFn(func(w http.ResponseWriter, payload map[string]any) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"statusCode":503,"name":"application_error","message":"down"}`))
	})
	out, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hello", Body: "give up"})
	if err != nil || !out.Queued {
		t.Fatalf("Send = %+v, %v; want queued", out, err)
	}
	msg := onlyMessage(t, st, b.user.ID)
	now := msg.NextAttemptAt
	worker := newTestWorker(st, rc.client("re_live_key"), outboundPolicy{
		Lease: time.Minute, BaseBackoff: 10 * time.Second, MaxBackoff: time.Minute, MaxAttempts: 3,
	}, func() time.Time { return now })

	// Attempt 2.
	if n, err := worker.runOnce(context.Background(), now); err != nil || n != 1 {
		t.Fatalf("attempt 2 = %d, %v", n, err)
	}
	msg = onlyMessage(t, st, b.user.ID)
	if msg.Status != "queued" || msg.Attempts != 2 {
		t.Fatalf("after attempt 2 = %+v", msg)
	}
	// Attempt 3 hits MaxAttempts and becomes terminal.
	now = msg.NextAttemptAt
	if n, err := worker.runOnce(context.Background(), now); err != nil || n != 1 {
		t.Fatalf("attempt 3 = %d, %v", n, err)
	}
	msg = onlyMessage(t, st, b.user.ID)
	if msg.Status != "failed" || msg.Attempts != 3 || !msg.NextAttemptAt.IsZero() {
		t.Fatalf("after max attempts = %+v", msg)
	}
	if !strings.Contains(msg.ErrorText, "gave up after 3 attempts") || !strings.Contains(msg.ErrorText, "Resend had a server error") {
		t.Fatalf("max-attempt error = %q", msg.ErrorText)
	}
	if rc.sendCount() != 3 {
		t.Fatalf("send count = %d, want 3", rc.sendCount())
	}
	if n, err := worker.runOnce(context.Background(), now.Add(time.Hour)); err != nil || n != 0 {
		t.Fatalf("runOnce after failure = %d, %v", n, err)
	}
}

func TestOutboundWorkerRecoversReservedAndLeasedMessages(t *testing.T) {
	rc := newResendCapture(t)
	_, st, b := newOutboundBackend(t, rc, "re_live_key")
	base := time.Unix(1700000000, 0).UTC()

	// Crash after reserve, before the interactive attempt starts.
	reserved, _, err := st.ReserveOutbound(store.OutboundRequest{
		UserID: b.user.ID, FromName: "oliver", FromAddr: "oliver@" + b.cfg.Domain,
		ToAddrs: []string{"maya@chen.dev"}, Subject: "reserved crash", BodyText: "body",
	}, b.limits, base)
	if err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}
	// Crash during an attempt: lease expires and the worker reclaims it.
	leased, _, err := st.ReserveOutbound(store.OutboundRequest{
		UserID: b.user.ID, FromName: "oliver", FromAddr: "oliver@" + b.cfg.Domain,
		ToAddrs: []string{"maya@chen.dev"}, Subject: "leased crash", BodyText: "body",
	}, b.limits, base.Add(time.Minute))
	if err != nil {
		t.Fatalf("ReserveOutbound second: %v", err)
	}
	if _, err := st.StartOutboundAttempt(leased.ID, base.Add(time.Minute), time.Minute); err != nil {
		t.Fatalf("StartOutboundAttempt: %v", err)
	}

	worker := newTestWorker(st, rc.client("re_live_key"), outboundPolicy{
		Lease: time.Minute, BaseBackoff: 10 * time.Second, MaxBackoff: time.Minute, MaxAttempts: 5,
	}, time.Now)

	// At base+29s the reserved row is still in its grace window; the leased
	// row is also not due yet.
	if n, err := worker.runOnce(context.Background(), base.Add(29*time.Second)); err != nil || n != 0 {
		t.Fatalf("runOnce before grace = %d, %v", n, err)
	}
	// At base+30s the reserved row is recovered and sent.
	if n, err := worker.runOnce(context.Background(), base.Add(store.OutboundReserveGrace)); err != nil || n != 1 {
		t.Fatalf("runOnce reserved = %d, %v", n, err)
	}
	msgs, err := st.ListUserMessages(b.user.ID)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("messages = %+v, %v", msgs, err)
	}
	byID := map[int64]store.Message{}
	for _, m := range msgs {
		byID[m.ID] = m
	}
	gotReserved := byID[reserved.ID]
	if gotReserved.Status != "sent" || gotReserved.Attempts != 1 {
		t.Fatalf("recovered reserved = %+v", gotReserved)
	}
	// The leased row is still within its lease at base+60s? It expires at
	// base+2m (attempt started at base+1m with a one-minute lease).
	if n, err := worker.runOnce(context.Background(), base.Add(time.Minute+30*time.Second)); err != nil || n != 0 {
		t.Fatalf("runOnce during lease = %d, %v", n, err)
	}
	if n, err := worker.runOnce(context.Background(), base.Add(2*time.Minute)); err != nil || n != 1 {
		t.Fatalf("runOnce after lease = %d, %v", n, err)
	}
	gotLeased := onlyMessageByID(t, st, b.user.ID, leased.ID)
	if gotLeased.Status != "sent" || gotLeased.Attempts != 2 {
		t.Fatalf("recovered leased = %+v", gotLeased)
	}
	if rc.sendCount() != 2 {
		t.Fatalf("send count = %d, want 2", rc.sendCount())
	}
	keys := rc.idempotencyKeys()
	for i, m := range []store.Message{reserved, leased} {
		want := "shmail-msg-" + strconv.FormatInt(m.ID, 10)
		if keys[i] != want {
			t.Fatalf("idempotency key %d = %q, want %q", i, keys[i], want)
		}
	}
}

func onlyMessageByID(t *testing.T, st *store.Store, userID, id int64) store.Message {
	t.Helper()
	msgs, err := st.ListUserMessages(userID)
	if err != nil {
		t.Fatalf("ListUserMessages: %v", err)
	}
	for _, m := range msgs {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("message %d not found in %+v", id, msgs)
	return store.Message{}
}

func TestOutboundWorkerAvoidsDoubleSendWithIdempotencyKey(t *testing.T) {
	var (
		mu       sync.Mutex
		accepted = map[string]string{}
		created  int
		requests int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/emails/") {
			id := strings.TrimPrefix(r.URL.Path, "/emails/")
			_, _ = w.Write([]byte(`{"id":"` + id + `","message_id":"<` + id + `@resend.dev>"}`))
			return
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode payload: %v", err)
		}
		key := r.Header.Get("Idempotency-Key")
		mu.Lock()
		requests++
		n := requests
		id, ok := accepted[key]
		if !ok {
			created++
			id = fmt.Sprintf("email_%d", created)
			accepted[key] = id
		}
		mu.Unlock()
		if n == 1 {
			// Simulate Resend accepting the message but the response being
			// lost in transit: the client sees a retryable 502.
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"name":"application_error","message":"lost response"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"` + id + `"}`))
	}))
	t.Cleanup(srv.Close)

	_, st, b := newOutboundBackend(t, nil, "re_live_key")
	b.mailer = resend.New("re_live_key")
	b.mailer.BaseURL = srv.URL
	out, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "once", Body: "only once"})
	if err != nil || !out.Queued {
		t.Fatalf("Send = %+v, %v; want queued after lost response", out, err)
	}
	msg := onlyMessage(t, st, b.user.ID)
	if msg.Status != "queued" || msg.Attempts != 1 {
		t.Fatalf("after lost response = %+v", msg)
	}

	now := msg.NextAttemptAt
	worker := newTestWorker(st, b.mailer, outboundPolicy{
		Lease: time.Minute, BaseBackoff: 10 * time.Second, MaxBackoff: time.Minute, MaxAttempts: 5,
	}, func() time.Time { return now })
	if n, err := worker.runOnce(context.Background(), now); err != nil || n != 1 {
		t.Fatalf("runOnce retry = %d, %v", n, err)
	}
	got := onlyMessage(t, st, b.user.ID)
	if got.Status != "sent" || got.ResendID != "email_1" || got.Attempts != 2 {
		t.Fatalf("after idempotent retry = %+v", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if created != 1 || requests != 2 {
		t.Fatalf("created=%d requests=%d, want one accepted message across two HTTP attempts", created, requests)
	}
	if len(accepted) != 1 {
		t.Fatalf("accepted keys = %v, want one", accepted)
	}
	for key := range accepted {
		if key != "shmail-msg-"+strconv.FormatInt(got.ID, 10) {
			t.Fatalf("accepted key = %q", key)
		}
	}
}

func TestOutboundWorkerRunDrainsOnStartup(t *testing.T) {
	rc := newResendCapture(t)
	_, st, b := newOutboundBackend(t, rc, "re_live_key")
	// A queued message whose grace/backoff already elapsed, as after a crash.
	base := time.Now().Add(-2 * time.Minute)
	msg, _, err := st.ReserveOutbound(store.OutboundRequest{
		UserID: b.user.ID, FromName: "oliver", FromAddr: "oliver@" + b.cfg.Domain,
		ToAddrs: []string{"maya@chen.dev"}, Subject: "startup", BodyText: "drain me",
	}, b.limits, base)
	if err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}
	rc.setSendFn(func(w http.ResponseWriter, payload map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"email_startup"}`))
	})
	worker := newTestWorker(st, rc.client("re_live_key"), defaultOutboundPolicy(), time.Now)
	worker.pollInterval = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		got := onlyMessageByID(t, st, b.user.ID, msg.ID)
		if got.Status == "sent" {
			if got.ResendID != "email_startup" {
				cancel()
				t.Fatalf("drained message = %+v", got)
			}
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("worker did not drain the due message on startup: %+v", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not stop after cancel")
	}
}
