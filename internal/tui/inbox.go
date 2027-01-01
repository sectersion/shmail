package tui

import (
	"errors"
	"fmt"
	"strings"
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
	// AddKey validates and enrolls a pasted authorized-key line.
	AddKey(authorizedKey string) (SSHKeyInfo, error)
	// RemoveKey deletes one key by id, refusing to remove the last key.
	RemoveKey(keyID string) error
	// RenameKey updates a key's label.
	RenameKey(keyID, label string) error
	// RecoveryCodeCount returns how many unused recovery codes exist.
	RecoveryCodeCount() (int, error)
	// GenerateRecoveryCodes replaces the account's unused codes with a fresh
	// set and returns the plaintext codes once.
	GenerateRecoveryCodes() ([]string, error)
	// MintRecoveryFor creates one owner-minted recovery code for username.
	MintRecoveryFor(username string) (string, error)
	// ListUsers returns every account with key/recovery counts (owner only).
	ListUsers() ([]UserInfo, error)
	// Settings returns the signed-in user's display name and signature.
	Settings() (SettingsInfo, error)
	// SaveSettings validates and stores the signed-in user's profile settings.
	SaveSettings(info SettingsInfo) error
	// Activity returns the signed-in user's recent account activity, newest first.
	Activity() ([]ActivityInfo, error)
	// DeleteAccount permanently deletes the signed-in non-owner account after
	// confirming the username.
	DeleteAccount(confirm string) error
	// Send stores and delivers a validated message from the signed-in user.
	// On a delivery failure the returned outcome still carries the stored
	// message id so the draft can be retried in place.
	Send(req SendRequest) (SendOutcome, error)
	// Retry resends a failed outbound message by its stored id.
	Retry(messageID string) (SendOutcome, error)
	// BlockSender adds or removes addr from the signed-in user's blocked list.
	BlockSender(addr string, blocked bool) error
	// MarkAllRead clears every unread count for the signed-in user.
	MarkAllRead() error
	// SaveDraft creates or updates a compose draft.
	SaveDraft(d DraftInfo) (DraftInfo, error)
	// ListDrafts returns the user's saved drafts, newest first.
	ListDrafts() ([]DraftInfo, error)
	// DeleteDraft removes a saved draft by its id.
	DeleteDraft(id string) error
	// SetThreadSpam marks or unmarks a conversation as spam.
	SetThreadSpam(id string, spam bool) error
	// AllowSender adds or removes an address or domain from the allowlist.
	AllowSender(addr string, allow bool) error
	// SpamCount returns how many hidden spam threads the account has.
	SpamCount() (int, error)
	// Rules returns the account's allowlist and blocklist entries.
	Rules() (allowed, blocked []string, err error)
	// DeleteThread permanently deletes a conversation owned by the account.
	DeleteThread(id string) error
}

// SearchStore persists recent search queries and named saved searches for an
// account. Backends that don't support saved searches simply omit it.
type SearchStore interface {
	SearchHistory() ([]string, error)
	RecordSearch(query string) error
	SavedSearches() ([]SavedSearchInfo, error)
	SaveSearch(name, query string) error
	DeleteSavedSearch(name string) error
}

// SavedSearchInfo is a named search query shown in the saved searches modal.
type SavedSearchInfo struct {
	Name  string
	Query string
}

// MessageReadStore persists per-message read markers for backends that
// support message-level unread state.
type MessageReadStore interface {
	SetMessageUnread(threadID, messageID string, unread bool) error
}

// ScheduledMessageInfo is one pending scheduled outbound message.
type ScheduledMessageInfo struct {
	ID       string
	ThreadID string
	To       string
	Subject  string
	SendAt   time.Time
	Attempts int
}

// ScheduleStore adds scheduled send management for backends that support it.
type ScheduleStore interface {
	ScheduleSend(req SendRequest, sendAt time.Time) (SendOutcome, error)
	Scheduled() ([]ScheduledMessageInfo, error)
	CancelScheduled(messageID string) error
	Reschedule(messageID string, sendAt time.Time) error
}

