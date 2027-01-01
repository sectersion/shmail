package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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
	m, _ = press(t, m, "tab")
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
	if m.compose.focus != composeFocusBody {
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

func TestThemeOverrideIgnoresBackground(t *testing.T) {
	m := newTestLab(120, 34)
	m.account.Theme = "light"
	nm, _ := m.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#000000")})
	m = nm.(Model)
	if m.dark {
		t.Fatal("explicit light theme should ignore a dark terminal background")
	}
	m.account.Theme = "dark"
	nm, _ = m.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	m = nm.(Model)
	if !m.dark {
		t.Fatal("explicit dark theme should ignore a light terminal background")
	}
	m.account.Theme = "auto"
	nm, _ = m.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	m = nm.(Model)
	if m.dark {
		t.Fatal("auto theme should follow a light terminal background")
	}
}

func TestPreviewLongThreadJump(t *testing.T) {
	m := newTestLab(80, 16)
	long := strings.Repeat("line of body text\n", 18)
	m.threads = []Thread{{
		ID: "long", FromName: "Maya Chen", FromEmail: "maya@chen.dev",
		Subject: "long thread", Time: "now",
		Messages: []Message{
			{FromName: "Maya Chen", FromEmail: "maya@chen.dev", To: "oliver@shmail.test", Date: "now", Body: long + "first message"},
			{FromName: "Oliver", FromEmail: "oliver@shmail.test", To: "maya@chen.dev", Date: "now", Body: long + "second message"},
			{FromName: "Maya Chen", FromEmail: "maya@chen.dev", To: "oliver@shmail.test", Date: "now", Body: long + "third message"},
		},
	}}
	m.selected = 0
	m.focus = focusPreview
	m.refreshPreview()
	if len(m.previewMsgLines) != 3 {
		t.Fatalf("message lines = %v", m.previewMsgLines)
	}
	nm, _ := m.Update(Key("]"))
	m = nm.(Model)
	if m.viewport.YOffset() != m.previewMsgLines[1] {
		t.Fatalf("next message offset = %d, want %d", m.viewport.YOffset(), m.previewMsgLines[1])
	}
	nm, _ = m.Update(Key("]"))
	m = nm.(Model)
	if m.viewport.YOffset() != m.previewMsgLines[2] {
		t.Fatalf("second next offset = %d, want %d", m.viewport.YOffset(), m.previewMsgLines[2])
	}
	nm, _ = m.Update(Key("["))
	m = nm.(Model)
	if m.viewport.YOffset() != m.previewMsgLines[1] {
		t.Fatalf("previous offset = %d, want %d", m.viewport.YOffset(), m.previewMsgLines[1])
	}
}

func TestPreviewStylesLinks(t *testing.T) {
	m := newTestLab(80, 24)
	link := m.styles.PreviewLink.Render("https://example.com/path")
	got := m.renderBodyParagraph("read https://example.com/path, then reply", 80)
	if !strings.Contains(got, link) {
		t.Fatalf("link not styled:\n%q", got)
	}
	if strings.Contains(got, m.styles.PreviewLink.Render("https://example.com/path,")) {
		t.Fatalf("trailing punctuation should not be part of the link:\n%q", got)
	}
	plain := m.renderBodyParagraph("no links here", 80)
	if strings.Contains(plain, m.styles.PreviewLink.Render("no links here")) {
		t.Fatal("plain text should not be styled as a link")
	}
}

func TestSearchResultUsesMatchSnippet(t *testing.T) {
	m := newTestLab(120, 34)
	m.query = "needle"
	th := Thread{
		ID: "1", FromName: "Maya", FromEmail: "maya@chen.dev", Subject: "search",
		Time: "now", MatchSnippet: "…found the needle here…",
		Messages: []Message{{Body: "latest unrelated message"}},
	}
	line1, line2 := m.threadLines(th, false, 80)
	if strings.Contains(ansi.Strip(line2), "latest unrelated") || !strings.Contains(ansi.Strip(line2), "needle") {
		t.Fatalf("search row = %q / %q", ansi.Strip(line1), ansi.Strip(line2))
	}
	m.query = ""
	_, line2 = m.threadLines(th, false, 80)
	if !strings.Contains(ansi.Strip(line2), "latest unrelated") {
		t.Fatalf("normal row = %q", ansi.Strip(line2))
	}
}

func TestSearchHighlightingTermsAndRendering(t *testing.T) {
	terms := searchHighlightTerms(`from:maya subject:"needle phrase" needle is:unread before:2027-01-01`)
	want := []string{"needle phrase", "needle", "maya"}
	if len(terms) != len(want) {
		t.Fatalf("terms = %v, want %v", terms, want)
	}
	for i := range want {
		if terms[i] != want[i] {
			t.Fatalf("terms = %v, want %v", terms, want)
		}
	}

	st := NewStyles(true)
	got := highlightStyled("Needle here, NEEDLE there", []string{"needle"}, st.PreviewBody, st.SearchMatch)
	if ansi.Strip(got) != "Needle here, NEEDLE there" {
		t.Fatalf("plain highlight = %q", ansi.Strip(got))
	}
	if !strings.Contains(got, st.SearchMatch.Render("Needle")) || !strings.Contains(got, st.SearchMatch.Render("NEEDLE")) {
		t.Fatalf("matches not styled: %q", got)
	}
	if escaped := highlightStyled("a+b (test) needle", []string{"a+b (test)"}, st.PreviewBody, st.SearchMatch); ansi.Strip(escaped) != "a+b (test) needle" || !strings.Contains(escaped, st.SearchMatch.Render("a+b (test)")) {
		t.Fatalf("regex special term highlight = %q", escaped)
	}

	m := newTestLab(120, 34)
	m.query = "needle"
	th := Thread{
		ID: "1", FromName: "Maya", FromEmail: "maya@chen.dev", Subject: "needle subject",
		Time: "now", MatchSnippet: "…found the needle here…",
		Messages: []Message{{FromName: "Maya", FromEmail: "maya@chen.dev", To: "oliver@shmail.test", Body: "found needle in body", Date: "now"}},
	}
	_, line2 := m.threadLines(th, false, 120)
	if !strings.Contains(line2, m.styles.SearchMatch.Render("needle")) {
		t.Fatalf("list row missing match highlight: %q", line2)
	}
	preview := m.previewContent(th, 90)
	if !strings.Contains(preview, m.styles.SearchMatch.Render("needle")) {
		t.Fatalf("preview missing match highlight: %q", preview)
	}
	if !strings.Contains(ansi.Strip(preview), "found needle in body") {
		t.Fatalf("preview text changed: %q", ansi.Strip(preview))
	}
	withLink := renderLinkedParagraph("see https://example.com/path needle", 80, m.styles.PreviewBody, m.styles.PreviewLink, m.styles.SearchMatch, []string{"needle"})
	if got := strings.TrimSpace(ansi.Strip(withLink)); got != "see https://example.com/path needle" {
		t.Fatalf("link paragraph text = %q", got)
	}
	if !strings.Contains(withLink, m.styles.SearchMatch.Render("needle")) || !strings.Contains(withLink, m.styles.PreviewLink.Render("https://example.com/path")) {
		t.Fatalf("link paragraph styling = %q", withLink)
	}
}

func TestPreviewCollapsesQuotedText(t *testing.T) {
	m := newTestLab(120, 34)
	content := ansi.Strip(m.previewContent(m.threads[0], 60))
	if !strings.Contains(content, "quoted text (1 line)") || strings.Contains(content, "> register@") {
		t.Fatalf("collapsed preview content:\n%s", content)
	}
	m.showQuotes = true
	content = ansi.Strip(m.previewContent(m.threads[0], 60))
	if !strings.Contains(content, "> register@") {
		t.Fatalf("expanded preview content missing quote:\n%s", content)
	}

	m.showQuotes = false
	m, _ = press(t, m, "z")
	if !m.showQuotes {
		t.Fatal("z should expand quoted text")
	}
	m, _ = press(t, m, "z")
	if m.showQuotes {
		t.Fatal("second z should collapse quoted text")
	}
}

func TestLayoutFitsAllStates(t *testing.T) {
	sizes := [][2]int{{140, 40}, {120, 34}, {100, 30}, {80, 24}, {68, 22}, {60, 20}}
	names := []string{
		"inbox", "preview", "help", "keys", "keys-add", "recovery", "users", "settings", "activity", "delete",
		"invite", "command", "command-empty", "compose", "reply", "search", "disconnected",
		"raw", "contacts", "drafts", "rules", "templates", "sessions", "audit", "register", "register-user",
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

type fakeRegisterBackend struct {
	domain    string
	port      string
	inviteErr error
	userErr   error
	regErr    error

	lastCode   string
	registered string
}

func (f *fakeRegisterBackend) CheckInvite(code string) error {
	f.lastCode = code
	return f.inviteErr
}

func (f *fakeRegisterBackend) CheckUsername(code, username string) error {
	return f.userErr
}

func (f *fakeRegisterBackend) Register(code, username string) (Account, error) {
	f.registered = code + "|" + username
	if f.regErr != nil {
		return Account{}, f.regErr
	}
	return Account{Username: username, Email: username + "@" + Domain}, nil
}

func (f *fakeRegisterBackend) KeyInfo() (string, string) {
	return "ssh-ed25519", "SHA256:livekey"
}

func (f *fakeRegisterBackend) Domain() string {
	if f.domain != "" {
		return f.domain
	}
	return Domain
}

func (f *fakeRegisterBackend) Port() string { return f.port }

func TestWizardSessionsUseBackendPort(t *testing.T) {
	reg := NewRegisterSession(&fakeRegisterBackend{port: "2200"})
	if reg.sshPort() != "2200" {
		t.Fatalf("register port = %q, want 2200", reg.sshPort())
	}
	rec := NewRecoverSession(&fakeRecoverBackend{port: "2201"})
	if rec.sshPort() != "2201" {
		t.Fatalf("recover port = %q, want 2201", rec.sshPort())
	}
	if fallback := NewRegisterSession(&fakeRegisterBackend{}); fallback.sshPort() != SSHPort {
		t.Fatalf("register fallback port = %q, want %q", fallback.sshPort(), SSHPort)
	}
}

// settleCmd runs async commands returned by Update so backend checks resolve.
// Batches can nest (a key handler's batch may contain another batch), so it
// walks commands recursively. Commands that wait on a timer (toast expiry,
// lab delays) are abandoned instead of blocking the test.
func settleCmd(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	var run func(c tea.Cmd, depth int) Model
	run = func(c tea.Cmd, depth int) Model {
		if c == nil || depth > 16 {
			return m
		}
		msg, ok := runCmd(c)
		if !ok || msg == nil {
			return m
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range batch {
				m = run(sub, depth+1)
			}
			return m
		}
		switch msg.(type) {
		case spinner.TickMsg, tea.QuitMsg:
			return m
		}
		nm, next := m.Update(msg)
		m = nm.(Model)
		return run(next, depth+1)
	}
	return run(cmd, 0)
}

// runCmd runs a command, giving up on commands that block on a timer.
func runCmd(c tea.Cmd) (tea.Msg, bool) {
	ch := make(chan tea.Msg, 1)
	go func() { ch <- c() }()
	select {
	case msg := <-ch:
		return msg, true
	case <-time.After(150 * time.Millisecond):
		return nil, false
	}
}

func TestLiveRegisterSession(t *testing.T) {
	backend := &fakeRegisterBackend{}
	m := NewRegisterSession(backend)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = nm.(Model)
	if m.screen != screenRegister || m.reg.step != regStepInvite {
		t.Fatal("NewRegisterSession should start at the invite step")
	}

	// Blank code is allowed for owner bootstrap; backend decides.
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if backend.lastCode != "" {
		t.Fatalf("blank code passed to backend = %q", backend.lastCode)
	}
	if m.reg.step != regStepUsername || m.busy {
		t.Fatalf("after invite check step=%d busy=%v err=%q", m.reg.step, m.busy, m.reg.err)
	}

	// Reserved usernames are rejected locally, before the backend.
	m = typeText(t, m, "admin")
	m, _ = press(t, m, "enter")
	if !strings.Contains(m.reg.err, "reserved") || m.busy {
		t.Fatalf("admin should be rejected as reserved, err=%q busy=%v", m.reg.err, m.busy)
	}

	m.reg.username.SetValue("")
	m = typeText(t, m, "oliver2")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if backend.registered != "|oliver2" {
		t.Fatalf("registered = %q, want |oliver2", backend.registered)
	}
	if m.reg.step != regStepDone || m.reg.account.Email != "oliver2@"+Domain {
		t.Fatalf("step=%d account=%+v err=%q", m.reg.step, m.reg.account, m.reg.err)
	}
	view := m.View().Content
	if !strings.Contains(view, "oliver2@"+Domain) || !strings.Contains(view, "SHA256:livekey") {
		t.Fatalf("done view missing account or key: %s", ansi.Strip(view))
	}

	// Enter on done quits the session (no fake inbox for a live session).
	m, cmd = press(t, m, "enter")
	if !cmdHasQuit(cmd) {
		t.Fatal("enter on live done screen should quit")
	}
}

func cmdHasQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			if cmdHasQuit(sub) {
				return true
			}
		}
		return false
	}
	_, ok := msg.(tea.QuitMsg)
	return ok
}

