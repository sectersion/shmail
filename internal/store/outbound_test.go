package store

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

func outboundReq(userID int64, subject string) OutboundRequest {
	return OutboundRequest{
		UserID:   userID,
		FromName: "oliver",
		FromAddr: "oliver@x.dev",
		ToAddrs:  []string{"maya@chen.dev"},
		Subject:  subject,
		BodyText: "hello from shmail",
	}
}

func TestUpdateDeliveryAndBCC(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	now := time.Unix(1700000000, 0).UTC()
	req := outboundReq(uid, "hello")
	req.CCAddrs = []string{"arjun@patel.codes"}
	req.BCCAddrs = []string{"hidden@example.com"}

	msg, _, err := s.ReserveOutbound(req, SendLimits{}, now)
	if err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}
	if err := s.UpdateOutbound(msg.ID, "sent", "email_delivery_1", "<m1@x.dev>", ""); err != nil {
		t.Fatalf("UpdateOutbound: %v", err)
	}
	if err := s.UpdateDelivery("email_delivery_1", "bounced", "mailbox full — Permanent"); err != nil {
		t.Fatalf("UpdateDelivery: %v", err)
	}
	got, err := s.LastThreadMessage(uid, msg.ThreadID)
	if err != nil {
		t.Fatalf("LastThreadMessage: %v", err)
	}
	if got.DeliveryStatus != "bounced" || got.DeliveryError != "mailbox full — Permanent" {
		t.Fatalf("delivery = %q / %q", got.DeliveryStatus, got.DeliveryError)
	}
	if len(got.CCAddrs) != 1 || got.CCAddrs[0] != "arjun@patel.codes" {
		t.Fatalf("cc = %v", got.CCAddrs)
	}
	if len(got.BCCAddrs) != 1 || got.BCCAddrs[0] != "hidden@example.com" {
		t.Fatalf("bcc = %v", got.BCCAddrs)
	}
	if err := s.UpdateDelivery("email_missing", "delivered", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateDelivery unknown = %v, want ErrNotFound", err)
	}
	if err := s.UpdateDelivery("email_delivery_1", "bogus", ""); err == nil {
		t.Fatal("UpdateDelivery should reject an invalid status")
	}
}

func TestReserveOutboundAndUpdate(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	other := insertUser(t, s.DB(), "maya", false)
	now := time.Unix(1700000000, 0).UTC()
	limits := SendLimits{PerUserDay: 10, PerUserMin: 3, GlobalDay: 60}

	msg, th, err := s.ReserveOutbound(outboundReq(uid, "hello there"), limits, now)
	if err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}
	if msg.Status != "queued" || msg.Direction != "out" || msg.ThreadID != th.ID {
		t.Fatalf("queued message = %+v", msg)
	}
	if th.Subject != "hello there" || th.MessageCount != 1 || th.UnreadCount != 0 {
		t.Fatalf("new thread = %+v", th)
	}
	if len(th.Participants) != 2 || th.Participants[0] != "oliver@x.dev" || th.Participants[1] != "maya@chen.dev" {
		t.Fatalf("participants = %v", th.Participants)
	}

	// Replying appends to the existing thread instead of creating a new one.
	reply := outboundReq(uid, "Re: hello there")
	reply.ThreadID = th.ID
	reply.InReplyTo = "<orig@x.dev>"
	reply.Refs = "<orig@x.dev>"
	msg2, th2, err := s.ReserveOutbound(reply, limits, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("ReserveOutbound reply: %v", err)
	}
	if th2.ID != th.ID || msg2.ThreadID != th.ID || msg2.InReplyTo != "<orig@x.dev>" {
		t.Fatalf("reply thread=%d msg=%+v", th2.ID, msg2)
	}
	threads, err := s.ListThreads(uid)
	if err != nil {
		t.Fatalf("ListThreads: %v", err)
	}
	if len(threads) != 1 || threads[0].MessageCount != 2 || !threads[0].LastMessageAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("threads after reply = %+v", threads)
	}

	// Another user cannot post into this thread.
	foreign := outboundReq(other, "hi")
	foreign.ThreadID = th.ID
	if _, _, err := s.ReserveOutbound(foreign, limits, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign thread reserve = %v, want ErrNotFound", err)
	}

	if err := s.UpdateOutbound(msg.ID, "sent", "email_123", "<msg1@x.dev>", ""); err != nil {
		t.Fatalf("UpdateOutbound sent: %v", err)
	}
	if err := s.UpdateOutbound(msg2.ID, "failed", "", "", "Resend daily limit reached"); err != nil {
		t.Fatalf("UpdateOutbound failed: %v", err)
	}
	if err := s.UpdateOutbound(9999, "sent", "", "", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateOutbound missing = %v, want ErrNotFound", err)
	}
	if err := s.UpdateOutbound(msg.ID, "bogus", "", "", ""); err == nil {
		t.Fatal("UpdateOutbound should reject an invalid status")
	}

	msgs, err := s.ListUserMessages(uid)
	if err != nil {
		t.Fatalf("ListUserMessages: %v", err)
	}
	if msgs[0].Status != "sent" || msgs[0].ResendID != "email_123" || msgs[0].MessageIDHeader != "<msg1@x.dev>" {
		t.Fatalf("sent message = %+v", msgs[0])
	}
	if msgs[1].Status != "failed" || msgs[1].ErrorText != "Resend daily limit reached" {
		t.Fatalf("failed message = %+v", msgs[1])
	}

	last, err := s.LastThreadMessage(uid, th.ID)
	if err != nil || last.ID != msg2.ID {
		t.Fatalf("LastThreadMessage = %d, %v; want %d", last.ID, err, msg2.ID)
	}
	if _, err := s.LastThreadMessage(other, th.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LastThreadMessage foreign = %v, want ErrNotFound", err)
	}
}

