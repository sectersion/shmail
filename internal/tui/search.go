package tui

import (
	"regexp"
	"sort"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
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

// searchHighlightTerms returns the visible query terms to emphasize in
// results. Structured filters such as is:unread and before:/after: dates are
// skipped because highlighting them would not help scan matches.
func searchHighlightTerms(query string) []string {
	var terms []string
	seen := map[string]bool{}
	for _, term := range mail.ParseSearchQuery(query) {
		switch term.Field {
		case "is", "before", "after":
			continue
		}
		value := strings.TrimSpace(term.Value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if seen[key] {
			continue
		}
		seen[key] = true
		terms = append(terms, value)
	}
	sort.SliceStable(terms, func(i, j int) bool {
		if len(terms[i]) != len(terms[j]) {
			return len(terms[i]) > len(terms[j])
		}
		return terms[i] < terms[j]
	})
	return terms
}

// highlightStyled renders text with each query term wrapped in the match
// style while keeping the base style on the surrounding text.
func highlightStyled(text string, terms []string, base, match lipgloss.Style) string {
	if text == "" {
		return ""
	}
	if len(terms) == 0 {
		return base.Render(text)
	}
	quoted := make([]string, 0, len(terms))
	for _, term := range terms {
		if term != "" {
			quoted = append(quoted, regexp.QuoteMeta(term))
		}
	}
	if len(quoted) == 0 {
		return base.Render(text)
	}
	re, err := regexp.Compile("(?i)(" + strings.Join(quoted, "|") + ")")
	if err != nil {
		return base.Render(text)
	}
	locs := re.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return base.Render(text)
	}
	var b strings.Builder
	last := 0
	for _, loc := range locs {
		if loc[0] > last {
			b.WriteString(base.Render(text[last:loc[0]]))
		}
		b.WriteString(match.Render(text[loc[0]:loc[1]]))
		last = loc[1]
	}
	if last < len(text) {
		b.WriteString(base.Render(text[last:]))
	}
	return b.String()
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
