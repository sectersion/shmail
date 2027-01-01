package sshserver

import (
	"strings"
	"testing"
)

func TestAuthIncidentRing(t *testing.T) {
	ResetAuthIncidents()
	RecordAuthIncident(" 203.0.113.5:2200 ", "oliver\n", "SHA256:bad", "unknown key", true)
	RecordAuthIncident("203.0.113.6", "root", "", "password auth refused", false)
	events := RecentAuthIncidents(0)
	if len(events) != 2 {
		t.Fatalf("events = %+v, want 2", events)
	}
	if events[0].Remote != "203.0.113.6" || events[0].Reason != "password auth refused" || events[0].Blocked {
		t.Fatalf("newest incident = %+v", events[0])
	}
	if events[1].Remote != "203.0.113.5:2200" || strings.ContainsAny(events[1].User, "\n") || !events[1].Blocked {
		t.Fatalf("older incident = %+v", events[1])
	}
	if got := RecentAuthIncidents(1); len(got) != 1 || got[0].Reason != "password auth refused" {
		t.Fatalf("limited incidents = %+v", got)
	}
	for i := 0; i < maxAuthIncidents+5; i++ {
		RecordAuthIncident("203.0.113.9", "x", "", "connection rate limited", false)
	}
	if got := RecentAuthIncidents(500); len(got) != maxAuthIncidents {
		t.Fatalf("ring length = %d, want %d", len(got), maxAuthIncidents)
	}
	ResetAuthIncidents()
	if got := RecentAuthIncidents(0); len(got) != 0 {
		t.Fatalf("after reset = %+v", got)
	}
}
