package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// UserSettings is optional profile data shown on outbound mail.
type UserSettings struct {
	DisplayName string
	Signature   string
}

// GetUserSettings returns the user's display name and signature.
func (s *Store) GetUserSettings(userID int64) (UserSettings, error) {
	var out UserSettings
	err := s.db.QueryRow(`SELECT display_name, signature FROM users WHERE id = ?`, userID).Scan(&out.DisplayName, &out.Signature)
	if errors.Is(err, sql.ErrNoRows) {
		return UserSettings{}, ErrNotFound
	}
	if err != nil {
		return UserSettings{}, fmt.Errorf("get user settings: %w", err)
	}
	return out, nil
}

// UpdateUserSettings stores the user's display name and signature.
func (s *Store) UpdateUserSettings(userID int64, settings UserSettings) error {
	res, err := s.db.Exec(
		`UPDATE users SET display_name = ?, signature = ? WHERE id = ?`,
		settings.DisplayName, settings.Signature, userID,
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
