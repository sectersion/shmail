package tui

import (
	"fmt"
	"image/color"
	"regexp"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/sectersion/shmail/internal/mail"
)

type screen int

const (
	screenInbox screen = iota
	screenRegister
	screenRecover
	screenChat
)

type modalKind int

const (
	modalNone modalKind = iota
	modalHelp
	modalKeys
	modalInvite
	modalCompose
	modalCommand
	modalRaw
	modalContacts
	modalDrafts
	modalRules
	modalDisconnected
	modalKeyAdd
	modalRecovery
	modalUsers
	modalSettings
	modalActivity
	modalDeleteAccount
	modalSavedSearches
	modalTemplates
	modalSessions
	modalDraftHistory
	modalSchedule
	modalScheduled
	modalAudit
)

type focusKind int

const (
	focusList focusKind = iota
	focusPreview
)

// Model is the shmail TUI: real Bubble Tea / Bubbles components, driven by
// fake data in the UI lab or by a live InboxBackend in a signed-in session.
type Model struct {
	styles Styles
	dark   bool
	keys   KeyMap
	help   help.Model

	width, height int
	ready         bool

	screen screen
	focus  focusKind

	account        Account
	threads        []Thread
	selected       int
	selectNewest   bool
	query          string
	spamView       bool
	deleteThreadID string
	spamCount      int
	showQuotes     bool

	modal modalKind

	viewport        viewport.Model
	previewFor      string
	previewMsgLines []int

	searching     bool
	searchInput   textinput.Model
	searchHistory []string
	searchHistIdx int
	savedSearches []SavedSearchInfo
	savedHistory  []string
	savedLoaded   bool
	savedErr      string
	savedSel      int

	templates             []ComposeTemplateInfo
	templateSel           int
	templatesLoaded       bool
	templatesErr          string
	templateReturnCompose bool

	sessions       []SessionInfo
	sessionKeys    []SSHKeyInfo
	sessionsLoaded bool
	sessionsErr    string
	sessionSel     int

	draftHistory        []DraftRevisionInfo
	draftHistoryDraftID string
	draftHistorySel     int
	draftHistoryLoaded  bool
	draftHistoryErr     string
	cmdInput            textinput.Model
	cmdHistory          []string
	cmdHistIdx          int
	cmdSel              int
	cmdError            string
	inviteCode          string
	inviteExpires       time.Time
	inviteSeq           int
	rawText             string
	rawPretty           bool
	rawScroll           int
	contacts            []Contact
	draftSeq            int
	drafts              []DraftInfo
	draftSel            int
	draftsLoaded        bool
	draftsErr           string
	scheduled           []ScheduledMessageInfo
	scheduledSel        int
	scheduledLoaded     bool
	scheduledErr        string
	scheduleInput       textinput.Model
	scheduleErr         string
	schedulePromptFor   string
	scheduleFromList    bool
	rulesAllowed        []string
	rulesBlocked        []string
	rulesLoaded         bool
	rulesErr            string
	rulesSel            int
	rulesAdding         bool
	rulesAddBlock       bool
	rulesAddErr         string
	rulesInput          textinput.Model

	sshKeys           []SSHKeyInfo
	keysLoaded        bool
	keysErr           string
	recoveryCount     int
	keyInput          textinput.Model
	keyErr            string
	keyBusy           bool
	recoveryCodes     []string
	recoveryFor       string
	users             []UserInfo
	usersLoaded       bool
	usersErr          string
	settingsName      textinput.Model
	settingsSig       textinput.Model
	settingsTZ        textinput.Model
	settingsTheme     textinput.Model
	settingsNotify    textinput.Model
	settingsDirectory textinput.Model
	settingsFocus     int
	settingsBusy      bool
	settingsErr       string
	activity          []ActivityInfo
	activityLoaded    bool
	activityErr       string
	activityFilter    string
	audit             AuditInfo
	auditLoaded       bool
	auditErr          string
	deleteInput       textinput.Model
	deleteBusy        bool
	deleteErr         string

	inboxBackend   InboxBackend
	chatBackend    ChatBackend
	sshPortValue   string
	chat           chatState
	compose        composeState
	reg            registerState
	regBackend     RegisterBackend
	regDomain      string
	recover        recoverState
	recoverBackend RecoverBackend
	recoverDomain  string
	initCmd        tea.Cmd

	spinner  spinner.Model
	busy     bool
	busyWhat string

	toast    string
	toastErr bool
	toastSeq int

	uid int

	mailUnreadTotal int
	mailNotifyInit  bool

	hyperlinks bool
}

// NewLab builds the fake-data UI lab model.
func NewLab() Model {
	st := NewStyles(true)
	km := DefaultKeyMap()
	h := help.New()
	h.Styles = st.Help

	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot))
	sp.Style = st.Spinner

	m := Model{
		styles:        st,
		dark:          true,
		keys:          km,
		help:          h,
		screen:        screenInbox,
		focus:         focusList,
		account:       SeedAccount(),
		threads:       SeedThreads(),
		viewport:      viewport.New(viewport.WithWidth(60), viewport.WithHeight(20)),
		searchInput:   newSearchInput(st),
		cmdInput:      newInput(st, "type a command…", 40),
		keyInput:      newInput(st, "ssh-ed25519 AAAA… comment", 4096),
		rulesInput:    newInput(st, "address or @domain", 120),
		settingsName:  newInput(st, "e.g. Oliver Bigbee", 80),
		settingsSig:   newInput(st, "e.g. sent from shmail", 500),
		settingsTZ:    newInput(st, "e.g. America/Chicago", 64),
		settingsTheme: newInput(st, "auto, dark, or light", 16),
		deleteInput:   newInput(st, "type your username to confirm", 30),
		chat:          newChatState(st),
		chatBackend:   newLabChatBackend(),
		spinner:       sp,
		uid:           100,
	}
	m.settingsNotify = newInput(st, "on or off", 8)
	m.settingsDirectory = newInput(st, "on or off", 8)
	return m
}

func newSearchInput(st Styles) textinput.Model {
	ti := newInput(st, "search from, subject, body…", 80)
	ti.Prompt = "/ "
	return ti
}

