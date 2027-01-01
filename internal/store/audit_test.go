package store

import (
	"errors"
	"testing"
	"time"
)

func TestInboundDoesNotThreadIntoSpam(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	now := time.Unix(1700000000, 0).UTC()

	spamMsg, spamThread, err := s.InsertInbound(InboundRequest{
		UserID: uid, ResendID: "spam-1", MessageIDHeader: "<spam@evil.test>",
		FromName: "Spammer", FromAddr: "spam@evil.test",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "hello", BodyText: "buy now",
		ReceivedAt: now, IsSpam: true, SpamScore: 90,
	})
	if err != nil {
		t.Fatalf("InsertInbound spam: %v", err)
	}
	if !spamThread.IsSpam || !spamMsg.IsSpam {
		t.Fatalf("spam flags missing: msg=%+v thread=%+v", spamMsg, spamThread)
	}

	// Same subject must start a new legitimate thread, not join the spam one.
	_, legitThread, err := s.InsertInbound(InboundRequest{
		UserID: uid, ResendID: "legit-1", MessageIDHeader: "<legit@chen.dev>",
		FromName: "Maya", FromAddr: "maya@chen.dev",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "hello", BodyText: "hi",
		ReceivedAt: now.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("InsertInbound legit: %v", err)
	}
	if legitThread.ID == spamThread.ID || legitThread.IsSpam {
		t.Fatalf("legit thread = %+v, spam thread = %+v", legitThread, spamThread)
	}

	// A legitimate reply that references a spam message must also stay out of
	// the hidden spam thread.
	_, replyThread, err := s.InsertInbound(InboundRequest{
		UserID: uid, ResendID: "legit-2", MessageIDHeader: "<reply@chen.dev>",
		InReplyTo: "<spam@evil.test>", FromName: "Maya", FromAddr: "maya@chen.dev",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "Re: hello", BodyText: "reply",
		ReceivedAt: now.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("InsertInbound reply: %v", err)
	}
	if replyThread.ID == spamThread.ID || replyThread.IsSpam {
		t.Fatalf("reply thread = %+v, spam thread = %+v", replyThread, spamThread)
	}

	inbox, err := s.ListThreads(uid)
	if err != nil {
		t.Fatalf("ListThreads: %v", err)
	}
	if len(inbox) != 1 || inbox[0].ID != legitThread.ID || inbox[0].MessageCount != 2 {
		t.Fatalf("inbox threads = %+v, want the two legitimate messages together", inbox)
	}
	spam, err := s.SearchThreads(uid, "is:spam")
	if err != nil || len(spam) != 1 || spam[0].ID != spamThread.ID {
		t.Fatalf("spam threads = %+v, %v", spam, err)
	}
}

func TestInsertMessageRejectsOtherUsersThread(t *testing.T) {
	s := openTestStore(t)
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	now := time.Unix(1700000000, 0).UTC()
	th, err := s.InsertThread(oliver, "mine", []string{"oliver@x.dev"}, now)
	if err != nil {
		t.Fatalf("InsertThread: %v", err)
	}
	if _, err := s.InsertMessage(Message{
		ThreadID: th.ID, UserID: maya, Direction: "in", FromAddr: "a@b.dev", BodyText: "hi", CreatedAt: now,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("InsertMessage into another user's thread = %v, want ErrNotFound", err)
	}
	if msgs, _ := s.ListUserMessages(oliver); len(msgs) != 0 {
		t.Fatalf("messages inserted into oliver's thread: %+v", msgs)
	}
}

func TestSearchDateBoundarySemantics(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)

	mk := func(subject string, at time.Time) int64 {
		t.Helper()
		th, err := s.InsertThread(uid, subject, []string{"oliver@x.dev"}, at)
		if err != nil {
			t.Fatalf("InsertThread %s: %v", subject, err)
		}
		if _, err := s.InsertMessage(Message{
			ThreadID: th.ID, UserID: uid, Direction: "in", FromAddr: "a@b.dev",
			Subject: subject, BodyText: subject, CreatedAt: at,
		}); err != nil {
			t.Fatalf("InsertMessage %s: %v", subject, err)
		}
		return th.ID
	}

	jan9 := mk("jan 9", time.Date(2026, 1, 9, 12, 0, 0, 0, time.UTC))
	jan10 := mk("jan 10", time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC))
	jan11 := mk("jan 11", time.Date(2026, 1, 11, 0, 0, 0, 0, time.UTC))

	ids := func(query string) map[int64]bool {
		t.Helper()
		got, err := s.SearchThreads(uid, query)
		if err != nil {
			t.Fatalf("SearchThreads(%q): %v", query, err)
		}
		out := map[int64]bool{}
		for _, th := range got {
			out[th.ID] = true
		}
		return out
	}

	after := ids("after:2026-01-10")
	if after[jan10] || after[jan9] || !after[jan11] {
		t.Fatalf("after:2026-01-10 = %v, want only jan11", after)
	}
	before := ids("before:2026-01-10")
	if before[jan10] || before[jan11] || !before[jan9] {
		t.Fatalf("before:2026-01-10 = %v, want only jan9", before)
	}
}
