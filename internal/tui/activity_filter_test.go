package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestFilterActivity(t *testing.T) {
	base := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	events := []ActivityInfo{
		{Kind: "login", Detail: "signed in with ed25519", Actor: "oliver", At: base},
		{Kind: "key_added", Detail: "added ed25519 key yubikey", Actor: "maya", At: base.Add(-24 * time.Hour)},
		{Kind: "recovery_generated", Detail: "generated 8 one-time recovery codes", Actor: "oliver", At: base.Add(-72 * time.Hour)},
	}
	cases := []struct {
		filter string
		want   []string
	}{
		{"", []string{"login", "key_added", "recovery_generated"}},
		{"kind:login", []string{"login"}},
		{"KIND:KEY_ADDED", []string{"key_added"}},
		{"actor:maya", []string{"key_added"}},
		{"actor:oliver kind:recovery_generated", []string{"recovery_generated"}},
		{"since:2026-12-31", []string{"login", "key_added"}},
		{"before:2026-12-31", []string{"recovery_generated"}},
		{"since:2027-01-01 before:2027-01-02", []string{"login"}},
		{"recovery", []string{"recovery_generated"}},
		{`"one-time recovery"`, []string{"recovery_generated"}},
		{"by maya", nil},
		{"since:not-a-date", nil},
		{"kind:missing", nil},
	}
	for _, tc := range cases {
		got := filterActivity(events, tc.filter)
		var kinds []string
		for _, e := range got {
			kinds = append(kinds, e.Kind)
		}
		if strings.Join(kinds, ",") != strings.Join(tc.want, ",") {
			t.Errorf("filter %q = %v, want %v", tc.filter, kinds, tc.want)
		}
	}
	if got := filterActivity(nil, "login"); len(got) != 0 {
		t.Fatalf("nil events = %+v", got)
	}
}

func TestActivityFilterCommandAndModal(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		activity: []ActivityInfo{
			{Kind: "login", Detail: "signed in with ed25519", Actor: "oliver", At: now},
			{Kind: "key_added", Detail: "added ed25519 key yubikey", Actor: "maya", At: now.Add(-24 * time.Hour)},
		},
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("activity kind:login")
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalActivity || m.activityFilter != "kind:login" {
		t.Fatalf("activity modal=%v filter=%q", m.modal, m.activityFilter)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "filter: kind:login") || !strings.Contains(view, "signed in with ed25519") || strings.Contains(view, "yubikey") {
		t.Fatalf("filtered activity view:\n%s", view)
	}

	m, _ = press(t, m, "/")
	if m.modal != modalCommand || m.cmdInput.Value() != "activity kind:login" {
		t.Fatalf("slash modal=%v input=%q", m.modal, m.cmdInput.Value())
	}
	m.cmdInput.SetValue("activity actor:maya")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	view = ansi.Strip(m.View().Content)
	if m.modal != modalActivity || !strings.Contains(view, "yubikey") || strings.Contains(view, "signed in with ed25519") {
		t.Fatalf("edited filter view:\n%s", view)
	}

	m, _ = press(t, m, "c")
	if m.activityFilter != "" {
		t.Fatalf("c did not clear filter: %q", m.activityFilter)
	}
	view = ansi.Strip(m.View().Content)
	if !strings.Contains(view, "signed in with ed25519") || !strings.Contains(view, "yubikey") {
		t.Fatalf("cleared activity view:\n%s", view)
	}
	m, _ = press(t, m, "esc")
	if m.modal != modalNone {
		t.Fatalf("esc modal = %v", m.modal)
	}
}
