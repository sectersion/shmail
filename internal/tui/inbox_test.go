package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type fakeInboxBackend struct {
	threads   []Thread
	loadErr   error
	unreadErr error
	mintErr   error
	keys      []SSHKeyInfo
	keysErr   error
	invite    InviteInfo

	sendErr      error
	sendOutcome  SendOutcome
	onSend       func(SendRequest) (SendOutcome, error)
	retryErr     error
	retryOutcome SendOutcome
	onRetry      func(string) (SendOutcome, error)

	loadCalls  int
	lastQuery  string
	unreadCall []string
	mintCalls  int
	sendCalls  []SendRequest
	retryCalls []string
}

func (f *fakeInboxBackend) Send(req SendRequest) (SendOutcome, error) {
	f.sendCalls = append(f.sendCalls, req)
	if f.onSend != nil {
		return f.onSend(req)
	}
	if f.sendErr != nil {
		return f.sendOutcome, f.sendErr
	}
	out := f.sendOutcome
	if out.MessageID == "" {
		out.MessageID = fmt.Sprintf("m%d", len(f.sendCalls))
	}
	if out.To == "" {
		out.To = req.To
	}
	return out, nil
}

func (f *fakeInboxBackend) Retry(messageID string) (SendOutcome, error) {
	f.retryCalls = append(f.retryCalls, messageID)
	if f.onRetry != nil {
		return f.onRetry(messageID)
	}
	if f.retryErr != nil {
		return f.retryOutcome, f.retryErr
	}
	out := f.retryOutcome
	if out.MessageID == "" {
		out.MessageID = messageID
	}
	if out.To == "" {
		out.To = "maya@chen.dev"
	}
	return out, nil
}

func (f *fakeInboxBackend) LoadThreads(query string) ([]Thread, error) {
	f.loadCalls++
	f.lastQuery = query
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return cloneThreads(f.threads), nil
	}
	var out []Thread
	for _, t := range f.threads {
		hay := strings.ToLower(t.FromName + " " + t.FromEmail + " " + t.To + " " + t.Subject)
		for _, msg := range t.Messages {
			hay += " " + strings.ToLower(msg.Body)
		}
		if strings.Contains(hay, q) {
			out = append(out, t)
		}
	}
	return cloneThreads(out), nil
}

func cloneThreads(in []Thread) []Thread {
	out := make([]Thread, len(in))
	for i, t := range in {
		t.Messages = append([]Message(nil), t.Messages...)
		out[i] = t
	}
	return out
}

func (f *fakeInboxBackend) SetThreadUnread(id string, unread bool) error {
	state := "read"
	if unread {
		state = "unread"
	}
	f.unreadCall = append(f.unreadCall, id+":"+state)
	return f.unreadErr
}

func (f *fakeInboxBackend) MintInvite() (InviteInfo, error) {
	f.mintCalls++
	if f.mintErr != nil {
		return InviteInfo{}, f.mintErr
	}
	return f.invite, nil
}

func (f *fakeInboxBackend) Keys() ([]SSHKeyInfo, error) {
	return f.keys, f.keysErr
}

func liveThreads() []Thread {
	return []Thread{
		{
			ID: "1", FromName: "Maya Chen", FromEmail: "maya@chen.dev",
			Subject: "Re: ssh email demo", Time: "20m", Unread: true,
			Messages: []Message{
				{FromName: "Maya Chen", FromEmail: "maya@chen.dev", To: "oliver@shmail.test", Date: "Dec 31, 2026 · 17:40", Body: "can I try it?"},
			},
		},
		{
			ID: "2", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "arjun@patel.codes",
			Subject: "invite code for shmail", Time: "18m",
			Messages: []Message{
				{FromName: "oliver", FromEmail: "oliver@shmail.test", To: "arjun@patel.codes", Date: "Dec 31, 2026 · 17:42", Body: "got you covered"},
			},
		},
	}
}

func liveAccount(owner bool) Account {
	return Account{
		Username: "oliver",
		Email:    "oliver@shmail.test",
		IsOwner:  owner,
		KeyType:  "ed25519",
		KeyFP:    "SHA256:abc…wxyz",
	}
}

func newLiveInbox(t *testing.T, backend *fakeInboxBackend, acct Account) Model {
	t.Helper()
	m := NewInboxSession(acct, backend)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m = nm.(Model)
	m = settleCmd(t, m, m.Init())
	return m
}

