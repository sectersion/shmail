package tui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	shmail "github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/mention"
)

const (
	chatRankNone    = 0
	chatRankVoice   = 1
	chatRankHalfop  = 2
	chatRankOp      = 3
	chatRankAdmin   = 4
	chatRankFounder = 5
)

// ChatChannel is one joined channel in the chat sidebar.
type ChatChannel struct {
	Kind         string
	Name         string
	Topic        string
	Modes        string
	MemberCount  int
	UnreadCount  int
	MentionCount int
}

// ChatMember is one member of the active channel.
type ChatMember struct {
	Username string
	Rank     int
	Online   bool
	Idle     bool
	Away     string
}

// ChatMessage is one message in the active channel buffer.
type ChatMessage struct {
	ID              int64
	Username        string
	Kind            string // "msg", "me", or "system"
	Body            string
	CreatedAt       time.Time
	EditedAt        time.Time
	DeletedAt       time.Time
	ReplyToID       int64
	ReplyToUsername string
	ReplyToSnippet  string
}

// ChatDirectoryEntry is one channel in the public channel directory.
type ChatDirectoryEntry struct {
	Name        string
	Topic       string
	Modes       string
	MemberCount int
	InviteOnly  bool
}

// ChatUserInfo is a user's presence and shared channels for /whois.
type ChatUserInfo struct {
	Username string
	Online   bool
	Idle     bool
	Away     string
	Channels []string
}

// ChatExport is a channel's full history for export.
type ChatExport struct {
	Channel  string
	Topic    string
	Modes    string
	Messages []ChatMessage
}

// FormatChatExport renders a channel export as plain text.
func FormatChatExport(exp ChatExport) string {
	var b strings.Builder
	b.WriteString("# " + exp.Channel)
	if topic := strings.TrimSpace(exp.Topic); topic != "" {
		b.WriteString(" — " + topic)
	}
	if exp.Modes != "" {
		b.WriteString(" (" + exp.Modes + ")")
	}
	b.WriteString("\n")
	for _, msg := range exp.Messages {
		ts := msg.CreatedAt.UTC().Format(time.RFC3339)
		if msg.Kind != "system" && msg.ReplyToID > 0 {
			name := msg.ReplyToUsername
			if name == "" {
				name = "message"
			}
			snippet := strings.Join(strings.Fields(msg.ReplyToSnippet), " ")
			if snippet == "" {
				snippet = "[deleted]"
			}
			b.WriteString("  ↳ reply to " + name + ": " + snippet + "\n")
		}
		switch msg.Kind {
		case "system":
			body := strings.TrimPrefix(strings.TrimSpace(msg.Body), "* ")
			b.WriteString(ts + " * " + body + "\n")
		case "me":
			line := ts + " * " + msg.Username + " " + msg.Body
			if !msg.EditedAt.IsZero() {
				line += " (edited)"
			}
			b.WriteString(line + "\n")
		default:
			line := ts + " <" + msg.Username + "> " + msg.Body
			if !msg.EditedAt.IsZero() {
				line += " (edited)"
			}
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}

// ChatSearchHit is one matching chat message with a context snippet.
type ChatSearchHit struct {
	ID        int64
	Channel   string
	Username  string
	Kind      string
	Body      string
	Snippet   string
	CreatedAt time.Time
}

// ChatState is the active channel's full state.
type ChatState struct {
	Channel  ChatChannel
	Members  []ChatMember
	Messages []ChatMessage
	Bans     []string
	Invites  []string
	HasMore  bool
}

// ChatBackend is the self-contained IRC-style chat service behind the TUI.
type ChatBackend interface {
	ChatChannels() ([]ChatChannel, error)
	ChatJoin(name, key string) (ChatState, error)
	ChatPart(name string) error
	ChatState(name string) (ChatState, error)
	ChatSend(name, kind, body string) error
	ChatMarkRead(name string, lastID int64) error
	ChatSetTopic(name, topic string) error
	ChatSetMode(name, modes string) error
	ChatKick(name, target, reason string) error
	ChatInvite(name, target string) error
	ChatRevokeInvite(name, target string) error
	ChatSearch(query string) ([]ChatSearchHit, error)
	ChatDirectory() ([]ChatDirectoryEntry, error)
	ChatWho(channel string) ([]ChatMember, error)
	ChatWhois(username string) (ChatUserInfo, error)
	ChatExport(channel string) (ChatExport, error)
	ChatEdit(messageID int64, body string) error
	ChatDelete(messageID int64) error
	ChatOlder(channel string, beforeID int64) ([]ChatMessage, bool, error)
	ChatReply(channel string, replyToID int64, body string) error
	ChatAway(message string) error
}

type chatState struct {
	channels       []ChatChannel
	active         string
	state          ChatState
	input          textinput.Model
	viewport       viewport.Model
	seq            int
	follow         bool
	err            string
	mentionTotal   int
	mentionInit    bool
	searchQuery    string
	searchHits     []ChatSearchHit
	directory      []ChatDirectoryEntry
	directoryView  bool
	infoOpen       bool
	modIdx         int
	pendingNotice  string
	history        []string
	histIdx        int
	exportView     string
	showTimestamps bool
}

type chatModEntry struct {
	kind  string
	value string
}

type chatChannelsMsg struct {
	channels []ChatChannel
	err      error
}

type chatStateMsg struct {
	channel string
	state   ChatState
	err     error
}

type chatJoinedMsg struct {
	state ChatState
	err   error
}

type chatPartedMsg struct {
	channel string
	err     error
}

type chatActionResult struct {
	channel string
	notice  string
	err     error
}

type chatTickMsg struct {
	seq int
}

type chatSearchMsg struct {
	query string
	hits  []ChatSearchHit
	err   error
}

type chatDirectoryMsg struct {
	entries []ChatDirectoryEntry
	err     error
}

type chatWhoMsg struct {
	channel string
	members []ChatMember
	err     error
}

type chatWhoisMsg struct {
	username string
	info     ChatUserInfo
	err      error
}

type chatExportMsg struct {
	channel string
	export  ChatExport
	err     error
}

type chatOlderMsg struct {
	channel  string
	messages []ChatMessage
	hasMore  bool
	err      error
}

func newChatState(st Styles) chatState {
	return chatState{
		input:    newInput(st, "message or /command…", 1000),
		viewport: viewport.New(viewport.WithWidth(60), viewport.WithHeight(10)),
		follow:   true,
	}
}

func chatRankPrefix(rank int) string {
	switch rank {
	case chatRankVoice:
		return "+"
	case chatRankHalfop:
		return "%"
	case chatRankOp:
		return "@"
	case chatRankAdmin:
		return "&"
	case chatRankFounder:
		return "~"
	default:
		return ""
	}
}

func chatTickCmd(seq int) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		return chatTickMsg{seq: seq}
	})
}

