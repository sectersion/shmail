package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type fakeChatBackend struct {
	channels   []ChatChannel
	state      ChatState
	calls      []string
	err        error
	searchHits []ChatSearchHit
	directory  []ChatDirectoryEntry
	whoMembers []ChatMember
	whois      ChatUserInfo
	export     ChatExport
	older      []ChatMessage
	olderMore  bool
}

func (f *fakeChatBackend) note(s string) { f.calls = append(f.calls, s) }

func (f *fakeChatBackend) ChatChannels() ([]ChatChannel, error) {
	f.note("channels")
	if f.err != nil {
		return nil, f.err
	}
	return f.channels, nil
}

func (f *fakeChatBackend) ChatJoin(name, key string) (ChatState, error) {
	f.note("join " + name + " " + key)
	if f.err != nil {
		return ChatState{}, f.err
	}
	found := false
	for _, ch := range f.channels {
		if ch.Name == name {
			found = true
			break
		}
	}
	if !found {
		f.channels = append(f.channels, ChatChannel{Name: name, MemberCount: 1})
	}
	f.state.Channel.Name = name
	return f.state, nil
}

func (f *fakeChatBackend) ChatPart(name string) error {
	f.note("part " + name)
	return f.err
}

func (f *fakeChatBackend) ChatState(name string) (ChatState, error) {
	f.note("state " + name)
	if f.err != nil {
		return ChatState{}, f.err
	}
	return f.state, nil
}

func (f *fakeChatBackend) ChatSend(name, kind, body string) error {
	f.note("send " + name + " " + kind + " " + body)
	if f.err != nil {
		return f.err
	}
	f.state.Messages = append(f.state.Messages, ChatMessage{Username: "oliver", Kind: kind, Body: body})
	return nil
}

func (f *fakeChatBackend) ChatMarkRead(name string, lastID int64) error {
	f.note("read " + name)
	return nil
}

func (f *fakeChatBackend) ChatSetTopic(name, topic string) error {
	f.note("topic " + name + " " + topic)
	return f.err
}

func (f *fakeChatBackend) ChatSetMode(name, modes string) error {
	f.note("mode " + name + " " + modes)
	return f.err
}

func (f *fakeChatBackend) ChatKick(name, target, reason string) error {
	f.note("kick " + name + " " + target + " " + reason)
	return f.err
}

func (f *fakeChatBackend) ChatInvite(name, target string) error {
	f.note("invite " + name + " " + target)
	return f.err
}

func (f *fakeChatBackend) ChatRevokeInvite(name, target string) error {
	f.note("uninvite " + name + " " + target)
	return f.err
}

func (f *fakeChatBackend) ChatSearch(query string) ([]ChatSearchHit, error) {
	f.note("search " + query)
	if f.err != nil {
		return nil, f.err
	}
	return f.searchHits, nil
}

func (f *fakeChatBackend) ChatDirectory() ([]ChatDirectoryEntry, error) {
	f.note("directory")
	if f.err != nil {
		return nil, f.err
	}
	return f.directory, nil
}

func (f *fakeChatBackend) ChatWho(channel string) ([]ChatMember, error) {
	f.note("who " + channel)
	if f.err != nil {
		return nil, f.err
	}
	return f.whoMembers, nil
}

func (f *fakeChatBackend) ChatWhois(username string) (ChatUserInfo, error) {
	f.note("whois " + username)
	if f.err != nil {
		return ChatUserInfo{}, f.err
	}
	return f.whois, nil
}

func (f *fakeChatBackend) ChatExport(channel string) (ChatExport, error) {
	f.note("export " + channel)
	if f.err != nil {
		return ChatExport{}, f.err
	}
	return f.export, nil
}

func (f *fakeChatBackend) ChatEdit(messageID int64, body string) error {
	f.note(fmt.Sprintf("edit %d %s", messageID, body))
	if f.err != nil {
		return f.err
	}
	for i := range f.state.Messages {
		if f.state.Messages[i].ID == messageID {
			f.state.Messages[i].Body = body
			f.state.Messages[i].EditedAt = time.Now()
		}
	}
	return nil
}

func (f *fakeChatBackend) ChatOlder(channel string, beforeID int64) ([]ChatMessage, bool, error) {
	f.note(fmt.Sprintf("older %s %d", channel, beforeID))
	if f.err != nil {
		return nil, false, f.err
	}
	return f.older, f.olderMore, nil
}

