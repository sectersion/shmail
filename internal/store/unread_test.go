package store

import (
	"errors"
	"testing"
	"time"
)

func threadUnreadConsistent(t *testing.T, s *Store, userID, threadID int64) (int, []Message) {
	t.Helper()
	th, err := s.ThreadForUser(userID, threadID)
	if err != nil {
		t.Fatalf("ThreadForUser: %v", err)
	}
	msgs, err := s.ListThreadMessages(userID, threadID)
	if err != nil {
		t.Fatalf("ListThreadMessages: %v", err)
	}
	unread := 0
	for _, m := range msgs {
		if m.Direction == "in" && !m.IsSpam && m.ReadAt.IsZero() {
			unread++
		}
	}
	if th.UnreadCount != unread {
		t.Fatalf("thread unread_count = %d, unread inbound messages = %d (messages=%+v)", th.UnreadCount, unread, msgs)
	}
	return th.UnreadCount, msgs
}

func TestMessageReadMarkersAndThreadConsistency(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	other := insertUser(t, s.DB(), "maya", false)
	base := time.Unix(1700000000, 0).UTC()
	th, err := s.InsertThread(uid, "thread", []string{"oliver@x.dev", "a@b.dev"}, base)
	if err != nil {
		t.Fatalf("InsertThread: %v", err)
	}
	var ids []int64
	for i := 0; i < 3; i++ {
		m, err := s.InsertMessage(Message{
			ThreadID: th.ID, UserID: uid, Direction: "in", FromName: "A", FromAddr: "a@b.dev",
			ToAddrs: []string{"oliver@x.dev"}, Subject: "thread", BodyText: "hello",
			CreatedAt: base.Add(time.Duration(i) * time.Minute),
		})
		if err != nil {
			t.Fatalf("InsertMessage %d: %v", i, err)
		}
		if !m.ReadAt.IsZero() {
			t.Fatalf("new inbound message %d should be unread: %+v", i, m)
		}
		ids = append(ids, m.ID)
	}
	out, err := s.InsertMessage(Message{
		ThreadID: th.ID, UserID: uid, Direction: "out", FromName: "oliver", FromAddr: "oliver@x.dev",
		ToAddrs: []string{"a@b.dev"}, Subject: "Re: thread", BodyText: "reply", CreatedAt: base.Add(4 * time.Minute),
	})
	if err != nil {
		t.Fatalf("InsertMessage outbound: %v", err)
	}
	if out.ReadAt.IsZero() {
		t.Fatalf("outbound message should always be read: %+v", out)
	}
	unread, _ := threadUnreadConsistent(t, s, uid, th.ID)
	if unread != 3 {
		t.Fatalf("initial unread = %d, want 3", unread)
	}

	// Mark the middle message read; thread count drops to 2.
	tid, count, err := s.SetMessageRead(uid, ids[1], true)
	if err != nil || tid != th.ID || count != 2 {
		t.Fatalf("SetMessageRead read = %d, %d, %v; want thread %d count 2", tid, count, err, th.ID)
	}
	unread, msgs := threadUnreadConsistent(t, s, uid, th.ID)
	if unread != 2 || msgs[1].ReadAt.IsZero() || !msgs[0].ReadAt.IsZero() || !msgs[2].ReadAt.IsZero() {
		t.Fatalf("after marking middle read: unread=%d msgs=%+v", unread, msgs)
	}
	// Mark it unread again; count returns to 3.
	_, count, err = s.SetMessageRead(uid, ids[1], false)
	if err != nil || count != 3 {
		t.Fatalf("SetMessageRead unread = %d, %v; want 3", count, err)
	}
	threadUnreadConsistent(t, s, uid, th.ID)

	// Marking the thread read clears every message marker and count.
	if err := s.MarkThreadRead(uid, th.ID); err != nil {
		t.Fatalf("MarkThreadRead: %v", err)
	}
	unread, msgs = threadUnreadConsistent(t, s, uid, th.ID)
	if unread != 0 {
		t.Fatalf("unread after thread read = %d", unread)
	}
	for _, m := range msgs {
		if m.Direction == "in" && m.ReadAt.IsZero() {
			t.Fatalf("inbound message still unread after MarkThreadRead: %+v", m)
		}
	}

	// Marking the thread unread marks only the newest inbound message unread.
	if err := s.MarkThreadUnread(uid, th.ID); err != nil {
		t.Fatalf("MarkThreadUnread: %v", err)
	}
	unread, msgs = threadUnreadConsistent(t, s, uid, th.ID)
	if unread != 1 || !msgs[2].ReadAt.IsZero() || msgs[0].ReadAt.IsZero() || msgs[1].ReadAt.IsZero() {
		t.Fatalf("after thread unread: unread=%d messages=%+v", unread, msgs)
	}
	// Mark the oldest unread too; count becomes 2.
	_, count, err = s.SetMessageRead(uid, ids[0], false)
	if err != nil || count != 2 {
		t.Fatalf("SetMessageRead oldest unread = %d, %v; want 2", count, err)
	}
	threadUnreadConsistent(t, s, uid, th.ID)

	// Outbound messages, foreign users, and missing ids cannot be toggled.
	if _, _, err := s.SetMessageRead(uid, out.ID, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetMessageRead outbound = %v, want ErrNotFound", err)
	}
	if _, _, err := s.SetMessageRead(other, ids[0], true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetMessageRead foreign = %v, want ErrNotFound", err)
	}
	if _, _, err := s.SetMessageRead(uid, 999999, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetMessageRead missing = %v, want ErrNotFound", err)
	}

	// Mark all read clears markers and counts for this user only.
	th2, err := s.InsertThread(uid, "second", []string{"oliver@x.dev", "b@c.dev"}, base)
	if err != nil {
		t.Fatalf("InsertThread second: %v", err)
	}
	if _, err := s.InsertMessage(Message{ThreadID: th2.ID, UserID: uid, Direction: "in", FromAddr: "b@c.dev", BodyText: "new", CreatedAt: base}); err != nil {
		t.Fatalf("InsertMessage second: %v", err)
	}
	if err := s.MarkAllThreadsRead(uid); err != nil {
		t.Fatalf("MarkAllThreadsRead: %v", err)
	}
	for _, id := range []int64{th.ID, th2.ID} {
		if unread, _ := threadUnreadConsistent(t, s, uid, id); unread != 0 {
			t.Fatalf("thread %d unread after mark all = %d", id, unread)
		}
	}
	// Foreign thread operations still return ErrNotFound.
	if err := s.MarkThreadRead(other, th.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign MarkThreadRead = %v", err)
	}
	if err := s.MarkThreadUnread(other, th.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign MarkThreadUnread = %v", err)
	}
}