func (m *Model) openChat() tea.Cmd {
	if m.chatBackend == nil {
		m.toastNow("IRC chat is available in live sessions", true)
		return m.toastCmd()
	}
	m.modal = modalNone
	m.screen = screenChat
	m.chat.err = ""
	m.chat.seq++
	m.chat.follow = true
	m.chat.input.SetValue("")
	m.chat.histIdx = len(m.chat.history)
	m.layoutChat()
	focusCmd := m.chat.input.Focus()
	return tea.Batch(focusCmd, m.chatChannelsCmd(), chatTickCmd(m.chat.seq))
}

func (m *Model) closeChat() tea.Cmd {
	m.screen = screenInbox
	m.chat.seq++
	m.chat.input.Blur()
	m.chat.err = ""
	m.chat.infoOpen = false
	m.chat.searchQuery = ""
	m.chat.searchHits = nil
	m.chat.directoryView = false
	m.chat.directory = nil
	m.chat.exportView = ""
	m.chatSetActive("")
	m.refreshPreview()
	return nil
}

func (m *Model) chatSetActive(name string) {
	if b, ok := m.chatBackend.(interface{ ChatSetActive(string) }); ok {
		b.ChatSetActive(name)
	}
}

func (m Model) chatChannelsCmd() tea.Cmd {
	backend := m.chatBackend
	return func() tea.Msg {
		if backend == nil {
			return chatChannelsMsg{err: errors.New("chat is unavailable")}
		}
		channels, err := backend.ChatChannels()
		return chatChannelsMsg{channels: channels, err: err}
	}
}

func (m Model) chatStateCmd(channel string) tea.Cmd {
	backend := m.chatBackend
	return func() tea.Msg {
		if backend == nil || channel == "" {
			return chatStateMsg{channel: channel}
		}
		state, err := backend.ChatState(channel)
		if err == nil && len(state.Messages) > 0 {
			_ = backend.ChatMarkRead(channel, state.Messages[len(state.Messages)-1].ID)
		}
		return chatStateMsg{channel: channel, state: state, err: err}
	}
}

func (m Model) chatSearchCmd(query string) tea.Cmd {
	backend := m.chatBackend
	return func() tea.Msg {
		if backend == nil {
			return chatSearchMsg{query: query, err: errors.New("chat is unavailable")}
		}
		hits, err := backend.ChatSearch(query)
		return chatSearchMsg{query: query, hits: hits, err: err}
	}
}

func (m Model) chatDirectoryCmd() tea.Cmd {
	backend := m.chatBackend
	return func() tea.Msg {
		if backend == nil {
			return chatDirectoryMsg{err: errors.New("chat is unavailable")}
		}
		entries, err := backend.ChatDirectory()
		return chatDirectoryMsg{entries: entries, err: err}
	}
}

func (m Model) chatWhoCmd(channel string) tea.Cmd {
	backend := m.chatBackend
	return func() tea.Msg {
		if backend == nil {
			return chatWhoMsg{channel: channel, err: errors.New("chat is unavailable")}
		}
		members, err := backend.ChatWho(channel)
		return chatWhoMsg{channel: channel, members: members, err: err}
	}
}

func (m Model) chatWhoisCmd(username string) tea.Cmd {
	backend := m.chatBackend
	return func() tea.Msg {
		if backend == nil {
			return chatWhoisMsg{username: username, err: errors.New("chat is unavailable")}
		}
		info, err := backend.ChatWhois(username)
		return chatWhoisMsg{username: username, info: info, err: err}
	}
}

func (m Model) chatOlderCmd(channel string, beforeID int64) tea.Cmd {
	backend := m.chatBackend
	return func() tea.Msg {
		if backend == nil {
			return chatOlderMsg{channel: channel, err: errors.New("chat is unavailable")}
		}
		msgs, hasMore, err := backend.ChatOlder(channel, beforeID)
		return chatOlderMsg{channel: channel, messages: msgs, hasMore: hasMore, err: err}
	}
}

func (m Model) chatExportCmd(channel string) tea.Cmd {
	backend := m.chatBackend
	return func() tea.Msg {
		if backend == nil {
			return chatExportMsg{channel: channel, err: errors.New("chat is unavailable")}
		}
		exp, err := backend.ChatExport(channel)
		return chatExportMsg{channel: channel, export: exp, err: err}
	}
}

func (m Model) chatDMCmd(target, body string) tea.Cmd {
	backend := m.chatBackend
	return func() tea.Msg {
		if backend == nil {
			return chatJoinedMsg{err: errors.New("chat is unavailable")}
		}
		state, err := backend.ChatJoin(target, "")
		if err != nil {
			return chatJoinedMsg{err: err}
		}
		if body != "" {
			if err := backend.ChatSend(target, "msg", body); err != nil {
				return chatJoinedMsg{err: err}
			}
			state, err = backend.ChatState(target)
			if err != nil {
				return chatJoinedMsg{err: err}
			}
		}
		return chatJoinedMsg{state: state}
	}
}

func normalizeChatTarget(raw string) string {
	target := strings.TrimSpace(raw)
	if target == "" || target == "@" {
		return ""
	}
	if !strings.HasPrefix(target, "@") {
		target = "@" + target
	}
	return target
}

func (m Model) chatJoinCmd(name, key string) tea.Cmd {
	backend := m.chatBackend
	return func() tea.Msg {
		if backend == nil {
			return chatJoinedMsg{err: errors.New("chat is unavailable")}
		}
		state, err := backend.ChatJoin(name, key)
		return chatJoinedMsg{state: state, err: err}
	}
}

func (m Model) chatPartCmd(channel string) tea.Cmd {
	backend := m.chatBackend
	return func() tea.Msg {
		if backend == nil {
			return chatPartedMsg{channel: channel, err: errors.New("chat is unavailable")}
		}
		return chatPartedMsg{channel: channel, err: backend.ChatPart(channel)}
	}
}

func (m Model) chatActionCmd(channel string, fn func(ChatBackend) error) tea.Cmd {
	return m.chatActionCmdNotice(channel, "", fn)
}

