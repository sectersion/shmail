// Package resend is a tiny client for the parts of Resend's HTTP API shmail
// uses: sending mail and looking up the Message-ID assigned to a sent email.
package resend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is Resend's production API host.
const DefaultBaseURL = "https://api.resend.com"

// ErrNoAPIKey is returned when the client has no API key configured.
var ErrNoAPIKey = errors.New("resend: no API key configured")

// Client talks to the Resend HTTP API.
type Client struct {
	APIKey  string
	BaseURL string
	HTTP    *http.Client
}

// New returns a client for apiKey. An empty key is allowed: Configured
// reports false and Send returns ErrNoAPIKey without touching the network.
func New(apiKey string) *Client {
	return &Client{
		APIKey:  strings.TrimSpace(apiKey),
		BaseURL: DefaultBaseURL,
		HTTP:    &http.Client{Timeout: 15 * time.Second},
	}
}

// Configured reports whether the client has an API key to send with.
func (c *Client) Configured() bool {
	return c != nil && c.APIKey != ""
}

func (c *Client) baseURL() string {
	b := strings.TrimSpace(c.BaseURL)
	if b == "" {
		b = DefaultBaseURL
	}
	return strings.TrimRight(b, "/")
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// SendRequest is one outbound email. Headers carries threading headers such as
// In-Reply-To and References. IdempotencyKey is sent as Resend's
// Idempotency-Key header so retries of the same stored message cannot produce
// duplicate mail.
type SendRequest struct {
	From           string
	To             []string
	CC             []string
	BCC            []string
	Subject        string
	Text           string
	Headers        map[string]string
	IdempotencyKey string
}

// SendResult is Resend's acknowledgement: the email id it assigned, and the
// RFC Message-ID when the API includes it.
type SendResult struct {
	ID        string `json:"id"`
	MessageID string `json:"message_id"`
}

// ReceivedEmail is a received email fetched from Resend's Receiving API. The
// webhook only carries metadata; this is where the body and headers come from.
type ReceivedEmail struct {
	ID          string            `json:"id"`
	From        string            `json:"from"`
	To          []string          `json:"to"`
	CC          []string          `json:"cc"`
	BCC         []string          `json:"bcc"`
	ReplyTo     []string          `json:"reply_to"`
	ReceivedFor []string          `json:"received_for"`
	Subject     string            `json:"subject"`
	Text        string            `json:"text"`
	HTML        string            `json:"html"`
	MessageID   string            `json:"message_id"`
	Headers     map[string]string `json:"headers"`
	CreatedAt   string            `json:"created_at"`
	// Authentication carries Resend's SPF/DKIM/DMARC summary for received mail.
	Authentication struct {
		SPF   string `json:"spf"`
		DKIM  string `json:"dkim"`
		DMARC string `json:"dmarc"`
	} `json:"authentication"`
}

// Header returns the first header matching name case-insensitively.
func (e ReceivedEmail) Header(name string) string {
	for k, v := range e.Headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

type sendPayload struct {
	From    string            `json:"from"`
	To      []string          `json:"to"`
	CC      []string          `json:"cc,omitempty"`
	BCC     []string          `json:"bcc,omitempty"`
	Subject string            `json:"subject"`
	Text    string            `json:"text"`
	Headers map[string]string `json:"headers,omitempty"`
}

// APIError is a non-2xx response from Resend.
type APIError struct {
	StatusCode int
	Name       string
	Message    string
}

func (e *APIError) Error() string {
	switch {
	case e.Name != "" && e.Message != "":
		return fmt.Sprintf("resend: %s: %s (%d)", e.Name, e.Message, e.StatusCode)
	case e.Message != "":
		return fmt.Sprintf("resend: %s (%d)", e.Message, e.StatusCode)
	case e.Name != "":
		return fmt.Sprintf("resend: %s (%d)", e.Name, e.StatusCode)
	default:
		return fmt.Sprintf("resend: request failed (%d)", e.StatusCode)
	}
}

// IsQuota reports whether err is Resend's daily or monthly quota error.
func IsQuota(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	return ae.Name == "daily_quota_exceeded" || ae.Name == "monthly_quota_exceeded"
}

// IsRateLimited reports whether err is Resend throttling the request.
func IsRateLimited(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	return ae.StatusCode == http.StatusTooManyRequests || ae.Name == "rate_limit_exceeded"
}

// IsRetryable reports whether a send failure is worth retrying with the same
// idempotency key: network/transport failures, timeouts, throttling, and 5xx
// responses. Quota exhaustion, bad credentials, and validation errors are
// terminal until the user intervenes.
func IsRetryable(err error) bool {
	if err == nil || errors.Is(err, ErrNoAPIKey) {
		return false
	}
	var ae *APIError
	if errors.As(err, &ae) {
		if IsQuota(err) {
			return false
		}
		return ae.StatusCode == http.StatusRequestTimeout || ae.StatusCode == http.StatusTooManyRequests || ae.StatusCode >= 500
	}
	return true
}

// Send posts one email to Resend.
func (c *Client) Send(ctx context.Context, req SendRequest) (SendResult, error) {
	if !c.Configured() {
		return SendResult{}, ErrNoAPIKey
	}
	payload := sendPayload{
		From:    req.From,
		To:      req.To,
		CC:      req.CC,
		BCC:     req.BCC,
		Subject: req.Subject,
		Text:    req.Text,
		Headers: req.Headers,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return SendResult{}, fmt.Errorf("resend: encode send request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/emails", bytes.NewReader(body))
	if err != nil {
		return SendResult{}, fmt.Errorf("resend: build send request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if key := strings.TrimSpace(req.IdempotencyKey); key != "" {
		httpReq.Header.Set("Idempotency-Key", key)
	}

	resp, err := c.httpClient().Do(httpReq)
	if err != nil {
		return SendResult{}, fmt.Errorf("resend: send: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := readLimited(resp.Body)
	if err != nil {
		return SendResult{}, fmt.Errorf("resend: read send response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return SendResult{}, parseAPIError(resp.StatusCode, raw)
	}
	var out SendResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return SendResult{}, fmt.Errorf("resend: decode send response: %w", err)
	}
	if out.ID == "" {
		return SendResult{}, errors.New("resend: send response had no id")
	}
	return out, nil
}

// FetchReceived retrieves a received email's headers, text, and HTML from
// Resend's Receiving API.
func (c *Client) FetchReceived(ctx context.Context, id string) (ReceivedEmail, error) {
	if !c.Configured() {
		return ReceivedEmail{}, ErrNoAPIKey
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ReceivedEmail{}, errors.New("resend: empty email id")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/emails/receiving/"+url.PathEscape(id), nil)
	if err != nil {
		return ReceivedEmail{}, fmt.Errorf("resend: build received request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
	httpReq.Header.Set("Accept", "application/json")

	resp, err := c.httpClient().Do(httpReq)
	if err != nil {
		return ReceivedEmail{}, fmt.Errorf("resend: fetch received: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := readLimited(resp.Body)
	if err != nil {
		return ReceivedEmail{}, fmt.Errorf("resend: read received response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return ReceivedEmail{}, parseAPIError(resp.StatusCode, raw)
	}
	var out ReceivedEmail
	if err := json.Unmarshal(raw, &out); err != nil {
		return ReceivedEmail{}, fmt.Errorf("resend: decode received response: %w", err)
	}
	if out.ID == "" {
		out.ID = id
	}
	return out, nil
}

// MessageID returns the RFC Message-ID Resend assigned to a sent email. The
// send response only carries the email id, so this is a follow-up lookup.
func (c *Client) MessageID(ctx context.Context, id string) (string, error) {
	if !c.Configured() {
		return "", ErrNoAPIKey
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return "", errors.New("resend: empty email id")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/emails/"+url.PathEscape(id), nil)
	if err != nil {
		return "", fmt.Errorf("resend: build message id request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
	httpReq.Header.Set("Accept", "application/json")

	resp, err := c.httpClient().Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("resend: message id: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := readLimited(resp.Body)
	if err != nil {
		return "", fmt.Errorf("resend: read message id response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", parseAPIError(resp.StatusCode, raw)
	}
	var out struct {
		MessageID string `json:"message_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("resend: decode message id response: %w", err)
	}
	return out.MessageID, nil
}

func readLimited(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, 1<<20))
}

func parseAPIError(status int, raw []byte) *APIError {
	var body struct {
		Name    string `json:"name"`
		Message string `json:"message"`
	}
	ae := &APIError{StatusCode: status}
	if err := json.Unmarshal(raw, &body); err == nil {
		ae.Name = body.Name
		ae.Message = body.Message
	}
	if ae.Name == "" && ae.Message == "" {
		if text := strings.TrimSpace(string(raw)); text != "" {
			if len(text) > 200 {
				text = text[:200]
			}
			ae.Message = text
		}
	}
	return ae
}
