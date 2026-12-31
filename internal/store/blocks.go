package store

import (
	"fmt"
	"strings"
	"time"

	"github.com/sectersion/shmail/internal/mail"
)

func normalizeBlockedAddr(addr string) (string, error) {
	return normalizeAllowedAddr(addr)
}

// BlockSender adds addr to a user's blocked-sender list. Blocking an already
// blocked address is a no-op.
func (s *Store) BlockSender(userID int64, addr string, now time.Time) error {
	addr, err := normalizeBlockedAddr(addr)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(
		`INSERT INTO blocked_senders (user_id, addr, created_at) VALUES (?, ?, ?)
		 ON CONFLICT(user_id, addr) DO NOTHING`,
		userID, addr, now.Unix(),
	); err != nil {
		if isForeignKeyErr(err) {
			return ErrNotFound
		}
		return fmt.Errorf("block sender: %w", err)
	}
	return nil
}

// UnblockSender removes an address or "@domain" from a user's blocked-sender
// list. It returns ErrNotFound when addr was not blocked.
func (s *Store) UnblockSender(userID int64, addr string) error {
	addr, err := normalizeBlockedAddr(addr)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`DELETE FROM blocked_senders WHERE user_id = ? AND addr = ?`, userID, addr)
	if err != nil {
		return fmt.Errorf("unblock sender: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("unblock sender: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// IsSenderBlocked reports whether addr or its domain is on the user's
// blocked-sender list.
func (s *Store) IsSenderBlocked(userID int64, addr string) (bool, error) {
	addr = mail.NormalizeAddress(addr)
	if strings.TrimSpace(addr) == "" {
		return false, nil
	}
	keys := []string{addr}
	if at := strings.LastIndex(addr, "@"); at >= 0 && at+1 < len(addr) {
		keys = append(keys, "@"+addr[at+1:])
	}
	var n int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM blocked_senders WHERE user_id = ? AND addr IN (?, ?)`,
		userID, keys[0], keys[len(keys)-1],
	).Scan(&n); err != nil {
		return false, fmt.Errorf("check blocked sender: %w", err)
	}
	return n > 0, nil
}

// ListBlockedSenders returns the addresses on the user's blocked-sender list.
func (s *Store) ListBlockedSenders(userID int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT addr FROM blocked_senders WHERE user_id = ? ORDER BY addr`, userID)
	if err != nil {
		return nil, fmt.Errorf("list blocked senders: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var addr string
		if err := rows.Scan(&addr); err != nil {
			return nil, fmt.Errorf("scan blocked sender: %w", err)
		}
		out = append(out, addr)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate blocked senders: %w", err)
	}
	return out, nil
}
