package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// OutboundReserveGrace is how long a freshly reserved outbound message waits
// before the background worker will claim it. The interactive send path starts
// its own attempt immediately; the grace covers a crash before that happens.
const OutboundReserveGrace = 30 * time.Second

// SendLimits are the app-side outbound caps enforced before calling Resend.
type SendLimits struct {
	PerUserDay int
	PerUserMin int
	GlobalDay  int
}

// RateLimitError reports which send limit was hit and when it resets.
type RateLimitError struct {
	Scope      string // "user-day", "user-minute", or "global-day"
	Limit      int
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("send rate limited (%s: %d, retry in %s)", e.Scope, e.Limit, e.RetryAfter.Round(time.Second))
}

// OutboundRequest is an outbound message a signed-in user is sending. From is
// always the authenticated user's own address, filled in by the caller.
type OutboundRequest struct {
	UserID    int64
	FromName  string
	FromAddr  string
	ThreadID  int64 // 0 creates a new thread
	ToAddrs   []string
	CCAddrs   []string
	BCCAddrs  []string
	Subject   string
	BodyText  string
	MessageID string
	InReplyTo string
	Refs      string
}

func uniqueStrings(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it == "" || seen[it] {
			continue
		}
		seen[it] = true
		out = append(out, it)
	}
	return out
}

// checkSendLimits counts queued and sent outbound messages inside the daily
// (UTC) and per-minute windows and returns a RateLimitError when a cap is hit.
func checkSendLimits(q dbtx, userID int64, limits SendLimits, now time.Time) error {
	utc := now.UTC()
	dayStart := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	dayReset := dayStart.Add(24 * time.Hour)
	minuteStart := utc.Add(-time.Minute)
	const active = `direction = 'out' AND status IN ('queued', 'sent')`

	count := func(query string, args ...any) (int, error) {
		var n int
		err := q.QueryRow(query, args...).Scan(&n)
		return n, err
	}

	if limits.PerUserDay > 0 {
		n, err := count(`SELECT COUNT(*) FROM messages WHERE user_id = ? AND `+active+` AND created_at >= ?`,
			userID, dayStart.Unix())
		if err != nil {
			return fmt.Errorf("count daily sends: %w", err)
		}
		if n >= limits.PerUserDay {
			return &RateLimitError{Scope: "user-day", Limit: limits.PerUserDay, RetryAfter: dayReset.Sub(utc)}
		}
	}
	if limits.PerUserMin > 0 {
		n, err := count(`SELECT COUNT(*) FROM messages WHERE user_id = ? AND `+active+` AND created_at >= ?`,
			userID, minuteStart.Unix())
		if err != nil {
			return fmt.Errorf("count minute sends: %w", err)
		}
		if n >= limits.PerUserMin {
			retry := time.Minute
			var oldest sql.NullInt64
			if err := q.QueryRow(`SELECT MIN(created_at) FROM messages WHERE user_id = ? AND `+active+` AND created_at >= ?`,
				userID, minuteStart.Unix()).Scan(&oldest); err == nil && oldest.Valid {
				retry = time.Unix(oldest.Int64, 0).Add(time.Minute).Sub(utc)
				if retry < 0 {
					retry = 0
				}
			}
			return &RateLimitError{Scope: "user-minute", Limit: limits.PerUserMin, RetryAfter: retry}
		}
	}
	if limits.GlobalDay > 0 {
		n, err := count(`SELECT COUNT(*) FROM messages WHERE `+active+` AND created_at >= ?`,
			dayStart.Unix())
		if err != nil {
			return fmt.Errorf("count global sends: %w", err)
		}
		if n >= limits.GlobalDay {
			return &RateLimitError{Scope: "global-day", Limit: limits.GlobalDay, RetryAfter: dayReset.Sub(utc)}
		}
	}
	return nil
}

