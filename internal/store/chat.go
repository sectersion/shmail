package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/mention"
)

// Chat membership ranks mirror IRC channel prefixes.
const (
	ChatMessagesPerMinute = 20
	ChatDuplicateWindow   = 15 * time.Second
)

const (
	ChatRankNone    = 0
	ChatRankVoice   = 1
	ChatRankHalfop  = 2
	ChatRankOp      = 3
	ChatRankAdmin   = 4
	ChatRankFounder = 5
)

var (
	ErrChatChannelNotFound = errors.New("chat: channel not found")
	ErrChatNotMember       = errors.New("chat: not a member")
	ErrChatBanned          = errors.New("chat: banned")
	ErrChatInviteOnly      = errors.New("chat: invite only")
	ErrChatBadKey          = errors.New("chat: bad channel key")
	ErrChatModerated       = errors.New("chat: moderated")
	ErrChatPrivileges      = errors.New("chat: insufficient privileges")
	ErrChatUserNotFound    = errors.New("chat: user not found")
	ErrChatMessageNotFound = errors.New("chat: message not found")
	ErrChatRateLimited     = errors.New("chat: rate limited")
	ErrChatDuplicate       = errors.New("chat: duplicate message")
	ErrChatInviteNotFound  = errors.New("chat: invite not found")
)

// ChatChannel is a channel row plus per-viewer stats for the channel list.
type ChatChannel struct {
	ID            int64
	Kind          string
	Name          string
	Topic         string
	TopicBy       string
	TopicAt       time.Time
	CreatedBy     int64
	CreatedAt     time.Time
	Moderated     bool
	TopicLock     bool
	NoExternal    bool
	InviteOnly    bool
	Key           string
	DMA           int64
	DMB           int64
	MemberCount   int
	UnreadCount   int
	MentionCount  int
	LastMessageAt time.Time
}

// ModeString returns the channel's active mode letters, e.g. "+mntk".
func (c ChatChannel) ModeString() string {
	var b strings.Builder
	b.WriteByte('+')
	if c.Moderated {
		b.WriteByte('m')
	}
	if c.TopicLock {
		b.WriteByte('t')
	}
	if c.NoExternal {
		b.WriteByte('n')
	}
	if c.InviteOnly {
		b.WriteByte('i')
	}
	if c.Key != "" {
		b.WriteByte('k')
	}
	if b.Len() == 1 {
		return ""
	}
	return b.String()
}

// ChatMember is one user in a channel with their rank.
type ChatMember struct {
	UserID   int64
	Username string
	Rank     int
	JoinedAt time.Time
}

// ChatMessage is one channel message (or system event).
type ChatMessage struct {
	ID              int64
	ChannelID       int64
	UserID          int64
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

// ChatChannelState is the full state of a channel for a member.
type ChatChannelState struct {
	Channel  ChatChannel
	Members  []ChatMember
	Messages []ChatMessage
	Bans     []string
	Invites  []string
	HasMore  bool
}

// ChatRankPrefix returns the IRC-style prefix for a rank.
func ChatRankPrefix(rank int) string {
	switch rank {
	case ChatRankVoice:
		return "+"
	case ChatRankHalfop:
		return "%"
	case ChatRankOp:
		return "@"
	case ChatRankAdmin:
		return "&"
	case ChatRankFounder:
		return "~"
	default:
		return ""
	}
}

// ChatRankLabel returns a human label for a rank.
func ChatRankLabel(rank int) string {
	switch rank {
	case ChatRankVoice:
		return "voice"
	case ChatRankHalfop:
		return "halfop"
	case ChatRankOp:
		return "op"
	case ChatRankAdmin:
		return "admin"
	case ChatRankFounder:
		return "founder"
	default:
		return "member"
	}
}

// NormalizeChatChannelName validates and lowercases a channel name.
func NormalizeChatChannelName(raw string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(raw))
	if name == "" {
		return "", errors.New("channel name is required")
	}
	if !strings.HasPrefix(name, "#") {
		name = "#" + name
	}
	if len(name) < 3 || len(name) > 31 {
		return "", errors.New("channel names are # followed by 2–30 letters, digits, _ or -")
	}
	for i, r := range name[1:] {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
		if i == 0 && r == '-' {
			ok = false
		}
		if !ok {
			return "", errors.New("channel names are # followed by 2–30 letters, digits, _ or -")
		}
	}
	return name, nil
}

const chatChannelColumns = `id, kind, name, topic, topic_by, topic_at, created_by, created_at, moderated, topic_lock, no_external, invite_only, channel_key, dm_a, dm_b`

func scanChatChannel(row interface{ Scan(...any) error }) (ChatChannel, error) {
	var (
		c                           ChatChannel
		topicAt, created            int64
		moderated, topicLock, noExt int
		inviteOnly                  int
		dmA, dmB                    sql.NullInt64
	)
	if err := row.Scan(&c.ID, &c.Kind, &c.Name, &c.Topic, &c.TopicBy, &topicAt, &c.CreatedBy, &created,
		&moderated, &topicLock, &noExt, &inviteOnly, &c.Key, &dmA, &dmB); err != nil {
		return ChatChannel{}, err
	}
	c.TopicAt = fromUnix(topicAt)
	c.CreatedAt = fromUnix(created)
	c.Moderated = moderated != 0
	c.TopicLock = topicLock != 0
	c.NoExternal = noExt != 0
	c.InviteOnly = inviteOnly != 0
	if dmA.Valid {
		c.DMA = dmA.Int64
	}
	if dmB.Valid {
		c.DMB = dmB.Int64
	}
	return c, nil
}

func isDMName(raw string) bool {
	return strings.HasPrefix(strings.TrimSpace(raw), "@")
}

func dmDisplayName(q dbtx, c ChatChannel, viewerID int64) (string, error) {
	peerID := c.DMB
	if c.DMA != viewerID {
		peerID = c.DMA
	}
	name, err := chatUsername(q, peerID)
	if err != nil {
		return "", err
	}
	return "@" + name, nil
}

// chatChannelForUser resolves a channel name or an @peer DM buffer. DM
// conversations are created on demand and always include both participants.
func chatChannelForUser(q dbtx, userID int64, rawName string, now time.Time) (ChatChannel, error) {
	raw := strings.TrimSpace(rawName)
	if !isDMName(raw) {
		name, err := NormalizeChatChannelName(raw)
		if err != nil {
			return ChatChannel{}, err
		}
		return chatChannelByName(q, name)
	}
	peerRaw := strings.TrimPrefix(raw, "@")
	peerID, peer, err := chatUserByName(q, peerRaw)
	if err != nil {
		return ChatChannel{}, err
	}
	if peerID == userID {
		return ChatChannel{}, errors.New("you can't message yourself")
	}
	a, b := userID, peerID
	if a > b {
		a, b = b, a
	}
	canonical := fmt.Sprintf("dm:%d:%d", a, b)
	if _, err := q.Exec(
		`INSERT OR IGNORE INTO chat_channels (kind, name, created_by, created_at, dm_a, dm_b) VALUES ('dm', ?, ?, ?, ?, ?)`,
		canonical, userID, now.Unix(), a, b,
	); err != nil {
		return ChatChannel{}, fmt.Errorf("create direct message: %w", err)
	}
	c, err := scanChatChannel(q.QueryRow(`SELECT `+chatChannelColumns+` FROM chat_channels WHERE name = ?`, canonical))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ChatChannel{}, ErrChatChannelNotFound
		}
		return ChatChannel{}, fmt.Errorf("lookup direct message: %w", err)
	}
	for _, uid := range []int64{a, b} {
		if _, err := q.Exec(
			`INSERT OR IGNORE INTO chat_members (channel_id, user_id, rank, joined_at, last_read_id) VALUES (?, ?, 0, ?, 0)`,
			c.ID, uid, now.Unix(),
		); err != nil {
			return ChatChannel{}, fmt.Errorf("add direct message member: %w", err)
		}
	}
	c.Name = "@" + peer
	return c, nil
}