func TestSendRateLimits(t *testing.T) {
	s := openTestStore(t)
	u1 := insertUser(t, s.DB(), "oliver", true)
	now := time.Unix(1700000000, 0).UTC()

	// Per-user 3/minute.
	minuteLimits := SendLimits{PerUserDay: 10, PerUserMin: 3, GlobalDay: 60}
	for i := 0; i < 3; i++ {
		if _, _, err := s.ReserveOutbound(outboundReq(u1, "msg"), minuteLimits, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
	}
	_, _, err := s.ReserveOutbound(outboundReq(u1, "too fast"), minuteLimits, now.Add(3*time.Second))
	var rl *RateLimitError
	if !errors.As(err, &rl) || rl.Scope != "user-minute" || rl.Limit != 3 {
		t.Fatalf("minute limit err = %v, want user-minute RateLimitError", err)
	}
	if rl.RetryAfter <= 0 || rl.RetryAfter > time.Minute {
		t.Fatalf("minute RetryAfter = %v", rl.RetryAfter)
	}
	if _, _, err := s.ReserveOutbound(outboundReq(u1, "later"), minuteLimits, now.Add(61*time.Second)); err != nil {
		t.Fatalf("send after minute window: %v", err)
	}

	// Per-user 2/day, minute limit disabled.
	dayLimits := SendLimits{PerUserDay: 2, PerUserMin: 0, GlobalDay: 0}
	u3 := insertUser(t, s.DB(), "arjun", false)
	for i := 0; i < 2; i++ {
		if _, _, err := s.ReserveOutbound(outboundReq(u3, "day"), dayLimits, now.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatalf("day send %d: %v", i, err)
		}
	}
	_, _, err = s.ReserveOutbound(outboundReq(u3, "over"), dayLimits, now.Add(3*time.Minute))
	if !errors.As(err, &rl) || rl.Scope != "user-day" || rl.Limit != 2 {
		t.Fatalf("day limit err = %v, want user-day RateLimitError", err)
	}
	if rl.RetryAfter <= 0 || rl.RetryAfter > 24*time.Hour {
		t.Fatalf("day RetryAfter = %v", rl.RetryAfter)
	}

	// Global 2/day across users.
	globalLimits := SendLimits{PerUserDay: 0, PerUserMin: 0, GlobalDay: 2}
	u4 := insertUser(t, s.DB(), "sam", false)
	u5 := insertUser(t, s.DB(), "kai", false)
	gnow := now.Add(48 * time.Hour)
	if _, _, err := s.ReserveOutbound(outboundReq(u4, "g1"), globalLimits, gnow); err != nil {
		t.Fatalf("global 1: %v", err)
	}
	if _, _, err := s.ReserveOutbound(outboundReq(u5, "g2"), globalLimits, gnow); err != nil {
		t.Fatalf("global 2: %v", err)
	}
	_, _, err = s.ReserveOutbound(outboundReq(u4, "g3"), globalLimits, gnow)
	if !errors.As(err, &rl) || rl.Scope != "global-day" || rl.Limit != 2 {
		t.Fatalf("global limit err = %v, want global-day RateLimitError", err)
	}
}

func TestSendLimitsCountRecipients(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	now := time.Unix(1700000000, 0).UTC()
	limits := SendLimits{PerUserDay: 4, PerUserMin: 3, GlobalDay: 10}
	first := outboundReq(uid, "group")
	first.ToAddrs = []string{"a@example.com", "b@example.com"}
	first.CCAddrs = []string{"c@example.com"}
	if _, _, err := s.ReserveOutbound(first, limits, now); err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	usage, err := s.SendUsage(uid, now)
	if err != nil || usage.UserDay != 3 || usage.GlobalDay != 3 {
		t.Fatalf("usage after 3-recipient send = %+v, %v", usage, err)
	}
	if _, _, err := s.ReserveOutbound(outboundReq(uid, "single"), limits, now.Add(time.Minute)); err != nil {
		t.Fatalf("second reserve: %v", err)
	}
	_, _, err = s.ReserveOutbound(outboundReq(uid, "over"), limits, now.Add(2*time.Minute))
	var rl *RateLimitError
	if !errors.As(err, &rl) || rl.Scope != "user-day" {
		t.Fatalf("recipient day limit err = %v, want user-day RateLimitError", err)
	}
}

func TestFailedSendsDoNotCountAndRetryReserves(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	now := time.Unix(1700000000, 0).UTC()
	limits := SendLimits{PerUserDay: 1, PerUserMin: 0, GlobalDay: 0}

	msg, _, err := s.ReserveOutbound(outboundReq(uid, "first try"), limits, now)
	if err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	if err := s.UpdateOutbound(msg.ID, "failed", "", "", "Resend rejected it"); err != nil {
		t.Fatalf("mark failed: %v", err)
	}
	// A failed message frees the daily slot.
	msg2, _, err := s.ReserveOutbound(outboundReq(uid, "second try"), limits, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("reserve after failure: %v", err)
	}
	// The queued message now holds the only slot, so retrying fails the limit.
	_, err = s.ReserveRetry(msg.ID, uid, limits, now.Add(2*time.Minute))
	var rl *RateLimitError
	if !errors.As(err, &rl) || rl.Scope != "user-day" {
		t.Fatalf("retry over limit = %v, want user-day RateLimitError", err)
	}

	// Marking the queued one failed frees the slot; retry now succeeds.
	if err := s.UpdateOutbound(msg2.ID, "failed", "", "", "boom"); err != nil {
		t.Fatalf("mark second failed: %v", err)
	}
	retried, err := s.ReserveRetry(msg.ID, uid, limits, now.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("ReserveRetry: %v", err)
	}
	if retried.Status != "queued" || retried.ErrorText != "" || !retried.CreatedAt.Equal(now.Add(3*time.Minute)) {
		t.Fatalf("retried message = %+v", retried)
	}
	if err := s.UpdateOutbound(msg.ID, "sent", "email_retry", "", ""); err != nil {
		t.Fatalf("mark retried sent: %v", err)
	}
	// A sent message cannot be retried.
	if _, err := s.ReserveRetry(msg.ID, uid, SendLimits{}, now.Add(4*time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("retry sent message = %v, want ErrNotFound", err)
	}
	// Another user cannot retry this user's message.
	other := insertUser(t, s.DB(), "maya", false)
	if _, err := s.ReserveRetry(msg2.ID, other, SendLimits{}, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign retry = %v, want ErrNotFound", err)
	}

	threads, _ := s.ListThreads(uid)
	if len(threads) == 0 || threads[0].LastMessageAt.Before(now) {
		t.Fatalf("threads after retry = %+v", threads)
	}
}

func TestRateLimitErrorMessage(t *testing.T) {
	err := &RateLimitError{Scope: "user-minute", Limit: 3, RetryAfter: 42 * time.Second}
	if got := err.Error(); !strings.Contains(got, "user-minute") || !strings.Contains(got, "3") {
		t.Fatalf("RateLimitError.Error() = %q", got)
	}
}

func TestOutboundQueueReserveLeaseAndClaim(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	now := time.Unix(1700000000, 0).UTC()
	limits := SendLimits{PerUserDay: 10, PerUserMin: 10, GlobalDay: 60}

	msg, _, err := s.ReserveOutbound(outboundReq(uid, "queued"), limits, now)
	if err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}
	wantKey := "shmail-msg-" + strconv.FormatInt(msg.ID, 10)
	if msg.IdempotencyKey != wantKey || msg.Attempts != 0 {
		t.Fatalf("reserved queue fields = %+v, want key %q attempts 0", msg, wantKey)
	}
	if !msg.NextAttemptAt.Equal(now.Add(OutboundReserveGrace)) {
		t.Fatalf("reserved next attempt = %v, want %v", msg.NextAttemptAt, now.Add(OutboundReserveGrace))
	}

	// The worker leaves the message alone during the interactive grace window.
	if due, err := s.ClaimDueOutbound(now.Add(OutboundReserveGrace-time.Second), time.Minute, 10); err != nil || len(due) != 0 {
		t.Fatalf("claim inside grace = %+v, %v", due, err)
	}
	dueAt := now.Add(OutboundReserveGrace)
	due, err := s.ClaimDueOutbound(dueAt, time.Minute, 10)
	if err != nil || len(due) != 1 || due[0].ID != msg.ID {
		t.Fatalf("claim due = %+v, %v", due, err)
	}
	if due[0].Attempts != 1 || !due[0].NextAttemptAt.Equal(dueAt.Add(time.Minute)) {
		t.Fatalf("claimed queue fields = %+v", due[0])
	}
	if due[0].IdempotencyKey != wantKey {
		t.Fatalf("claim changed idempotency key: %q", due[0].IdempotencyKey)
	}
	// A second claim at the same instant cannot take the leased row.
	if again, err := s.ClaimDueOutbound(dueAt, time.Minute, 10); err != nil || len(again) != 0 {
		t.Fatalf("claim while leased = %+v, %v", again, err)
	}
	// Once the lease expires the row is claimable again and attempts increment.
	afterLease := dueAt.Add(time.Minute)
	again, err := s.ClaimDueOutbound(afterLease, time.Minute, 10)
	if err != nil || len(again) != 1 || again[0].Attempts != 2 {
		t.Fatalf("claim after lease = %+v, %v", again, err)
	}
	// A terminal update clears the next attempt time.
	if err := s.UpdateOutbound(msg.ID, "sent", "email_q1", "<q1@x.dev>", ""); err != nil {
		t.Fatalf("UpdateOutbound: %v", err)
	}
	got, err := s.LastThreadMessage(uid, msg.ThreadID)
	if err != nil {
		t.Fatalf("LastThreadMessage: %v", err)
	}
	if got.Status != "sent" || !got.NextAttemptAt.IsZero() || got.Attempts != 2 {
		t.Fatalf("sent message queue fields = %+v", got)
	}
	if due, err := s.ClaimDueOutbound(afterLease.Add(time.Hour), time.Minute, 10); err != nil || len(due) != 0 {
		t.Fatalf("claim sent row = %+v, %v", due, err)
	}
}

func TestOutboundQueueStartAttemptAndRetryRotation(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	now := time.Unix(1700000000, 0).UTC()
	limits := SendLimits{PerUserDay: 10, PerUserMin: 10, GlobalDay: 60}

	msg, _, err := s.ReserveOutbound(outboundReq(uid, "retry me"), limits, now)
	if err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}
	attempted, err := s.StartOutboundAttempt(msg.ID, now, time.Minute)
	if err != nil {
		t.Fatalf("StartOutboundAttempt: %v", err)
	}
	if attempted.Attempts != 1 || !attempted.NextAttemptAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("started attempt = %+v", attempted)
	}
	// While leased, the worker cannot claim it.
	if due, err := s.ClaimDueOutbound(now, time.Minute, 10); err != nil || len(due) != 0 {
		t.Fatalf("claim during sync lease = %+v, %v", due, err)
	}

	next := now.Add(45 * time.Second)
	if err := s.ScheduleOutboundRetry(msg.ID, next, "temporary failure"); err != nil {
		t.Fatalf("ScheduleOutboundRetry: %v", err)
	}
	got, err := s.LastThreadMessage(uid, msg.ThreadID)
	if err != nil {
		t.Fatalf("LastThreadMessage: %v", err)
	}
	if got.Status != "queued" || got.ErrorText != "temporary failure" || !got.NextAttemptAt.Equal(next) || got.Attempts != 1 {
		t.Fatalf("scheduled retry = %+v", got)
	}
	if err := s.ScheduleOutboundRetry(999999, next, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ScheduleOutboundRetry missing = %v, want ErrNotFound", err)
	}

	// Queued messages belong to the worker and cannot be manually reserved.
	if _, err := s.ReserveRetry(msg.ID, uid, limits, now.Add(90*time.Second)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ReserveRetry queued = %v, want ErrNotFound", err)
	}
	// Once terminal, a manual retry resets attempts and rotates the key.
	if err := s.UpdateOutbound(msg.ID, "failed", "", "", "permanent failure"); err != nil {
		t.Fatalf("UpdateOutbound failed: %v", err)
	}
	retryAt := now.Add(2 * time.Minute)
	retried, err := s.ReserveRetry(msg.ID, uid, limits, retryAt)
	if err != nil {
		t.Fatalf("ReserveRetry failed: %v", err)
	}
	if retried.Attempts != 0 || retried.ErrorText != "" || !retried.CreatedAt.Equal(retryAt) {
		t.Fatalf("retried message = %+v", retried)
	}
	if retried.IdempotencyKey == msg.IdempotencyKey || !strings.HasPrefix(retried.IdempotencyKey, "shmail-msg-"+strconv.FormatInt(msg.ID, 10)+"-retry-") {
		t.Fatalf("retry key = %q, original %q", retried.IdempotencyKey, msg.IdempotencyKey)
	}
	if !retried.NextAttemptAt.Equal(retryAt.Add(OutboundReserveGrace)) {
		t.Fatalf("retry next attempt = %v", retried.NextAttemptAt)
	}
	// Starting an attempt on a missing row returns ErrNotFound.
	if _, err := s.StartOutboundAttempt(999999, now, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("StartOutboundAttempt missing = %v, want ErrNotFound", err)
	}
}

