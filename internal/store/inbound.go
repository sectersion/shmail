package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sectersion/shmail/internal/mail"
)

// InboundRequest is one received email ready to be stored and threaded.
type InboundRequest struct {
	UserID          int64
	ResendID        string
	MessageIDHeader string
	InReplyTo       string
	Refs            string
	FromName        string
	FromAddr        string
	ToAddrs         []string
	CCAddrs         []string
	BCCAddrs        []string
	Subject         string
	BodyText        string
	BodyHTML        string
	ReceivedAt      time.Time
	IsSpam          bool
	SpamScore       int
	SpamReason      string
}

// HasResendID reports whether a message with this Resend email id is already
// stored. The webhook uses it to skip work for retried deliveries.
func (s *Store) HasResendID(resendID string) (bool, error) {
	resendID = strings.TrimSpace(resendID)
	if resendID == "" {
		return false, nil
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE resend_id = ?`, resendID).Scan(&n); err != nil {
		return false, fmt.Errorf("check resend id: %w", err)
	}
	return n > 0, nil
}

// HasMessageID reports whether userID already has a message with this
// Message-ID header. Imports use it to dedupe against both webhook mail and
// earlier imports.
func (s *Store) HasMessageID(userID int64, header string) (bool, error) {
	id := normalizeMessageID(header)
	if id == "" {
		return false, nil
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE user_id = ? AND message_id_header = ?`, userID, id).Scan(&n); err != nil {
		return false, fmt.Errorf("check message id: %w", err)
	}
	return n > 0, nil
}

// normalizeMessageID wraps an RFC Message-ID in angle brackets when needed.
func normalizeMessageID(id string) string {
	id = strings.TrimSpace(id)
	id = strings.TrimPrefix(id, "<")
	id = strings.TrimSuffix(id, ">")
	if id == "" {
		return ""
	}
	return "<" + id + ">"
}

// referenceMessageIDs pulls the Message-IDs out of In-Reply-To and References
// header values, normalized to angle-bracket form.
func referenceMessageIDs(inReplyTo, refs string) []string {
	const maxReferences = 50
	out := make([]string, 0, maxReferences)
	seen := map[string]bool{}
	add := func(token string) bool {
		id := normalizeMessageID(token)
		if id == "" || seen[id] {
			return false
		}
		seen[id] = true
		out = append(out, id)
		return true
	}
	for _, token := range strings.Fields(inReplyTo) {
		if len(out) >= maxReferences {
			return out
		}
		add(token)
	}
	refTokens := strings.Fields(refs)
	for i := len(refTokens) - 1; i >= 0 && len(out) < maxReferences; i-- {
		add(refTokens[i])
	}
	return out
}

func findInboundThread(q dbtx, userID int64, subject, inReplyTo, refs string) (Thread, error) {
	ids := referenceMessageIDs(inReplyTo, refs)
	if len(ids) > 0 {
		lookups := make([]string, 0, len(ids)*2)
		for _, id := range ids {
			lookups = append(lookups, id, strings.TrimSuffix(strings.TrimPrefix(id, "<"), ">"))
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(lookups)), ",")
		args := make([]any, 0, len(lookups)+1)
		args = append(args, userID)
		for _, id := range lookups {
			args = append(args, id)
		}
		var threadID int64
		err := q.QueryRow(
			`SELECT thread_id FROM messages
			 WHERE user_id = ? AND is_spam = 0 AND message_id_header IN (`+placeholders+`)
			 ORDER BY created_at DESC, id DESC LIMIT 1`,
			args...,
		).Scan(&threadID)
		switch {
		case err == nil:
			return threadForUser(q, userID, threadID)
		case !errors.Is(err, sql.ErrNoRows):
			return Thread{}, fmt.Errorf("find thread by reference: %w", err)
		}
	}
	norm := mail.NormalizeSubject(subject)
	if norm != "" {
		th, err := scanThread(q.QueryRow(
			`SELECT `+threadColumns+` FROM threads
			 WHERE user_id = ? AND is_spam = 0 AND norm_subject = ?
			 ORDER BY last_message_at DESC, id DESC LIMIT 1`,
			userID, norm,
		))
		switch {
		case err == nil:
			return th, nil
		case !errors.Is(err, sql.ErrNoRows):
			return Thread{}, fmt.Errorf("find thread by subject: %w", err)
		}
	}
	return Thread{}, ErrNotFound
}

