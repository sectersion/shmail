package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func newTestLab(w, h int) Model {
	m := NewLab()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return nm.(Model)
}

func press(t *testing.T, m Model, keys ...string) (Model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		nm, c := m.Update(Key(k))
		m = nm.(Model)
		cmd = c
	}
	return m, cmd
}

func typeText(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		nm, _ := m.Update(Key(string(r)))
		m = nm.(Model)
	}
	return m
}

func TestInboxNavigation(t *testing.T) {
	m := newTestLab(120, 34)
	if m.selectedThreadIdx() != 0 {
		t.Fatalf("initial selection = %d, want 0", m.selectedThreadIdx())
	}

	m, _ = press(t, m, "j")
	if m.selected != 1 {
		t.Fatalf("after j selected = %d, want 1", m.selected)
	}
	m, _ = press(t, m, "G")
	if m.selected != len(m.threads)-1 {
		t.Fatalf("after G selected = %d, want %d", m.selected, len(m.threads)-1)
	}
	m, _ = press(t, m, "g")
	if m.selected != 0 {
		t.Fatalf("after g selected = %d, want 0", m.selected)
	}

	unreadBefore := m.unreadCount()
	m, _ = press(t, m, "u")
	if m.threads[0].Unread {
		t.Fatal("u should mark selected thread read")
	}
	if m.unreadCount() != unreadBefore-1 {
		t.Fatalf("unread count = %d, want %d", m.unreadCount(), unreadBefore-1)
	}
	m, _ = press(t, m, "u")
	if !m.threads[0].Unread {
		t.Fatal("second u should mark selected thread unread")
	}

	m, _ = press(t, m, "enter")
	if m.focus != focusPreview {
		t.Fatalf("focus after enter = %v, want preview", m.focus)
	}
	if m.threads[0].Unread {
		t.Fatal("opening a thread should mark it read")
	}
	m, _ = press(t, m, "esc")
	if m.focus != focusList {
		t.Fatalf("focus after esc = %v, want list", m.focus)
	}
}

func TestSearch(t *testing.T) {
	m := newTestLab(120, 34)
	m, _ = press(t, m, "/")
	if !m.searching {
		t.Fatal("expected search mode")
	}
	m = typeText(t, m, "maya")
	if m.query != "maya" {
		t.Fatalf("query = %q, want maya", m.query)
	}
	idx := m.visibleIdx()
	if len(idx) != 1 || m.threads[idx[0]].FromEmail != "maya@chen.dev" {
		t.Fatalf("search maya matched %d threads: %v", len(idx), idx)
	}
	m, _ = press(t, m, "enter")
	if m.searching {
		t.Fatal("enter should leave search mode but keep query")
	}
	if len(m.visibleIdx()) != 1 {
		t.Fatal("query should stay applied after enter")
	}
	m, _ = press(t, m, "esc")
	if m.query != "" || len(m.visibleIdx()) != len(m.threads) {
		t.Fatalf("esc should clear query, query=%q visible=%d", m.query, len(m.visibleIdx()))
	}
}

func TestHelpAndCommandModals(t *testing.T) {
	m := newTestLab(120, 34)
	m, _ = press(t, m, "?")
	if m.modal != modalHelp {
		t.Fatalf("modal after ? = %v, want help", m.modal)
	}
	m, _ = press(t, m, "esc")
	if m.modal != modalNone {
		t.Fatal("esc should close help")
	}

	m, _ = press(t, m, ":")
	if m.modal != modalCommand {
		t.Fatal(": should open command palette")
	}
	m = typeText(t, m, "keys")
	m, _ = press(t, m, "enter")
	if m.modal != modalKeys {
		t.Fatalf(":keys modal = %v, want keys", m.modal)
	}
	m, _ = press(t, m, "esc")

	m, _ = press(t, m, ":")
	m = typeText(t, m, "inv")
	m, _ = press(t, m, "tab")
	if got := m.cmdInput.Value(); got != "invite" {
		t.Fatalf("tab completion = %q, want invite", got)
	}
	m, _ = press(t, m, "enter")
	if m.modal != modalInvite {
		t.Fatalf(":invite modal = %v, want invite", m.modal)
	}
	if !inviteRe.MatchString(m.inviteCode) {
		t.Fatalf("minted code %q does not match SH-XXXX-XXXX", m.inviteCode)
	}
	m, _ = press(t, m, "esc")

	m, _ = press(t, m, ":")
	m = typeText(t, m, "nope")
	m, _ = press(t, m, "enter")
	if m.modal != modalCommand {
		t.Fatal("unknown command should keep palette open")
	}
	if !strings.Contains(m.cmdError, "unknown command: nope") {
		t.Fatalf("cmdError = %q", m.cmdError)
	}
	m, _ = press(t, m, "esc")

	m, _ = press(t, m, ":")
	m = typeText(t, m, "refresh")
	m, _ = press(t, m, "enter")
	if m.modal != modalNone || !m.busy || m.busyWhat != "refresh" {
		t.Fatalf(":refresh modal=%v busy=%v what=%q", m.modal, m.busy, m.busyWhat)
	}
	nm, _ := m.Update(refreshDoneMsg{})
	m = nm.(Model)
	if m.busy || !strings.Contains(m.toast, "Inbox synced") {
		t.Fatalf("after refresh busy=%v toast=%q", m.busy, m.toast)
	}
}

