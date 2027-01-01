-- 0020_draft_revisions: previous draft snapshots for restore and delete.

CREATE TABLE draft_revisions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  draft_id INTEGER NOT NULL REFERENCES drafts(id) ON DELETE CASCADE,
  mode TEXT NOT NULL DEFAULT 'new',
  thread_id INTEGER NOT NULL DEFAULT 0,
  to_text TEXT NOT NULL DEFAULT '',
  cc_text TEXT NOT NULL DEFAULT '',
  bcc_text TEXT NOT NULL DEFAULT '',
  subject TEXT NOT NULL DEFAULT '',
  body_text TEXT NOT NULL DEFAULT '',
  saved_at INTEGER NOT NULL
);
CREATE INDEX idx_draft_revisions_draft ON draft_revisions(draft_id, saved_at DESC, id DESC);
