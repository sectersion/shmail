package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestDraftHistoryRestoreAndDelete(t *testing.T) {
	now := time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		drafts: []DraftInfo{{
			ID: "d1", Mode: "new", To: "maya@chen.dev", Subject: "Current", Body: "current body", Updated: now,
		}},
		draftRevisions: []DraftRevisionInfo{
			{ID: "r1", DraftID: "d1", Mode: "new", To: "maya@chen.dev", Subject: "Older", Body: "older body", SavedAt: now.Add(-time.Hour)},
			{ID: "r2", DraftID: "d1", Mode: "new", To: "maya@chen.dev", Subject: "Oldest", Body: "oldest body", SavedAt: now.Add(-2 * time.Hour)},
		},
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, cmd := press(t, m, ":", "d", "r", "a", "f", "t", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalDrafts || len(m.drafts) != 1 {
		t.Fatalf("drafts modal=%v drafts=%+v", m.modal, m.drafts)
	}
	m, cmd = press(t, m, "h")
	m = settleCmd(t, m, cmd)
	if m.modal != modalDraftHistory || !m.draftHistoryLoaded || len(m.draftHistory) != 2 {
		t.Fatalf("history modal=%v loaded=%v revisions=%+v err=%q", m.modal, m.draftHistoryLoaded, m.draftHistory, m.draftHistoryErr)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Draft history", "Older", "older body", "Oldest", "oldest body"} {
		if !strings.Contains(view, want) {
			t.Fatalf("draft history view missing %q:\n%s", want, view)
		}
	}

	m, _ = press(t, m, "down")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.restoreCalls) != 1 || backend.restoreCalls[0] != "d1:r2" {
		t.Fatalf("restore calls = %v", backend.restoreCalls)
	}
	if m.modal != modalCompose || m.compose.draftID != "d1" || m.compose.subject.Value() != "Oldest" || m.compose.body.Value() != "oldest body" {
		t.Fatalf("restored compose modal=%v draft=%q subject=%q body=%q", m.modal, m.compose.draftID, m.compose.subject.Value(), m.compose.body.Value())
	}
	if !strings.Contains(m.toast, "Draft restored") {
		t.Fatalf("restore toast = %q", m.toast)
	}
	m, cmd = press(t, m, "esc")
	m = settleCmd(t, m, cmd)

	m, cmd = press(t, m, ":", "d", "r", "a", "f", "t", "s", "enter")
	m = settleCmd(t, m, cmd)
	m, cmd = press(t, m, "h")
	m = settleCmd(t, m, cmd)
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(backend.draftRevDeleteCalls) != 1 || backend.draftRevDeleteCalls[0] != "d1:r1" {
		t.Fatalf("revision delete calls = %v", backend.draftRevDeleteCalls)
	}
	if len(m.draftHistory) != 1 || m.draftHistory[0].ID != "r2" || !strings.Contains(m.toast, "Draft version deleted") {
		t.Fatalf("history after delete = %+v toast=%q", m.draftHistory, m.toast)
	}
	if view := ansi.Strip(m.View().Content); strings.Contains(view, "Older") {
		t.Fatalf("deleted revision still visible:\n%s", view)
	}
	m, _ = press(t, m, "esc")
	if m.modal != modalDrafts {
		t.Fatalf("esc from history modal = %v, want drafts", m.modal)
	}
}

func TestDraftHistoryLoadError(t *testing.T) {
	backend := &fakeInboxBackend{
		threads:         liveThreads(),
		drafts:          []DraftInfo{{ID: "d1", Mode: "new", Subject: "Current", Updated: time.Now()}},
		draftHistoryErr: errors.New("boom"),
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, cmd := press(t, m, ":", "d", "r", "a", "f", "t", "s", "enter")
	m = settleCmd(t, m, cmd)
	m, cmd = press(t, m, "h")
	m = settleCmd(t, m, cmd)
	if !strings.Contains(ansi.Strip(m.View().Content), "couldn't load draft history") {
		t.Fatalf("history error view missing:\n%s", ansi.Strip(m.View().Content))
	}
}
