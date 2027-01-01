package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// PublicUser is one account listed in the public finger@/whois@ directory.
// Channels contains only public #channels, never DMs.
type PublicUser struct {
	Username string   `json:"username"`
	Channels []string `json:"channels"`
}

// ListPublicDirectory returns accounts that have not opted out of the public
// directory, with the public channels they belong to.
func (s *Store) ListPublicDirectory() ([]PublicUser, error) {
	rows, err := s.db.Query(
		`SELECT u.username, COALESCE(c.name, '')
		 FROM users u
		 LEFT JOIN chat_members m ON m.user_id = u.id
		 LEFT JOIN chat_channels c ON c.id = m.channel_id AND c.kind = 'channel' AND c.invite_only = 0 AND c.channel_key = ''
		 WHERE u.directory_visible = 1
		 ORDER BY u.username, c.name`,
	)
	if err != nil {
		return nil, fmt.Errorf("list public directory: %w", err)
	}
	defer rows.Close()
	var (
		out  []PublicUser
		last string
	)
	for rows.Next() {
		var username, channel string
		if err := rows.Scan(&username, &channel); err != nil {
			return nil, fmt.Errorf("scan public directory: %w", err)
		}
		if len(out) == 0 || username != last {
			out = append(out, PublicUser{Username: username, Channels: []string{}})
			last = username
		}
		if channel != "" {
			out[len(out)-1].Channels = append(out[len(out)-1].Channels, channel)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate public directory: %w", err)
	}
	return out, nil
}

// PublicUserByName returns one visible directory account. Hidden or missing
// accounts return ErrNotFound so callers cannot distinguish them.
func (s *Store) PublicUserByName(username string) (PublicUser, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" {
		return PublicUser{}, ErrNotFound
	}
	var user PublicUser
	err := s.db.QueryRow(`SELECT username FROM users WHERE username = ? AND directory_visible = 1`, username).Scan(&user.Username)
	if errors.Is(err, sql.ErrNoRows) {
		return PublicUser{}, ErrNotFound
	}
	if err != nil {
		return PublicUser{}, fmt.Errorf("lookup public user: %w", err)
	}
	user.Channels = []string{}
	rows, err := s.db.Query(
		`SELECT c.name FROM chat_channels c
		 JOIN chat_members m ON m.channel_id = c.id
		 JOIN users u ON u.id = m.user_id
		 WHERE u.username = ? AND c.kind = 'channel' AND c.invite_only = 0 AND c.channel_key = '' ORDER BY c.name`,
		username,
	)
	if err != nil {
		return PublicUser{}, fmt.Errorf("lookup public user channels: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return PublicUser{}, fmt.Errorf("scan public user channel: %w", err)
		}
		user.Channels = append(user.Channels, name)
	}
	if err := rows.Err(); err != nil {
		return PublicUser{}, fmt.Errorf("iterate public user channels: %w", err)
	}
	return user, nil
}

// IsDirectoryVisible reports whether username is visible in the public
// directory. Missing accounts report false without an error.
func (s *Store) IsDirectoryVisible(username string) (bool, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" {
		return false, nil
	}
	var visible int
	err := s.db.QueryRow(`SELECT directory_visible FROM users WHERE username = ?`, username).Scan(&visible)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check directory visibility: %w", err)
	}
	return visible != 0, nil
}
