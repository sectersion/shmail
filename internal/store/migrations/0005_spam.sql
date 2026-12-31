-- 0005_spam: spam classification, per-user allowlist, and classifier tokens.

ALTER TABLE messages ADD COLUMN is_spam INTEGER NOT NULL DEFAULT 0;
ALTER TABLE messages ADD COLUMN spam_score INTEGER NOT NULL DEFAULT 0;
ALTER TABLE messages ADD COLUMN spam_reason TEXT NOT NULL DEFAULT '';

ALTER TABLE threads ADD COLUMN is_spam INTEGER NOT NULL DEFAULT 0;
CREATE INDEX idx_threads_user_spam ON threads(user_id, is_spam, last_message_at DESC);

CREATE TABLE allowed_senders (
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    addr       TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, addr)
);

CREATE TABLE spam_tokens (
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token      TEXT NOT NULL,
    spam_count INTEGER NOT NULL DEFAULT 0,
    ham_count  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, token)
);