// TemplateStore persists reusable compose bodies for an account. Backends
// without template support simply omit it.
type TemplateStore interface {
	ComposeTemplates() ([]ComposeTemplateInfo, error)
	SaveComposeTemplate(name, body string) error
	DeleteComposeTemplate(name string) error
}

// ComposeTemplateInfo is one reusable compose body.
type ComposeTemplateInfo struct {
	Name string
	Body string
}

// SessionStore exposes live SSH sessions for the account and lets the TUI
// disconnect another session owned by the same account.
type SessionStore interface {
	Sessions() ([]SessionInfo, error)
	RevokeSession(id string) error
}

// DraftHistoryStore exposes previous draft versions and restore/delete
// actions. Backends without draft history simply omit it.
type DraftHistoryStore interface {
	DraftRevisions(draftID string) ([]DraftRevisionInfo, error)
	RestoreDraftRevision(draftID, revisionID string) (DraftInfo, error)
	DeleteDraftRevision(draftID, revisionID string) error
}

// DraftRevisionInfo is one saved snapshot of a draft.
type DraftRevisionInfo struct {
	ID       string
	DraftID  string
	Mode     string
	ThreadID string
	To       string
	CC       string
	BCC      string
	Subject  string
	Body     string
	SavedAt  time.Time
}

// SessionInfo is one live SSH session in the sessions modal.
type SessionInfo struct {
	ID          string
	Remote      string
	Fingerprint string
	Channel     string
	Away        string
	ConnectedAt time.Time
	LastActive  time.Time
	Idle        bool
	IdleFor     time.Duration
	Current     bool
}

// DraftInfo is a saved compose draft.
type DraftInfo struct {
	ID       string
	Mode     string
	ThreadID string
	To       string
	CC       string
	BCC      string
	Subject  string
	Body     string
	Updated  time.Time
}

// SendRequest is a validated outbound message handed to the mail backend.
type SendRequest struct {
	Mode     string // "new", "reply", "reply-all", or "forward"
	ThreadID string
	To       string
	CC       string
	BCC      string
	Subject  string
	Body     string
}

// SendOutcome identifies the stored message after a send or retry.
type SendOutcome struct {
	MessageID string
	ThreadID  string
	To        string
	Queued    bool
}

// InviteInfo is a freshly minted invite code and when it stops working.
type InviteInfo struct {
	Code    string
	Expires time.Time
}

// SSHKeyInfo is one public key on the signed-in account.
type SSHKeyInfo struct {
	ID          string
	Label       string
	Type        string
	Fingerprint string
	Added       time.Time
	LastUsed    time.Time
	Current     bool
}

// UserInfo is an account row for the owner's :users list.
type UserInfo struct {
	Username      string
	IsOwner       bool
	CreatedAt     time.Time
	KeyCount      int
	RecoveryCount int
}

// SettingsInfo is the signed-in user's display name, mail signature, and
// IANA timezone (empty means server local time).
type SettingsInfo struct {
	DisplayName      string
	Signature        string
	Timezone         string
	Theme            string
	NotificationsOff bool
	DirectoryHidden  bool
}

// ActivityInfo is one account security/activity log entry.
type ActivityInfo struct {
	Kind   string
	Detail string
	Actor  string
	At     time.Time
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

type messageUnreadMsg struct {
	threadID  string
	messageID string
	unread    bool
	err       error
}

type inviteMintedMsg struct {
	invite InviteInfo
	err    error
}

type inviteTickMsg struct {
	seq int
}

func inviteTickCmd(seq int) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		return inviteTickMsg{seq: seq}
	})
}

type keysLoadedMsg struct {
	keys          []SSHKeyInfo
	recoveryCount int
	err           error
}

type keyAddedMsg struct {
	key SSHKeyInfo
	err error
}

type keyRemovedMsg struct {
	label string
	err   error
}

type keyRenamedMsg struct {
	label string
	err   error
}

type recoveryCodesMsg struct {
	codes []string
	err   error
}

type recoveryMintedMsg struct {
	username string
	code     string
	err      error
}