func (f *fakeChatBackend) ChatAway(message string) error {
	f.note("away " + message)
	if f.err != nil {
		return f.err
	}
	for i := range f.state.Members {
		if f.state.Members[i].Username == "oliver" {
			f.state.Members[i].Away = message
		}
	}
	return nil
}

func (f *fakeChatBackend) ChatReply(channel string, replyToID int64, body string) error {
	f.note(fmt.Sprintf("reply %s %d %s", channel, replyToID, body))
	if f.err != nil {
		return f.err
	}
	f.state.Messages = append(f.state.Messages, ChatMessage{
		ID: 999, Username: "oliver", Kind: "msg", Body: body,
		ReplyToID: replyToID, ReplyToUsername: "maya", ReplyToSnippet: "hello from chat",
	})
	return nil
}

func (f *fakeChatBackend) ChatDelete(messageID int64) error {
	f.note(fmt.Sprintf("delete %d", messageID))
	if f.err != nil {
		return f.err
	}
	for i := range f.state.Messages {
		if f.state.Messages[i].ID == messageID {
			f.state.Messages[i].Body = "[deleted]"
			f.state.Messages[i].DeletedAt = time.Now()
		}
	}
	return nil
}

func newChatTestModel(t *testing.T) (Model, *fakeChatBackend) {
	t.Helper()
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))
	fake := &fakeChatBackend{
		channels: []ChatChannel{{Name: "#general", Topic: "shmail lounge", Modes: "+m", MemberCount: 2, UnreadCount: 1}},
		state: ChatState{
			Channel: ChatChannel{Name: "#general", Topic: "shmail lounge", Modes: "+m", MemberCount: 2},
			Members: []ChatMember{{Username: "oliver", Rank: chatRankFounder}, {Username: "maya", Rank: chatRankVoice}},
			Messages: []ChatMessage{
				{ID: 1, Username: "oliver", Kind: "system", Body: "* oliver created #general"},
				{ID: 2, Username: "maya", Kind: "msg", Body: "hello from chat"},
			},
		},
	}
	m.chatBackend = fake
	return m, fake
}

func TestChatOpensAndSendsMessages(t *testing.T) {
	m, fake := newChatTestModel(t)
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)
	if m.screen != screenChat || m.chat.active != "#general" {
		t.Fatalf("screen=%v active=%q", m.screen, m.chat.active)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"channels", "#general", "shmail lounge", "hello from chat", "› "} {
		if !strings.Contains(view, want) {
			t.Fatalf("chat view missing %q:\n%s", want, view)
		}
	}

	m.chat.input.SetValue("hi everyone")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "send #general msg hi everyone") {
		t.Fatalf("calls = %v", fake.calls)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "hi everyone") {
		t.Fatalf("sent message not in view:\n%s", view)
	}
}

func TestChatCommandsAndPermissionErrors(t *testing.T) {
	m, fake := newChatTestModel(t)
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)

	m.chat.input.SetValue("/me waves")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "send #general me waves") {
		t.Fatalf("me calls = %v", fake.calls)
	}

	m.chat.input.SetValue("/op maya")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "mode #general +o maya") {
		t.Fatalf("op calls = %v", fake.calls)
	}

	m.chat.input.SetValue("/topic new topic")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "topic #general new topic") {
		t.Fatalf("topic calls = %v", fake.calls)
	}

	m.chat.input.SetValue("/kick maya spam")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "kick #general maya spam") {
		t.Fatalf("kick calls = %v", fake.calls)
	}

	m.chat.input.SetValue("/names")
	m, _ = press(t, m, "enter")
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "~oliver") || !strings.Contains(view, "+maya") {
		t.Fatalf("names missing:\n%s", view)
	}

	fake.err = errors.New("you don't have permission to do that")
	m.chat.input.SetValue("/mode +m")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !strings.Contains(ansi.Strip(m.View().Content), "don't have permission") {
		t.Fatalf("permission error not shown:\n%s", ansi.Strip(m.View().Content))
	}

	m, _ = press(t, m, "esc")
	if m.screen != screenInbox {
		t.Fatalf("esc should return to inbox, screen=%v", m.screen)
	}
}

