package resend

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	testWebhookSecret  = "whsec_" + base64.StdEncoding.EncodeToString([]byte("shmail-svix-test-secret"))
	wrongWebhookSecret = "whsec_" + base64.StdEncoding.EncodeToString([]byte("shmail-svix-wrong-secret"))
)

func signWebhook(secret, id string, ts int64, payload []byte) string {
	key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + strconv.FormatInt(ts, 10) + "." + string(payload)))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func webhookHeaders(secret, id string, ts int64, payload []byte) http.Header {
	h := http.Header{}
	h.Set("svix-id", id)
	h.Set("svix-timestamp", strconv.FormatInt(ts, 10))
	h.Set("svix-signature", "v1,"+signWebhook(secret, id, ts, payload))
	return h
}

func TestVerifyWebhookFixture(t *testing.T) {
	// Fixture payload in the shape Resend documents for email.received.
	payload := []byte(`{
	  "type": "email.received",
	  "created_at": "2026-02-22T23:41:12.126Z",
	  "data": {
	    "email_id": "56761188-7520-42d8-8898-ff6fc54ce618",
	    "created_at": "2026-02-22T23:41:11.894Z",
	    "from": "Maya Chen <maya@chen.dev>",
	    "to": ["oliver@shmail.test"],
	    "cc": [],
	    "bcc": [],
	    "received_for": ["oliver@shmail.test"],
	    "message_id": "<111-222-333@email.example.com>",
	    "subject": "Re: hello",
	    "attachments": []
	  }
	}`)
	now := time.Unix(1771803675, 0).UTC()
	headers := webhookHeaders(testWebhookSecret, "msg_2abc", now.Unix(), payload)

	if err := VerifyWebhook(testWebhookSecret, headers, payload, now, 5*time.Minute); err != nil {
		t.Fatalf("VerifyWebhook: %v", err)
	}

	// Multiple signatures are allowed; one matching v1 is enough.
	h := webhookHeaders(testWebhookSecret, "msg_2abc", now.Unix(), payload)
	h.Set("svix-signature", "v1,not-a-real-signature v1,"+signWebhook(testWebhookSecret, "msg_2abc", now.Unix(), payload)+" v2,ignored")
	if err := VerifyWebhook(testWebhookSecret, h, payload, now, 0); err != nil {
		t.Fatalf("VerifyWebhook with multiple signatures: %v", err)
	}

	// Secret without the whsec_ prefix is accepted too.
	if err := VerifyWebhook(strings.TrimPrefix(testWebhookSecret, "whsec_"), headers, payload, now, 5*time.Minute); err != nil {
		t.Fatalf("VerifyWebhook without whsec_ prefix: %v", err)
	}
}

func TestVerifyWebhookRejections(t *testing.T) {
	payload := []byte(`{"type":"email.received","data":{"email_id":"abc"}}`)
	now := time.Unix(1771803675, 0).UTC()

	t.Run("tampered body", func(t *testing.T) {
		headers := webhookHeaders(testWebhookSecret, "msg_1", now.Unix(), payload)
		err := VerifyWebhook(testWebhookSecret, headers, append(payload, ' '), now, 5*time.Minute)
		if !errors.Is(err, ErrWebhookSignature) {
			t.Fatalf("err = %v, want ErrWebhookSignature", err)
		}
	})

	t.Run("wrong secret", func(t *testing.T) {
		headers := webhookHeaders(wrongWebhookSecret, "msg_1", now.Unix(), payload)
		if err := VerifyWebhook(testWebhookSecret, headers, payload, now, 5*time.Minute); !errors.Is(err, ErrWebhookSignature) {
			t.Fatalf("err = %v, want ErrWebhookSignature", err)
		}
	})

	t.Run("stale timestamp", func(t *testing.T) {
		ts := now.Add(-6 * time.Minute).Unix()
		headers := webhookHeaders(testWebhookSecret, "msg_1", ts, payload)
		if err := VerifyWebhook(testWebhookSecret, headers, payload, now, 5*time.Minute); !errors.Is(err, ErrWebhookTimestamp) {
			t.Fatalf("err = %v, want ErrWebhookTimestamp", err)
		}
	})

	t.Run("future timestamp", func(t *testing.T) {
		ts := now.Add(6 * time.Minute).Unix()
		headers := webhookHeaders(testWebhookSecret, "msg_1", ts, payload)
		if err := VerifyWebhook(testWebhookSecret, headers, payload, now, 5*time.Minute); !errors.Is(err, ErrWebhookTimestamp) {
			t.Fatalf("err = %v, want ErrWebhookTimestamp", err)
		}
	})

	t.Run("far-future timestamp", func(t *testing.T) {
		ts := int64(1) << 62
		headers := webhookHeaders(testWebhookSecret, "msg_1", ts, payload)
		if err := VerifyWebhook(testWebhookSecret, headers, payload, now, 5*time.Minute); !errors.Is(err, ErrWebhookTimestamp) {
			t.Fatalf("err = %v, want ErrWebhookTimestamp", err)
		}
	})

	t.Run("malformed timestamp", func(t *testing.T) {
		headers := webhookHeaders(testWebhookSecret, "msg_1", now.Unix(), payload)
		headers.Set("svix-timestamp", "yesterday")
		if err := VerifyWebhook(testWebhookSecret, headers, payload, now, 5*time.Minute); !errors.Is(err, ErrWebhookTimestamp) {
			t.Fatalf("err = %v, want ErrWebhookTimestamp", err)
		}
	})

	t.Run("missing headers", func(t *testing.T) {
		for _, name := range []string{"svix-id", "svix-timestamp", "svix-signature"} {
			headers := webhookHeaders(testWebhookSecret, "msg_1", now.Unix(), payload)
			headers.Del(name)
			if err := VerifyWebhook(testWebhookSecret, headers, payload, now, 5*time.Minute); !errors.Is(err, ErrWebhookHeaders) {
				t.Fatalf("missing %s: err = %v, want ErrWebhookHeaders", name, err)
			}
		}
	})

	t.Run("unknown signature version", func(t *testing.T) {
		headers := webhookHeaders(testWebhookSecret, "msg_1", now.Unix(), payload)
		headers.Set("svix-signature", "v2,"+signWebhook(testWebhookSecret, "msg_1", now.Unix(), payload))
		if err := VerifyWebhook(testWebhookSecret, headers, payload, now, 5*time.Minute); !errors.Is(err, ErrWebhookSignature) {
			t.Fatalf("err = %v, want ErrWebhookSignature", err)
		}
	})

	t.Run("bad secret", func(t *testing.T) {
		headers := webhookHeaders(testWebhookSecret, "msg_1", now.Unix(), payload)
		for _, secret := range []string{"", "whsec_", "whsec_not base64!"} {
			if err := VerifyWebhook(secret, headers, payload, now, 5*time.Minute); !errors.Is(err, ErrWebhookSecret) {
				t.Fatalf("secret %q: err = %v, want ErrWebhookSecret", secret, err)
			}
		}
	})
}
