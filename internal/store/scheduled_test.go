package store

import (
	"errors"
	"strconv"
	"testing"
	"time"
)

func TestReserveScheduledOutboundAndRateWindows(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	now := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	sendAt := time.Date(2027, 1, 2, 14, 30, 0, 0, time.UTC)
	limits := SendLimits{PerUserDay: 1, PerUserMin: 3, GlobalDay: 10}

	msg, th, err := s.ReserveScheduledOutbound(outboundReq(uid, "tomorrow"), limits, now, sendAt)
	if err != nil {
		t.Fatalf("ReserveScheduledOutbound: %v", err)
	}
	if msg.Status != "queued" || !msg.ScheduledAt.Equal(sendAt) || !msg.NextAttemptAt.Equal(sendAt) || msg.Attempts != 0 {
		t.Fatalf("scheduled message = %+v", msg)
	}
	if msg.IdempotencyKey != "shmail-msg-"+strconv.FormatInt(msg.ID, 10) {
		t.Fatalf("scheduled key = %q", msg.IdempotencyKey)
	}
	if th.MessageCount != 1 || !th.LastMessageAt.Equal(now) {
		t.Fatalf("scheduled thread = %+v", th)
	}

	// A second scheduled message on the same day hits the daily limit for
	// that day.
	_, _, err = s.ReserveScheduledOutbound(outboundReq(uid, "same day"), limits, now, sendAt.Add(time.Hour))
	var rl *RateLimitError
	if !errors.As(err, &rl) || rl.Scope != "user-day" || rl.Limit != 1 {
		t.Fatalf("same-day schedule err = %v, want user-day", err)
	}
	if rl.RetryAfter <= 0 || rl.RetryAfter > 24*time.Hour {
		t.Fatalf("scheduled day RetryAfter = %v", rl.RetryAfter)
	}

	// Scheduling for tomorrow does not consume today's budget.
	if _, _, err := s.ReserveOutbound(outboundReq(uid, "today"), limits, now); err != nil {
		t.Fatalf("immediate send today should not be blocked by tomorrow's schedule: %v", err)
	}
	// Scheduling for another day is allowed even though tomorrow is full.
	otherDay := time.Date(2027, 1, 3, 9, 0, 0, 0, time.UTC)
	if _, _, err := s.ReserveScheduledOutbound(outboundReq(uid, "next day"), limits, now, otherDay); err != nil {
		t.Fatalf("schedule on another day: %v", err)
	}

	// Past schedule times are rejected.
	if _, _, err := s.ReserveScheduledOutbound(outboundReq(uid, "past"), limits, now, now); err == nil {
		t.Fatal("ReserveScheduledOutbound should reject a time that is not in the future")
	}
}

func TestScheduledOutboundPerMinuteLimit(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	now := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	base := time.Date(2027, 1, 2, 14, 0, 0, 0, time.UTC)
	limits := SendLimits{PerUserDay: 10, PerUserMin: 2, GlobalDay: 10}

	if _, _, err := s.ReserveScheduledOutbound(outboundReq(uid, "one"), limits, now, base); err != nil {
		t.Fatalf("schedule one: %v", err)
	}
	if _, _, err := s.ReserveScheduledOutbound(outboundReq(uid, "two"), limits, now, base.Add(20*time.Second)); err != nil {
		t.Fatalf("schedule two: %v", err)
	}
	_, _, err := s.ReserveScheduledOutbound(outboundReq(uid, "three"), limits, now, base.Add(40*time.Second))
	var rl *RateLimitError
	if !errors.As(err, &rl) || rl.Scope != "user-minute" {
		t.Fatalf("same-minute schedule err = %v, want user-minute", err)
	}
	// A minute later the window is clear.
	if _, _, err := s.ReserveScheduledOutbound(outboundReq(uid, "later"), limits, now, base.Add(2*time.Minute)); err != nil {
		t.Fatalf("schedule next minute: %v", err)
	}
}

