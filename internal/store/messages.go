package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sectersion/shmail/internal/mail"
)

// Thread is a conversation row from threads.
type Thread struct {
	ID            int64
	UserID        int64
	Subject       string
	NormSubject   string
	Participants  []string
	MessageCount  int
	UnreadCount   int
	LastMessageAt time.Time
}

// Message is one stored email row. BodyText is always sanitized before it is
// stored or rendered.
type Message struct {
	ID              int64
	ThreadID        int64
	UserID          int64
	Direction       string // "in" or "out"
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
	Snippet         string
	CreatedAt       time.Time
	Status          string // received, queued, sent, failed
	ResendID        string
	ErrorText       string
	DeliveryStatus  string // "", delivered, bounced, complained, delayed, failed
	DeliveryError   string
}

// dbtx is the query surface shared by *sql.DB and *sql.Tx.
type dbtx interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func encodeList(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeList(raw string) []string {
	if raw == "" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func isForeignKeyErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}

const threadColumns = `id, user_id, subject, norm_subject, participants, message_count, unread_count, last_message_at`

func scanThread(row interface{ Scan(...any) error }) (Thread, error) {
	var (
		t            Thread
		participants string
		last         int64
	)
	if err := row.Scan(&t.ID, &t.UserID, &t.Subject, &t.NormSubject, &participants,
		&t.MessageCount, &t.UnreadCount, &last); err != nil {
		return Thread{}, err
	}
	t.Participants = decodeList(participants)
	t.LastMessageAt = fromUnix(last)
	return t, nil
}

func listThreads(q dbtx, where string, args ...any) ([]Thread, error) {
	rows, err := q.Query(`SELECT `+threadColumns+` FROM threads `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Thread
	for rows.Next() {
		t, err := scanThread(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ListThreads returns a user's threads ordered by newest activity first.
func (s *Store) ListThreads(userID int64) ([]Thread, error) {
	out, err := listThreads(s.db, `WHERE user_id = ? ORDER BY last_message_at DESC, id DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("list threads: %w", err)
	}
	return out, nil
}

// SearchThreads returns the threads matching query in their subject,
// participants, or any message's sender, recipients, subject, or body. It
// understands from:, to:, subject:, is:unread/read, before:, and after:
// operators; free-text terms match any of those fields. An empty query
// returns every thread.
func (s *Store) SearchThreads(userID int64, query string) ([]Thread, error) {
	terms := mail.ParseSearchQuery(query)
	if len(terms) == 0 {
		return s.ListThreads(userID)
	}
	where := "WHERE user_id = ?"
	args := []any{userID}
	for _, term := range terms {
		switch term.Field {
		case "is":
			if term.Value == "unread" {
				where += " AND unread_count > 0"
			} else {
				where += " AND unread_count = 0"
			}
		case "before", "after":
			day, err := time.Parse("2006-01-02", term.Value)
			if err != nil {
				like := searchLike(term.Value)
				where += ` AND (LOWER(subject) LIKE ? ESCAPE '\' OR LOWER(participants) LIKE ? ESCAPE '\')`
				args = append(args, like, like)
				continue
			}
			op := "<"
			if term.Field == "after" {
				op = ">"
			}
			where += " AND last_message_at " + op + " ?"
			args = append(args, day.Unix())
		case "from":
			like := searchLike(term.Value)
			where += ` AND EXISTS (SELECT 1 FROM messages m WHERE m.thread_id = threads.id AND (
				LOWER(m.from_name) LIKE ? ESCAPE '\' OR LOWER(m.from_addr) LIKE ? ESCAPE '\'
			))`
			args = append(args, like, like)
		case "to":
			like := searchLike(term.Value)
			where += ` AND EXISTS (SELECT 1 FROM messages m WHERE m.thread_id = threads.id AND (
				LOWER(m.to_addrs) LIKE ? ESCAPE '\' OR
				LOWER(m.cc_addrs) LIKE ? ESCAPE '\' OR
				LOWER(m.bcc_addrs) LIKE ? ESCAPE '\'
			))`
			args = append(args, like, like, like)
		case "subject":
			like := searchLike(term.Value)
			where += ` AND (LOWER(subject) LIKE ? ESCAPE '\' OR EXISTS (
				SELECT 1 FROM messages m WHERE m.thread_id = threads.id AND LOWER(m.subject) LIKE ? ESCAPE '\'
			))`
			args = append(args, like, like)
		default:
			like := searchLike(term.Value)
			where += ` AND (
				LOWER(subject) LIKE ? ESCAPE '\' OR
				LOWER(participants) LIKE ? ESCAPE '\' OR
				EXISTS (
					SELECT 1 FROM messages m WHERE m.thread_id = threads.id AND (
						LOWER(m.from_name) LIKE ? ESCAPE '\' OR
						LOWER(m.from_addr) LIKE ? ESCAPE '\' OR
						LOWER(m.to_addrs) LIKE ? ESCAPE '\' OR
						LOWER(m.cc_addrs) LIKE ? ESCAPE '\' OR
						LOWER(m.bcc_addrs) LIKE ? ESCAPE '\' OR
						LOWER(m.subject) LIKE ? ESCAPE '\' OR
						LOWER(m.body_text) LIKE ? ESCAPE '\'
					)
				)
			)`
			args = append(args, like, like, like, like, like, like, like, like, like)
		}
	}
	out, err := listThreads(s.db, where+` ORDER BY last_message_at DESC, id DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("search threads: %w", err)
	}
	return out, nil
}

func searchLike(s string) string {
	return "%" + escapeLike(strings.ToLower(strings.TrimSpace(s))) + "%"
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

const messageColumns = `id, thread_id, user_id, direction, message_id_header, in_reply_to, refs, from_name, from_addr, to_addrs, cc_addrs, bcc_addrs, subject, body_text, body_html, snippet, created_at, status, resend_id, error_text, delivery_status, delivery_error`

func scanMessage(row interface{ Scan(...any) error }) (Message, error) {
	var (
		m           Message
		to, cc, bcc string
		created     int64
	)
	if err := row.Scan(&m.ID, &m.ThreadID, &m.UserID, &m.Direction, &m.MessageIDHeader,
		&m.InReplyTo, &m.Refs, &m.FromName, &m.FromAddr, &to, &cc, &bcc, &m.Subject,
		&m.BodyText, &m.BodyHTML, &m.Snippet, &created, &m.Status, &m.ResendID, &m.ErrorText,
		&m.DeliveryStatus, &m.DeliveryError); err != nil {
		return Message{}, err
	}
	m.ToAddrs = decodeList(to)
	m.CCAddrs = decodeList(cc)
	m.BCCAddrs = decodeList(bcc)
	m.CreatedAt = fromUnix(created)
	return m, nil
}

// ListUserMessages returns every message in a user's mailbox ordered by
// thread, then oldest first inside each thread.
func (s *Store) ListUserMessages(userID int64) ([]Message, error) {
	rows, err := s.db.Query(
		`SELECT `+messageColumns+` FROM messages WHERE user_id = ? ORDER BY thread_id, created_at, id`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()

	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate messages: %w", err)
	}
	return out, nil
}

// MarkThreadRead clears a thread's unread count.
func (s *Store) MarkThreadRead(threadID int64) error {
	return markThread(s.db, `UPDATE threads SET unread_count = 0 WHERE id = ?`, threadID)
}

// MarkAllThreadsRead clears the unread count on every thread owned by userID.
func (s *Store) MarkAllThreadsRead(userID int64) error {
	if _, err := s.db.Exec(`UPDATE threads SET unread_count = 0 WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("mark all threads read: %w", err)
	}
	return nil
}

// MarkThreadUnread flags a thread as having unread mail.
func (s *Store) MarkThreadUnread(threadID int64) error {
	return markThread(s.db,
		`UPDATE threads SET unread_count = CASE WHEN unread_count > 0 THEN unread_count ELSE 1 END WHERE id = ?`,
		threadID)
}

func markThread(q dbtx, query string, threadID int64) error {
	res, err := q.Exec(query, threadID)
	if err != nil {
		return fmt.Errorf("update thread unread: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update thread unread: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func insertThread(q dbtx, userID int64, subject string, participants []string, lastMessageAt time.Time) (Thread, error) {
	norm := mail.NormalizeSubject(subject)
	last := lastMessageAt.Unix()
	res, err := q.Exec(
		`INSERT INTO threads (user_id, subject, norm_subject, participants, message_count, unread_count, last_message_at)
		 VALUES (?, ?, ?, ?, 0, 0, ?)`,
		userID, subject, norm, encodeList(participants), last,
	)
	if err != nil {
		if isForeignKeyErr(err) {
			return Thread{}, ErrNotFound
		}
		return Thread{}, fmt.Errorf("insert thread: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Thread{}, fmt.Errorf("insert thread: %w", err)
	}
	return Thread{
		ID:            id,
		UserID:        userID,
		Subject:       subject,
		NormSubject:   norm,
		Participants:  participants,
		LastMessageAt: fromUnix(last),
	}, nil
}

// InsertThread creates a thread row for userID. It returns ErrNotFound when
// the user does not exist.
func (s *Store) InsertThread(userID int64, subject string, participants []string, lastMessageAt time.Time) (Thread, error) {
	t, err := insertThread(s.db, userID, subject, participants, lastMessageAt)
	if err != nil {
		return Thread{}, err
	}
	return t, nil
}

func insertMessage(q dbtx, m Message) (Message, error) {
	if m.Direction != "in" && m.Direction != "out" {
		return Message{}, fmt.Errorf("insert message: invalid direction %q", m.Direction)
	}
	if m.Status == "" {
		if m.Direction == "in" {
			m.Status = "received"
		} else {
			m.Status = "sent"
		}
	}
	if m.Snippet == "" {
		m.Snippet = mail.Snippet(m.BodyText, 92)
	}
	created := m.CreatedAt.Unix()
	res, err := q.Exec(
		`INSERT INTO messages (thread_id, user_id, direction, message_id_header, in_reply_to, refs,
		   from_name, from_addr, to_addrs, cc_addrs, bcc_addrs, subject, body_text, body_html, snippet,
		   created_at, status, resend_id, error_text, delivery_status, delivery_error)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ThreadID, m.UserID, m.Direction, m.MessageIDHeader, m.InReplyTo, m.Refs,
		m.FromName, m.FromAddr, encodeList(m.ToAddrs), encodeList(m.CCAddrs), encodeList(m.BCCAddrs), m.Subject,
		m.BodyText, m.BodyHTML, m.Snippet, created, m.Status, m.ResendID, m.ErrorText,
		m.DeliveryStatus, m.DeliveryError,
	)
	if err != nil {
		if isForeignKeyErr(err) {
			return Message{}, ErrNotFound
		}
		if isUniqueErr(err) {
			return Message{}, ErrDuplicateMessage
		}
		return Message{}, fmt.Errorf("insert message: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Message{}, fmt.Errorf("insert message: %w", err)
	}
	unread := 0
	if m.Direction == "in" {
		unread = 1
	}
	if _, err := q.Exec(
		`UPDATE threads
		 SET message_count = message_count + 1,
		     unread_count = unread_count + ?,
		     last_message_at = CASE WHEN ? > last_message_at THEN ? ELSE last_message_at END
		 WHERE id = ?`,
		unread, created, created, m.ThreadID,
	); err != nil {
		return Message{}, fmt.Errorf("update thread after message: %w", err)
	}
	m.ID = id
	m.CreatedAt = fromUnix(created)
	return m, nil
}

// InsertMessage appends a message to its thread and updates the thread's
// counters and last activity time. It returns ErrNotFound when the thread or
// user does not exist and ErrDuplicateMessage when the Resend id is taken.
func (s *Store) InsertMessage(m Message) (Message, error) {
	out, err := insertMessage(s.db, m)
	if err != nil {
		return Message{}, err
	}
	return out, nil
}
