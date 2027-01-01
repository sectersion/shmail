package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// MaxDraftRevisions is how many previous versions are kept per draft.
const MaxDraftRevisions = 20

// DraftRevision is one saved snapshot of a draft's contents.
type DraftRevision struct {
	ID       int64
	UserID   int64
	DraftID  int64
	Mode     string
	ThreadID int64
	To       string
	CC       string
	BCC      string
	Subject  string
	Body     string
	SavedAt  time.Time
}

const draftRevisionColumns = `id, user_id, draft_id, mode, thread_id, to_text, cc_text, bcc_text, subject, body_text, saved_at`

func scanDraftRevision(row interface{ Scan(...any) error }) (DraftRevision, error) {
	var (
		r     DraftRevision
		saved int64
	)
	if err := row.Scan(&r.ID, &r.UserID, &r.DraftID, &r.Mode, &r.ThreadID, &r.To, &r.CC, &r.BCC,
		&r.Subject, &r.Body, &saved); err != nil {
		return DraftRevision{}, err
	}
	r.SavedAt = fromUnix(saved)
	return r, nil
}

func draftRevisionMatches(r DraftRevision, d Draft) bool {
	return r.Mode == d.Mode && r.ThreadID == d.ThreadID && r.To == d.To && r.CC == d.CC &&
		r.BCC == d.BCC && r.Subject == d.Subject && r.Body == d.Body
}

func snapshotDraft(q dbtx, existing Draft) error {
	latest, err := scanDraftRevision(q.QueryRow(
		`SELECT `+draftRevisionColumns+` FROM draft_revisions
		 WHERE draft_id = ? AND user_id = ? ORDER BY saved_at DESC, id DESC LIMIT 1`,
		existing.ID, existing.UserID,
	))
	if err == nil && draftRevisionMatches(latest, existing) {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("load latest draft revision: %w", err)
	}
	savedAt := existing.UpdatedAt.Unix()
	if savedAt <= 0 {
		savedAt = time.Now().Unix()
	}
	if _, err := q.Exec(
		`INSERT INTO draft_revisions (user_id, draft_id, mode, thread_id, to_text, cc_text, bcc_text, subject, body_text, saved_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		existing.UserID, existing.ID, existing.Mode, existing.ThreadID, existing.To, existing.CC, existing.BCC,
		existing.Subject, existing.Body, savedAt,
	); err != nil {
		return fmt.Errorf("snapshot draft: %w", err)
	}
	if _, err := q.Exec(
		`DELETE FROM draft_revisions WHERE draft_id = ? AND user_id = ? AND id NOT IN (
			SELECT id FROM draft_revisions WHERE draft_id = ? AND user_id = ?
			ORDER BY saved_at DESC, id DESC LIMIT ?
		)`,
		existing.ID, existing.UserID, existing.ID, existing.UserID, MaxDraftRevisions,
	); err != nil {
		return fmt.Errorf("prune draft revisions: %w", err)
	}
	return nil
}

// ListDraftRevisions returns a draft's previous versions, newest first.
func (s *Store) ListDraftRevisions(userID, draftID int64) ([]DraftRevision, error) {
	rows, err := s.db.Query(
		`SELECT `+draftRevisionColumns+` FROM draft_revisions
		 WHERE user_id = ? AND draft_id = ? ORDER BY saved_at DESC, id DESC`,
		userID, draftID,
	)
	if err != nil {
		return nil, fmt.Errorf("list draft revisions: %w", err)
	}
	defer rows.Close()
	var out []DraftRevision
	for rows.Next() {
		r, err := scanDraftRevision(rows)
		if err != nil {
			return nil, fmt.Errorf("scan draft revision: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate draft revisions: %w", err)
	}
	return out, nil
}

// DeleteDraftRevision removes one previous version of a draft owned by userID.
func (s *Store) DeleteDraftRevision(userID, draftID, revisionID int64) error {
	res, err := s.db.Exec(
		`DELETE FROM draft_revisions WHERE id = ? AND draft_id = ? AND user_id = ?`,
		revisionID, draftID, userID,
	)
	if err != nil {
		return fmt.Errorf("delete draft revision: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete draft revision: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RestoreDraftRevision snapshots the current draft and replaces its contents
// with the selected previous version.
func (s *Store) RestoreDraftRevision(userID, draftID, revisionID int64, now time.Time) (Draft, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Draft{}, fmt.Errorf("restore draft revision: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rev, err := scanDraftRevision(tx.QueryRow(
		`SELECT `+draftRevisionColumns+` FROM draft_revisions WHERE id = ? AND draft_id = ? AND user_id = ?`,
		revisionID, draftID, userID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return Draft{}, ErrNotFound
	}
	if err != nil {
		return Draft{}, fmt.Errorf("load draft revision: %w", err)
	}
	current, err := scanDraft(tx.QueryRow(
		`SELECT `+draftColumns+` FROM drafts WHERE id = ? AND user_id = ?`, draftID, userID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return Draft{}, ErrNotFound
	}
	if err != nil {
		return Draft{}, fmt.Errorf("load draft for restore: %w", err)
	}
	if err := snapshotDraft(tx, current); err != nil {
		return Draft{}, err
	}
	updated := now.Unix()
	if _, err := tx.Exec(
		`UPDATE drafts SET mode = ?, thread_id = ?, to_text = ?, cc_text = ?, bcc_text = ?, subject = ?, body_text = ?, updated_at = ?
		 WHERE id = ? AND user_id = ?`,
		rev.Mode, rev.ThreadID, rev.To, rev.CC, rev.BCC, rev.Subject, rev.Body, updated, draftID, userID,
	); err != nil {
		return Draft{}, fmt.Errorf("restore draft revision: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Draft{}, fmt.Errorf("restore draft revision: %w", err)
	}
	return Draft{
		ID: draftID, UserID: userID, ThreadID: rev.ThreadID, Mode: rev.Mode,
		To: rev.To, CC: rev.CC, BCC: rev.BCC, Subject: rev.Subject, Body: rev.Body,
		UpdatedAt: fromUnix(updated),
	}, nil
}