func (m Model) chatActionCmdNotice(channel, notice string, fn func(ChatBackend) error) tea.Cmd {
	backend := m.chatBackend
	return func() tea.Msg {
		if backend == nil {
			return chatActionResult{channel: channel, notice: notice, err: errors.New("chat is unavailable")}
		}
		return chatActionResult{channel: channel, notice: notice, err: fn(backend)}
	}
}

func (m Model) finishChatChannels(msg chatChannelsMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.chat.err = msg.err.Error()
		return m, nil
	}
	m.chat.channels = msg.channels
	totalMentions := 0
	for _, ch := range msg.channels {
		totalMentions += ch.MentionCount
	}
	notify := m.chat.mentionInit && totalMentions > m.chat.mentionTotal
	m.chat.mentionTotal = totalMentions
	m.chat.mentionInit = true
	activeExists := false
	for _, ch := range msg.channels {
		if ch.Name == m.chat.active {
			activeExists = true
			break
		}
	}
	if !activeExists {
		if len(msg.channels) > 0 {
			m.chat.active = msg.channels[0].Name
			m.chat.follow = true
		} else {
			m.chat.active = ""
			m.chat.state = ChatState{}
			m.refreshChatViewport()
		}
	}
	var cmds []tea.Cmd
	if m.chat.active != "" {
		cmds = append(cmds, m.chatStateCmd(m.chat.active))
	}
	if notify && !m.account.NotificationsOff {
		cmds = append(cmds, chatMentionNotifyCmd(totalMentions))
	}
	if len(cmds) == 0 {
		return m, nil
	}
	return m, tea.Batch(cmds...)
}

func chatMentionNotifyCmd(count int) tea.Cmd {
	word := "mentions"
	if count == 1 {
		word = "mention"
	}
	title := fmt.Sprintf("shmail · %d %s", count, word)
	return tea.Raw("\x07\x1b]0;" + title + "\x07")
}

func (m Model) finishChatState(msg chatStateMsg) (tea.Model, tea.Cmd) {
	if msg.channel != m.chat.active {
		return m, nil
	}
	if msg.err != nil {
		m.chat.err = msg.err.Error()
		return m, nil
	}
	m.chat.state = msg.state
	m.chat.err = ""
	m.chatSetActive(m.chat.active)
	m.refreshChatViewport()
	if m.chat.pendingNotice != "" {
		notice := m.chat.pendingNotice
		m.chat.pendingNotice = ""
		m.chatNotice(notice)
	}
	return m, nil
}

func (m Model) finishChatSearch(msg chatSearchMsg) (tea.Model, tea.Cmd) {
	if msg.query != m.chat.searchQuery {
		return m, nil
	}
	if msg.err != nil {
		m.chat.err = msg.err.Error()
		return m, nil
	}
	m.chat.err = ""
	m.chat.searchHits = msg.hits
	m.chat.follow = false
	m.refreshChatViewport()
	m.chat.viewport.GotoTop()
	return m, nil
}

func (m Model) finishChatDirectory(msg chatDirectoryMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.chat.err = msg.err.Error()
		return m, nil
	}
	m.chat.err = ""
	m.chat.directory = msg.entries
	m.chat.directoryView = true
	m.chat.searchQuery = ""
	m.chat.follow = false
	m.refreshChatViewport()
	m.chat.viewport.GotoTop()
	return m, nil
}

func (m Model) finishChatWho(msg chatWhoMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.chat.err = msg.err.Error()
		return m, nil
	}
	m.chat.err = ""
	m.chat.searchQuery = ""
	m.chat.directoryView = false
	m.chat.directory = nil
	var names []string
	for _, mem := range msg.members {
		names = append(names, chatMemberLabel(mem))
	}
	if len(names) == 0 {
		names = []string{"(no members)"}
	}
	m.chatNotice(msg.channel + ": " + strings.Join(names, " "))
	return m, nil
}

func (m Model) finishChatOlder(msg chatOlderMsg) (tea.Model, tea.Cmd) {
	if msg.channel != m.chat.active {
		return m, nil
	}
	if msg.err != nil {
		m.chat.err = msg.err.Error()
		return m, nil
	}
	m.chat.err = ""
	if len(msg.messages) == 0 {
		m.chat.state.HasMore = false
		m.chatNotice("no older messages")
		return m, nil
	}
	oldOffset := m.chat.viewport.YOffset()
	oldLines := strings.Count(m.chatMessagesView(m.chatMessagesWidth()), "\n")
	m.chat.state.Messages = append(msg.messages, m.chat.state.Messages...)
	m.chat.state.HasMore = msg.hasMore
	m.chat.follow = false
	newLines := strings.Count(m.chatMessagesView(m.chatMessagesWidth()), "\n")
	m.chat.viewport.SetContent(m.chatMessagesView(m.chatMessagesWidth()))
	if delta := newLines - oldLines; delta > 0 {
		m.chat.viewport.SetYOffset(oldOffset + delta)
	}
	return m, nil
}

func (m Model) finishChatExport(msg chatExportMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.chat.err = msg.err.Error()
		return m, nil
	}
	m.chat.err = ""
	m.chat.searchQuery = ""
	m.chat.searchHits = nil
	m.chat.directoryView = false
	m.chat.directory = nil
	m.chat.exportView = FormatChatExport(msg.export)
	m.chat.follow = false
	m.refreshChatViewport()
	m.chat.viewport.GotoTop()
	return m, nil
}

func (m Model) finishChatWhois(msg chatWhoisMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.chat.err = msg.err.Error()
		return m, nil
	}
	m.chat.err = ""
	m.chat.searchQuery = ""
	m.chat.directoryView = false
	m.chat.directory = nil
	status := "offline"
	switch {
	case msg.info.Online && msg.info.Idle:
		status = "idle"
	case msg.info.Online:
		status = "online"
	}
	line := msg.info.Username + " — " + status
	if msg.info.Away != "" {
		line += " · away: " + msg.info.Away
	}
	if len(msg.info.Channels) > 0 {
		line += " · channels: " + strings.Join(msg.info.Channels, ", ")
	}
	m.chatNotice(line)
	return m, nil
}

func chatMemberLabel(mem ChatMember) string {
	label := chatRankPrefix(mem.Rank) + mem.Username
	switch {
	case mem.Away != "":
		label += " (away)"
	case mem.Online && mem.Idle:
		label += " (idle)"
	case mem.Online:
		label += " (online)"
	}
	return label
}

