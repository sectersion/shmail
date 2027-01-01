package resend

import (
	"encoding/base64"
	"net/http"
	"testing"
	"time"
)

func FuzzVerifyWebhook(f *testing.F) {
	secret := "whsec_" + base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	f.Add("{}", "msg_1", "1700000000", "v1,invalid")
	f.Add("{\"type\":\"email.received\"}", "", "", "")
	f.Add("", "msg", "not-a-timestamp", "v1,")
	f.Fuzz(func(t *testing.T, payload, id, timestamp, signature string) {
		headers := http.Header{}
		if id != "" {
			headers.Set("svix-id", id)
		}
		if timestamp != "" {
			headers.Set("svix-timestamp", timestamp)
		}
		if signature != "" {
			headers.Set("svix-signature", signature)
		}
		now := time.Unix(1700000000, 0).UTC()
		err := VerifyWebhook(secret, headers, []byte(payload), now, DefaultWebhookTolerance)
		if err == nil && payload != "" && id != "" && timestamp != "" && signature != "" {
			t.Fatalf("unexpected verification success for arbitrary signature %q", signature)
		}
	})
}