func newInput(st Styles, placeholder string, limit int) textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = placeholder
	ti.CharLimit = limit
	ti.SetStyles(st.Input)
	return ti
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, tea.RequestBackgroundColor, m.initCmd)
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ready = true
		m.help.SetWidth(m.width)
		m.layout()
		return m, nil

	case tea.BackgroundColorMsg:
		switch strings.ToLower(strings.TrimSpace(m.account.Theme)) {
		case "dark":
			m.applyPalette(true)
		case "light":
			m.applyPalette(false)
		default:
			m.applyPalette(msg.IsDark())
		}
		return m, nil

	case tea.ColorProfileMsg:
		if msg.Profile != colorprofile.TrueColor {
			// Ask the terminal whether it speaks direct color; terminals that
			// answer upgrade the renderer to TrueColor.
			return m, tea.Batch(tea.RequestCapability("RGB"), tea.RequestCapability("Tc"))
		}
		return m, nil

	case spinner.TickMsg:
		if !m.busy {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		if m.screen == screenRegister || m.screen == screenRecover {
			// Repaint the wizard card in full on every spinner frame too:
			// incremental diffs are what garble the screen on some terminals.
			return m, tea.Batch(cmd, clearScreenCmd())
		}
		return m, cmd

	case toastExpiredMsg:
		if msg.seq == m.toastSeq {
			m.toast = ""
		}
		return m, nil

	case refreshDoneMsg:
		m.busy = false
		m.busyWhat = ""
		m.toastNow("Inbox synced · no new mail", false)
		return m, m.toastCmd()

	case sendDoneMsg:
		return m.finishSend(msg), m.toastCmd()

	case sendResultMsg:
		return m.finishSendResult(msg)

	case registerCheckedMsg:
		cmd := m.finishRegisterCheck(msg)
		return m, tea.Batch(cmd, clearScreenCmd())

	case registerDoneMsg:
		return m.finishRegisterDone(msg), clearScreenCmd()

	case pollTickMsg:
		if m.screen != screenInbox || !m.liveInbox() {
			return m, nil
		}
		return m, tea.Batch(m.pollThreadsCmd(m.query), m.loadSpamCountCmd(), pollTickCmd())

	case threadsLoadedMsg:
		return m.finishThreadsLoaded(msg)

	case threadUnreadMsg:
		return m.finishThreadUnread(msg)

	case messageUnreadMsg:
		return m.finishMessageUnread(msg)

	case inviteMintedMsg:
		return m.finishInviteMinted(msg)

	case inviteTickMsg:
		if msg.seq != m.inviteSeq || m.modal != modalInvite || m.inviteExpires.IsZero() {
			return m, nil
		}
		return m, inviteTickCmd(msg.seq)

	case keysLoadedMsg:
		return m.finishKeysLoaded(msg)

	case keyAddedMsg:
		return m.finishKeyAdded(msg)

	case keyRemovedMsg:
		return m.finishKeyRemoved(msg)

	case keyRenamedMsg:
		return m.finishKeyRenamed(msg)

	case recoveryCodesMsg:
		return m.finishRecoveryCodes(msg)

	case recoveryMintedMsg:
		return m.finishRecoveryMinted(msg)

	case usersLoadedMsg:
		return m.finishUsersLoaded(msg)

	case settingsLoadedMsg:
		return m.finishSettingsLoaded(msg)

	case settingsSavedMsg:
		return m.finishSettingsSaved(msg)

	case activityLoadedMsg:
		return m.finishActivityLoaded(msg)

	case auditLoadedMsg:
		return m.finishAuditLoaded(msg)

	case accountDeletedMsg:
		return m.finishAccountDeleted(msg)

	case recoverCheckedMsg:
		cmd := m.finishRecoverCheck(msg)
		return m, tea.Batch(cmd, clearScreenCmd())

	case recoverDoneMsg:
		return m.finishRecoverDone(msg), clearScreenCmd()

	case blockResultMsg:
		return m.finishBlockResult(msg)

	case markAllReadMsg:
		return m.finishMarkAllRead(msg)

	case draftTickMsg:
		if msg.seq != m.draftSeq || m.modal != modalCompose || !m.liveInbox() || !composeHasContent(m.compose) {
			return m, nil
		}
		return m, m.saveDraftCmd(false)

	case draftSavedMsg:
		return m.finishDraftSaved(msg)

	case draftsLoadedMsg:
		return m.finishDraftsLoaded(msg)

	case scheduledLoadedMsg:
		return m.finishScheduledLoaded(msg)

	case scheduledCancelMsg:
		return m.finishScheduledCancel(msg)

	case scheduleResultMsg:
		return m.finishScheduleResult(msg)

	case searchHistoryMsg:
		return m.finishSearchHistory(msg)

	case searchRecordedMsg:
		return m.finishSearchRecorded(msg)

	case savedSearchesMsg:
		return m.finishSavedSearches(msg)

	case searchSavedMsg:
		return m.finishSearchSaved(msg)

	case savedSearchDeletedMsg:
		return m.finishSavedSearchDeleted(msg)

	case templatesMsg:
		return m.finishTemplates(msg)

	case templateSavedMsg:
		return m.finishTemplateSaved(msg)

	case templateDeletedMsg:
		return m.finishTemplateDeleted(msg)

	case sessionsLoadedMsg:
		return m.finishSessionsLoaded(msg)

	case sessionRevokedMsg:
		return m.finishSessionRevoked(msg)

	case draftHistoryMsg:
		return m.finishDraftHistory(msg)

	case draftRestoredMsg:
		return m.finishDraftRestored(msg)

	case draftRevisionDeletedMsg:
		return m.finishDraftRevisionDeleted(msg)

	case draftDeletedMsg:
		return m.finishDraftDeleted(msg)

	case spamResultMsg:
		return m.finishSpamResult(msg)

	case spamTrainedMsg:
		return m.finishSpamTrained(msg)

	case threadDeletedMsg:
		return m.finishThreadDeleted(msg)

	case allowResultMsg:
		return m.finishAllowResult(msg)

	case spamCountMsg:
		return m.finishSpamCount(msg)

	case rulesLoadedMsg:
		return m.finishRulesLoaded(msg)

	case chatChannelsMsg:
		return m.finishChatChannels(msg)

	case chatStateMsg:
		return m.finishChatState(msg)

	case chatJoinedMsg:
		return m.finishChatJoined(msg)

	case chatPartedMsg:
		return m.finishChatParted(msg)

	case chatActionResult:
		return m.finishChatAction(msg)

	case chatSearchMsg:
		return m.finishChatSearch(msg)

	case chatDirectoryMsg:
		return m.finishChatDirectory(msg)

	case chatWhoMsg:
		return m.finishChatWho(msg)

	case chatWhoisMsg:
		return m.finishChatWhois(msg)

	case chatExportMsg:
		return m.finishChatExport(msg)

	case chatOlderMsg:
		return m.finishChatOlder(msg)

	case chatTickMsg:
		if msg.seq != m.chat.seq || m.screen != screenChat || m.chatBackend == nil {
			return m, nil
		}
		return m, tea.Batch(m.chatChannelsCmd(), chatTickCmd(msg.seq))

	case tea.PasteMsg:
		m.touchPresence()
		return m.handlePaste(msg)

	case tea.KeyPressMsg:
		m.touchPresence()
		if m.screen == screenRegister {
			nm, cmd := m.handleRegisterKey(msg)
			return nm, tea.Batch(cmd, clearScreenCmd())
		}
		if m.screen == screenRecover {
			nm, cmd := m.handleRecoverKey(msg)
			return nm, tea.Batch(cmd, clearScreenCmd())
		}
		if m.screen == screenChat {
			return m.handleChatKey(msg)
		}
		return m.handleInboxKey(msg)
	}
	return m, nil
}

func (m *Model) rememberSearch(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	if len(m.searchHistory) == 0 || m.searchHistory[len(m.searchHistory)-1] != q {
		m.searchHistory = append(m.searchHistory, q)
	}
	m.searchHistIdx = len(m.searchHistory)
}

