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
	// Send stores and delivers a validated message from the signed-in user.
	// On a delivery failure the returned outcome still carries the stored
	// message id so the draft can be retried in place.
	Send(req SendRequest) (SendOutcome, error)
	// Retry resends a failed outbound message by its stored id.
	Retry(messageID string) (SendOutcome, error)
}

// SendRequest is a validated outbound message handed to the mail backend.
type SendRequest struct {
	Mode     string // "new" or "reply"
	ThreadID string
	To       string
	Subject  string
	Body     string
}

// SendOutcome identifies the stored message after a send or retry.
type SendOutcome struct {
	MessageID string
	ThreadID  string
	To        string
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
	poll    bool
	keepSel bool
	err     error
}

type pollTickMsg struct{}

const pollInterval = 15 * time.Second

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

type sendResultMsg struct {
	req     SendRequest
	retry   bool
	fromCmd bool
	outcome SendOutcome
	err     error
}

// NewInboxSession builds a signed-in inbox backed by a live mail service.
func NewInboxSession(account Account, backend InboxBackend) Model {
	m := NewLab()
	m.threads = nil
	m.account = account
	m.inboxBackend = backend
	m.selected = 0
	m.query = ""
	m.initCmd = tea.Batch(m.loadThreadsCmd(""), m.loadKeysCmd(), pollTickCmd())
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

// reloadThreadsCmd reloads the timeline while keeping the selected thread.
func (m Model) reloadThreadsCmd(query string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		threads, err := backend.LoadThreads(query)
		return threadsLoadedMsg{query: query, threads: threads, keepSel: true, err: err}
	}
}

// pollThreadsCmd reloads the timeline silently for the 15-second poll.
func (m Model) pollThreadsCmd(query string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		threads, err := backend.LoadThreads(query)
		return threadsLoadedMsg{query: query, threads: threads, poll: true, keepSel: true, err: err}
	}
}

func pollTickCmd() tea.Cmd {
	return tea.Tick(pollInterval, func(time.Time) tea.Msg {
		return pollTickMsg{}
	})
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

// sendMailCmd sends req, or retries the stored message retryID when non-empty.
func (m Model) sendMailCmd(req SendRequest, retryID string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		var (
			out SendOutcome
			err error
		)
		if retryID != "" {
			out, err = backend.Retry(retryID)
		} else {
			out, err = backend.Send(req)
		}
		return sendResultMsg{req: req, retry: retryID != "", outcome: out, err: err}
	}
}

// retryMailCmd retries a failed message from the command palette.
func (m Model) retryMailCmd(messageID string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		out, err := backend.Retry(messageID)
		return sendResultMsg{retry: true, fromCmd: true, outcome: out, err: err}
	}
}

func (m Model) finishSendResult(msg sendResultMsg) (tea.Model, tea.Cmd) {
	m.busy = false
	m.busyWhat = ""
	to := msg.outcome.To
	if to == "" {
		to = msg.req.To
	}
	if msg.fromCmd {
		if msg.err != nil {
			m.toastNow(msg.err.Error(), true)
		} else {
			m.toastNow("Sent to "+to, false)
		}
		return m, tea.Batch(m.reloadThreadsCmd(m.query), m.toastCmd())
	}
	cs := &m.compose
	if msg.err != nil {
		cs.sending = false
		cs.err = msg.err.Error()
		if msg.outcome.MessageID != "" {
			cs.retryID = msg.outcome.MessageID
			cs.retryTo = msg.req.To
			cs.retrySubject = msg.req.Subject
			cs.retryBody = msg.req.Body
		} else if msg.retry {
			// The stored message is no longer retryable; the next ctrl+d
			// sends the draft as a fresh message.
			cs.retryID, cs.retryTo, cs.retrySubject, cs.retryBody = "", "", "", ""
		}
		return m, m.reloadThreadsCmd(m.query)
	}
	m.modal = modalNone
	m.compose = composeState{}
	m.toastNow("Sent to "+to, false)
	if msg.req.Mode == "new" {
		m.query = ""
		m.searchInput.SetValue("")
		m.selected = 0
		m.selectNewest = true
		m.previewFor = ""
		return m, tea.Batch(m.reloadThreadsCmd(""), m.toastCmd())
	}
	return m, tea.Batch(m.reloadThreadsCmd(m.query), m.toastCmd())
}

// selectedFailedMessage locates the newest failed message in the selected
// thread, returning (-1, -1) when there is none.
func (m Model) selectedFailedMessage() (int, int) {
	i := m.selectedThreadIdx()
	if i < 0 {
		return -1, -1
	}
	msgs := m.threads[i].Messages
	for j := len(msgs) - 1; j >= 0; j-- {
		if msgs[j].Status == "failed" {
			return i, j
		}
	}
	return -1, -1
}

// retrySelectedFailed resends the last failed message in the selected thread.
func (m Model) retrySelectedFailed() (tea.Model, tea.Cmd) {
	ti, mi := m.selectedFailedMessage()
	if ti < 0 || m.threads[ti].Messages[mi].ID == "" || !m.liveInbox() {
		m.toastNow("No failed message in this thread", true)
		return m, m.toastCmd()
	}
	msg := &m.threads[ti].Messages[mi]
	id := msg.ID
	msg.Status = "queued"
	msg.Error = ""
	m.busy = true
	m.busyWhat = "retry"
	m.refreshPreview()
	return m, tea.Batch(m.spinner.Tick, m.retryMailCmd(id))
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
		if msg.poll {
			return m, nil
		}
		m.toastNow("Couldn't load mail — try :refresh", true)
		return m, m.toastCmd()
	}
	prevID := ""
	if msg.keepSel && !m.selectNewest {
		if i := m.selectedThreadIdx(); i >= 0 {
			prevID = m.threads[i].ID
		}
	}
	m.selectNewest = false
	m.threads = msg.threads
	if prevID != "" {
		for j, ti := range m.visibleIdx() {
			if m.threads[ti].ID == prevID {
				m.selected = j
				break
			}
		}
	}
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
