package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// UserSettings is optional profile data shown on outbound mail and used for
// timestamp display.
type UserSettings struct {
	DisplayName      string
	Signature        string
	Timezone         string
	Theme            string
	NotificationsOff bool
	DirectoryHidden  bool
}

// GetUserSettings returns the user's display name, signature, timezone, and
// theme preference.
func (s *Store) GetUserSettings(userID int64) (UserSettings, error) {
	var (
		out     UserSettings
		notify  int
		visible int
	)
	err := s.db.QueryRow(`SELECT display_name, signature, timezone, theme, notifications, directory_visible FROM users WHERE id = ?`, userID).Scan(&out.DisplayName, &out.Signature, &out.Timezone, &out.Theme, &notify, &visible)
	out.NotificationsOff = notify == 0
	out.DirectoryHidden = visible == 0
	if errors.Is(err, sql.ErrNoRows) {
		return UserSettings{}, ErrNotFound
	}
	if err != nil {
		return UserSettings{}, fmt.Errorf("get user settings: %w", err)
	}
	return out, nil
}

// UpdateUserSettings stores the user's display name, signature, timezone, and
// theme preference.
func (s *Store) UpdateUserSettings(userID int64, settings UserSettings) error {
	notify := 1
	if settings.NotificationsOff {
		notify = 0
	}
	visible := 1
	if settings.DirectoryHidden {
		visible = 0
	}
	res, err := s.db.Exec(
		`UPDATE users SET display_name = ?, signature = ?, timezone = ?, theme = ?, notifications = ?, directory_visible = ? WHERE id = ?`,
		settings.DisplayName, settings.Signature, settings.Timezone, settings.Theme, notify, visible, userID,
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