func (m *Model) searchHistoryStep(delta int) bool {
	n := len(m.searchHistory)
	if n == 0 {
		return false
	}
	if m.searchHistIdx >= n && strings.TrimSpace(m.searchInput.Value()) != "" {
		return false
	}
	idx := m.searchHistIdx + delta
	if idx < 0 {
		idx = 0
	}
	if idx > n {
		idx = n
	}
	m.searchHistIdx = idx
	if idx == n {
		m.searchInput.SetValue("")
	} else {
		m.searchInput.SetValue(m.searchHistory[idx])
	}
	m.searchInput.CursorEnd()
	m.query = m.searchInput.Value()
	m.selected = 0
	m.clampSelection()
	m.refreshPreview()
	return true
}

func (m *Model) touchPresence() {
	if b, ok := m.inboxBackend.(interface{ TouchPresence() }); ok {
		b.TouchPresence()
	}
}

func (m *Model) applyPalette(dark bool) {
	m.dark = dark
	m.styles = NewStyles(dark)
	m.help.Styles = m.styles.Help
	m.spinner.Style = m.styles.Spinner
	m.applyStylesToInputs()
	if m.ready {
		m.layout()
	}
}

func (m *Model) applyStylesToInputs() {
	st := m.styles
	m.searchInput.SetStyles(st.Input)
	m.cmdInput.SetStyles(st.Input)
	m.compose.to.SetStyles(st.Input)
	m.compose.cc.SetStyles(st.Input)
	m.compose.bcc.SetStyles(st.Input)
	m.compose.subject.SetStyles(st.Input)
	m.compose.body.SetStyles(st.TextArea)
	m.reg.invite.SetStyles(st.Input)
	m.reg.username.SetStyles(st.Input)
	m.keyInput.SetStyles(st.Input)
	m.rulesInput.SetStyles(st.Input)
	m.settingsName.SetStyles(st.Input)
	m.settingsSig.SetStyles(st.Input)
	m.settingsTZ.SetStyles(st.Input)
	m.settingsTheme.SetStyles(st.Input)
	m.settingsNotify.SetStyles(st.Input)
	m.settingsDirectory.SetStyles(st.Input)
	m.deleteInput.SetStyles(st.Input)
	m.recover.username.SetStyles(st.Input)
	m.recover.code.SetStyles(st.Input)
	m.chat.input.SetStyles(st.Input)
}

// ---------- threads ----------

func (m Model) visibleIdx() []int {
	var idx []int
	for i, t := range m.threads {
		if t.IsSpam != m.spamView {
			continue
		}
		// Live sessions already got server-filtered threads from LoadThreads;
		// re-filtering locally can hide valid matches (for example subject:
		// matching a reply's own subject, or UTC date boundaries).
		if m.liveInbox() || m.matchesQuery(t, m.query) {
			idx = append(idx, i)
		}
	}
	return idx
}

func (m Model) selectedThreadIdx() int {
	idx := m.visibleIdx()
	if len(idx) == 0 {
		return -1
	}
	if m.selected < 0 {
		return idx[0]
	}
	if m.selected >= len(idx) {
		return idx[len(idx)-1]
	}
	return idx[m.selected]
}

func (m Model) unreadCount() int {
	n := 0
	for _, t := range m.threads {
		if t.Unread {
			n++
		}
	}
	return n
}

func (m Model) clampSelection() {
	n := len(m.visibleIdx())
	if n == 0 {
		m.selected = 0
		return
	}
	if m.selected >= n {
		m.selected = n - 1
	}
	if m.selected < 0 {
		m.selected = 0
	}
}

func (m *Model) moveSelection(delta int) {
	n := len(m.visibleIdx())
	if n == 0 {
		return
	}
	next := m.selected + delta
	if next < 0 {
		next = 0
	}
	if next >= n {
		next = n - 1
	}
	m.selected = next
	m.focus = focusList
	m.refreshPreview()
}

func (m *Model) jumpSelection(last bool) {
	n := len(m.visibleIdx())
	if n == 0 {
		return
	}
	if last {
		m.selected = n - 1
	} else {
		m.selected = 0
	}
	m.focus = focusList
	m.refreshPreview()
}

func isOutgoingMessage(msg Message) bool {
	switch msg.Status {
	case "queued", "sent", "failed":
		return true
	}
	return false
}

func countUnreadMessages(t Thread) int {
	n := 0
	for _, msg := range t.Messages {
		if msg.Unread {
			n++
		}
	}
	return n
}

// applyThreadReadState updates a thread and its message markers together so
// the list badge, preview markers, and persisted unread count stay aligned.
func applyThreadReadState(t *Thread, unread bool) {
	for i := range t.Messages {
		t.Messages[i].Unread = false
	}
	if !unread {
		t.Unread = false
		t.UnreadCount = 0
		return
	}
	marked := false
	for i := len(t.Messages) - 1; i >= 0; i-- {
		if !isOutgoingMessage(t.Messages[i]) {
			t.Messages[i].Unread = true
			marked = true
			break
		}
	}
	t.Unread = true
	if marked {
		t.UnreadCount = countUnreadMessages(*t)
	} else {
		t.UnreadCount = 1
	}
}

func (m *Model) openSelected() tea.Cmd {
	i := m.selectedThreadIdx()
	if i < 0 {
		return nil
	}
	wasUnread := m.threads[i].Unread
	applyThreadReadState(&m.threads[i], false)
	m.focus = focusPreview
	m.refreshPreview()
	m.viewport.GotoTop()
	if wasUnread && m.liveInbox() {
		return m.setUnreadCmd(m.threads[i].ID, false)
	}
	return nil
}

func (m *Model) toggleUnread() tea.Cmd {
	i := m.selectedThreadIdx()
	if i < 0 {
		return nil
	}
	next := !m.threads[i].Unread
	applyThreadReadState(&m.threads[i], next)
	m.refreshPreview()
	if next {
		m.toastNow("Marked unread", false)
	} else {
		m.toastNow("Marked read", false)
	}
	if m.liveInbox() {
		return m.setUnreadCmd(m.threads[i].ID, next)
	}
	return nil
}

func (m *Model) currentPreviewMessageIndex() int {
	if len(m.previewMsgLines) == 0 {
		return -1
	}
	cur := 0
	for i, line := range m.previewMsgLines {
		if line <= m.viewport.YOffset() {
			cur = i
		} else {
			break
		}
	}
	return cur
}

// togglePreviewMessageRead flips the current message's read marker in the
// preview pane and persists it for live sessions.
func (m *Model) togglePreviewMessageRead() tea.Cmd {
	i := m.selectedThreadIdx()
	if i < 0 {
		return nil
	}
	t := &m.threads[i]
	idx := m.currentPreviewMessageIndex()
	if idx < 0 || idx >= len(t.Messages) {
		return nil
	}
	msg := &t.Messages[idx]
	if isOutgoingMessage(*msg) {
		m.toastNow("Only incoming mail can be marked unread", true)
		return nil
	}
	msg.Unread = !msg.Unread
	unread := msg.Unread
	t.UnreadCount = countUnreadMessages(*t)
	t.Unread = t.UnreadCount > 0
	m.refreshPreview()
	if unread {
		m.toastNow("Marked message unread", false)
	} else {
		m.toastNow("Marked message read", false)
	}
	if m.liveInbox() && msg.ID != "" {
		return m.setMessageUnreadCmd(t.ID, msg.ID, unread)
	}
	return nil
}

