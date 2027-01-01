package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Draft is a saved compose draft. Address fields are kept as the raw text the
// user typed so incomplete recipients survive until they come back to it.
type Draft struct {
	ID        int64
	UserID    int64
	ThreadID  int64
	Mode      string
	To        string
	CC        string
	BCC       string
	Subject   string
	Body      string
	UpdatedAt time.Time
}

const draftColumns = `id, user_id, thread_id, mode, to_text, cc_text, bcc_text, subject, body_text, updated_at`

func scanDraft(row interface{ Scan(...any) error }) (Draft, error) {
	var (
		d       Draft
		updated int64
	)
	if err := row.Scan(&d.ID, &d.UserID, &d.ThreadID, &d.Mode, &d.To, &d.CC, &d.BCC,
		&d.Subject, &d.Body, &updated); err != nil {
		return Draft{}, err
	}
	d.UpdatedAt = fromUnix(updated)
	return d, nil
}

// SaveDraft inserts a new draft (ID 0) or updates an existing one owned by
// d.UserID. The returned Draft carries the stored id and timestamp.
func (s *Store) SaveDraft(d Draft, now time.Time) (Draft, error) {
	if d.Mode == "" {
		d.Mode = "new"
	}
	updated := now.Unix()
	if d.ID == 0 {
		res, err := s.db.Exec(
			`INSERT INTO drafts (user_id, thread_id, mode, to_text, cc_text, bcc_text, subject, body_text, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			d.UserID, d.ThreadID, d.Mode, d.To, d.CC, d.BCC, d.Subject, d.Body, updated,
		)
		if err != nil {
			if isForeignKeyErr(err) {
				return Draft{}, ErrNotFound
			}
			return Draft{}, fmt.Errorf("insert draft: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return Draft{}, fmt.Errorf("insert draft: %w", err)
		}
		d.ID = id
		d.UpdatedAt = fromUnix(updated)
		return d, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Draft{}, fmt.Errorf("update draft: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	existing, err := scanDraft(tx.QueryRow(
		`SELECT `+draftColumns+` FROM drafts WHERE id = ? AND user_id = ?`, d.ID, d.UserID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return Draft{}, ErrNotFound
	}
	if err != nil {
		return Draft{}, fmt.Errorf("load draft before update: %w", err)
	}
	if existing.ThreadID != d.ThreadID || existing.Mode != d.Mode || existing.To != d.To || existing.CC != d.CC ||
		existing.BCC != d.BCC || existing.Subject != d.Subject || existing.Body != d.Body {
		if err := snapshotDraft(tx, existing); err != nil {
			return Draft{}, err
		}
	}
	res, err := tx.Exec(
		`UPDATE drafts SET thread_id = ?, mode = ?, to_text = ?, cc_text = ?, bcc_text = ?,
		   subject = ?, body_text = ?, updated_at = ? WHERE id = ? AND user_id = ?`,
		d.ThreadID, d.Mode, d.To, d.CC, d.BCC, d.Subject, d.Body, updated, d.ID, d.UserID,
	)
	if err != nil {
		return Draft{}, fmt.Errorf("update draft: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Draft{}, fmt.Errorf("update draft: %w", err)
	}
	if n == 0 {
		return Draft{}, ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return Draft{}, fmt.Errorf("update draft: %w", err)
	}
	d.UpdatedAt = fromUnix(updated)
	return d, nil
}

// ListDrafts returns a user's drafts, newest first.
func (s *Store) ListDrafts(userID int64) ([]Draft, error) {
	rows, err := s.db.Query(`SELECT `+draftColumns+` FROM drafts WHERE user_id = ? ORDER BY updated_at DESC, id DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("list drafts: %w", err)
	}
	defer rows.Close()
	var out []Draft
	for rows.Next() {
		d, err := scanDraft(rows)
		if err != nil {
			return nil, fmt.Errorf("scan draft: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate drafts: %w", err)
	}
	return out, nil
}

// DeleteDraft removes a draft owned by userID.
func (s *Store) DeleteDraft(userID, id int64) error {
	res, err := s.db.Exec(`DELETE FROM drafts WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return fmt.Errorf("delete draft: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete draft: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetDraft returns one draft owned by userID, or ErrNotFound.
func (s *Store) GetDraft(userID, id int64) (Draft, error) {
	d, err := scanDraft(s.db.QueryRow(`SELECT `+draftColumns+` FROM drafts WHERE id = ? AND user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return Draft{}, ErrNotFound
	}
	if err != nil {
		return Draft{}, fmt.Errorf("get draft: %w", err)
	}
	return d, nil
}
