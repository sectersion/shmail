package mbox

import (
	"strings"
	"testing"
	"time"
)

func TestParseMboxFixtures(t *testing.T) {
	input := "From maya@chen.dev Thu Jan  1 08:00:00 2027\r\n" +
		"From: =?utf-8?q?Maya_Chen?= <maya@chen.dev>\r\n" +
		"To: oliver@shmail.test, Arjun <arjun@patel.codes>\r\n" +
		"Cc: team@example.com\r\n" +
		"Subject: =?utf-8?q?Hello_=E2=9C=A8?= \x1b[31mred\x07\r\n" +
		"Date: Thu, 01 Jan 2027 08:00:00 +0000\r\n" +
		"Message-ID: <m1@chen.dev>\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"\r\n" +
		"Hello=20there\r\n" +
		">From the start\r\n" +
		">>From quoted\r\n" +
		"line two=0Acontinued\r\n" +
		"\r\n" +
		"From arjun@patel.codes Thu Jan  1 08:05:00 2027\n" +
		"From: Arjun <arjun@patel.codes>\n" +
		"To: oliver@shmail.test\n" +
		"Subject: Re: Hello\n" +
		"Date: Thu, 01 Jan 2027 08:05:00 +0000\n" +
		"In-Reply-To: <m1@chen.dev>\n" +
		"References: <m1@chen.dev>\n" +
		"Message-ID: <m2@patel.codes>\n" +
		"Content-Type: multipart/alternative; boundary=xyz\n" +
		"\n" +
		"--xyz\n" +
		"Content-Type: text/plain; charset=utf-8\n" +
		"Content-Transfer-Encoding: base64\n" +
		"\n" +
		"cmVwbHkgdGV4dA==\n" +
		"--xyz\n" +
		"Content-Type: text/html; charset=utf-8\n" +
		"\n" +
		"<p>reply <b>html</b></p>\n" +
		"--xyz--\n" +
		"\n" +
		"From missing@example.com Thu Jan  1 08:10:00 2027\n" +
		"Subject: no sender header\n" +
		"Date: Thu, 01 Jan 2027 08:10:00 +0000\n" +
		"Message-ID: <m3@example.com>\n" +
		"\n" +
		"envelope fallback body\n" +
		"\n" +
		"From broken@example.com Thu Jan  1 08:15:00 2027\n" +
		"Subject: missing date but valid from\n" +
		"\n" +
		"still accepted\n"

	res, err := Parse(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(res.Messages) != 4 || len(res.Skipped) != 0 {
		t.Fatalf("parsed %d skipped %+v", len(res.Messages), res.Skipped)
	}
	first := res.Messages[0]
	if first.FromName != "Maya Chen" || first.FromAddr != "maya@chen.dev" {
		t.Fatalf("first from = %q <%q>", first.FromName, first.FromAddr)
	}
	if len(first.To) != 2 || first.To[0] != "oliver@shmail.test" || first.To[1] != "arjun@patel.codes" || len(first.CC) != 1 || first.CC[0] != "team@example.com" {
		t.Fatalf("first recipients = %v / %v", first.To, first.CC)
	}
	if first.Subject != "Hello ✨ red" {
		t.Fatalf("first subject = %q", first.Subject)
	}
	if first.MessageID != "<m1@chen.dev>" {
		t.Fatalf("first message id = %q", first.MessageID)
	}
	if want := time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC); !first.Date.Equal(want) {
		t.Fatalf("first date = %v, want %v", first.Date, want)
	}
	if first.BodyText != "Hello there\nFrom the start\n>From quoted\nline two\ncontinued" {
		t.Fatalf("first body = %q", first.BodyText)
	}
	if first.RawHash == "" {
		t.Fatal("first raw hash empty")
	}

	second := res.Messages[1]
	if second.InReplyTo != "<m1@chen.dev>" || second.References != "<m1@chen.dev>" || second.MessageID != "<m2@patel.codes>" {
		t.Fatalf("second refs = %+v", second)
	}
	if second.BodyText != "reply text" || second.BodyHTML != "<p>reply <b>html</b></p>" {
		t.Fatalf("second bodies = %q / %q", second.BodyText, second.BodyHTML)
	}
	if !second.Date.Equal(time.Date(2027, 1, 1, 8, 5, 0, 0, time.UTC)) {
		t.Fatalf("second date = %v", second.Date)
	}

	third := res.Messages[2]
	if third.FromAddr != "missing@example.com" || third.Subject != "no sender header" || third.BodyText != "envelope fallback body" {
		t.Fatalf("third = %+v", third)
	}
	if !third.Date.Equal(time.Date(2027, 1, 1, 8, 10, 0, 0, time.UTC)) {
		t.Fatalf("third date = %v", third.Date)
	}
	fourth := res.Messages[3]
	if fourth.FromAddr != "broken@example.com" || fourth.MessageID != "" || fourth.BodyText != "still accepted" {
		t.Fatalf("fourth = %+v", fourth)
	}
	if !fourth.Date.Equal(time.Date(2027, 1, 1, 8, 15, 0, 0, time.UTC)) {
		t.Fatalf("fourth date = %v", fourth.Date)
	}
}

func TestParseSkipsMalformedAndHandlesHeaderlessStart(t *testing.T) {
	input := "From: maya@chen.dev\n" +
		"To: oliver@shmail.test\n" +
		"Subject: direct headers\n" +
		"Date: Thu, 01 Jan 2027 09:00:00 +0000\n" +
		"Message-ID: <direct@chen.dev>\n" +
		"\n" +
		"direct body\n" +
		"\n" +
		"From evil@example.com Thu Jan  1 09:05:00 2027\n" +
		"From: \x1b[31mevil@example.com\n" +
		"Subject: bad multipart\n" +
		"Content-Type: multipart/mixed\n" +
		"\n" +
		"broken\n"

	res, err := Parse(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(res.Messages) != 1 || res.Messages[0].Subject != "direct headers" || res.Messages[0].BodyText != "direct body" {
		t.Fatalf("messages = %+v", res.Messages)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Index != 2 || !strings.Contains(res.Skipped[0].Reason, "boundary") {
		t.Fatalf("skipped = %+v", res.Skipped)
	}

	empty, err := Parse(strings.NewReader(""))
	if err != nil || len(empty.Messages) != 0 || len(empty.Skipped) != 0 {
		t.Fatalf("empty parse = %+v, %v", empty, err)
	}
}