// ---------- toast ----------

func (m *Model) toastNow(text string, isErr bool) {
	m.toastSeq++
	m.toast = text
	m.toastErr = isErr
}

func (m Model) toastCmd() tea.Cmd {
	seq := m.toastSeq
	return tea.Tick(2600*time.Millisecond, func(time.Time) tea.Msg {
		return toastExpiredMsg{seq: seq}
	})
}

// ---------- inbox keys ----------

func (m Model) handleInboxKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	if m.deleteThreadID != "" && (m.modal != modalNone || m.searching || k != "d") {
		m.deleteThreadID = ""
	}

	switch m.modal {
	case modalDisconnected:
		m.modal = modalNone
		return m, nil
	case modalDrafts:
		return m.updateDraftsKey(msg)
	case modalKeyAdd:
		return m.updateKeyAddKey(msg)
	case modalRecovery:
		if k == "esc" || k == "?" || k == "q" || k == "enter" {
			m.modal = modalNone
			m.recoveryCodes = nil
			m.recoveryFor = ""
		}
		return m, nil
	case modalUsers:
		if k == "esc" || k == "?" || k == "q" || k == "enter" {
			m.modal = modalNone
		}
		return m, nil
	case modalSettings:
		return m.updateSettingsKey(msg)
	case modalActivity:
		return m.updateActivityKey(msg)
	case modalAudit:
		return m.updateAuditKey(msg)
	case modalDeleteAccount:
		return m.updateDeleteAccountKey(msg)
	case modalSavedSearches:
		return m.updateSavedSearchesKey(msg)
	case modalTemplates:
		return m.updateTemplatesKey(msg)
	case modalSessions:
		return m.updateSessionsKey(msg)
	case modalDraftHistory:
		return m.updateDraftHistoryKey(msg)
	case modalSchedule:
		return m.updateSchedulePromptKey(msg)
	case modalScheduled:
		return m.updateScheduledKey(msg)
	case modalRules:
		return m.updateRulesKey(msg)
	case modalRaw:
		return m.updateRawKey(msg)
	case modalHelp, modalKeys, modalInvite, modalContacts:
		if k == "esc" || k == "?" || k == "q" || k == "enter" {
			m.modal = modalNone
		}
		return m, nil
	case modalCompose:
		return m.updateComposeKey(msg)
	case modalCommand:
		return m.updateCommandKey(msg)
	}

	if m.spamView && m.focus == focusList {
		switch k {
		case "r":
			m.deleteThreadID = ""
			return m.markSelectedSpam(false)
		case "s":
			m.deleteThreadID = ""
			return m.trainSelectedSpam()
		case "d":
			return m.deleteSelectedThread()
		}
	}

	if m.searching {
		switch k {
		case "esc":
			m.searching = false
			m.searchInput.Blur()
			m.query = ""
			m.searchInput.SetValue("")
			m.selected = 0
			m.refreshPreview()
			if m.liveInbox() {
				return m, m.loadThreadsCmd("")
			}
			return m, nil
		case "enter":
			q := strings.TrimSpace(m.searchInput.Value())
			m.rememberSearch(q)
			m.searching = false
			m.searchInput.Blur()
			return m, m.recordSearchCmd(q)
		case "up":
			if m.searchHistoryStep(-1) {
				if m.liveInbox() {
					return m, m.loadThreadsCmd(m.query)
				}
				return m, nil
			}
			return m, nil
		case "down":
			if m.searchHistoryStep(1) {
				if m.liveInbox() {
					return m, m.loadThreadsCmd(m.query)
				}
				return m, nil
			}
			return m, nil
		}
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		m.query = m.searchInput.Value()
		m.selected = 0
		m.clampSelection()
		m.refreshPreview()
		if m.liveInbox() {
			return m, tea.Batch(cmd, m.loadThreadsCmd(m.query))
		}
		return m, cmd
	}

	switch {
	case key.Matches(msg, m.keys.PrevMsg):
		if m.focus == focusPreview {
			cmd := m.jumpMessage(-1)
			return m, cmd
		}
	case key.Matches(msg, m.keys.NextMsg):
		if m.focus == focusPreview {
			cmd := m.jumpMessage(1)
			return m, cmd
		}
	case key.Matches(msg, m.keys.Quotes):
		m.showQuotes = !m.showQuotes
		m.refreshPreview()
		if m.showQuotes {
			m.toastNow("Showing quoted text", false)
		} else {
			m.toastNow("Collapsed quoted text", false)
		}
		return m, m.toastCmd()
	case key.Matches(msg, m.keys.Help):
		m.modal = modalHelp
	case k == ":":
		m.openCommand()
		return m, m.cmdInput.Focus()
	case key.Matches(msg, m.keys.Search):
		m.searching = true
		m.searchInput.SetValue("")
		m.searchHistIdx = len(m.searchHistory)
		m.query = ""
		m.selected = 0
		m.refreshPreview()
		if cmd := m.loadSearchHistoryCmd(); cmd != nil {
			return m, tea.Batch(m.searchInput.Focus(), cmd)
		}
		return m, m.searchInput.Focus()
	case key.Matches(msg, m.keys.Compose):
		cmd := m.openCompose("new")
		return m, cmd
	case key.Matches(msg, m.keys.Reply):
		if m.selectedThreadIdx() >= 0 {
			cmd := m.openCompose("reply")
			return m, cmd
		}
	case key.Matches(msg, m.keys.ReplyAll):
		if m.selectedThreadIdx() >= 0 {
			cmd := m.openCompose("reply-all")
			return m, cmd
		}
	case key.Matches(msg, m.keys.Forward):
		if m.selectedThreadIdx() >= 0 {
			cmd := m.openCompose("forward")
			return m, cmd
		}
	case key.Matches(msg, m.keys.NextUnread):
		return m, m.jumpNextUnread()
	case key.Matches(msg, m.keys.FirstUnread):
		return m, m.jumpFirstUnread()
	case key.Matches(msg, m.keys.ToggleRead):
		var cmd tea.Cmd
		if m.focus == focusPreview {
			cmd = m.togglePreviewMessageRead()
		} else {
			cmd = m.toggleUnread()
		}
		return m, tea.Batch(cmd, m.toastCmd())
	case key.Matches(msg, m.keys.Open):
		return m, m.openSelected()
	case key.Matches(msg, m.keys.Back):
		if m.query != "" {
			m.query = ""
			m.searchInput.SetValue("")
			m.selected = 0
			m.refreshPreview()
			if m.liveInbox() {
				return m, m.loadThreadsCmd("")
			}
		} else if m.focus == focusPreview {
			m.focus = focusList
		}
	case key.Matches(msg, m.keys.Top):
		if m.focus == focusPreview {
			m.viewport.GotoTop()
		} else {
			m.jumpSelection(false)
		}
	case key.Matches(msg, m.keys.Bottom):
		if m.focus == focusPreview {
			m.viewport.GotoBottom()
		} else {
			m.jumpSelection(true)
		}
	case key.Matches(msg, m.keys.Up):
		if m.focus == focusPreview {
			m.viewport.ScrollUp(1)
		} else {
			m.moveSelection(-1)
		}
	case key.Matches(msg, m.keys.Down):
		if m.focus == focusPreview {
			m.viewport.ScrollDown(1)
		} else {
			m.moveSelection(1)
		}
	case key.Matches(msg, m.keys.Delete):
		return m.deleteSelectedThread()
	case key.Matches(msg, m.keys.Quit):
		return m.quitSession()
	}
	return m, nil
}