func (m Model) finishChatJoined(msg chatJoinedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.chat.err = msg.err.Error()
		return m, nil
	}
	m.chat.err = ""
	m.chat.active = msg.state.Channel.Name
	m.chat.state = msg.state
	m.chat.follow = true
	m.chatSetActive(m.chat.active)
	m.refreshChatViewport()
	return m, m.chatChannelsCmd()
}

func (m Model) finishChatParted(msg chatPartedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.chat.err = msg.err.Error()
		return m, nil
	}
	m.chat.err = ""
	if m.chat.active == msg.channel {
		m.chat.active = ""
		for _, ch := range m.chat.channels {
			if ch.Name != msg.channel {
				m.chat.active = ch.Name
				break
			}
		}
		if m.chat.active == "" {
			m.chat.state = ChatState{}
			m.refreshChatViewport()
		}
	}
	return m, m.chatChannelsCmd()
}

func (m Model) finishChatAction(msg chatActionResult) (tea.Model, tea.Cmd) {
	if msg.channel != "" && msg.channel != m.chat.active {
		return m, nil
	}
	if msg.err != nil {
		m.chat.err = msg.err.Error()
		return m, nil
	}
	m.chat.err = ""
	m.chat.follow = true
	if m.chat.active == "" {
		if msg.notice != "" {
			m.chatNotice(msg.notice)
		}
		return m, m.chatChannelsCmd()
	}
	if msg.notice != "" {
		m.chat.pendingNotice = msg.notice
		return m, m.chatStateCmd(m.chat.active)
	}
	return m, tea.Batch(m.chatStateCmd(m.chat.active), m.chatChannelsCmd())
}

func (m Model) handleChatKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m.quitSession()
	}
	if m.chat.infoOpen {
		entries := m.chatModEntries()
		if m.chat.modIdx >= len(entries) {
			m.chat.modIdx = len(entries) - 1
		}
		if m.chat.modIdx < 0 {
			m.chat.modIdx = 0
		}
		switch k {
		case "esc", "q", "enter", "?":
			m.chat.infoOpen = false
			m.chat.modIdx = 0
			m.chat.err = ""
		case "up", "k":
			if m.chat.modIdx > 0 {
				m.chat.modIdx--
			}
		case "down", "j":
			if m.chat.modIdx < len(entries)-1 {
				m.chat.modIdx++
			}
		case "x", "d", "u":
			if len(entries) == 0 {
				m.chat.err = "no bans or invites to remove"
				return m, nil
			}
			entry := entries[m.chat.modIdx]
			channel := m.chat.active
			if entry.kind == "ban" {
				return m, m.chatActionCmd(channel, func(b ChatBackend) error {
					return b.ChatSetMode(channel, "-b "+entry.value)
				})
			}
			return m, m.chatActionCmd(channel, func(b ChatBackend) error {
				return b.ChatRevokeInvite(channel, entry.value)
			})
		}
		return m, nil
	}
	switch k {
	case "up":
		if m.chatHistoryStep(-1) {
			return m, nil
		}
		return m, nil
	case "down":
		if m.chatHistoryStep(1) {
			return m, nil
		}
		return m, nil
	case "esc":
		if m.chat.searchQuery != "" {
			m.chat.searchQuery = ""
			m.chat.searchHits = nil
			m.chat.err = ""
			m.chat.follow = true
			m.refreshChatViewport()
			return m, nil
		}
		if m.chat.directoryView {
			m.chat.directoryView = false
			m.chat.directory = nil
			m.chat.err = ""
			m.chat.follow = true
			m.refreshChatViewport()
			return m, nil
		}
		if m.chat.exportView != "" {
			m.chat.exportView = ""
			m.chat.err = ""
			m.chat.follow = true
			m.refreshChatViewport()
			return m, nil
		}
		return m, m.closeChat()
	case "tab", "shift+tab":
		if len(m.chat.channels) > 1 {
			cur := 0
			for i, ch := range m.chat.channels {
				if ch.Name == m.chat.active {
					cur = i
					break
				}
			}
			if k == "tab" {
				cur = (cur + 1) % len(m.chat.channels)
			} else {
				cur = (cur + len(m.chat.channels) - 1) % len(m.chat.channels)
			}
			m.chat.active = m.chat.channels[cur].Name
			m.chat.follow = true
			m.chat.err = ""
			return m, m.chatStateCmd(m.chat.active)
		}
		return m, nil
	case "pgup":
		if m.chat.searchQuery == "" && !m.chat.directoryView && m.chat.exportView == "" && m.chat.state.HasMore && len(m.chat.state.Messages) > 0 && m.chat.viewport.AtTop() {
			return m, m.chatOlderCmd(m.chat.active, m.chat.state.Messages[0].ID)
		}
		m.chat.follow = false
		m.chat.viewport.ScrollUp(5)
		return m, nil
	case "pgdown":
		m.chat.viewport.ScrollDown(5)
		return m, nil
	case "ctrl+t":
		m.chat.showTimestamps = !m.chat.showTimestamps
		m.refreshChatViewport()
		return m, nil
	case "enter":
		line := strings.TrimSpace(m.chat.input.Value())
		if line != "" {
			m.chatRemember(line)
		}
		m.chat.input.SetValue("")
		m.chat.err = ""
		if line == "" {
			return m, nil
		}
		if strings.HasPrefix(line, "/") {
			return m.handleChatCommand(line)
		}
		m.chat.follow = true
		return m, m.chatSendCmd("msg", line)
	}
	var cmd tea.Cmd
	m.chat.input, cmd = m.chat.input.Update(msg)
	return m, cmd
}

func (m *Model) chatRemember(line string) {
	if line == "" {
		return
	}
	if len(m.chat.history) == 0 || m.chat.history[len(m.chat.history)-1] != line {
		m.chat.history = append(m.chat.history, line)
	}
	m.chat.histIdx = len(m.chat.history)
}

func (m *Model) chatHistoryStep(delta int) bool {
	n := len(m.chat.history)
	if n == 0 {
		return false
	}
	idx := m.chat.histIdx + delta
	if idx < 0 {
		idx = 0
	}
	if idx > n {
		idx = n
	}
	m.chat.histIdx = idx
	if idx == n {
		m.chat.input.SetValue("")
	} else {
		m.chat.input.SetValue(m.chat.history[idx])
	}
	m.chat.input.CursorEnd()
	return true
}

