package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sectersion/shmail/internal/mail"
)

const maxAccountEventDetailRunes = 300

// AccountEvent is one entry in a user's security/account activity log.
type AccountEvent struct {
	ID        int64
	UserID    int64
	Kind      string
	Detail    string
	Actor     string
	CreatedAt time.Time
}

type eventExec interface {
	Exec(string, ...any) (sql.Result, error)
}

func insertAccountEvent(exec eventExec, userID int64, kind, detail, actor string, now time.Time) error {
	kind = mail.SanitizeHeader(kind)
	detail = mail.SanitizeHeader(detail)
	actor = mail.SanitizeHeader(actor)
	if kind == "" {
		return errors.New("store: account event kind is empty")
	}
	if r := []rune(detail); len(r) > maxAccountEventDetailRunes {
		detail = strings.TrimSpace(string(r[:maxAccountEventDetailRunes]))
	}
	if _, err := exec.Exec(
		`INSERT INTO account_events (user_id, kind, detail, actor, created_at) VALUES (?, ?, ?, ?, ?)`,
		userID, kind, detail, actor, now.Unix(),
	); err != nil {
		return fmt.Errorf("insert account event: %w", err)
	}
	return nil
}

// AddAccountEvent records one account activity entry.
func (s *Store) AddAccountEvent(userID int64, kind, detail, actor string, now time.Time) error {
	return insertAccountEvent(s.db, userID, kind, detail, actor, now)
}

// GlobalAccountEvent is one account event with its account username, for the
// owner's read-only audit console.
type GlobalAccountEvent struct {
	Username  string
	Kind      string
	Detail    string
	Actor     string
	CreatedAt time.Time
}

// ListRecentAccountEvents returns recent account events across every account,
// newest first, up to limit rows (default 50, capped at 200).
func (s *Store) ListRecentAccountEvents(limit int) ([]GlobalAccountEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(
		`SELECT u.username, e.kind, e.detail, e.actor, e.created_at
		 FROM account_events e JOIN users u ON u.id = e.user_id
		 ORDER BY e.created_at DESC, e.id DESC
		 LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list recent account events: %w", err)
	}
	defer rows.Close()

	var out []GlobalAccountEvent
	for rows.Next() {
		var (
			e       GlobalAccountEvent
			created int64
		)
		if err := rows.Scan(&e.Username, &e.Kind, &e.Detail, &e.Actor, &created); err != nil {
			return nil, fmt.Errorf("scan recent account event: %w", err)
		}
		e.CreatedAt = fromUnix(created)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recent account events: %w", err)
	}
	return out, nil
}

// ListAccountEvents returns a user's activity newest first, up to limit rows
// (default 50, capped at 200).
func (s *Store) ListAccountEvents(userID int64, limit int) ([]AccountEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(
		`SELECT id, user_id, kind, detail, actor, created_at
		 FROM account_events
		 WHERE user_id = ?
		 ORDER BY created_at DESC, id DESC
		 LIMIT ?`,
		userID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list account events: %w", err)
	}
	defer rows.Close()

	var out []AccountEvent
	for rows.Next() {
		var (
			e       AccountEvent
			created int64
		)
		if err := rows.Scan(&e.ID, &e.UserID, &e.Kind, &e.Detail, &e.Actor, &created); err != nil {
			return nil, fmt.Errorf("scan account event: %w", err)
		}
		e.CreatedAt = fromUnix(created)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate account events: %w", err)
	}
	return out, nil
}
