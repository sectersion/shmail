package webhook

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sectersion/shmail/internal/resend"
	"github.com/sectersion/shmail/internal/store"
)

func TestWebhookClassifiesPhishingAsSpam(t *testing.T) {
	fetcher := &fakeFetcher{
		configured: true,
		email: resend.ReceivedEmail{
			From:    "shmail security <support@shmail.vaultless.dev>",
			To:      []string{"oliver@shmail.test"},
			ReplyTo: []string{"attacker@evil.example"},
			Subject: "URGENT: VERIFY YOUR ACCOUNT NOW!!!!!",
			Text:    "Click here to verify your account: http://bit.ly/abc",
			Headers: map[string]string{
				"authentication-results": "mx.example; spf=fail dkim=fail dmarc=fail",
				"return-path":            "<bounce@other.example>",
			},
			Authentication: struct {
				SPF   string `json:"spf"`
				DKIM  string `json:"dkim"`
				DMARC string `json:"dmarc"`
			}{SPF: "fail", DKIM: "fail", DMARC: "fail"},
		},
	}
	h, st, owner := newWebhookFixture(t, fetcher, testSecret)
	body := eventPayload("email_spam_1", func(d map[string]any) {
		d["from"] = "shmail security <support@shmail.vaultless.dev>"
		d["subject"] = "URGENT: VERIFY YOUR ACCOUNT NOW!!!!!"
	})
	rec := signedPost(t, h, body, webhookNow)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"spam"`) {
		t.Fatalf("spam response = %d %s", rec.Code, rec.Body.String())
	}
	threads, err := st.ListThreads(owner.ID)
	if err != nil || len(threads) != 0 {
		t.Fatalf("inbox should hide spam, threads = %+v, %v", threads, err)
	}
	spamThreads, err := st.SearchThreads(owner.ID, "is:spam")
	if err != nil || len(spamThreads) != 1 || !spamThreads[0].IsSpam {
		t.Fatalf("spam threads = %+v, %v", spamThreads, err)
	}
	if spamThreads[0].UnreadCount != 0 {
		t.Fatalf("spam unread count = %d, want 0", spamThreads[0].UnreadCount)
	}
	msgs, err := st.ListThreadMessages(owner.ID, spamThreads[0].ID)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("spam messages = %+v, %v", msgs, err)
	}
	if !msgs[0].IsSpam || msgs[0].SpamScore < 60 || !strings.Contains(msgs[0].SpamReason, "SPF failed") {
		t.Fatalf("stored spam = %+v", msgs[0])
	}
}

func TestWebhookTrustedSenderBypassesFilterAndTrainsHam(t *testing.T) {
	fetcher := &fakeFetcher{
		configured: true,
		email: resend.ReceivedEmail{
			From:    "Maya Chen <maya@chen.dev>",
			To:      []string{"oliver@shmail.test"},
			Subject: "crypto bitcoin click here",
			Text:    "crypto bitcoin click here http://bit.ly/abc",
			Authentication: struct {
				SPF   string `json:"spf"`
				DKIM  string `json:"dkim"`
				DMARC string `json:"dmarc"`
			}{SPF: "pass", DKIM: "pass", DMARC: "pass"},
		},
	}
	h, st, owner := newWebhookFixture(t, fetcher, testSecret)
	seedOutboundMessage(t, st, owner, "email_out_trusted")

	rec := signedPost(t, h, eventPayload("email_in_trusted", nil), webhookNow)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"received"`) {
		t.Fatalf("trusted response = %d %s", rec.Code, rec.Body.String())
	}
	threads, err := st.ListThreads(owner.ID)
	if err != nil || len(threads) != 2 {
		t.Fatalf("inbox threads = %+v, %v", threads, err)
	}
	var found store.Message
	for _, th := range threads {
		if th.Subject != "crypto bitcoin click here" {
			continue
		}
		msgs, err := st.ListThreadMessages(owner.ID, th.ID)
		if err != nil || len(msgs) != 1 {
			t.Fatalf("trusted messages = %+v, %v", msgs, err)
		}
		found = msgs[0]
	}
	if found.ID == 0 || found.IsSpam {
		t.Fatalf("trusted message = %+v", found)
	}
	if found.SpamReason != "trusted sender" {
		t.Fatalf("spam reason = %q", found.SpamReason)
	}
	model, err := st.SpamModel(owner.ID)
	if err != nil || model.HamTotal == 0 || model.HamExamples != 1 {
		t.Fatalf("trusted ham should train tokens: %+v, %v", model, err)
	}
}