func chatChannelByName(q dbtx, name string) (ChatChannel, error) {
	c, err := scanChatChannel(q.QueryRow(`SELECT `+chatChannelColumns+` FROM chat_channels WHERE name = ?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return ChatChannel{}, ErrChatChannelNotFound
	}
	if err != nil {
		return ChatChannel{}, fmt.Errorf("lookup chat channel: %w", err)
	}
	return c, nil
}

func chatUsername(q dbtx, userID int64) (string, error) {
	var username string
	err := q.QueryRow(`SELECT username FROM users WHERE id = ?`, userID).Scan(&username)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrChatUserNotFound
	}
	if err != nil {
		return "", fmt.Errorf("lookup chat user: %w", err)
	}
	return username, nil
}

func chatUserByName(q dbtx, raw string) (int64, string, error) {
	username := strings.ToLower(strings.TrimSpace(raw))
	var id int64
	var name string
	err := q.QueryRow(`SELECT id, username FROM users WHERE username = ?`, username).Scan(&id, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrChatUserNotFound
	}
	if err != nil {
		return 0, "", fmt.Errorf("lookup chat user: %w", err)
	}
	return id, name, nil
}

func chatMemberRank(q dbtx, channelID, userID int64) (int, error) {
	var rank int
	err := q.QueryRow(`SELECT rank FROM chat_members WHERE channel_id = ? AND user_id = ?`, channelID, userID).Scan(&rank)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrChatNotMember
	}
	if err != nil {
		return 0, fmt.Errorf("lookup chat member: %w", err)
	}
	return rank, nil
}

func chatIsBanned(q dbtx, channelID int64, username string) (bool, error) {
	rows, err := q.Query(`SELECT mask FROM chat_bans WHERE channel_id = ?`, channelID)
	if err != nil {
		return false, fmt.Errorf("list chat bans: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var mask string
		if err := rows.Scan(&mask); err != nil {
			return false, fmt.Errorf("scan chat ban: %w", err)
		}
		if chatMaskMatches(mask, username) {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("iterate chat bans: %w", err)
	}
	return false, nil
}

func chatMaskMatches(mask, username string) bool {
	mask = strings.ToLower(strings.TrimSpace(mask))
	username = strings.ToLower(strings.TrimSpace(username))
	if mask == "" || username == "" {
		return false
	}
	if !strings.ContainsAny(mask, "*?") {
		return mask == username
	}
	ok, err := path.Match(mask, username)
	return err == nil && ok
}

func insertChatSystemMessage(q dbtx, channelID, actorID int64, body string, now time.Time) error {
	body = strings.TrimSpace(mail.SanitizeHeader(body))
	if body == "" {
		return nil
	}
	if _, err := q.Exec(
		`INSERT INTO chat_messages (channel_id, user_id, kind, body, created_at) VALUES (?, ?, 'system', ?, ?)`,
		channelID, actorID, body, now.Unix(),
	); err != nil {
		return fmt.Errorf("insert chat system message: %w", err)
	}
	return nil
}

// JoinChatChannel joins a channel, creating it (with the joiner as founder)
// when it does not exist. It enforces bans, keys, and invite-only mode.
func (s *Store) JoinChatChannel(userID int64, rawName, key string, now time.Time) (ChatChannelState, error) {
	if isDMName(rawName) {
		if _, err := chatChannelForUser(s.db, userID, rawName, now); err != nil {
			return ChatChannelState{}, err
		}
		return s.ChatChannelState(userID, rawName)
	}
	name, err := NormalizeChatChannelName(rawName)
	if err != nil {
		return ChatChannelState{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return ChatChannelState{}, fmt.Errorf("begin join chat: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	username, err := chatUsername(tx, userID)
	if err != nil {
		return ChatChannelState{}, err
	}
	ch, err := chatChannelByName(tx, name)
	if errors.Is(err, ErrChatChannelNotFound) {
		res, err := tx.Exec(`INSERT INTO chat_channels (name, created_by, created_at) VALUES (?, ?, ?)`, name, userID, now.Unix())
		if err != nil {
			return ChatChannelState{}, fmt.Errorf("create chat channel: %w", err)
		}
		chID, err := res.LastInsertId()
		if err != nil {
			return ChatChannelState{}, fmt.Errorf("create chat channel: %w", err)
		}
		if _, err := tx.Exec(`INSERT INTO chat_members (channel_id, user_id, rank, joined_at) VALUES (?, ?, ?, ?)`, chID, userID, ChatRankFounder, now.Unix()); err != nil {
			return ChatChannelState{}, fmt.Errorf("insert chat founder: %w", err)
		}
		if err := insertChatSystemMessage(tx, chID, userID, "* "+username+" created "+name, now); err != nil {
			return ChatChannelState{}, err
		}
		if err := tx.Commit(); err != nil {
			return ChatChannelState{}, fmt.Errorf("commit join chat: %w", err)
		}
		return s.ChatChannelState(userID, name)
	}
	if err != nil {
		return ChatChannelState{}, err
	}

	banned, err := chatIsBanned(tx, ch.ID, username)
	if err != nil {
		return ChatChannelState{}, err
	}
	if banned {
		return ChatChannelState{}, ErrChatBanned
	}
	var member int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM chat_members WHERE channel_id = ? AND user_id = ?`, ch.ID, userID).Scan(&member); err != nil {
		return ChatChannelState{}, fmt.Errorf("check chat membership: %w", err)
	}
	if member == 0 {
		if ch.Key != "" && strings.TrimSpace(key) != ch.Key {
			return ChatChannelState{}, ErrChatBadKey
		}
		if ch.InviteOnly {
			res, err := tx.Exec(`DELETE FROM chat_invites WHERE channel_id = ? AND user_id = ?`, ch.ID, userID)
			if err != nil {
				return ChatChannelState{}, fmt.Errorf("consume chat invite: %w", err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return ChatChannelState{}, fmt.Errorf("consume chat invite: %w", err)
			}
			if n == 0 {
				return ChatChannelState{}, ErrChatInviteOnly
			}
		}
		if _, err := tx.Exec(`INSERT INTO chat_members (channel_id, user_id, rank, joined_at) VALUES (?, ?, 0, ?)`, ch.ID, userID, now.Unix()); err != nil {
			return ChatChannelState{}, fmt.Errorf("insert chat member: %w", err)
		}
		if err := insertChatSystemMessage(tx, ch.ID, userID, "* "+username+" joined "+name, now); err != nil {
			return ChatChannelState{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return ChatChannelState{}, fmt.Errorf("commit join chat: %w", err)
	}
	return s.ChatChannelState(userID, name)
}

// PartChatChannel leaves a channel; empty channels are removed.
func (s *Store) PartChatChannel(userID int64, rawName string, now time.Time) error {
	if isDMName(rawName) {
		return nil
	}
	name, err := NormalizeChatChannelName(rawName)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin part chat: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	ch, err := chatChannelByName(tx, name)
	if err != nil {
		return err
	}
	rank, err := chatMemberRank(tx, ch.ID, userID)
	if err != nil {
		return err
	}
	username, err := chatUsername(tx, userID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM chat_members WHERE channel_id = ? AND user_id = ?`, ch.ID, userID); err != nil {
		return fmt.Errorf("remove chat member: %w", err)
	}
	var remaining int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM chat_members WHERE channel_id = ?`, ch.ID).Scan(&remaining); err != nil {
		return fmt.Errorf("count chat members: %w", err)
	}
	if remaining == 0 {
		if _, err := tx.Exec(`DELETE FROM chat_channels WHERE id = ?`, ch.ID); err != nil {
			return fmt.Errorf("delete empty chat channel: %w", err)
		}
		return tx.Commit()
	}
	if err := insertChatSystemMessage(tx, ch.ID, userID, "* "+username+" left "+name, now); err != nil {
		return err
	}
	if rank == ChatRankFounder {
		var nextID int64
		var nextName string
		err := tx.QueryRow(
			`SELECT m.user_id, u.username FROM chat_members m JOIN users u ON u.id = m.user_id
			 WHERE m.channel_id = ? ORDER BY m.rank DESC, m.joined_at ASC, m.user_id ASC LIMIT 1`,
			ch.ID,
		).Scan(&nextID, &nextName)
		if err == nil {
			if _, err := tx.Exec(`UPDATE chat_members SET rank = ? WHERE channel_id = ? AND user_id = ?`, ChatRankFounder, ch.ID, nextID); err != nil {
				return fmt.Errorf("promote chat founder: %w", err)
			}
			if err := insertChatSystemMessage(tx, ch.ID, nextID, "* "+nextName+" is now founder of "+name, now); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit part chat: %w", err)
	}
	return nil
}

// ListChatChannels returns the channels userID has joined with member and
// unread counts.
func (s *Store) ListChatChannels(userID int64) ([]ChatChannel, error) {
	rows, err := s.db.Query(
		`SELECT `+chatChannelColumns+`,
		        (SELECT COUNT(*) FROM chat_members x WHERE x.channel_id = c.id),
		        (SELECT COUNT(*) FROM chat_messages m WHERE m.channel_id = c.id AND m.id > cm.last_read_id AND m.user_id <> ?),
		        COALESCE((SELECT MAX(m.created_at) FROM chat_messages m WHERE m.channel_id = c.id), c.created_at)
		 FROM chat_channels c JOIN chat_members cm ON cm.channel_id = c.id AND cm.user_id = ?
		 ORDER BY c.name`,
		userID, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list chat channels: %w", err)
	}
	defer rows.Close()
	var out []ChatChannel
	for rows.Next() {
		var (
			c                           ChatChannel
			topicAt, created, last      int64
			moderated, topicLock, noExt int
			inviteOnly                  int
			dmA, dmB                    sql.NullInt64
			memberCount, unread         int
		)
		if err := rows.Scan(&c.ID, &c.Kind, &c.Name, &c.Topic, &c.TopicBy, &topicAt, &c.CreatedBy, &created,
			&moderated, &topicLock, &noExt, &inviteOnly, &c.Key, &dmA, &dmB, &memberCount, &unread, &last); err != nil {
			return nil, fmt.Errorf("scan chat channel: %w", err)
		}
		c.TopicAt = fromUnix(topicAt)
		c.CreatedAt = fromUnix(created)
		c.LastMessageAt = fromUnix(last)
		c.Moderated = moderated != 0
		c.TopicLock = topicLock != 0
		c.NoExternal = noExt != 0
		c.InviteOnly = inviteOnly != 0
		if dmA.Valid {
			c.DMA = dmA.Int64
		}
		if dmB.Valid {
			c.DMB = dmB.Int64
		}
		c.MemberCount = memberCount
		c.UnreadCount = unread
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat channels: %w", err)
	}
	_ = rows.Close()
	for i := range out {
		if out[i].Kind == "dm" {
			name, err := dmDisplayName(s.db, out[i], userID)
			if err != nil {
				return nil, err
			}
			out[i].Name = name
		}
	}
	username, err := chatUsername(s.db, userID)
	if err != nil {
		return nil, err
	}
	mentionRows, err := s.db.Query(
		`SELECT m.channel_id, m.body
		 FROM chat_messages m JOIN chat_members cm ON cm.channel_id = m.channel_id AND cm.user_id = ?
		 WHERE m.id > cm.last_read_id AND m.user_id <> ? AND m.kind <> 'system'`,
		userID, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list chat mentions: %w", err)
	}
	mentions := make(map[int64]int)
	for mentionRows.Next() {
		var (
			channelID int64
			body      string
		)
		if err := mentionRows.Scan(&channelID, &body); err != nil {
			_ = mentionRows.Close()
			return nil, fmt.Errorf("scan chat mention: %w", err)
		}
		if mention.Contains(body, username) {
			mentions[channelID]++
		}
	}
	if err := mentionRows.Err(); err != nil {
		_ = mentionRows.Close()
		return nil, fmt.Errorf("iterate chat mentions: %w", err)
	}
	_ = mentionRows.Close()
	for i := range out {
		out[i].MentionCount = mentions[out[i].ID]
	}
	return out, nil
}

// ChatChannelState returns a member's view of a channel.
func (s *Store) ChatChannelState(userID int64, rawName string) (ChatChannelState, error) {
	var ch ChatChannel
	var err error
	if isDMName(rawName) {
		ch, err = chatChannelForUser(s.db, userID, rawName, time.Now())
	} else {
		var name string
		name, err = NormalizeChatChannelName(rawName)
		if err == nil {
			ch, err = chatChannelByName(s.db, name)
		}
	}
	if err != nil {
		return ChatChannelState{}, err
	}
	if _, err := chatMemberRank(s.db, ch.ID, userID); err != nil {
		return ChatChannelState{}, err
	}
	state := ChatChannelState{Channel: ch}

	memberRows, err := s.db.Query(
		`SELECT m.user_id, u.username, m.rank, m.joined_at
		 FROM chat_members m JOIN users u ON u.id = m.user_id
		 WHERE m.channel_id = ? ORDER BY m.rank DESC, u.username`,
		ch.ID,
	)
	if err != nil {
		return ChatChannelState{}, fmt.Errorf("list chat members: %w", err)
	}
	for memberRows.Next() {
		var (
			m      ChatMember
			joined int64
		)
		if err := memberRows.Scan(&m.UserID, &m.Username, &m.Rank, &joined); err != nil {
			_ = memberRows.Close()
			return ChatChannelState{}, fmt.Errorf("scan chat member: %w", err)
		}
		m.JoinedAt = fromUnix(joined)
		state.Members = append(state.Members, m)
	}
	if err := memberRows.Err(); err != nil {
		_ = memberRows.Close()
		return ChatChannelState{}, fmt.Errorf("iterate chat members: %w", err)
	}
	_ = memberRows.Close()
	state.Channel.MemberCount = len(state.Members)

	msgRows, err := s.db.Query(
		`SELECT m.id, m.channel_id, m.user_id, u.username, m.kind, m.body, m.created_at, m.edited_at, m.deleted_at,
		        m.reply_to_id, COALESCE(ru.username, ''), COALESCE(rm.body, '')
		 FROM chat_messages m JOIN users u ON u.id = m.user_id
		 LEFT JOIN chat_messages rm ON rm.id = m.reply_to_id
		 LEFT JOIN users ru ON ru.id = rm.user_id
		 WHERE m.channel_id = ? ORDER BY m.id DESC LIMIT 101`,
		ch.ID,
	)
	if err != nil {
		return ChatChannelState{}, fmt.Errorf("list chat messages: %w", err)
	}
	for msgRows.Next() {
		var (
			m               ChatMessage
			created, edited int64
			deleted         int64
			replyTo         int64
		)
		if err := msgRows.Scan(&m.ID, &m.ChannelID, &m.UserID, &m.Username, &m.Kind, &m.Body, &created, &edited, &deleted, &replyTo, &m.ReplyToUsername, &m.ReplyToSnippet); err != nil {
			_ = msgRows.Close()
			return ChatChannelState{}, fmt.Errorf("scan chat message: %w", err)
		}
		m.CreatedAt = fromUnix(created)
		if edited > 0 {
			m.EditedAt = fromUnix(edited)
		}
		if deleted > 0 {
			m.DeletedAt = fromUnix(deleted)
		}
		m.ReplyToID = replyTo
		state.Messages = append(state.Messages, m)
	}
	if err := msgRows.Err(); err != nil {
		_ = msgRows.Close()
		return ChatChannelState{}, fmt.Errorf("iterate chat messages: %w", err)
	}
	_ = msgRows.Close()
	if len(state.Messages) > 100 {
		state.Messages = state.Messages[:100]
		state.HasMore = true
	}
	for i, j := 0, len(state.Messages)-1; i < j; i, j = i+1, j-1 {
		state.Messages[i], state.Messages[j] = state.Messages[j], state.Messages[i]
	}

	banRows, err := s.db.Query(`SELECT mask FROM chat_bans WHERE channel_id = ? ORDER BY mask`, ch.ID)
	if err != nil {
		return ChatChannelState{}, fmt.Errorf("list chat bans: %w", err)
	}
	defer banRows.Close()
	for banRows.Next() {
		var mask string
		if err := banRows.Scan(&mask); err != nil {
			return ChatChannelState{}, fmt.Errorf("scan chat ban: %w", err)
		}
		state.Bans = append(state.Bans, mask)
	}
	if err := banRows.Err(); err != nil {
		return ChatChannelState{}, fmt.Errorf("iterate chat bans: %w", err)
	}
	_ = banRows.Close()
	inviteRows, err := s.db.Query(
		`SELECT u.username FROM chat_invites i JOIN users u ON u.id = i.user_id WHERE i.channel_id = ? ORDER BY u.username`,
		ch.ID,
	)
	if err != nil {
		return ChatChannelState{}, fmt.Errorf("list chat invites: %w", err)
	}
	defer inviteRows.Close()
	for inviteRows.Next() {
		var username string
		if err := inviteRows.Scan(&username); err != nil {
			return ChatChannelState{}, fmt.Errorf("scan chat invite: %w", err)
		}
		state.Invites = append(state.Invites, username)
	}
	if err := inviteRows.Err(); err != nil {
		return ChatChannelState{}, fmt.Errorf("iterate chat invites: %w", err)
	}
	return state, nil
}

// MarkChatRead advances a member's read marker for a channel.
func (s *Store) MarkChatRead(userID int64, rawName string, lastID int64) error {
	var chID int64
	if isDMName(rawName) {
		ch, err := chatChannelForUser(s.db, userID, rawName, time.Now())
		if err != nil {
			return err
		}
		chID = ch.ID
	} else {
		name, err := NormalizeChatChannelName(rawName)
		if err != nil {
			return err
		}
		if err := s.db.QueryRow(`SELECT id FROM chat_channels WHERE name = ?`, name).Scan(&chID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrChatChannelNotFound
			}
			return fmt.Errorf("lookup chat channel: %w", err)
		}
	}
	res, err := s.db.Exec(
		`UPDATE chat_members
		 SET last_read_id = CASE WHEN ? > last_read_id THEN ? ELSE last_read_id END
		 WHERE user_id = ? AND channel_id = ?`,
		lastID, lastID, userID, chID,
	)
	if err != nil {
		return fmt.Errorf("mark chat read: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("mark chat read: %w", err)
	}
	if n == 0 {
		return ErrChatNotMember
	}
	return nil
}

// PostChatMessage stores a channel message after enforcing membership and
// moderated mode (+m).
// PostChatMessage stores a channel message after enforcing membership,
// moderated mode (+m), rate limits, and duplicate suppression.
func (s *Store) PostChatMessage(userID int64, rawName, kind, body string, now time.Time) (ChatMessage, error) {
	return s.postChatMessage(userID, rawName, kind, body, 0, now)
}

// PostChatReply stores a message that quotes an earlier message in the same
// channel or DM.
func (s *Store) PostChatReply(userID int64, rawName, kind, body string, replyToID int64, now time.Time) (ChatMessage, error) {
	if replyToID <= 0 {
		return ChatMessage{}, errors.New("reply target is required")
	}
	return s.postChatMessage(userID, rawName, kind, body, replyToID, now)
}

func (s *Store) postChatMessage(userID int64, rawName, kind, body string, replyToID int64, now time.Time) (ChatMessage, error) {
	if kind != "me" {
		kind = "msg"
	}
	body = strings.TrimSpace(mail.SanitizeHeader(body))
	if body == "" {
		return ChatMessage{}, errors.New("message is empty")
	}
	if utf8.RuneCountInString(body) > 1000 {
		return ChatMessage{}, errors.New("message is too long (max 1000 characters)")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return ChatMessage{}, fmt.Errorf("begin post chat: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var ch ChatChannel
	if isDMName(rawName) {
		ch, err = chatChannelForUser(tx, userID, rawName, now)
	} else {
		var name string
		name, err = NormalizeChatChannelName(rawName)
		if err == nil {
			ch, err = chatChannelByName(tx, name)
		}
	}
	if err != nil {
		return ChatMessage{}, err
	}
	rank, err := chatMemberRank(tx, ch.ID, userID)
	if err != nil {
		return ChatMessage{}, err
	}
	username, err := chatUsername(tx, userID)
	if err != nil {
		return ChatMessage{}, err
	}
	banned, err := chatIsBanned(tx, ch.ID, username)
	if err != nil {
		return ChatMessage{}, err
	}
	if banned {
		return ChatMessage{}, ErrChatBanned
	}
	if ch.Moderated && rank < ChatRankVoice {
		return ChatMessage{}, ErrChatModerated
	}
	if err := checkChatPostLimits(tx, userID, ch.ID, body, now); err != nil {
		return ChatMessage{}, err
	}
	var replyUsername, replySnippet string
	if replyToID > 0 {
		var (
			replyChannel int64
			replyDeleted int64
		)
		err := tx.QueryRow(
			`SELECT m.channel_id, u.username, m.body, m.deleted_at
			 FROM chat_messages m JOIN users u ON u.id = m.user_id WHERE m.id = ?`,
			replyToID,
		).Scan(&replyChannel, &replyUsername, &replySnippet, &replyDeleted)
		if errors.Is(err, sql.ErrNoRows) {
			return ChatMessage{}, ErrChatMessageNotFound
		}
		if err != nil {
			return ChatMessage{}, fmt.Errorf("lookup reply target: %w", err)
		}
		if replyChannel != ch.ID {
			return ChatMessage{}, errors.New("reply target is in another channel")
		}
		if replyDeleted > 0 {
			return ChatMessage{}, errors.New("can't reply to a deleted message")
		}
	}
	res, err := tx.Exec(
		`INSERT INTO chat_messages (channel_id, user_id, kind, body, created_at, reply_to_id) VALUES (?, ?, ?, ?, ?, ?)`,
		ch.ID, userID, kind, body, now.Unix(), replyToID,
	)
	if err != nil {
		return ChatMessage{}, fmt.Errorf("insert chat message: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return ChatMessage{}, fmt.Errorf("insert chat message: %w", err)
	}
	if _, err := tx.Exec(
		`UPDATE chat_members SET last_read_id = CASE WHEN ? > last_read_id THEN ? ELSE last_read_id END
		 WHERE channel_id = ? AND user_id = ?`,
		id, id, ch.ID, userID,
	); err != nil {
		return ChatMessage{}, fmt.Errorf("update chat read marker: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ChatMessage{}, fmt.Errorf("commit post chat: %w", err)
	}
	return ChatMessage{
		ID: id, ChannelID: ch.ID, UserID: userID, Username: username, Kind: kind, Body: body,
		CreatedAt: fromUnix(now.Unix()), ReplyToID: replyToID, ReplyToUsername: replyUsername, ReplyToSnippet: replySnippet,
	}, nil
}

// SetChatTopic changes a channel topic. With +t, halfops and above may set it.
func (s *Store) SetChatTopic(userID int64, rawName, topic string, now time.Time) error {
	if isDMName(rawName) {
		return errors.New("topics aren't available in direct messages")
	}
	name, err := NormalizeChatChannelName(rawName)
	if err != nil {
		return err
	}
	topic = strings.TrimSpace(mail.SanitizeHeader(topic))
	if utf8.RuneCountInString(topic) > 200 {
		return errors.New("topic is too long (max 200 characters)")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin set chat topic: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	ch, err := chatChannelByName(tx, name)
	if err != nil {
		return err
	}
	rank, err := chatMemberRank(tx, ch.ID, userID)
	if err != nil {
		return err
	}
	if ch.TopicLock && rank < ChatRankHalfop {
		return ErrChatPrivileges
	}
	username, err := chatUsername(tx, userID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE chat_channels SET topic = ?, topic_by = ?, topic_at = ? WHERE id = ?`, topic, username, now.Unix(), ch.ID); err != nil {
		return fmt.Errorf("set chat topic: %w", err)
	}
	msg := "* " + username + " cleared the topic"
	if topic != "" {
		msg = "* " + username + " set topic: " + topic
	}
	if err := insertChatSystemMessage(tx, ch.ID, userID, msg, now); err != nil {
		return err
	}
	return tx.Commit()
}

// SetChatFlag toggles +m, +t, +n, or +i. Requires op or above.
func (s *Store) SetChatFlag(userID int64, rawName, flag string, enabled bool, now time.Time) error {
	if isDMName(rawName) {
		return errors.New("channel modes aren't available in direct messages")
	}
	name, err := NormalizeChatChannelName(rawName)
	if err != nil {
		return err
	}
	flag = strings.ToLower(strings.TrimSpace(flag))
	var query string
	switch flag {
	case "m":
		query = `UPDATE chat_channels SET moderated = ? WHERE id = ?`
	case "t":
		query = `UPDATE chat_channels SET topic_lock = ? WHERE id = ?`
	case "n":
		query = `UPDATE chat_channels SET no_external = ? WHERE id = ?`
	case "i":
		query = `UPDATE chat_channels SET invite_only = ? WHERE id = ?`
	default:
		return fmt.Errorf("unknown channel mode %q", flag)
	}
	val := 0
	if enabled {
		val = 1
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin set chat flag: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	ch, err := chatChannelByName(tx, name)
	if err != nil {
		return err
	}
	rank, err := chatMemberRank(tx, ch.ID, userID)
	if err != nil {
		return err
	}
	if rank < ChatRankOp {
		return ErrChatPrivileges
	}
	username, err := chatUsername(tx, userID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(query, val, ch.ID); err != nil {
		return fmt.Errorf("set chat mode: %w", err)
	}
	sign := "-"
	if enabled {
		sign = "+"
	}
	if err := insertChatSystemMessage(tx, ch.ID, userID, "* "+username+" set mode "+sign+flag, now); err != nil {
		return err
	}
	return tx.Commit()
}

// SetChatKey sets or clears a channel key (+k). Requires op or above.
func (s *Store) SetChatKey(userID int64, rawName, key string, now time.Time) error {
	if isDMName(rawName) {
		return errors.New("channel keys aren't available in direct messages")
	}
	name, err := NormalizeChatChannelName(rawName)
	if err != nil {
		return err
	}
	key = strings.TrimSpace(mail.SanitizeHeader(key))
	if strings.ContainsAny(key, " \t") {
		return errors.New("channel key cannot contain spaces")
	}
	if len(key) > 32 {
		return errors.New("channel key is too long (max 32 characters)")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin set chat key: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	ch, err := chatChannelByName(tx, name)
	if err != nil {
		return err
	}
	rank, err := chatMemberRank(tx, ch.ID, userID)
	if err != nil {
		return err
	}
	if rank < ChatRankOp {
		return ErrChatPrivileges
	}
	username, err := chatUsername(tx, userID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE chat_channels SET channel_key = ? WHERE id = ?`, key, ch.ID); err != nil {
		return fmt.Errorf("set chat key: %w", err)
	}
	msg := "* " + username + " removed the channel key"
	if key != "" {
		msg = "* " + username + " set a channel key"
	}
	if err := insertChatSystemMessage(tx, ch.ID, userID, msg, now); err != nil {
		return err
	}
	return tx.Commit()
}

// SetChatBan adds or removes a username mask ban (+b). Requires op or above.
func (s *Store) SetChatBan(userID int64, rawName, mask string, banned bool, now time.Time) error {
	if isDMName(rawName) {
		return errors.New("bans aren't available in direct messages")
	}
	name, err := NormalizeChatChannelName(rawName)
	if err != nil {
		return err
	}
	mask = strings.ToLower(strings.TrimSpace(mail.SanitizeHeader(mask)))
	if mask == "" {
		return errors.New("ban mask is required")
	}
	if len(mask) > 64 {
		return errors.New("ban mask is too long (max 64 characters)")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin set chat ban: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	ch, err := chatChannelByName(tx, name)
	if err != nil {
		return err
	}
	rank, err := chatMemberRank(tx, ch.ID, userID)
	if err != nil {
		return err
	}
	if rank < ChatRankOp {
		return ErrChatPrivileges
	}
	username, err := chatUsername(tx, userID)
	if err != nil {
		return err
	}
	msg := "* " + username + " unbanned " + mask
	if banned {
		if _, err := tx.Exec(
			`INSERT INTO chat_bans (channel_id, mask, set_by, set_at) VALUES (?, ?, ?, ?)
			 ON CONFLICT(channel_id, mask) DO UPDATE SET set_by = excluded.set_by, set_at = excluded.set_at`,
			ch.ID, mask, userID, now.Unix(),
		); err != nil {
			return fmt.Errorf("set chat ban: %w", err)
		}
		rows, err := tx.Query(
			`SELECT m.user_id, u.username FROM chat_members m JOIN users u ON u.id = m.user_id WHERE m.channel_id = ?`,
			ch.ID,
		)
		if err != nil {
			return fmt.Errorf("list members for ban: %w", err)
		}
		var remove []int64
		for rows.Next() {
			var uid int64
			var memberName string
			if err := rows.Scan(&uid, &memberName); err != nil {
				_ = rows.Close()
				return fmt.Errorf("scan member for ban: %w", err)
			}
			if chatMaskMatches(mask, memberName) {
				remove = append(remove, uid)
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("iterate members for ban: %w", err)
		}
		_ = rows.Close()
		for _, uid := range remove {
			if _, err := tx.Exec(`DELETE FROM chat_members WHERE channel_id = ? AND user_id = ?`, ch.ID, uid); err != nil {
				return fmt.Errorf("remove banned member: %w", err)
			}
		}
		msg = "* " + username + " banned " + mask
	} else {
		if _, err := tx.Exec(`DELETE FROM chat_bans WHERE channel_id = ? AND mask = ?`, ch.ID, mask); err != nil {
			return fmt.Errorf("remove chat ban: %w", err)
		}
	}
	if err := insertChatSystemMessage(tx, ch.ID, userID, msg, now); err != nil {
		return err
	}
	return tx.Commit()
}

// SetChatRank grants or revokes a channel rank (+v/+h/+o/+a/+q). Requires op
// or above, and the actor cannot change ranks above their own.
func (s *Store) SetChatRank(userID int64, rawName, targetUsername string, newRank int, now time.Time) error {
	if isDMName(rawName) {
		return errors.New("ranks aren't available in direct messages")
	}
	name, err := NormalizeChatChannelName(rawName)
	if err != nil {
		return err
	}
	if newRank < ChatRankNone || newRank > ChatRankFounder {
		return errors.New("unknown channel rank")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin set chat rank: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	ch, err := chatChannelByName(tx, name)
	if err != nil {
		return err
	}
	actorRank, err := chatMemberRank(tx, ch.ID, userID)
	if err != nil {
		return err
	}
	if actorRank < ChatRankOp {
		return ErrChatPrivileges
	}
	targetID, targetName, err := chatUserByName(tx, targetUsername)
	if err != nil {
		return err
	}
	targetRank, err := chatMemberRank(tx, ch.ID, targetID)
	if err != nil {
		return err
	}
	if targetRank > actorRank || newRank > actorRank {
		return ErrChatPrivileges
	}
	if _, err := tx.Exec(`UPDATE chat_members SET rank = ? WHERE channel_id = ? AND user_id = ?`, newRank, ch.ID, targetID); err != nil {
		return fmt.Errorf("set chat rank: %w", err)
	}
	actorName, err := chatUsername(tx, userID)
	if err != nil {
		return err
	}
	var msg string
	if newRank == ChatRankNone {
		msg = "* " + actorName + " removed " + ChatRankLabel(targetRank) + " from " + targetName
	} else {
		msg = "* " + actorName + " gave " + ChatRankLabel(newRank) + " to " + targetName
	}
	if err := insertChatSystemMessage(tx, ch.ID, userID, msg, now); err != nil {
		return err
	}
	return tx.Commit()
}

// KickChatMember removes a member. Requires halfop or above and a target at or
// below the actor's rank.
func (s *Store) KickChatMember(userID int64, rawName, targetUsername, reason string, now time.Time) error {
	if isDMName(rawName) {
		return errors.New("kicks aren't available in direct messages")
	}
	name, err := NormalizeChatChannelName(rawName)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin kick chat: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	ch, err := chatChannelByName(tx, name)
	if err != nil {
		return err
	}
	actorRank, err := chatMemberRank(tx, ch.ID, userID)
	if err != nil {
		return err
	}
	if actorRank < ChatRankHalfop {
		return ErrChatPrivileges
	}
	targetID, targetName, err := chatUserByName(tx, targetUsername)
	if err != nil {
		return err
	}
	if targetID == userID {
		return errors.New("you can't kick yourself — use /part")
	}
	targetRank, err := chatMemberRank(tx, ch.ID, targetID)
	if err != nil {
		return err
	}
	if targetRank > actorRank {
		return ErrChatPrivileges
	}
	if _, err := tx.Exec(`DELETE FROM chat_members WHERE channel_id = ? AND user_id = ?`, ch.ID, targetID); err != nil {
		return fmt.Errorf("kick chat member: %w", err)
	}
	actorName, err := chatUsername(tx, userID)
	if err != nil {
		return err
	}
	reason = strings.TrimSpace(mail.SanitizeHeader(reason))
	msg := "* " + actorName + " kicked " + targetName
	if reason != "" {
		msg += " (" + reason + ")"
	}
	if err := insertChatSystemMessage(tx, ch.ID, userID, msg, now); err != nil {
		return err
	}
	return tx.Commit()
}

// InviteChatUser records an invite for +i channels. Any member may invite.
func (s *Store) InviteChatUser(userID int64, rawName, targetUsername string, now time.Time) error {
	if isDMName(rawName) {
		return errors.New("invites aren't available in direct messages")
	}
	name, err := NormalizeChatChannelName(rawName)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin invite chat: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	ch, err := chatChannelByName(tx, name)
	if err != nil {
		return err
	}
	if _, err := chatMemberRank(tx, ch.ID, userID); err != nil {
		return err
	}
	targetID, targetName, err := chatUserByName(tx, targetUsername)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(
		`INSERT INTO chat_invites (channel_id, user_id, invited_by, created_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(channel_id, user_id) DO UPDATE SET invited_by = excluded.invited_by, created_at = excluded.created_at`,
		ch.ID, targetID, userID, now.Unix(),
	); err != nil {
		return fmt.Errorf("insert chat invite: %w", err)
	}
	actorName, err := chatUsername(tx, userID)
	if err != nil {
		return err
	}
	if err := insertChatSystemMessage(tx, ch.ID, userID, "* "+actorName+" invited "+targetName, now); err != nil {
		return err
	}
	return tx.Commit()
}

// RevokeChatInvite removes a pending invite for a +i channel. Requires op or
// above, matching ban management.
func (s *Store) RevokeChatInvite(userID int64, rawName, targetUsername string, now time.Time) error {
	if isDMName(rawName) {
		return errors.New("invites aren't available in direct messages")
	}
	name, err := NormalizeChatChannelName(rawName)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin revoke chat invite: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	ch, err := chatChannelByName(tx, name)
	if err != nil {
		return err
	}
	rank, err := chatMemberRank(tx, ch.ID, userID)
	if err != nil {
		return err
	}
	if rank < ChatRankOp {
		return ErrChatPrivileges
	}
	targetID, targetName, err := chatUserByName(tx, targetUsername)
	if err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM chat_invites WHERE channel_id = ? AND user_id = ?`, ch.ID, targetID)
	if err != nil {
		return fmt.Errorf("revoke chat invite: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("revoke chat invite: %w", err)
	}
	if n == 0 {
		return ErrChatInviteNotFound
	}
	actorName, err := chatUsername(tx, userID)
	if err != nil {
		return err
	}
	if err := insertChatSystemMessage(tx, ch.ID, userID, "* "+actorName+" revoked invite for "+targetName, now); err != nil {
		return err
	}
	return tx.Commit()
}

// ChatSearchHit is one chat message matching a full-text query.
type ChatSearchHit struct {
	ID          int64
	ChannelID   int64
	ChannelName string
	Username    string
	Kind        string
	Body        string
	Snippet     string
	CreatedAt   time.Time
}

// SearchChatMessages searches message bodies across channels userID belongs to.
// Results are ordered by FTS5 relevance and limited to 50 hits.
func (s *Store) SearchChatMessages(userID int64, query string) ([]ChatSearchHit, error) {
	match := chatFTSQuery(query)
	if match == "" {
		return nil, nil
	}
	rows, err := s.db.Query(
		`SELECT m.id, m.channel_id,
		        CASE WHEN c.kind = 'dm'
		             THEN '@' || (SELECT u2.username FROM users u2 WHERE u2.id = CASE WHEN c.dm_a = ? THEN c.dm_b ELSE c.dm_a END)
		             ELSE c.name END,
		        u.username, m.kind, m.body,
		        snippet(chat_message_fts, 0, '', '', '…', 16), m.created_at
		 FROM chat_message_fts
		 JOIN chat_messages m ON m.id = chat_message_fts.rowid
		 JOIN chat_channels c ON c.id = m.channel_id
		 JOIN chat_members cm ON cm.channel_id = c.id AND cm.user_id = ?
		 JOIN users u ON u.id = m.user_id
		 WHERE chat_message_fts MATCH ?
		 ORDER BY bm25(chat_message_fts), m.id DESC
		 LIMIT 50`,
		userID, userID, match,
	)
	if err != nil {
		return nil, fmt.Errorf("search chat messages: %w", err)
	}
	defer rows.Close()
	var out []ChatSearchHit
	for rows.Next() {
		var (
			h       ChatSearchHit
			created int64
		)
		if err := rows.Scan(&h.ID, &h.ChannelID, &h.ChannelName, &h.Username, &h.Kind, &h.Body, &h.Snippet, &created); err != nil {
			return nil, fmt.Errorf("scan chat search hit: %w", err)
		}
		h.CreatedAt = fromUnix(created)
		h.Snippet = strings.Join(strings.Fields(h.Snippet), " ")
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat search hits: %w", err)
	}
	return out, nil
}

func chatFTSQuery(query string) string {
	fields := strings.Fields(query)
	if len(fields) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		if !hasSearchWord(field) {
			continue
		}
		parts = append(parts, ftsPhrase(field))
	}
	return strings.Join(parts, " ")
}

// ChatDirectoryEntry is one channel in the public directory.
type ChatDirectoryEntry struct {
	Name        string
	Topic       string
	Modes       string
	MemberCount int
	InviteOnly  bool
}

// ListChatDirectory returns every channel with member count and modes.
func (s *Store) ListChatDirectory() ([]ChatDirectoryEntry, error) {
	rows, err := s.db.Query(
		`SELECT c.name, c.topic, c.moderated, c.topic_lock, c.no_external, c.invite_only, c.channel_key,
		        (SELECT COUNT(*) FROM chat_members m WHERE m.channel_id = c.id)
		 FROM chat_channels c WHERE c.kind = 'channel' ORDER BY c.name`,
	)
	if err != nil {
		return nil, fmt.Errorf("list chat directory: %w", err)
	}
	defer rows.Close()
	var out []ChatDirectoryEntry
	for rows.Next() {
		var (
			e                           ChatDirectoryEntry
			moderated, topicLock, noExt int
			inviteOnly                  int
			key                         string
		)
		if err := rows.Scan(&e.Name, &e.Topic, &moderated, &topicLock, &noExt, &inviteOnly, &key, &e.MemberCount); err != nil {
			return nil, fmt.Errorf("scan chat directory: %w", err)
		}
		ch := ChatChannel{
			Moderated:  moderated != 0,
			TopicLock:  topicLock != 0,
			NoExternal: noExt != 0,
			InviteOnly: inviteOnly != 0,
			Key:        key,
		}
		e.Modes = ch.ModeString()
		e.InviteOnly = ch.InviteOnly
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat directory: %w", err)
	}
	return out, nil
}

// ChatChannelMembers returns a channel's members without requiring the caller
// to be a member (used by the public directory endpoint). Callers that act on
// behalf of a signed-in user should use ChatChannelMembersForUser so private
// channels stay member-only.
func (s *Store) ChatChannelMembers(rawName string) ([]ChatMember, error) {
	name, err := NormalizeChatChannelName(rawName)
	if err != nil {
		return nil, err
	}
	ch, err := chatChannelByName(s.db, name)
	if err != nil {
		return nil, err
	}
	return s.chatChannelMembersByID(ch.ID)
}

// ChatChannelMembersForUser returns a channel's members for a signed-in user,
// refusing non-members access to invite-only or keyed channels.
func (s *Store) ChatChannelMembersForUser(userID int64, rawName string) ([]ChatMember, error) {
	if isDMName(rawName) {
		ch, err := chatChannelForUser(s.db, userID, rawName, time.Now())
		if err != nil {
			return nil, err
		}
		return s.chatChannelMembersByID(ch.ID)
	}
	name, err := NormalizeChatChannelName(rawName)
	if err != nil {
		return nil, err
	}
	ch, err := chatChannelByName(s.db, name)
	if err != nil {
		return nil, err
	}
	if ch.InviteOnly || ch.Key != "" {
		if _, err := chatMemberRank(s.db, ch.ID, userID); err != nil {
			return nil, err
		}
	}
	return s.chatChannelMembersByID(ch.ID)
}

func (s *Store) chatChannelMembersByID(channelID int64) ([]ChatMember, error) {
	rows, err := s.db.Query(
		`SELECT m.user_id, u.username, m.rank, m.joined_at
		 FROM chat_members m JOIN users u ON u.id = m.user_id
		 WHERE m.channel_id = ? ORDER BY m.rank DESC, u.username`,
		channelID,
	)
	if err != nil {
		return nil, fmt.Errorf("list chat members: %w", err)
	}
	defer rows.Close()
	var out []ChatMember
	for rows.Next() {
		var (
			m      ChatMember
			joined int64
		)
		if err := rows.Scan(&m.UserID, &m.Username, &m.Rank, &joined); err != nil {
			return nil, fmt.Errorf("scan chat member: %w", err)
		}
		m.JoinedAt = fromUnix(joined)
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat members: %w", err)
	}
	return out, nil
}

// SharedChatChannels returns the channels both viewerID and targetUsername
// belong to, sorted by name.
func (s *Store) SharedChatChannels(viewerID int64, targetUsername string) ([]string, error) {
	_, username, err := chatUserByName(s.db, targetUsername)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(
		`SELECT c.name FROM chat_channels c
		 JOIN chat_members a ON a.channel_id = c.id AND a.user_id = ?
		 JOIN chat_members b ON b.channel_id = c.id
		 JOIN users u ON u.id = b.user_id
		 WHERE c.kind = 'channel' AND u.username = ? ORDER BY c.name`,
		viewerID, username,
	)
	if err != nil {
		return nil, fmt.Errorf("shared chat channels: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan shared chat channel: %w", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate shared chat channels: %w", err)
	}
	return out, nil
}

// ExportChatChannel returns a channel and all of its messages in order for a
// member. Non-members get ErrChatNotMember.
func (s *Store) ExportChatChannel(userID int64, rawName string) (ChatChannel, []ChatMessage, error) {
	var ch ChatChannel
	var err error
	if isDMName(rawName) {
		ch, err = chatChannelForUser(s.db, userID, rawName, time.Now())
	} else {
		var name string
		name, err = NormalizeChatChannelName(rawName)
		if err == nil {
			ch, err = chatChannelByName(s.db, name)
		}
	}
	if err != nil {
		return ChatChannel{}, nil, err
	}
	if _, err := chatMemberRank(s.db, ch.ID, userID); err != nil {
		return ChatChannel{}, nil, err
	}
	rows, err := s.db.Query(
		`SELECT m.id, m.channel_id, m.user_id, u.username, m.kind, m.body, m.created_at, m.edited_at, m.deleted_at,
		        m.reply_to_id, COALESCE(ru.username, ''), COALESCE(rm.body, '')
		 FROM chat_messages m JOIN users u ON u.id = m.user_id
		 LEFT JOIN chat_messages rm ON rm.id = m.reply_to_id
		 LEFT JOIN users ru ON ru.id = rm.user_id
		 WHERE m.channel_id = ? ORDER BY m.id ASC`,
		ch.ID,
	)
	if err != nil {
		return ChatChannel{}, nil, fmt.Errorf("export chat messages: %w", err)
	}
	defer rows.Close()
	var out []ChatMessage
	for rows.Next() {
		var (
			m               ChatMessage
			created, edited int64
			deleted         int64
			replyTo         int64
		)
		if err := rows.Scan(&m.ID, &m.ChannelID, &m.UserID, &m.Username, &m.Kind, &m.Body, &created, &edited, &deleted, &replyTo, &m.ReplyToUsername, &m.ReplyToSnippet); err != nil {
			return ChatChannel{}, nil, fmt.Errorf("scan chat export message: %w", err)
		}
		m.CreatedAt = fromUnix(created)
		if edited > 0 {
			m.EditedAt = fromUnix(edited)
		}
		if deleted > 0 {
			m.DeletedAt = fromUnix(deleted)
		}
		m.ReplyToID = replyTo
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return ChatChannel{}, nil, fmt.Errorf("iterate chat export messages: %w", err)
	}
	return ch, out, nil
}

// ChatAuditEntry is one recorded edit or delete of a chat message.
type ChatAuditEntry struct {
	ID        int64
	MessageID int64
	ChannelID int64
	ActorID   int64
	Actor     string
	Action    string
	OldBody   string
	NewBody   string
	CreatedAt time.Time
}

func chatMessageForModeration(tx *sql.Tx, userID, messageID int64) (ChatMessage, string, string, int, error) {
	var (
		m                    ChatMessage
		chKind, chName       string
		created, edited, del int64
	)
	err := tx.QueryRow(
		`SELECT m.id, m.channel_id, m.user_id, u.username, m.kind, m.body, m.created_at, m.edited_at, m.deleted_at, c.kind, c.name
		 FROM chat_messages m JOIN users u ON u.id = m.user_id JOIN chat_channels c ON c.id = m.channel_id
		 WHERE m.id = ?`,
		messageID,
	).Scan(&m.ID, &m.ChannelID, &m.UserID, &m.Username, &m.Kind, &m.Body, &created, &edited, &del, &chKind, &chName)
	if errors.Is(err, sql.ErrNoRows) {
		return ChatMessage{}, "", "", 0, ErrChatMessageNotFound
	}
	if err != nil {
		return ChatMessage{}, "", "", 0, fmt.Errorf("lookup chat message: %w", err)
	}
	m.CreatedAt = fromUnix(created)
	if edited > 0 {
		m.EditedAt = fromUnix(edited)
	}
	if del > 0 {
		m.DeletedAt = fromUnix(del)
	}
	rank, err := chatMemberRank(tx, m.ChannelID, userID)
	if err != nil {
		return ChatMessage{}, "", "", 0, err
	}
	return m, chKind, chName, rank, nil
}

func chatCanModerateMessage(userID int64, m ChatMessage, chKind string, rank int) bool {
	if userID == m.UserID {
		return true
	}
	return chKind != "dm" && rank >= ChatRankOp
}

func insertChatAudit(tx *sql.Tx, m ChatMessage, actorID int64, action, oldBody, newBody string, now time.Time) error {
	_, err := tx.Exec(
		`INSERT INTO chat_message_audit (message_id, channel_id, actor_id, action, old_body, new_body, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ChannelID, actorID, action, oldBody, newBody, now.Unix(),
	)
	if err != nil {
		return fmt.Errorf("insert chat audit: %w", err)
	}
	return nil
}

// EditChatMessage edits a message as its author or a channel op+ and records
// the old and new bodies in the audit log.
func (s *Store) EditChatMessage(userID, messageID int64, newBody string, now time.Time) (ChatMessage, error) {
	newBody = strings.TrimSpace(mail.SanitizeHeader(newBody))
	if newBody == "" {
		return ChatMessage{}, errors.New("message is empty")
	}
	if utf8.RuneCountInString(newBody) > 1000 {
		return ChatMessage{}, errors.New("message is too long (max 1000 characters)")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return ChatMessage{}, fmt.Errorf("begin edit chat message: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	m, chKind, _, rank, err := chatMessageForModeration(tx, userID, messageID)
	if err != nil {
		return ChatMessage{}, err
	}
	if m.Kind == "system" {
		return ChatMessage{}, errors.New("system messages can't be edited")
	}
	if !m.DeletedAt.IsZero() {
		return ChatMessage{}, errors.New("message was deleted")
	}
	if !chatCanModerateMessage(userID, m, chKind, rank) {
		return ChatMessage{}, ErrChatPrivileges
	}
	if m.Body == newBody {
		return m, nil
	}
	actor, err := chatUsername(tx, userID)
	if err != nil {
		return ChatMessage{}, err
	}
	if err := insertChatAudit(tx, m, userID, "edit", m.Body, newBody, now); err != nil {
		return ChatMessage{}, err
	}
	if _, err := tx.Exec(`UPDATE chat_messages SET body = ?, edited_at = ? WHERE id = ?`, newBody, now.Unix(), m.ID); err != nil {
		return ChatMessage{}, fmt.Errorf("update chat message: %w", err)
	}
	event := "* " + actor + " edited a message"
	if actor != m.Username {
		event = "* " + actor + " edited " + m.Username + "'s message"
	}
	if err := insertChatSystemMessage(tx, m.ChannelID, userID, event, now); err != nil {
		return ChatMessage{}, err
	}
	if err := tx.Commit(); err != nil {
		return ChatMessage{}, fmt.Errorf("commit edit chat message: %w", err)
	}
	m.Body = newBody
	m.EditedAt = fromUnix(now.Unix())
	return m, nil
}

// DeleteChatMessage redacts a message as its author or a channel op+, keeping
// the original body in the audit log.
func (s *Store) DeleteChatMessage(userID, messageID int64, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin delete chat message: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	m, chKind, _, rank, err := chatMessageForModeration(tx, userID, messageID)
	if err != nil {
		return err
	}
	if m.Kind == "system" {
		return errors.New("system messages can't be deleted")
	}
	if !m.DeletedAt.IsZero() {
		return errors.New("message was already deleted")
	}
	if !chatCanModerateMessage(userID, m, chKind, rank) {
		return ErrChatPrivileges
	}
	actor, err := chatUsername(tx, userID)
	if err != nil {
		return err
	}
	if err := insertChatAudit(tx, m, userID, "delete", m.Body, "", now); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE chat_messages SET body = ?, deleted_at = ? WHERE id = ?`, "[deleted]", now.Unix(), m.ID); err != nil {
		return fmt.Errorf("delete chat message: %w", err)
	}
	event := "* " + actor + " deleted a message"
	if actor != m.Username {
		event = "* " + actor + " deleted a message from " + m.Username
	}
	if err := insertChatSystemMessage(tx, m.ChannelID, userID, event, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete chat message: %w", err)
	}
	return nil
}

// ChatMessageAudit returns the edit/delete audit trail for a message.
func (s *Store) ChatMessageAudit(messageID int64) ([]ChatAuditEntry, error) {
	rows, err := s.db.Query(
		`SELECT a.id, a.message_id, a.channel_id, a.actor_id, u.username, a.action, a.old_body, a.new_body, a.created_at
		 FROM chat_message_audit a JOIN users u ON u.id = a.actor_id
		 WHERE a.message_id = ? ORDER BY a.id`,
		messageID,
	)
	if err != nil {
		return nil, fmt.Errorf("list chat audit: %w", err)
	}
	defer rows.Close()
	var out []ChatAuditEntry
	for rows.Next() {
		var (
			e       ChatAuditEntry
			created int64
		)
		if err := rows.Scan(&e.ID, &e.MessageID, &e.ChannelID, &e.ActorID, &e.Actor, &e.Action, &e.OldBody, &e.NewBody, &created); err != nil {
			return nil, fmt.Errorf("scan chat audit: %w", err)
		}
		e.CreatedAt = fromUnix(created)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat audit: %w", err)
	}
	return out, nil
}

func checkChatPostLimits(tx *sql.Tx, userID, channelID int64, body string, now time.Time) error {
	var count int
	if err := tx.QueryRow(
		`SELECT COUNT(*) FROM chat_messages WHERE user_id = ? AND kind <> 'system' AND created_at >= ?`,
		userID, now.Add(-time.Minute).Unix(),
	).Scan(&count); err != nil {
		return fmt.Errorf("count recent chat messages: %w", err)
	}
	if count >= ChatMessagesPerMinute {
		return ErrChatRateLimited
	}
	var (
		lastBody string
		lastAt   int64
	)
	err := tx.QueryRow(
		`SELECT body, created_at FROM chat_messages
		 WHERE channel_id = ? AND user_id = ? AND kind <> 'system'
		 ORDER BY id DESC LIMIT 1`,
		channelID, userID,
	).Scan(&lastBody, &lastAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check last chat message: %w", err)
	}
	if lastBody == body && lastAt <= now.Unix() && lastAt+int64(ChatDuplicateWindow/time.Second) > now.Unix() {
		return ErrChatDuplicate
	}
	return nil
}

// ChatMessagesBefore loads an older page of chat history for a member. It
// returns messages in ascending id order and whether an even older page exists.
func (s *Store) ChatMessagesBefore(userID int64, rawName string, beforeID int64, limit int) ([]ChatMessage, bool, error) {
	var ch ChatChannel
	var err error
	if isDMName(rawName) {
		ch, err = chatChannelForUser(s.db, userID, rawName, time.Now())
	} else {
		var name string
		name, err = NormalizeChatChannelName(rawName)
		if err == nil {
			ch, err = chatChannelByName(s.db, name)
		}
	}
	if err != nil {
		return nil, false, err
	}
	if _, err := chatMemberRank(s.db, ch.ID, userID); err != nil {
		return nil, false, err
	}
	if beforeID <= 0 {
		return nil, false, nil
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(
		`SELECT m.id, m.channel_id, m.user_id, u.username, m.kind, m.body, m.created_at, m.edited_at, m.deleted_at,
		        m.reply_to_id, COALESCE(ru.username, ''), COALESCE(rm.body, '')
		 FROM chat_messages m JOIN users u ON u.id = m.user_id
		 LEFT JOIN chat_messages rm ON rm.id = m.reply_to_id
		 LEFT JOIN users ru ON ru.id = rm.user_id
		 WHERE m.channel_id = ? AND m.id < ? ORDER BY m.id DESC LIMIT ?`,
		ch.ID, beforeID, limit+1,
	)
	if err != nil {
		return nil, false, fmt.Errorf("load older chat messages: %w", err)
	}
	defer rows.Close()
	var out []ChatMessage
	for rows.Next() {
		var (
			m               ChatMessage
			created, edited int64
			deleted         int64
			replyTo         int64
		)
		if err := rows.Scan(&m.ID, &m.ChannelID, &m.UserID, &m.Username, &m.Kind, &m.Body, &created, &edited, &deleted, &replyTo, &m.ReplyToUsername, &m.ReplyToSnippet); err != nil {
			return nil, false, fmt.Errorf("scan older chat message: %w", err)
		}
		m.CreatedAt = fromUnix(created)
		if edited > 0 {
			m.EditedAt = fromUnix(edited)
		}
		if deleted > 0 {
			m.DeletedAt = fromUnix(deleted)
		}
		m.ReplyToID = replyTo
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("iterate older chat messages: %w", err)
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, hasMore, nil
}