func TestComposeNewValidationAndSend(t *testing.T) {
	m := newTestLab(120, 34)
	m, _ = press(t, m, "c")
	if m.modal != modalCompose || m.compose.mode != "new" {
		t.Fatalf("compose modal=%v mode=%q", m.modal, m.compose.mode)
	}
	// Empty send shows an error and does not start sending.
	m, _ = press(t, m, "ctrl+d")
	if m.compose.sending {
		t.Fatal("empty compose should not send")
	}
	if m.compose.err == "" {
		t.Fatal("expected validation error")
	}
	if m.compose.focus != 0 {
		t.Fatalf("focus = %d, want to field", m.compose.focus)
	}

	m = typeText(t, m, "not-an-email")
	m, _ = press(t, m, "ctrl+d")
	if !strings.Contains(m.compose.err, "email address") {
		t.Fatalf("err = %q, want email address error", m.compose.err)
	}

	m.compose.to.SetValue("")
	m = typeText(t, m, "friend@example.com")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "hello from ssh")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "first line\nsecond line")
	m, _ = press(t, m, "ctrl+d")
	if !m.compose.sending || !m.busy || m.busyWhat != "send" {
		t.Fatalf("sending=%v busy=%v what=%q err=%q", m.compose.sending, m.busy, m.busyWhat, m.compose.err)
	}

	before := len(m.threads)
	m = m.finishSend(sendDoneMsg{
		mode:    "new",
		to:      "friend@example.com",
		subject: "hello from ssh",
		body:    "first line\nsecond line",
	})
	if m.modal != modalNone || m.busy {
		t.Fatal("finishSend should close modal and clear busy")
	}
	if len(m.threads) != before+1 {
		t.Fatalf("threads = %d, want %d", len(m.threads), before+1)
	}
	th := m.threads[0]
	if !th.IsSent() || th.To != "friend@example.com" || th.Subject != "hello from ssh" {
		t.Fatalf("new thread = %+v", th)
	}
	if th.Messages[0].FromEmail != m.account.Email {
		t.Fatalf("FromEmail = %q, want %q", th.Messages[0].FromEmail, m.account.Email)
	}
	if m.selected != 0 || !strings.Contains(m.toast, "Sent to friend@example.com") {
		t.Fatalf("selected=%d toast=%q", m.selected, m.toast)
	}
}

