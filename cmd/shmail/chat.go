package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
)

func (b inboxBackend) ChatChannels() ([]tui.ChatChannel, error) {
	b.TouchPresence()
	channels, err := b.st.ListChatChannels(b.user.ID)
	if err != nil {
		return nil, chatFriendlyErr(err)
	}
	if len(channels) == 0 {
		if _, err := b.st.JoinChatChannel(b.user.ID, "#general", "", time.Now()); err != nil {
			return nil, chatFriendlyErr(err)
		}
		channels, err = b.st.ListChatChannels(b.user.ID)
		if err != nil {
			return nil, chatFriendlyErr(err)
		}
	}
	out := make([]tui.ChatChannel, 0, len(channels))
	for _, ch := range channels {
		out = append(out, tui.ChatChannel{
			Kind:         ch.Kind,
			Name:         ch.Name,
			Topic:        ch.Topic,
			Modes:        ch.ModeString(),
			MemberCount:  ch.MemberCount,
			UnreadCount:  ch.UnreadCount,
			MentionCount: ch.MentionCount,
		})
	}
	return out, nil
}

func (b inboxBackend) ChatJoin(name, key string) (tui.ChatState, error) {
	state, err := b.st.JoinChatChannel(b.user.ID, name, key, time.Now())
	if err != nil {
		return tui.ChatState{}, chatFriendlyErr(err)
	}
	b.ChatSetActive(state.Channel.Name)
	return b.chatStateFromStore(state), nil
}

func (b inboxBackend) ChatPart(name string) error {
	err := chatFriendlyErr(b.st.PartChatChannel(b.user.ID, name, time.Now()))
	if err == nil {
		b.ChatSetActive("")
	}
	return err
}

func (b inboxBackend) ChatState(name string) (tui.ChatState, error) {
	b.TouchPresence()
	state, err := b.st.ChatChannelState(b.user.ID, name)
	if err != nil {
		return tui.ChatState{}, chatFriendlyErr(err)
	}
	b.ChatSetActive(state.Channel.Name)
	return b.chatStateFromStore(state), nil
}

// ChatSetActive records which chat channel the session is viewing.
func (b inboxBackend) ChatSetActive(name string) {
	if b.presence != nil && b.sessionID != "" {
		b.presence.SetChatChannel(b.sessionID, name)
	}
}

func (b inboxBackend) ChatSend(name, kind, body string) error {
	_, err := b.st.PostChatMessage(b.user.ID, name, kind, body, time.Now())
	return chatFriendlyErr(err)
}

func (b inboxBackend) ChatMarkRead(name string, lastID int64) error {
	return b.st.MarkChatRead(b.user.ID, name, lastID)
}

func (b inboxBackend) ChatSetTopic(name, topic string) error {
	return chatFriendlyErr(b.st.SetChatTopic(b.user.ID, name, topic, time.Now()))
}

func (b inboxBackend) ChatSetMode(name, modes string) error {
	parts := strings.Fields(modes)
	if len(parts) == 0 {
		return errors.New("usage: /mode <modes>")
	}
	modeStr := parts[0]
	if !strings.HasPrefix(modeStr, "+") && !strings.HasPrefix(modeStr, "-") {
		modeStr = "+" + modeStr
	}
	params := parts[1:]
	pi := 0
	adding := true
	now := time.Now()
	for _, r := range modeStr {
		switch r {
		case '+':
			adding = true
		case '-':
			adding = false
		case 'm', 't', 'n', 'i':
			if err := b.st.SetChatFlag(b.user.ID, name, string(r), adding, now); err != nil {
				return chatFriendlyErr(err)
			}
		case 'k':
			key := ""
			if adding {
				if pi >= len(params) {
					return errors.New("mode +k needs a key")
				}
				key = params[pi]
				pi++
			}
			if err := b.st.SetChatKey(b.user.ID, name, key, now); err != nil {
				return chatFriendlyErr(err)
			}
		case 'b':
			if pi >= len(params) {
				return errors.New("mode +b/-b needs a mask")
			}
			mask := params[pi]
			pi++
			if err := b.st.SetChatBan(b.user.ID, name, mask, adding, now); err != nil {
				return chatFriendlyErr(err)
			}
		case 'v', 'h', 'o', 'a', 'q':
			if pi >= len(params) {
				return fmt.Errorf("mode %c needs a nick", r)
			}
			target := params[pi]
			pi++
			rank := map[rune]int{
				'v': store.ChatRankVoice,
				'h': store.ChatRankHalfop,
				'o': store.ChatRankOp,
				'a': store.ChatRankAdmin,
				'q': store.ChatRankFounder,
			}[r]
			if !adding {
				rank = store.ChatRankNone
			}
			if err := b.st.SetChatRank(b.user.ID, name, target, rank, now); err != nil {
				return chatFriendlyErr(err)
			}
		default:
			return fmt.Errorf("unknown mode %q", string(r))
		}
	}
	return nil
}

