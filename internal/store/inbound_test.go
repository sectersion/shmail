package store

import (
	"errors"
	"strconv"
	"testing"
	"time"
)

func inboundReq(userID int64, resendID, subject string, at time.Time) InboundRequest {
	return InboundRequest{
		UserID:          userID,
		ResendID:        resendID,
		MessageIDHeader: "<" + resendID + "@mail.example>",
		FromName:        "Maya Chen",
		FromAddr:        "maya@chen.dev",
		ToAddrs:         []string{"oliver@x.dev"},
		Subject:         subject,
		BodyText:        "hello from the outside",
		BodyHTML:        "<p>hello from the outside</p>",
		ReceivedAt:      at,
	}
}

func TestReferenceMessageIDsCapped(t *testing.T) {
	refs := ""
	for i := 0; i < 100; i++ {
		refs += "<r" + strconv.Itoa(i) + "@x> "
	}
	ids := referenceMessageIDs("<reply@x>", refs)
	if len(ids) != 50 {
		t.Fatalf("reference count = %d, want 50", len(ids))
	}
	if ids[0] != "<reply@x>" {
		t.Fatalf("first reference = %q, want in-reply-to", ids[0])
	}
}

func TestInsertInboundCreatesThreadAndDedupes(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	at := time.Unix(1700001000, 0).UTC()

	msg, th, err := s.InsertInbound(inboundReq(uid, "email_in_1", "hello from maya", at))
	if err != nil {
		t.Fatalf("InsertInbound: %v", err)
	}
	if msg.Direction != "in" || msg.Status != "received" || msg.ResendID != "email_in_1" || msg.ThreadID != th.ID {
		t.Fatalf("message = %+v", msg)
	}
	if msg.MessageIDHeader != "<email_in_1@mail.example>" || msg.FromAddr != "maya@chen.dev" || msg.FromName != "Maya Chen" {
		t.Fatalf("message headers = %+v", msg)
	}
	if msg.Snippet != "hello from the outside" {
		t.Fatalf("snippet = %q", msg.Snippet)
	}
	if th.Subject != "hello from maya" || th.MessageCount != 1 || th.UnreadCount != 1 || !th.LastMessageAt.Equal(at) {
		t.Fatalf("thread = %+v", th)
	}
	if len(th.Participants) != 2 || th.Participants[0] != "maya@chen.dev" || th.Participants[1] != "oliver@x.dev" {
		t.Fatalf("participants = %v", th.Participants)
	}

	seen, err := s.HasResendID("email_in_1")
	if err != nil || !seen {
		t.Fatalf("HasResendID = %v, %v", seen, err)
	}
	if seen, _ := s.HasResendID("other"); seen {
		t.Fatal("HasResendID(other) = true")
	}
	if seen, err := s.HasResendID("  "); err != nil || seen {
		t.Fatalf("HasResendID(blank) = %v, %v", seen, err)
	}

	// Webhook retry with the same Resend email id is rejected as duplicate.
	if _, _, err := s.InsertInbound(inboundReq(uid, "email_in_1", "hello from maya", at)); !errors.Is(err, ErrDuplicateMessage) {
		t.Fatalf("duplicate InsertInbound = %v, want ErrDuplicateMessage", err)
	}
	threads, err := s.ListThreads(uid)
	if err != nil {
		t.Fatalf("ListThreads: %v", err)
	}
	if len(threads) != 1 || threads[0].MessageCount != 1 || threads[0].UnreadCount != 1 {
		t.Fatalf("threads after duplicate = %+v", threads)
	}

	// Missing Resend id is refused.
	bad := inboundReq(uid, " ", "no id", at)
	if _, _, err := s.InsertInbound(bad); err == nil {
		t.Fatal("InsertInbound without resend id should fail")
	}
}