func TestComposeReply(t *testing.T) {
	m := newTestLab(120, 34)
	m, _ = press(t, m, "r")
	if m.modal != modalCompose || m.compose.mode != "reply" {
		t.Fatalf("reply modal=%v mode=%q", m.modal, m.compose.mode)
	}
	if got := m.compose.to.Value(); got != "maya@chen.dev" {
		t.Fatalf("reply to = %q", got)
	}
	if got := m.compose.subject.Value(); got != "Re: ssh email demo — can I try it?" {
		t.Fatalf("reply subject = %q", got)
	}
	if body := m.compose.body.Value(); !strings.Contains(body, "> ") {
		t.Fatalf("reply body should quote the last message, got %q", body)
	}
	if m.compose.focus != 2 {
		t.Fatalf("reply focus = %d, want body", m.compose.focus)
	}

	msgsBefore := len(m.threads[0].Messages)
	body := m.compose.body.Value()
	m.compose.body.SetValue(body + "\nsounds good, see you then")
	m, _ = press(t, m, "ctrl+d")
	if !m.compose.sending {
		t.Fatalf("reply should be sending, err=%q", m.compose.err)
	}
	m = m.finishSend(sendDoneMsg{
		mode:     "reply",
		threadID: m.threads[0].ID,
		to:       "maya@chen.dev",
		subject:  "Re: ssh email demo — can I try it?",
		body:     m.compose.body.Value(),
	})
	if len(m.threads[0].Messages) != msgsBefore+1 {
		t.Fatalf("messages = %d, want %d", len(m.threads[0].Messages), msgsBefore+1)
	}
	last := m.threads[0].Messages[len(m.threads[0].Messages)-1]
	if last.FromEmail != m.account.Email || last.To != "maya@chen.dev" {
		t.Fatalf("reply message = %+v", last)
	}
	if !strings.Contains(last.Body, "sounds good") {
		t.Fatalf("reply body = %q", last.Body)
	}
}

func TestRegisterFlow(t *testing.T) {
	m := newTestLab(100, 30)
	_ = m.StartRegister()
	if m.screen != screenRegister || m.reg.step != regStepInvite {
		t.Fatal("StartRegister should open the invite step")
	}

	// Malformed, expired and used codes are rejected without leaving the step.
	for _, tc := range []struct {
		code string
		want string
	}{
		{"nope", "SH-XXXX-XXXX"},
		{"SH-EXPD-2345", "expired"},
		{"SH-USED-6789", "already been used"},
	} {
		m.reg.invite.SetValue("")
		m = typeText(t, m, tc.code)
		m, _ = press(t, m, "enter")
		if m.reg.step != regStepInvite || m.busy {
			t.Fatalf("code %q should be rejected, step=%d busy=%v", tc.code, m.reg.step, m.busy)
		}
		if !strings.Contains(m.reg.err, tc.want) {
			t.Fatalf("code %q err = %q, want %q", tc.code, m.reg.err, tc.want)
		}
	}

	m.reg.invite.SetValue("")
	m = typeText(t, m, "SH-7K2Q-9FMA")
	m, _ = press(t, m, "enter")
	if !m.busy || m.busyWhat != "invite" {
		t.Fatalf("valid invite should be checking, busy=%v what=%q err=%q", m.busy, m.busyWhat, m.reg.err)
	}
	m.finishRegisterCheck(registerCheckedMsg{kind: "invite"})
	if m.reg.step != regStepUsername || m.busy {
		t.Fatalf("after invite check step=%d busy=%v", m.reg.step, m.busy)
	}

	// Taken username.
	m = typeText(t, m, "oliver")
	m, _ = press(t, m, "enter")
	if !strings.Contains(m.reg.err, "taken") || m.busy {
		t.Fatalf("oliver should be taken, err=%q busy=%v", m.reg.err, m.busy)
	}
	// Bad format.
	m.reg.username.SetValue("")
	m = typeText(t, m, "a!")
	m, _ = press(t, m, "enter")
	if m.reg.err == "" || m.busy {
		t.Fatal("short/invalid username should be rejected")
	}

	m.reg.username.SetValue("")
	m = typeText(t, m, "oliver2")
	if text, kind := usernameStatus("oliver2"); kind != 1 || !strings.Contains(text, "available") {
		t.Fatalf("usernameStatus(oliver2) = %q kind=%d", text, kind)
	}
	m, _ = press(t, m, "enter")
	if !m.busy || m.busyWhat != "username" {
		t.Fatalf("username should be checking, busy=%v what=%q err=%q", m.busy, m.busyWhat, m.reg.err)
	}
	m.finishRegisterCheck(registerCheckedMsg{kind: "username", username: "oliver2"})
	if m.reg.step != regStepDone {
		t.Fatalf("step = %d, want done", m.reg.step)
	}
	if m.reg.account.Email != "oliver2@"+Domain {
		t.Fatalf("account = %+v", m.reg.account)
	}
	m, _ = press(t, m, "enter")
	if m.screen != screenInbox {
		t.Fatal("enter on done should open the inbox")
	}
	if m.account.Email != "oliver2@"+Domain {
		t.Fatalf("account after register = %+v", m.account)
	}
	if !strings.Contains(m.toast, "Welcome to shmail, oliver2") {
		t.Fatalf("toast = %q", m.toast)
	}
}

