package tui

import (
	"strings"
	"time"

	"github.com/sectersion/shmail/internal/mail"
)

func (m Model) matchesQuery(t Thread, query string) bool {
	terms := mail.ParseSearchQuery(query)
	if len(terms) == 0 {
		return true
	}
	for _, term := range terms {
		needle := strings.ToLower(strings.TrimSpace(term.Value))
		if needle == "" {
			continue
		}
		switch term.Field {
		case "is":
			switch term.Value {
			case "unread":
				if !t.Unread {
					return false
				}
			case "read":
				if t.Unread {
					return false
				}
			case "spam":
				if !t.IsSpam {
					return false
				}
			case "notspam", "ham":
				if t.IsSpam {
					return false
				}
			}
		case "before", "after":
			day, err := time.Parse("2006-01-02", term.Value)
			if err != nil {
				continue
			}
			if term.Field == "before" && !threadTimeBefore(t, day) {
				return false
			}
			if term.Field == "after" && !threadTimeAfter(t, day) {
				return false
			}
		case "from":
			if !threadHasMessage(t, func(msg Message) bool {
				return containsFold(msg.FromName, needle) || containsFold(msg.FromEmail, needle)
			}) {
				return false
			}
		case "to":
			if !threadHasMessage(t, func(msg Message) bool {
				return containsFold(msg.To, needle) || containsFold(msg.CC, needle) || containsFold(msg.BCC, needle)
			}) && !containsFold(t.To, needle) {
				return false
			}
		case "subject":
			if !containsFold(t.Subject, needle) {
				return false
			}
		default:
			if !threadTextContains(t, needle) {
				return false
			}
		}
	}
	return true
}

func threadHasMessage(t Thread, fn func(Message) bool) bool {
	for _, msg := range t.Messages {
		if fn(msg) {
			return true
		}
	}
	return false
}

func threadTextContains(t Thread, needle string) bool {
	if containsFold(t.FromName, needle) || containsFold(t.FromEmail, needle) ||
		containsFold(t.To, needle) || containsFold(t.Subject, needle) {
		return true
	}
	for _, msg := range t.Messages {
		if containsFold(msg.FromName, needle) || containsFold(msg.FromEmail, needle) ||
			containsFold(msg.To, needle) || containsFold(msg.CC, needle) ||
			containsFold(msg.BCC, needle) || containsFold(msg.Body, needle) {
			return true
		}
	}
	return false
}

func containsFold(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), needle)
}

func parseThreadDate(t Thread) (time.Time, bool) {
	if len(t.Messages) == 0 {
		return time.Time{}, false
	}
	msg := t.Messages[len(t.Messages)-1]
	for _, layout := range []string{"Jan 2, 2006 · 15:04", "Jan 2, 2006"} {
		if parsed, err := time.ParseInLocation(layout, msg.Date, time.Local); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func threadTimeBefore(t Thread, day time.Time) bool {
	ts, ok := parseThreadDate(t)
	return ok && ts.Before(day)
}

func threadTimeAfter(t Thread, day time.Time) bool {
	ts, ok := parseThreadDate(t)
	return ok && ts.After(day.Add(24*time.Hour-time.Nanosecond))
}