func TestSpamReadMarkersStayConsistent(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	base := time.Unix(1700000000, 0).UTC()
	th, err := s.InsertThread(uid, "promo", []string{"oliver@x.dev", "spam@evil.example"}, base)
	if err != nil {
		t.Fatalf("InsertThread: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := s.InsertMessage(Message{
			ThreadID: th.ID, UserID: uid, Direction: "in", FromAddr: "spam@evil.example",
			BodyText: "buy now", CreatedAt: base.Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatalf("InsertMessage %d: %v", i, err)
		}
	}
	if unread, _ := threadUnreadConsistent(t, s, uid, th.ID); unread != 2 {
		t.Fatalf("initial unread = %d, want 2", unread)
	}
	if err := s.SetThreadSpam(uid, th.ID, true); err != nil {
		t.Fatalf("SetThreadSpam true: %v", err)
	}
	if unread, msgs := threadUnreadConsistent(t, s, uid, th.ID); unread != 0 {
		t.Fatalf("spam unread = %d, want 0; msgs=%+v", unread, msgs)
	} else {
		for _, m := range msgs {
			if !m.IsSpam || m.ReadAt.IsZero() {
				t.Fatalf("spam message should be marked spam+read: %+v", m)
			}
		}
	}
	// Restoring from spam keeps messages read and the count consistent.
	if err := s.SetThreadSpam(uid, th.ID, false); err != nil {
		t.Fatalf("SetThreadSpam false: %v", err)
	}
	if unread, msgs := threadUnreadConsistent(t, s, uid, th.ID); unread != 0 {
		t.Fatalf("restored unread = %d, want 0; msgs=%+v", unread, msgs)
	} else {
		for _, m := range msgs {
			if m.IsSpam || m.ReadAt.IsZero() {
				t.Fatalf("restored message should be not-spam and read: %+v", m)
			}
		}
	}

	// InsertInbound spam messages are stored read and never add unread.
	in, thSpam, err := s.InsertInbound(InboundRequest{
		UserID: uid, ResendID: "spam_in_unread", FromName: "Spammer", FromAddr: "spam2@evil.example",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "prize", BodyText: "claim it",
		ReceivedAt: base.Add(time.Minute), IsSpam: true,
	})
	if err != nil {
		t.Fatalf("InsertInbound spam: %v", err)
	}
	if in.ReadAt.IsZero() || thSpam.UnreadCount != 0 {
		t.Fatalf("spam inbound = %+v thread=%+v", in, thSpam)
	}
	// InsertInbound non-spam starts unread and increments count on replies.
	in1, thIn, err := s.InsertInbound(InboundRequest{
		UserID: uid, ResendID: "in_unread_1", FromName: "Maya", FromAddr: "maya@chen.dev",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "hello", BodyText: "hi",
		ReceivedAt: base.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("InsertInbound first: %v", err)
	}
	if !in1.ReadAt.IsZero() || thIn.UnreadCount != 1 {
		t.Fatalf("inbound first = %+v thread=%+v", in1, thIn)
	}
	in2, _, err := s.InsertInbound(InboundRequest{
		UserID: uid, ResendID: "in_unread_2", FromName: "Maya", FromAddr: "maya@chen.dev",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "Re: hello", BodyText: "again",
		InReplyTo: in1.MessageIDHeader, ReceivedAt: base.Add(3 * time.Minute),
	})
	if err != nil {
		t.Fatalf("InsertInbound second: %v", err)
	}
	if !in2.ReadAt.IsZero() {
		t.Fatalf("inbound reply should be unread: %+v", in2)
	}
	if unread, _ := threadUnreadConsistent(t, s, uid, thIn.ID); unread != 2 {
		t.Fatalf("thread unread after two inbound = %d, want 2", unread)
	}
	if _, count, err := s.SetMessageRead(uid, in1.ID, true); err != nil || count != 1 {
		t.Fatalf("mark first inbound read = %d, %v; want 1", count, err)
	}
	threadUnreadConsistent(t, s, uid, thIn.ID)
}
