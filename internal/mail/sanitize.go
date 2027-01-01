package mail

import (
	"strings"
	"unicode"
)

// SanitizeText strips ANSI escape sequences, control characters, and bidi
// formatting characters from untrusted mail text, and normalizes line endings
// to \n. Tabs and newlines survive; everything else below 0x20 is dropped.
func SanitizeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")

	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == 0x1b:
			i = skipEscape(runes, i)
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r == '\u2028' || r == '\u2029':
			b.WriteRune('\n')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			// drop other C0/C1 control characters (NUL, BEL, BS, DEL, ...)
		case unicode.Is(unicode.Cf, r):
			// drop format characters such as bidi overrides and zero-width
			// joiners that can reorder or hide text in a terminal
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SanitizeHeader cleans an untrusted single-line header value (subject,
// display name, error detail): escape/control/bidi characters are stripped and
// any line breaks or tabs collapse into single spaces.
func SanitizeHeader(s string) string {
	s = SanitizeText(s)
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return strings.Join(strings.Fields(s), " ")
}

// skipEscape returns the index of the last rune consumed by the escape
// sequence that starts at runes[i] (which is ESC).
func skipEscape(runes []rune, i int) int {
	n := len(runes)
	if i+1 >= n {
		return i
	}
	next := runes[i+1]
	switch next {
	case '[': // CSI: parameter/intermediate bytes, then a final byte 0x40-0x7e
		j := i + 2
		for j < n && !(runes[j] >= 0x40 && runes[j] <= 0x7e) {
			j++
		}
		if j < n {
			return j
		}
		return n - 1
	case ']', 'P', '^', '_': // OSC / DCS / PM / APC: ends at BEL or ST (ESC \)
		j := i + 2
		for j < n {
			if runes[j] == 0x07 {
				return j
			}
			if runes[j] == 0x1b && j+1 < n && runes[j+1] == '\\' {
				return j + 1
			}
			j++
		}
		return n - 1
	case '(', ')', '#', '%': // character-set designators take one more byte
		if i+2 < n {
			return i + 2
		}
		return i + 1
	default:
		return i + 1
	}
}

// Snippet builds a single-line preview of a message body: quoted lines are
// skipped, whitespace is collapsed, and the result is cut at maxRunes runes
// with an ellipsis when truncated.
func Snippet(body string, maxRunes int) string {
	if maxRunes < 1 {
		maxRunes = 120
	}
	var parts []string
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ">") {
			continue
		}
		parts = append(parts, line)
	}
	s := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return strings.TrimSpace(string(runes[:maxRunes])) + "…"
}
