package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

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
	IsSpam        bool
	MatchSnippet  string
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
	IsSpam          bool
	SpamScore       int
	SpamReason      string
	Attempts        int
	NextAttemptAt   time.Time
	IdempotencyKey  string
	ScheduledAt     time.Time
	ReadAt          time.Time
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

const threadColumns = `id, user_id, subject, norm_subject, participants, message_count, unread_count, last_message_at, is_spam`

func scanThread(row interface{ Scan(...any) error }) (Thread, error) {
	var (
		t            Thread
		participants string
		last         int64
		isSpam       int
	)
	if err := row.Scan(&t.ID, &t.UserID, &t.Subject, &t.NormSubject, &participants,
		&t.MessageCount, &t.UnreadCount, &last, &isSpam); err != nil {
		return Thread{}, err
	}
	t.Participants = decodeList(participants)
	t.LastMessageAt = fromUnix(last)
	t.IsSpam = isSpam != 0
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

// ListThreads returns a user's non-spam threads ordered by newest activity
// first. Use SearchThreads with is:spam to list the spam filter.
func (s *Store) ListThreads(userID int64) ([]Thread, error) {
	out, err := listThreads(s.db, `WHERE user_id = ? AND is_spam = 0 ORDER BY last_message_at DESC, id DESC`, userID)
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
	hasSpamFilter := false
	var ftsTerms []string
	for _, term := range terms {
		if term.Field == "is" && (term.Value == "spam" || term.Value == "notspam" || term.Value == "ham") {
			hasSpamFilter = true
		}
	}
	if !hasSpamFilter {
		where += " AND is_spam = 0"
	}
	for _, term := range terms {
		switch term.Field {
		case "is":
			switch term.Value {
			case "unread":
				where += " AND unread_count > 0"
			case "read":
				where += " AND unread_count = 0"
			case "spam":
				where += " AND is_spam = 1"
			case "notspam", "ham":
				where += " AND is_spam = 0"
			}
		case "before", "after":
			day, err := time.Parse("2006-01-02", term.Value)
			if err != nil {
				like := searchLike(term.Value)
				where += ` AND (LOWER(subject) LIKE ? ESCAPE '\' OR LOWER(participants) LIKE ? ESCAPE '\')`
				args = append(args, like, like)
				continue
			}
			if term.Field == "after" {
				where += " AND last_message_at >= ?"
				args = append(args, day.Add(24*time.Hour).Unix())
			} else {
				where += " AND last_message_at < ?"
				args = append(args, day.Unix())
			}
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
			if hasSearchWord(term.Value) {
				where += ` AND (
					LOWER(subject) LIKE ? ESCAPE '\' OR
					LOWER(participants) LIKE ? ESCAPE '\' OR
					EXISTS (
						SELECT 1 FROM messages m
						WHERE m.thread_id = threads.id
						  AND m.id IN (SELECT rowid FROM message_fts WHERE message_fts MATCH ?)
					)
				)`
				like := searchLike(term.Value)
				phrase := ftsPhrase(term.Value)
				args = append(args, like, like, phrase)
				ftsTerms = append(ftsTerms, phrase)
			} else {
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
	}
	out, err := listThreads(s.db, where+` ORDER BY last_message_at DESC, id DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("search threads: %w", err)
	}
	if len(ftsTerms) > 0 {
		match := strings.Join(ftsTerms, " OR ")
		scores := make(map[int64]float64, len(out))
		for i := range out {
			snippet, score, matched, err := s.threadMatchSnippet(out[i].ID, match)
			if err != nil {
				return nil, err
			}
			out[i].MatchSnippet = snippet
			if matched {
				scores[out[i].ID] = score
			}
		}
		sort.SliceStable(out, func(i, j int) bool {
			si, oki := scores[out[i].ID]
			sj, okj := scores[out[j].ID]
			if oki != okj {
				return oki
			}
			if oki && si != sj {
				return si < sj
			}
			if !out[i].LastMessageAt.Equal(out[j].LastMessageAt) {
				return out[i].LastMessageAt.After(out[j].LastMessageAt)
			}
			return out[i].ID > out[j].ID
		})
	}
	return out, nil
}

func (s *Store) threadMatchSnippet(threadID int64, match string) (string, float64, bool, error) {
	var (
		snippet string
		score   float64
	)
	err := s.db.QueryRow(
		`SELECT snippet(message_fts, -1, '', '', '…', 16), bm25(message_fts)
		 FROM message_fts JOIN messages m ON m.id = message_fts.rowid
		 WHERE m.thread_id = ? AND message_fts MATCH ?
		 ORDER BY bm25(message_fts) LIMIT 1`,
		threadID, match,
	).Scan(&snippet, &score)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, fmt.Errorf("search snippet: %w", err)
	}
	return strings.Join(strings.Fields(snippet), " "), score, true, nil
}

func searchLike(s string) string {
	return "%" + escapeLike(strings.ToLower(strings.TrimSpace(s))) + "%"
}

func hasSearchWord(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func ftsPhrase(s string) string {
	return `"` + strings.ReplaceAll(strings.TrimSpace(s), `"`, `""`) + `"`
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

const messageColumns = `id, thread_id, user_id, direction, message_id_header, in_reply_to, refs, from_name, from_addr, to_addrs, cc_addrs, bcc_addrs, subject, body_text, body_html, snippet, created_at, status, resend_id, error_text, delivery_status, delivery_error, is_spam, spam_score, spam_reason, attempts, next_attempt_at, idempotency_key, scheduled_at, read_at`

func scanMessage(row interface{ Scan(...any) error }) (Message, error) {
	var (
		m           Message
		to, cc, bcc string
		created     int64
		isSpam      int
		nextAttempt int64
		scheduled   int64
		readAt      int64
	)
	if err := row.Scan(&m.ID, &m.ThreadID, &m.UserID, &m.Direction, &m.MessageIDHeader,
		&m.InReplyTo, &m.Refs, &m.FromName, &m.FromAddr, &to, &cc, &bcc, &m.Subject,
		&m.BodyText, &m.BodyHTML, &m.Snippet, &created, &m.Status, &m.ResendID, &m.ErrorText,
		&m.DeliveryStatus, &m.DeliveryError, &isSpam, &m.SpamScore, &m.SpamReason,
		&m.Attempts, &nextAttempt, &m.IdempotencyKey, &scheduled, &readAt); err != nil {
		return Message{}, err
	}
	m.ToAddrs = decodeList(to)
	m.CCAddrs = decodeList(cc)
	m.BCCAddrs = decodeList(bcc)
	m.CreatedAt = fromUnix(created)
	m.IsSpam = isSpam != 0
	if nextAttempt > 0 {
		m.NextAttemptAt = fromUnix(nextAttempt)
	}
	if scheduled > 0 {
		m.ScheduledAt = fromUnix(scheduled)
	}
	if readAt > 0 {
		m.ReadAt = fromUnix(readAt)
	}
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

// ListThreadMessages returns the messages in one thread owned by userID,
// oldest first.
func (s *Store) ListThreadMessages(userID, threadID int64) ([]Message, error) {
	if _, err := threadForUser(s.db, userID, threadID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(
		`SELECT `+messageColumns+` FROM messages WHERE user_id = ? AND thread_id = ? ORDER BY created_at, id`,
		userID, threadID,
	)
	if err != nil {
		return nil, fmt.Errorf("list thread messages: %w", err)
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("scan thread message: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate thread messages: %w", err)
	}
	return out, nil
}

// SetThreadSpam marks or unmarks a user's thread as spam and clears its unread
// count when marking it spam. It returns ErrNotFound when the thread is not
// owned by userID.
func (s *Store) SetThreadSpam(userID, threadID int64, spam bool) error {
	flag := 0
	if spam {
		flag = 1
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin set thread spam: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(
		`UPDATE threads SET is_spam = ?, unread_count = CASE WHEN ? = 1 THEN 0 ELSE unread_count END
		 WHERE id = ? AND user_id = ?`,
		flag, flag, threadID, userID,
	)
	if err != nil {
		return fmt.Errorf("set thread spam: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("set thread spam: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	if spam {
		if _, err := tx.Exec(`UPDATE messages SET is_spam = 1, read_at = CASE WHEN read_at = 0 THEN created_at ELSE read_at END WHERE thread_id = ? AND user_id = ?`, threadID, userID); err != nil {
			return fmt.Errorf("set message spam: %w", err)
		}
	} else {
		if _, err := tx.Exec(`UPDATE messages SET is_spam = 0 WHERE thread_id = ? AND user_id = ?`, threadID, userID); err != nil {
			return fmt.Errorf("set message spam: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit set thread spam: %w", err)
	}
	return nil
}

// DeleteThread permanently deletes a user's thread and its messages. Message
// rows are removed first so the FTS delete triggers stay in sync; it returns
// ErrNotFound when the thread is not owned by userID.
func (s *Store) DeleteThread(userID, threadID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin delete thread: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM messages WHERE thread_id = ? AND user_id = ?`, threadID, userID); err != nil {
		return fmt.Errorf("delete thread messages: %w", err)
	}
	res, err := tx.Exec(`DELETE FROM threads WHERE id = ? AND user_id = ?`, threadID, userID)
	if err != nil {
		return fmt.Errorf("delete thread: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete thread: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete thread: %w", err)
	}
	return nil
}

// MarkThreadRead marks every inbound message in a thread read and clears its
// unread count. It returns ErrNotFound when the thread is not owned by userID.
func (s *Store) MarkThreadRead(userID, threadID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin mark thread read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`UPDATE threads SET unread_count = 0 WHERE id = ? AND user_id = ?`, threadID, userID)
	if err != nil {
		return fmt.Errorf("mark thread read: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("mark thread read: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(
		`UPDATE messages SET read_at = CASE WHEN read_at = 0 THEN created_at ELSE read_at END
		 WHERE thread_id = ? AND user_id = ? AND direction = 'in'`,
		threadID, userID,
	); err != nil {
		return fmt.Errorf("mark thread messages read: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit mark thread read: %w", err)
	}
	return nil
}

// MarkAllThreadsRead marks every inbound message read and clears every unread
// count for userID.
func (s *Store) MarkAllThreadsRead(userID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin mark all read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(
		`UPDATE messages SET read_at = CASE WHEN read_at = 0 THEN created_at ELSE read_at END
		 WHERE user_id = ? AND direction = 'in' AND read_at = 0`,
		userID,
	); err != nil {
		return fmt.Errorf("mark all messages read: %w", err)
	}
	if _, err := tx.Exec(`UPDATE threads SET unread_count = 0 WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("mark all threads read: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit mark all read: %w", err)
	}
	return nil
}

// MarkThreadUnread marks the newest inbound message in a thread unread and
// recomputes the thread's unread count. Threads with no inbound mail keep the
// legacy thread-level flag so outbound-only conversations can still be flagged.
// It returns ErrNotFound when the thread is not owned by userID.
func (s *Store) MarkThreadUnread(userID, threadID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin mark thread unread: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var exists int
	err = tx.QueryRow(`SELECT 1 FROM threads WHERE id = ? AND user_id = ?`, threadID, userID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lookup thread unread: %w", err)
	}
	var msgID int64
	err = tx.QueryRow(
		`SELECT id FROM messages WHERE thread_id = ? AND user_id = ? AND direction = 'in'
		 ORDER BY created_at DESC, id DESC LIMIT 1`,
		threadID, userID,
	).Scan(&msgID)
	switch {
	case err == nil:
		if _, err := tx.Exec(`UPDATE messages SET read_at = 0 WHERE id = ?`, msgID); err != nil {
			return fmt.Errorf("mark message unread: %w", err)
		}
		if _, err := recomputeThreadUnread(tx, threadID); err != nil {
			return err
		}
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.Exec(`UPDATE threads SET unread_count = CASE WHEN unread_count > 0 THEN unread_count ELSE 1 END WHERE id = ?`, threadID); err != nil {
			return fmt.Errorf("mark outbound thread unread: %w", err)
		}
	default:
		return fmt.Errorf("find newest inbound message: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit mark thread unread: %w", err)
	}
	return nil
}

// SetMessageRead marks one inbound message read or unread and recomputes its
// thread's unread count so the two stay consistent. It returns the message's
// thread id and the new thread unread count. Outbound mail and messages the
// user does not own return ErrNotFound.
func (s *Store) SetMessageRead(userID, messageID int64, read bool) (int64, int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, fmt.Errorf("begin set message read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var (
		threadID  int64
		direction string
	)
	err = tx.QueryRow(`SELECT thread_id, direction FROM messages WHERE id = ? AND user_id = ?`, messageID, userID).Scan(&threadID, &direction)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, ErrNotFound
	}
	if err != nil {
		return 0, 0, fmt.Errorf("lookup message read: %w", err)
	}
	if direction != "in" {
		return 0, 0, ErrNotFound
	}
	if read {
		if _, err := tx.Exec(`UPDATE messages SET read_at = CASE WHEN read_at = 0 THEN created_at ELSE read_at END WHERE id = ?`, messageID); err != nil {
			return 0, 0, fmt.Errorf("mark message read: %w", err)
		}
	} else {
		if _, err := tx.Exec(`UPDATE messages SET read_at = 0 WHERE id = ?`, messageID); err != nil {
			return 0, 0, fmt.Errorf("mark message unread: %w", err)
		}
	}
	unread, err := recomputeThreadUnread(tx, threadID)
	if err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("commit set message read: %w", err)
	}
	return threadID, unread, nil
}

func recomputeThreadUnread(q dbtx, threadID int64) (int, error) {
	var unread int
	if err := q.QueryRow(
		`SELECT COUNT(*) FROM messages WHERE thread_id = ? AND direction = 'in' AND read_at = 0 AND is_spam = 0`,
		threadID,
	).Scan(&unread); err != nil {
		return 0, fmt.Errorf("count thread unread: %w", err)
	}
	if _, err := q.Exec(`UPDATE threads SET unread_count = ? WHERE id = ?`, unread, threadID); err != nil {
		return 0, fmt.Errorf("update thread unread: %w", err)
	}
	return unread, nil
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
	var threadOwner int64
	err := q.QueryRow(`SELECT user_id FROM threads WHERE id = ?`, m.ThreadID).Scan(&threadOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, ErrNotFound
	}
	if err != nil {
		return Message{}, fmt.Errorf("check thread owner: %w", err)
	}
	if threadOwner != m.UserID {
		return Message{}, ErrNotFound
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
	nextAttempt := int64(0)
	if !m.NextAttemptAt.IsZero() {
		nextAttempt = m.NextAttemptAt.Unix()
	}
	scheduledAt := int64(0)
	if !m.ScheduledAt.IsZero() {
		scheduledAt = m.ScheduledAt.Unix()
	}
	readAt := int64(0)
	switch {
	case m.Direction == "out" || m.IsSpam:
		readAt = created
	case !m.ReadAt.IsZero():
		readAt = m.ReadAt.Unix()
	}
	isSpam := 0
	if m.IsSpam {
		isSpam = 1
	}
	res, err := q.Exec(
		`INSERT INTO messages (thread_id, user_id, direction, message_id_header, in_reply_to, refs,
		   from_name, from_addr, to_addrs, cc_addrs, bcc_addrs, subject, body_text, body_html, snippet,
		   created_at, status, resend_id, error_text, delivery_status, delivery_error,
		   is_spam, spam_score, spam_reason, attempts, next_attempt_at, idempotency_key, scheduled_at, read_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ThreadID, m.UserID, m.Direction, m.MessageIDHeader, m.InReplyTo, m.Refs,
		m.FromName, m.FromAddr, encodeList(m.ToAddrs), encodeList(m.CCAddrs), encodeList(m.BCCAddrs), m.Subject,
		m.BodyText, m.BodyHTML, m.Snippet, created, m.Status, m.ResendID, m.ErrorText,
		m.DeliveryStatus, m.DeliveryError, isSpam, m.SpamScore, m.SpamReason,
		m.Attempts, nextAttempt, m.IdempotencyKey, scheduledAt, readAt,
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
	if m.Direction == "in" && !m.IsSpam && readAt == 0 {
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
	if readAt > 0 {
		m.ReadAt = fromUnix(readAt)
	}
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

// MailboxStats summarizes a user's non-spam and spam threads.
type MailboxStats struct {
	Threads int
	Unread  int
	Spam    int
}

// MailboxStats returns thread, unread, and spam counts for status displays.
func (s *Store) MailboxStats(userID int64) (MailboxStats, error) {
	var st MailboxStats
	if err := s.db.QueryRow(
		`SELECT COUNT(*), COALESCE(SUM(unread_count), 0) FROM threads WHERE user_id = ? AND is_spam = 0`,
		userID,
	).Scan(&st.Threads, &st.Unread); err != nil {
		return MailboxStats{}, fmt.Errorf("count threads: %w", err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM threads WHERE user_id = ? AND is_spam = 1`, userID).Scan(&st.Spam); err != nil {
		return MailboxStats{}, fmt.Errorf("count spam threads: %w", err)
	}
	return st, nil
}
