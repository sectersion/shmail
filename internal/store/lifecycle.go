package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// DeleteUser permanently removes a non-owner account and its data: SSH keys,
// threads and messages, drafts, rules, recovery codes, and activity events.
// Invites used by the account remain consumed, and any invites the account
// somehow created are revoked. The owner account cannot be deleted.
func (s *Store) DeleteUser(userID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin delete user: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var isOwner int
	err = tx.QueryRow(`SELECT is_owner FROM users WHERE id = ?`, userID).Scan(&isOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lookup account for delete: %w", err)
	}
	if isOwner != 0 {
		return ErrOwnerDelete
	}

	if _, err := tx.Exec(`UPDATE invites SET used_by = NULL WHERE used_by = ?`, userID); err != nil {
		return fmt.Errorf("release used invites: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM invites WHERE created_by = ?`, userID); err != nil {
		return fmt.Errorf("delete account invites: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM recovery_codes WHERE user_id = ? OR created_by = ?`, userID, userID); err != nil {
		return fmt.Errorf("delete account recovery codes: %w", err)
	}
	res, err := tx.Exec(`DELETE FROM users WHERE id = ?`, userID)
	if err != nil {
		return fmt.Errorf("delete account: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("delete account: %w", err)
	} else if n != 1 {
		return ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete account: %w", err)
	}
	return nil
}
