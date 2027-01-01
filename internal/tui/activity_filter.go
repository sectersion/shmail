package tui

import (
	"strings"
	"time"
	"unicode"
)

// filterActivity applies the :activity filter language to loaded events.
// Supported operators are kind:<kind>, actor:<name>, since:YYYY-MM-DD, and
// before:YYYY-MM-DD; bare terms match kind, label, detail, or actor.
func filterActivity(events []ActivityInfo, filter string) []ActivityInfo {
	tokens := splitActivityFilter(filter)
	if len(tokens) == 0 {
		return events
	}
	out := make([]ActivityInfo, 0, len(events))
	for _, e := range events {
		if activityMatches(e, tokens) {
			out = append(out, e)
		}
	}
	return out
}

func splitActivityFilter(filter string) []string {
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
	for _, r := range filter {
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

func activityMatches(e ActivityInfo, tokens []string) bool {
	for _, token := range tokens {
		key, val, ok := strings.Cut(token, ":")
		if ok {
			key = strings.ToLower(strings.TrimSpace(key))
			val = strings.TrimSpace(val)
			switch key {
			case "kind":
				if !strings.EqualFold(e.Kind, val) {
					return false
				}
				continue
			case "actor":
				if !strings.EqualFold(e.Actor, val) {
					return false
				}
				continue
			case "since", "before":
				if day, err := time.Parse("2006-01-02", val); err == nil {
					if e.At.IsZero() {
						return false
					}
					if key == "since" && e.At.Before(day) {
						return false
					}
					if key == "before" && !e.At.Before(day) {
						return false
					}
					continue
				}
			}
		}
		needle := strings.ToLower(token)
		if !containsFold(e.Kind, needle) && !containsFold(activityKindLabel(e.Kind), needle) &&
			!containsFold(e.Detail, needle) && !containsFold(e.Actor, needle) {
			return false
		}
	}
	return true
}
