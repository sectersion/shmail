package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
)

func TestScheduleSendBackendLifecycle(t *testing.T) {
	rc := newResendCapture(t)
	cfg, st, b := newOutboundBackend(t, rc, "re_live_key")
	sendAt := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second)

	out, err := b.ScheduleSend(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "later", Body: "scheduled body"}, sendAt)
	if err != nil {
		t.Fatalf("ScheduleSend: %v", err)
	}
	if out.MessageID == "" || out.ThreadID == "" || out.To != "maya@chen.dev" || out.Queued {
		t.Fatalf("schedule outcome = %+v", out)
	}
	if rc.sendCount() != 0 {
		t.Fatalf("scheduling called Resend: %d sends", rc.sendCount())
	}
	msg := onlyMessage(t, st, b.user.ID)
	if msg.Status != "queued" || !msg.ScheduledAt.Equal(sendAt) || !msg.NextAttemptAt.Equal(sendAt) || msg.Attempts != 0 {
		t.Fatalf("stored scheduled message = %+v", msg)
	}
	if msg.FromAddr != "oliver@"+cfg.Domain || msg.FromName != "oliver" {
		t.Fatalf("scheduled from = %q <%q>", msg.FromName, msg.FromAddr)
	}

	items, err := b.Scheduled()
	if err != nil || len(items) != 1 {
		t.Fatalf("Scheduled = %+v, %v", items, err)
	}
	if items[0].ID != out.MessageID || items[0].ThreadID != out.ThreadID || items[0].To != "maya@chen.dev" ||
		items[0].Subject != "later" || !items[0].SendAt.Equal(sendAt) || items[0].Attempts != 0 {
		t.Fatalf("scheduled item = %+v", items[0])
	}

	// Reschedule to a new time.
	newAt := sendAt.Add(90 * time.Minute)
	if err := b.Reschedule(out.MessageID, newAt); err != nil {
		t.Fatalf("Reschedule: %v", err)
	}
	msg = onlyMessage(t, st, b.user.ID)
	if !msg.ScheduledAt.Equal(newAt) || !msg.NextAttemptAt.Equal(newAt) {
		t.Fatalf("rescheduled message = %+v", msg)
	}
	if err := b.Reschedule(out.MessageID, time.Now().Add(-time.Minute)); err == nil || !strings.Contains(err.Error(), "future") {
		t.Fatalf("past Reschedule error = %v", err)
	}

	// Cancel removes it and reports a clear error on a second attempt.
	if err := b.CancelScheduled(out.MessageID); err != nil {
		t.Fatalf("CancelScheduled: %v", err)
	}
	if msgs, _ := st.ListUserMessages(b.user.ID); len(msgs) != 0 {
		t.Fatalf("messages after cancel = %+v", msgs)
	}
	if err := b.CancelScheduled(out.MessageID); err == nil || !strings.Contains(err.Error(), "can't be cancelled") {
		t.Fatalf("second CancelScheduled error = %v", err)
	}
	if items, err := b.Scheduled(); err != nil || len(items) != 0 {
		t.Fatalf("Scheduled after cancel = %+v, %v", items, err)
	}
	if err := b.Reschedule(out.MessageID, newAt); err == nil || !strings.Contains(err.Error(), "can't be changed") {
		t.Fatalf("Reschedule missing error = %v", err)
	}

	// Validation, past times, and missing API key are handled before storing.
	if _, err := b.ScheduleSend(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "past", Body: "x"}, time.Now().Add(-time.Minute)); err == nil || !strings.Contains(err.Error(), "future") {
		t.Fatalf("past ScheduleSend error = %v", err)
	}
	if _, err := b.ScheduleSend(tui.SendRequest{Mode: "new", To: "nope", Subject: "bad", Body: "x"}, sendAt); err == nil || !strings.Contains(err.Error(), "email address") {
		t.Fatalf("bad recipient ScheduleSend error = %v", err)
	}
	if _, err := b.ScheduleSend(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "no body", Body: "  "}, sendAt); err == nil || err.Error() != "write a message first" {
		t.Fatalf("empty body ScheduleSend error = %v", err)
	}
	noKey := b
	noKey.mailer = rc.client("")
	if _, err := noKey.ScheduleSend(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hi", Body: "x"}, sendAt); err != errNoResendKey {
		t.Fatalf("no-key ScheduleSend error = %v", err)
	}
	if msgs, _ := st.ListUserMessages(b.user.ID); len(msgs) != 0 {
		t.Fatalf("rejected schedules stored rows: %+v", msgs)
	}
}