// InsertInbound stores a received message and threads it under the message it
// references (In-Reply-To/References) or, failing that, a thread with the same
// normalized subject. A duplicate Resend email id returns ErrDuplicateMessage.
func (s *Store) InsertInbound(req InboundRequest) (Message, Thread, error) {
	resendID := strings.TrimSpace(req.ResendID)
	if resendID == "" {
		return Message{}, Thread{}, errors.New("insert inbound: missing resend id")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Message{}, Thread{}, fmt.Errorf("begin insert inbound: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM messages WHERE resend_id = ?`, resendID).Scan(&exists); err != nil {
		return Message{}, Thread{}, fmt.Errorf("check duplicate inbound: %w", err)
	}
	if exists > 0 {
		return Message{}, Thread{}, ErrDuplicateMessage
	}

	receivedAt := req.ReceivedAt
	if receivedAt.IsZero() {
		receivedAt = time.Now()
	}
	receivedAt = fromUnix(receivedAt.Unix())
	subject := req.Subject
	participants := uniqueStrings(append(append([]string{req.FromAddr}, req.ToAddrs...), req.CCAddrs...))

	var (
		th        Thread
		newThread bool
	)
	if req.IsSpam {
		// Spam always starts its own hidden thread so it can never pollute a
		// legitimate conversation, even if it references a real message.
		newThread = true
		th, err = insertThread(tx, req.UserID, subject, participants, receivedAt)
		if err != nil {
			return Message{}, Thread{}, err
		}
		if _, err := tx.Exec(`UPDATE threads SET is_spam = 1 WHERE id = ?`, th.ID); err != nil {
			return Message{}, Thread{}, fmt.Errorf("mark thread spam: %w", err)
		}
		th.IsSpam = true
	} else {
		th, err = findInboundThread(tx, req.UserID, subject, req.InReplyTo, req.Refs)
		switch {
		case errors.Is(err, ErrNotFound):
			newThread = true
			th, err = insertThread(tx, req.UserID, subject, participants, receivedAt)
			if err != nil {
				return Message{}, Thread{}, err
			}
		case err != nil:
			return Message{}, Thread{}, err
		}
	}

	msg, err := insertMessage(tx, Message{
		ThreadID:        th.ID,
		UserID:          req.UserID,
		Direction:       "in",
		MessageIDHeader: normalizeMessageID(req.MessageIDHeader),
		InReplyTo:       strings.TrimSpace(req.InReplyTo),
		Refs:            strings.TrimSpace(req.Refs),
		FromName:        req.FromName,
		FromAddr:        req.FromAddr,
		ToAddrs:         req.ToAddrs,
		CCAddrs:         req.CCAddrs,
		BCCAddrs:        req.BCCAddrs,
		Subject:         subject,
		BodyText:        req.BodyText,
		BodyHTML:        req.BodyHTML,
		CreatedAt:       receivedAt,
		Status:          "received",
		ResendID:        resendID,
		IsSpam:          req.IsSpam,
		SpamScore:       req.SpamScore,
		SpamReason:      req.SpamReason,
	})
	if err != nil {
		if errors.Is(err, ErrDuplicateMessage) {
			return Message{}, Thread{}, ErrDuplicateMessage
		}
		return Message{}, Thread{}, err
	}

	// insertMessage already bumped message_count, unread_count, and
	// last_message_at on the thread; only participants still need merging.
	if newThread {
		th.MessageCount = 1
		if req.IsSpam {
			th.UnreadCount = 0
		} else {
			th.UnreadCount = 1
		}
		th.LastMessageAt = receivedAt
	} else {
		merged := uniqueStrings(append(append([]string{}, th.Participants...), participants...))
		if _, err := tx.Exec(`UPDATE threads SET participants = ? WHERE id = ?`, encodeList(merged), th.ID); err != nil {
			return Message{}, Thread{}, fmt.Errorf("update thread participants on inbound: %w", err)
		}
		th.Participants = merged
		th.MessageCount++
		th.UnreadCount++
		if receivedAt.After(th.LastMessageAt) {
			th.LastMessageAt = receivedAt
		}
	}
	if err := tx.Commit(); err != nil {
		return Message{}, Thread{}, fmt.Errorf("commit insert inbound: %w", err)
	}
	return msg, th, nil
}
