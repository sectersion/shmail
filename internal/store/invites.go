package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sectersion/shmail/internal/mail"
)

// Invite is an owner-minted single-use registration code.
type Invite struct {
	Code      string
	CreatedBy int64
	ExpiresAt time.Time
	UsedBy    *int64
	UsedAt    *time.Time
	CreatedAt time.Time
}

type queryRower interface {
	QueryRow(query string, args ...any) *sql.Row
}

// checkInviteRow validates a code inside a query handle (DB or Tx): it must
// exist, be unused, be unexpired, and have been created by an owner.
func checkInviteRow(q queryRower, code string, now time.Time) (createdBy int64, err error) {
	var (
		expires int64
		usedBy  sql.NullInt64
		usedAt  sql.NullInt64
		isOwner int
	)
	err = q.QueryRow(
		`SELECT i.created_by, i.expires_at, i.used_by, i.used_at, u.is_owner
		 FROM invites i JOIN users u ON u.id = i.created_by
		 WHERE i.code = ?`,
		code,
	).Scan(&createdBy, &expires, &usedBy, &usedAt, &isOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrInviteNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("lookup invite: %w", err)
	}
	switch {
	case usedBy.Valid || usedAt.Valid:
		return 0, ErrInviteUsed
	case now.Unix() >= expires:
		return 0, ErrInviteExpired
	case isOwner == 0:
		return 0, ErrInviteNotOwner
	}
	return createdBy, nil
}

// CreateInvite stores a new invite code that expires after ttl.
func (s *Store) CreateInvite(code string, createdBy int64, now time.Time, ttl time.Duration) (Invite, error) {
	expires := now.Add(ttl)
	if _, err := s.db.Exec(
		`INSERT INTO invites (code, created_by, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		code, createdBy, expires.Unix(), now.Unix(),
	); err != nil {
		if isUniqueErr(err) {
			return Invite{}, ErrInviteExists
		}
		return Invite{}, fmt.Errorf("create invite: %w", err)
	}
	return Invite{Code: code, CreatedBy: createdBy, ExpiresAt: fromUnix(expires.Unix()), CreatedAt: fromUnix(now.Unix())}, nil
}

// CheckInvite reports whether code can be redeemed at time now. It returns
// ErrInviteNotFound, ErrInviteUsed, ErrInviteExpired, or ErrInviteNotOwner.
func (s *Store) CheckInvite(code string, now time.Time) error {
	_, err := checkInviteRow(s.db, code, now)
	return err
}

// RegisterWithInvite atomically creates a regular account: it consumes the
// invite, inserts the user, and enrolls their public key. If any step fails
// the invite is left untouched.
func (s *Store) RegisterWithInvite(code, username string, k KeyInput, now time.Time) (User, error) {
	username = mail.NormalizeUsername(username)
	if err := mail.ValidateUsername(username); err != nil {
		return User{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return User{}, fmt.Errorf("begin register: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := checkInviteRow(tx, code, now); err != nil {
		return User{}, err
	}

	res, err := tx.Exec(`INSERT INTO users (username, is_owner, created_at) VALUES (?, 0, ?)`, username, now.Unix())
	if err != nil {
		if isUniqueErr(err) {
			return User{}, ErrUsernameTaken
		}
		return User{}, fmt.Errorf("create user %q: %w", username, err)
	}
	userID, err := res.LastInsertId()
	if err != nil {
		return User{}, fmt.Errorf("create user %q: %w", username, err)
	}
	if err := insertKey(tx, userID, k, now); err != nil {
		return User{}, err
	}
	if err := insertAccountEvent(tx, userID, "account_created", "account created", username, now); err != nil {
		return User{}, err
	}

	upd, err := tx.Exec(`UPDATE invites SET used_by = ?, used_at = ? WHERE code = ? AND used_by IS NULL`, userID, now.Unix(), code)
	if err != nil {
		return User{}, fmt.Errorf("consume invite: %w", err)
	}
	if n, err := upd.RowsAffected(); err != nil {
		return User{}, fmt.Errorf("consume invite: %w", err)
	} else if n != 1 {
		return User{}, ErrInviteUsed
	}

	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("commit register: %w", err)
	}
	return User{ID: userID, Username: username, IsOwner: false, CreatedAt: fromUnix(now.Unix())}, nil
}

// RegisterOwner creates the first account on an empty database: the owner
// bootstrap. It fails with ErrOwnerExists if any account already exists and
// with ErrOwnerName if username is not the configured owner username.
func (s *Store) RegisterOwner(ownerUsername, username string, k KeyInput, now time.Time) (User, error) {
	ownerUsername = mail.NormalizeUsername(ownerUsername)
	username = mail.NormalizeUsername(username)
	tx, err := s.db.Begin()
	if err != nil {
		return User{}, fmt.Errorf("begin owner register: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return User{}, fmt.Errorf("count users: %w", err)
	}
	if count > 0 {
		return User{}, ErrOwnerExists
	}
	if username != ownerUsername {
		return User{}, ErrOwnerName
	}
	if err := mail.ValidateUsername(username); err != nil {
		return User{}, err
	}

	res, err := tx.Exec(`INSERT INTO users (username, is_owner, created_at) VALUES (?, 1, ?)`, username, now.Unix())
	if err != nil {
		if isUniqueErr(err) {
			return User{}, ErrUsernameTaken
		}
		return User{}, fmt.Errorf("create owner %q: %w", username, err)
	}
	userID, err := res.LastInsertId()
	if err != nil {
		return User{}, fmt.Errorf("create owner %q: %w", username, err)
	}
	if err := insertKey(tx, userID, k, now); err != nil {
		return User{}, err
	}
	if err := insertAccountEvent(tx, userID, "account_created", "owner account created", username, now); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("commit owner register: %w", err)
	}
	return User{ID: userID, Username: username, IsOwner: true, CreatedAt: fromUnix(now.Unix())}, nil
}

// SeedDemoInvite is a dev helper for SHMAIL_SEED_DEMO: it (re)creates a known
// invite code owned by the given owner so local registration can be tried
// without the owner TUI. It returns false when that owner does not exist yet.
func (s *Store) SeedDemoInvite(ownerUsername, code string, now time.Time, ttl time.Duration) (bool, error) {
	var ownerID int64
	err := s.db.QueryRow(`SELECT id FROM users WHERE username = ? AND is_owner = 1`, ownerUsername).Scan(&ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("find owner: %w", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO invites (code, created_by, expires_at, created_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(code) DO UPDATE SET
		   created_by = excluded.created_by,
		   expires_at = excluded.expires_at,
		   used_by = NULL,
		   used_at = NULL,
		   created_at = excluded.created_at`,
		code, ownerID, now.Add(ttl).Unix(), now.Unix(),
	)
	if err != nil {
		return false, fmt.Errorf("seed demo invite: %w", err)
	}
	return true, nil
}
