package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestSessionsModalListsAndRevokes(t *testing.T) {
	now := time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		sessions: []SessionInfo{
			{ID: "s2", Remote: "203.0.113.2:2200", Fingerprint: "SHA256:phone", Idle: true, IdleFor: 3 * time.Minute, Away: "lunch", Channel: "#general", ConnectedAt: now.Add(-time.Hour), LastActive: now.Add(-3 * time.Minute)},
			{ID: "s1", Remote: "203.0.113.1:2200", Fingerprint: "SHA256:owner", ConnectedAt: now, LastActive: now, Current: true},
		},
		keys: []SSHKeyInfo{{
			Label: "laptop", Type: "ed25519", Fingerprint: "SHA256:owner",
			Added: now.Add(-24 * time.Hour), LastUsed: now, Current: true,
		}},
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("sessions")
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalSessions || !m.sessionsLoaded || len(m.sessions) != 2 {
		t.Fatalf("sessions modal=%v loaded=%v sessions=%+v err=%q", m.modal, m.sessionsLoaded, m.sessions, m.sessionsErr)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Sessions & keys", "current · active now", "203.0.113.1:2200", "203.0.113.2:2200", "idle 3m", "away: lunch", "#general", "laptop", "last used"} {
		if !strings.Contains(view, want) {
			t.Fatalf("sessions view missing %q:\n%s", want, view)
		}
	}

	// Current session cannot be disconnected from inside itself.
	m, cmd = press(t, m, "x")
	m = settleCmd(t, m, cmd)
	if len(backend.revokeSessionCalls) != 0 || !m.toastErr || !strings.Contains(m.toast, "current session") {
		t.Fatalf("current revoke calls=%v toast=%q err=%v", backend.revokeSessionCalls, m.toast, m.toastErr)
	}

	m, _ = press(t, m, "down")
	m, cmd = press(t, m, "x")
	m = settleCmd(t, m, cmd)
	if len(backend.revokeSessionCalls) != 1 || backend.revokeSessionCalls[0] != "s2" {
		t.Fatalf("revoke calls = %v", backend.revokeSessionCalls)
	}
	if !strings.Contains(m.toast, "Session disconnected") || len(m.sessions) != 1 || !m.sessions[0].Current {
		t.Fatalf("after revoke toast=%q sessions=%+v", m.toast, m.sessions)
	}
	if view := ansi.Strip(m.View().Content); strings.Contains(view, "203.0.113.2:2200") {
		t.Fatalf("revoked session still visible:\n%s", view)
	}
	before := backend.sessionsCalls
	m, cmd = press(t, m, "r")
	m = settleCmd(t, m, cmd)
	if backend.sessionsCalls != before+1 || len(m.sessions) != 1 {
		t.Fatalf("refresh calls=%d before=%d sessions=%+v", backend.sessionsCalls, before, m.sessions)
	}
	m, _ = press(t, m, "esc")
	if m.modal != modalNone {
		t.Fatalf("esc modal = %v", m.modal)
	}
}

func TestSessionsModalLoadError(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads(), sessionsErr: errors.New("boom")}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("sessions")
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !strings.Contains(ansi.Strip(m.View().Content), "couldn't load sessions") {
		t.Fatalf("load error view missing:\n%s", ansi.Strip(m.View().Content))
	}
}
