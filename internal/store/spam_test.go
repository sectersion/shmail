package store

import (
	"errors"
	"testing"
	"time"
)

func TestAllowlistAndTrustedSender(t *testing.T) {
	s := openTestStore(t)
	oliver := insertUser(t, s.DB(), "oliver", true)
	now := time.Unix(1700000000, 0).UTC()

	if err := s.AllowSender(oliver, " Maya@Chen.dev ", now); err != nil {
		t.Fatalf("AllowSender: %v", err)
	}
	if err := s.AllowSender(oliver, "maya@chen.dev", now); err != nil {
		t.Fatalf("AllowSender duplicate: %v", err)
	}
	if err := s.AllowSender(oliver, "@example.com", now); err != nil {
		t.Fatalf("AllowSender domain: %v", err)
	}
	if err := s.AllowSender(oliver, "not a domain", now); err == nil {
		t.Fatal("AllowSender should reject malformed entries")
	}
	for _, addr := range []string{"maya@chen.dev", "someone@example.com"} {
		allowed, err := s.IsSenderAllowed(oliver, addr)
		if err != nil || !allowed {
			t.Fatalf("IsSenderAllowed(%q) = %v, %v", addr, allowed, err)
		}
	}
	if allowed, err := s.IsSenderAllowed(oliver, "other@elsewhere.com"); err != nil || allowed {
		t.Fatalf("unexpected allowed = %v, %v", allowed, err)
	}
	list, err := s.ListAllowedSenders(oliver)
	if err != nil || len(list) != 2 || list[0] != "@example.com" || list[1] != "maya@chen.dev" {
		t.Fatalf("ListAllowedSenders = %v, %v", list, err)
	}
	if err := s.UnallowSender(oliver, "maya@chen.dev"); err != nil {
		t.Fatalf("UnallowSender: %v", err)
	}
	if err := s.UnallowSender(oliver, "maya@chen.dev"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UnallowSender missing = %v, want ErrNotFound", err)
	}

	// A recipient of an outbound message is trusted; merely receiving mail
	// from someone is not.
	req := outboundReq(oliver, "hello")
	req.ToAddrs = []string{"friend@example.net"}
	if _, _, err := s.ReserveOutbound(req, SendLimits{}, now); err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}
	if trusted, err := s.IsTrustedSender(oliver, "friend@example.net"); err != nil || !trusted {
		t.Fatalf("outbound contact trusted = %v, %v", trusted, err)
	}
	if trusted, err := s.IsTrustedSender(oliver, "stranger@example.net"); err != nil || trusted {
		t.Fatalf("stranger trusted = %v, %v", trusted, err)
	}
	if trusted, err := s.IsTrustedSender(oliver, "someone@example.com"); err != nil || !trusted {
		t.Fatalf("domain allowlist trusted = %v, %v", trusted, err)
	}
}

func TestRecentInboundCountAndSpamTokens(t *testing.T) {
	s := openTestStore(t)
	oliver := insertUser(t, s.DB(), "oliver", true)
	now := time.Unix(1700000000, 0).UTC()
	th, err := s.InsertThread(oliver, "hello", []string{"a@x.dev"}, now)
	if err != nil {
		t.Fatalf("InsertThread: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := s.InsertMessage(Message{
			ThreadID: th.ID, UserID: oliver, Direction: "in", FromAddr: "a@x.dev",
			ToAddrs: []string{"oliver@x.dev"}, Subject: "hello", BodyText: "hi",
			CreatedAt: now.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatalf("InsertMessage: %v", err)
		}
	}
	recent, err := s.RecentInboundCount(oliver, "a@x.dev", now.Add(-time.Hour))
	if err != nil || recent != 3 {
		t.Fatalf("RecentInboundCount = %d, %v", recent, err)
	}
	if recent, err := s.RecentInboundCount(oliver, "a@x.dev", now.Add(2*time.Minute)); err != nil || recent != 1 {
		t.Fatalf("RecentInboundCount recent = %d, %v", recent, err)
	}

	if err := s.TrainSpamTokens(oliver, []string{"crypto", "bitcoin", "crypto"}, true); err != nil {
		t.Fatalf("TrainSpamTokens spam: %v", err)
	}
	if err := s.TrainSpamTokens(oliver, []string{"project", "lunch"}, false); err != nil {
		t.Fatalf("TrainSpamTokens ham: %v", err)
	}
	model, err := s.SpamModel(oliver)
	if err != nil {
		t.Fatalf("SpamModel: %v", err)
	}
	if model.SpamTotal != 2 || model.HamTotal != 2 {
		t.Fatalf("model totals = %d/%d, want 2/2", model.SpamTotal, model.HamTotal)
	}
	if model.SpamExamples != 1 || model.HamExamples != 1 {
		t.Fatalf("model examples = %d/%d, want 1/1", model.SpamExamples, model.HamExamples)
	}
	if c := model.Tokens["crypto"]; c.Spam != 1 || c.Ham != 0 {
		t.Fatalf("crypto token = %+v", c)
	}
}

