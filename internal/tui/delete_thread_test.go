package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestDeleteThreadFromInbox(t *testing.T) {
	m := newTestLab(120, 34)
	total := len(m.threads)
	id := m.threads[0].ID

	m, cmd := press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(m.threads) != total {
		t.Fatalf("first d should keep thread: %d threads", len(m.threads))
	}
	if !strings.Contains(m.toast, "Press d again") {
		t.Fatalf("delete confirmation toast = %q", m.toast)
	}

	// Any other key cancels the pending confirmation.
	m, _ = press(t, m, "j")
	m, _ = press(t, m, "k")
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(m.threads) != total {
		t.Fatalf("cancelled confirmation should not delete: %d threads", len(m.threads))
	}

	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(m.threads) != total-1 {
		t.Fatalf("second d should delete: %d threads, want %d", len(m.threads), total-1)
	}
	if m.toastErr || !strings.Contains(m.toast, "Deleted conversation") {
		t.Fatalf("delete toast = %q err=%v", m.toast, m.toastErr)
	}
	for _, th := range m.threads {
		if th.ID == id {
			t.Fatalf("deleted thread %s still present", id)
		}
	}
}

func TestDeleteThreadFromPreviewLive(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))
	total := len(m.threads)
	id := m.threads[0].ID

	m, _ = press(t, m, "enter")
	if m.focus != focusPreview {
		t.Fatalf("focus after enter = %v, want preview", m.focus)
	}
	m, cmd := press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(backend.threadDeleteCalls) != 0 {
		t.Fatalf("first d should not delete: %v", backend.threadDeleteCalls)
	}
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(backend.threadDeleteCalls) != 1 || backend.threadDeleteCalls[0] != id {
		t.Fatalf("delete calls = %v, want [%s]", backend.threadDeleteCalls, id)
	}
	if len(m.threads) != total-1 {
		t.Fatalf("threads after delete = %d, want %d", len(m.threads), total-1)
	}
	if m.focus != focusList {
		t.Fatalf("focus after delete = %v, want list", m.focus)
	}
	if m.toastErr || !strings.Contains(m.toast, "Deleted conversation") {
		t.Fatalf("delete toast = %q err=%v", m.toast, m.toastErr)
	}
}

func TestDeleteThreadErrorKeepsConversation(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads(), threadDeleteErr: errors.New("boom")}
	m := newLiveInbox(t, backend, liveAccount(true))
	total := len(m.threads)

	m, cmd := press(t, m, "d", "d")
	m = settleCmd(t, m, cmd)
	if !m.toastErr || !strings.Contains(m.toast, "boom") {
		t.Fatalf("delete error toast = %q err=%v", m.toast, m.toastErr)
	}
	if len(m.threads) != total {
		t.Fatalf("failed delete changed threads: %d, want %d", len(m.threads), total)
	}
}

func TestHelpAndCommandPaletteStayCompact(t *testing.T) {
	m := newTestLab(60, 20)
	m, _ = press(t, m, "?")
	help := m.helpModalView()
	helpLines := strings.Split(help, "\n")
	if len(helpLines) > 16 {
		t.Fatalf("help modal is %d lines at 60x20, want <= 16", len(helpLines))
	}
	plain := ansi.Strip(help)
	for _, want := range []string{"delete", "compose", "search", "help"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("help modal missing %q:\n%s", want, plain)
		}
	}
	for _, line := range helpLines {
		if w := ansi.StringWidth(line); w > m.width {
			t.Fatalf("help line width %d > %d: %q", w, m.width, ansi.Strip(line))
		}
	}

	m2 := newTestLab(60, 20)
	m2, _ = press(t, m2, ":")
	view := m2.commandModalView()
	if lines := strings.Split(view, "\n"); len(lines) > 13 {
		t.Fatalf("empty command palette is %d lines at 60x20, want <= 13", len(lines))
	}
	plain = ansi.Strip(view)
	for _, want := range []string{"compose", "refresh", "keys", "irc", "drafts", "settings", "help"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("primary palette missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "recovery") {
		t.Fatalf("secondary command shown before typing:\n%s", plain)
	}

	m2 = typeText(t, m2, "inv")
	if filtered := ansi.Strip(m2.commandModalView()); !strings.Contains(filtered, "invite") {
		t.Fatalf("typing inv should reveal invite:\n%s", filtered)
	}

	m3 := newTestLab(60, 20)
	m3, _ = press(t, m3, ":")
	m3 = typeText(t, m3, "e")
	wide := m3.commandModalView()
	if lines := strings.Split(wide, "\n"); len(lines) > 14 {
		t.Fatalf("filtered command palette is %d lines at 60x20, want <= 14", len(lines))
	}
	plain = ansi.Strip(wide)
	if !strings.Contains(plain, "type to narrow") {
		t.Fatalf("long filtered list missing window hint:\n%s", plain)
	}
	for _, line := range strings.Split(wide, "\n") {
		if w := ansi.StringWidth(line); w > m3.width {
			t.Fatalf("command palette line width %d > %d: %q", w, m3.width, ansi.Strip(line))
		}
	}
}
