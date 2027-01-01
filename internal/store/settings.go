package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// UserSettings is optional profile data shown on outbound mail and used for
// timestamp display.
type UserSettings struct {
	DisplayName string
	Signature   string
	Timezone    string
}

// GetUserSettings returns the user's display name, signature, and timezone.
func (s *Store) GetUserSettings(userID int64) (UserSettings, error) {
	var out UserSettings
	err := s.db.QueryRow(`SELECT display_name, signature, timezone FROM users WHERE id = ?`, userID).Scan(&out.DisplayName, &out.Signature, &out.Timezone)
	if errors.Is(err, sql.ErrNoRows) {
		return UserSettings{}, ErrNotFound
	}
	if err != nil {
		return UserSettings{}, fmt.Errorf("get user settings: %w", err)
	}
	return out, nil
}

// UpdateUserSettings stores the user's display name, signature, and timezone.
func (s *Store) UpdateUserSettings(userID int64, settings UserSettings) error {
	res, err := s.db.Exec(
		`UPDATE users SET display_name = ?, signature = ?, timezone = ? WHERE id = ?`,
		settings.DisplayName, settings.Signature, settings.Timezone, userID,
	)
	if err != nil {
		return fmt.Errorf("update user settings: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("update user settings: %w", err)
	} else if n != 1 {
		return ErrNotFound
	}
	return nil
}
