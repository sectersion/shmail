package store

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// MaxSearchHistory is how many recent search queries are kept per account.
const MaxSearchHistory = 20

// SavedSearch is a named search query stored for one account.
type SavedSearch struct {
	ID        int64
	UserID    int64
	Name      string
	Query     string
	CreatedAt time.Time
}

// RecordSearch remembers a query for userID, refreshing its timestamp when it
// was already seen and pruning entries beyond MaxSearchHistory.
func (s *Store) RecordSearch(userID int64, query string, at time.Time) error {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}
	if len(query) > 300 {
		query = query[:300]
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("record search: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(
		`INSERT INTO search_history (user_id, query, searched_at) VALUES (?, ?, ?)
		 ON CONFLICT(user_id, query) DO UPDATE SET searched_at = excluded.searched_at`,
		userID, query, at.Unix(),
	); err != nil {
		if isForeignKeyErr(err) {
			return ErrNotFound
		}
		return fmt.Errorf("record search: %w", err)
	}
	if _, err := tx.Exec(
		`DELETE FROM search_history WHERE user_id = ? AND id NOT IN (
			SELECT id FROM search_history WHERE user_id = ? ORDER BY searched_at DESC, id DESC LIMIT ?
		)`,
		userID, userID, MaxSearchHistory,
	); err != nil {
		return fmt.Errorf("prune search history: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("record search: %w", err)
	}
	return nil
}

// SearchHistory returns recent queries newest first.
func (s *Store) SearchHistory(userID int64, limit int) ([]string, error) {
	if limit <= 0 {
		limit = MaxSearchHistory
	}
	rows, err := s.db.Query(
		`SELECT query FROM search_history WHERE user_id = ? ORDER BY searched_at DESC, id DESC LIMIT ?`,
		userID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list search history: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var q string
		if err := rows.Scan(&q); err != nil {
			return nil, fmt.Errorf("scan search history: %w", err)
		}
		out = append(out, q)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate search history: %w", err)
	}
	return out, nil
}

// SaveSearch stores or replaces a named query for userID.
func (s *Store) SaveSearch(userID int64, name, query string, at time.Time) error {
	name = strings.TrimSpace(name)
	query = strings.TrimSpace(query)
	if name == "" || query == "" {
		return errors.New("search name and query are required")
	}
	if len(name) > 40 {
		return errors.New("search name is too long (max 40 characters)")
	}
	if len(query) > 300 {
		return errors.New("search query is too long (max 300 characters)")
	}
	if _, err := s.db.Exec(
		`INSERT INTO saved_searches (user_id, name, query, created_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(user_id, name) DO UPDATE SET query = excluded.query, created_at = excluded.created_at`,
		userID, name, query, at.Unix(),
	); err != nil {
		if isForeignKeyErr(err) {
			return ErrNotFound
		}
		return fmt.Errorf("save search: %w", err)
	}
	return nil
}

// ListSavedSearches returns a user's named queries ordered by name.
func (s *Store) ListSavedSearches(userID int64) ([]SavedSearch, error) {
	rows, err := s.db.Query(
		`SELECT id, user_id, name, query, created_at FROM saved_searches
		 WHERE user_id = ? ORDER BY name COLLATE NOCASE, id`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list saved searches: %w", err)
	}
	defer rows.Close()
	var out []SavedSearch
	for rows.Next() {
		var (
			ss      SavedSearch
			created int64
		)
		if err := rows.Scan(&ss.ID, &ss.UserID, &ss.Name, &ss.Query, &created); err != nil {
			return nil, fmt.Errorf("scan saved search: %w", err)
		}
		ss.CreatedAt = fromUnix(created)
		out = append(out, ss)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate saved searches: %w", err)
	}
	return out, nil
}

// DeleteSavedSearch removes a named query owned by userID.
func (s *Store) DeleteSavedSearch(userID int64, name string) error {
	res, err := s.db.Exec(`DELETE FROM saved_searches WHERE user_id = ? AND name = ?`, userID, strings.TrimSpace(name))
	if err != nil {
		return fmt.Errorf("delete saved search: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete saved search: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