func threadForUser(q dbtx, userID, threadID int64) (Thread, error) {
	th, err := scanThread(q.QueryRow(`SELECT `+threadColumns+` FROM threads WHERE id = ? AND user_id = ?`, threadID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return Thread{}, ErrNotFound
	}
	if err != nil {
		return Thread{}, fmt.Errorf("lookup thread: %w", err)
	}
	return th, nil
}

// ThreadForUser returns one thread owned by userID, or ErrNotFound.
func (s *Store) ThreadForUser(userID, threadID int64) (Thread, error) {
	return threadForUser(s.db, userID, threadID)
}

// LastThreadMessage returns the newest message in a thread owned by userID.
func (s *Store) LastThreadMessage(userID, threadID int64) (Message, error) {
	if _, err := threadForUser(s.db, userID, threadID); err != nil {
		return Message{}, err
	}
	m, err := scanMessage(s.db.QueryRow(
		`SELECT `+messageColumns+` FROM messages WHERE thread_id = ? AND user_id = ? ORDER BY created_at DESC, id DESC LIMIT 1`,
		threadID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, ErrNotFound
	}
	if err != nil {
		return Message{}, fmt.Errorf("last thread message: %w", err)
	}
	return m, nil
}

// ReserveOutbound atomically checks the send limits and records the message as
// queued, creating its thread for a new conversation. It returns the queued
// message and its thread. The row gets a stable idempotency key and a short
// grace period so the interactive send path can attempt delivery first.
func (s *Store) ReserveOutbound(req OutboundRequest, limits SendLimits, now time.Time) (Message, Thread, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Message{}, Thread{}, fmt.Errorf("begin reserve outbound: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := checkSendLimits(tx, req.UserID, limits, now); err != nil {
		return Message{}, Thread{}, err
	}

	var th Thread
	if req.ThreadID != 0 {
		th, err = threadForUser(tx, req.UserID, req.ThreadID)
		if err != nil {
			return Message{}, Thread{}, err
		}
	} else {
		participants := uniqueStrings(append(append([]string{req.FromAddr}, req.ToAddrs...), req.CCAddrs...))
		th, err = insertThread(tx, req.UserID, req.Subject, participants, now)
		if err != nil {
			return Message{}, Thread{}, err
		}
	}

	msg, err := insertMessage(tx, Message{
		ThreadID:        th.ID,
		UserID:          req.UserID,
		Direction:       "out",
		MessageIDHeader: req.MessageID,
		InReplyTo:       req.InReplyTo,
		Refs:            req.Refs,
		FromName:        req.FromName,
		FromAddr:        req.FromAddr,
		ToAddrs:         req.ToAddrs,
		CCAddrs:         req.CCAddrs,
		BCCAddrs:        req.BCCAddrs,
		Subject:         req.Subject,
		BodyText:        req.BodyText,
		CreatedAt:       now,
		Status:          "queued",
		NextAttemptAt:   now.Add(OutboundReserveGrace),
	})
	if err != nil {
		return Message{}, Thread{}, err
	}
	key := fmt.Sprintf("shmail-msg-%d", msg.ID)
	if _, err := tx.Exec(`UPDATE messages SET idempotency_key = ? WHERE id = ?`, key, msg.ID); err != nil {
		return Message{}, Thread{}, fmt.Errorf("set outbound idempotency key: %w", err)
	}
	msg.IdempotencyKey = key
	th.MessageCount++
	if msg.CreatedAt.After(th.LastMessageAt) {
		th.LastMessageAt = msg.CreatedAt
	}
	if err := tx.Commit(); err != nil {
		return Message{}, Thread{}, fmt.Errorf("commit reserve outbound: %w", err)
	}
	return msg, th, nil
}

// StartOutboundAttempt records the start of a delivery attempt for a queued
// message and leases it until now+lease so the worker will not claim it while
// the caller is talking to Resend. It increments the attempt counter.
func (s *Store) StartOutboundAttempt(id int64, now time.Time, lease time.Duration) (Message, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Message{}, fmt.Errorf("begin start outbound attempt: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(
		`UPDATE messages SET attempts = attempts + 1, next_attempt_at = ?
		 WHERE id = ? AND direction = 'out' AND status = 'queued'`,
		now.Add(lease).Unix(), id,
	)
	if err != nil {
		return Message{}, fmt.Errorf("start outbound attempt: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Message{}, fmt.Errorf("start outbound attempt: %w", err)
	}
	if n == 0 {
		return Message{}, ErrNotFound
	}
	m, err := scanMessage(tx.QueryRow(`SELECT `+messageColumns+` FROM messages WHERE id = ?`, id))
	if err != nil {
		return Message{}, fmt.Errorf("load outbound attempt: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Message{}, fmt.Errorf("commit start outbound attempt: %w", err)
	}
	return m, nil
}

// ClaimDueOutbound leases up to limit queued outbound messages whose next
// attempt is due at now. Each claimed row has attempts incremented and
// next_attempt_at moved to now+lease, so a crashed worker's message becomes
// eligible again after the lease expires and concurrent workers cannot claim
// the same row twice.
func (s *Store) ClaimDueOutbound(now time.Time, lease time.Duration, limit int) ([]Message, error) {
	if limit <= 0 {
		return nil, nil
	}
	nowUnix := now.Unix()
	rows, err := s.db.Query(
		`SELECT id FROM messages
		 WHERE direction = 'out' AND status = 'queued' AND next_attempt_at <= ?
		 ORDER BY next_attempt_at, id LIMIT ?`,
		nowUnix, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list due outbound: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan due outbound: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("iterate due outbound: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close due outbound: %w", err)
	}

	leaseUntil := now.Add(lease).Unix()
	var claimed []Message
	for _, id := range ids {
		res, err := s.db.Exec(
			`UPDATE messages SET attempts = attempts + 1, next_attempt_at = ?
			 WHERE id = ? AND direction = 'out' AND status = 'queued' AND next_attempt_at <= ?`,
			leaseUntil, id, nowUnix,
		)
		if err != nil {
			return claimed, fmt.Errorf("claim outbound %d: %w", id, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return claimed, fmt.Errorf("claim outbound %d: %w", id, err)
		}
		if n == 0 {
			continue
		}
		m, err := scanMessage(s.db.QueryRow(`SELECT `+messageColumns+` FROM messages WHERE id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return claimed, fmt.Errorf("load claimed outbound %d: %w", id, err)
		}
		claimed = append(claimed, m)
	}
	return claimed, nil
}

// ScheduleOutboundRetry leaves a queued outbound message in place with its
// next attempt time and last error recorded, for the worker to pick up later.
func (s *Store) ScheduleOutboundRetry(id int64, nextAttempt time.Time, errorText string) error {
	res, err := s.db.Exec(
		`UPDATE messages SET status = 'queued', next_attempt_at = ?, error_text = ?
		 WHERE id = ? AND direction = 'out' AND status = 'queued'`,
		nextAttempt.Unix(), errorText, id,
	)
	if err != nil {
		return fmt.Errorf("schedule outbound retry: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("schedule outbound retry: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateOutbound records the result of delivering an outbound message. status
// is "sent", "failed", or "queued". A non-empty messageIDHeader fills the
// Message-ID Resend assigned to the sent mail. Terminal states clear the next
// attempt time.
func (s *Store) UpdateOutbound(id int64, status, resendID, messageIDHeader, errorText string) error {
	switch status {
	case "queued", "sent", "failed":
	default:
		return fmt.Errorf("update outbound: invalid status %q", status)
	}
	res, err := s.db.Exec(
		`UPDATE messages
		 SET status = ?,
		     resend_id = ?,
		     message_id_header = CASE WHEN ? <> '' THEN ? ELSE message_id_header END,
		     error_text = ?,
		     next_attempt_at = CASE WHEN ? = 'queued' THEN next_attempt_at ELSE 0 END
		 WHERE id = ? AND direction = 'out'`,
		status, resendID, messageIDHeader, messageIDHeader, errorText, status, id,
	)
	if err != nil {
		if isUniqueErr(err) {
			return ErrDuplicateMessage
		}
		return fmt.Errorf("update outbound: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update outbound: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateDelivery records a Resend delivery event for an outbound message
// identified by its Resend email id. status is delivered, bounced,
// complained, delayed, or failed. Unknown ids return ErrNotFound.
func (s *Store) UpdateDelivery(resendID, status, detail string) error {
	switch status {
	case "delivered", "bounced", "complained", "delayed", "failed":
	default:
		return fmt.Errorf("update delivery: invalid status %q", status)
	}
	res, err := s.db.Exec(
		`UPDATE messages SET delivery_status = ?, delivery_error = ? WHERE resend_id = ? AND direction = 'out'`,
		status, detail, resendID,
	)
	if err != nil {
		return fmt.Errorf("update delivery: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update delivery: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ReserveRetry checks the send limits and moves a failed outbound message back
// to queued so it can be sent again. It resets the attempt count, rotates the
// idempotency key because the previous terminal failure was not accepted by
// Resend, and gives the message a fresh timestamp so it sorts as the newest
// mail in its thread and counts against the send window. Queued messages are
// owned by the background worker and cannot be manually re-reserved.
func (s *Store) ReserveRetry(messageID, userID int64, limits SendLimits, now time.Time) (Message, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Message{}, fmt.Errorf("begin reserve retry: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := checkSendLimits(tx, userID, limits, now); err != nil {
		return Message{}, err
	}

	m, err := scanMessage(tx.QueryRow(
		`SELECT `+messageColumns+` FROM messages
		 WHERE id = ? AND user_id = ? AND direction = 'out' AND status = 'failed'`,
		messageID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, ErrNotFound
	}
	if err != nil {
		return Message{}, fmt.Errorf("lookup failed message: %w", err)
	}

	created := now.Unix()
	key := fmt.Sprintf("shmail-msg-%d-retry-%d", messageID, now.UnixNano())
	nextAttempt := now.Add(OutboundReserveGrace)
	if _, err := tx.Exec(
		`UPDATE messages
		 SET status = 'queued', error_text = '', resend_id = '', created_at = ?,
		     attempts = 0, next_attempt_at = ?, idempotency_key = ?
		 WHERE id = ?`,
		created, nextAttempt.Unix(), key, messageID,
	); err != nil {
		return Message{}, fmt.Errorf("requeue message: %w", err)
	}
	if _, err := tx.Exec(
		`UPDATE threads SET last_message_at = CASE WHEN ? > last_message_at THEN ? ELSE last_message_at END WHERE id = ?`,
		created, created, m.ThreadID,
	); err != nil {
		return Message{}, fmt.Errorf("update thread on retry: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Message{}, fmt.Errorf("commit reserve retry: %w", err)
	}
	m.Status = "queued"
	m.ErrorText = ""
	m.ResendID = ""
	m.CreatedAt = fromUnix(created)
	m.Attempts = 0
	m.NextAttemptAt = nextAttempt
	m.IdempotencyKey = key
	return m, nil
}

// SendUsage is the current outbound send count for a user and the global
// budget, using the same active-message definition as the rate limiter.
type SendUsage struct {
	UserDay    int
	UserMinute int
	GlobalDay  int
}

// SendUsage returns the current send counts for status displays.
func (s *Store) SendUsage(userID int64, now time.Time) (SendUsage, error) {
	utc := now.UTC()
	dayStart := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	minuteStart := utc.Add(-time.Minute)
	const active = `direction = 'out' AND status IN ('queued', 'sent')`
	var u SendUsage
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE user_id = ? AND `+active+` AND created_at >= ?`, userID, dayStart.Unix()).Scan(&u.UserDay); err != nil {
		return SendUsage{}, fmt.Errorf("count daily sends: %w", err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE user_id = ? AND `+active+` AND created_at >= ?`, userID, minuteStart.Unix()).Scan(&u.UserMinute); err != nil {
		return SendUsage{}, fmt.Errorf("count minute sends: %w", err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE `+active+` AND created_at >= ?`, dayStart.Unix()).Scan(&u.GlobalDay); err != nil {
		return SendUsage{}, fmt.Errorf("count global sends: %w", err)
	}
	return u, nil
}
