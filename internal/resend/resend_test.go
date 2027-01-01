package resend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := New("re_test_key")
	c.BaseURL = srv.URL + "/"
	return c
}

func TestSendRequestShape(t *testing.T) {
	var (
		method, path, auth, contentType string
		got                             map[string]any
	)
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		auth = r.Header.Get("Authorization")
		contentType = r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"email_abc123"}`))
	})

	res, err := c.Send(context.Background(), SendRequest{
		From:    "oliver <oliver@shmail.test>",
		To:      []string{"maya@chen.dev"},
		CC:      []string{"arjun@patel.codes"},
		BCC:     []string{"hidden@example.com"},
		Subject: "Re: hello",
		Text:    "hi there",
		Headers: map[string]string{
			"In-Reply-To": "<msg1@shmail.test>",
			"References":  "<msg1@shmail.test>",
		},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if res.ID != "email_abc123" {
		t.Fatalf("id = %q", res.ID)
	}
	if method != http.MethodPost || path != "/emails" {
		t.Fatalf("request = %s %s", method, path)
	}
	if auth != "Bearer re_test_key" {
		t.Fatalf("Authorization = %q", auth)
	}
	if contentType != "application/json" {
		t.Fatalf("Content-Type = %q", contentType)
	}
	if got["from"] != "oliver <oliver@shmail.test>" || got["subject"] != "Re: hello" || got["text"] != "hi there" {
		t.Fatalf("payload = %v", got)
	}
	to, _ := got["to"].([]any)
	if len(to) != 1 || to[0] != "maya@chen.dev" {
		t.Fatalf("payload to = %v", got["to"])
	}
	cc, _ := got["cc"].([]any)
	if len(cc) != 1 || cc[0] != "arjun@patel.codes" {
		t.Fatalf("payload cc = %v", got["cc"])
	}
	bcc, _ := got["bcc"].([]any)
	if len(bcc) != 1 || bcc[0] != "hidden@example.com" {
		t.Fatalf("payload bcc = %v", got["bcc"])
	}
	headers, _ := got["headers"].(map[string]any)
	if headers["In-Reply-To"] != "<msg1@shmail.test>" || headers["References"] != "<msg1@shmail.test>" {
		t.Fatalf("payload headers = %v", got["headers"])
	}
}

func TestSendWithoutHeadersOmitsField(t *testing.T) {
	var got map[string]any
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"id":"email_1"}`))
	})
	if _, err := c.Send(context.Background(), SendRequest{From: "a@x.dev", To: []string{"b@y.dev"}, Subject: "s", Text: "t"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if _, ok := got["headers"]; ok {
		t.Fatalf("headers should be omitted when empty, got %v", got["headers"])
	}
	if _, ok := got["cc"]; ok {
		t.Fatalf("cc should be omitted when empty, got %v", got["cc"])
	}
	if _, ok := got["bcc"]; ok {
		t.Fatalf("bcc should be omitted when empty, got %v", got["bcc"])
	}
}

func TestSendNoAPIKey(t *testing.T) {
	called := false
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = w.Write([]byte(`{"id":"email_1"}`))
	})
	c.APIKey = ""
	if c.Configured() {
		t.Fatal("Configured() should be false with an empty key")
	}
	_, err := c.Send(context.Background(), SendRequest{From: "a@x.dev", To: []string{"b@y.dev"}})
	if !errors.Is(err, ErrNoAPIKey) {
		t.Fatalf("Send error = %v, want ErrNoAPIKey", err)
	}
	if called {
		t.Fatal("Send should not call the API without a key")
	}
}