func (b inboxBackend) ChatKick(name, target, reason string) error {
	return chatFriendlyErr(b.st.KickChatMember(b.user.ID, name, target, reason, time.Now()))
}

func (b inboxBackend) ChatInvite(name, target string) error {
	return chatFriendlyErr(b.st.InviteChatUser(b.user.ID, name, target, time.Now()))
}

func (b inboxBackend) ChatRevokeInvite(name, target string) error {
	return chatFriendlyErr(b.st.RevokeChatInvite(b.user.ID, name, target, time.Now()))
}

func (b inboxBackend) ChatSearch(query string) ([]tui.ChatSearchHit, error) {
	b.TouchPresence()
	hits, err := b.st.SearchChatMessages(b.user.ID, query)
	if err != nil {
		return nil, errors.New("couldn't search chat right now — try again")
	}
	out := make([]tui.ChatSearchHit, 0, len(hits))
	for _, h := range hits {
		out = append(out, tui.ChatSearchHit{
			ID:        h.ID,
			Channel:   h.ChannelName,
			Username:  h.Username,
			Kind:      h.Kind,
			Body:      h.Body,
			Snippet:   h.Snippet,
			CreatedAt: h.CreatedAt,
		})
	}
	return out, nil
}

func (b inboxBackend) chatStateFromStore(state store.ChatChannelState) tui.ChatState {
	out := tui.ChatState{
		Channel: tui.ChatChannel{
			Kind:        state.Channel.Kind,
			Name:        state.Channel.Name,
			Topic:       state.Channel.Topic,
			Modes:       state.Channel.ModeString(),
			MemberCount: len(state.Members),
		},
		Bans:    state.Bans,
		Invites: state.Invites,
		HasMore: state.HasMore,
	}
	for _, m := range state.Members {
		out.Members = append(out.Members, b.chatMemberFromStore(m))
	}
	for _, msg := range state.Messages {
		out.Messages = append(out.Messages, tui.ChatMessage{
			ID:              msg.ID,
			Username:        msg.Username,
			Kind:            msg.Kind,
			Body:            msg.Body,
			CreatedAt:       msg.CreatedAt,
			EditedAt:        msg.EditedAt,
			DeletedAt:       msg.DeletedAt,
			ReplyToID:       msg.ReplyToID,
			ReplyToUsername: msg.ReplyToUsername,
			ReplyToSnippet:  msg.ReplyToSnippet,
		})
	}
	return out
}

func (b inboxBackend) ChatDirectory() ([]tui.ChatDirectoryEntry, error) {
	b.TouchPresence()
	entries, err := b.st.ListChatDirectory()
	if err != nil {
		return nil, errors.New("couldn't load the channel directory right now — try again")
	}
	out := make([]tui.ChatDirectoryEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, tui.ChatDirectoryEntry{
			Name:        e.Name,
			Topic:       e.Topic,
			Modes:       e.Modes,
			MemberCount: e.MemberCount,
			InviteOnly:  e.InviteOnly,
		})
	}
	return out, nil
}

func (b inboxBackend) ChatWho(channel string) ([]tui.ChatMember, error) {
	b.TouchPresence()
	members, err := b.st.ChatChannelMembersForUser(b.user.ID, channel)
	if err != nil {
		return nil, chatFriendlyErr(err)
	}
	out := make([]tui.ChatMember, 0, len(members))
	for _, m := range members {
		out = append(out, b.chatMemberFromStore(m))
	}
	return out, nil
}

func (b inboxBackend) ChatWhois(username string) (tui.ChatUserInfo, error) {
	b.TouchPresence()
	channels, err := b.st.SharedChatChannels(b.user.ID, username)
	if err != nil {
		return tui.ChatUserInfo{}, chatFriendlyErr(err)
	}
	name := strings.TrimSpace(username)
	info := tui.ChatUserInfo{Username: name, Channels: channels}
	if b.presence != nil {
		status := b.presence.UserStatus(name)
		info.Online = status.Sessions > 0
		info.Idle = status.Idle
		info.Away = status.Away
	}
	return info, nil
}