func TestChatChannelSwitchAndJoin(t *testing.T) {
	m, fake := newChatTestModel(t)
	fake.channels = append(fake.channels, ChatChannel{Name: "#dev", Topic: "dev"})
	fake.state.Channel.Name = "#general"
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)

	m, cmd = press(t, m, "tab")
	m = settleCmd(t, m, cmd)
	if m.chat.active != "#dev" {
		t.Fatalf("tab active = %q", m.chat.active)
	}

	m.chat.input.SetValue("/join #new secret")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "join #new secret") || m.chat.active != "#new" {
		t.Fatalf("join calls=%v active=%q", fake.calls, m.chat.active)
	}

	// Tick reloads while the chat screen is open and stops after leaving.
	nm, tickCmd := m.Update(chatTickMsg{seq: m.chat.seq})
	m = nm.(Model)
	if tickCmd == nil {
		t.Fatal("chat tick should reschedule")
	}
	m, _ = press(t, m, "esc")
	nm, tickCmd = m.Update(chatTickMsg{seq: m.chat.seq})
	if tickCmd != nil {
		t.Fatal("chat tick should stop after leaving chat")
	}
}

func TestChatNamesShowsPresenceMarkers(t *testing.T) {
	m, fake := newChatTestModel(t)
	fake.state.Members = []ChatMember{
		{Username: "oliver", Rank: chatRankFounder, Online: true},
		{Username: "maya", Rank: chatRankVoice, Online: true, Idle: true},
		{Username: "arjun", Rank: chatRankOp, Away: "lunch"},
	}
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)
	m.chat.input.SetValue("/names")
	m, _ = press(t, m, "enter")
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"~oliver (online)", "+maya (idle)", "@arjun (away)", "2 online (1 idle)"} {
		if !strings.Contains(view, want) {
			t.Fatalf("names/presence missing %q:\n%s", want, view)
		}
	}
}

func containsCall(calls []string, want string) bool {
	for _, c := range calls {
		if c == want {
			return true
		}
	}
	return false
}

func TestChatMentionBadgesAndBell(t *testing.T) {
	m, fake := newChatTestModel(t)
	fake.channels[0].MentionCount = 2
	fake.state.Messages = append(fake.state.Messages, ChatMessage{ID: 3, Username: "maya", Kind: "msg", Body: "hey @oliver"})
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "@2") || !strings.Contains(view, "@oliver") {
		t.Fatalf("mention badge/body missing:\n%s", view)
	}
	if raw := m.chatBodyView("hey @oliver"); !strings.Contains(raw, "\x1b[") {
		t.Fatalf("mention should be styled: %q", raw)
	}

	// A new mention after the initial load rings the terminal bell and sets
	// the window title.
	fake.channels[0].MentionCount = 3
	m.chat.mentionTotal = 2
	m.chat.mentionInit = true
	nm, cmd := m.finishChatChannels(chatChannelsMsg{channels: fake.channels})
	m = nm.(Model)
	if cmd == nil {
		t.Fatal("new mention should return a notification command")
	}
	raw, ok := rawFromCmd(cmd)
	if !ok || !strings.Contains(raw, "\x07") || !strings.Contains(raw, "3 mentions") {
		t.Fatalf("raw notification = %q, ok=%v", raw, ok)
	}

	// First load is silent.
	m2, _ := newChatTestModel(t)
	m2.chat.mentionInit = false
	fake.channels[0].MentionCount = 1
	_, cmd = m2.finishChatChannels(chatChannelsMsg{channels: fake.channels})
	if cmd != nil {
		if raw, ok := rawFromCmd(cmd); ok {
			t.Fatalf("initial load should not ring: %q", raw)
		}
	}
}

func rawFromCmd(cmd tea.Cmd) (string, bool) {
	if cmd == nil {
		return "", false
	}
	switch msg := cmd().(type) {
	case tea.RawMsg:
		s, ok := msg.Msg.(string)
		return s, ok
	case tea.BatchMsg:
		for _, c := range msg {
			if s, ok := rawFromCmd(c); ok {
				return s, true
			}
		}
	}
	return "", false
}

