package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sectersion/shmail/internal/mail"
)

// RecoveryCodeCount returns how many unused recovery codes an account has.
func (s *Store) RecoveryCodeCount(userID int64) (int, error) {
	var n int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM recovery_codes WHERE user_id = ? AND used_at IS NULL`,
		userID,
	).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count recovery codes: %w", err)
	}
	return n, nil
}

// ReplaceRecoveryCodes revokes any unused recovery codes for userID and stores
// the given fresh codes as hashes. Used codes remain as an audit trail.
func (s *Store) ReplaceRecoveryCodes(userID, createdBy int64, codes []string, now time.Time) error {
	seen := make(map[string]struct{}, len(codes))
	hashes := make([]string, 0, len(codes))
	for _, code := range codes {
		if err := mail.ValidateRecoveryCode(code); err != nil {
			return err
		}
		h := mail.HashRecoveryCode(code)
		if _, dup := seen[h]; dup {
			return errors.New("store: duplicate recovery code")
		}
		seen[h] = struct{}{}
		hashes = append(hashes, h)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin replace recovery codes: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM recovery_codes WHERE user_id = ? AND used_at IS NULL`, userID); err != nil {
		return fmt.Errorf("revoke recovery codes: %w", err)
	}
	for _, h := range hashes {
		if _, err := tx.Exec(
			`INSERT INTO recovery_codes (user_id, code_hash, created_by, created_at) VALUES (?, ?, ?, ?)`,
			userID, h, createdBy, now.Unix(),
		); err != nil {
			return fmt.Errorf("insert recovery code: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit recovery codes: %w", err)
	}
	return nil
}

// AddRecoveryCode stores one additional one-time recovery code, used by the
// owner's :recover <username> command.
func (s *Store) AddRecoveryCode(userID, createdBy int64, code string, now time.Time) error {
	if err := mail.ValidateRecoveryCode(code); err != nil {
		return err
	}
	_, err := s.db.Exec(
		`INSERT INTO recovery_codes (user_id, code_hash, created_by, created_at) VALUES (?, ?, ?, ?)`,
		userID, mail.HashRecoveryCode(code), createdBy, now.Unix(),
	)
	if err != nil {
		if isUniqueErr(err) {
			return ErrRecoveryCollide
		}
		return fmt.Errorf("add recovery code: %w", err)
	}
	return nil
}

// RedeemRecoveryCode atomically burns a one-time recovery code and enrolls k
// on the matching account. If anything fails the code stays unused.
func (s *Store) RedeemRecoveryCode(username, code string, k KeyInput, now time.Time) (User, error) {
	username = mail.NormalizeUsername(username)
	tx, err := s.db.Begin()
	if err != nil {
		return User{}, fmt.Errorf("begin recovery: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	u, err := scanUser(tx.QueryRow(`SELECT id, username, is_owner, created_at FROM users WHERE username = ?`, username))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("lookup recovery account: %w", err)
	}

	var (
		codeID int64
		usedAt sql.NullInt64
	)
	err = tx.QueryRow(
		`SELECT id, used_at FROM recovery_codes WHERE user_id = ? AND code_hash = ?`,
		u.ID, mail.HashRecoveryCode(code),
	).Scan(&codeID, &usedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrRecoveryInvalid
	}
	if err != nil {
		return User{}, fmt.Errorf("lookup recovery code: %w", err)
	}
	if usedAt.Valid {
		return User{}, ErrRecoveryUsed
	}

	if err := insertKey(tx, u.ID, k, now); err != nil {
		return User{}, err
	}
	res, err := tx.Exec(
		`UPDATE recovery_codes SET used_at = ?, used_key_fp = ? WHERE id = ? AND used_at IS NULL`,
		now.Unix(), k.Fingerprint, codeID,
	)
	if err != nil {
		return User{}, fmt.Errorf("burn recovery code: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return User{}, fmt.Errorf("burn recovery code: %w", err)
	} else if n != 1 {
		return User{}, ErrRecoveryUsed
	}
	detail := "redeemed a recovery code"
	if k.KeyType != "" || k.Fingerprint != "" {
		detail += " and enrolled " + strings.TrimSpace(k.KeyType+" "+k.Fingerprint)
	}
	if err := insertAccountEvent(tx, u.ID, "recovery_used", detail, u.Username, now); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("commit recovery: %w", err)
	}
	return u, nil
}
