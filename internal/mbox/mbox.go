// Package mbox parses mbox streams into inbound messages ready for storage.
package mbox

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"strings"
	"time"

	shmail "github.com/sectersion/shmail/internal/mail"
)

// Message is one parsed mbox message. Header and body values are sanitized.
type Message struct {
	FromName   string
	FromAddr   string
	To         []string
	CC         []string
	BCC        []string
	Subject    string
	Date       time.Time
	MessageID  string
	InReplyTo  string
	References string
	BodyText   string
	BodyHTML   string
	RawHash    string
}

// Skip describes one mbox entry that could not be parsed.
type Skip struct {
	Index  int
	Reason string
}

// Result is the parsed mbox stream plus any entries skipped with a reason.
type Result struct {
	Messages []Message
	Skipped  []Skip
}

const maxMboxBytes = 64 << 20

type chunk struct {
	envelope string
	lines    []string
}

// Parse reads an mbox stream. Messages are separated by Unix From_ envelope
// lines; a stream that starts directly with headers is also accepted.
func Parse(r io.Reader) (Result, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxMboxBytes+1))
	if err != nil {
		return Result{}, fmt.Errorf("read mbox: %w", err)
	}
	if len(data) > maxMboxBytes {
		return Result{}, fmt.Errorf("mbox is too large (max %d MB)", maxMboxBytes>>20)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	var chunks []chunk
	var cur chunk
	flush := func() {
		if len(cur.lines) > 0 {
			chunks = append(chunks, cur)
		}
		cur = chunk{}
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "From ") {
			flush()
			cur.envelope = line
			continue
		}
		cur.lines = append(cur.lines, line)
	}
	flush()

	var res Result
	for i, ch := range chunks {
		msg, err := parseChunk(ch)
		if err != nil {
			res.Skipped = append(res.Skipped, Skip{Index: i + 1, Reason: err.Error()})
			continue
		}
		res.Messages = append(res.Messages, msg)
	}
	return res, nil
}

func parseChunk(ch chunk) (Message, error) {
	raw := strings.Join(ch.lines, "\n")
	if strings.TrimSpace(raw) == "" {
		return Message{}, errors.New("empty message")
	}
	hash := sha256.Sum256([]byte(raw))
	unescaped := make([]string, len(ch.lines))
	for i, line := range ch.lines {
		unescaped[i] = unescapeLine(line)
	}
	raw = strings.Join(unescaped, "\n")
	parsed, err := netmail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		return Message{}, fmt.Errorf("malformed message: %v", err)
	}
	bodyRaw, err := io.ReadAll(io.LimitReader(parsed.Body, maxMboxBytes))
	if err != nil {
		return Message{}, fmt.Errorf("read body: %v", err)
	}
	bodyText, bodyHTML, err := decodeBody(parsed.Header, bodyRaw)
	if err != nil {
		return Message{}, err
	}

	envAddr, envDate := parseEnvelope(ch.envelope)
	fromRaw := decodeHeader(parsed.Header.Get("From"))
	fromName, fromAddr := parseFrom(fromRaw)
	if fromAddr == "" {
		fromAddr = envAddr
	}
	if fromAddr == "" || shmail.ValidateAddress(fromAddr) != nil {
		return Message{}, errors.New("missing or invalid From address")
	}
	fromName = shmail.SanitizeHeader(fromName)
	fromAddr = shmail.NormalizeAddress(fromAddr)

	msg := Message{
		FromName:   fromName,
		FromAddr:   fromAddr,
		To:         parseAddressList(parsed.Header.Get("To")),
		CC:         parseAddressList(parsed.Header.Get("Cc")),
		BCC:        parseAddressList(parsed.Header.Get("Bcc")),
		Subject:    shmail.SanitizeHeader(decodeHeader(parsed.Header.Get("Subject"))),
		Date:       parseMessageDate(parsed.Header.Get("Date")),
		MessageID:  normalizeMessageID(parsed.Header.Get("Message-ID")),
		InReplyTo:  shmail.SanitizeHeader(parsed.Header.Get("In-Reply-To")),
		References: shmail.SanitizeHeader(parsed.Header.Get("References")),
		BodyText:   strings.TrimRight(shmail.SanitizeText(bodyText), "\n"),
		BodyHTML:   strings.TrimRight(shmail.SanitizeText(bodyHTML), "\n"),
		RawHash:    hex.EncodeToString(hash[:]),
	}
	if msg.Date.IsZero() && !envDate.IsZero() {
		msg.Date = envDate
	}
	return msg, nil
}

// unescapeLine removes the single mboxrd quote added to a body line that
// starts with From (or with an already-quoted From line).
func unescapeLine(line string) string {
	if !strings.HasPrefix(line, ">") {
		return line
	}
	trimmed := line
	for strings.HasPrefix(trimmed, ">") {
		trimmed = trimmed[1:]
	}
	if strings.HasPrefix(trimmed, "From ") {
		return line[1:]
	}
	return line
}

