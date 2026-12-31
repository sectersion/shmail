package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SSHKey is a stored public key row. No private key material is ever stored.
type SSHKey struct {
	ID          int64
	UserID      int64
	Fingerprint string
	PublicKey   string
	KeyType     string
	Comment     string
	CreatedAt   time.Time
}

func insertKey(exec interface {
	Exec(string, ...any) (sql.Result, error)
}, userID int64, k KeyInput, now time.Time) error {
	_, err := exec.Exec(
		`INSERT INTO ssh_keys (user_id, fingerprint, public_key, key_type, comment, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		userID, k.Fingerprint, k.PublicKey, k.KeyType, k.Comment, now.Unix(),
	)
	if err != nil {
		if isUniqueErr(err) {
			return ErrKeyExists
		}
		return fmt.Errorf("insert ssh key: %w", err)
	}
	return nil
}

// AddKey enrolls a public key for an existing user.
func (s *Store) AddKey(userID int64, k KeyInput, now time.Time) error {
	return insertKey(s.db, userID, k, now)
}

// KeyBelongsTo reports whether fingerprint is enrolled on username's account.
func (s *Store) KeyBelongsTo(username, fingerprint string) (bool, error) {
	var n int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM ssh_keys k JOIN users u ON u.id = k.user_id WHERE u.username = ? AND k.fingerprint = ?`,
		username, fingerprint,
	).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("check key ownership: %w", err)
	}
	return n > 0, nil
}

// ListKeys returns the keys enrolled on a user's account, oldest first.
func (s *Store) ListKeys(userID int64) ([]SSHKey, error) {
	rows, err := s.db.Query(
		`SELECT id, user_id, fingerprint, public_key, key_type, comment, created_at FROM ssh_keys WHERE user_id = ? ORDER BY created_at, id`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list ssh keys: %w", err)
	}
	defer rows.Close()

	var out []SSHKey
	for rows.Next() {
		var (
			k       SSHKey
			created int64
		)
		if err := rows.Scan(&k.ID, &k.UserID, &k.Fingerprint, &k.PublicKey, &k.KeyType, &k.Comment, &created); err != nil {
			return nil, fmt.Errorf("scan ssh key: %w", err)
		}
		k.CreatedAt = fromUnix(created)
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ssh keys: %w", err)
	}
	return out, nil
}

// KeyOwner returns the username that owns fingerprint, or ErrNotFound.
func (s *Store) KeyOwner(fingerprint string) (string, error) {
	var username string
	err := s.db.QueryRow(
		`SELECT u.username FROM ssh_keys k JOIN users u ON u.id = k.user_id WHERE k.fingerprint = ?`,
		fingerprint,
	).Scan(&username)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("lookup key owner: %w", err)
	}
	return username, nil
}