type usersLoadedMsg struct {
	users []UserInfo
	err   error
}

type settingsLoadedMsg struct {
	settings SettingsInfo
	err      error
}

type settingsSavedMsg struct {
	settings SettingsInfo
	err      error
}

type activityLoadedMsg struct {
	events []ActivityInfo
	err    error
}

type accountDeletedMsg struct {
	err error
}

type blockResultMsg struct {
	addr    string
	blocked bool
	err     error
}

type markAllReadMsg struct {
	err error
}

type draftTickMsg struct {
	seq int
}

type draftSavedMsg struct {
	seq    int
	draft  DraftInfo
	err    error
	closed bool
}

type draftsLoadedMsg struct {
	drafts []DraftInfo
	err    error
}

type draftDeletedMsg struct {
	id  string
	err error
}

type spamResultMsg struct {
	id   string
	spam bool
	err  error
}

type spamTrainedMsg struct {
	id  string
	err error
}

type threadDeletedMsg struct {
	id   string
	spam bool
	err  error
}

type allowResultMsg struct {
	addr  string
	allow bool
	err   error
}

type spamCountMsg struct {
	count int
	err   error
}

type rulesLoadedMsg struct {
	allowed []string
	blocked []string
	err     error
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
	switch strings.ToLower(strings.TrimSpace(account.Theme)) {
	case "light":
		m.applyPalette(false)
	case "dark":
		m.applyPalette(true)
	}
	m.inboxBackend = backend
	if p, ok := backend.(interface{ Port() string }); ok {
		m.sshPortValue = p.Port()
	}
	m.hyperlinks = true
	if cb, ok := backend.(ChatBackend); ok {
		m.chatBackend = cb
	}
	m.selected = 0
	m.query = ""
	m.initCmd = tea.Batch(m.loadThreadsCmd(""), m.loadKeysCmd(), m.loadSpamCountCmd(), pollTickCmd())
	return m
}

func (m Model) liveInbox() bool { return m.inboxBackend != nil }

// queryForBackend prefixes is:spam while the spam filter is toggled on so the
// same search and reload paths work for both views.
func (m Model) queryForBackend(query string) string {
	if !m.spamView {
		return query
	}
	if strings.Contains(strings.ToLower(query), "is:spam") {
		return query
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return "is:spam"
	}
	return "is:spam " + q
}

func (m Model) loadThreadsCmd(query string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	q := m.queryForBackend(query)
	return func() tea.Msg {
		threads, err := backend.LoadThreads(q)
		return threadsLoadedMsg{query: q, threads: threads, err: err}
	}
}

// reloadThreadsCmd reloads the timeline while keeping the selected thread.
func (m Model) reloadThreadsCmd(query string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	q := m.queryForBackend(query)
	return func() tea.Msg {
		threads, err := backend.LoadThreads(q)
		return threadsLoadedMsg{query: q, threads: threads, keepSel: true, err: err}
	}
}

// pollThreadsCmd reloads the timeline silently for the 15-second poll.
func (m Model) pollThreadsCmd(query string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	q := m.queryForBackend(query)
	return func() tea.Msg {
		threads, err := backend.LoadThreads(q)
		return threadsLoadedMsg{query: q, threads: threads, poll: true, keepSel: true, err: err}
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
		count, _ := backend.RecoveryCodeCount()
		return keysLoadedMsg{keys: keys, recoveryCount: count, err: err}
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

func (m Model) setMessageUnreadCmd(threadID, messageID string, unread bool) tea.Cmd {
	store, ok := m.inboxBackend.(MessageReadStore)
	if !ok {
		return nil
	}
	return func() tea.Msg {
		return messageUnreadMsg{threadID: threadID, messageID: messageID, unread: unread, err: store.SetMessageUnread(threadID, messageID, unread)}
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

func draftTickCmd(seq int) tea.Cmd {
	return tea.Tick(900*time.Millisecond, func(time.Time) tea.Msg {
		return draftTickMsg{seq: seq}
	})
}

func (m Model) saveDraftCmd(closed bool) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	draft := composeDraftInfo(m.compose)
	seq := m.draftSeq
	return func() tea.Msg {
		saved, err := backend.SaveDraft(draft)
		return draftSavedMsg{seq: seq, draft: saved, err: err, closed: closed}
	}
}

func (m Model) finishDraftSaved(msg draftSavedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		if msg.closed {
			m.toastNow("Couldn't save draft", true)
			return m, m.toastCmd()
		}
		return m, nil
	}
	if m.modal == modalCompose && msg.seq == m.draftSeq {
		m.compose.draftID = msg.draft.ID
	}
	if msg.closed {
		m.toastNow("Draft saved — :drafts to resume", false)
		return m, m.toastCmd()
	}
	return m, nil
}

func (m Model) loadDraftsCmd() tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		drafts, err := backend.ListDrafts()
		return draftsLoadedMsg{drafts: drafts, err: err}
	}
}

