package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestOwnerAuditModal(t *testing.T) {
	now := time.Date(2027, 1, 1, 7, 0, 0, 0, time.UTC)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		audit: AuditInfo{
			GlobalSends: 3,
			GlobalLimit: 60,
			ActiveSessions: []AuditSession{
				{Username: "oliver", Remote: "203.0.113.1:2200", Fingerprint: "SHA256:owner", Channel: "#general", ConnectedAt: now.Add(-20 * time.Minute), Current: true},
				{Username: "maya", Remote: "203.0.113.2:2200", Fingerprint: "SHA256:maya", ConnectedAt: now.Add(-5 * time.Minute), Idle: true, IdleFor: 2 * time.Minute, Away: "lunch"},
			},
			AuthIncidents: []AuditIncident{
				{Remote: "198.51.100.7", User: "oliver", Fingerprint: "SHA256:bad", Reason: "unknown key", At: now.Add(-4 * time.Minute), Blocked: true},
			},
			RecentEvents: []AuditEvent{
				{Username: "maya", Kind: "login", Detail: "signed in with ed25519", Actor: "maya", At: now.Add(-5 * time.Minute)},
				{Username: "oliver", Kind: "key_added", Detail: "added key laptop", Actor: "oliver", At: now.Add(-30 * time.Minute)},
			},
		},
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, cmd := press(t, m, ":", "a", "u", "d", "i", "t", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalAudit || !m.auditLoaded || backend.auditCalls != 1 {
		t.Fatalf("modal=%v loaded=%v calls=%d", m.modal, m.auditLoaded, backend.auditCalls)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{
		"Owner audit", "read-only", "3 / 60 global sends today", "57 remaining",
		"Active sessions (2)", "oliver", "203.0.113.1:2200", "current", "maya", "idle 2m", "away: lunch",
		"Suspicious auth (1)", "198.51.100.7", "unknown key", "blocked",
		"Recent account events (2)", "login", "signed in with ed25519", "key_added", "added key laptop",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("audit modal missing %q:\n%s", want, view)
		}
	}

	m, cmd = press(t, m, "r")
	m = settleCmd(t, m, cmd)
	if backend.auditCalls != 2 {
		t.Fatalf("refresh calls = %d, want 2", backend.auditCalls)
	}
	m, _ = press(t, m, "esc")
	if m.modal != modalNone {
		t.Fatalf("esc modal = %v, want none", m.modal)
	}

	// Non-owners are refused before any backend call.
	nonBackend := &fakeInboxBackend{threads: liveThreads()}
	nonOwner := newLiveInbox(t, nonBackend, liveAccount(false))
	nonOwner, _ = press(t, nonOwner, ":", "a", "u", "d", "i", "t", "enter")
	if nonOwner.modal != modalCommand || !strings.Contains(nonOwner.cmdError, "owner only") {
		t.Fatalf("non-owner modal=%v err=%q", nonOwner.modal, nonOwner.cmdError)
	}
	if nonBackend.auditCalls != 0 {
		t.Fatalf("non-owner audit calls = %d, want 0", nonBackend.auditCalls)
	}

	// Load failures surface inside the modal.
	errBackend := &fakeInboxBackend{threads: liveThreads(), auditErr: errors.New("boom")}
	em := newLiveInbox(t, errBackend, liveAccount(true))
	em, cmd = press(t, em, ":", "a", "u", "d", "i", "t", "enter")
	em = settleCmd(t, em, cmd)
	if view := ansi.Strip(em.View().Content); !strings.Contains(view, "couldn't load the audit console") {
		t.Fatalf("audit error view missing message:\n%s", view)
	}

	// The UI lab has a local demo snapshot.
	lab := newTestLab(120, 34)
	lab, _ = press(t, lab, ":", "a", "u", "d", "i", "t", "enter")
	if lab.modal != modalAudit || !strings.Contains(ansi.Strip(lab.View().Content), "Owner audit") {
		t.Fatalf("lab audit modal=%v", lab.modal)
	}
}
