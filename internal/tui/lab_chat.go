package tui

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// labChatBackend is an in-memory chat backend for the UI lab. It mirrors the
// store-backed backend closely enough to screenshot and demo the chat screen
// without a database or SSH session.
type labChatBackend struct {
	channels []string
	states   map[string]ChatState
}

func newLabChatBackend() *labChatBackend {
	base := time.Date(2027, 1, 1, 6, 0, 0, 0, time.UTC)
	b := &labChatBackend{states: map[string]ChatState{}}
	b.states["#general"] = ChatState{
		Channel: ChatChannel{Name: "#general", Topic: "shmail lounge", Modes: "+nt", MemberCount: 3, UnreadCount: 1, MentionCount: 1},
		Members: []ChatMember{
			{Username: "oliver", Rank: chatRankFounder, Online: true},
			{Username: "maya", Rank: chatRankOp, Online: true},
			{Username: "arjun", Rank: chatRankVoice, Online: true, Idle: true},
		},
		Messages: []ChatMessage{
			{ID: 1, Username: "oliver", Kind: "system", Body: "oliver created #general", CreatedAt: base.Add(-3 * time.Hour)},
			{ID: 2, Username: "maya", Kind: "msg", Body: "morning! welcome to shmail chat", CreatedAt: base.Add(-170 * time.Minute)},
			{ID: 3, Username: "arjun", Kind: "msg", Body: "this is email over SSH and IRC over SSH", CreatedAt: base.Add(-160 * time.Minute)},
			{ID: 4, Username: "maya", Kind: "msg", Body: "@oliver the TUI looks great in here", CreatedAt: base.Add(-150 * time.Minute)},
			{ID: 5, Username: "oliver", Kind: "msg", Body: "thanks! try /list and /search", CreatedAt: base.Add(-140 * time.Minute)},
		},
		Bans:    []string{"troll*"},
		Invites: []string{"friend"},
	}
	b.states["#dev"] = ChatState{
		Channel: ChatChannel{Name: "#dev", Topic: "build chat", Modes: "", MemberCount: 2},
		Members: []ChatMember{
			{Username: "oliver", Rank: chatRankFounder, Online: true},
			{Username: "maya", Rank: chatRankFounder, Online: true},
		},
		Messages: []ChatMessage{
			{ID: 6, Username: "maya", Kind: "system", Body: "maya created #dev", CreatedAt: base.Add(-2 * time.Hour)},
			{ID: 7, Username: "maya", Kind: "msg", Body: "shipping chat export next", CreatedAt: base.Add(-110 * time.Minute)},
		},
	}
	b.channels = []string{"#general", "#dev"}
	return b
}

func (b *labChatBackend) ChatChannels() ([]ChatChannel, error) {
	out := make([]ChatChannel, 0, len(b.channels))
	for _, name := range b.channels {
		st := b.states[name]
		ch := st.Channel
		ch.MemberCount = len(st.Members)
		out = append(out, ch)
	}
	return out, nil
}

func (b *labChatBackend) ChatJoin(name, _ string) (ChatState, error) {
	if st, ok := b.states[name]; ok {
		return st, nil
	}
	st := ChatState{
		Channel: ChatChannel{Name: name, MemberCount: 1},
		Members: []ChatMember{{Username: "oliver", Rank: chatRankFounder, Online: true}},
	}
	b.states[name] = st
	b.channels = append(b.channels, name)
	return st, nil
}

func (b *labChatBackend) ChatPart(name string) error {
	delete(b.states, name)
	for i, ch := range b.channels {
		if ch == name {
			b.channels = append(b.channels[:i], b.channels[i+1:]...)
			break
		}
	}
	return nil
}

func (b *labChatBackend) ChatState(name string) (ChatState, error) {
	st, ok := b.states[name]
	if !ok {
		return ChatState{}, errors.New("channel not found")
	}
	return st, nil
}

func (b *labChatBackend) ChatSend(name, kind, body string) error {
	st, ok := b.states[name]
	if !ok {
		return errors.New("channel not found")
	}
	nextID := int64(1)
	for _, s := range b.states {
		for _, m := range s.Messages {
			if m.ID >= nextID {
				nextID = m.ID + 1
			}
		}
	}
	st.Messages = append(st.Messages, ChatMessage{ID: nextID, Username: "oliver", Kind: kind, Body: body, CreatedAt: time.Date(2027, 1, 1, 7, 0, 0, 0, time.UTC)})
	b.states[name] = st
	return nil
}

func (b *labChatBackend) ChatMarkRead(name string, _ int64) error {
	if st, ok := b.states[name]; ok {
		st.Channel.UnreadCount = 0
		st.Channel.MentionCount = 0
		b.states[name] = st
	}
	return nil
}

func (b *labChatBackend) ChatSetTopic(name, topic string) error {
	if st, ok := b.states[name]; ok {
		st.Channel.Topic = topic
		b.states[name] = st
	}
	return nil
}

func (b *labChatBackend) ChatSetMode(name, modes string) error {
	if st, ok := b.states[name]; ok {
		if strings.HasPrefix(modes, "+") {
			st.Channel.Modes = strings.TrimSpace(strings.Fields(modes)[0])
		} else if strings.HasPrefix(modes, "-") {
			st.Channel.Modes = ""
		}
		b.states[name] = st
	}
	return nil
}

