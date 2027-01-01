package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// User is an account row.
type User struct {
	ID        int64
	Username  string
	IsOwner   bool
	CreatedAt time.Time
}

// KeyInput is the public-key material stored for an account. Never a private
// key: only the fingerprint, authorized-key line, type, and comment.
type KeyInput struct {
	Fingerprint string
	PublicKey   string
	KeyType     string
	Comment     string
}

func fromUnix(sec int64) time.Time {
	return time.Unix(sec, 0).UTC()
}

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var (
		u       User
		isOwner int
		created int64
	)
	if err := row.Scan(&u.ID, &u.Username, &isOwner, &created); err != nil {
		return User{}, err
	}
	u.IsOwner = isOwner != 0
	u.CreatedAt = fromUnix(created)
	return u, nil
}

// CountUsers returns how many accounts exist.
func (s *Store) CountUsers() (int, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count users: %w", err)
	}
	return n, nil
}

// CreateUser inserts a user row. It returns ErrUsernameTaken when the
// username already exists.
func (s *Store) CreateUser(username string, isOwner bool, now time.Time) (User, error) {
	o := 0
	if isOwner {
		o = 1
	}
	res, err := s.db.Exec(`INSERT INTO users (username, is_owner, created_at) VALUES (?, ?, ?)`, username, o, now.Unix())
	if err != nil {
		if isUniqueErr(err) {
			return User{}, ErrUsernameTaken
		}
		return User{}, fmt.Errorf("create user %q: %w", username, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, fmt.Errorf("create user %q: %w", username, err)
	}
	return User{ID: id, Username: username, IsOwner: isOwner, CreatedAt: fromUnix(now.Unix())}, nil
}

// UserByUsername looks up an account. It returns ErrNotFound if missing.
func (s *Store) UserByUsername(username string) (User, error) {
	u, err := scanUser(s.db.QueryRow(`SELECT id, username, is_owner, created_at FROM users WHERE username = ?`, username))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("lookup user %q: %w", username, err)
	}
	return u, nil
}

// UserByKeyFingerprint looks up the account that owns an enrolled public key.
// It returns ErrNotFound when no account has that fingerprint.
func (s *Store) UserByKeyFingerprint(fingerprint string) (User, error) {
	fingerprint = strings.TrimSpace(fingerprint)
	if fingerprint == "" {
		return User{}, ErrNotFound
	}
	u, err := scanUser(s.db.QueryRow(
		`SELECT u.id, u.username, u.is_owner, u.created_at FROM users u
		 JOIN ssh_keys k ON k.user_id = u.id WHERE k.fingerprint = ? ORDER BY k.id LIMIT 1`, fingerprint))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("lookup user by key: %w", err)
	}
	return u, nil
}

// UsernameTaken reports whether the username is already registered.
func (s *Store) UsernameTaken(username string) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE username = ?`, username).Scan(&n); err != nil {
		return false, fmt.Errorf("check username %q: %w", username, err)
	}
	return n > 0, nil
}

// UserSummary is an account row plus its key and unused recovery-code counts,
// for the owner's :users list.
type UserSummary struct {
	Username      string
	IsOwner       bool
	CreatedAt     time.Time
	KeyCount      int
	RecoveryCount int
}

// ListUsers returns every account oldest first with key and recovery counts.
func (s *Store) ListUsers() ([]UserSummary, error) {
	rows, err := s.db.Query(
		`SELECT u.username, u.is_owner, u.created_at,
		        (SELECT COUNT(*) FROM ssh_keys k WHERE k.user_id = u.id),
		        (SELECT COUNT(*) FROM recovery_codes r WHERE r.user_id = u.id AND r.used_at IS NULL)
		 FROM users u ORDER BY u.created_at, u.id`,
	)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var out []UserSummary
	for rows.Next() {
		var (
			u       UserSummary
			isOwner int
			created int64
		)
		if err := rows.Scan(&u.Username, &isOwner, &created, &u.KeyCount, &u.RecoveryCount); err != nil {
			return nil, fmt.Errorf("scan user summary: %w", err)
		}
		u.IsOwner = isOwner != 0
		u.CreatedAt = fromUnix(created)
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate users: %w", err)
	}
	return out, nil
}