func (m Model) finishDraftsLoaded(msg draftsLoadedMsg) (tea.Model, tea.Cmd) {
	m.draftsLoaded = true
	if msg.err != nil {
		m.draftsErr = "couldn't load drafts — try :drafts again"
		return m, nil
	}
	m.draftsErr = ""
	m.drafts = msg.drafts
	m.clampDraftSelection()
	return m, nil
}

func (m *Model) clampDraftSelection() {
	if len(m.drafts) == 0 {
		m.draftSel = 0
		return
	}
	if m.draftSel >= len(m.drafts) {
		m.draftSel = len(m.drafts) - 1
	}
	if m.draftSel < 0 {
		m.draftSel = 0
	}
}

func (m Model) deleteDraftCmd(id string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		return draftDeletedMsg{id: id, err: backend.DeleteDraft(id)}
	}
}

func (m Model) finishDraftDeleted(msg draftDeletedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow("Couldn't delete that draft — try again", true)
		return m, m.toastCmd()
	}
	for i, d := range m.drafts {
		if d.ID == msg.id {
			m.drafts = append(m.drafts[:i], m.drafts[i+1:]...)
			break
		}
	}
	m.clampDraftSelection()
	m.toastNow("Draft deleted", false)
	return m, m.toastCmd()
}

func (m Model) updateDraftsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.modal = modalNone
	case "up", "k":
		if m.draftSel > 0 {
			m.draftSel--
		}
	case "down", "j":
		if m.draftSel < len(m.drafts)-1 {
			m.draftSel++
		}
	case "enter":
		if len(m.drafts) == 0 {
			return m, nil
		}
		m.clampDraftSelection()
		d := m.drafts[m.draftSel]
		m.modal = modalNone
		return m, m.openComposeDraft(d)
	case "h":
		if len(m.drafts) == 0 || !m.liveInbox() {
			return m, nil
		}
		if _, ok := m.draftHistoryStore(); !ok {
			m.toastNow("Draft history is unavailable", true)
			return m, m.toastCmd()
		}
		m.clampDraftSelection()
		m.draftHistoryDraftID = m.drafts[m.draftSel].ID
		m.draftHistory = nil
		m.draftHistorySel = 0
		m.draftHistoryErr = ""
		m.draftHistoryLoaded = false
		m.modal = modalDraftHistory
		if cmd := m.loadDraftHistoryCmd(m.draftHistoryDraftID); cmd != nil {
			return m, cmd
		}
		m.draftHistoryLoaded = true
		return m, nil
	case "d", "delete":
		if len(m.drafts) == 0 || !m.liveInbox() {
			return m, nil
		}
		m.clampDraftSelection()
		id := m.drafts[m.draftSel].ID
		return m, m.deleteDraftCmd(id)
	}
	return m, nil
}

func (m Model) loadSpamCountCmd() tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		n, err := backend.SpamCount()
		return spamCountMsg{count: n, err: err}
	}
}

func (m Model) finishSpamCount(msg spamCountMsg) (tea.Model, tea.Cmd) {
	if msg.err == nil {
		m.spamCount = msg.count
	}
	return m, nil
}