func TestLiveRegisterErrors(t *testing.T) {
	// Backend rejects the invite.
	b1 := &fakeRegisterBackend{inviteErr: errors.New("that code expired — invite codes are only good for 15 minutes")}
	m := NewRegisterSession(b1)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = nm.(Model)
	m = typeText(t, m, "sh-7k2q-9fma")
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.reg.step != regStepInvite || !strings.Contains(m.reg.err, "expired") || m.busy {
		t.Fatalf("step=%d err=%q busy=%v", m.reg.step, m.reg.err, m.busy)
	}
	if b1.lastCode != "SH-7K2Q-9FMA" {
		t.Fatalf("code passed to backend = %q, want normalized uppercase", b1.lastCode)
	}

	// Malformed code never reaches the backend.
	m.reg.invite.SetValue("")
	m = typeText(t, m, "nope")
	m, _ = press(t, m, "enter")
	if !strings.Contains(m.reg.err, "SH-XXXX-XXXX") || b1.lastCode != "SH-7K2Q-9FMA" {
		t.Fatalf("malformed code err=%q lastCode=%q", m.reg.err, b1.lastCode)
	}

	// Backend rejects the username at the check step.
	b2 := &fakeRegisterBackend{userErr: errors.New("that username is taken — try another")}
	m2 := NewRegisterSession(b2)
	nm, _ = m2.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m2 = nm.(Model)
	m2, cmd = press(t, m2, "enter")
	m2 = settleCmd(t, m2, cmd)
	m2 = typeText(t, m2, "maya")
	m2, cmd = press(t, m2, "enter")
	m2 = settleCmd(t, m2, cmd)
	if m2.reg.step != regStepUsername || !strings.Contains(m2.reg.err, "taken") {
		t.Fatalf("step=%d err=%q", m2.reg.step, m2.reg.err)
	}
	if b2.registered != "" {
		t.Fatalf("Register should not run after failed username check: %q", b2.registered)
	}

	// Backend fails at account creation (e.g. invite was just used).
	b3 := &fakeRegisterBackend{regErr: errors.New("that code has already been used — each invite works once")}
	m3 := NewRegisterSession(b3)
	nm, _ = m3.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m3 = nm.(Model)
	m3 = typeText(t, m3, "SH-7K2Q-9FMA")
	m3, cmd = press(t, m3, "enter")
	m3 = settleCmd(t, m3, cmd)
	m3 = typeText(t, m3, "maya")
	m3, cmd = press(t, m3, "enter")
	m3 = settleCmd(t, m3, cmd)
	if m3.reg.step != regStepUsername || !strings.Contains(m3.reg.err, "already been used") || m3.busy {
		t.Fatalf("step=%d err=%q busy=%v", m3.reg.step, m3.reg.err, m3.busy)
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
	case "keys-add":
		m, _ = press(t, m, ":", "k", "e", "y", "s", " ", "a", "d", "d", "enter")
	case "recovery":
		m, _ = press(t, m, ":", "r", "e", "c", "o", "v", "e", "r", "y", "enter")
	case "users":
		m, _ = press(t, m, ":", "u", "s", "e", "r", "s", "enter")
	case "settings":
		m, _ = press(t, m, ":", "s", "e", "t", "t", "i", "n", "g", "s", "enter")
	case "activity":
		m, _ = press(t, m, ":", "a", "c", "t", "i", "v", "i", "t", "y", "enter")
	case "delete":
		m, _ = press(t, m, ":", "d", "e", "l", "e", "t", "e", "enter")
	case "raw":
		m, _ = press(t, m, ":", "r", "a", "w", "enter")
	case "contacts":
		m, _ = press(t, m, ":", "c", "o", "n", "t", "a", "c", "t", "s", "enter")
	case "drafts":
		m, _ = press(t, m, ":", "d", "r", "a", "f", "t", "s", "enter")
	case "rules":
		m, _ = press(t, m, ":", "r", "u", "l", "e", "s", "enter")
	case "templates":
		m, _ = press(t, m, ":", "t", "e", "m", "p", "l", "a", "t", "e", "s", "enter")
	case "sessions":
		m, _ = press(t, m, ":", "s", "e", "s", "s", "i", "o", "n", "s", "enter")
	case "audit":
		m, _ = press(t, m, ":", "a", "u", "d", "i", "t", "enter")
	case "invite":
		m, _ = press(t, m, ":", "i", "n", "v", "i", "t", "e", "enter")
	case "command":
		m, _ = press(t, m, ":", "r", "e")
	case "command-empty":
		m, _ = press(t, m, ":")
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

func TestLiveRegisterUsernameLayoutStable(t *testing.T) {
	backend := &fakeRegisterBackend{domain: "shmail.test"}
	m := NewRegisterSession(backend)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m = nm.(Model)
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.reg.step != regStepUsername {
		t.Fatalf("step = %d, want username", m.reg.step)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Your address will be <username>@shmail.test.") {
		t.Fatalf("username step missing live domain:\n%s", view)
	}
	before := len(strings.Split(m.View().Content, "\n"))
	m = typeText(t, m, "a")
	after := len(strings.Split(m.View().Content, "\n"))
	if before != after {
		t.Fatalf("card height changed while typing: %d -> %d lines", before, after)
	}
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "3–30 chars · lowercase") {
		t.Fatalf("invalid username should show the status line:\n%s", v)
	}
}