func TestInsertInboundThreadsByReference(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	now := time.Unix(1700000000, 0).UTC()

	out, th, err := s.ReserveOutbound(OutboundRequest{
		UserID:   uid,
		FromName: "oliver",
		FromAddr: "oliver@x.dev",
		ToAddrs:  []string{"maya@chen.dev"},
		Subject:  "hello",
		BodyText: "first",
	}, SendLimits{}, now)
	if err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}
	if err := s.UpdateOutbound(out.ID, "sent", "email_out_1", "<orig@x.dev>", ""); err != nil {
		t.Fatalf("UpdateOutbound: %v", err)
	}

	// Direct reply via In-Reply-To joins the sent thread.
	reply := inboundReq(uid, "email_in_1", "Re: hello", now.Add(time.Minute))
	reply.InReplyTo = "<orig@x.dev>"
	reply.Refs = "<orig@x.dev>"
	reply.FromAddr = "maya@chen.dev"
	reply.FromName = "Maya Chen"
	reply.ToAddrs = []string{"oliver@x.dev"}
	msg1, th1, err := s.InsertInbound(reply)
	if err != nil {
		t.Fatalf("InsertInbound reply: %v", err)
	}
	if th1.ID != th.ID || msg1.ThreadID != th.ID {
		t.Fatalf("reply thread = %d, want %d", th1.ID, th.ID)
	}
	if th1.MessageCount != 2 || th1.UnreadCount != 1 || !th1.LastMessageAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("thread after reply = %+v", th1)
	}
	if len(th1.Participants) != 2 {
		t.Fatalf("participants should stay deduped: %v", th1.Participants)
	}

	// A later reply that only lists the root in References still threads.
	reply2 := inboundReq(uid, "email_in_2", "Re: hello", now.Add(2*time.Minute))
	reply2.InReplyTo = ""
	reply2.Refs = "<other@mail.example> <orig@x.dev>"
	msg2, th2, err := s.InsertInbound(reply2)
	if err != nil {
		t.Fatalf("InsertInbound refs reply: %v", err)
	}
	if th2.ID != th.ID || msg2.ThreadID != th.ID {
		t.Fatalf("refs reply thread = %d, want %d", th2.ID, th.ID)
	}
	if th2.MessageCount != 3 || th2.UnreadCount != 2 {
		t.Fatalf("thread after refs reply = %+v", th2)
	}

	// Stored message ids without angle brackets still match.
	if _, err := s.DB().Exec(`UPDATE messages SET message_id_header = 'orig2@x.dev' WHERE id = ?`, out.ID); err != nil {
		t.Fatalf("update header: %v", err)
	}
	reply3 := inboundReq(uid, "email_in_3", "Re: hello", now.Add(3*time.Minute))
	reply3.InReplyTo = "<orig2@x.dev>"
	if _, th3, err := s.InsertInbound(reply3); err != nil || th3.ID != th.ID {
		t.Fatalf("unbracketed stored id thread = %d, %v; want %d", th3.ID, err, th.ID)
	}

	// An older timestamp never moves last_message_at backwards.
	older := inboundReq(uid, "email_in_4", "Re: hello", now.Add(-time.Hour))
	older.InReplyTo = "<orig@x.dev>"
	_, th4, err := s.InsertInbound(older)
	if err != nil {
		t.Fatalf("InsertInbound older: %v", err)
	}
	if !th4.LastMessageAt.Equal(now.Add(3 * time.Minute)) {
		t.Fatalf("last_message_at = %v, want %v", th4.LastMessageAt, now.Add(3*time.Minute))
	}
}

func TestInsertInboundSubjectFallbackAndUserScope(t *testing.T) {
	s := openTestStore(t)
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	now := time.Unix(1700000000, 0).UTC()

	out, th, err := s.ReserveOutbound(OutboundRequest{
		UserID:   oliver,
		FromName: "oliver",
		FromAddr: "oliver@x.dev",
		ToAddrs:  []string{"maya@chen.dev"},
		Subject:  "hello",
		BodyText: "first",
	}, SendLimits{}, now)
	if err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}
	if err := s.UpdateOutbound(out.ID, "sent", "email_out_1", "", ""); err != nil {
		t.Fatalf("UpdateOutbound: %v", err)
	}

	// No In-Reply-To: normalized subject finds the thread.
	reply := inboundReq(oliver, "email_in_1", "Re: hello", now.Add(time.Minute))
	reply.InReplyTo = ""
	reply.Refs = ""
	_, th1, err := s.InsertInbound(reply)
	if err != nil {
		t.Fatalf("InsertInbound subject fallback: %v", err)
	}
	if th1.ID != th.ID || th1.MessageCount != 2 {
		t.Fatalf("subject fallback thread = %+v, want %d", th1, th.ID)
	}

	// A different subject starts a new thread.
	other := inboundReq(oliver, "email_in_2", "lunch tomorrow?", now.Add(2*time.Minute))
	other.InReplyTo = ""
	other.Refs = ""
	_, th2, err := s.InsertInbound(other)
	if err != nil {
		t.Fatalf("InsertInbound new subject: %v", err)
	}
	if th2.ID == th.ID || th2.MessageCount != 1 || th2.Subject != "lunch tomorrow?" {
		t.Fatalf("new subject thread = %+v", th2)
	}

	// Subject fallback is scoped to the recipient user.
	foreign := inboundReq(maya, "email_in_3", "Re: hello", now.Add(3*time.Minute))
	foreign.InReplyTo = ""
	foreign.Refs = ""
	foreign.ToAddrs = []string{"maya@x.dev"}
	_, th3, err := s.InsertInbound(foreign)
	if err != nil {
		t.Fatalf("InsertInbound foreign: %v", err)
	}
	if th3.UserID != maya || th3.ID == th.ID || th3.MessageCount != 1 {
		t.Fatalf("foreign thread = %+v", th3)
	}
}