func TestSendAPIErrors(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantName   string
		wantMsg    string
		quota      bool
		rateLimted bool
	}{
		{
			name:     "daily quota",
			status:   http.StatusUnprocessableEntity,
			body:     `{"statusCode":422,"name":"daily_quota_exceeded","message":"You have reached your daily email sending quota."}`,
			wantName: "daily_quota_exceeded",
			wantMsg:  "You have reached your daily email sending quota.",
			quota:    true,
		},
		{
			name:     "monthly quota",
			status:   http.StatusUnprocessableEntity,
			body:     `{"statusCode":422,"name":"monthly_quota_exceeded","message":"Monthly quota reached."}`,
			wantName: "monthly_quota_exceeded",
			wantMsg:  "Monthly quota reached.",
			quota:    true,
		},
		{
			name:       "rate limited",
			status:     http.StatusTooManyRequests,
			body:       `{"statusCode":429,"name":"rate_limit_exceeded","message":"Too many requests."}`,
			wantName:   "rate_limit_exceeded",
			wantMsg:    "Too many requests.",
			rateLimted: true,
		},
		{
			name:     "invalid api key",
			status:   http.StatusUnauthorized,
			body:     `{"statusCode":401,"name":"validation_error","message":"API key is invalid"}`,
			wantName: "validation_error",
			wantMsg:  "API key is invalid",
		},
		{
			name:    "plain text error",
			status:  http.StatusBadGateway,
			body:    "upstream exploded",
			wantMsg: "upstream exploded",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			_, err := c.Send(context.Background(), SendRequest{From: "a@x.dev", To: []string{"b@y.dev"}, Subject: "s", Text: "t"})
			var ae *APIError
			if !errors.As(err, &ae) {
				t.Fatalf("Send error = %v, want *APIError", err)
			}
			if ae.StatusCode != tc.status || ae.Name != tc.wantName || ae.Message != tc.wantMsg {
				t.Fatalf("APIError = %+v, want status=%d name=%q msg=%q", ae, tc.status, tc.wantName, tc.wantMsg)
			}
			if IsQuota(err) != tc.quota {
				t.Fatalf("IsQuota(%v) = %v, want %v", err, IsQuota(err), tc.quota)
			}
			if IsRateLimited(err) != tc.rateLimted {
				t.Fatalf("IsRateLimited(%v) = %v, want %v", err, IsRateLimited(err), tc.rateLimted)
			}
		})
	}
}