func TestChatSearchShowsSnippetsAndClears(t *testing.T) {
	m, fake := newChatTestModel(t)
	fake.searchHits = []ChatSearchHit{
		{ID: 9, Channel: "#general", Username: "maya", Body: "a searchable phrase", Snippet: "a searchable phrase"},
		{ID: 10, Channel: "#dev", Username: "arjun", Body: "another match", Snippet: "another match"},
	}
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)

	m.chat.input.SetValue("/search searchable")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "search searchable") {
		t.Fatalf("calls = %v", fake.calls)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"search: searchable", "2 results", "#general", "<maya>", "a searchable phrase", "#dev"} {
		if !strings.Contains(view, want) {
			t.Fatalf("search view missing %q:\n%s", want, view)
		}
	}

	// esc clears search instead of leaving chat.
	m, _ = press(t, m, "esc")
	if m.screen != screenChat || m.chat.searchQuery != "" {
		t.Fatalf("esc should clear search: screen=%v query=%q", m.screen, m.chat.searchQuery)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "hello from chat") {
		t.Fatalf("messages should return after clearing search:\n%s", view)
	}
}

func TestChatDirectoryWhoWhoisAndInfoModal(t *testing.T) {
	m, fake := newChatTestModel(t)
	fake.directory = []ChatDirectoryEntry{
		{Name: "#general", Topic: "shmail lounge", MemberCount: 2, Modes: "+m"},
		{Name: "#dev", Topic: "build chat", MemberCount: 1},
	}
	fake.whoMembers = []ChatMember{{Username: "maya", Rank: chatRankOp, Online: true}, {Username: "arjun", Rank: chatRankNone, Online: true, Idle: true}}
	fake.whois = ChatUserInfo{Username: "maya", Online: true, Channels: []string{"#general", "#dev"}}
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)

	m.chat.input.SetValue("/list")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"channel directory", "#general*", "+m", "2 members", "shmail lounge", "#dev", "build chat"} {
		if !strings.Contains(view, want) {
			t.Fatalf("directory view missing %q:\n%s", want, view)
		}
	}
	m, _ = press(t, m, "esc")
	if m.screen != screenChat || m.chat.directoryView {
		t.Fatalf("esc should close directory: screen=%v dir=%v", m.screen, m.chat.directoryView)
	}

	m.chat.input.SetValue("/who #dev")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "who #dev") {
		t.Fatalf("calls = %v", fake.calls)
	}
	view = ansi.Strip(m.View().Content)
	for _, want := range []string{"#dev: @maya (online) arjun (idle)"} {
		if !strings.Contains(view, want) {
			t.Fatalf("who view missing %q:\n%s", want, view)
		}
	}

	m.chat.input.SetValue("/whois maya")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	view = ansi.Strip(m.View().Content)
	for _, want := range []string{"maya — online", "channels: #general, #dev"} {
		if !strings.Contains(view, want) {
			t.Fatalf("whois view missing %q:\n%s", want, view)
		}
	}

	fake.state.Bans = []string{"bad*"}
	fake.state.Invites = []string{"arjun"}
	m.chat.input.SetValue("/info")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !m.chat.infoOpen {
		t.Fatal("info modal should be open")
	}
	view = ansi.Strip(m.View().Content)
	for _, want := range []string{"#general", "+m", "Members", "~oliver", "Bans", "bad*", "Invites", "arjun"} {
		if !strings.Contains(view, want) {
			t.Fatalf("info modal missing %q:\n%s", want, view)
		}
	}
	m, _ = press(t, m, "esc")
	if m.chat.infoOpen || m.screen != screenChat {
		t.Fatalf("esc should close info modal: open=%v screen=%v", m.chat.infoOpen, m.screen)
	}
}

func TestChatModerationModalAndUninvite(t *testing.T) {
	m, fake := newChatTestModel(t)
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)
	fake.state.Bans = []string{"bad*", "troll*"}
	fake.state.Invites = []string{"arjun"}

	m.chat.input.SetValue("/info")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !m.chat.infoOpen {
		t.Fatal("info modal should be open")
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"› bad*", "troll*", "arjun", "+m moderated", "j/k select"} {
		if !strings.Contains(view, want) {
			t.Fatalf("moderation modal missing %q:\n%s", want, view)
		}
	}

	// j moves to the second ban; x removes it with -b.
	m, _ = press(t, m, "j")
	m, cmd = press(t, m, "x")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "mode #general -b troll*") {
		t.Fatalf("ban removal calls = %v", fake.calls)
	}
	// j moves to the invite; x revokes it.
	m, _ = press(t, m, "j")
	m, cmd = press(t, m, "x")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "uninvite #general arjun") {
		t.Fatalf("invite revoke calls = %v", fake.calls)
	}
	m, _ = press(t, m, "esc")
	if m.chat.infoOpen || m.screen != screenChat {
		t.Fatalf("esc should close moderation modal: open=%v screen=%v", m.chat.infoOpen, m.screen)
	}

	m.chat.input.SetValue("/uninvite maya")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "uninvite #general maya") {
		t.Fatalf("/uninvite calls = %v", fake.calls)
	}

	m.chat.input.SetValue("/help")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	var help string
	for _, msg := range m.chat.state.Messages {
		if msg.Kind == "system" {
			help += msg.Body + "\n"
		}
	}
	for _, want := range []string{"/uninvite <nick>", "modes: +m moderated", "+i invite-only", "ranks: ~ founder"} {
		if !strings.Contains(help, want) {
			t.Fatalf("help missing %q:\n%s", want, help)
		}
	}
}