func (m Model) loadRulesCmd() tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		allowed, blocked, err := backend.Rules()
		return rulesLoadedMsg{allowed: allowed, blocked: blocked, err: err}
	}
}

func (m Model) finishRulesLoaded(msg rulesLoadedMsg) (tea.Model, tea.Cmd) {
	m.rulesLoaded = true
	if msg.err != nil {
		m.rulesErr = "couldn't load rules — try :rules again"
		return m, nil
	}
	m.rulesErr = ""
	m.rulesAllowed = msg.allowed
	m.rulesBlocked = msg.blocked
	return m, nil
}

func (m Model) setSpamCmd(id string, spam bool) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		return spamResultMsg{id: id, spam: spam, err: backend.SetThreadSpam(id, spam)}
	}
}

func (m Model) finishSpamResult(msg spamResultMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow(msg.err.Error(), true)
		return m, m.toastCmd()
	}
	if msg.spam {
		m.toastNow("Marked as spam — :spam-view to review, :not-spam to restore", false)
	} else {
		m.toastNow("Restored to inbox", false)
	}
	m.previewFor = ""
	return m, tea.Batch(m.reloadThreadsCmd(m.query), m.loadSpamCountCmd(), m.toastCmd())
}

func (m Model) toggleSpamView() (tea.Model, tea.Cmd) {
	m.spamView = !m.spamView
	m.deleteThreadID = ""
	m.selected = 0
	m.previewFor = ""
	m.clampSelection()
	m.refreshPreview()
	if m.liveInbox() {
		return m, m.reloadThreadsCmd(m.query)
	}
	if m.spamView {
		m.toastNow("Spam view", false)
	} else {
		m.toastNow("Inbox", false)
	}
	return m, m.toastCmd()
}

func (m Model) markSelectedSpam(spam bool) (tea.Model, tea.Cmd) {
	m.deleteThreadID = ""
	i := m.selectedThreadIdx()
	if i < 0 {
		m.toastNow("No conversation selected", true)
		return m, m.toastCmd()
	}
	t := m.threads[i]
	if t.IsSpam == spam {
		if spam {
			m.toastNow("Already marked as spam", false)
		} else {
			m.toastNow("Already in the inbox", false)
		}
		return m, m.toastCmd()
	}
	if !m.liveInbox() {
		m.threads[i].IsSpam = spam
		m.spamCount = 0
		for _, t := range m.threads {
			if t.IsSpam {
				m.spamCount++
			}
		}
		m.previewFor = ""
		m.clampSelection()
		m.refreshPreview()
		if spam {
			m.toastNow("Marked as spam", false)
		} else {
			m.toastNow("Restored to inbox", false)
		}
		return m, m.toastCmd()
	}
	return m, m.setSpamCmd(t.ID, spam)
}

func (m Model) allowSenderCmd(addr string, allow bool) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		return allowResultMsg{addr: addr, allow: allow, err: backend.AllowSender(addr, allow)}
	}
}

func (m Model) allowSender(addr string, allow bool) (tea.Model, tea.Cmd) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		if i := m.selectedThreadIdx(); i >= 0 {
			t := m.threads[i]
			if t.IsSent() {
				m.toastNow("Select an incoming thread or pass an address", true)
				return m, m.toastCmd()
			}
			addr = t.FromEmail
		}
	}
	if addr == "" {
		m.toastNow("Select an incoming thread or pass an address", true)
		return m, m.toastCmd()
	}
	if !m.liveInbox() {
		m.rulesAllowed = updateRuleList(m.rulesAllowed, addr, allow)
		if allow {
			m.toastNow("Allowed "+addr, false)
		} else {
			m.toastNow("Removed "+addr+" from allowlist", false)
		}
		return m, m.toastCmd()
	}
	return m, m.allowSenderCmd(addr, allow)
}

func updateRuleList(items []string, addr string, add bool) []string {
	addr = strings.TrimSpace(addr)
	if add {
		for _, item := range items {
			if strings.EqualFold(item, addr) {
				return items
			}
		}
		return append(items, addr)
	}
	out := items[:0]
	for _, item := range items {
		if !strings.EqualFold(item, addr) {
			out = append(out, item)
		}
	}
	return out
}

