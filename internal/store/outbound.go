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

// activeOutbound matches outbound messages that still hold a send slot.
const activeOutbound = `direction = 'out' AND status IN ('queued', 'sent')`

// outboundSendTime is when a message counts against send limits: the planned
// time for scheduled mail, otherwise its creation time.
const outboundSendTime = `CASE WHEN scheduled_at > 0 THEN scheduled_at ELSE created_at END`

// messageRecipientCount counts every To/Cc/Bcc recipient on a stored message.
func messageRecipientCount(m Message) int {
	n := len(m.ToAddrs) + len(m.CCAddrs) + len(m.BCCAddrs)
	if n < 1 {
		return 1
	}
	return n
}

func requestRecipientCount(req OutboundRequest) int {
	n := len(req.ToAddrs) + len(req.CCAddrs) + len(req.BCCAddrs)
	if n < 1 {
		return 1
	}
	return n
}

func countSendUnits(q dbtx, query string, args ...any) (int, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var to, cc, bcc string
		if err := rows.Scan(&to, &cc, &bcc); err != nil {
			return 0, err
		}
		total += len(decodeList(to)) + len(decodeList(cc)) + len(decodeList(bcc))
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return total, nil
}

// checkSendLimits counts queued and sent outbound mail inside the daily (UTC)
// and per-minute windows containing at. Daily and global budgets count
// recipients (one message with several recipients uses several slots), while
// the per-minute limit counts messages. Scheduled messages count against the
// window they are scheduled for, so the worker can send them without
// rechecking later.
func checkSendLimits(q dbtx, userID int64, limits SendLimits, at time.Time, pending int) error {
	return checkSendLimitsExcluding(q, userID, limits, at, 0, pending)
}