func TestFormatListTime(t *testing.T) {
	now := time.Date(2026, 12, 31, 18, 0, 0, 0, time.Local)
	tests := []struct {
		name string
		at   time.Time
		want string
	}{
		{"just now", now.Add(-10 * time.Second), "now"},
		{"minutes", now.Add(-20 * time.Minute), "20m"},
		{"hours", now.Add(-5 * time.Hour), "5h"},
		{"yesterday", now.Add(-26 * time.Hour), "yesterday"},
		{"days", now.Add(-3 * 24 * time.Hour), "3d"},
		{"older", time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local), "Dec 20"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatListTime(tc.at, now); got != tc.want {
				t.Fatalf("FormatListTime(%v) = %q, want %q", tc.at, got, tc.want)
			}
		})
	}
	if got := FormatMessageTime(time.Date(2026, 12, 31, 17, 42, 0, 0, time.Local)); got != "Dec 31, 2026 · 17:42" {
		t.Fatalf("FormatMessageTime = %q", got)
	}
}

func TestLiveInboxLoadsAndRenders(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))
	if len(m.threads) != 2 {
		t.Fatalf("threads = %d, want 2", len(m.threads))
	}
	if m.account.Email != "oliver@shmail.test" {
		t.Fatalf("account = %+v", m.account)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"oliver@shmail.test", "ed25519", "SHA256:abc…wxyz", "from: maya@chen.dev", "to: arjun@patel.codes", "Re: ssh email demo"} {
		if !strings.Contains(view, want) {
			t.Errorf("inbox view missing %q:\n%s", want, view)
		}
	}
	if m.unreadCount() != 1 {
		t.Fatalf("unread count = %d, want 1", m.unreadCount())
	}

	// Empty mailbox gets its own empty state.
	empty := newLiveInbox(t, &fakeInboxBackend{}, liveAccount(true))
	if v := ansi.Strip(empty.View().Content); !strings.Contains(v, "Inbox is empty") {
		t.Fatalf("empty inbox view missing empty state:\n%s", v)
	}
}

func TestLiveInboxReadUnreadPersists(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, cmd := press(t, m, "u")
	m = settleCmd(t, m, cmd)
	if m.threads[0].Unread {
		t.Fatal("u should mark selected thread read")
	}
	if len(backend.unreadCall) != 1 || backend.unreadCall[0] != "1:read" {
		t.Fatalf("unread calls = %v, want [1:read]", backend.unreadCall)
	}

	m, cmd = press(t, m, "u")
	m = settleCmd(t, m, cmd)
	if !m.threads[0].Unread {
		t.Fatal("second u should mark thread unread")
	}
	if len(backend.unreadCall) != 2 || backend.unreadCall[1] != "1:unread" {
		t.Fatalf("unread calls = %v", backend.unreadCall)
	}

	// Opening an unread thread persists read.
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.focus != focusPreview || m.threads[0].Unread {
		t.Fatalf("after open focus=%v unread=%v", m.focus, m.threads[0].Unread)
	}
	if len(backend.unreadCall) != 3 || backend.unreadCall[2] != "1:read" {
		t.Fatalf("unread calls = %v, want open to persist read", backend.unreadCall)
	}

	// A persistence failure reverts the optimistic flip and reports a toast.
	backend.unreadErr = errors.New("db down")
	m, cmd = press(t, m, "esc")
	m = settleCmd(t, m, cmd)
	m, cmd = press(t, m, "u")
	m = settleCmd(t, m, cmd)
	if m.threads[0].Unread {
		t.Fatal("failed persist should revert thread to read")
	}
	if !m.toastErr || !strings.Contains(m.toast, "Couldn't update read state") {
		t.Fatalf("toast = %q err=%v", m.toast, m.toastErr)
	}
}

func TestLiveInboxSearchReloadsFromBackend(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, _ = press(t, m, "/")
	for _, r := range "maya" {
		nm, c := m.Update(Key(string(r)))
		m = nm.(Model)
		m = settleCmd(t, m, c)
	}
	if backend.lastQuery != "maya" {
		t.Fatalf("last query = %q, want maya", backend.lastQuery)
	}
	if len(m.threads) != 1 || m.threads[0].ID != "1" {
		t.Fatalf("threads after search = %+v, want only Maya", m.threads)
	}
	view := ansi.Strip(m.View().Content)
	if strings.Contains(view, "invite code for shmail") {
		t.Fatalf("filtered view still shows non-matching thread:\n%s", view)
	}

	// Stale results for an older query are ignored.
	nm, _ := m.Update(threadsLoadedMsg{query: "ma", threads: liveThreads()})
	m = nm.(Model)
	if len(m.threads) != 1 {
		t.Fatal("stale search result should be ignored")
	}

	m, cmd := press(t, m, "esc")
	m = settleCmd(t, m, cmd)
	if backend.lastQuery != "" {
		t.Fatalf("esc query = %q, want empty reload", backend.lastQuery)
	}
	if len(m.threads) != 2 {
		t.Fatalf("threads after clearing search = %d, want 2", len(m.threads))
	}
}