func (b inboxBackend) chatMemberFromStore(m store.ChatMember) tui.ChatMember {
	member := tui.ChatMember{Username: m.Username, Rank: m.Rank}
	if b.presence != nil {
		status := b.presence.UserStatus(m.Username)
		member.Online = status.Sessions > 0
		member.Idle = status.Idle
		member.Away = status.Away
	}
	return member
}

func (b inboxBackend) ChatAway(message string) error {
	if b.presence == nil || b.sessionID == "" {
		return errors.New("presence is unavailable")
	}
	message = strings.TrimSpace(mail.SanitizeHeader(message))
	if len([]rune(message)) > 120 {
		return errors.New("away message is too long (max 120 characters)")
	}
	b.presence.SetAway(b.sessionID, message)
	return nil
}

func (b inboxBackend) ChatReply(channel string, replyToID int64, body string) error {
	_, err := b.st.PostChatReply(b.user.ID, channel, "msg", body, replyToID, time.Now())
	return chatFriendlyErr(err)
}

func (b inboxBackend) ChatEdit(messageID int64, body string) error {
	_, err := b.st.EditChatMessage(b.user.ID, messageID, body, time.Now())
	return chatFriendlyErr(err)
}

func (b inboxBackend) ChatDelete(messageID int64) error {
	return chatFriendlyErr(b.st.DeleteChatMessage(b.user.ID, messageID, time.Now()))
}

func (b inboxBackend) ChatOlder(channel string, beforeID int64) ([]tui.ChatMessage, bool, error) {
	b.TouchPresence()
	msgs, hasMore, err := b.st.ChatMessagesBefore(b.user.ID, channel, beforeID, 100)
	if err != nil {
		return nil, false, chatFriendlyErr(err)
	}
	out := make([]tui.ChatMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, tui.ChatMessage{
			ID: m.ID, Username: m.Username, Kind: m.Kind, Body: m.Body, CreatedAt: m.CreatedAt,
			EditedAt: m.EditedAt, DeletedAt: m.DeletedAt,
			ReplyToID: m.ReplyToID, ReplyToUsername: m.ReplyToUsername, ReplyToSnippet: m.ReplyToSnippet,
		})
	}
	return out, hasMore, nil
}

func (b inboxBackend) ChatExport(channel string) (tui.ChatExport, error) {
	b.TouchPresence()
	ch, msgs, err := b.st.ExportChatChannel(b.user.ID, channel)
	if err != nil {
		return tui.ChatExport{}, chatFriendlyErr(err)
	}
	out := tui.ChatExport{Channel: ch.Name, Topic: ch.Topic, Modes: ch.ModeString()}
	for _, m := range msgs {
		out.Messages = append(out.Messages, tui.ChatMessage{
			ID: m.ID, Username: m.Username, Kind: m.Kind, Body: m.Body, CreatedAt: m.CreatedAt,
			EditedAt: m.EditedAt, DeletedAt: m.DeletedAt,
			ReplyToID: m.ReplyToID, ReplyToUsername: m.ReplyToUsername, ReplyToSnippet: m.ReplyToSnippet,
		})
	}
	return out, nil
}

func chatFriendlyErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrChatChannelNotFound):
		return errors.New("channel not found")
	case errors.Is(err, store.ErrChatNotMember):
		return errors.New("you're not in that channel")
	case errors.Is(err, store.ErrChatBanned):
		return errors.New("you're banned from that channel")
	case errors.Is(err, store.ErrChatInviteOnly):
		return errors.New("that channel is invite-only — ask for an invite")
	case errors.Is(err, store.ErrChatBadKey):
		return errors.New("wrong channel key")
	case errors.Is(err, store.ErrChatModerated):
		return errors.New("channel is moderated — you need voice to speak")
	case errors.Is(err, store.ErrChatPrivileges):
		return errors.New("you don't have permission to do that")
	case errors.Is(err, store.ErrChatUserNotFound):
		return errors.New("that user isn't registered")
	case errors.Is(err, store.ErrChatMessageNotFound):
		return errors.New("message not found")
	case errors.Is(err, store.ErrChatRateLimited):
		return errors.New("slow down — too many chat messages in a minute")
	case errors.Is(err, store.ErrChatDuplicate):
		return errors.New("duplicate message suppressed — wait a moment or say something new")
	case errors.Is(err, store.ErrChatInviteNotFound):
		return errors.New("no pending invite for that user")
	default:
		return err
	}
}
