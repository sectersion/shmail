package mail

import (
	"strings"
	"testing"
	"time"
)

func TestParseScheduleTime(t *testing.T) {
	now := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		raw     string
		want    time.Time
		wantErr string
	}{
		{"minutes", "2027-01-02 14:30", time.Date(2027, 1, 2, 14, 30, 0, 0, time.UTC), ""},
		{"seconds", "2027-01-02 14:30:45", time.Date(2027, 1, 2, 14, 30, 45, 0, time.UTC), ""},
		{"t separator", "2027-01-02T14:30", time.Date(2027, 1, 2, 14, 30, 0, 0, time.UTC), ""},
		{"rfc3339 offset", "2027-01-02T09:30:00-05:00", time.Date(2027, 1, 2, 14, 30, 0, 0, time.UTC), ""},
		{"rfc3339 zulu", "2027-01-02T14:30:00Z", time.Date(2027, 1, 2, 14, 30, 0, 0, time.UTC), ""},
		{"spaces trimmed", "  2027-01-02 14:30  ", time.Date(2027, 1, 2, 14, 30, 0, 0, time.UTC), ""},
		{"empty", "", time.Time{}, "enter a UTC time"},
		{"past", "2026-12-31 23:59", time.Time{}, "pick a time in the future"},
		{"now", "2027-01-01 10:00", time.Time{}, "pick a time in the future"},
		{"bad format", "tomorrow at noon", time.Time{}, "use YYYY-MM-DD HH:MM"},
		{"bad date", "2027-13-40 25:99", time.Time{}, "use YYYY-MM-DD HH:MM"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseScheduleTime(tc.raw, now)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("ParseScheduleTime(%q) err = %v, want %q", tc.raw, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseScheduleTime(%q): %v", tc.raw, err)
			}
			if !got.Equal(tc.want) || got.Location() != time.UTC {
				t.Fatalf("ParseScheduleTime(%q) = %v (%v), want %v UTC", tc.raw, got, got.Location(), tc.want)
			}
		})
	}
}

func TestFormatScheduleTime(t *testing.T) {
	at := time.Date(2027, 1, 2, 9, 5, 0, 0, time.FixedZone("CST", -6*3600))
	if got := FormatScheduleTime(at); got != "2027-01-02 15:05 UTC" {
		t.Fatalf("FormatScheduleTime = %q", got)
	}
}
