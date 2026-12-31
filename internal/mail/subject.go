package mail

import (
	"regexp"
	"strings"
)

var subjectPrefixRe = regexp.MustCompile(`(?i)^\s*(re|fwd?|aw|sv)\s*(\[\d+\])?\s*:\s*`)

// TrimSubjectPrefixes removes any leading Re:/Fwd:/Fw:/Aw:/Sv: prefixes
// (including numbered forms like "Re[2]:").
func TrimSubjectPrefixes(subject string) string {
	s := strings.TrimSpace(subject)
	for {
		next := subjectPrefixRe.ReplaceAllString(s, "")
		if next == s {
			break
		}
		s = next
	}
	return strings.TrimSpace(s)
}

// NormalizeSubject produces the fallback threading key: prefixes stripped,
// lowercased, whitespace collapsed.
func NormalizeSubject(subject string) string {
	s := strings.ToLower(TrimSubjectPrefixes(subject))
	return strings.Join(strings.Fields(s), " ")
}