func TestLiveInboxKeysModal(t *testing.T) {
	added := time.Date(2026, 12, 24, 16, 2, 0, 0, time.Local)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		keys: []SSHKeyInfo{
			{Label: "laptop", Type: "ed25519", Fingerprint: "SHA256:fullsessionkey", Added: added, Current: true},
			{Label: "", Type: "ed25519", Fingerprint: "SHA256:backupkey", Added: added.Add(5 * 24 * time.Hour)},
		},
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, cmd := press(t, m, ":", "k", "e", "y", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalKeys {
		t.Fatalf("modal = %v, want keys", m.modal)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"laptop", "key 2", "SHA256:fullsessionkey", "SHA256:backupkey", "this session", "added Dec 24, 2026"} {
		if !strings.Contains(view, want) {
			t.Errorf("keys modal missing %q:\n%s", want, view)
		}
	}

	backend.keysErr = errors.New("db down")
	m, cmd = press(t, m, "esc")
	_ = cmd
	m, cmd = press(t, m, ":", "k", "e", "y", "s", "enter")
	m = settleCmd(t, m, cmd)
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "couldn't load keys") {
		t.Fatalf("keys error view:\n%s", v)
	}
}

func TestLiveInboxInviteOwnerOnly(t *testing.T) {
	expires := time.Now().Add(15 * time.Minute).Truncate(time.Second)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		invite:  InviteInfo{Code: "SH-ABCD-2345", Expires: expires},
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, cmd := press(t, m, ":", "i", "n", "v", "i", "t", "e", "enter")
	if m.modal != modalNone {
		t.Fatalf("modal while minting = %v, want none", m.modal)
	}
	m = settleCmd(t, m, cmd)
	if m.modal != modalInvite || m.inviteCode != "SH-ABCD-2345" {
		t.Fatalf("modal=%v code=%q", m.modal, m.inviteCode)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "SH-ABCD-2345") || !strings.Contains(view, "expires at") {
		t.Fatalf("invite modal view:\n%s", view)
	}
	if backend.mintCalls != 1 {
		t.Fatalf("mint calls = %d, want 1", backend.mintCalls)
	}

	// Non-owner is refused before the backend is called.
	nonOwner := newLiveInbox(t, backend, liveAccount(false))
	nonOwner, cmd = press(t, nonOwner, ":", "i", "n", "v", "i", "t", "e", "enter")
	nonOwner = settleCmd(t, nonOwner, cmd)
	if nonOwner.modal != modalCommand || !strings.Contains(nonOwner.cmdError, "owner only") {
		t.Fatalf("non-owner modal=%v err=%q", nonOwner.modal, nonOwner.cmdError)
	}
	if backend.mintCalls != 1 {
		t.Fatalf("non-owner should not call MintInvite, calls=%d", backend.mintCalls)
	}

	// Backend failure reopens the palette with an error.
	failing := &fakeInboxBackend{threads: liveThreads(), mintErr: errors.New("db down")}
	m2 := newLiveInbox(t, failing, liveAccount(true))
	m2, cmd = press(t, m2, ":", "i", "n", "v", "i", "t", "e", "enter")
	m2 = settleCmd(t, m2, cmd)
	if m2.modal != modalCommand || !strings.Contains(m2.cmdError, "couldn't mint") {
		t.Fatalf("mint failure modal=%v err=%q", m2.modal, m2.cmdError)
	}

	// A backend that enforces ownership itself surfaces the same message.
	enforced := &fakeInboxBackend{threads: liveThreads(), mintErr: ErrOwnerOnly}
	m3 := newLiveInbox(t, enforced, liveAccount(true))
	m3, cmd = press(t, m3, ":", "i", "n", "v", "i", "t", "e", "enter")
	m3 = settleCmd(t, m3, cmd)
	if m3.modal != modalCommand || !strings.Contains(m3.cmdError, "owner only") {
		t.Fatalf("backend ErrOwnerOnly modal=%v err=%q", m3.modal, m3.cmdError)
	}
}

func TestLiveInboxRefresh(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))
	before := backend.loadCalls

	m, cmd := press(t, m, ":", "r", "e", "f", "r", "e", "s", "h", "enter")
	if !m.busy || m.busyWhat != "refresh" {
		t.Fatalf("refresh busy=%v what=%q", m.busy, m.busyWhat)
	}
	m = settleCmd(t, m, cmd)
	if m.busy || backend.loadCalls != before+1 {
		t.Fatalf("busy=%v loadCalls=%d (before %d)", m.busy, backend.loadCalls, before)
	}
	if !strings.Contains(m.toast, "Inbox synced · 2 threads") {
		t.Fatalf("toast = %q", m.toast)
	}

	backend.loadErr = errors.New("db down")
	m, cmd = press(t, m, ":", "r", "e", "f", "r", "e", "s", "h", "enter")
	m = settleCmd(t, m, cmd)
	if m.busy {
		t.Fatal("failed refresh should clear busy")
	}
	if !m.toastErr || !strings.Contains(m.toast, "Couldn't load mail") {
		t.Fatalf("refresh error toast = %q err=%v", m.toast, m.toastErr)
	}
}

