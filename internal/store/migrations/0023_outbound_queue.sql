-- 0023_outbound_queue: persistent outbound queue with attempts, backoff scheduling, and idempotency keys.

ALTER TABLE messages ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE messages ADD COLUMN next_attempt_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE messages ADD COLUMN idempotency_key TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_messages_outbound_queue ON messages(direction, status, next_attempt_at);
