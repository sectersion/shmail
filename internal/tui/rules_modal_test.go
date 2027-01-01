package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestRulesModalAddRemove(t *testing.T) {
	backend := &fakeInboxBackend{
		threads:    liveThreads(),
		rulesAllow: []string{"maya@chen.dev"},
		rulesBlock: []string{"spam@evil.example"},
	}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, cmd := press(t, m, ":", "r", "u", "l", "e", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalRules {
		t.Fatalf("rules modal = %v", m.modal)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "› maya@chen.dev") || !strings.Contains(view, "spam@evil.example") {
		t.Fatalf("rules view missing selected entry:\n%s", view)
	}

	// Remove the selected allowlist entry with d.
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(backend.allowCalls) != 1 || backend.allowCalls[0] != "maya@chen.dev:false" {
		t.Fatalf("allow calls = %v", backend.allowCalls)
	}
	if m.modal != modalRules {
		t.Fatalf("modal after remove = %v, want rules", m.modal)
	}
	view = ansi.Strip(m.View().Content)
	if len(m.rulesAllowed) != 0 || strings.Contains(view, "› maya@chen.dev") {
		t.Fatalf("removed entry still shown: allow=%v\n%s", m.rulesAllowed, view)
	}

	// b opens the blocklist prompt; an empty submit shows a validation error.
	m, _ = press(t, m, "b")
	if !m.rulesAdding || !m.rulesAddBlock {
		t.Fatalf("add prompt state = adding:%v block:%v", m.rulesAdding, m.rulesAddBlock)
	}
	m, _ = press(t, m, "enter")
	if m.rulesAddErr == "" || !m.rulesAdding {
		t.Fatalf("empty submit err=%q adding=%v", m.rulesAddErr, m.rulesAdding)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "enter an email address or @domain") {
		t.Fatalf("validation error missing:\n%s", view)
	}

	// Esc cancels the prompt without touching the backend.
	m, _ = press(t, m, "esc")
	if m.rulesAdding || m.modal != modalRules {
		t.Fatalf("after esc adding=%v modal=%v", m.rulesAdding, m.modal)
	}
	if len(backend.blockCalls) != 0 {
		t.Fatalf("block calls after cancel = %v", backend.blockCalls)
	}

	// Add a blocklist entry.
	m, _ = press(t, m, "b")
	m = typeText(t, m, "evil@example.com")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.blockCalls) != 1 || backend.blockCalls[0] != "evil@example.com:true" {
		t.Fatalf("block calls = %v", backend.blockCalls)
	}
	view = ansi.Strip(m.View().Content)
	if !strings.Contains(view, "evil@example.com") || !strings.Contains(view, "spam@evil.example") {
		t.Fatalf("blocklist not refreshed:\n%s", view)
	}

	// Add an allowlist entry; the refreshed list shows it and selection is valid.
	m, _ = press(t, m, "a")
	m = typeText(t, m, "@trusted.example")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.allowCalls) != 2 || backend.allowCalls[1] != "@trusted.example:true" {
		t.Fatalf("allow calls = %v", backend.allowCalls)
	}
	view = ansi.Strip(m.View().Content)
	if !strings.Contains(view, "@trusted.example") || !strings.Contains(view, "evil@example.com") {
		t.Fatalf("rules lists missing entries:\n%s", view)
	}

	// Move down to the evil@example.com blocklist row and remove it.
	m, _ = press(t, m, "j", "j")
	if m.rulesSel != 2 {
		t.Fatalf("rules selection = %d, want 2", m.rulesSel)
	}
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(backend.blockCalls) != 2 || backend.blockCalls[1] != "evil@example.com:false" {
		t.Fatalf("block calls = %v", backend.blockCalls)
	}
	view = ansi.Strip(m.View().Content)
	if len(m.rulesBlocked) != 1 || m.rulesBlocked[0] != "spam@evil.example" || !strings.Contains(view, "› spam@evil.example") {
		t.Fatalf("removed block entry wrong: block=%v\n%s", m.rulesBlocked, view)
	}
}