func (m Model) chatSendCmd(kind, body string) tea.Cmd {
	channel := m.chat.active
	return m.chatActionCmd(channel, func(b ChatBackend) error {
		return b.ChatSend(channel, kind, body)
	})
}

func (m Model) handleChatCommand(line string) (tea.Model, tea.Cmd) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return m, nil
	}
	cmd := strings.ToLower(fields[0])
	if cmd == "/quit" || cmd == "/exit" || cmd == "/mail" {
		return m, m.closeChat()
	}
	if cmd == "/help" {
		m.chatNotice("commands: /join [#channel] [key] · /part · /topic [text] · /mode <modes> · /op|/deop <nick> · /voice|/devoice <nick> · /halfop|/dehalfop <nick> · /kick <nick> [reason] · /ban|/unban <mask> · /invite <nick> · /uninvite <nick> · /me <text> · /names · /list · /who [#channel] · /whois <nick> · /query <nick> · /msg <nick> <text> · /edit <id> <text> · /delete <id> · /reply <id> <text> · /away [message] · /timestamps [on|off] · /more · /info · /search <query> · /export [#channel] · /quit · ctrl+t toggles timestamps · `code` spans styled")
		m.chatNotice("modes: +m moderated · +t topic lock · +n no external · +i invite-only · +k <key> · +b <mask> ban · ranks: ~ founder · & admin · @ op · % halfop · + voice")
		return m, nil
	}
	if cmd == "/timestamps" || cmd == "/time" {
		arg := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, fields[0])))
		switch arg {
		case "on":
			m.chat.showTimestamps = true
		case "off":
			m.chat.showTimestamps = false
		default:
			m.chat.showTimestamps = !m.chat.showTimestamps
		}
		m.refreshChatViewport()
		return m, nil
	}
	if cmd == "/search" {
		query := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
		if query == "" {
			m.chat.searchQuery = ""
			m.chat.searchHits = nil
			m.chat.err = ""
			m.chat.follow = true
			m.refreshChatViewport()
			return m, nil
		}
		m.chat.searchQuery = query
		m.chat.searchHits = nil
		m.chat.err = ""
		return m, m.chatSearchCmd(query)
	}
	if cmd == "/join" {
		if len(fields) < 2 {
			m.chat.err = "usage: /join [#channel] [key]"
			return m, nil
		}
		key := ""
		if len(fields) > 2 {
			key = fields[2]
		}
		return m, m.chatJoinCmd(fields[1], key)
	}
	if cmd == "/list" {
		return m, m.chatDirectoryCmd()
	}
	if cmd == "/who" {
		channel := m.chat.active
		if len(fields) > 1 {
			channel = fields[1]
		}
		if channel == "" {
			m.chat.err = "usage: /who [#channel]"
			return m, nil
		}
		return m, m.chatWhoCmd(channel)
	}
	if cmd == "/whois" {
		if len(fields) < 2 {
			m.chat.err = "usage: /whois <nick>"
			return m, nil
		}
		return m, m.chatWhoisCmd(fields[1])
	}
	if cmd == "/query" || cmd == "/msg" {
		if len(fields) < 2 {
			m.chat.err = "usage: " + cmd + " <nick>"
			return m, nil
		}
		target := normalizeChatTarget(fields[1])
		if target == "" {
			m.chat.err = "usage: " + cmd + " <nick>"
			return m, nil
		}
		if cmd == "/query" {
			return m, m.chatJoinCmd(target, "")
		}
		text := strings.TrimSpace(strings.Join(fields[2:], " "))
		if text == "" {
			m.chat.err = "usage: /msg <nick> <text>"
			return m, nil
		}
		return m, m.chatDMCmd(target, text)
	}
	if cmd == "/away" {
		message := strings.TrimSpace(shmail.SanitizeHeader(strings.TrimPrefix(line, fields[0])))
		if len([]rune(message)) > 120 {
			m.chat.err = "away message is too long (max 120 characters)"
			return m, nil
		}
		notice := "you're back"
		if message != "" {
			notice = "you're now away: " + message
		}
		return m, m.chatActionCmdNotice(m.chat.active, notice, func(b ChatBackend) error { return b.ChatAway(message) })
	}
	if cmd == "/export" {
		channel := m.chat.active
		if len(fields) > 1 {
			channel = fields[1]
		}
		if channel == "" {
			m.chat.err = "usage: /export [#channel]"
			return m, nil
		}
		return m, m.chatExportCmd(channel)
	}
	if m.chat.active == "" {
		m.chat.err = "join a channel first — /join #general"
		return m, nil
	}
	switch cmd {
	case "/part":
		return m, m.chatPartCmd(m.chat.active)
	case "/reply":
		if len(fields) < 3 {
			m.chat.err = "usage: /reply <message-id> <text>"
			return m, nil
		}
		id, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			m.chat.err = "usage: /reply <message-id> <text>"
			return m, nil
		}
		text := strings.TrimSpace(strings.Join(fields[2:], " "))
		if text == "" {
			m.chat.err = "usage: /reply <message-id> <text>"
			return m, nil
		}
		return m, m.chatActionCmd(m.chat.active, func(b ChatBackend) error { return b.ChatReply(m.chat.active, id, text) })
	case "/more":
		if len(m.chat.state.Messages) == 0 || !m.chat.state.HasMore {
			m.chatNotice("no older messages")
			return m, nil
		}
		return m, m.chatOlderCmd(m.chat.active, m.chat.state.Messages[0].ID)
	case "/edit", "/delete":
		if len(fields) < 2 {
			m.chat.err = "usage: " + cmd + " <message-id>"
			return m, nil
		}
		id, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			m.chat.err = "usage: " + cmd + " <message-id>"
			return m, nil
		}
		if cmd == "/delete" {
			return m, m.chatActionCmd(m.chat.active, func(b ChatBackend) error { return b.ChatDelete(id) })
		}
		text := strings.TrimSpace(strings.Join(fields[2:], " "))
		if text == "" {
			m.chat.err = "usage: /edit <message-id> <text>"
			return m, nil
		}
		return m, m.chatActionCmd(m.chat.active, func(b ChatBackend) error { return b.ChatEdit(id, text) })
	case "/info", "/members":
		m.chat.infoOpen = true
		m.chat.modIdx = 0
		m.chat.err = ""
		return m, m.chatStateCmd(m.chat.active)
	case "/names":
		var names []string
		for _, mem := range m.chat.state.Members {
			names = append(names, chatMemberLabel(mem))
		}
		if len(names) == 0 {
			names = []string{"(no members)"}
		}
		m.chatNotice(m.chat.active + ": " + strings.Join(names, " "))
		return m, nil
	case "/topic":
		if len(fields) == 1 {
			topic := m.chat.state.Channel.Topic
			if topic == "" {
				topic = "(no topic)"
			}
			m.chatNotice("topic: " + topic)
			return m, nil
		}
		topic := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
		return m, m.chatActionCmd(m.chat.active, func(b ChatBackend) error {
			return b.ChatSetTopic(m.chat.active, topic)
		})
	case "/mode":
		if len(fields) < 2 {
			m.chat.err = "usage: /mode <modes>"
			return m, nil
		}
		modes := strings.Join(fields[1:], " ")
		return m, m.chatActionCmd(m.chat.active, func(b ChatBackend) error {
			return b.ChatSetMode(m.chat.active, modes)
		})
	case "/op", "/deop", "/voice", "/devoice", "/halfop", "/dehalfop":
		if len(fields) < 2 {
			m.chat.err = "usage: " + cmd + " <nick>"
			return m, nil
		}
		letter := map[string]string{"/op": "o", "/deop": "o", "/voice": "v", "/devoice": "v", "/halfop": "h", "/dehalfop": "h"}[cmd]
		sign := "+"
		if strings.HasPrefix(cmd, "/de") {
			sign = "-"
		}
		modes := sign + letter + " " + fields[1]
		return m, m.chatActionCmd(m.chat.active, func(b ChatBackend) error {
			return b.ChatSetMode(m.chat.active, modes)
		})
	case "/kick":
		if len(fields) < 2 {
			m.chat.err = "usage: /kick <nick> [reason]"
			return m, nil
		}
		target := fields[1]
		reason := strings.Join(fields[2:], " ")
		return m, m.chatActionCmd(m.chat.active, func(b ChatBackend) error {
			return b.ChatKick(m.chat.active, target, reason)
		})
	case "/ban", "/unban":
		if len(fields) < 2 {
			m.chat.err = "usage: " + cmd + " <mask>"
			return m, nil
		}
		sign := "+"
		if cmd == "/unban" {
			sign = "-"
		}
		modes := sign + "b " + fields[1]
		return m, m.chatActionCmd(m.chat.active, func(b ChatBackend) error {
			return b.ChatSetMode(m.chat.active, modes)
		})
	case "/invite":
		if len(fields) < 2 {
			m.chat.err = "usage: /invite <nick>"
			return m, nil
		}
		target := fields[1]
		return m, m.chatActionCmd(m.chat.active, func(b ChatBackend) error {
			return b.ChatInvite(m.chat.active, target)
		})
	case "/uninvite":
		if len(fields) < 2 {
			m.chat.err = "usage: /uninvite <nick>"
			return m, nil
		}
		target := fields[1]
		return m, m.chatActionCmd(m.chat.active, func(b ChatBackend) error {
			return b.ChatRevokeInvite(m.chat.active, target)
		})
	case "/me":
		text := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
		if text == "" {
			m.chat.err = "usage: /me <text>"
			return m, nil
		}
		m.chat.follow = true
		return m, m.chatSendCmd("me", text)
	default:
		m.chat.err = "unknown command — try /help"
		return m, nil
	}
}

