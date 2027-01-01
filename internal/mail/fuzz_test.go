package mail

import (
	"strings"
	"testing"
	"unicode"
)

func FuzzSanitizeText(f *testing.F) {
	for _, seed := range []string{
		"", "hello", "\x1b[31mred\x1b[0m", "\x1b]8;;https://example.com\x07link\x1b]8;;\x07",
		"line1\r\nline2\rline3", "a\x00b\x07c\x7fd", "\u202eoverride", "tab\there",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := SanitizeText(s)
		if out != SanitizeText(out) {
			t.Fatalf("SanitizeText is not idempotent: %q -> %q -> %q", s, out, SanitizeText(out))
		}
		for _, r := range out {
			if r == '\n' || r == '\t' {
				continue
			}
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || unicode.Is(unicode.Cf, r) {
				t.Fatalf("unsafe rune %U survived sanitize of %q: %q", r, s, out)
			}
		}
		header := SanitizeHeader(s)
		if strings.ContainsAny(header, "\r\n\t") {
			t.Fatalf("header kept line break/tab: %q -> %q", s, header)
		}
	})
}

func FuzzHTMLToText(f *testing.F) {
	for _, seed := range []string{
		"", "<p>hello</p>", "<script>alert(1)</script><b>ok</b>",
		"<a href=\"https://example.com\">link</a>", "<!-- comment -->text",
		"<div>a<br>b</div>", "<p>unterminated", "<style>body{}</style>safe",
		"&lt;b&gt;entities&amp;", "<img src=x onerror=alert(1)>",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := HTMLToText(s)
		if strings.ContainsRune(out, 0x1b) {
			t.Fatalf("escape survived HTMLToText: %q -> %q", s, out)
		}
		if out != SanitizeText(out) {
			t.Fatalf("HTMLToText output is not sanitized: %q", out)
		}
	})
}

func FuzzParseSearchQuery(f *testing.F) {
	for _, seed := range []string{
		"", "maya", "from:maya", "from:\"maya chen\" subject:hello",
		"is:unread is:read is:spam is:ham", "before:2027-01-01 after:2026-12-31",
		"before:not-a-date", "from: to: subject:", "\"unterminated quote",
		"a\\\"b", "is:unknown", "from:foo:bar", "   spaced   terms   ",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, q string) {
		terms := ParseSearchQuery(q)
		for _, term := range terms {
			switch term.Field {
			case "text", "from", "to", "subject", "is", "before", "after":
			default:
				t.Fatalf("unexpected field %q from %q", term.Field, q)
			}
			if strings.TrimSpace(term.Value) == "" {
				t.Fatalf("empty term value for %q: %+v", q, term)
			}
			if term.Field == "is" {
				switch term.Value {
				case "unread", "read", "spam", "notspam", "ham":
				default:
					t.Fatalf("unexpected is value %q from %q", term.Value, q)
				}
			}
		}
	})
}