func TestSendBadResponses(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{"not json", `not json`},
		{"missing id", `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			})
			if _, err := c.Send(context.Background(), SendRequest{From: "a@x.dev", To: []string{"b@y.dev"}, Subject: "s", Text: "t"}); err == nil {
				t.Fatal("Send should fail on malformed response")
			}
		})
	}
}

func TestMessageIDLookup(t *testing.T) {
	var method, path, auth string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, auth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"id":"email_abc123","message_id":"<abc123@resend.dev>"}`))
	})
	mid, err := c.MessageID(context.Background(), "email_abc123")
	if err != nil {
		t.Fatalf("MessageID: %v", err)
	}
	if mid != "<abc123@resend.dev>" {
		t.Fatalf("message id = %q", mid)
	}
	if method != http.MethodGet || path != "/emails/email_abc123" || auth != "Bearer re_test_key" {
		t.Fatalf("request = %s %s auth=%q", method, path, auth)
	}

	failing := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"statusCode":404,"name":"not_found","message":"Email not found"}`))
	})
	if _, err := failing.MessageID(context.Background(), "email_missing"); err == nil {
		t.Fatal("MessageID should error on 404")
	}
	if _, err := failing.MessageID(context.Background(), ""); err == nil {
		t.Fatal("MessageID should reject an empty id")
	}
	noKey := New("")
	if _, err := noKey.MessageID(context.Background(), "email_1"); !errors.Is(err, ErrNoAPIKey) {
		t.Fatalf("MessageID without key = %v, want ErrNoAPIKey", err)
	}
}

func TestFetchReceived(t *testing.T) {
	var method, path, auth string
	fixture := `{
	  "object": "email",
	  "id": "4ef9a417-02e9-4d39-ad75-9611e0fcc33c",
	  "to": ["oliver@shmail.test"],
	  "from": "Maya Chen <maya@chen.dev>",
	  "created_at": "2026-04-03T22:13:42.674Z",
	  "subject": "Re: hello",
	  "html": "<p>Hi <b>there</b></p>",
	  "text": "Hi there",
	  "headers": {
	    "from": "Maya Chen <maya@chen.dev>",
	    "in-reply-to": "<orig@shmail.test>",
	    "references": "<orig@shmail.test>",
	    "message-id": "<reply@chen.dev>"
	  },
	  "bcc": [],
	  "cc": ["arjun@patel.codes"],
	  "reply_to": [],
	  "received_for": ["oliver@shmail.test"],
	  "message_id": "<reply@chen.dev>",
	  "authentication": {"spf": "pass", "dkim": "pass", "dmarc": "gray"},
	  "attachments": []
	}`
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, auth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(fixture))
	})
	got, err := c.FetchReceived(context.Background(), "4ef9a417-02e9-4d39-ad75-9611e0fcc33c")
	if err != nil {
		t.Fatalf("FetchReceived: %v", err)
	}
	if method != http.MethodGet || path != "/emails/receiving/4ef9a417-02e9-4d39-ad75-9611e0fcc33c" || auth != "Bearer re_test_key" {
		t.Fatalf("request = %s %s auth=%q", method, path, auth)
	}
	if got.ID != "4ef9a417-02e9-4d39-ad75-9611e0fcc33c" || got.From != "Maya Chen <maya@chen.dev>" || got.Subject != "Re: hello" {
		t.Fatalf("received = %+v", got)
	}
	if got.Text != "Hi there" || got.HTML != "<p>Hi <b>there</b></p>" || got.MessageID != "<reply@chen.dev>" {
		t.Fatalf("body fields = %+v", got)
	}
	if got.Authentication.SPF != "pass" || got.Authentication.DKIM != "pass" || got.Authentication.DMARC != "gray" {
		t.Fatalf("authentication = %+v", got.Authentication)
	}
	if len(got.To) != 1 || got.To[0] != "oliver@shmail.test" || len(got.CC) != 1 || got.CC[0] != "arjun@patel.codes" {
		t.Fatalf("addresses = %+v", got)
	}
	if got.Header("In-Reply-To") != "<orig@shmail.test>" || got.Header("REFERENCES") != "<orig@shmail.test>" {
		t.Fatalf("header lookup = %q / %q", got.Header("In-Reply-To"), got.Header("References"))
	}
	if got.Header("missing") != "" {
		t.Fatalf("missing header = %q", got.Header("missing"))
	}

	// Null text decodes to an empty string.
	nullText := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"e1","text":null,"html":"<p>only html</p>"}`))
	})
	got, err = nullText.FetchReceived(context.Background(), "e1")
	if err != nil {
		t.Fatalf("FetchReceived null text: %v", err)
	}
	if got.Text != "" || got.HTML != "<p>only html</p>" {
		t.Fatalf("null text received = %+v", got)
	}

	// Errors: API error, missing key, empty id.
	failing := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"statusCode":404,"name":"not_found","message":"Email not found"}`))
	})
	var ae *APIError
	if _, err := failing.FetchReceived(context.Background(), "nope"); !errors.As(err, &ae) || ae.StatusCode != http.StatusNotFound {
		t.Fatalf("FetchReceived 404 = %v, want *APIError 404", err)
	}
	noKey := New("")
	if _, err := noKey.FetchReceived(context.Background(), "e1"); !errors.Is(err, ErrNoAPIKey) {
		t.Fatalf("FetchReceived without key = %v, want ErrNoAPIKey", err)
	}
	if _, err := failing.FetchReceived(context.Background(), "  "); err == nil {
		t.Fatal("FetchReceived should reject an empty id")
	}
}

func TestSendIdempotencyHeader(t *testing.T) {
	var got string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Idempotency-Key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"email_idem"}`))
	})
	if _, err := c.Send(context.Background(), SendRequest{
		From: "oliver <oliver@shmail.test>", To: []string{"maya@chen.dev"},
		Subject: "hi", Text: "hello", IdempotencyKey: "shmail-msg-42",
	}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got != "shmail-msg-42" {
		t.Fatalf("Idempotency-Key = %q, want shmail-msg-42", got)
	}
	// Without a key the header is omitted rather than sent empty.
	got = "unset"
	if _, err := c.Send(context.Background(), SendRequest{
		From: "oliver <oliver@shmail.test>", To: []string{"maya@chen.dev"},
		Subject: "hi", Text: "hello",
	}); err != nil {
		t.Fatalf("Send without key: %v", err)
	}
	if got != "" {
		t.Fatalf("empty Idempotency-Key header = %q", got)
	}
}

func TestIsRetryable(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"no api key", ErrNoAPIKey, false},
		{"network", errors.New("dial tcp: connection refused"), true},
		{"server error", &APIError{StatusCode: 500, Name: "application_error"}, true},
		{"bad gateway", &APIError{StatusCode: 502}, true},
		{"rate limited", &APIError{StatusCode: 429, Name: "rate_limit_exceeded"}, true},
		{"request timeout", &APIError{StatusCode: 408}, true},
		{"validation", &APIError{StatusCode: 422, Name: "validation_error"}, false},
		{"unauthorized", &APIError{StatusCode: 401}, false},
		{"daily quota", &APIError{StatusCode: 422, Name: "daily_quota_exceeded"}, false},
		{"monthly quota", &APIError{StatusCode: 422, Name: "monthly_quota_exceeded"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsRetryable(tc.err); got != tc.want {
				t.Fatalf("IsRetryable(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