func (m *Model) chatNotice(text string) {
	m.chat.state.Messages = append(m.chat.state.Messages, ChatMessage{Kind: "system", Body: text, CreatedAt: time.Now()})
	m.chat.follow = true
	m.refreshChatViewport()
}

func (m Model) chatSidebarWidth() int {
	if m.width >= 76 {
		return 28
	}
	return 0
}

func (m Model) chatPaneWidth() int {
	w := m.width
	if sw := m.chatSidebarWidth(); sw > 0 {
		w = m.width - sw - 1
	}
	if w < 20 {
		w = 20
	}
	return w
}

func (m Model) chatMessagesWidth() int {
	w := m.chatPaneWidth() - 2
	if w < 10 {
		w = 10
	}
	return w
}

func (m Model) chatMessagesHeight() int {
	h := m.mainHeight() - 3
	if h < 1 {
		h = 1
	}
	return h
}

func (m *Model) layoutChat() {
	m.chat.viewport.SetWidth(m.chatMessagesWidth())
	m.chat.viewport.SetHeight(m.chatMessagesHeight())
	m.chat.input.SetWidth(m.chatPaneWidth() - 4)
	m.refreshChatViewport()
}

func (m *Model) refreshChatViewport() {
	m.chat.viewport.SetContent(m.chatMessagesView(m.chatMessagesWidth()))
	if m.chat.follow {
		m.chat.viewport.GotoBottom()
	}
}

func (m Model) chatTimestampPrefix(at time.Time) string {
	if !m.chat.showTimestamps || at.IsZero() {
		return ""
	}
	loc := m.location()
	t := at.In(loc)
	now := time.Now().In(loc)
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04") + " "
	}
	return t.Format("Jan 2 15:04") + " "
}