func TestClaimDueOutboundRespectsLimitAndOrder(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	base := time.Unix(1700000000, 0).UTC()
	limits := SendLimits{PerUserDay: 10, PerUserMin: 10, GlobalDay: 60}
	var ids []int64
	for i := 0; i < 3; i++ {
		msg, _, err := s.ReserveOutbound(outboundReq(uid, "batch"), limits, base.Add(time.Duration(i)*time.Second))
		if err != nil {
			t.Fatalf("ReserveOutbound %d: %v", i, err)
		}
		ids = append(ids, msg.ID)
	}
	dueAt := base.Add(OutboundReserveGrace + 2*time.Second)
	batch, err := s.ClaimDueOutbound(dueAt, time.Minute, 2)
	if err != nil || len(batch) != 2 {
		t.Fatalf("first batch = %+v, %v", batch, err)
	}
	if batch[0].ID != ids[0] || batch[1].ID != ids[1] {
		t.Fatalf("batch order = %d,%d want %d,%d", batch[0].ID, batch[1].ID, ids[0], ids[1])
	}
	rest, err := s.ClaimDueOutbound(dueAt, time.Minute, 2)
	if err != nil || len(rest) != 1 || rest[0].ID != ids[2] {
		t.Fatalf("second batch = %+v, %v", rest, err)
	}
	if none, err := s.ClaimDueOutbound(dueAt, time.Minute, 2); err != nil || len(none) != 0 {
		t.Fatalf("third batch = %+v, %v", none, err)
	}
}