func TestRegisterBackAndRestart(t *testing.T) {
	m := newTestLab(100, 30)
	_ = m.StartRegister()
	m = typeText(t, m, "SH-7K2Q-9FMA")
	m, _ = press(t, m, "enter")
	m.finishRegisterCheck(registerCheckedMsg{kind: "invite"})

	m, _ = press(t, m, "esc")
	if m.reg.step != regStepInvite {
		t.Fatalf("esc on username step = %d, want invite", m.reg.step)
	}
	m = typeText(t, m, "X")
	m.reg.invite.SetValue("SH-7K2Q-9FMA")
	m, _ = press(t, m, "enter")
	m.finishRegisterCheck(registerCheckedMsg{kind: "invite"})
	m = typeText(t, m, "oliver2")
	m, _ = press(t, m, "enter")
	m.finishRegisterCheck(registerCheckedMsg{kind: "username", username: "oliver2"})

	m, _ = press(t, m, "r")
	if m.reg.step != regStepInvite || m.reg.invite.Value() != "" {
		t.Fatalf("r on done step should restart wizard, step=%d value=%q", m.reg.step, m.reg.invite.Value())
	}
}

func TestDisconnectedAnyKeyReconnects(t *testing.T) {
	m := newTestLab(100, 30)
	m, _ = press(t, m, "q")
	if m.modal != modalDisconnected {
		t.Fatalf("q modal = %v, want disconnected", m.modal)
	}
	m, _ = press(t, m, "x")
	if m.modal != modalNone {
		t.Fatalf("any key should reconnect, modal = %v", m.modal)
	}
}

func TestLayoutFitsAllStates(t *testing.T) {
	sizes := [][2]int{{140, 40}, {120, 34}, {100, 30}, {80, 24}, {68, 22}, {60, 20}}
	names := []string{
		"inbox", "preview", "help", "keys", "invite", "command", "compose",
		"reply", "search", "disconnected", "register", "register-user",
		"register-done", "toast",
	}
	for _, sz := range sizes {
		for _, name := range names {
			m := newTestLab(sz[0], sz[1])
			m = buildState(t, m, name)
			view := m.View().Content
			lines := strings.Split(view, "\n")
			if len(lines) > sz[1] {
				t.Errorf("%s at %dx%d: %d lines, want <= %d", name, sz[0], sz[1], len(lines), sz[1])
			}
			for i, line := range lines {
				if w := ansi.StringWidth(line); w > sz[0] {
					t.Errorf("%s at %dx%d: line %d width %d > %d: %q", name, sz[0], sz[1], i+1, w, sz[0], ansi.Strip(line))
				}
			}
		}
	}
}

func buildState(t *testing.T, m Model, name string) Model {
	t.Helper()
	switch name {
	case "inbox", "toast":
		return m
	case "preview":
		m, _ = press(t, m, "enter")
	case "help":
		m, _ = press(t, m, "?")
	case "keys":
		m, _ = press(t, m, ":", "k", "e", "y", "s", "enter")
	case "invite":
		m, _ = press(t, m, ":", "i", "n", "v", "i", "t", "e", "enter")
	case "command":
		m, _ = press(t, m, ":", "r", "e")
	case "compose":
		m, _ = press(t, m, "c")
	case "reply":
		m, _ = press(t, m, "r")
	case "search":
		m, _ = press(t, m, "/")
		m = typeText(t, m, "maya")
	case "disconnected":
		m, _ = press(t, m, "q")
	case "register":
		_ = m.StartRegister()
	case "register-user":
		_ = m.StartRegister()
		m = typeText(t, m, "SH-7K2Q-9FMA")
		m, _ = press(t, m, "enter")
		m.finishRegisterCheck(registerCheckedMsg{kind: "invite"})
	case "register-done":
		_ = m.StartRegister()
		m = typeText(t, m, "SH-7K2Q-9FMA")
		m, _ = press(t, m, "enter")
		m.finishRegisterCheck(registerCheckedMsg{kind: "invite"})
		m = typeText(t, m, "oliver2")
		m, _ = press(t, m, "enter")
		m.finishRegisterCheck(registerCheckedMsg{kind: "username", username: "oliver2"})
	}
	return m
}