func (m Model) finishAllowResult(msg allowResultMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow(msg.err.Error(), true)
		return m, m.toastCmd()
	}
	if msg.allow {
		m.toastNow("Allowed "+msg.addr+" — future mail skips the spam filter", false)
	} else {
		m.toastNow("Removed "+msg.addr+" from the allowlist", false)
	}
	if m.modal == modalRules {
		m.rulesLoaded = false
		m.clampRulesSelection()
		return m, tea.Batch(m.toastCmd(), m.loadRulesCmd())
	}
	return m, m.toastCmd()
}

func (m Model) blockSenderCmd(addr string, blocked bool) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		return blockResultMsg{addr: addr, blocked: blocked, err: backend.BlockSender(addr, blocked)}
	}
}

// blockSender blocks or unblocks addr, defaulting to the selected incoming
// thread's sender when addr is empty.
func (m Model) blockSender(addr string, blocked bool) (tea.Model, tea.Cmd) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		if i := m.selectedThreadIdx(); i >= 0 {
			t := m.threads[i]
			if t.IsSent() {
				m.toastNow("Select an incoming thread or pass an address", true)
				return m, m.toastCmd()
			}
			addr = t.FromEmail
		}
	}
	if addr == "" {
		m.toastNow("Select an incoming thread or pass an address", true)
		return m, m.toastCmd()
	}
	if !m.liveInbox() {
		m.rulesBlocked = updateRuleList(m.rulesBlocked, addr, blocked)
		if blocked {
			m.toastNow("Blocked "+addr, false)
		} else {
			m.toastNow("Unblocked "+addr, false)
		}
		return m, m.toastCmd()
	}
	return m, m.blockSenderCmd(addr, blocked)
}

func (m Model) markAllRead() (tea.Model, tea.Cmd) {
	if !m.liveInbox() {
		for i := range m.threads {
			applyThreadReadState(&m.threads[i], false)
		}
		m.refreshPreview()
		m.toastNow("All conversations marked read", false)
		return m, m.toastCmd()
	}
	backend := m.inboxBackend
	return m, func() tea.Msg {
		return markAllReadMsg{err: backend.MarkAllRead()}
	}
}

func (m Model) finishMarkAllRead(msg markAllReadMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow("Couldn't mark everything read — try again", true)
		return m, m.toastCmd()
	}
	for i := range m.threads {
		applyThreadReadState(&m.threads[i], false)
	}
	m.refreshPreview()
	m.toastNow("All conversations marked read", false)
	return m, m.toastCmd()
}

func (m *Model) scrollPreviewToFirstUnread(t Thread) {
	for i, msg := range t.Messages {
		if msg.Unread && i < len(m.previewMsgLines) {
			m.viewport.SetYOffset(m.previewMsgLines[i])
			return
		}
	}
}

func (m *Model) jumpNextUnread() tea.Cmd {
	idx := m.visibleIdx()
	if len(idx) == 0 {
		return nil
	}
	for off := 1; off <= len(idx); off++ {
		pos := (m.selected + off) % len(idx)
		if m.threads[idx[pos]].Unread {
			m.selected = pos
			m.focus = focusList
			m.refreshPreview()
			m.scrollPreviewToFirstUnread(m.threads[idx[pos]])
			return nil
		}
	}
	m.toastNow("No unread conversations", false)
	return m.toastCmd()
}

// jumpFirstUnread selects the first unread conversation from the top and
// scrolls its preview to the first unread message.
func (m *Model) jumpFirstUnread() tea.Cmd {
	idx := m.visibleIdx()
	for pos, ti := range idx {
		if m.threads[ti].Unread {
			m.selected = pos
			m.focus = focusList
			m.refreshPreview()
			m.scrollPreviewToFirstUnread(m.threads[ti])
			return nil
		}
	}
	m.toastNow("No unread conversations", false)
	return m.toastCmd()
}