// quitSession closes the SSH session when live; the lab keeps its reconnect
// demo modal.
func (m Model) quitSession() (tea.Model, tea.Cmd) {
	if m.liveInbox() {
		return m, tea.Quit
	}
	m.modal = modalDisconnected
	return m, nil
}

// ---------- view ----------

// View implements tea.Model.
func (m Model) View() tea.View {
	content := "loading…"
	if m.ready {
		switch m.screen {
		case screenRegister:
			content = m.registerView()
		case screenRecover:
			content = m.recoverView()
		case screenChat:
			content = m.chatView()
		default:
			content = m.inboxView()
		}
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.WindowTitle = m.account.Email
	if n := m.unreadCount(); n > 0 {
		v.WindowTitle = fmt.Sprintf("%s (%d unread)", m.account.Email, n)
	}
	if m.screen == screenRegister {
		domain := Domain
		if m.regDomain != "" {
			domain = m.regDomain
		}
		v.WindowTitle = "register@" + domain
	}
	if m.screen == screenRecover {
		domain := Domain
		if m.recoverDomain != "" {
			domain = m.recoverDomain
		}
		v.WindowTitle = "recover@" + domain
	}
	if m.screen == screenChat {
		v.WindowTitle = m.account.Email + " · irc"
	}
	return v
}

func (m Model) inboxView() string {
	header := m.headerView()
	mainH := m.mainHeight()
	main := m.listPaneView(m.listWidth(), mainH)
	if m.previewWidth() > 0 {
		sep := strings.TrimSuffix(strings.Repeat(m.styles.Faint.Render("│")+"\n", mainH), "\n")
		main = lipgloss.JoinHorizontal(lipgloss.Top, main, sep, m.previewPaneView(m.previewWidth(), mainH))
	}
	bottom := m.bottomView()
	base := lipgloss.JoinVertical(lipgloss.Left, header, main, bottom)

	switch m.modal {
	case modalHelp:
		base = overlayCenter(base, m.helpModalView(), m.width, m.height)
	case modalKeys:
		base = overlayCenter(base, m.keysModalView(), m.width, m.height)
	case modalInvite:
		base = overlayCenter(base, m.inviteModalView(), m.width, m.height)
	case modalCompose:
		base = overlayCenter(base, m.composeModalView(), m.width, m.height)
	case modalCommand:
		base = overlayCenter(base, m.commandModalView(), m.width, m.height)
	case modalRaw:
		base = overlayCenter(base, m.rawModalView(), m.width, m.height)
	case modalContacts:
		base = overlayCenter(base, m.contactsModalView(), m.width, m.height)
	case modalDrafts:
		base = overlayCenter(base, m.draftsModalView(), m.width, m.height)
	case modalRules:
		base = overlayCenter(base, m.rulesModalView(), m.width, m.height)
	case modalSavedSearches:
		base = overlayCenter(base, m.savedSearchesModalView(), m.width, m.height)
	case modalTemplates:
		base = overlayCenter(base, m.templatesModalView(), m.width, m.height)
	case modalSessions:
		base = overlayCenter(base, m.sessionsModalView(), m.width, m.height)
	case modalDraftHistory:
		base = overlayCenter(base, m.draftHistoryModalView(), m.width, m.height)
	case modalSchedule:
		base = overlayCenter(base, m.schedulePromptModalView(), m.width, m.height)
	case modalScheduled:
		base = overlayCenter(base, m.scheduledModalView(), m.width, m.height)
	case modalDisconnected:
		base = overlayCenter(base, m.disconnectedView(), m.width, m.height)
	case modalKeyAdd:
		base = overlayCenter(base, m.keyAddModalView(), m.width, m.height)
	case modalRecovery:
		base = overlayCenter(base, m.recoveryModalView(), m.width, m.height)
	case modalUsers:
		base = overlayCenter(base, m.usersModalView(), m.width, m.height)
	case modalSettings:
		base = overlayCenter(base, m.settingsModalView(), m.width, m.height)
	case modalActivity:
		base = overlayCenter(base, m.activityModalView(), m.width, m.height)
	case modalAudit:
		base = overlayCenter(base, m.auditModalView(), m.width, m.height)
	case modalDeleteAccount:
		base = overlayCenter(base, m.deleteAccountModalView(), m.width, m.height)
	}

	if m.toast != "" {
		box := m.toastView()
		bw := lipgloss.Width(box)
		bh := lipgloss.Height(box)
		x := m.width - bw - 2
		y := m.height - bh - 3
		if x < 0 {
			x = 0
		}
		if y < 0 {
			y = 0
		}
		base = overlayAt(base, box, x, y)
	}
	return base
}

func (m Model) headerHeight() int { return 4 }

func (m Model) mainHeight() int {
	h := m.height - m.headerHeight() - 2
	if h < 5 {
		h = 5
	}
	return h
}

func (m Model) listWidth() int {
	if m.width < 76 {
		return m.width
	}
	w := m.width * 42 / 100
	if w < 34 {
		w = 34
	}
	if w > 64 {
		w = 64
	}
	if m.width-w-1 < 24 {
		w = m.width - 25
	}
	return w
}

func (m Model) previewWidth() int {
	if m.width < 76 {
		return 0
	}
	return m.width - m.listWidth() - 1
}

func (m Model) headerView() string {
	st := m.styles
	status := st.GreenText.Render("●") + " " + st.Dim.Render("connected")
	if m.busy {
		switch m.busyWhat {
		case "refresh":
			status = st.Spinner.Render(m.spinner.View()) + " " + st.Dim.Render("syncing…")
		case "send", "retry":
			status = st.Spinner.Render(m.spinner.View()) + " " + st.Dim.Render("sending…")
		}
	}
	keyType, keyFP := KeyType, KeyFP
	if m.account.KeyType != "" {
		keyType = m.account.KeyType
	}
	if m.account.KeyFP != "" {
		keyFP = m.account.KeyFP
	}
	line1 := st.Logo.Render("shmail") + " " + st.AccountEmail.Render(m.account.Email)
	line2 := status +
		" " + st.Dim.Render("·") + " " + st.Dim.Render(fmt.Sprintf("%d unread", m.unreadCount()))
	if !m.spamView && m.spamCount > 0 {
		line2 += " " + st.Dim.Render("·") + " " + st.WarnText.Render(fmt.Sprintf("%d spam hidden", m.spamCount))
	}
	line2 += " " + st.Dim.Render("·") + " " + st.IndigoText.Render(keyType) + " " + st.Dim.Render(keyFP)
	box := st.AccountBox.Width(m.width - 2).Render(line1 + "\n" + line2)

	return m.padLines(box, m.width)
}

func (m Model) listPaneView(width, height int) string {
	st := m.styles
	idx := m.visibleIdx()
	m.clampSelection()
	innerW := width - 2
	if innerW < 10 {
		innerW = 10
	}

	listTitle := "all mail"
	if m.spamView {
		listTitle = "spam"
	}
	head := st.ListHeader.Render(listTitle) + " " + st.Dim.Render(fmt.Sprintf("· %d thread%s", len(m.threads), plural(len(m.threads))))
	if m.query != "" {
		head += "  " + st.FuchsiaText.Render("/"+m.query)
	}

	visibleRows := (height - 1) / 2
	if visibleRows < 1 {
		visibleRows = 1
	}
	start := 0
	if m.selected >= visibleRows {
		start = m.selected - visibleRows + 1
	}
	if start+visibleRows > len(idx) {
		start = len(idx) - visibleRows
	}
	if start < 0 {
		start = 0
	}

	lines := make([]string, 0, height)
	lines = append(lines, m.paneLine(head, width))

	if len(idx) == 0 {
		emptyText := "Inbox is empty — new mail lands here"
		if m.spamView {
			emptyText = "No spam — nice."
		}
		if m.query != "" {
			emptyText = "No messages match “" + m.query + "” — press esc to clear search"
		}
		empty := st.Dim.Render(emptyText)
		lines = append(lines, m.paneLine("", width), m.paneLine(empty, width))
		if m.query == "" && !m.spamView {
			lines = append(lines, m.paneLine(st.Faint.Render("press c to compose · :keys add a backup key"), width))
		}
	} else {
		for row := start; row < len(idx) && row < start+visibleRows; row++ {
			t := m.threads[idx[row]]
			selected := row == m.selected
			l1, l2 := m.threadLines(t, selected, innerW)
			style := lipgloss.NewStyle()
			if selected {
				style = st.RowSelected
			}
			row1 := style.Width(width).Render(" " + l1 + " ")
			row2 := style.Width(width).Render(" " + l2 + " ")
			if selected {
				row1 = paintOnSelection(row1, st.SelectionBg)
				row2 = paintOnSelection(row2, st.SelectionBg)
			}
			lines = append(lines, row1, row2)
		}
	}
	for len(lines) < height {
		lines = append(lines, m.paneLine("", width))
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}

func (m Model) paneLine(content string, width int) string {
	inner := width - 2
	if inner < 1 {
		inner = 1
	}
	return lipgloss.NewStyle().Width(width).Render(" " + padRight(content, inner) + " ")
}

func (m Model) threadLines(t Thread, selected bool, width int) (string, string) {
	st := m.styles
	who, addr := "from", t.FromEmail
	if t.IsSent() {
		who, addr = "to", t.To
	}

	marker := " "
	if selected {
		marker = st.Marker.Render("›")
	}
	dot := " "
	if t.Unread {
		dot = st.Dot.Render("●")
	}
	fromStyle := st.FromRead
	if t.Unread {
		fromStyle = st.FromUnread
	}
	left := marker + " " + dot + " " + fromStyle.Render(who+": "+addr)
	if n := len(t.Messages); n > 1 {
		left += " " + st.Count.Render(fmt.Sprintf("(%d)", n))
	}
	when := t.Time
	timeStyle := st.Time
	if t.Unread {
		timeStyle = st.TimeUnread
	}
	if n := len(t.Messages); n > 0 {
		switch t.Messages[n-1].Status {
		case "failed":
			when = "failed"
			timeStyle = st.ErrorText
		case "queued":
			when = "queued"
		}
		if t.Messages[n-1].Status == "sent" {
			switch t.Messages[n-1].Delivery {
			case "bounced", "failed":
				when = t.Messages[n-1].Delivery
				timeStyle = st.ErrorText
			case "delayed":
				when = "delayed"
				timeStyle = st.WarnText
			}
		}
		if t.IsSpam {
			if score := t.Messages[n-1].SpamScore; score > 0 {
				when = fmt.Sprintf("spam %d", score)
			} else {
				when = "spam"
			}
			timeStyle = st.ErrorText
		}
	}
	line1 := padBetween(left, timeStyle.Render(when), width)

	subjectStyle := st.SubjectRead
	if selected {
		subjectStyle = st.SubjectSel
	} else if t.Unread {
		subjectStyle = st.SubjectUnread
	}
	snippetStyle := st.Snippet
	if selected {
		snippetStyle = st.Dim
	}
	snippetText := t.Snippet()
	if m.query != "" && t.MatchSnippet != "" {
		snippetText = t.MatchSnippet
	}
	var subj, snippet string
	if m.query != "" {
		terms := searchHighlightTerms(m.query)
		subj = highlightStyled(t.Subject, terms, subjectStyle, st.SearchMatch)
		snippet = highlightStyled(" — "+snippetText, terms, snippetStyle, st.SearchMatch)
	} else {
		subj = subjectStyle.Render(t.Subject)
		snippet = snippetStyle.Render(" — " + snippetText)
	}
	line2 := ansi.Truncate("  "+subj+snippet, width, "…")
	if w := ansi.StringWidth(line2); w < width {
		line2 += strings.Repeat(" ", width-w)
	}
	return padRight(line1, width), line2
}

func (m Model) previewPaneView(width, height int) string {
	st := m.styles
	innerW := width - 4
	innerH := height - 2
	if innerW < 10 {
		innerW = 10
	}
	if innerH < 1 {
		innerH = 1
	}
	m.viewport.SetWidth(innerW)
	m.viewport.SetHeight(innerH)

	lines := make([]string, 0, height)
	lines = append(lines, strings.Repeat(" ", width))
	vpLines := strings.Split(m.viewport.View(), "\n")
	for i := 0; i < innerH; i++ {
		line := ""
		if i < len(vpLines) {
			line = vpLines[i]
		}
		lines = append(lines, "  "+padRight(line, innerW)+"  ")
	}
	lines = append(lines, strings.Repeat(" ", width))
	if len(lines) > height {
		lines = lines[:height]
	}
	_ = st
	return strings.Join(lines, "\n")
}

func (m Model) bottomView() string {
	st := m.styles
	rule := st.Faint.Render(strings.Repeat("─", m.width))
	var left, right string
	if m.searching {
		left = m.searchInput.View()
		hint := "type to filter · enter keep · esc clear"
		if m.query != "" {
			n := len(m.visibleIdx())
			hint = fmt.Sprintf("%d match%s · enter keep · esc clear", n, pluralS(n))
		}
		right = st.Faint.Render(hint)
	} else {
		bindings := m.keys.ShortHelp()
		if m.focus == focusPreview {
			bindings = m.keys.PreviewHelp()
		}
		left = m.help.ShortHelpView(bindings)
		if m.spamView {
			right = st.Faint.Render("r restore · d delete · s train spam")
		}
	}
	inner := m.width - 2
	if inner < 1 {
		inner = 1
	}
	var line string
	if rightW := ansi.StringWidth(right); rightW > 0 && rightW+8 < inner {
		left = ansi.Truncate(left, inner-rightW-2, "…")
		gap := inner - ansi.StringWidth(left) - rightW
		if gap < 1 {
			gap = 1
		}
		line = " " + left + strings.Repeat(" ", gap) + right + " "
	} else {
		left = ansi.Truncate(left, inner, "…")
		line = " " + left + strings.Repeat(" ", inner-ansi.StringWidth(left)) + " "
	}
	return rule + "\n" + line
}

// layout recomputes viewport dimensions and preview content after resizes.
func (m *Model) layout() {
	m.clampSelection()
	m.refreshPreview()
	if m.width > 0 && m.height > 0 {
		m.layoutChat()
	}
}

// refreshPreview rebuilds the reading-pane viewport from the selected thread.
func (m *Model) refreshPreview() {
	if m.width < 76 || m.height == 0 {
		return
	}
	innerW := m.previewWidth() - 4
	innerH := m.mainHeight() - 2
	if innerW < 10 {
		innerW = 10
	}
	if innerH < 1 {
		innerH = 1
	}
	m.viewport.SetWidth(innerW)
	m.viewport.SetHeight(innerH)

	i := m.selectedThreadIdx()
	if i < 0 {
		m.viewport.SetContent(m.styles.Dim.Render("No conversation selected"))
		m.previewFor = ""
		m.previewMsgLines = nil
		return
	}
	t := m.threads[i]
	content, msgLines := m.previewContentLines(t, innerW)
	m.viewport.SetContent(content)
	m.previewMsgLines = msgLines
	if m.previewFor != t.ID {
		m.viewport.GotoTop()
		m.previewFor = t.ID
	}
}

func (m *Model) jumpMessage(delta int) tea.Cmd {
	if len(m.previewMsgLines) == 0 {
		return nil
	}
	cur := m.currentPreviewMessageIndex()
	if cur < 0 {
		cur = 0
	}
	next := cur + delta
	if next < 0 {
		m.toastNow("Already at first message", false)
		return m.toastCmd()
	}
	if next >= len(m.previewMsgLines) {
		m.toastNow("Already at last message", false)
		return m.toastCmd()
	}
	m.viewport.SetYOffset(m.previewMsgLines[next])
	m.toastNow(fmt.Sprintf("Message %d of %d", next+1, len(m.previewMsgLines)), false)
	return m.toastCmd()
}

func (m Model) previewContent(t Thread, width int) string {
	content, _ := m.previewContentLines(t, width)
	return content
}

func (m Model) previewContentLines(t Thread, width int) (string, []int) {
	st := m.styles
	terms := searchHighlightTerms(m.query)
	var b strings.Builder
	var msgLines []int

	subject := highlightStyled(t.Subject, terms, st.PreviewSubject, st.SearchMatch)
	b.WriteString(lipgloss.NewStyle().Width(width).Render(subject))
	b.WriteString("\n\n")

	for i, msg := range t.Messages {
		if i > 0 {
			sep := fmt.Sprintf("─── %d of %d ───", i+1, len(t.Messages))
			b.WriteString(st.Separator.Render(centerIn(sep, width)))
			b.WriteString("\n\n")
		}
		msgLines = append(msgLines, strings.Count(b.String(), "\n"))
		initial := "?"
		name := msg.FromName
		if name == "" {
			name = msg.FromEmail
		}
		if name != "" {
			initial = strings.ToUpper(string([]rune(name)[0]))
		}
		b.WriteString(st.Avatar.Render(initial))
		b.WriteString(" ")
		b.WriteString(highlightStyled(msg.FromName, terms, st.PreviewFrom, st.SearchMatch))
		b.WriteString(" ")
		b.WriteString(highlightStyled("<"+msg.FromEmail+">", terms, st.PreviewAddr, st.SearchMatch))
		if msg.Unread {
			b.WriteString("  " + st.Dot.Render("●") + " " + st.FromUnread.Render("unread"))
		}
		b.WriteString("\n")
		meta := "to " + msg.To
		if msg.CC != "" {
			meta += " · cc " + msg.CC
		}
		if msg.BCC != "" {
			meta += " · bcc " + msg.BCC
		}
		meta += " · " + msg.Date
		for _, ml := range strings.Split(lipgloss.NewStyle().Width(width-2).Render(highlightStyled(meta, terms, st.PreviewTo, st.SearchMatch)), "\n") {
			b.WriteString("  " + ml + "\n")
		}
		switch msg.Status {
		case "queued":
			if !msg.ScheduledAt.IsZero() {
				b.WriteString("  " + st.Dim.Render("scheduled for "+mail.FormatScheduleTime(msg.ScheduledAt)+" — :scheduled to change") + "\n")
			} else {
				b.WriteString("  " + st.Dim.Render("queued — sending via Resend…") + "\n")
			}
		case "failed":
			reason := strings.TrimSpace(msg.Error)
			if reason == "" {
				reason = "couldn't send"
			}
			line := "failed — " + reason + " · :retry to try again"
			for _, sl := range strings.Split(st.ErrorText.Width(width-2).Render(line), "\n") {
				b.WriteString("  " + sl + "\n")
			}
		}
		if msg.SpamScore >= 30 || t.IsSpam {
			line := fmt.Sprintf("spam score %d", msg.SpamScore)
			if msg.SpamReason != "" {
				line += " — " + msg.SpamReason
			}
			style := st.WarnText
			if t.IsSpam {
				style = st.ErrorText
			}
			for _, sl := range strings.Split(style.Width(width-2).Render(line), "\n") {
				b.WriteString("  " + sl + "\n")
			}
		}
		if msg.Delivery != "" {
			detail := strings.TrimSpace(msg.DeliveryError)
			switch msg.Delivery {
			case "delivered":
				b.WriteString("  " + st.GreenText.Render("✓ delivered") + "\n")
			case "bounced":
				line := "bounced"
				if detail != "" {
					line += " — " + detail
				}
				for _, sl := range strings.Split(st.ErrorText.Width(width-2).Render(line), "\n") {
					b.WriteString("  " + sl + "\n")
				}
			case "complained":
				b.WriteString("  " + st.WarnText.Render("marked as spam by recipient") + "\n")
			case "delayed":
				b.WriteString("  " + st.WarnText.Render("delivery delayed — Resend is retrying") + "\n")
			case "failed":
				line := "delivery failed"
				if detail != "" {
					line += " — " + detail
				}
				for _, sl := range strings.Split(st.ErrorText.Width(width-2).Render(line), "\n") {
					b.WriteString("  " + sl + "\n")
				}
			}
		}
		b.WriteString("\n")

		lines := strings.Split(msg.Body, "\n")
		for i := 0; i < len(lines); {
			trimmed := strings.TrimSpace(lines[i])
			if trimmed == "" {
				b.WriteString("\n")
				i++
				continue
			}
			if strings.HasPrefix(trimmed, ">") {
				var parts []string
				for i < len(lines) {
					t := strings.TrimSpace(lines[i])
					if !strings.HasPrefix(t, ">") {
						break
					}
					parts = append(parts, strings.TrimSpace(strings.TrimPrefix(t, ">")))
					i++
				}
				if !m.showQuotes {
					summary := fmt.Sprintf("… quoted text (%d line%s) · z show", len(parts), plural(len(parts)))
					b.WriteString(st.Faint.Render(summary))
					b.WriteString("\n")
					continue
				}
				quote := "> " + strings.Join(parts, " ")
				b.WriteString(m.renderQuoteParagraph(quote, width))
				b.WriteString("\n")
				continue
			}
			var parts []string
			for i < len(lines) {
				t := strings.TrimSpace(lines[i])
				if t == "" || strings.HasPrefix(t, ">") {
					break
				}
				parts = append(parts, t)
				i++
			}
			b.WriteString(m.renderBodyParagraph(strings.Join(parts, " "), width))
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n"), msgLines
}

var previewLinkRE = regexp.MustCompile(`(?i)\b(?:https?://|www\.)[^\s<>"']+`)

func (m Model) renderBodyParagraph(text string, width int) string {
	return renderLinkedParagraphWithOptions(text, width, m.styles.PreviewBody, m.styles.PreviewLink, m.styles.SearchMatch, searchHighlightTerms(m.query), m.hyperlinks)
}

func (m Model) renderQuoteParagraph(text string, width int) string {
	return renderLinkedParagraphWithOptions(text, width, m.styles.PreviewQuote, m.styles.PreviewLink, m.styles.SearchMatch, searchHighlightTerms(m.query), m.hyperlinks)
}

func renderLinkedParagraph(text string, width int, base, link, match lipgloss.Style, terms []string) string {
	return renderLinkedParagraphWithOptions(text, width, base, link, match, terms, false)
}

// paintOnSelection rewrites a rendered row so every cell sits on the
// selection background. lipgloss applies an outer background only until the
// first nested style reset, which leaves the highlight patchy.
func paintOnSelection(line string, bg color.Color) string {
	probe := lipgloss.NewStyle().Background(bg).Render(" ")
	cut := strings.IndexByte(probe, ' ')
	if cut <= 0 {
		return line
	}
	prefix := probe[:cut]
	if !strings.HasPrefix(prefix, "\x1b[") || !strings.HasSuffix(prefix, "m") {
		return line
	}
	bgParams := prefix[2 : len(prefix)-1]

	var b strings.Builder
	b.WriteString(prefix)
	for i := 0; i < len(line); {
		if line[i] != 0x1b || i+1 >= len(line) || line[i+1] != '[' {
			b.WriteByte(line[i])
			i++
			continue
		}
		j := i + 2
		for j < len(line) && line[j] != 'm' && (line[j] < 0x40 || line[j] > 0x7e) {
			j++
		}
		if j >= len(line) {
			b.WriteString(line[i:])
			break
		}
		if line[j] != 'm' {
			b.WriteString(line[i : j+1])
			i = j + 1
			continue
		}
		b.WriteString(rewriteSGR(line[i+2:j], bgParams))
		i = j + 1
	}
	b.WriteString("\x1b[0m")
	return b.String()
}

// rewriteSGR keeps an SGR sequence's foreground and attributes but drops any
// background reset and reapplies bgParams at the end.
func rewriteSGR(params, bgParams string) string {
	if params == "" {
		return "\x1b[0;" + bgParams + "m"
	}
	tokens := strings.Split(params, ";")
	out := make([]string, 0, len(tokens)+1)
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch tok {
		case "":
			tok = "0"
		case "49":
			continue
		case "0":
			out = out[:0]
			out = append(out, "0")
			continue
		case "38", "48", "58":
			out = append(out, tok)
			if i+1 >= len(tokens) {
				continue
			}
			mode := tokens[i+1]
			out = append(out, mode)
			i++
			switch mode {
			case "5":
				if i+1 < len(tokens) {
					out = append(out, tokens[i+1])
					i++
				}
			case "2":
				if i+3 < len(tokens) {
					out = append(out, tokens[i+1], tokens[i+2], tokens[i+3])
					i += 3
				}
			}
			continue
		}
		out = append(out, tok)
	}
	out = append(out, bgParams)
	return "\x1b[" + strings.Join(out, ";") + "m"
}

// ---------- small helpers ----------

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "es"
}

func padRight(s string, width int) string {
	if width <= 0 {
		return ""
	}
	w := ansi.StringWidth(s)
	if w > width {
		s = ansi.Truncate(s, width, "…")
		w = ansi.StringWidth(s)
	}
	if w < width {
		s += strings.Repeat(" ", width-w)
	}
	return s
}

func padBetween(left, right string, width int) string {
	if width <= 0 {
		return ""
	}
	rw := ansi.StringWidth(right)
	lw := ansi.StringWidth(left)
	if rw >= width-1 {
		return ansi.Truncate(right, width, "…")
	}
	if lw+rw+1 > width {
		maxLeft := width - rw - 2
		if maxLeft < 0 {
			maxLeft = 0
		}
		left = ansi.Truncate(left, maxLeft, "…")
		lw = ansi.StringWidth(left)
	}
	gap := width - lw - rw
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

func centerIn(s string, width int) string {
	w := ansi.StringWidth(s)
	if w >= width {
		return s
	}
	left := (width - w) / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", width-w-left)
}

func (m Model) padLines(block string, width int) string {
	lines := strings.Split(block, "\n")
	for i, l := range lines {
		lines[i] = padRight(l, width)
	}
	return strings.Join(lines, "\n")
}

// overlayAt splices box onto base at cell coordinates (x, y).
func overlayAt(base, box string, x, y int) string {
	baseLines := strings.Split(base, "\n")
	boxLines := strings.Split(box, "\n")
	bw := 0
	for _, l := range boxLines {
		if w := ansi.StringWidth(l); w > bw {
			bw = w
		}
	}
	for i, bl := range boxLines {
		row := y + i
		if row < 0 || row >= len(baseLines) {
			continue
		}
		line := baseLines[row]
		if lw := ansi.StringWidth(line); lw < x {
			line += strings.Repeat(" ", x-lw)
		}
		left := ansi.Truncate(line, x, "")
		if lw := ansi.StringWidth(left); lw < x {
			left += strings.Repeat(" ", x-lw)
		}
		right := ansi.TruncateLeft(line, x+bw, "")
		baseLines[row] = left + "\x1b[0m" + bl + "\x1b[0m" + right
	}
	return strings.Join(baseLines, "\n")
}

func overlayCenter(base, box string, w, h int) string {
	bw := lipgloss.Width(box)
	bh := lipgloss.Height(box)
	x := (w - bw) / 2
	y := (h - bh) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	return overlayAt(base, box, x, y)
}