func TestScheduledOutboundClaimCancelReschedule(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	other := insertUser(t, s.DB(), "maya", false)
	now := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	sendAt := time.Date(2027, 1, 2, 14, 30, 0, 0, time.UTC)
	limits := SendLimits{PerUserDay: 5, PerUserMin: 5, GlobalDay: 10}

	msg, _, err := s.ReserveScheduledOutbound(outboundReq(uid, "plan"), limits, now, sendAt)
	if err != nil {
		t.Fatalf("ReserveScheduledOutbound: %v", err)
	}
	// Not due before its scheduled time.
	if due, err := s.ClaimDueOutbound(sendAt.Add(-time.Second), time.Minute, 10); err != nil || len(due) != 0 {
		t.Fatalf("claim before due = %+v, %v", due, err)
	}
	items, err := s.ListScheduledOutbound(uid)
	if err != nil || len(items) != 1 || items[0].ID != msg.ID || !items[0].ScheduledAt.Equal(sendAt) {
		t.Fatalf("ListScheduledOutbound = %+v, %v", items, err)
	}
	if items, err := s.ListScheduledOutbound(other); err != nil || len(items) != 0 {
		t.Fatalf("foreign scheduled list = %+v, %v", items, err)
	}

	// Reschedule to a new day, checking rate limits in the new window and
	// excluding the message itself.
	newAt := time.Date(2027, 1, 3, 9, 15, 0, 0, time.UTC)
	at := now.Add(5 * time.Minute)
	resched, err := s.RescheduleScheduledOutbound(msg.ID, uid, limits, at, newAt)
	if err != nil {
		t.Fatalf("RescheduleScheduledOutbound: %v", err)
	}
	if !resched.ScheduledAt.Equal(newAt) || !resched.NextAttemptAt.Equal(newAt) || !resched.CreatedAt.Equal(at) {
		t.Fatalf("rescheduled message = %+v", resched)
	}
	if _, err := s.RescheduleScheduledOutbound(msg.ID, other, limits, at, newAt); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign reschedule = %v, want ErrNotFound", err)
	}
	if _, err := s.RescheduleScheduledOutbound(msg.ID, uid, limits, at, at); err == nil {
		t.Fatal("RescheduleScheduledOutbound should reject a past time")
	}
	if due, err := s.ClaimDueOutbound(newAt.Add(-time.Second), time.Minute, 10); err != nil || len(due) != 0 {
		t.Fatalf("claim before rescheduled due = %+v, %v", due, err)
	}

	// Cancelling removes the message and its now-empty thread.
	if err := s.CancelScheduledOutbound(msg.ID, other); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign cancel = %v, want ErrNotFound", err)
	}
	if err := s.CancelScheduledOutbound(msg.ID, uid); err != nil {
		t.Fatalf("CancelScheduledOutbound: %v", err)
	}
	if err := s.CancelScheduledOutbound(msg.ID, uid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second cancel = %v, want ErrNotFound", err)
	}
	if items, err := s.ListScheduledOutbound(uid); err != nil || len(items) != 0 {
		t.Fatalf("scheduled after cancel = %+v, %v", items, err)
	}
	if threads, err := s.ListThreads(uid); err != nil || len(threads) != 0 {
		t.Fatalf("threads after cancel = %+v, %v", threads, err)
	}
}