func TestPaintOnSelectionKeepsBackground(t *testing.T) {
	bg := lipgloss.Color("#1F3D52")
	probe := lipgloss.NewStyle().Background(bg).Render(" ")
	bgSeq := probe[:strings.IndexByte(probe, ' ')]

	in := "\x1b[48;2;31;61;82m \x1b[38;2;73;220;177;1m›\x1b[m   \x1b[38;2;187;213;236mfrom: maya\x1b[m  \x1b[38;2;92;108;122m20m\x1b[m  "
	out := paintOnSelection(in, bg)
	if !strings.HasPrefix(out, bgSeq) {
		t.Fatalf("output does not start with selection bg: %q", out)
	}
	if !strings.HasSuffix(out, "\x1b[0m") {
		t.Fatalf("output should reset at the end: %q", out)
	}
	// Every nested reset must be immediately followed by the selection bg.
	params := strings.TrimSuffix(strings.TrimPrefix(bgSeq, "\x1b["), "m")
	if !strings.Contains(out, "\x1b[0;"+params+"m") && !strings.Contains(out, "\x1b[m"+bgSeq) {
		t.Fatalf("reset did not reapply selection bg: %q", out)
	}
	// The snippet's background reset (49) must be replaced, not left in place.
	if strings.Contains(out, ";49;") || strings.Contains(out, "[49") {
		t.Fatalf("output still resets the background: %q", out)
	}

	// Selected row in the rendered inbox spans the full list pane on both lines.
	m := newTestLab(120, 34)
	view := m.View().Content
	rows := strings.Split(view, "\n")
	found := 0
	for _, row := range rows {
		if strings.Contains(row, "Re: ssh email demo") && strings.Contains(row, bgSeq) {
			found++
		}
	}
	if found < 2 {
		t.Fatalf("selected row should carry the selection bg on both lines, found %d", found)
	}
}

func TestLiveInboxQuitKeysAndCommands(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	// q closes the SSH session instead of opening the lab reconnect modal.
	m2, cmd := press(t, m, "q")
	if m2.modal == modalDisconnected {
		t.Fatal("live q should not open the disconnected modal")
	}
	if !cmdHasQuit(cmd) {
		t.Fatal("live q should quit the session")
	}

	for _, keys := range [][]string{
		{":", "q", "enter"},
		{":", "q", "a", "enter"},
		{":", "q", "u", "i", "t", "enter"},
	} {
		nm, c := press(t, m, keys...)
		if !cmdHasQuit(c) {
			t.Fatalf(":%s should quit the live session", strings.Join(keys[1:len(keys)-1], ""))
		}
		_ = nm
	}

	// The palette lists :q and :qa.
	view := ansi.Strip(m.View().Content)
	m, _ = press(t, m, ":")
	view = ansi.Strip(m.View().Content)
	for _, want := range []string{"q", "qa"} {
		if !strings.Contains(view, want) {
			t.Errorf("command palette missing %q:\n%s", want, view)
		}
	}
	_ = view
}

func TestLiveInboxComposeSends(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	backend.onSend = func(req SendRequest) (SendOutcome, error) {
		backend.threads = append([]Thread{{
			ID: "3", FromName: "oliver", FromEmail: "oliver@shmail.test", To: req.To,
			Subject: req.Subject, Time: "now",
			Messages: []Message{{
				ID: "m-new", FromName: "oliver", FromEmail: "oliver@shmail.test", To: req.To,
				Date: "Dec 31, 2026 · 18:00", Body: req.Body, Status: "sent",
			}},
		}}, backend.threads...)
		return SendOutcome{MessageID: "m-new", ThreadID: "3", To: req.To}, nil
	}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, _ = press(t, m, "c")
	if m.modal != modalCompose || m.compose.mode != "new" {
		t.Fatalf("live c modal=%v mode=%q", m.modal, m.compose.mode)
	}
	m = typeText(t, m, "friend@example.com")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "hello over ssh")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "real mail now")
	m, cmd := press(t, m, "ctrl+d")
	if !m.compose.sending || !m.busy || m.busyWhat != "send" {
		t.Fatalf("sending=%v busy=%v what=%q err=%q", m.compose.sending, m.busy, m.busyWhat, m.compose.err)
	}
	m = settleCmd(t, m, cmd)
	if len(backend.sendCalls) != 1 {
		t.Fatalf("send calls = %d, want 1", len(backend.sendCalls))
	}
	call := backend.sendCalls[0]
	if call.Mode != "new" || call.To != "friend@example.com" || call.Subject != "hello over ssh" || call.Body != "real mail now" {
		t.Fatalf("send req = %+v", call)
	}
	if m.modal != modalNone || m.busy || m.busyWhat != "" {
		t.Fatalf("after send modal=%v busy=%v what=%q", m.modal, m.busy, m.busyWhat)
	}
	if m.toastErr || !strings.Contains(m.toast, "Sent to friend@example.com") {
		t.Fatalf("toast = %q err=%v", m.toast, m.toastErr)
	}
	if len(m.threads) != 3 || m.threads[0].Subject != "hello over ssh" || m.threads[0].Messages[0].Status != "sent" {
		t.Fatalf("threads after reload = %+v", m.threads)
	}
	if id := m.threads[m.selectedThreadIdx()].ID; id != "3" {
		t.Fatalf("new send should select the new thread, selected=%q", id)
	}

	// Reply from the live inbox prefills the selected thread and sends with its id.
	backend.sendCalls = nil
	m, _ = press(t, m, "j")
	m, _ = press(t, m, "r")
	if m.modal != modalCompose || m.compose.mode != "reply" {
		t.Fatalf("live r modal=%v mode=%q", m.modal, m.compose.mode)
	}
	if got := m.compose.to.Value(); got != "maya@chen.dev" {
		t.Fatalf("reply to = %q", got)
	}
	m = typeText(t, m, "sounds good")
	m, cmd = press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)
	if len(backend.sendCalls) != 1 || backend.sendCalls[0].Mode != "reply" || backend.sendCalls[0].ThreadID != "1" {
		t.Fatalf("reply calls = %+v", backend.sendCalls)
	}
	if m.modal != modalNone || !strings.Contains(m.toast, "Sent to maya@chen.dev") {
		t.Fatalf("reply modal=%v toast=%q", m.modal, m.toast)
	}

	// :compose opens the modal in a live session too.
	m, _ = press(t, m, ":", "c", "o", "m", "p", "o", "s", "e", "enter")
	if m.modal != modalCompose || m.compose.mode != "new" {
		t.Fatalf("live :compose modal=%v mode=%q", m.modal, m.compose.mode)
	}
}

