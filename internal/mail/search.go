package mail

import (
	"strings"
	"time"
	"unicode"
)

// SearchTerm is one piece of a search query. Field is "text", "from", "to",
// "subject", "is", "before", or "after".
type SearchTerm struct {
	Field string
	Value string
}

// ParseSearchQuery splits a query into free-text terms and operators such as
// from:maya, to:arjun, subject:invite, is:unread, before:2026-01-01, and
// after:2026-01-01. Double quotes group spaces inside a value.
func ParseSearchQuery(query string) []SearchTerm {
	tokens := splitSearchTokens(query)
	terms := make([]SearchTerm, 0, len(tokens))
	for _, tok := range tokens {
		key, val, ok := strings.Cut(tok, ":")
		if ok {
			key = strings.ToLower(strings.TrimSpace(key))
			val = strings.TrimSpace(val)
			switch key {
			case "from", "to", "subject":
				if val != "" {
					terms = append(terms, SearchTerm{Field: key, Value: val})
					continue
				}
			case "is":
				val = strings.ToLower(val)
				if val == "unread" || val == "read" || val == "spam" || val == "notspam" || val == "ham" {
					terms = append(terms, SearchTerm{Field: "is", Value: val})
					continue
				}
			case "before", "after":
				if _, err := time.Parse("2006-01-02", val); err == nil {
					terms = append(terms, SearchTerm{Field: key, Value: val})
					continue
				}
			}
		}
		if strings.TrimSpace(tok) != "" {
			terms = append(terms, SearchTerm{Field: "text", Value: tok})
		}
	}
	return terms
}

func splitSearchTokens(q string) []string {
	var (
		tokens  []string
		b       strings.Builder
		inQuote bool
		escaped bool
	)
	flush := func() {
		if b.Len() > 0 {
			tokens = append(tokens, b.String())
			b.Reset()
		}
	}
	for _, r := range q {
		switch {
		case escaped:
			b.WriteRune(r)
			escaped = false
		case r == '\\' && inQuote:
			escaped = true
		case r == '"':
			inQuote = !inQuote
		case unicode.IsSpace(r) && !inQuote:
			flush()
		default:
			b.WriteRune(r)
		}
	}
	flush()
	return tokens
}
