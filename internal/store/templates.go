package store

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ComposeTemplate is a reusable message body stored for one account.
type ComposeTemplate struct {
	ID        int64
	UserID    int64
	Name      string
	Body      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SaveComposeTemplate inserts or replaces a named template for userID.
func (s *Store) SaveComposeTemplate(userID int64, name, body string, now time.Time) error {
	name = strings.TrimSpace(name)
	body = strings.TrimSpace(body)
	if name == "" {
		return errors.New("template name is required")
	}
	if len(name) > 40 {
		return errors.New("template name is too long (max 40 characters)")
	}
	if body == "" {
		return errors.New("template body is required")
	}
	if len(body) > 8000 {
		return errors.New("template body is too long (max 8000 characters)")
	}
	ts := now.Unix()
	if _, err := s.db.Exec(
		`INSERT INTO compose_templates (user_id, name, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(user_id, name) DO UPDATE SET body = excluded.body, updated_at = excluded.updated_at`,
		userID, name, body, ts, ts,
	); err != nil {
		if isForeignKeyErr(err) {
			return ErrNotFound
		}
		return fmt.Errorf("save compose template: %w", err)
	}
	return nil
}

// ListComposeTemplates returns a user's templates ordered by name.
func (s *Store) ListComposeTemplates(userID int64) ([]ComposeTemplate, error) {
	rows, err := s.db.Query(
		`SELECT id, user_id, name, body, created_at, updated_at FROM compose_templates
		 WHERE user_id = ? ORDER BY name COLLATE NOCASE, id`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list compose templates: %w", err)
	}
	defer rows.Close()
	var out []ComposeTemplate
	for rows.Next() {
		var (
			t                  ComposeTemplate
			created, updatedAt int64
		)
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &t.Body, &created, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan compose template: %w", err)
		}
		t.CreatedAt = fromUnix(created)
		t.UpdatedAt = fromUnix(updatedAt)
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate compose templates: %w", err)
	}
	return out, nil
}

// DeleteComposeTemplate removes a named template owned by userID.
func (s *Store) DeleteComposeTemplate(userID int64, name string) error {
	res, err := s.db.Exec(`DELETE FROM compose_templates WHERE user_id = ? AND name = ?`, userID, strings.TrimSpace(name))
	if err != nil {
		return fmt.Errorf("delete compose template: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete compose template: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