func TestLiveInboxSendFailureKeepsDraftAndRetries(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	backend.onSend = func(req SendRequest) (SendOutcome, error) {
		backend.threads = append([]Thread{{
			ID: "3", FromName: "oliver", FromEmail: "oliver@shmail.test", To: req.To,
			Subject: req.Subject, Time: "failed",
			Messages: []Message{{
				ID: "42", FromName: "oliver", FromEmail: "oliver@shmail.test", To: req.To,
				Date: "Dec 31, 2026 · 18:00", Body: req.Body, Status: "failed",
				Error: "Resend daily limit reached — try again after 00:00 UTC",
			}},
		}}, backend.threads...)
		return SendOutcome{MessageID: "42", ThreadID: "3", To: req.To}, errors.New("Resend daily limit reached — try again after 00:00 UTC")
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, "c")
	m = typeText(t, m, "friend@example.com")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "hello")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "first try")
	m, cmd := press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)

	if m.modal != modalCompose {
		t.Fatalf("failed send should keep compose open, modal=%v", m.modal)
	}
	if m.compose.sending || m.busy {
		t.Fatalf("sending=%v busy=%v after failure", m.compose.sending, m.busy)
	}
	if !strings.Contains(m.compose.err, "Resend daily limit") || m.compose.retryID != "42" {
		t.Fatalf("err=%q retryID=%q", m.compose.err, m.compose.retryID)
	}
	if m.compose.to.Value() != "friend@example.com" || m.compose.subject.Value() != "hello" || !strings.Contains(m.compose.body.Value(), "first try") {
		t.Fatalf("draft lost: to=%q subject=%q body=%q", m.compose.to.Value(), m.compose.subject.Value(), m.compose.body.Value())
	}
	if len(m.threads) != 3 || m.threads[0].Messages[0].Status != "failed" {
		t.Fatalf("failed thread not reloaded: %+v", m.threads)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "ctrl+d retry") {
		t.Fatalf("compose hint missing retry:\n%s", view)
	}

	// Retrying while the draft is unchanged reuses the stored message id.
	backend.onRetry = func(id string) (SendOutcome, error) {
		return SendOutcome{MessageID: id, To: "friend@example.com"}, errors.New("Resend daily limit reached — try again after 00:00 UTC")
	}
	m, cmd = press(t, m, "ctrl+d")
	if !m.compose.sending {
		t.Fatalf("retry should be sending, err=%q", m.compose.err)
	}
	m = settleCmd(t, m, cmd)
	if len(backend.sendCalls) != 1 {
		t.Fatalf("retry should not call Send again, sendCalls=%d", len(backend.sendCalls))
	}
	if len(backend.retryCalls) != 1 || backend.retryCalls[0] != "42" {
		t.Fatalf("retry calls = %v", backend.retryCalls)
	}
	if m.modal != modalCompose || m.compose.retryID != "42" || !strings.Contains(m.compose.err, "Resend daily limit") {
		t.Fatalf("after failed retry modal=%v retryID=%q err=%q", m.modal, m.compose.retryID, m.compose.err)
	}

	// A successful retry closes compose, toasts, and reloads the timeline.
	backend.onRetry = func(id string) (SendOutcome, error) {
		backend.threads = append([]Thread{{
			ID: "3", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "friend@example.com",
			Subject: "hello", Time: "now",
			Messages: []Message{{
				ID: "42", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "friend@example.com",
				Date: "Dec 31, 2026 · 18:01", Body: "first try", Status: "sent",
			}},
		}}, backend.threads[1:]...)
		return SendOutcome{MessageID: id, ThreadID: "3", To: "friend@example.com"}, nil
	}
	m, cmd = press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)
	if m.modal != modalNone || m.busy {
		t.Fatalf("successful retry modal=%v busy=%v", m.modal, m.busy)
	}
	if m.toastErr || !strings.Contains(m.toast, "Sent to friend@example.com") {
		t.Fatalf("toast = %q err=%v", m.toast, m.toastErr)
	}
	if len(m.threads) != 3 || m.threads[0].Messages[0].Status != "sent" || len(backend.sendCalls) != 1 {
		t.Fatalf("threads=%+v sendCalls=%d", m.threads, len(backend.sendCalls))
	}
}