func TestScheduledCancelInExistingThreadAndClaimLocks(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	now := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	sendAt := time.Date(2027, 1, 2, 14, 30, 0, 0, time.UTC)
	limits := SendLimits{PerUserDay: 5, PerUserMin: 5, GlobalDay: 10}

	first, th, err := s.ReserveOutbound(outboundReq(uid, "thread"), limits, now)
	if err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}
	if err := s.UpdateOutbound(first.ID, "sent", "email_first", "<first@x.dev>", ""); err != nil {
		t.Fatalf("UpdateOutbound: %v", err)
	}
	reply := outboundReq(uid, "Re: thread")
	reply.ThreadID = th.ID
	second, _, err := s.ReserveScheduledOutbound(reply, limits, now.Add(time.Minute), sendAt)
	if err != nil {
		t.Fatalf("ReserveScheduledOutbound reply: %v", err)
	}
	if threads, _ := s.ListThreads(uid); len(threads) != 1 || threads[0].MessageCount != 2 {
		t.Fatalf("thread after scheduled reply = %+v", threads)
	}
	if err := s.CancelScheduledOutbound(second.ID, uid); err != nil {
		t.Fatalf("cancel scheduled reply: %v", err)
	}
	threads, err := s.ListThreads(uid)
	if err != nil || len(threads) != 1 || threads[0].MessageCount != 1 || !threads[0].LastMessageAt.Equal(now) {
		t.Fatalf("thread after cancel reply = %+v, %v", threads, err)
	}

	// Once the worker claims a scheduled message, cancel and reschedule are
	// locked out to avoid racing an in-flight send.
	third, _, err := s.ReserveScheduledOutbound(outboundReq(uid, "claimed"), limits, now, sendAt)
	if err != nil {
		t.Fatalf("ReserveScheduledOutbound third: %v", err)
	}
	due, err := s.ClaimDueOutbound(sendAt, time.Minute, 10)
	if err != nil || len(due) != 1 || due[0].ID != third.ID || due[0].Attempts != 1 {
		t.Fatalf("claim scheduled due = %+v, %v", due, err)
	}
	if err := s.CancelScheduledOutbound(third.ID, uid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cancel claimed = %v, want ErrNotFound", err)
	}
	if _, err := s.RescheduleScheduledOutbound(third.ID, uid, limits, sendAt, sendAt.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reschedule claimed = %v, want ErrNotFound", err)
	}
	if items, err := s.ListScheduledOutbound(uid); err != nil || len(items) != 1 || items[0].Attempts != 1 {
		t.Fatalf("scheduled list after claim = %+v, %v", items, err)
	}

	// Finalizing a sent scheduled message moves its timestamp to send time and
	// bumps its thread.
	if err := s.UpdateOutbound(third.ID, "sent", "email_third", "<third@x.dev>", ""); err != nil {
		t.Fatalf("mark scheduled sent: %v", err)
	}
	sentAt := sendAt.Add(2 * time.Second)
	if err := s.MarkScheduledSent(third.ID, third.ThreadID, sentAt); err != nil {
		t.Fatalf("MarkScheduledSent: %v", err)
	}
	got, err := s.LastThreadMessage(uid, third.ThreadID)
	if err != nil {
		t.Fatalf("LastThreadMessage: %v", err)
	}
	if !got.CreatedAt.Equal(sentAt) || !got.ScheduledAt.Equal(sendAt) || got.Status != "sent" {
		t.Fatalf("sent scheduled message = %+v", got)
	}
	threads, _ = s.ListThreads(uid)
	var found *Thread
	for i := range threads {
		if threads[i].ID == third.ThreadID {
			found = &threads[i]
		}
	}
	if found == nil || !found.LastMessageAt.Equal(sentAt) {
		t.Fatalf("thread after scheduled send = %+v", threads)
	}

	// Manual retry of a failed scheduled message sends immediately and clears
	// scheduled_at.
	failed, _, err := s.ReserveScheduledOutbound(outboundReq(uid, "failed scheduled"), limits, now, sendAt)
	if err != nil {
		t.Fatalf("ReserveScheduledOutbound failed: %v", err)
	}
	if err := s.UpdateOutbound(failed.ID, "failed", "", "", "boom"); err != nil {
		t.Fatalf("mark failed: %v", err)
	}
	retried, err := s.ReserveRetry(failed.ID, uid, limits, now.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("ReserveRetry failed scheduled: %v", err)
	}
	if !retried.ScheduledAt.IsZero() || retried.Status != "queued" || retried.Attempts != 0 {
		t.Fatalf("retried scheduled message = %+v", retried)
	}
}