func TestWebhookDomainAllowlistSkipsSpam(t *testing.T) {
	fetcher := &fakeFetcher{
		configured: true,
		email: resend.ReceivedEmail{
			From:    "Maya <maya@chen.dev>",
			To:      []string{"oliver@shmail.test"},
			Subject: "URGENT: VERIFY YOUR ACCOUNT NOW!!!!!",
			Text:    "Click here to verify your account: http://bit.ly/abc",
			Authentication: struct {
				SPF   string `json:"spf"`
				DKIM  string `json:"dkim"`
				DMARC string `json:"dmarc"`
			}{SPF: "pass", DKIM: "pass", DMARC: "pass"},
		},
	}
	h, st, owner := newWebhookFixture(t, fetcher, testSecret)
	if err := st.AllowSender(owner.ID, "@chen.dev", webhookNow); err != nil {
		t.Fatalf("AllowSender: %v", err)
	}
	rec := signedPost(t, h, eventPayload("email_in_allowed", nil), webhookNow)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"received"`) {
		t.Fatalf("allowed response = %d %s", rec.Code, rec.Body.String())
	}
	threads, err := st.ListThreads(owner.ID)
	if err != nil || len(threads) != 1 {
		t.Fatalf("threads = %+v, %v", threads, err)
	}
	msgs, _ := st.ListThreadMessages(owner.ID, threads[0].ID)
	if len(msgs) != 1 || msgs[0].SpamReason != "trusted sender" {
		t.Fatalf("allowed message = %+v", msgs)
	}
}

func TestWebhookBurstPushesUnknownSenderOverThreshold(t *testing.T) {
	fetcher := &fakeFetcher{
		configured: true,
		email: resend.ReceivedEmail{
			From:    "Promo <promo@unknown.example>",
			To:      []string{"oliver@shmail.test"},
			Subject: "crypto investment opportunity",
			Text:    "crypto investment opportunity http://bit.ly/abc",
			Authentication: struct {
				SPF   string `json:"spf"`
				DKIM  string `json:"dkim"`
				DMARC string `json:"dmarc"`
			}{SPF: "pass", DKIM: "pass", DMARC: "pass"},
		},
	}
	h, st, owner := newWebhookFixture(t, fetcher, testSecret)
	for i := 0; i < 5; i++ {
		if _, _, err := st.InsertInbound(store.InboundRequest{
			UserID: owner.ID, ResendID: "seed_burst_" + string(rune('a'+i)),
			FromName: "Promo", FromAddr: "promo@unknown.example",
			ToAddrs: []string{"oliver@shmail.test"}, Subject: "hi", BodyText: "hi",
			ReceivedAt: webhookNow.Add(-time.Duration(i+1) * time.Minute),
		}); err != nil {
			t.Fatalf("seed inbound: %v", err)
		}
	}
	rec := signedPost(t, h, eventPayload("email_burst", func(d map[string]any) {
		d["from"] = "Promo <promo@unknown.example>"
	}), webhookNow)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"spam"`) {
		t.Fatalf("burst response = %d %s", rec.Code, rec.Body.String())
	}
	spamThreads, err := st.SearchThreads(owner.ID, "is:spam")
	if err != nil || len(spamThreads) != 1 {
		t.Fatalf("spam threads = %+v, %v", spamThreads, err)
	}
	msgs, _ := st.ListThreadMessages(owner.ID, spamThreads[0].ID)
	if len(msgs) != 1 || !strings.Contains(msgs[0].SpamReason, "sender burst") {
		t.Fatalf("burst message = %+v", msgs)
	}
}
