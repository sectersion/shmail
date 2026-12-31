-- 0004_drafts: saved compose drafts so a half-written message survives a
-- closed modal or a dropped SSH session.

CREATE TABLE drafts (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    thread_id  INTEGER NOT NULL DEFAULT 0,
    mode       TEXT NOT NULL DEFAULT 'new',
    to_text    TEXT NOT NULL DEFAULT '',
    cc_text    TEXT NOT NULL DEFAULT '',
    bcc_text   TEXT NOT NULL DEFAULT '',
    subject    TEXT NOT NULL DEFAULT '',
    body_text  TEXT NOT NULL DEFAULT '',
    updated_at INTEGER NOT NULL
);
CREATE INDEX idx_drafts_user_updated ON drafts(user_id, updated_at DESC);
