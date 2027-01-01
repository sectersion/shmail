-- 0024_scheduled_send: scheduled_at for future sends managed by the outbound worker.

ALTER TABLE messages ADD COLUMN scheduled_at INTEGER NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_messages_scheduled_out ON messages(direction, status, scheduled_at) WHERE scheduled_at > 0;
