-- 0007_account_safety: last-used tracking on SSH keys and hashed one-time
-- recovery codes. Only SHA-256 hashes of recovery codes are stored; plaintext
-- codes are shown once and never persisted.

ALTER TABLE ssh_keys ADD COLUMN last_used_at INTEGER;

CREATE TABLE recovery_codes (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash   TEXT NOT NULL UNIQUE,
    created_by  INTEGER NOT NULL REFERENCES users(id),
    created_at  INTEGER NOT NULL,
    used_at     INTEGER,
    used_key_fp TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_recovery_codes_user ON recovery_codes(user_id, used_at);