func TestScheduleSendReplyHeadersAndRateLimit(t *testing.T) {
	rc := newResendCapture(t)
	_, st, b := newOutboundBackend(t, rc, "re_live_key")
	first, err := b.Send(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "hello", Body: "first"})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	sendAt := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	out, err := b.ScheduleSend(tui.SendRequest{Mode: "reply", ThreadID: first.ThreadID, To: "maya@chen.dev", Subject: "Re: hello", Body: "later reply"}, sendAt)
	if err != nil {
		t.Fatalf("ScheduleSend reply: %v", err)
	}
	if out.ThreadID != first.ThreadID {
		t.Fatalf("reply thread = %q, want %q", out.ThreadID, first.ThreadID)
	}
	msgs, err := st.ListUserMessages(b.user.ID)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("messages = %+v, %v", msgs, err)
	}
	var scheduled store.Message
	for _, m := range msgs {
		if m.Status == "queued" {
			scheduled = m
		}
	}
	if scheduled.ID == 0 || scheduled.InReplyTo != "<email_1@resend.dev>" || scheduled.Refs != "<email_1@resend.dev>" {
		t.Fatalf("scheduled reply headers = %+v", scheduled)
	}

	// Daily limit applies to the scheduled day.
	b.limits = store.SendLimits{PerUserDay: 1, PerUserMin: 10, GlobalDay: 60}
	future := sendAt.Add(24 * time.Hour)
	if _, err := b.ScheduleSend(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "same day", Body: "x"}, sendAt.Add(30*time.Minute)); err == nil || !strings.Contains(err.Error(), "already scheduled 1 messages for that day") {
		t.Fatalf("scheduled day limit error = %v", err)
	}
	if _, err := b.ScheduleSend(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "other day", Body: "x"}, future); err != nil {
		t.Fatalf("schedule on another day: %v", err)
	}
}

func TestOutboundWorkerSendsScheduledAtDueTime(t *testing.T) {
	rc := newResendCapture(t)
	_, st, b := newOutboundBackend(t, rc, "re_live_key")
	sendAt := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second)
	out, err := b.ScheduleSend(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "due", Body: "at due time"}, sendAt)
	if err != nil {
		t.Fatalf("ScheduleSend: %v", err)
	}
	now := sendAt
	worker := newTestWorker(st, rc.client("re_live_key"), defaultOutboundPolicy(), func() time.Time { return now })

	if n, err := worker.runOnce(context.Background(), sendAt.Add(-time.Second)); err != nil || n != 0 {
		t.Fatalf("runOnce before due = %d, %v", n, err)
	}
	if rc.sendCount() != 0 {
		t.Fatalf("worker sent scheduled mail early: %d sends", rc.sendCount())
	}
	now = sendAt
	if n, err := worker.runOnce(context.Background(), sendAt); err != nil || n != 1 {
		t.Fatalf("runOnce at due = %d, %v", n, err)
	}
	if rc.sendCount() != 1 {
		t.Fatalf("send count = %d, want 1", rc.sendCount())
	}
	got := onlyMessage(t, st, b.user.ID)
	if got.Status != "sent" || got.ResendID != "email_1" || got.Attempts != 1 || got.ErrorText != "" {
		t.Fatalf("sent scheduled message = %+v", got)
	}
	if !got.CreatedAt.Equal(sendAt) || !got.ScheduledAt.Equal(sendAt) || !got.NextAttemptAt.IsZero() {
		t.Fatalf("sent scheduled timestamps = %+v", got)
	}
	if keys := rc.idempotencyKeys(); len(keys) != 1 || keys[0] != "shmail-msg-"+out.MessageID {
		t.Fatalf("scheduled idempotency keys = %v", keys)
	}
	if items, err := b.Scheduled(); err != nil || len(items) != 0 {
		t.Fatalf("scheduled after send = %+v, %v", items, err)
	}
}