func TestChatLayoutFitsAllSizes(t *testing.T) {
	sizes := [][2]int{{140, 40}, {120, 34}, {100, 30}, {80, 24}, {68, 22}, {60, 20}}
	for _, sz := range sizes {
		m, fake := newChatTestModel(t)
		nm, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		m = nm.(Model)
		m, cmd := press(t, m, ":", "i", "r", "c", "enter")
		m = settleCmd(t, m, cmd)
		check := func(label string) {
			t.Helper()
			view := m.View().Content
			lines := strings.Split(view, "\n")
			if len(lines) > sz[1] {
				t.Errorf("%s at %dx%d: %d lines, want <= %d", label, sz[0], sz[1], len(lines), sz[1])
			}
			for i, line := range lines {
				if w := ansi.StringWidth(line); w > sz[0] {
					t.Errorf("%s at %dx%d: line %d width %d > %d: %q", label, sz[0], sz[1], i+1, w, sz[0], ansi.Strip(line))
				}
			}
		}
		check("chat")
		fake.state.Bans = []string{"bad*"}
		fake.state.Invites = []string{"arjun"}
		m.chat.input.SetValue("/info")
		m, cmd = press(t, m, "enter")
		m = settleCmd(t, m, cmd)
		check("chat-info")
	}
}

func TestChatExportView(t *testing.T) {
	m, fake := newChatTestModel(t)
	fake.export = ChatExport{
		Channel: "#general", Topic: "shmail lounge", Modes: "+m",
		Messages: []ChatMessage{
			{ID: 1, Username: "oliver", Kind: "system", Body: "created #general", CreatedAt: time.Date(2027, 1, 1, 6, 0, 0, 0, time.UTC)},
			{ID: 2, Username: "maya", Kind: "msg", Body: "hello export", CreatedAt: time.Date(2027, 1, 1, 6, 1, 0, 0, time.UTC)},
		},
	}
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)
	m.chat.input.SetValue("/export #general")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "export #general") {
		t.Fatalf("calls = %v", fake.calls)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"# #general — shmail lounge (+m)", "2027-01-01T06:01:00Z <maya> hello export", "2027-01-01T06:00:00Z * created #general"} {
		if !strings.Contains(view, want) {
			t.Fatalf("export view missing %q:\n%s", want, view)
		}
	}
	m, _ = press(t, m, "esc")
	if m.chat.exportView != "" || m.screen != screenChat {
		t.Fatalf("esc should close export view: export=%v screen=%v", m.chat.exportView != "", m.screen)
	}
}

func TestLabChatWorkspaceOpens(t *testing.T) {
	m := newTestLab(120, 34)
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)
	if m.screen != screenChat || m.chat.active != "#general" {
		t.Fatalf("lab chat screen=%v active=%q", m.screen, m.chat.active)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"channels", "#general", "@oliver", "3 members"} {
		if !strings.Contains(view, want) {
			t.Fatalf("lab chat missing %q:\n%s", want, view)
		}
	}
	m.chat.input.SetValue("/search TUI")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "the TUI looks great") {
		t.Fatalf("lab chat search missing result:\n%s", view)
	}
}

func TestChatDirectMessageCommands(t *testing.T) {
	m, fake := newChatTestModel(t)
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)

	m.chat.input.SetValue("/msg maya hello dm")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.chat.active != "@maya" {
		t.Fatalf("active after /msg = %q", m.chat.active)
	}
	if !containsCall(fake.calls, "join @maya ") || !containsCall(fake.calls, "send @maya msg hello dm") {
		t.Fatalf("calls = %v", fake.calls)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "hello dm") || !strings.Contains(view, "@maya") {
		t.Fatalf("DM view missing content:\n%s", view)
	}

	m.chat.input.SetValue("/query arjun")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.chat.active != "@arjun" || !containsCall(fake.calls, "join @arjun ") {
		t.Fatalf("query active=%q calls=%v", m.chat.active, fake.calls)
	}
}

