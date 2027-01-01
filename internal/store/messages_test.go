package store

import (
	"errors"
	"testing"
	"time"
)

func TestThreadsAndMessagesOrdering(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	base := time.Unix(1700000000, 0).UTC()

	old, err := s.InsertThread(uid, "Older thread", []string{"oliver@x.dev", "a@b.dev"}, base.Add(-2*time.Hour))
	if err != nil {
		t.Fatalf("InsertThread old: %v", err)
	}
	newer, err := s.InsertThread(uid, "Newer thread", []string{"oliver@x.dev", "c@d.dev"}, base)
	if err != nil {
		t.Fatalf("InsertThread newer: %v", err)
	}
	if old.NormSubject != "older thread" {
		t.Fatalf("norm subject = %q", old.NormSubject)
	}

	if _, err := s.InsertMessage(Message{
		ThreadID: old.ID, UserID: uid, Direction: "in",
		FromName: "A", FromAddr: "a@b.dev", ToAddrs: []string{"oliver@x.dev"},
		Subject: "Older thread", BodyText: "hello there", CreatedAt: base.Add(-2 * time.Hour),
	}); err != nil {
		t.Fatalf("InsertMessage in: %v", err)
	}
	if _, err := s.InsertMessage(Message{
		ThreadID: old.ID, UserID: uid, Direction: "out",
		FromName: "oliver", FromAddr: "oliver@x.dev", ToAddrs: []string{"a@b.dev"},
		Subject: "Re: Older thread", BodyText: "hi back", CreatedAt: base.Add(-time.Hour),
	}); err != nil {
		t.Fatalf("InsertMessage out: %v", err)
	}
	if _, err := s.InsertMessage(Message{
		ThreadID: newer.ID, UserID: uid, Direction: "in",
		FromName: "C", FromAddr: "c@d.dev", ToAddrs: []string{"oliver@x.dev"},
		Subject: "Newer thread", BodyText: "fresh", CreatedAt: base,
	}); err != nil {
		t.Fatalf("InsertMessage newer: %v", err)
	}

	threads, err := s.ListThreads(uid)
	if err != nil {
		t.Fatalf("ListThreads: %v", err)
	}
	if len(threads) != 2 || threads[0].ID != newer.ID || threads[1].ID != old.ID {
		t.Fatalf("threads order = %+v, want newer first", threads)
	}
	if threads[1].MessageCount != 2 || threads[1].UnreadCount != 1 {
		t.Fatalf("old thread counts = count %d unread %d, want 2/1", threads[1].MessageCount, threads[1].UnreadCount)
	}
	if !threads[1].LastMessageAt.Equal(base.Add(-time.Hour)) {
		t.Fatalf("old thread last = %v", threads[1].LastMessageAt)
	}
	if threads[0].UnreadCount != 1 || threads[0].MessageCount != 1 {
		t.Fatalf("newer thread counts = %+v", threads[0])
	}

	msgs, err := s.ListUserMessages(uid)
	if err != nil {
		t.Fatalf("ListUserMessages: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("messages = %d, want 3", len(msgs))
	}
	if msgs[0].Direction != "in" || msgs[1].Direction != "out" || msgs[0].Snippet == "" {
		t.Fatalf("messages not oldest-first inside thread: %+v", msgs)
	}
	if msgs[0].Status != "received" || msgs[1].Status != "sent" {
		t.Fatalf("default statuses = %q/%q", msgs[0].Status, msgs[1].Status)
	}

	if _, err := s.InsertMessage(Message{ThreadID: 9999, UserID: uid, Direction: "in", FromAddr: "x@y.dev", CreatedAt: base}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("message for missing thread = %v, want ErrNotFound", err)
	}
	if _, err := s.InsertThread(9999, "nope", nil, base); !errors.Is(err, ErrNotFound) {
		t.Fatalf("thread for missing user = %v, want ErrNotFound", err)
	}
}

func TestMarkThreadReadUnread(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	base := time.Unix(1700000000, 0).UTC()
	th, err := s.InsertThread(uid, "Thread", []string{"oliver@x.dev"}, base)
	if err != nil {
		t.Fatalf("InsertThread: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := s.InsertMessage(Message{
			ThreadID: th.ID, UserID: uid, Direction: "in", FromAddr: "a@b.dev",
			BodyText: "hi", CreatedAt: base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatalf("InsertMessage: %v", err)
		}
	}
	if err := s.MarkThreadRead(uid, th.ID); err != nil {
		t.Fatalf("MarkThreadRead: %v", err)
	}
	threads, _ := s.ListThreads(uid)
	if threads[0].UnreadCount != 0 {
		t.Fatalf("unread after read = %d, want 0", threads[0].UnreadCount)
	}
	if err := s.MarkThreadUnread(uid, th.ID); err != nil {
		t.Fatalf("MarkThreadUnread: %v", err)
	}
	threads, _ = s.ListThreads(uid)
	if threads[0].UnreadCount != 1 {
		t.Fatalf("unread after unread = %d, want 1", threads[0].UnreadCount)
	}
	if err := s.MarkThreadRead(uid, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkThreadRead missing = %v, want ErrNotFound", err)
	}
	other := insertUser(t, s.DB(), "maya", false)
	if err := s.MarkThreadRead(other, th.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkThreadRead other user = %v, want ErrNotFound", err)
	}
	if err := s.MarkThreadUnread(other, th.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkThreadUnread other user = %v, want ErrNotFound", err)
	}
}

func TestSearchThreads(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	base := time.Unix(1700000000, 0).UTC()

	maya, err := s.InsertThread(uid, "Re: ssh email demo", []string{"oliver@x.dev", "maya@chen.dev"}, base)
	if err != nil {
		t.Fatalf("thread maya: %v", err)
	}
	if _, err := s.InsertMessage(Message{
		ThreadID: maya.ID, UserID: uid, Direction: "in", FromName: "Maya Chen", FromAddr: "maya@chen.dev",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "Re: ssh email demo",
		BodyText: "sending a test from my gmail soon", CreatedAt: base,
	}); err != nil {
		t.Fatalf("msg maya: %v", err)
	}
	sent, err := s.InsertThread(uid, "invite code for shmail", []string{"oliver@x.dev", "arjun@patel.codes"}, base.Add(-time.Hour))
	if err != nil {
		t.Fatalf("thread arjun: %v", err)
	}
	if _, err := s.InsertMessage(Message{
		ThreadID: sent.ID, UserID: uid, Direction: "out", FromName: "oliver", FromAddr: "oliver@x.dev",
		ToAddrs: []string{"arjun@patel.codes"}, Subject: "invite code for shmail",
		BodyText: "got you covered", CreatedAt: base.Add(-time.Hour),
	}); err != nil {
		t.Fatalf("msg arjun: %v", err)
	}

	tests := []struct {
		name  string
		query string
		want  []int64
	}{
		{"empty returns all", "", []int64{maya.ID, sent.ID}},
		{"whitespace returns all", "   ", []int64{maya.ID, sent.ID}},
		{"subject case-insensitive", "SSH EMAIL", []int64{maya.ID}},
		{"sender name", "maya chen", []int64{maya.ID}},
		{"sender address", "maya@chen", []int64{maya.ID}},
		{"recipient", "arjun@patel.codes", []int64{sent.ID}},
		{"body text", "gmail", []int64{maya.ID}},
		{"body text outgoing", "covered", []int64{sent.ID}},
		{"no match", "nothing-matches-this", nil},
		{"like wildcard is literal", "%", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.SearchThreads(uid, tc.query)
			if err != nil {
				t.Fatalf("SearchThreads(%q): %v", tc.query, err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("SearchThreads(%q) returned %d threads, want %d", tc.query, len(got), len(tc.want))
			}
			for i := range tc.want {
				if got[i].ID != tc.want[i] {
					t.Fatalf("SearchThreads(%q)[%d] = %d, want %d", tc.query, i, got[i].ID, tc.want[i])
				}
			}
		})
	}
}

func TestMarkAllThreadsRead(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	other := insertUser(t, s.DB(), "maya", false)
	base := time.Unix(1700000000, 0).UTC()
	for _, user := range []int64{uid, other} {
		th, err := s.InsertThread(user, "hello", []string{"a@x.dev"}, base)
		if err != nil {
			t.Fatalf("InsertThread: %v", err)
		}
		if _, err := s.InsertMessage(Message{
			ThreadID: th.ID, UserID: user, Direction: "in", FromAddr: "a@x.dev", ToAddrs: []string{"b@y.dev"},
			Subject: "hello", BodyText: "hi", CreatedAt: base,
		}); err != nil {
			t.Fatalf("InsertMessage: %v", err)
		}
	}
	if err := s.MarkAllThreadsRead(uid); err != nil {
		t.Fatalf("MarkAllThreadsRead: %v", err)
	}
	threads, err := s.ListThreads(uid)
	if err != nil || len(threads) != 1 || threads[0].UnreadCount != 0 {
		t.Fatalf("owner threads = %+v, %v", threads, err)
	}
	otherThreads, err := s.ListThreads(other)
	if err != nil || len(otherThreads) != 1 || otherThreads[0].UnreadCount != 1 {
		t.Fatalf("other user threads = %+v, %v", otherThreads, err)
	}
}

func TestSearchOperators(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	base := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

	maya, err := s.InsertThread(uid, "Re: ssh email demo", []string{"oliver@x.dev", "maya@chen.dev"}, base)
	if err != nil {
		t.Fatalf("thread maya: %v", err)
	}
	if _, err := s.InsertMessage(Message{
		ThreadID: maya.ID, UserID: uid, Direction: "in", FromName: "Maya Chen", FromAddr: "maya@chen.dev",
		ToAddrs: []string{"oliver@x.dev"}, CCAddrs: []string{"arjun@patel.codes"}, Subject: "Re: ssh email demo",
		BodyText: "can I try it?", CreatedAt: base,
	}); err != nil {
		t.Fatalf("msg maya: %v", err)
	}

	arjun, err := s.InsertThread(uid, "invite code for shmail", []string{"oliver@x.dev", "arjun@patel.codes"}, base.Add(-48*time.Hour))
	if err != nil {
		t.Fatalf("thread arjun: %v", err)
	}
	if _, err := s.InsertMessage(Message{
		ThreadID: arjun.ID, UserID: uid, Direction: "out", FromName: "oliver", FromAddr: "oliver@x.dev",
		ToAddrs: []string{"arjun@patel.codes"}, BCCAddrs: []string{"hidden@example.com"},
		Subject: "invite code for shmail", BodyText: "got you covered", CreatedAt: base.Add(-48 * time.Hour),
	}); err != nil {
		t.Fatalf("msg arjun: %v", err)
	}

	tests := []struct {
		name  string
		query string
		want  []int64
	}{
		{"from address", "from:maya@chen.dev", []int64{maya.ID}},
		{"from quoted name", `from:"Maya Chen"`, []int64{maya.ID}},
		{"from outgoing user", "from:oliver", []int64{arjun.ID}},
		{"to recipient", "to:arjun@patel.codes", []int64{maya.ID, arjun.ID}},
		{"to bcc", "to:hidden@example.com", []int64{arjun.ID}},
		{"subject", "subject:invite", []int64{arjun.ID}},
		{"is unread", "is:unread", []int64{maya.ID}},
		{"is read", "is:read", []int64{arjun.ID}},
		{"before date", "before:2026-01-09", []int64{arjun.ID}},
		{"after date", "after:2026-01-09", []int64{maya.ID}},
		{"operators combine with text", "from:maya is:unread ssh", []int64{maya.ID}},
		{"conflicting operators", "from:maya is:read", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.SearchThreads(uid, tc.query)
			if err != nil {
				t.Fatalf("SearchThreads(%q): %v", tc.query, err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("SearchThreads(%q) returned %d threads, want %d", tc.query, len(got), len(tc.want))
			}
			for i := range tc.want {
				if got[i].ID != tc.want[i] {
					t.Fatalf("SearchThreads(%q)[%d] = %d, want %d", tc.query, i, got[i].ID, tc.want[i])
				}
			}
		})
	}
}

func TestSeedDemoMail(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	now := time.Unix(1700000000, 0).UTC()

	seeded, err := s.SeedDemoMail(uid, "oliver@shmail.test", now)
	if err != nil || !seeded {
		t.Fatalf("SeedDemoMail = %v, %v; want true, nil", seeded, err)
	}
	again, err := s.SeedDemoMail(uid, "oliver@shmail.test", now)
	if err != nil || again {
		t.Fatalf("second SeedDemoMail = %v, %v; want false, nil", again, err)
	}

	threads, err := s.ListThreads(uid)
	if err != nil {
		t.Fatalf("ListThreads: %v", err)
	}
	if len(threads) != 6 {
		t.Fatalf("demo threads = %d, want 6", len(threads))
	}
	for i := 1; i < len(threads); i++ {
		if threads[i].LastMessageAt.After(threads[i-1].LastMessageAt) {
			t.Fatalf("demo threads not newest first at %d", i)
		}
	}
	unread := 0
	for _, th := range threads {
		if th.UnreadCount > 0 {
			unread++
		}
	}
	if unread != 2 {
		t.Fatalf("unread demo threads = %d, want 2", unread)
	}
	msgs, err := s.ListUserMessages(uid)
	if err != nil {
		t.Fatalf("ListUserMessages: %v", err)
	}
	if len(msgs) < 8 {
		t.Fatalf("demo messages = %d, want at least 8", len(msgs))
	}
	if got, _ := s.SearchThreads(uid, "clanker"); len(got) != 1 {
		t.Fatalf("search clanker = %d threads, want 1", len(got))
	}

	if ok, err := s.SeedDemoMail(9999, "nobody@shmail.test", now); err == nil || ok {
		t.Fatalf("SeedDemoMail for missing user = %v, %v; want error", ok, err)
	}
}
