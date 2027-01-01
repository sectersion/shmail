package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestOSC8HyperlinksSanitizedAndFallback(t *testing.T) {
	st := NewStyles(true)
	base, link, match := st.PreviewBody, st.PreviewLink, st.SearchMatch

	withLinks := renderLinkedParagraphWithOptions("visit https://example.com/a?b=1 and www.example.org/x.", 120, base, link, match, nil, true)
	plain := ansi.Strip(withLinks)
	for _, want := range []string{"https://example.com/a?b=1", "www.example.org/x."} {
		if !strings.Contains(plain, want) {
			t.Fatalf("linked paragraph missing %q: %q", want, plain)
		}
	}
	if !strings.Contains(withLinks, "]8;;https://example.com/a?b=1") {
		t.Fatalf("missing OSC 8 target for https link: %q", withLinks)
	}
	if !strings.Contains(withLinks, "]8;;https://www.example.org/x") {
		t.Fatalf("missing OSC 8 target for www link: %q", withLinks)
	}
	if strings.Contains(withLinks, "]8;;https://www.example.org/x.") {
		t.Fatalf("trailing punctuation leaked into hyperlink target: %q", withLinks)
	}

	fallback := renderLinkedParagraphWithOptions("visit https://example.com/a?b=1", 120, base, link, match, nil, false)
	if strings.Contains(fallback, "]8;;") {
		t.Fatalf("fallback should not emit OSC 8: %q", fallback)
	}
	if !strings.Contains(fallback, link.Render("https://example.com/a?b=1")) {
		t.Fatalf("fallback missing underlined link style: %q", fallback)
	}

	// Control characters and escape sequences in a URL must not escape the
	// OSC 8 target or leak into the rendered text.
	bad := renderLinkedParagraphWithOptions("x https://example.com/ok\x1b]0;pwn\x07 y", 120, base, link, match, nil, true)
	if strings.Contains(bad, "pwn") || strings.Contains(bad, "\x1b]0;") {
		t.Fatalf("malicious URL leaked into output: %q", bad)
	}
	if !strings.Contains(bad, "]8;;https://example.com/ok") {
		t.Fatalf("sanitized URL target missing: %q", bad)
	}

	m := newTestLab(120, 34)
	m.hyperlinks = true
	if body := m.chatBodyView("see https://example.com/chat now"); !strings.Contains(body, "]8;;https://example.com/chat") {
		t.Fatalf("chat body missing OSC 8 link: %q", body)
	}
	if body := m.chatBodyView("hi @oliver see https://example.com/chat"); !strings.Contains(body, "]8;;https://example.com/chat") || !strings.Contains(body, st.Mention.Render("@oliver")) {
		t.Fatalf("chat mention/link body = %q", body)
	}

	live := newLiveInbox(t, &fakeInboxBackend{threads: liveThreads()}, liveAccount(true))
	if !live.hyperlinks {
		t.Fatal("live inbox should enable OSC 8 hyperlinks")
	}
	preview := live.previewContent(Thread{
		ID: "1", FromName: "Maya", FromEmail: "maya@chen.dev", Subject: "links",
		Messages: []Message{{FromName: "Maya", FromEmail: "maya@chen.dev", To: "oliver@shmail.test", Date: "now", Body: "open https://example.com/live"}},
	}, 100)
	if !strings.Contains(preview, "]8;;https://example.com/live") {
		t.Fatalf("live preview missing OSC 8 link: %q", preview)
	}
}
