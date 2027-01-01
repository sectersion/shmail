package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func TestSavedSearchesPersistHistoryApplyAndDelete(t *testing.T) {
	backend := &fakeInboxBackend{
		threads:       liveThreads(),
		searchHistory: []string{"needle", "from:maya"},
		savedSearches: []SavedSearchInfo{
			{Name: "Unread", Query: "is:unread"},
			{Name: "Maya", Query: "from:maya"},
		},
	}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, cmd := press(t, m, "/")
	m = settleCmd(t, m, cmd)
	if len(m.searchHistory) != 2 || m.searchHistory[0] != "from:maya" || m.searchHistory[1] != "needle" {
		t.Fatalf("loaded search history = %v, want oldest-to-newest", m.searchHistory)
	}
	m, _ = press(t, m, "esc")

	m, cmd = press(t, m, "/")
	m = settleCmd(t, m, cmd)
	m.searchInput.SetValue("needle")
	m.query = "needle"
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsString(backend.recordedSearches, "needle") {
		t.Fatalf("recorded searches = %v", backend.recordedSearches)
	}

	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("saved")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalSavedSearches || !m.savedLoaded {
		t.Fatalf("modal=%v loaded=%v err=%q", m.modal, m.savedLoaded, m.savedErr)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Saved searches", "Unread", "is:unread", "Maya", "from:maya", "Recent", "needle"} {
		if !strings.Contains(view, want) {
			t.Fatalf("saved modal missing %q:\n%s", want, view)
		}
	}

	m, _ = press(t, m, "down")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalNone || m.query != "from:maya" || backend.lastQuery != "from:maya" {
		t.Fatalf("applied saved search modal=%v query=%q backend=%q", m.modal, m.query, backend.lastQuery)
	}

	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("saved")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(backend.savedDeleteCalls) != 1 || backend.savedDeleteCalls[0] != "Unread" {
		t.Fatalf("saved delete calls = %v", backend.savedDeleteCalls)
	}
	if len(m.savedSearches) != 1 || m.savedSearches[0].Name != "Maya" {
		t.Fatalf("saved after delete = %+v", m.savedSearches)
	}
	if !strings.Contains(m.toast, "Saved search deleted") {
		t.Fatalf("delete toast = %q", m.toast)
	}

	m.modal = modalNone
	m.query = "from:maya is:unread"
	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("save-search my query")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.savedCalls) != 1 || backend.savedCalls[0].Name != "my query" || backend.savedCalls[0].Query != "from:maya is:unread" {
		t.Fatalf("saved calls = %+v", backend.savedCalls)
	}
	if !strings.Contains(m.toast, "Saved search: my query") {
		t.Fatalf("save toast = %q", m.toast)
	}
	if len(m.savedSearches) != 2 {
		t.Fatalf("saved after save = %+v", m.savedSearches)
	}

	m.query = ""
	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("save-search unnamed")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalCommand || !strings.Contains(m.cmdError, "search for something first") {
		t.Fatalf("empty query save modal=%v err=%q", m.modal, m.cmdError)
	}
}

func TestSavedSearchesModalLoadErrorAndRecentDeleteNoop(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads(), savedErr: errors.New("boom")}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("saved")
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !strings.Contains(ansi.Strip(m.View().Content), "couldn't load saved searches") {
		t.Fatalf("load error view missing:\n%s", ansi.Strip(m.View().Content))
	}

	backend.savedErr = nil
	backend.searchHistory = []string{"needle"}
	backend.savedSearches = nil
	m, _ = press(t, m, "esc")
	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("saved")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if !strings.Contains(m.toast, "can't be deleted") {
		t.Fatalf("recent delete toast = %q", m.toast)
	}
}