func checkSendLimitsExcluding(q dbtx, userID int64, limits SendLimits, at time.Time, excludeID int64, pending int) error {
	utc := at.UTC()
	dayStart := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	dayEnd := dayStart.Add(24 * time.Hour)
	minuteEnd := utc.Unix()
	minuteStart := utc.Add(-time.Minute).Unix()
	if pending < 1 {
		pending = 1
	}

	count := func(query string, args ...any) (int, error) {
		var n int
		err := q.QueryRow(query, args...).Scan(&n)
		return n, err
	}

	if limits.PerUserDay > 0 {
		n, err := countSendUnits(q, `SELECT to_addrs, cc_addrs, bcc_addrs FROM messages WHERE user_id = ? AND `+activeOutbound+` AND `+outboundSendTime+` >= ? AND `+outboundSendTime+` < ? AND id <> ?`,
			userID, dayStart.Unix(), dayEnd.Unix(), excludeID)
		if err != nil {
			return fmt.Errorf("count daily sends: %w", err)
		}
		if n+pending > limits.PerUserDay {
			return &RateLimitError{Scope: "user-day", Limit: limits.PerUserDay, RetryAfter: dayEnd.Sub(utc)}
		}
	}
	if limits.PerUserMin > 0 {
		n, err := count(`SELECT COUNT(*) FROM messages WHERE user_id = ? AND `+activeOutbound+` AND `+outboundSendTime+` >= ? AND `+outboundSendTime+` <= ? AND id <> ?`,
			userID, minuteStart, minuteEnd, excludeID)
		if err != nil {
			return fmt.Errorf("count minute sends: %w", err)
		}
		if n >= limits.PerUserMin {
			retry := time.Minute
			var oldest sql.NullInt64
			if err := q.QueryRow(`SELECT MIN(`+outboundSendTime+`) FROM messages WHERE user_id = ? AND `+activeOutbound+` AND `+outboundSendTime+` >= ? AND `+outboundSendTime+` <= ? AND id <> ?`,
				userID, minuteStart, minuteEnd, excludeID).Scan(&oldest); err == nil && oldest.Valid {
				retry = time.Unix(oldest.Int64, 0).Add(time.Minute).Sub(utc)
				if retry < 0 {
					retry = 0
				}
			}
			return &RateLimitError{Scope: "user-minute", Limit: limits.PerUserMin, RetryAfter: retry}
		}
	}
	if limits.GlobalDay > 0 {
		n, err := countSendUnits(q, `SELECT to_addrs, cc_addrs, bcc_addrs FROM messages WHERE `+activeOutbound+` AND `+outboundSendTime+` >= ? AND `+outboundSendTime+` < ? AND id <> ?`,
			dayStart.Unix(), dayEnd.Unix(), excludeID)
		if err != nil {
			return fmt.Errorf("count global sends: %w", err)
		}
		if n+pending > limits.GlobalDay {
			return &RateLimitError{Scope: "global-day", Limit: limits.GlobalDay, RetryAfter: dayEnd.Sub(utc)}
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
	return s.reserveOutboundAt(req, limits, now, now, false)
}

// ReserveScheduledOutbound records a message to be sent by the background
// worker at sendAt. It reserves rate-limit slots in the sendAt window rather
// than now, so scheduling for tomorrow does not consume today's budget.
func (s *Store) ReserveScheduledOutbound(req OutboundRequest, limits SendLimits, now, sendAt time.Time) (Message, Thread, error) {
	sendAt = sendAt.UTC().Truncate(time.Second)
	if !sendAt.After(now) {
		return Message{}, Thread{}, errors.New("scheduled send time must be in the future")
	}
	return s.reserveOutboundAt(req, limits, now, sendAt, true)
}

func (s *Store) reserveOutboundAt(req OutboundRequest, limits SendLimits, now, sendAt time.Time, scheduled bool) (Message, Thread, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Message{}, Thread{}, fmt.Errorf("begin reserve outbound: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := checkSendLimitsExcluding(tx, req.UserID, limits, sendAt, 0, requestRecipientCount(req)); err != nil {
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

	msg := Message{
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
	}
	if scheduled {
		msg.NextAttemptAt = sendAt
		msg.ScheduledAt = sendAt
	}
	msg, err = insertMessage(tx, msg)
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
	if err := checkSendLimits(tx, userID, limits, now, messageRecipientCount(m)); err != nil {
		return Message{}, err
	}

	created := now.Unix()
	key := fmt.Sprintf("shmail-msg-%d-retry-%d", messageID, now.UnixNano())
	nextAttempt := now.Add(OutboundReserveGrace)
	if _, err := tx.Exec(
		`UPDATE messages
		 SET status = 'queued', error_text = '', resend_id = '', created_at = ?,
		     attempts = 0, next_attempt_at = ?, idempotency_key = ?, scheduled_at = 0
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
	m.ScheduledAt = time.Time{}
	return m, nil
}

// ListScheduledOutbound returns the user's pending scheduled messages ordered
// by their planned send time.
func (s *Store) ListScheduledOutbound(userID int64) ([]Message, error) {
	rows, err := s.db.Query(
		`SELECT `+messageColumns+` FROM messages
		 WHERE user_id = ? AND direction = 'out' AND status = 'queued' AND scheduled_at > 0
		 ORDER BY scheduled_at, id`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list scheduled outbound: %w", err)
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("scan scheduled outbound: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate scheduled outbound: %w", err)
	}
	return out, nil
}

// CancelScheduledOutbound deletes a scheduled message that the worker has not
// attempted yet and repairs its thread counters. Messages already claimed by
// the worker are locked and return ErrNotFound.
func (s *Store) CancelScheduledOutbound(messageID, userID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin cancel scheduled: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var threadID int64
	err = tx.QueryRow(
		`SELECT thread_id FROM messages
		 WHERE id = ? AND user_id = ? AND direction = 'out' AND status = 'queued'
		   AND scheduled_at > 0 AND attempts = 0`,
		messageID, userID,
	).Scan(&threadID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lookup scheduled message: %w", err)
	}
	res, err := tx.Exec(
		`DELETE FROM messages
		 WHERE id = ? AND user_id = ? AND direction = 'out' AND status = 'queued'
		   AND scheduled_at > 0 AND attempts = 0`,
		messageID, userID,
	)
	if err != nil {
		return fmt.Errorf("delete scheduled message: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete scheduled message: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	var remaining int
	var last int64
	if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(MAX(created_at), 0) FROM messages WHERE thread_id = ?`, threadID).Scan(&remaining, &last); err != nil {
		return fmt.Errorf("count thread after cancel: %w", err)
	}
	if remaining == 0 {
		if _, err := tx.Exec(`DELETE FROM threads WHERE id = ?`, threadID); err != nil {
			return fmt.Errorf("delete empty thread after cancel: %w", err)
		}
	} else {
		if _, err := tx.Exec(`UPDATE threads SET message_count = ?, last_message_at = ? WHERE id = ?`, remaining, last, threadID); err != nil {
			return fmt.Errorf("update thread after cancel: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit cancel scheduled: %w", err)
	}
	return nil
}

// RescheduleScheduledOutbound moves an unattempted scheduled message to a new
// sendAt, checking rate limits in the new window and excluding the message
// itself from the count. The message moves to the newest position in its
// thread.
func (s *Store) RescheduleScheduledOutbound(messageID, userID int64, limits SendLimits, now, sendAt time.Time) (Message, error) {
	sendAt = sendAt.UTC().Truncate(time.Second)
	if !sendAt.After(now) {
		return Message{}, errors.New("scheduled send time must be in the future")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Message{}, fmt.Errorf("begin reschedule: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	m, err := scanMessage(tx.QueryRow(
		`SELECT `+messageColumns+` FROM messages
		 WHERE id = ? AND user_id = ? AND direction = 'out' AND status = 'queued'
		   AND scheduled_at > 0 AND attempts = 0`,
		messageID, userID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, ErrNotFound
	}
	if err != nil {
		return Message{}, fmt.Errorf("lookup scheduled message: %w", err)
	}
	if err := checkSendLimitsExcluding(tx, userID, limits, sendAt, messageID, messageRecipientCount(m)); err != nil {
		return Message{}, err
	}
	res, err := tx.Exec(
		`UPDATE messages
		 SET scheduled_at = ?, next_attempt_at = ?, created_at = ?, error_text = ''
		 WHERE id = ? AND user_id = ? AND direction = 'out' AND status = 'queued'
		   AND scheduled_at > 0 AND attempts = 0`,
		sendAt.Unix(), sendAt.Unix(), now.Unix(), messageID, userID,
	)
	if err != nil {
		return Message{}, fmt.Errorf("reschedule message: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Message{}, fmt.Errorf("reschedule message: %w", err)
	}
	if n == 0 {
		return Message{}, ErrNotFound
	}
	if _, err := tx.Exec(
		`UPDATE threads SET last_message_at = CASE WHEN ? > last_message_at THEN ? ELSE last_message_at END WHERE id = ?`,
		now.Unix(), now.Unix(), m.ThreadID,
	); err != nil {
		return Message{}, fmt.Errorf("update thread on reschedule: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Message{}, fmt.Errorf("commit reschedule: %w", err)
	}
	m.ScheduledAt = sendAt
	m.NextAttemptAt = sendAt
	m.CreatedAt = fromUnix(now.Unix())
	m.ErrorText = ""
	return m, nil
}

// MarkScheduledSent moves a sent scheduled message's timestamp to its actual
// send time and bumps its thread so it sorts as newly sent.
func (s *Store) MarkScheduledSent(messageID, threadID int64, sentAt time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin mark scheduled sent: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(
		`UPDATE messages SET created_at = ? WHERE id = ? AND status = 'sent' AND scheduled_at > 0`,
		sentAt.Unix(), messageID,
	); err != nil {
		return fmt.Errorf("update scheduled message timestamp: %w", err)
	}
	if _, err := tx.Exec(
		`UPDATE threads SET last_message_at = CASE WHEN ? > last_message_at THEN ? ELSE last_message_at END WHERE id = ?`,
		sentAt.Unix(), sentAt.Unix(), threadID,
	); err != nil {
		return fmt.Errorf("bump thread after scheduled send: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit mark scheduled sent: %w", err)
	}
	return nil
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
	dayEnd := dayStart.Add(24 * time.Hour)
	minuteStart := utc.Add(-time.Minute)
	var u SendUsage
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE user_id = ? AND `+activeOutbound+` AND `+outboundSendTime+` >= ? AND `+outboundSendTime+` <= ?`,
		userID, minuteStart.Unix(), utc.Unix()).Scan(&u.UserMinute); err != nil {
		return SendUsage{}, fmt.Errorf("count minute sends: %w", err)
	}
	day, err := countSendUnits(s.db, `SELECT to_addrs, cc_addrs, bcc_addrs FROM messages WHERE user_id = ? AND `+activeOutbound+` AND `+outboundSendTime+` >= ? AND `+outboundSendTime+` < ?`,
		userID, dayStart.Unix(), dayEnd.Unix())
	if err != nil {
		return SendUsage{}, fmt.Errorf("count daily sends: %w", err)
	}
	u.UserDay = day
	global, err := countSendUnits(s.db, `SELECT to_addrs, cc_addrs, bcc_addrs FROM messages WHERE `+activeOutbound+` AND `+outboundSendTime+` >= ? AND `+outboundSendTime+` < ?`,
		dayStart.Unix(), dayEnd.Unix())
	if err != nil {
		return SendUsage{}, fmt.Errorf("count global sends: %w", err)
	}
	u.GlobalDay = global
	return u, nil
}
