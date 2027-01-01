package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestChatCodeSpansAndTimestamps(t *testing.T) {
	m, fake := newChatTestModel(t)
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)

	// Default chat hides timestamps.
	if m.chat.showTimestamps {
		t.Fatalf("timestamps should default off")
	}
	at := time.Now()
	fake.state.Messages = []ChatMessage{
		{ID: 1, Username: "maya", Kind: "msg", Body: "run `go test ./...` now", CreatedAt: at},
		{ID: 2, Username: "oliver", Kind: "me", Body: "waves `@maya`", CreatedAt: at},
	}
	m.chat.state = fake.state
	m.refreshChatViewport()

	view := ansi.Strip(m.chatMessagesView(80))
	if !strings.Contains(view, "run go test ./... now") || !strings.Contains(view, "* oliver waves @maya") {
		t.Fatalf("code spans not rendered:\n%s", view)
	}
	if strings.Contains(view, "`") {
		t.Fatalf("backticks leaked into rendered view:\n%s", view)
	}

	// Mentions inside code spans stay code, not mention highlights.
	st := m.styles
	raw := m.chatBodyView("`@maya`")
	if raw == st.Mention.Render("@maya") || !strings.Contains(raw, "\x1b[") {
		t.Fatalf("code span should use code style, got %q", raw)
	}
	if got := ansi.Strip(m.chatBodyView("hi `there")); got != "hi `there" {
		t.Fatalf("unmatched backtick = %q", got)
	}
	if got := m.chatBodyView("`https://example.com`"); strings.Contains(got, "]8;;") {
		t.Fatalf("code span should not emit OSC 8 link: %q", got)
	}

	// ctrl+t toggles timestamps; the prefix uses the configured timezone.
	m, _ = press(t, m, "ctrl+t")
	if !m.chat.showTimestamps {
		t.Fatalf("ctrl+t did not enable timestamps")
	}
	wantPrefix := at.In(m.location()).Format("15:04") + " "
	if got := m.chatTimestampPrefix(at); got != wantPrefix {
		t.Fatalf("timestamp prefix = %q, want %q", got, wantPrefix)
	}
	view = ansi.Strip(m.chatMessagesView(80))
	if !strings.Contains(view, wantPrefix+"<+maya>") || !strings.Contains(view, wantPrefix+"* oliver") {
		t.Fatalf("timestamped view missing prefix %q:\n%s", wantPrefix, view)
	}

	// /timestamps on/off and /time toggle work from the input.
	m.chat.input.SetValue("/timestamps off")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.chat.showTimestamps {
		t.Fatalf("/timestamps off did not disable timestamps")
	}
	m.chat.input.SetValue("/time on")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !m.chat.showTimestamps {
		t.Fatalf("/time on did not enable timestamps")
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "ctrl+t time") {
		t.Fatalf("chat footer missing ctrl+t hint:\n%s", view)
	}
}
