package mbox

import (
	"strings"
	"testing"
	"unicode"
)

func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		"",
		"From sender@example.com Mon Jan  1 00:00:00 2027\nFrom: A <a@example.com>\nSubject: hi\n\nbody\n",
		"From: a@example.com\nSubject: no envelope\n\nhello",
		"From a@example.com date\nFrom: a@example.com\nContent-Type: multipart/mixed; boundary=x\n\n--x\nContent-Type: text/plain\n\npart\n--x--\n",
		"From a@example.com date\nFrom: bad\n\n",
		"From a@example.com date\nFrom: a@example.com\nSubject: =?utf-8?q?hi?=\n\n>From escaped\nline\n",
		"From a@example.com date\nFrom: a@example.com\nContent-Transfer-Encoding: base64\n\n!!!notbase64\n",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		res, err := Parse(strings.NewReader(s))
		if err != nil {
			t.Fatalf("Parse returned error for in-memory input: %v", err)
		}
		for _, msg := range res.Messages {
			for _, field := range []string{msg.FromName, msg.FromAddr, msg.Subject, msg.BodyText, msg.BodyHTML} {
				if strings.ContainsRune(field, 0x1b) {
					t.Fatalf("escape survived parse of %q", s)
				}
				for _, r := range field {
					if r != '\n' && r != '\t' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || unicode.Is(unicode.Cf, r)) {
						t.Fatalf("unsafe rune %U survived parse of %q", r, s)
					}
				}
			}
			if strings.ContainsAny(msg.FromAddr, "\r\n") || strings.ContainsAny(msg.Subject, "\r\n") {
				t.Fatalf("header kept newline: %+v", msg)
			}
		}
	})
}