func TestSpamThreadsHiddenAndSearchable(t *testing.T) {
	s := openTestStore(t)
	oliver := insertUser(t, s.DB(), "oliver", true)
	now := time.Unix(1700000000, 0).UTC()

	ham, _, err := s.InsertInbound(InboundRequest{
		UserID: oliver, ResendID: "in_ham", FromName: "Maya", FromAddr: "maya@chen.dev",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "hello", BodyText: "hi", ReceivedAt: now,
	})
	if err != nil {
		t.Fatalf("InsertInbound ham: %v", err)
	}
	junk, th, err := s.InsertInbound(InboundRequest{
		UserID: oliver, ResendID: "in_spam", FromName: "Winner", FromAddr: "spam@evil.example",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "Re: hello", BodyText: "claim your prize", ReceivedAt: now.Add(time.Minute),
		IsSpam: true, SpamScore: 80, SpamReason: "SPF failed; spam phrases: claim your prize",
	})
	if err != nil {
		t.Fatalf("InsertInbound spam: %v", err)
	}
	if !junk.IsSpam || junk.SpamScore != 80 || !th.IsSpam {
		t.Fatalf("spam message=%+v thread=%+v", junk, th)
	}
	if th.UnreadCount != 0 {
		t.Fatalf("spam thread unread = %d, want 0", th.UnreadCount)
	}
	threads, err := s.ListThreads(oliver)
	if err != nil || len(threads) != 1 || threads[0].ID != ham.ThreadID || threads[0].IsSpam {
		t.Fatalf("ListThreads = %+v, %v", threads, err)
	}
	spamThreads, err := s.SearchThreads(oliver, "is:spam")
	if err != nil || len(spamThreads) != 1 || spamThreads[0].ID != th.ID || !spamThreads[0].IsSpam {
		t.Fatalf("SearchThreads is:spam = %+v, %v", spamThreads, err)
	}
	if n, err := s.SpamCount(oliver); err != nil || n != 1 {
		t.Fatalf("SpamCount = %d, %v", n, err)
	}
	// Spam with a matching subject must not attach to the legitimate thread.
	msgs, err := s.ListThreadMessages(oliver, th.ID)
	if err != nil || len(msgs) != 1 || msgs[0].ID != junk.ID || msgs[0].SpamReason == "" {
		t.Fatalf("spam messages = %+v, %v", msgs, err)
	}

	// Restoring the spam thread makes it visible in the inbox.
	if err := s.SetThreadSpam(oliver, th.ID, false); err != nil {
		t.Fatalf("SetThreadSpam false: %v", err)
	}
	threads, err = s.ListThreads(oliver)
	if err != nil || len(threads) != 2 {
		t.Fatalf("threads after restore = %+v, %v", threads, err)
	}
	if got, _ := s.SearchThreads(oliver, "is:spam"); len(got) != 0 {
		t.Fatalf("spam after restore = %+v", got)
	}
	if n, err := s.SpamCount(oliver); err != nil || n != 0 {
		t.Fatalf("SpamCount after restore = %d, %v", n, err)
	}
	if err := s.SetThreadSpam(oliver, th.ID, true); err != nil {
		t.Fatalf("SetThreadSpam true: %v", err)
	}
	if err := s.SetThreadSpam(oliver, 9999, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetThreadSpam missing = %v, want ErrNotFound", err)
	}
}

func TestDeleteThreadRemovesMessagesAndSearchIndex(t *testing.T) {
	s := openTestStore(t)
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	now := time.Unix(1700000000, 0).UTC()

	_, th, err := s.InsertInbound(InboundRequest{
		UserID: oliver, ResendID: "in_del", FromName: "Winner", FromAddr: "spam@evil.example",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "claim your prize", BodyText: "unique-deletable-token",
		ReceivedAt: now, IsSpam: true, SpamScore: 80,
	})
	if err != nil {
		t.Fatalf("InsertInbound: %v", err)
	}
	if _, _, err := s.InsertInbound(InboundRequest{
		UserID: oliver, ResendID: "in_keep", FromName: "Maya", FromAddr: "maya@chen.dev",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "keep me", BodyText: "keep-token", ReceivedAt: now,
	}); err != nil {
		t.Fatalf("InsertInbound keep: %v", err)
	}
	if err := s.DeleteThread(maya, th.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteThread other user = %v, want ErrNotFound", err)
	}
	if err := s.DeleteThread(oliver, th.ID); err != nil {
		t.Fatalf("DeleteThread: %v", err)
	}
	if err := s.DeleteThread(oliver, th.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteThread again = %v, want ErrNotFound", err)
	}
	msgs, err := s.ListThreadMessages(oliver, th.ID)
	if len(msgs) != 0 || (err != nil && !errors.Is(err, ErrNotFound)) {
		t.Fatalf("messages after delete = %+v, %v", msgs, err)
	}
	if got, err := s.SearchThreads(oliver, "unique-deletable-token"); err != nil || len(got) != 0 {
		t.Fatalf("FTS search after delete = %+v, %v", got, err)
	}
	if got, err := s.SearchThreads(oliver, "keep-token"); err != nil || len(got) != 1 {
		t.Fatalf("FTS search keep = %+v, %v", got, err)
	}
}
