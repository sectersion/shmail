package webhook

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sectersion/shmail/internal/resend"
	"github.com/sectersion/shmail/internal/store"
)

func deliveryEventPayload(eventType, emailID string, extra map[string]any) []byte {
	data := map[string]any{
		"email_id":   emailID,
		"created_at": "2026-12-31T18:00:00Z",
	}
	for k, v := range extra {
		data[k] = v
	}
	evt := map[string]any{"type": eventType, "data": data}
	b, _ := json.Marshal(evt)
	return b
}

func seedOutboundMessage(t *testing.T, st *store.Store, owner store.User, resendID string) store.Message {
	t.Helper()
	msg, _, err := st.ReserveOutbound(store.OutboundRequest{
		UserID:   owner.ID,
		FromName: "oliver",
		FromAddr: "oliver@shmail.test",
		ToAddrs:  []string{"maya@chen.dev"},
		CCAddrs:  []string{"arjun@patel.codes"},
		BCCAddrs: []string{"hidden@example.com"},
		Subject:  "hello",
		BodyText: "hi",
	}, store.SendLimits{}, webhookNow.Add(-time.Minute))
	if err != nil {
		t.Fatalf("ReserveOutbound: %v", err)
	}
	if err := st.UpdateOutbound(msg.ID, "sent", resendID, "<out@shmail.test>", ""); err != nil {
		t.Fatalf("UpdateOutbound: %v", err)
	}
	msg.ResendID = resendID
	return msg
}

func TestWebhookRecordsDeliveryEvents(t *testing.T) {
	h, st, owner := newWebhookFixture(t, nil, testSecret)
	msg := seedOutboundMessage(t, st, owner, "email_out_1")

	rec := signedPost(t, h, deliveryEventPayload("email.delivered", "email_out_1", nil), webhookNow)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"recorded"`) {
		t.Fatalf("delivered response = %d %s", rec.Code, rec.Body.String())
	}
	got, err := st.LastThreadMessage(owner.ID, msg.ThreadID)
	if err != nil {
		t.Fatalf("LastThreadMessage: %v", err)
	}
	if got.DeliveryStatus != "delivered" || got.DeliveryError != "" {
		t.Fatalf("delivery after delivered = %q / %q", got.DeliveryStatus, got.DeliveryError)
	}

	rec = signedPost(t, h, deliveryEventPayload("email.bounced", "email_out_1", map[string]any{
		"bounce": map[string]any{
			"message": "mailbox full",
			"type":    "Permanent",
			"subType": "MailboxFull",
		},
	}), webhookNow)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"recorded"`) {
		t.Fatalf("bounced response = %d %s", rec.Code, rec.Body.String())
	}
	got, _ = st.LastThreadMessage(owner.ID, msg.ThreadID)
	if got.DeliveryStatus != "bounced" || !strings.Contains(got.DeliveryError, "mailbox full") {
		t.Fatalf("delivery after bounced = %q / %q", got.DeliveryStatus, got.DeliveryError)
	}

	rec = signedPost(t, h, deliveryEventPayload("email.complained", "email_out_1", nil), webhookNow)
	if rec.Code != http.StatusOK {
		t.Fatalf("complained status = %d", rec.Code)
	}
	got, _ = st.LastThreadMessage(owner.ID, msg.ThreadID)
	if got.DeliveryStatus != "complained" || got.DeliveryError != "" {
		t.Fatalf("delivery after complained = %q / %q", got.DeliveryStatus, got.DeliveryError)
	}

	rec = signedPost(t, h, deliveryEventPayload("email.failed", "email_out_1", map[string]any{
		"failed": map[string]any{"reason": "rejected by recipient server"},
	}), webhookNow)
	if rec.Code != http.StatusOK {
		t.Fatalf("failed status = %d", rec.Code)
	}
	got, _ = st.LastThreadMessage(owner.ID, msg.ThreadID)
	if got.DeliveryStatus != "failed" || !strings.Contains(got.DeliveryError, "rejected by recipient server") {
		t.Fatalf("delivery after failed = %q / %q", got.DeliveryStatus, got.DeliveryError)
	}
}

func TestWebhookDeliveryReplayIsIgnored(t *testing.T) {
	h, st, owner := newWebhookFixture(t, nil, testSecret)
	msg := seedOutboundMessage(t, st, owner, "email_out_replay")
	rec := signedPostID(t, h, deliveryEventPayload("email.delivered", "email_out_replay", nil), webhookNow, "msg_replay_1")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"recorded"`) {
		t.Fatalf("delivered response = %d %s", rec.Code, rec.Body.String())
	}
	rec = signedPostID(t, h, deliveryEventPayload("email.delivery_delayed", "email_out_replay", nil), webhookNow, "msg_replay_1")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"duplicate"`) {
		t.Fatalf("replayed response = %d %s", rec.Code, rec.Body.String())
	}
	got, err := st.LastThreadMessage(owner.ID, msg.ThreadID)
	if err != nil || got.DeliveryStatus != "delivered" {
		t.Fatalf("delivery after replay = %q, %v", got.DeliveryStatus, err)
	}
}

func TestWebhookDeliveryEventUnknownEmailIsIgnored(t *testing.T) {
	h, _, _ := newWebhookFixture(t, nil, testSecret)
	rec := signedPost(t, h, deliveryEventPayload("email.delivered", "email_missing", nil), webhookNow)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ignored"`) {
		t.Fatalf("unknown email response = %d %s", rec.Code, rec.Body.String())
	}
}

func TestWebhookBlockedSenderIsIgnoredBeforeFetch(t *testing.T) {
	fetcher := &fakeFetcher{
		configured: true,
		email: resend.ReceivedEmail{
			From:    "Maya Chen <maya@chen.dev>",
			To:      []string{"oliver@shmail.test"},
			BCC:     []string{"hidden@example.com"},
			Subject: "hello",
			Text:    "hi",
		},
	}
	h, st, owner := newWebhookFixture(t, fetcher, testSecret)
	if err := st.BlockSender(owner.ID, "maya@chen.dev", webhookNow); err != nil {
		t.Fatalf("BlockSender: %v", err)
	}
	rec := signedPost(t, h, eventPayload("email_blocked_1", nil), webhookNow)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"blocked"`) {
		t.Fatalf("blocked response = %d %s", rec.Code, rec.Body.String())
	}
	if len(fetcher.calls) != 0 {
		t.Fatalf("blocked sender should not fetch body, calls = %v", fetcher.calls)
	}
	msgs, _ := st.ListUserMessages(owner.ID)
	if len(msgs) != 0 {
		t.Fatalf("blocked mail stored: %+v", msgs)
	}

	// Unblocking lets the same sender through again and stores BCC separately.
	if err := st.UnblockSender(owner.ID, "maya@chen.dev"); err != nil {
		t.Fatalf("UnblockSender: %v", err)
	}
	rec = signedPost(t, h, eventPayload("email_blocked_2", nil), webhookNow)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"received"`) {
		t.Fatalf("unblocked response = %d %s", rec.Code, rec.Body.String())
	}
	msgs, _ = st.ListUserMessages(owner.ID)
	if len(msgs) != 1 || len(msgs[0].BCCAddrs) != 1 || msgs[0].BCCAddrs[0] != "hidden@example.com" {
		t.Fatalf("stored after unblock = %+v", msgs)
	}
}
