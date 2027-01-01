package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestComposeRecipientAutocomplete(t *testing.T) {
	m := newTestLab(120, 40)
	m, _ = press(t, m, "c")
	m = typeText(t, m, "ma")
	if len(m.compose.suggestions) == 0 {
		t.Fatal("expected contact suggestions for ma")
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "maya@chen.dev") {
		t.Fatalf("compose view missing suggestion:\n%s", view)
	}
	m, _ = press(t, m, "tab")
	if got := m.compose.to.Value(); got != "maya@chen.dev" {
		t.Fatalf("tab autocomplete To = %q", got)
	}
	if len(m.compose.suggestions) != 0 {
		t.Fatalf("suggestions should clear after insert: %+v", m.compose.suggestions)
	}
	// The completed address no longer matches; tab advances to Cc.
	m, _ = press(t, m, "tab")
	if m.compose.focus != composeFocusCC {
		t.Fatalf("focus = %d, want Cc", m.compose.focus)
	}

	// Multiple matches can be cycled before insertion.
	m.compose.to.SetValue("")
	m.compose.focus = composeFocusTo
	m.compose.to.Focus()
	m = typeText(t, m, "a")
	if len(m.compose.suggestions) < 2 {
		t.Fatalf("expected multiple suggestions for a, got %+v", m.compose.suggestions)
	}
	first := m.compose.suggestions[0].Addr
	second := m.compose.suggestions[1].Addr
	if first == second {
		t.Fatalf("duplicate suggestions: %+v", m.compose.suggestions)
	}
	m, _ = press(t, m, "down")
	m, _ = press(t, m, "tab")
	if got := m.compose.to.Value(); got != second {
		t.Fatalf("cycled autocomplete To = %q, want %q", got, second)
	}

	// Insertion preserves existing recipients and works in Cc/Bcc.
	m.compose.to.SetValue("maya@chen.dev, ar")
	m.refreshComposeSuggestions()
	m, _ = press(t, m, "tab")
	if got := m.compose.to.Value(); got != "maya@chen.dev, arjun@patel.codes" {
		t.Fatalf("multi-recipient autocomplete = %q", got)
	}
	m.compose.focus = composeFocusBCC
	m.compose.bcc.SetValue("ar")
	m.refreshComposeSuggestions()
	m, _ = press(t, m, "tab")
	if got := m.compose.bcc.Value(); got != "arjun@patel.codes" {
		t.Fatalf("Bcc autocomplete = %q", got)
	}
}

func TestChatInputHistory(t *testing.T) {
	m, _ := newChatTestModel(t)
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)
	m.chat.input.SetValue("first message")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	m.chat.input.SetValue("second message")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)

	m, _ = press(t, m, "up")
	if got := m.chat.input.Value(); got != "second message" {
		t.Fatalf("up 1 = %q", got)
	}
	m, _ = press(t, m, "up")
	if got := m.chat.input.Value(); got != "first message" {
		t.Fatalf("up 2 = %q", got)
	}
	m, _ = press(t, m, "down")
	if got := m.chat.input.Value(); got != "second message" {
		t.Fatalf("down 1 = %q", got)
	}
	m, _ = press(t, m, "down")
	if got := m.chat.input.Value(); got != "" {
		t.Fatalf("down past end = %q, want empty", got)
	}
}

func TestCommandPaletteHistory(t *testing.T) {
	m := newTestLab(120, 34)
	m, _ = press(t, m, ":", "k", "e", "y", "s", "enter")
	m, _ = press(t, m, "esc")
	if m.modal != modalNone {
		t.Fatalf("modal = %v after esc", m.modal)
	}
	m, _ = press(t, m, ":")
	if got := m.cmdInput.Value(); got != "" {
		t.Fatalf("command input should start empty, got %q", got)
	}
	m, _ = press(t, m, "up")
	if got := m.cmdInput.Value(); got != "keys" {
		t.Fatalf("up history = %q, want keys", got)
	}
	m, _ = press(t, m, "down")
	if got := m.cmdInput.Value(); got != "" {
		t.Fatalf("down past history = %q, want empty", got)
	}
}

func TestSearchHistory(t *testing.T) {
	m := newTestLab(120, 34)
	m, _ = press(t, m, "/")
	m = typeText(t, m, "maya")
	m, _ = press(t, m, "enter")
	m, _ = press(t, m, "esc")
	m, _ = press(t, m, "/")
	m, _ = press(t, m, "up")
	if got := m.searchInput.Value(); got != "maya" || m.query != "maya" {
		t.Fatalf("search up history input=%q query=%q", got, m.query)
	}
	m, _ = press(t, m, "down")
	if got := m.searchInput.Value(); got != "" || m.query != "" {
		t.Fatalf("search down past history input=%q query=%q", got, m.query)
	}
}
