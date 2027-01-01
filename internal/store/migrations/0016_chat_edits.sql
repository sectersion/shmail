-- 0016_chat_edits: message edit/delete markers and an append-only audit log.

ALTER TABLE chat_messages ADD COLUMN edited_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE chat_messages ADD COLUMN deleted_at INTEGER NOT NULL DEFAULT 0;

CREATE TABLE chat_message_audit (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    message_id INTEGER NOT NULL REFERENCES chat_messages(id) ON DELETE CASCADE,
    channel_id INTEGER NOT NULL REFERENCES chat_channels(id) ON DELETE CASCADE,
    actor_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    action     TEXT NOT NULL CHECK (action IN ('edit', 'delete')),
    old_body   TEXT NOT NULL,
    new_body   TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE INDEX idx_chat_message_audit_message ON chat_message_audit(message_id, id);