func TestLiveInboxEditedDraftSendsNewMessage(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	backend.onSend = func(req SendRequest) (SendOutcome, error) {
		if !strings.Contains(req.Body, "fixed") {
			return SendOutcome{MessageID: "42", ThreadID: "3", To: req.To}, errors.New("Resend rejected the message — check the recipient address")
		}
		return SendOutcome{MessageID: "43", ThreadID: "3", To: req.To}, nil
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, "c")
	m = typeText(t, m, "friend@example.com")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "hello")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "bad draft")
	m, cmd := press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)
	if m.modal != modalCompose || m.compose.retryID != "42" {
		t.Fatalf("after failed send modal=%v retryID=%q err=%q", m.modal, m.compose.retryID, m.compose.err)
	}

	// Editing the draft turns the next ctrl+d into a fresh send.
	m = typeText(t, m, " fixed")
	m, cmd = press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)
	if len(backend.sendCalls) != 2 || len(backend.retryCalls) != 0 {
		t.Fatalf("edited draft sendCalls=%d retryCalls=%v", len(backend.sendCalls), backend.retryCalls)
	}
	if m.modal != modalNone || !strings.Contains(m.toast, "Sent to friend@example.com") {
		t.Fatalf("after edited send modal=%v toast=%q", m.modal, m.toast)
	}
}

func TestLiveInboxRetryCommand(t *testing.T) {
	failedThread := Thread{
		ID: "3", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "friend@example.com",
		Subject: "hello", Time: "failed",
		Messages: []Message{{
			ID: "41", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "friend@example.com",
			Date: "Dec 31, 2026 · 17:50", Body: "hi", Status: "failed",
			Error: "Resend daily limit reached — try again after 00:00 UTC",
		}},
	}
	threadsWithFailed := func(status string) []Thread {
		th := failedThread
		th.Time = "now"
		th.Messages = append([]Message(nil), failedThread.Messages...)
		th.Messages[0].Status = status
		if status == "sent" {
			th.Messages[0].Error = ""
		}
		return []Thread{th, liveThreads()[1]}
	}
	backend := &fakeInboxBackend{threads: threadsWithFailed("failed")}
	backend.onRetry = func(id string) (SendOutcome, error) {
		backend.threads = threadsWithFailed("sent")
		return SendOutcome{MessageID: id, ThreadID: "3", To: "friend@example.com"}, nil
	}
	m := newLiveInbox(t, backend, liveAccount(true))

	// Failed state renders in the list time slot and the reading pane.
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "failed") {
		t.Fatalf("failed state missing from list:\n%s", view)
	}
	preview := ansi.Strip(m.previewContent(m.threads[0], 200))
	if !strings.Contains(preview, "failed — Resend daily limit reached — try again after 00:00 UTC · :retry to try again") {
		t.Fatalf("failed status missing from preview:\n%s", preview)
	}

	m, cmd := press(t, m, ":", "r", "e", "t", "r", "y", "enter")
	if !m.busy || m.busyWhat != "retry" {
		t.Fatalf("retry busy=%v what=%q", m.busy, m.busyWhat)
	}
	if m.threads[0].Messages[0].Status != "queued" {
		t.Fatalf("optimistic status = %q, want queued", m.threads[0].Messages[0].Status)
	}
	if queued := ansi.Strip(m.previewContent(m.threads[0], 200)); !strings.Contains(queued, "queued — sending via Resend…") {
		t.Fatalf("queued status missing from preview:\n%s", queued)
	}
	m = settleCmd(t, m, cmd)
	if len(backend.retryCalls) != 1 || backend.retryCalls[0] != "41" {
		t.Fatalf("retry calls = %v", backend.retryCalls)
	}
	if m.busy || m.toastErr || !strings.Contains(m.toast, "Sent to friend@example.com") {
		t.Fatalf("after retry busy=%v toast=%q err=%v", m.busy, m.toast, m.toastErr)
	}
	if m.threads[0].Messages[0].Status != "sent" {
		t.Fatalf("status after reload = %q", m.threads[0].Messages[0].Status)
	}

	// Retry failure surfaces the backend error and restores the failed thread.
	backend2 := &fakeInboxBackend{threads: threadsWithFailed("failed")}
	backend2.retryErr = errors.New("slow down — max 3 sends per minute, try again in 12s")
	m2 := newLiveInbox(t, backend2, liveAccount(true))
	m2, cmd = press(t, m2, ":", "r", "e", "t", "r", "y", "enter")
	m2 = settleCmd(t, m2, cmd)
	if !m2.toastErr || !strings.Contains(m2.toast, "slow down") {
		t.Fatalf("retry failure toast = %q err=%v", m2.toast, m2.toastErr)
	}
	if m2.threads[0].Messages[0].Status != "failed" {
		t.Fatalf("failed status should be restored, got %q", m2.threads[0].Messages[0].Status)
	}

	// No failed message in the selected thread.
	backend3 := &fakeInboxBackend{threads: liveThreads()}
	m3 := newLiveInbox(t, backend3, liveAccount(true))
	m3, _ = press(t, m3, ":", "r", "e", "t", "r", "y", "enter")
	if !m3.toastErr || !strings.Contains(m3.toast, "No failed message in this thread") {
		t.Fatalf("no-failed toast = %q err=%v", m3.toast, m3.toastErr)
	}
	if len(backend3.retryCalls) != 0 {
		t.Fatalf("retry calls = %v, want none", backend3.retryCalls)
	}
}

