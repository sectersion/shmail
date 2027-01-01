-- 0013_chat: self-contained IRC-style channels, membership ranks, modes,
-- messages, bans, and invites.

CREATE TABLE chat_channels (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    name         TEXT NOT NULL UNIQUE,
    topic        TEXT NOT NULL DEFAULT '',
    topic_by     TEXT NOT NULL DEFAULT '',
    topic_at     INTEGER NOT NULL DEFAULT 0,
    created_by   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at   INTEGER NOT NULL,
    moderated    INTEGER NOT NULL DEFAULT 0 CHECK (moderated IN (0, 1)),
    topic_lock   INTEGER NOT NULL DEFAULT 0 CHECK (topic_lock IN (0, 1)),
    no_external  INTEGER NOT NULL DEFAULT 0 CHECK (no_external IN (0, 1)),
    invite_only  INTEGER NOT NULL DEFAULT 0 CHECK (invite_only IN (0, 1)),
    channel_key  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_chat_channels_name ON chat_channels(name);

CREATE TABLE chat_members (
    channel_id   INTEGER NOT NULL REFERENCES chat_channels(id) ON DELETE CASCADE,
    user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    rank         INTEGER NOT NULL DEFAULT 0 CHECK (rank BETWEEN 0 AND 5),
    joined_at    INTEGER NOT NULL,
    last_read_id INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (channel_id, user_id)
);
CREATE INDEX idx_chat_members_user ON chat_members(user_id);

CREATE TABLE chat_messages (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    channel_id INTEGER NOT NULL REFERENCES chat_channels(id) ON DELETE CASCADE,
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL DEFAULT 'msg' CHECK (kind IN ('msg', 'me', 'system')),
    body       TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE INDEX idx_chat_messages_channel ON chat_messages(channel_id, id);

CREATE TABLE chat_bans (
    channel_id INTEGER NOT NULL REFERENCES chat_channels(id) ON DELETE CASCADE,
    mask       TEXT NOT NULL,
    set_by     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    set_at     INTEGER NOT NULL,
    PRIMARY KEY (channel_id, mask)
);

CREATE TABLE chat_invites (
    channel_id INTEGER NOT NULL REFERENCES chat_channels(id) ON DELETE CASCADE,
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    invited_by INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (channel_id, user_id)
);
