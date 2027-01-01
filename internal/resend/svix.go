package resend

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DefaultWebhookTolerance is how far a webhook timestamp may drift from the
// server clock before the request is rejected.
const DefaultWebhookTolerance = 5 * time.Minute

var (
	// ErrWebhookSecret means the configured signing secret is missing or
	// malformed.
	ErrWebhookSecret = errors.New("resend: invalid webhook secret")
	// ErrWebhookHeaders means one of the svix-* headers is missing.
	ErrWebhookHeaders = errors.New("resend: missing webhook signature headers")
	// ErrWebhookTimestamp means the svix-timestamp is malformed or too old/new.
	ErrWebhookTimestamp = errors.New("resend: webhook timestamp outside tolerance")
	// ErrWebhookSignature means no v1 signature matched the payload.
	ErrWebhookSignature = errors.New("resend: invalid webhook signature")
)

// VerifyWebhook checks a Resend webhook's Svix signature against the raw
// request body. secret is the whsec_... signing secret, headers must include
// svix-id, svix-timestamp, and svix-signature. A non-positive tolerance uses
// DefaultWebhookTolerance.
func VerifyWebhook(secret string, headers http.Header, payload []byte, now time.Time, tolerance time.Duration) error {
	key, err := parseWebhookSecret(secret)
	if err != nil {
		return err
	}
	if tolerance <= 0 {
		tolerance = DefaultWebhookTolerance
	}
	msgID := strings.TrimSpace(headers.Get("svix-id"))
	tsRaw := strings.TrimSpace(headers.Get("svix-timestamp"))
	sigHeader := strings.TrimSpace(headers.Get("svix-signature"))
	if msgID == "" || tsRaw == "" || sigHeader == "" {
		return ErrWebhookHeaders
	}
	ts, err := strconv.ParseInt(tsRaw, 10, 64)
	if err != nil {
		return ErrWebhookTimestamp
	}
	window := int64(tolerance / time.Second)
	if tolerance%time.Second != 0 {
		window++
	}
	nowUnix := now.Unix()
	if ts < nowUnix-window || ts > nowUnix+window {
		return ErrWebhookTimestamp
	}

	signed := msgID + "." + tsRaw + "." + string(payload)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(signed))
	want := mac.Sum(nil)

	for _, part := range strings.Fields(sigHeader) {
		version, encoded, ok := strings.Cut(part, ",")
		if !ok || version != "v1" {
			continue
		}
		got, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			continue
		}
		if hmac.Equal(got, want) {
			return nil
		}
	}
	return ErrWebhookSignature
}

func parseWebhookSecret(secret string) ([]byte, error) {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return nil, ErrWebhookSecret
	}
	secret = strings.TrimPrefix(secret, "whsec_")
	key, err := base64.StdEncoding.DecodeString(secret)
	if err != nil {
		if key2, err2 := base64.RawStdEncoding.DecodeString(secret); err2 == nil {
			key = key2
		} else {
			return nil, fmt.Errorf("%w: %v", ErrWebhookSecret, err)
		}
	}
	if len(key) == 0 {
		return nil, ErrWebhookSecret
	}
	return key, nil
}
