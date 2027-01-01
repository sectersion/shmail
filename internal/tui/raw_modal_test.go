package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestRawModalWrapPrettyAndScroll(t *testing.T) {
	threads := liveThreads()
	longSubject := "A long subject line with a final marker token-endmarker"
	threads[0].Subject = longSubject
	bodyLines := make([]string, 0, 30)
	for i := 1; i <= 30; i++ {
		bodyLines = append(bodyLines, fmt.Sprintf("line-%02d content", i))
	}
	threads[0].Messages[0].Body = "A long body sentence with a marker token-body-endmarker and more words.\n" + strings.Join(bodyLines, "\n")
	backend := &fakeInboxBackend{threads: threads}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, _ = press(t, m, ":", "r", "a", "w", "enter")
	if m.modal != modalRaw || m.rawPretty {
		t.Fatalf("raw modal=%v pretty=%v", m.modal, m.rawPretty)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Raw message") || !strings.Contains(view, "· raw") || !strings.Contains(view, "↑/↓ scroll · p pretty/raw · esc close") {
		t.Fatalf("raw modal chrome missing:\n%s", view)
	}
	// Raw lines wrap instead of being truncated.
	wrapped := strings.Join(m.rawDisplayLines(40, false), " ")
	if !strings.Contains(wrapped, "token-body-endmarker") || strings.Contains(wrapped, "…") {
		t.Fatalf("raw lines were truncated:\n%s", wrapped)
	}

	// Pretty mode styles headers and wraps long values without losing text.
	m, _ = press(t, m, "p")
	if !m.rawPretty {
		t.Fatal("p should toggle pretty mode")
	}
	view = ansi.Strip(m.View().Content)
	if !strings.Contains(view, "· pretty headers") || !strings.Contains(view, "Subject:") || !strings.Contains(view, "token-endmarker") {
		t.Fatalf("pretty header view missing:\n%s", view)
	}
	prettyLines := strings.Join(m.rawDisplayLines(50, true), " ")
	if !strings.Contains(prettyLines, "From:") || !strings.Contains(prettyLines, "Subject:") || !strings.Contains(prettyLines, "token-endmarker") {
		t.Fatalf("pretty display lines missing headers:\n%s", prettyLines)
	}

	// Scrolling reaches later lines and clamps at both ends.
	m, _ = press(t, m, "p")
	if m.rawPretty || m.rawScroll != 0 {
		t.Fatalf("toggle back pretty=%v scroll=%d", m.rawPretty, m.rawScroll)
	}
	if strings.Contains(ansi.Strip(m.View().Content), "line-30 content") {
		t.Fatal("line-30 should start below the viewport")
	}
	m, _ = press(t, m, "G")
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "line-30 content") {
		t.Fatalf("G did not scroll to the bottom:\n%s", view)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), " of ") {
		t.Fatalf("scroll range indicator missing:\n%s", ansi.Strip(m.View().Content))
	}
	m, _ = press(t, m, "g")
	if m.rawScroll != 0 {
		t.Fatalf("g scroll = %d, want 0", m.rawScroll)
	}
	m, _ = press(t, m, "pgdown")
	if m.rawScroll == 0 {
		t.Fatal("pgdown should scroll")
	}
	m, _ = press(t, m, "up")
	m, _ = press(t, m, "down", "down", "G", "down")
	_, maxLines, lines := m.rawViewport()
	if want := len(lines) - maxLines; m.rawScroll != want {
		t.Fatalf("scroll clamped = %d, want %d", m.rawScroll, want)
	}
	m, _ = press(t, m, "p")
	if m.rawScroll != 0 {
		t.Fatalf("pretty toggle should reset scroll, got %d", m.rawScroll)
	}

	// Closing resets the modal state.
	m, _ = press(t, m, "esc")
	if m.modal != modalNone || m.rawPretty || m.rawScroll != 0 {
		t.Fatalf("after esc modal=%v pretty=%v scroll=%d", m.modal, m.rawPretty, m.rawScroll)
	}
}