func TestCommandAutocompleteOnEnter(t *testing.T) {
	// Incomplete input runs the top match on enter.
	m := newTestLab(120, 34)
	m, _ = press(t, m, ":", "k")
	m, _ = press(t, m, "enter")
	if m.modal != modalKeys {
		t.Fatalf(":k + enter modal = %v, want keys", m.modal)
	}
	m, _ = press(t, m, "esc")

	m, _ = press(t, m, ":", "i", "n", "v")
	m, _ = press(t, m, "enter")
	if m.modal != modalInvite || !inviteRe.MatchString(m.inviteCode) {
		t.Fatalf(":inv + enter modal=%v code=%q", m.modal, m.inviteCode)
	}
	m, _ = press(t, m, "esc")

	m, _ = press(t, m, ":", "q")
	m, _ = press(t, m, "enter")
	if m.modal != modalDisconnected {
		t.Fatalf("lab :q modal = %v, want disconnected", m.modal)
	}

	// Unknown input still errors.
	m2 := newTestLab(120, 34)
	m2, _ = press(t, m2, ":", "z", "z")
	m2, _ = press(t, m2, "enter")
	if m2.modal != modalCommand || !strings.Contains(m2.cmdError, "unknown command: zz") {
		t.Fatalf("unknown command modal=%v err=%q", m2.modal, m2.cmdError)
	}

	// Exact matches sort before prefix and substring matches.
	names := func(cs []command) []string {
		out := make([]string, len(cs))
		for i, c := range cs {
			out[i] = c.name
		}
		return out
	}
	if got := names(matchingCommands("q")); len(got) < 2 || got[0] != "q" || got[1] != "qa" {
		t.Fatalf("matchingCommands(q) = %v", got)
	}
	if got := names(matchingCommands("k")); len(got) != 1 || got[0] != "keys" {
		t.Fatalf("matchingCommands(k) = %v", got)
	}
	if got := resolveCommand("  inv  ", 0); got != "invite" {
		t.Fatalf("resolveCommand(inv) = %q", got)
	}
	if got := resolveCommand("nope", 0); got != "nope" {
		t.Fatalf("resolveCommand(nope) = %q", got)
	}
}