func (m Model) chatMessagesView(width int) string {
	st := m.styles
	if m.chat.exportView != "" {
		return m.chat.exportView
	}
	if m.chat.searchQuery != "" {
		return m.chatSearchView(width)
	}
	if m.chat.directoryView {
		return m.chatDirectoryView(width)
	}
	if len(m.chat.state.Messages) == 0 {
		if m.chat.active == "" {
			return st.Dim.Render("Join a channel with /join #general")
		}
		return st.Dim.Render("No messages yet — say hi.")
	}
	ranks := make(map[string]int, len(m.chat.state.Members))
	for _, mem := range m.chat.state.Members {
		ranks[mem.Username] = mem.Rank
	}
	var lines []string
	for _, msg := range m.chat.state.Messages {
		ts := m.chatTimestampPrefix(msg.CreatedAt)
		tsStyled := ""
		if ts != "" {
			tsStyled = st.Faint.Render(ts)
		}
		if msg.Kind != "system" && msg.ReplyToID > 0 {
			name := msg.ReplyToUsername
			if name == "" {
				name = "message"
			}
			snippet := strings.Join(strings.Fields(msg.ReplyToSnippet), " ")
			if snippet == "" {
				snippet = "[deleted]"
			}
			quote := fmt.Sprintf("  ↳ %s: %s", name, snippet)
			lines = append(lines, st.Faint.Width(width).Render(ansi.Truncate(quote, width, "…")))
		}
		switch msg.Kind {
		case "system":
			body := strings.TrimPrefix(strings.TrimSpace(msg.Body), "* ")
			lines = append(lines, st.Faint.Width(width).Render(ts+"* "+body))
		case "me":
			if !msg.DeletedAt.IsZero() {
				line := tsStyled + st.FuchsiaText.Render("* "+msg.Username+" ") + st.Faint.Render("[message deleted]")
				lines = append(lines, lipgloss.NewStyle().Width(width).Render(line))
				continue
			}
			line := tsStyled + st.FuchsiaText.Render("* "+msg.Username+" ") + m.chatBodyView(msg.Body)
			if !msg.EditedAt.IsZero() {
				line += st.Dim.Render(" (edited)")
			}
			lines = append(lines, lipgloss.NewStyle().Width(width).Render(line))
		default:
			nick := chatRankPrefix(ranks[msg.Username]) + msg.Username
			if !msg.DeletedAt.IsZero() {
				line := tsStyled + st.IndigoText.Bold(true).Render("<"+nick+"> ") + st.Faint.Render("[message deleted]")
				lines = append(lines, lipgloss.NewStyle().Width(width).Render(line))
				continue
			}
			line := tsStyled + st.IndigoText.Bold(true).Render("<"+nick+"> ") + m.chatBodyView(msg.Body)
			if !msg.EditedAt.IsZero() {
				line += st.Dim.Render(" (edited)")
			}
			lines = append(lines, lipgloss.NewStyle().Width(width).Render(line))
		}
	}
	return strings.Join(lines, "\n")
}

func (m Model) chatDirectoryView(width int) string {
	st := m.styles
	joined := make(map[string]bool, len(m.chat.channels))
	for _, ch := range m.chat.channels {
		joined[ch.Name] = true
	}
	lines := []string{st.Faint.Width(width).Render(fmt.Sprintf("channel directory · %d channels", len(m.chat.directory)))}
	if len(m.chat.directory) == 0 {
		lines = append(lines, st.Dim.Render("No channels yet — /join #general to start one."))
		return strings.Join(lines, "\n")
	}
	for _, entry := range m.chat.directory {
		name := entry.Name
		if joined[name] {
			name += "*"
		}
		meta := fmt.Sprintf("%d member%s", entry.MemberCount, plural(entry.MemberCount))
		if entry.Modes != "" {
			meta = entry.Modes + " · " + meta
		}
		line := st.IndigoText.Render(name) + " " + st.Dim.Render(meta)
		if topic := strings.TrimSpace(entry.Topic); topic != "" {
			line += "  " + st.PreviewBody.Render(topic)
		}
		lines = append(lines, lipgloss.NewStyle().Width(width).Render(line))
	}
	lines = append(lines, st.Faint.Render("* joined · type /join #channel · esc close"))
	return strings.Join(lines, "\n")
}

func (m Model) chatSearchView(width int) string {
	st := m.styles
	word := "results"
	if len(m.chat.searchHits) == 1 {
		word = "result"
	}
	lines := []string{st.Faint.Width(width).Render(fmt.Sprintf("search: %s · %d %s", m.chat.searchQuery, len(m.chat.searchHits), word))}
	if len(m.chat.searchHits) == 0 {
		lines = append(lines, st.Dim.Render("No messages matched — esc clears search."))
		return strings.Join(lines, "\n")
	}
	for _, hit := range m.chat.searchHits {
		snippet := hit.Snippet
		if snippet == "" {
			snippet = strings.Join(strings.Fields(hit.Body), " ")
		}
		line := st.IndigoText.Render(hit.Channel+" ") + st.FuchsiaText.Render("<"+hit.Username+"> ") + st.PreviewBody.Render(snippet)
		lines = append(lines, lipgloss.NewStyle().Width(width).Render(line))
	}
	return strings.Join(lines, "\n")
}

func (m Model) chatBodyView(body string) string {
	st := m.styles
	var b strings.Builder
	renderPlain := func(part string) {
		for _, seg := range mention.Split(part) {
			if seg.Mention {
				b.WriteString(st.Mention.Render(seg.Text))
			} else {
				b.WriteString(renderInlineLinked(seg.Text, st.PreviewBody, st.PreviewLink, st.SearchMatch, nil, m.hyperlinks))
			}
		}
	}
	for len(body) > 0 {
		start := strings.IndexByte(body, '`')
		if start < 0 {
			renderPlain(body)
			break
		}
		if start > 0 {
			renderPlain(body[:start])
		}
		rest := body[start+1:]
		end := strings.IndexByte(rest, '`')
		if end < 0 {
			renderPlain(body[start:])
			break
		}
		code := rest[:end]
		if code == "" {
			renderPlain("``")
		} else {
			b.WriteString(st.Code.Render(shmail.SanitizeText(code)))
		}
		body = rest[end+1:]
	}
	return b.String()
}

