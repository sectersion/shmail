package tui

import (
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
)

// ErrOwnerOnly is returned when a non-owner tries to mint an invite code.
var ErrOwnerOnly = errors.New("owner only")

// InboxBackend is the live mail service behind a signed-in session.
type InboxBackend interface {
	// LoadThreads returns the user's timeline newest first. A non-empty query
	// filters to threads matching it (subject, participants, or message text).
	LoadThreads(query string) ([]Thread, error)
	// SetThreadUnread persists a thread's read/unread state.
	SetThreadUnread(id string, unread bool) error
	// MintInvite creates a fresh single-use 15-minute invite code for the
	// signed-in owner.
	MintInvite() (InviteInfo, error)
	// Keys lists the public keys enrolled on the account.
	Keys() ([]SSHKeyInfo, error)
}

// InviteInfo is a freshly minted invite code and when it stops working.
type InviteInfo struct {
	Code    string
	Expires time.Time
}

// SSHKeyInfo is one public key on the signed-in account.
type SSHKeyInfo struct {
	Label       string
	Type        string
	Fingerprint string
	Added       time.Time
	Current     bool
}

type threadsLoadedMsg struct {
	query   string
	threads []Thread
	err     error
}

type threadUnreadMsg struct {
	id     string
	unread bool
	err    error
}

type inviteMintedMsg struct {
	invite InviteInfo
	err    error
}

type keysLoadedMsg struct {
	keys []SSHKeyInfo
	err  error
}

// NewInboxSession builds a signed-in inbox backed by a live mail service.
func NewInboxSession(account Account, backend InboxBackend) Model {
	m := NewLab()
	m.threads = nil
	m.account = account
	m.inboxBackend = backend
	m.selected = 0
	m.query = ""
	m.initCmd = tea.Batch(m.loadThreadsCmd(""), m.loadKeysCmd())
	return m
}

func (m Model) liveInbox() bool { return m.inboxBackend != nil }

func (m Model) loadThreadsCmd(query string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		threads, err := backend.LoadThreads(query)
		return threadsLoadedMsg{query: query, threads: threads, err: err}
	}
}

func (m Model) loadKeysCmd() tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		keys, err := backend.Keys()
		return keysLoadedMsg{keys: keys, err: err}
	}
}

func (m Model) setUnreadCmd(id string, unread bool) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		return threadUnreadMsg{id: id, unread: unread, err: backend.SetThreadUnread(id, unread)}
	}
}

func (m Model) mintInviteCmd() tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		invite, err := backend.MintInvite()
		return inviteMintedMsg{invite: invite, err: err}
	}
}

func (m Model) finishThreadsLoaded(msg threadsLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.query != m.query {
		return m, nil
	}
	wasRefresh := m.busy && m.busyWhat == "refresh"
	if wasRefresh {
		m.busy = false
		m.busyWhat = ""
	}
	if msg.err != nil {
		m.toastNow("Couldn't load mail — try :refresh", true)
		return m, m.toastCmd()
	}
	m.threads = msg.threads
	m.clampSelection()
	m.refreshPreview()
	if wasRefresh {
		m.toastNow(fmt.Sprintf("Inbox synced · %d thread%s", len(m.threads), plural(len(m.threads))), false)
		return m, m.toastCmd()
	}
	return m, nil
}

func (m Model) finishThreadUnread(msg threadUnreadMsg) (tea.Model, tea.Cmd) {
	if msg.err == nil {
		return m, nil
	}
	for i := range m.threads {
		if m.threads[i].ID == msg.id {
			m.threads[i].Unread = !msg.unread
			break
		}
	}
	m.toastNow("Couldn't update read state — try again", true)
	return m, m.toastCmd()
}

func (m Model) finishInviteMinted(msg inviteMintedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.modal = modalCommand
		if errors.Is(msg.err, ErrOwnerOnly) {
			m.cmdError = "owner only — ask the server owner for an invite code"
		} else {
			m.cmdError = "couldn't mint an invite code — try again"
		}
		return m, m.cmdInput.Focus()
	}
	m.inviteCode = msg.invite.Code
	m.inviteExpires = msg.invite.Expires
	m.modal = modalInvite
	return m, nil
}

func (m Model) finishKeysLoaded(msg keysLoadedMsg) (tea.Model, tea.Cmd) {
	m.keysLoaded = true
	if msg.err != nil {
		m.keysErr = "couldn't load keys — try :keys again"
		return m, nil
	}
	m.keysErr = ""
	m.sshKeys = msg.keys
	return m, nil
}

// FormatListTime renders a timestamp as a compact inbox age: "now", "20m",
// "2h", "yesterday", "3d", or "Dec 28".
func FormatListTime(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	if d := now.Sub(t); d >= 0 {
		switch {
		case d < time.Minute:
			return "now"
		case d < time.Hour:
			return fmt.Sprintf("%dm", int(d.Minutes()))
		case d < 24*time.Hour:
			return fmt.Sprintf("%dh", int(d.Hours()))
		}
	}
	ty, tm, td := t.Date()
	ny, nm, nd := now.Date()
	today := time.Date(ny, nm, nd, 0, 0, 0, 0, now.Location())
	day := time.Date(ty, tm, td, 0, 0, 0, 0, now.Location())
	days := int(today.Sub(day).Hours() / 24)
	switch {
	case days <= 0:
		return "today"
	case days == 1:
		return "yesterday"
	case days < 7:
		return fmt.Sprintf("%dd", days)
	default:
		return t.Format("Jan 2")
	}
}

// FormatMessageTime renders a message timestamp for the reading pane.
func FormatMessageTime(t time.Time) string {
	return t.Local().Format("Jan 2, 2006 · 15:04")
}
