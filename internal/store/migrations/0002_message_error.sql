-- 0002_message_error: remember why an outbound send failed so the TUI can
-- show the error and offer a retry.

ALTER TABLE messages ADD COLUMN error_text TEXT NOT NULL DEFAULT '';