func (b *labChatBackend) ChatKick(name, target, _ string) error {
	if st, ok := b.states[name]; ok {
		out := st.Members[:0]
		for _, mem := range st.Members {
			if mem.Username != target {
				out = append(out, mem)
			}
		}
		st.Members = out
		b.states[name] = st
	}
	return nil
}

func (b *labChatBackend) ChatInvite(name, target string) error {
	if st, ok := b.states[name]; ok {
		st.Invites = append(st.Invites, target)
		b.states[name] = st
	}
	return nil
}

func (b *labChatBackend) ChatRevokeInvite(name, target string) error {
	if st, ok := b.states[name]; ok {
		out := st.Invites[:0]
		for _, invite := range st.Invites {
			if invite != target {
				out = append(out, invite)
			}
		}
		st.Invites = out
		b.states[name] = st
	}
	return nil
}

func (b *labChatBackend) ChatSearch(query string) ([]ChatSearchHit, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []ChatSearchHit
	for _, name := range b.channels {
		for _, m := range b.states[name].Messages {
			if q == "" || strings.Contains(strings.ToLower(m.Body), q) {
				out = append(out, ChatSearchHit{
					ID: m.ID, Channel: name, Username: m.Username, Kind: m.Kind,
					Body: m.Body, Snippet: m.Body, CreatedAt: m.CreatedAt,
				})
			}
		}
	}
	return out, nil
}

func (b *labChatBackend) ChatDirectory() ([]ChatDirectoryEntry, error) {
	var out []ChatDirectoryEntry
	for _, name := range b.channels {
		st := b.states[name]
		out = append(out, ChatDirectoryEntry{
			Name: name, Topic: st.Channel.Topic, Modes: st.Channel.Modes,
			MemberCount: len(st.Members), InviteOnly: strings.Contains(st.Channel.Modes, "i"),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (b *labChatBackend) ChatWho(channel string) ([]ChatMember, error) {
	st, ok := b.states[channel]
	if !ok {
		return nil, errors.New("channel not found")
	}
	return st.Members, nil
}

func (b *labChatBackend) ChatWhois(username string) (ChatUserInfo, error) {
	info := ChatUserInfo{Username: username, Online: true}
	for _, name := range b.channels {
		for _, mem := range b.states[name].Members {
			if mem.Username == username {
				info.Channels = append(info.Channels, name)
				info.Idle = mem.Idle
				info.Away = mem.Away
			}
		}
	}
	if len(info.Channels) == 0 {
		return ChatUserInfo{}, errors.New("that user isn't registered")
	}
	return info, nil
}

func (b *labChatBackend) ChatExport(channel string) (ChatExport, error) {
	st, ok := b.states[channel]
	if !ok {
		return ChatExport{}, errors.New("channel not found")
	}
	return ChatExport{Channel: st.Channel.Name, Topic: st.Channel.Topic, Modes: st.Channel.Modes, Messages: st.Messages}, nil
}

func (b *labChatBackend) ChatSetActive(string) {}

func (b *labChatBackend) ChatEdit(messageID int64, body string) error {
	for name, st := range b.states {
		for i := range st.Messages {
			if st.Messages[i].ID != messageID {
				continue
			}
			if !st.Messages[i].DeletedAt.IsZero() {
				return errors.New("message was deleted")
			}
			st.Messages[i].Body = body
			st.Messages[i].EditedAt = time.Date(2027, 1, 1, 7, 5, 0, 0, time.UTC)
			b.states[name] = st
			return nil
		}
	}
	return errors.New("message not found")
}

func (b *labChatBackend) ChatDelete(messageID int64) error {
	for name, st := range b.states {
		for i := range st.Messages {
			if st.Messages[i].ID != messageID {
				continue
			}
			st.Messages[i].Body = "[deleted]"
			st.Messages[i].DeletedAt = time.Date(2027, 1, 1, 7, 6, 0, 0, time.UTC)
			b.states[name] = st
			return nil
		}
	}
	return errors.New("message not found")
}

func (b *labChatBackend) ChatOlder(channel string, beforeID int64) ([]ChatMessage, bool, error) {
	st, ok := b.states[channel]
	if !ok {
		return nil, false, errors.New("channel not found")
	}
	var out []ChatMessage
	for _, m := range st.Messages {
		if m.ID < beforeID {
			out = append(out, m)
		}
	}
	return out, false, nil
}

func (b *labChatBackend) ChatAway(message string) error {
	for name, st := range b.states {
		for i := range st.Members {
			if st.Members[i].Username == "oliver" {
				st.Members[i].Away = message
				b.states[name] = st
				break
			}
		}
	}
	return nil
}

func (b *labChatBackend) ChatReply(channel string, replyToID int64, body string) error {
	st, ok := b.states[channel]
	if !ok {
		return errors.New("channel not found")
	}
	for _, m := range st.Messages {
		if m.ID != replyToID {
			continue
		}
		nextID := int64(1)
		for _, other := range b.states {
			for _, msg := range other.Messages {
				if msg.ID >= nextID {
					nextID = msg.ID + 1
				}
			}
		}
		st.Messages = append(st.Messages, ChatMessage{
			ID: nextID, Username: "oliver", Kind: "msg", Body: body,
			CreatedAt: time.Date(2027, 1, 1, 7, 8, 0, 0, time.UTC),
			ReplyToID: replyToID, ReplyToUsername: m.Username, ReplyToSnippet: m.Body,
		})
		b.states[channel] = st
		return nil
	}
	return errors.New("message not found")
}