func TestCommandPaletteArrowNavigation(t *testing.T) {
	// Down moves the highlight; enter runs the highlighted command.
	m := newTestLab(120, 34)
	m, _ = press(t, m, ":")
	if m.cmdSel != 0 {
		t.Fatalf("initial cmdSel = %d, want 0", m.cmdSel)
	}
	m, _ = press(t, m, "down")
	if m.cmdSel != 1 {
		t.Fatalf("after down cmdSel = %d, want 1", m.cmdSel)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "› refresh") {
		t.Fatalf("highlight did not move to refresh:\n%s", view)
	}
	m, _ = press(t, m, "down")
	m, _ = press(t, m, "enter")
	if m.modal != modalKeys {
		t.Fatalf("enter after two downs modal = %v, want keys", m.modal)
	}
	m, _ = press(t, m, "esc")

	// Up wraps to the last command.
	m, _ = press(t, m, ":", "up")
	if m.cmdSel != len(commands)-1 {
		t.Fatalf("after up from top cmdSel = %d, want %d", m.cmdSel, len(commands)-1)
	}
	m, _ = press(t, m, "enter")
	if m.modal != modalDisconnected {
		t.Fatalf("lab :qa modal = %v, want disconnected", m.modal)
	}

	// Filtering resets the highlight; arrows wrap within the filtered list.
	m2 := newTestLab(120, 34)
	m2, _ = press(t, m2, ":")
	m2, _ = press(t, m2, "down", "down")
	m2, _ = press(t, m2, "q")
	if m2.cmdSel != 0 {
		t.Fatalf("typing should reset cmdSel, got %d", m2.cmdSel)
	}
	m2, _ = press(t, m2, "down")
	if m2.cmdSel != 1 {
		t.Fatalf("down in filtered list cmdSel = %d, want 1 (qa)", m2.cmdSel)
	}
	if v := ansi.Strip(m2.View().Content); !strings.Contains(v, "› qa") {
		t.Fatalf("filtered highlight not on qa:\n%s", v)
	}
	m2, _ = press(t, m2, "down")
	if m2.cmdSel != 0 {
		t.Fatalf("down should wrap to 0, got %d", m2.cmdSel)
	}

	// Tab completes the highlighted command, not always the first.
	m3 := newTestLab(120, 34)
	m3, _ = press(t, m3, ":", "down")
	m3, _ = press(t, m3, "tab")
	if got := m3.cmdInput.Value(); got != "refresh" {
		t.Fatalf("tab completed %q, want refresh", got)
	}
	m3, _ = press(t, m3, "enter")
	if m3.modal != modalNone || !m3.busy || m3.busyWhat != "refresh" {
		t.Fatalf("enter after tab modal=%v busy=%v what=%q", m3.modal, m3.busy, m3.busyWhat)
	}

	// Live session: selecting :qa with arrows and pressing enter quits.
	backend := &fakeInboxBackend{threads: liveThreads()}
	live := newLiveInbox(t, backend, liveAccount(true))
	live, _ = press(t, live, ":", "q")
	if v := ansi.Strip(live.View().Content); !strings.Contains(v, "› q") {
		t.Fatalf("live :q highlight missing:\n%s", v)
	}
	live, _ = press(t, live, "down")
	if v := ansi.Strip(live.View().Content); !strings.Contains(v, "› qa") {
		t.Fatalf("live down highlight missing qa:\n%s", v)
	}
	_, cmd := press(t, live, "enter")
	if !cmdHasQuit(cmd) {
		t.Fatal("live :qa + enter should quit")
	}
}

func TestLiveInboxPollReloadsSilently(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	// Select the older thread (arjun), then a new mail arrives at the top.
	m, _ = press(t, m, "j")
	if id := m.threads[m.selectedThreadIdx()].ID; id != "2" {
		t.Fatalf("selected before poll = %q, want 2", id)
	}
	newMail := Thread{
		ID: "3", FromName: "Arjun Patel", FromEmail: "arjun@patel.codes",
		Subject: "new mail while connected", Time: "now", Unread: true,
		Messages: []Message{{ID: "m3", FromName: "Arjun Patel", FromEmail: "arjun@patel.codes", To: "oliver@shmail.test", Date: "Dec 31, 2026 · 18:05", Body: "fresh mail"}},
	}
	backend.threads = append([]Thread{newMail}, backend.threads...)
	before := backend.loadCalls

	nm, cmd := m.Update(pollTickMsg{})
	m = settleCmd(t, nm.(Model), cmd)
	if backend.loadCalls != before+1 {
		t.Fatalf("poll load calls = %d, want %d", backend.loadCalls, before+1)
	}
	if len(m.threads) != 3 || m.threads[0].ID != "3" {
		t.Fatalf("threads after poll = %+v", m.threads)
	}
	if id := m.threads[m.selectedThreadIdx()].ID; id != "2" {
		t.Fatalf("selection jumped after poll to %q, want 2", id)
	}
	if m.unreadCount() != 2 {
		t.Fatalf("unread count after poll = %d, want 2", m.unreadCount())
	}
	if m.toast != "" {
		t.Fatalf("poll should not toast, got %q", m.toast)
	}

	// A failing poll stays quiet and keeps the current timeline.
	backend.loadErr = errors.New("db down")
	nm, cmd = m.Update(pollTickMsg{})
	m = settleCmd(t, nm.(Model), cmd)
	if m.toast != "" || m.toastErr {
		t.Fatalf("failed poll toasted: %q err=%v", m.toast, m.toastErr)
	}
	if len(m.threads) != 3 {
		t.Fatalf("failed poll changed threads: %d", len(m.threads))
	}

	// Polling is not scheduled for the UI lab.
	lab := newTestLab(120, 34)
	if _, c := lab.Update(pollTickMsg{}); c != nil {
		t.Fatal("lab poll tick should do nothing")
	}
}