func (m Model) openContacts() (tea.Model, tea.Cmd) {
	m.contacts = contactsFromThreads(m.threads, m.account.Email)
	m.modal = modalContacts
	return m, nil
}

func (m Model) finishBlockResult(msg blockResultMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow(msg.err.Error(), true)
		return m, m.toastCmd()
	}
	if msg.blocked {
		m.toastNow("Blocked "+msg.addr+" — future mail from them is ignored", false)
	} else {
		m.toastNow("Unblocked "+msg.addr, false)
	}
	if m.modal == modalRules {
		m.rulesLoaded = false
		m.clampRulesSelection()
		return m, tea.Batch(m.toastCmd(), m.loadRulesCmd())
	}
	return m, m.toastCmd()
}

func (m Model) trainSpamCmd(id string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		return spamTrainedMsg{id: id, err: backend.SetThreadSpam(id, true)}
	}
}

func (m Model) trainSelectedSpam() (tea.Model, tea.Cmd) {
	i := m.selectedThreadIdx()
	if i < 0 {
		m.toastNow("No spam conversation selected", true)
		return m, m.toastCmd()
	}
	t := m.threads[i]
	if !t.IsSpam {
		m.toastNow("Only spam conversations can be trained as spam", true)
		return m, m.toastCmd()
	}
	if !m.liveInbox() {
		m.toastNow("Trained classifier on this spam", false)
		return m, m.toastCmd()
	}
	return m, m.trainSpamCmd(t.ID)
}

func (m Model) finishSpamTrained(msg spamTrainedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow(msg.err.Error(), true)
		return m, m.toastCmd()
	}
	m.toastNow("Trained classifier on this spam", false)
	return m, m.toastCmd()
}

func (m Model) deleteThreadCmd(id string, spam bool) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		return threadDeletedMsg{id: id, spam: spam, err: backend.DeleteThread(id)}
	}
}

func (m Model) deleteSelectedThread() (tea.Model, tea.Cmd) {
	i := m.selectedThreadIdx()
	if i < 0 {
		m.toastNow("No conversation selected", true)
		return m, m.toastCmd()
	}
	t := m.threads[i]
	if m.spamView && !t.IsSpam {
		m.toastNow("Only spam conversations can be deleted here", true)
		return m, m.toastCmd()
	}
	if m.deleteThreadID != t.ID {
		m.deleteThreadID = t.ID
		if m.spamView || t.IsSpam {
			m.toastNow("Press d again to permanently delete this spam", false)
		} else {
			m.toastNow("Press d again to permanently delete this conversation", false)
		}
		return m, m.toastCmd()
	}
	m.deleteThreadID = ""
	spam := m.spamView || t.IsSpam
	if !m.liveInbox() {
		out := m.threads[:0]
		for _, th := range m.threads {
			if th.ID != t.ID {
				out = append(out, th)
			}
		}
		m.threads = out
		if t.IsSpam && m.spamCount > 0 {
			m.spamCount--
		}
		m.focus = focusList
		m.clampSelection()
		m.previewFor = ""
		m.refreshPreview()
		if spam {
			m.toastNow("Deleted spam conversation", false)
		} else {
			m.toastNow("Deleted conversation", false)
		}
		return m, m.toastCmd()
	}
	return m, m.deleteThreadCmd(t.ID, spam)
}