func parseEnvelope(line string) (addr string, date time.Time) {
	rest := strings.TrimSpace(strings.TrimPrefix(line, "From "))
	if rest == "" {
		return "", time.Time{}
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return "", time.Time{}
	}
	if shmail.ValidateAddress(shmail.NormalizeAddress(fields[0])) == nil {
		addr = shmail.NormalizeAddress(fields[0])
	}
	if len(fields) > 1 {
		datePart := strings.Join(fields[1:], " ")
		for _, layout := range []string{time.ANSIC, time.RFC1123Z, time.RFC822Z, time.RFC822, time.UnixDate} {
			if t, err := time.Parse(layout, datePart); err == nil {
				return addr, t
			}
		}
	}
	return addr, time.Time{}
}

func decodeHeader(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	dec := &mime.WordDecoder{}
	if decoded, err := dec.DecodeHeader(v); err == nil {
		return decoded
	}
	return v
}

func parseFrom(v string) (name, addr string) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", ""
	}
	if a, err := netmail.ParseAddress(v); err == nil {
		return a.Name, shmail.NormalizeAddress(a.Address)
	}
	if i := strings.LastIndex(v, "<"); i >= 0 {
		rest := strings.TrimSuffix(v[i+1:], ">")
		if j := strings.Index(rest, ">"); j >= 0 {
			rest = rest[:j]
		}
		return strings.Trim(strings.TrimSpace(v[:i]), "\""), shmail.NormalizeAddress(strings.TrimSpace(rest))
	}
	return "", shmail.NormalizeAddress(v)
}

func parseAddressList(raw string) []string {
	decoded := decodeHeader(raw)
	if strings.TrimSpace(decoded) == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(addr string) {
		addr = shmail.NormalizeAddress(addr)
		if addr == "" || seen[addr] || shmail.ValidateAddress(addr) != nil {
			return
		}
		seen[addr] = true
		out = append(out, addr)
	}
	if addrs, err := netmail.ParseAddressList(decoded); err == nil {
		for _, a := range addrs {
			add(a.Address)
		}
		return out
	}
	for _, part := range strings.Split(decoded, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if a, err := netmail.ParseAddress(part); err == nil {
			add(a.Address)
			continue
		}
		if i := strings.LastIndex(part, "<"); i >= 0 {
			part = strings.TrimSuffix(part[i+1:], ">")
			if j := strings.Index(part, ">"); j >= 0 {
				part = part[:j]
			}
		}
		add(part)
	}
	return out
}

func normalizeMessageID(v string) string {
	v = shmail.SanitizeHeader(v)
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "<")
	v = strings.TrimSuffix(v, ">")
	if v == "" {
		return ""
	}
	return "<" + v + ">"
}

func parseMessageDate(v string) time.Time {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}
	}
	if t, err := netmail.ParseDate(v); err == nil {
		return t
	}
	for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822, time.ANSIC, time.UnixDate} {
		if t, err := time.Parse(layout, v); err == nil {
			return t
		}
	}
	return time.Time{}
}

func decodeBody(h interface{ Get(string) string }, body []byte) (text, html string, err error) {
	ct := strings.TrimSpace(h.Get("Content-Type"))
	if ct == "" {
		ct = "text/plain; charset=utf-8"
	}
	mediaType, params, err := mime.ParseMediaType(ct)
	if err != nil {
		mediaType, params = "text/plain", nil
	}
	decoded, err := decodeTransfer(body, strings.ToLower(strings.TrimSpace(h.Get("Content-Transfer-Encoding"))))
	if err != nil {
		return "", "", fmt.Errorf("decode body: %v", err)
	}
	if strings.HasPrefix(mediaType, "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			return "", "", errors.New("multipart message is missing a boundary")
		}
		mr := multipart.NewReader(bytes.NewReader(decoded), boundary)
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return "", "", fmt.Errorf("read multipart: %v", err)
			}
			partBody, err := io.ReadAll(io.LimitReader(part, maxMboxBytes))
			if err != nil {
				return "", "", fmt.Errorf("read part: %v", err)
			}
			pt, ph, err := decodeBody(part.Header, partBody)
			if err != nil {
				return "", "", err
			}
			if text == "" && pt != "" {
				text = pt
			}
			if html == "" && ph != "" {
				html = ph
			}
			if text != "" && html != "" {
				break
			}
		}
		return text, html, nil
	}
	content := string(decoded)
	switch mediaType {
	case "text/plain":
		return content, "", nil
	case "text/html":
		return "", content, nil
	default:
		return "", "", nil
	}
}

func decodeTransfer(body []byte, enc string) ([]byte, error) {
	switch enc {
	case "", "7bit", "8bit", "binary":
		return body, nil
	case "quoted-printable":
		return io.ReadAll(quotedprintable.NewReader(bytes.NewReader(body)))
	case "base64":
		clean := strings.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, string(body))
		return io.ReadAll(base64.NewDecoder(base64.StdEncoding, strings.NewReader(clean)))
	default:
		return body, nil
	}
}