func TestScheduledSendSurvivesTransientFailureAndCancelPreventsSend(t *testing.T) {
	rc := newResendCapture(t)
	_, st, b := newOutboundBackend(t, rc, "re_live_key")
	rc.setSendFn(func(w http.ResponseWriter, payload map[string]any) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"name":"application_error","message":"lost"}`))
	})
	sendAt := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	out, err := b.ScheduleSend(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "retry due", Body: "x"}, sendAt)
	if err != nil {
		t.Fatalf("ScheduleSend: %v", err)
	}
	worker := newTestWorker(st, rc.client("re_live_key"), outboundPolicy{
		Lease: time.Minute, BaseBackoff: 10 * time.Second, MaxBackoff: time.Minute, MaxAttempts: 5,
	}, time.Now)
	if n, err := worker.runOnce(context.Background(), sendAt); err != nil || n != 1 {
		t.Fatalf("runOnce due failure = %d, %v", n, err)
	}
	msg := onlyMessage(t, st, b.user.ID)
	if msg.Status != "queued" || msg.Attempts != 1 || msg.ErrorText == "" || msg.NextAttemptAt.Equal(sendAt) {
		t.Fatalf("scheduled transient failure = %+v", msg)
	}
	if !msg.ScheduledAt.Equal(sendAt) {
		t.Fatalf("transient retry lost scheduled_at: %+v", msg)
	}
	// While retrying, cancel/reschedule are locked.
	if err := b.CancelScheduled(out.MessageID); err == nil || !strings.Contains(err.Error(), "can't be cancelled") {
		t.Fatalf("cancel retrying scheduled = %v", err)
	}
	rc.setSendFn(nil)
	if n, err := worker.runOnce(context.Background(), msg.NextAttemptAt); err != nil || n != 1 {
		t.Fatalf("runOnce scheduled retry = %d, %v", n, err)
	}
	msg = onlyMessage(t, st, b.user.ID)
	if msg.Status != "sent" || msg.Attempts != 2 {
		t.Fatalf("scheduled retry result = %+v", msg)
	}

	// Cancelling an unattempted schedule before its due time prevents any send.
	rc2 := newResendCapture(t)
	_, st2, b2 := newOutboundBackend(t, rc2, "re_live_key")
	out2, err := b2.ScheduleSend(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "cancel me", Body: "x"}, sendAt.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("ScheduleSend second: %v", err)
	}
	if err := b2.CancelScheduled(out2.MessageID); err != nil {
		t.Fatalf("CancelScheduled second: %v", err)
	}
	w2 := newTestWorker(st2, rc2.client("re_live_key"), defaultOutboundPolicy(), time.Now)
	if n, err := w2.runOnce(context.Background(), sendAt.Add(3*time.Hour)); err != nil || n != 0 {
		t.Fatalf("runOnce after cancel = %d, %v", n, err)
	}
	if rc2.sendCount() != 0 {
		t.Fatalf("cancelled scheduled message reached Resend: %d", rc2.sendCount())
	}
}

func TestScheduleCommandModeListCancelReschedule(t *testing.T) {
	rc := newResendCapture(t)
	_, _, b := newOutboundBackend(t, rc, "re_live_key")
	firstAt := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second)
	secondAt := firstAt.Add(24 * time.Hour)
	out1, err := b.ScheduleSend(tui.SendRequest{Mode: "new", To: "maya@chen.dev", Subject: "first scheduled", Body: "x"}, firstAt)
	if err != nil {
		t.Fatalf("ScheduleSend first: %v", err)
	}
	out2, err := b.ScheduleSend(tui.SendRequest{Mode: "new", To: "arjun@patel.codes", Subject: "second scheduled", Body: "x"}, secondAt)
	if err != nil {
		t.Fatalf("ScheduleSend second: %v", err)
	}

	var buf bytes.Buffer
	if err := runScheduleCommand(&buf, b, []string{"list"}); err != nil {
		t.Fatalf("schedule list: %v", err)
	}
	text := buf.String()
	if !strings.Contains(text, out1.MessageID) || !strings.Contains(text, "first scheduled") ||
		!strings.Contains(text, "maya@chen.dev") || !strings.Contains(text, firstAt.Format("2006-01-02 15:04 UTC")) ||
		!strings.Contains(text, out2.MessageID) || !strings.Contains(text, "arjun@patel.codes") {
		t.Fatalf("schedule list output:\n%s", text)
	}

	buf.Reset()
	if err := runScheduleCommand(&buf, b, []string{"list", "--json"}); err != nil {
		t.Fatalf("schedule list --json: %v", err)
	}
	var listed []jsonScheduledMessage
	if err := json.Unmarshal(buf.Bytes(), &listed); err != nil {
		t.Fatalf("decode schedule json: %v\n%s", err, buf.String())
	}
	if len(listed) != 2 || listed[0].ID != out1.MessageID || listed[0].Subject != "first scheduled" ||
		listed[0].SendAt != firstAt.Format(time.RFC3339) || listed[1].ID != out2.MessageID {
		t.Fatalf("schedule json = %+v", listed)
	}

	// Reschedule the first message, text then JSON.
	newAt := firstAt.Add(3 * time.Hour)
	buf.Reset()
	if err := runScheduleCommand(&buf, b, []string{"reschedule", out1.MessageID, newAt.UTC().Format("2006-01-02 15:04")}); err != nil {
		t.Fatalf("schedule reschedule: %v", err)
	}
	if !strings.Contains(buf.String(), "rescheduled message "+out1.MessageID) || !strings.Contains(buf.String(), newAt.Format("2006-01-02 15:04 UTC")) {
		t.Fatalf("reschedule output: %q", buf.String())
	}
	buf.Reset()
	reschedAt := newAt.Add(time.Hour).UTC().Truncate(time.Minute)
	if err := runScheduleCommand(&buf, b, []string{"reschedule", "--json", out1.MessageID, reschedAt.Format("2006-01-02 15:04")}); err != nil {
		t.Fatalf("schedule reschedule json: %v", err)
	}
	var resched struct {
		MessageID string `json:"message_id"`
		SendAt    string `json:"send_at"`
	}
	if err := json.Unmarshal(buf.Bytes(), &resched); err != nil || resched.MessageID != out1.MessageID || resched.SendAt != reschedAt.Format(time.RFC3339) {
		t.Fatalf("reschedule json = %+v, %v\n%s", resched, err, buf.String())
	}

	// Cancel text then JSON.
	buf.Reset()
	if err := runScheduleCommand(&buf, b, []string{"cancel", out2.MessageID}); err != nil {
		t.Fatalf("schedule cancel: %v", err)
	}
	if !strings.Contains(buf.String(), "cancelled scheduled message "+out2.MessageID) {
		t.Fatalf("cancel output: %q", buf.String())
	}
	buf.Reset()
	if err := runScheduleCommand(&buf, b, []string{"cancel", "--json", out1.MessageID}); err != nil {
		t.Fatalf("schedule cancel json: %v", err)
	}
	var cancelled struct {
		Cancelled string `json:"cancelled"`
	}
	if err := json.Unmarshal(buf.Bytes(), &cancelled); err != nil || cancelled.Cancelled != out1.MessageID {
		t.Fatalf("cancel json = %+v, %v\n%s", cancelled, err, buf.String())
	}

	buf.Reset()
	if err := runScheduleCommand(&buf, b, []string{"list"}); err != nil {
		t.Fatalf("empty schedule list: %v", err)
	}
	if strings.TrimSpace(buf.String()) != "no scheduled messages" {
		t.Fatalf("empty schedule list = %q", buf.String())
	}

	for _, args := range [][]string{
		{"bogus"},
		{"cancel"},
		{"reschedule", "1"},
		{"reschedule", "1", "not-a-time"},
		{"reschedule", "999", firstAt.Add(time.Hour).Format("2006-01-02 15:04")},
	} {
		buf.Reset()
		if err := runScheduleCommand(&buf, b, args); err == nil {
			t.Fatalf("schedule %v unexpectedly succeeded", args)
		}
	}
}
func TestSSHCommandScheduleManagement(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now()
	signer, fp := newClientKey(t)
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(fp), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	sendAt := time.Now().UTC().Add(3 * time.Hour).Truncate(time.Second)
	msg, _, err := st.ReserveScheduledOutbound(store.OutboundRequest{
		UserID: owner.ID, FromName: owner.Username, FromAddr: owner.Username + "@" + cfg.Domain,
		ToAddrs: []string{"maya@chen.dev"}, Subject: "ssh scheduled", BodyText: "body",
	}, store.SendLimits{PerUserDay: 10, PerUserMin: 3, GlobalDay: 60}, now, sendAt)
	if err != nil {
		t.Fatalf("ReserveScheduledOutbound: %v", err)
	}

	out, errOut, code := runSSHCommand(t, addr, cfg.Owner, signer, "schedule list", "")
	if code != 0 || errOut != "" || !strings.Contains(out, fmt.Sprintf("%d", msg.ID)) || !strings.Contains(out, "ssh scheduled") || !strings.Contains(out, sendAt.Format("2006-01-02 15:04 UTC")) {
		t.Fatalf("schedule list exit=%d out=%q err=%q", code, out, errOut)
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "schedule list --json", "")
	if code != 0 || errOut != "" {
		t.Fatalf("schedule list --json exit=%d out=%q err=%q", code, out, errOut)
	}
	var listed []jsonScheduledMessage
	if err := json.Unmarshal([]byte(out), &listed); err != nil || len(listed) != 1 || listed[0].Subject != "ssh scheduled" || listed[0].SendAt != sendAt.Format(time.RFC3339) {
		t.Fatalf("schedule json = %+v, %v; %q", listed, err, out)
	}

	newAt := sendAt.Add(time.Hour).UTC().Truncate(time.Minute)
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, fmt.Sprintf("schedule reschedule %d %s", msg.ID, newAt.Format("2006-01-02 15:04")), "")
	if code != 0 || errOut != "" || !strings.Contains(out, "rescheduled message") || !strings.Contains(out, newAt.Format("2006-01-02 15:04 UTC")) {
		t.Fatalf("schedule reschedule exit=%d out=%q err=%q", code, out, errOut)
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, fmt.Sprintf("schedule cancel --json %d", msg.ID), "")
	if code != 0 || errOut != "" || !strings.Contains(out, "\"cancelled\"") {
		t.Fatalf("schedule cancel --json exit=%d out=%q err=%q", code, out, errOut)
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "schedule list", "")
	if code != 0 || errOut != "" || strings.TrimSpace(out) != "no scheduled messages" {
		t.Fatalf("empty schedule list exit=%d out=%q err=%q", code, out, errOut)
	}

	// --at validates the time before touching the mailer; a valid time without
	// RESEND_API_KEY reports the missing key.
	if _, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "send --at nope --to maya@chen.dev --subject hi", "body"); code != 1 || !strings.Contains(errOut, "send --at") {
		t.Fatalf("bad --at exit=%d err=%q", code, errOut)
	}
	future := time.Now().UTC().Add(2 * time.Hour).Format("2006-01-02 15:04")
	if _, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, fmt.Sprintf("send --at \"%s\" --to maya@chen.dev --subject hi", future), "body"); code != 1 || !strings.Contains(errOut, "Resend isn't configured") {
		t.Fatalf("no-key scheduled send exit=%d err=%q", code, errOut)
	}

	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "help", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "schedule") || !strings.Contains(out, "--at") {
		t.Fatalf("help schedule reference exit=%d out=%q err=%q", code, out, errOut)
	}
}