func (m Model) finishThreadDeleted(msg threadDeletedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.deleteThreadID = ""
		m.toastNow(msg.err.Error(), true)
		return m, m.toastCmd()
	}
	out := m.threads[:0]
	for _, th := range m.threads {
		if th.ID != msg.id {
			out = append(out, th)
		}
	}
	m.threads = out
	if msg.spam && m.spamCount > 0 {
		m.spamCount--
	}
	m.deleteThreadID = ""
	m.focus = focusList
	m.clampSelection()
	m.previewFor = ""
	m.refreshPreview()
	if msg.spam {
		m.toastNow("Deleted spam conversation", false)
	} else {
		m.toastNow("Deleted conversation", false)
	}
	return m, tea.Batch(m.reloadThreadsCmd(m.query), m.loadSpamCountCmd(), m.toastCmd())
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
		} else if msg.outcome.Queued {
			m.toastNow("Queued to "+to+" — retrying automatically", false)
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
			cs.retryCC = msg.req.CC
			cs.retryBCC = msg.req.BCC
			cs.retrySubject = msg.req.Subject
			cs.retryBody = msg.req.Body
		} else if msg.retry {
			// The stored message is no longer retryable; the next ctrl+d
			// sends the draft as a fresh message.
			cs.retryID, cs.retryTo, cs.retryCC, cs.retryBCC, cs.retrySubject, cs.retryBody = "", "", "", "", "", ""
		}
		return m, m.reloadThreadsCmd(m.query)
	}
	draftID := m.compose.draftID
	m.modal = modalNone
	m.compose = composeState{}
	var delCmd tea.Cmd
	if draftID != "" && m.liveInbox() {
		delCmd = m.deleteDraftCmd(draftID)
	}
	if msg.outcome.Queued {
		m.toastNow("Queued to "+to+" — retrying automatically", false)
	} else {
		m.toastNow("Sent to "+to, false)
	}
	if msg.req.Mode == "new" || msg.req.Mode == "forward" {
		m.query = ""
		m.searchInput.SetValue("")
		m.selected = 0
		m.selectNewest = true
		m.previewFor = ""
		return m, tea.Batch(m.reloadThreadsCmd(""), delCmd, m.toastCmd())
	}
	return m, tea.Batch(m.reloadThreadsCmd(m.query), delCmd, m.toastCmd())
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
	if msg.query != m.queryForBackend(m.query) {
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
	var notifyCmd tea.Cmd
	if m.liveInbox() && msg.query == "" && !m.spamView {
		total := 0
		for _, t := range m.threads {
			if t.Unread {
				total++
			}
		}
		notifyCmd = m.mailUnreadNotification(total)
	}
	if wasRefresh {
		m.toastNow(fmt.Sprintf("Inbox synced · %d thread%s", len(m.threads), plural(len(m.threads))), false)
		if notifyCmd != nil {
			return m, tea.Batch(m.toastCmd(), notifyCmd)
		}
		return m, m.toastCmd()
	}
	return m, notifyCmd
}

func (m Model) finishThreadUnread(msg threadUnreadMsg) (tea.Model, tea.Cmd) {
	if msg.err == nil {
		return m, nil
	}
	for i := range m.threads {
		if m.threads[i].ID == msg.id {
			applyThreadReadState(&m.threads[i], !msg.unread)
			break
		}
	}
	m.refreshPreview()
	m.toastNow("Couldn't update read state — try again", true)
	return m, m.toastCmd()
}

func (m Model) finishMessageUnread(msg messageUnreadMsg) (tea.Model, tea.Cmd) {
	if msg.err == nil {
		return m, nil
	}
	for i := range m.threads {
		if m.threads[i].ID != msg.threadID {
			continue
		}
		t := &m.threads[i]
		for j := range t.Messages {
			if t.Messages[j].ID == msg.messageID {
				t.Messages[j].Unread = !msg.unread
				break
			}
		}
		t.UnreadCount = countUnreadMessages(*t)
		t.Unread = t.UnreadCount > 0
		break
	}
	m.refreshPreview()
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
	m.inviteSeq++
	m.modal = modalInvite
	return m, inviteTickCmd(m.inviteSeq)
}

func (m Model) finishKeysLoaded(msg keysLoadedMsg) (tea.Model, tea.Cmd) {
	m.keysLoaded = true
	m.recoveryCount = msg.recoveryCount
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
	return FormatListTimeIn(t, now, time.Local)
}

// FormatListTimeIn is FormatListTime in an explicit location (nil falls back
// to the server's local timezone).
func FormatListTimeIn(t, now time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	t, now = t.In(loc), now.In(loc)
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
	return FormatMessageTimeIn(t, time.Local)
}

// FormatMessageTimeIn renders a message timestamp in an explicit location.
func FormatMessageTimeIn(t time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	return t.In(loc).Format("Jan 2, 2006 · 15:04")
}