func (m Model) chatSidebarView(width, height int) string {
	st := m.styles
	lines := make([]string, 0, height)
	header := st.ListHeader.Render("channels")
	if len(m.chat.channels) > 0 {
		header += " " + st.Dim.Render(fmt.Sprintf("· %d", len(m.chat.channels)))
	}
	lines = append(lines, padRight(" "+header, width))
	for _, ch := range m.chat.channels {
		marker := " "
		if ch.Name == m.chat.active {
			marker = st.Marker.Render("›")
		}
		dot := " "
		if ch.UnreadCount > 0 {
			dot = st.Dot.Render("●")
		}
		name := ch.Name
		if ch.Name == m.chat.active {
			name = st.SubjectSel.Render(name)
		} else if ch.UnreadCount > 0 {
			name = st.SubjectUnread.Render(name)
		} else {
			name = st.SubjectRead.Render(name)
		}
		line := " " + marker + " " + dot + " " + name
		if ch.MentionCount > 0 {
			line += " " + st.Mention.Render(fmt.Sprintf("@%d", ch.MentionCount))
		}
		lines = append(lines, padRight(line, width))
	}
	if len(m.chat.channels) == 0 {
		lines = append(lines, st.Dim.Render(" no channels — /join #general"))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}

func (m Model) chatMainView(width, height int) string {
	paneW := m.chatPaneWidth()
	sidebarW := m.chatSidebarWidth()
	right := m.chatPaneView(paneW, height)
	if sidebarW == 0 {
		return right
	}
	left := m.chatSidebarView(sidebarW, height)
	sep := strings.TrimSuffix(strings.Repeat(m.styles.Faint.Render("│")+"\n", height), "\n")
	return lipgloss.JoinHorizontal(lipgloss.Top, left, sep, right)
}

func (m Model) chatPaneView(width, height int) string {
	st := m.styles
	innerW := width - 2
	if innerW < 10 {
		innerW = 10
	}
	lines := make([]string, 0, height)
	header := ""
	if m.chat.active != "" {
		header = st.PreviewSubject.Render(m.chat.active)
		if topic := strings.TrimSpace(m.chat.state.Channel.Topic); topic != "" {
			if w := innerW - ansi.StringWidth(m.chat.active) - 4; w > 3 {
				header += "  " + st.Dim.Render(ansi.Truncate(topic, w, "…"))
			}
		}
	} else {
		header = st.Dim.Render("no channel")
	}
	lines = append(lines, " "+padRight(header, innerW)+" ")

	meta := ""
	if m.chat.active != "" {
		meta = fmt.Sprintf("%d member%s", m.chat.state.Channel.MemberCount, plural(m.chat.state.Channel.MemberCount))
		online, idle := 0, 0
		for _, mem := range m.chat.state.Members {
			if mem.Online {
				online++
				if mem.Idle {
					idle++
				}
			}
		}
		if online > 0 {
			meta += fmt.Sprintf(" · %d online", online)
			if idle > 0 {
				meta += fmt.Sprintf(" (%d idle)", idle)
			}
		}
		if modes := m.chat.state.Channel.Modes; modes != "" {
			meta = modes + " · " + meta
		}
		if len(m.chat.state.Bans) > 0 {
			meta += fmt.Sprintf(" · %d ban%s", len(m.chat.state.Bans), pluralS(len(m.chat.state.Bans)))
		}
	}
	lines = append(lines, " "+padRight(st.Dim.Render(ansi.Truncate(meta, innerW, "…")), innerW)+" ")

	vpLines := strings.Split(m.chat.viewport.View(), "\n")
	for i := 0; i < m.chatMessagesHeight(); i++ {
		line := ""
		if i < len(vpLines) {
			line = vpLines[i]
		}
		lines = append(lines, " "+padRight(line, innerW)+" ")
	}
	input := st.FuchsiaText.Render("› ") + m.chat.input.View()
	lines = append(lines, " "+padRight(input, innerW)+" ")
	for len(lines) < height {
		lines = append(lines, strings.Repeat(" ", width))
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}

func (m Model) chatModEntries() []chatModEntry {
	var out []chatModEntry
	for _, mask := range m.chat.state.Bans {
		out = append(out, chatModEntry{kind: "ban", value: mask})
	}
	for _, target := range m.chat.state.Invites {
		out = append(out, chatModEntry{kind: "invite", value: target})
	}
	return out
}

func (m Model) chatInfoModalView() string {
	st := m.styles
	w := 68
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6
	entries := m.chatModEntries()
	sel := m.chat.modIdx
	if sel >= len(entries) {
		sel = len(entries) - 1
	}
	if sel < 0 {
		sel = 0
	}
	var b strings.Builder
	ch := m.chat.state.Channel
	b.WriteString(st.ModalTitle.Render(ch.Name))
	if topic := strings.TrimSpace(ch.Topic); topic != "" {
		b.WriteString("  " + st.Dim.Render("· "+ansi.Truncate(topic, max(12, inner-24), "…")))
	}
	b.WriteString("\n\n")
	modes := ch.Modes
	if modes == "" {
		modes = "(none)"
	}
	b.WriteString(st.FieldLabelOn.Render("Modes") + "  " + st.PreviewBody.Render(modes) + "\n")
	b.WriteString("  " + st.Dim.Render("+m moderated · +t topic lock · +n no external · +i invite-only") + "\n")
	b.WriteString("  " + st.Dim.Render("+k <key> · +b <mask> · ranks ~ & @ % +") + "\n")
	b.WriteString(st.FieldLabelOn.Render("Members") + "\n")
	if len(m.chat.state.Members) == 0 {
		b.WriteString("  " + st.Dim.Render("(none)") + "\n")
	}
	for _, mem := range m.chat.state.Members {
		b.WriteString("  " + st.PreviewBody.Render(chatMemberLabel(mem)) + "\n")
	}
	row := func(idx int, text string) string {
		if idx == sel && len(entries) > 0 {
			return st.RowSelected.Render("› " + text)
		}
		return "  " + st.PreviewBody.Render(text)
	}
	idx := 0
	b.WriteString(st.FieldLabelOn.Render("Bans") + "\n")
	if len(m.chat.state.Bans) == 0 {
		b.WriteString("  " + st.Dim.Render("(none)") + "\n")
	} else {
		for _, mask := range m.chat.state.Bans {
			b.WriteString(row(idx, mask) + "\n")
			idx++
		}
	}
	b.WriteString(st.FieldLabelOn.Render("Invites") + "\n")
	if len(m.chat.state.Invites) == 0 {
		b.WriteString("  " + st.Dim.Render("(none)") + "\n")
	} else {
		for _, target := range m.chat.state.Invites {
			b.WriteString(row(idx, target) + "\n")
			idx++
		}
	}
	if m.chat.err != "" {
		b.WriteString("\n" + st.ErrorText.Render("! "+ansi.Truncate(m.chat.err, inner-2, "…")))
	}
	b.WriteString("\n")
	b.WriteString(st.ModalHint.Render("j/k select · x unban/revoke · esc close"))
	return st.ModalBox.Width(w).Render(b.String())
}

func (m Model) chatBottomView() string {
	st := m.styles
	rule := st.Faint.Render(strings.Repeat("─", m.width))
	left := st.Faint.Render("tab channel · ctrl+t time · enter send · /help commands · esc mail")
	right := ""
	if m.chat.err != "" {
		right = st.ErrorText.Render("! " + ansi.Truncate(m.chat.err, m.width/2-2, "…"))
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

func (m Model) chatView() string {
	header := m.headerView()
	mainH := m.mainHeight()
	main := m.chatMainView(m.width, mainH)
	bottom := m.chatBottomView()
	base := lipgloss.JoinVertical(lipgloss.Left, header, main, bottom)
	if m.chat.infoOpen {
		base = overlayCenter(base, m.chatInfoModalView(), m.width, m.height)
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
