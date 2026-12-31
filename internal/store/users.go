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

// UsernameTaken reports whether the username is already registered.
func (s *Store) UsernameTaken(username string) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE username = ?`, username).Scan(&n); err != nil {
		return false, fmt.Errorf("check username %q: %w", username, err)
	}
	return n > 0, nil
}