func TestChatEditDeleteCommands(t *testing.T) {
	m, fake := newChatTestModel(t)
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)

	m.chat.input.SetValue("/edit 2 updated text")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "edit 2 updated text") {
		t.Fatalf("calls = %v", fake.calls)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "updated text") || !strings.Contains(view, "(edited)") {
		t.Fatalf("edited message missing:\n%s", view)
	}

	m.chat.input.SetValue("/delete 2")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "delete 2") {
		t.Fatalf("calls = %v", fake.calls)
	}
	view = ansi.Strip(m.View().Content)
	if !strings.Contains(view, "[message deleted]") || strings.Contains(view, "updated text") {
		t.Fatalf("deleted message view:\n%s", view)
	}
}

func TestChatHistoryPaginationUI(t *testing.T) {
	m, fake := newChatTestModel(t)
	fake.state.Messages = []ChatMessage{
		{ID: 100, Username: "oliver", Kind: "system", Body: "oliver created #general"},
		{ID: 101, Username: "maya", Kind: "msg", Body: "latest message"},
	}
	fake.state.HasMore = true
	fake.older = []ChatMessage{{ID: 99, Username: "maya", Kind: "msg", Body: "older message"}}
	fake.olderMore = true
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)

	m.chat.input.SetValue("/more")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "older #general 100") {
		t.Fatalf("calls = %v", fake.calls)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "older message") || !strings.Contains(view, "latest message") {
		t.Fatalf("older page not merged:\n%s", view)
	}
	if len(m.chat.state.Messages) != 3 || !m.chat.state.HasMore {
		t.Fatalf("state after older page = len %d hasMore %v", len(m.chat.state.Messages), m.chat.state.HasMore)
	}

	// Scrolling to the top and pressing pgup loads the next older page.
	m.chat.viewport.GotoTop()
	fake.older = []ChatMessage{{ID: 98, Username: "arjun", Kind: "msg", Body: "oldest message"}}
	fake.olderMore = false
	m, cmd = press(t, m, "pgup")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "older #general 99") {
		t.Fatalf("pgup calls = %v", fake.calls)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "oldest message") {
		t.Fatalf("oldest page missing:\n%s", view)
	}
	if len(m.chat.state.Messages) != 4 || m.chat.state.HasMore {
		t.Fatalf("state after final page = len %d hasMore %v", len(m.chat.state.Messages), m.chat.state.HasMore)
	}
}

func TestChatAwayCommandAndNotice(t *testing.T) {
	m, fake := newChatTestModel(t)
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)

	m.chat.input.SetValue("/away lunch")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "away lunch") {
		t.Fatalf("away calls = %v", fake.calls)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "you're now away: lunch") {
		t.Fatalf("away view missing notice:\n%s", view)
	}
	m.chat.input.SetValue("/names")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "oliver (away)") {
		t.Fatalf("names view missing away status:\n%s", view)
	}

	m.chat.input.SetValue("/away")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "away ") {
		t.Fatalf("clear away calls = %v", fake.calls)
	}
	view = ansi.Strip(m.View().Content)
	if !strings.Contains(view, "you're back") {
		t.Fatalf("back view missing notice:\n%s", view)
	}
	m.chat.input.SetValue("/names")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if view := ansi.Strip(m.View().Content); strings.Contains(view, "oliver (away)") {
		t.Fatalf("names view still away:\n%s", view)
	}

	m.chat.input.SetValue("/away " + strings.Repeat("x", 121))
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "max 120") {
		t.Fatalf("long away message not rejected:\n%s", view)
	}
}

func TestChatReplyCommandAndQuoteRendering(t *testing.T) {
	m, fake := newChatTestModel(t)
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)

	m.chat.input.SetValue("/reply 2 quoted reply")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !containsCall(fake.calls, "reply #general 2 quoted reply") {
		t.Fatalf("calls = %v", fake.calls)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"↳ maya: hello from chat", "quoted reply"} {
		if !strings.Contains(view, want) {
			t.Fatalf("reply view missing %q:\n%s", want, view)
		}
	}
}
