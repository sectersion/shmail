-- 0001_init: users, SSH keys, invites, threads, messages.
-- All timestamps are Unix seconds (UTC) stored as INTEGER.
-- Address lists (participants, to_addrs, cc_addrs) are JSON arrays of strings.

CREATE TABLE users (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    username   TEXT NOT NULL UNIQUE,
    is_owner   INTEGER NOT NULL DEFAULT 0 CHECK (is_owner IN (0, 1)),
    created_at INTEGER NOT NULL
);

CREATE TABLE ssh_keys (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    fingerprint TEXT NOT NULL UNIQUE,
    public_key  TEXT NOT NULL,
    key_type    TEXT NOT NULL,
    comment     TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL
);
CREATE INDEX idx_ssh_keys_user ON ssh_keys(user_id);

CREATE TABLE invites (
    code       TEXT PRIMARY KEY,
    created_by INTEGER NOT NULL REFERENCES users(id),
    expires_at INTEGER NOT NULL,
    used_by    INTEGER REFERENCES users(id),
    used_at    INTEGER,
    created_at INTEGER NOT NULL
);
CREATE INDEX idx_invites_created_by ON invites(created_by, created_at);

CREATE TABLE threads (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    subject         TEXT NOT NULL,
    norm_subject    TEXT NOT NULL,
    participants    TEXT NOT NULL DEFAULT '[]',
    message_count   INTEGER NOT NULL DEFAULT 0,
    unread_count    INTEGER NOT NULL DEFAULT 0,
    last_message_at INTEGER NOT NULL
);
CREATE INDEX idx_threads_user_last ON threads(user_id, last_message_at DESC);
CREATE INDEX idx_threads_user_norm ON threads(user_id, norm_subject);

CREATE TABLE messages (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    thread_id         INTEGER NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
    user_id           INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    direction         TEXT NOT NULL CHECK (direction IN ('in', 'out')),
    message_id_header TEXT NOT NULL DEFAULT '',
    in_reply_to       TEXT NOT NULL DEFAULT '',
    refs              TEXT NOT NULL DEFAULT '',
    from_name         TEXT NOT NULL DEFAULT '',
    from_addr         TEXT NOT NULL,
    to_addrs          TEXT NOT NULL DEFAULT '[]',
    cc_addrs          TEXT NOT NULL DEFAULT '[]',
    subject           TEXT NOT NULL DEFAULT '',
    body_text         TEXT NOT NULL DEFAULT '',
    body_html         TEXT NOT NULL DEFAULT '',
    snippet           TEXT NOT NULL DEFAULT '',
    created_at        INTEGER NOT NULL,
    status            TEXT NOT NULL DEFAULT 'queued'
                      CHECK (status IN ('received', 'queued', 'sent', 'failed')),
    resend_id         TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_messages_thread ON messages(thread_id, created_at);
CREATE INDEX idx_messages_user_created ON messages(user_id, created_at DESC);
-- Resend ids are unique when present: the inbound webhook dedupes on email_id.
CREATE UNIQUE INDEX idx_messages_resend_id ON messages(resend_id) WHERE resend_id <> '';
