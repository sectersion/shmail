package mail

import (
	"errors"
	"strings"
	"time"
)

var scheduleLayouts = []string{
	"2006-01-02 15:04",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04",
	"2006-01-02T15:04:05",
	time.RFC3339,
}

// ParseScheduleTime parses a scheduled send time. Inputs without a zone are
// interpreted as UTC; RFC3339 values are converted to UTC. The time must be in
// the future relative to now.
func ParseScheduleTime(raw string, now time.Time) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, errors.New("enter a UTC time like 2027-01-02 14:00")
	}
	for _, layout := range scheduleLayouts {
		t, err := time.Parse(layout, raw)
		if err != nil {
			continue
		}
		t = t.UTC().Truncate(time.Second)
		if !t.After(now.UTC()) {
			return time.Time{}, errors.New("pick a time in the future (UTC)")
		}
		return t, nil
	}
	return time.Time{}, errors.New("use YYYY-MM-DD HH:MM in UTC, like 2027-01-02 14:00")
}

// FormatScheduleTime renders a scheduled send time consistently for status
// lines and toasts.
func FormatScheduleTime(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04 UTC")
}
