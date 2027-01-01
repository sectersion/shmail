-- 0017_chat_replies: optional reply-to reference between chat messages.

ALTER TABLE chat_messages ADD COLUMN reply_to_id INTEGER NOT NULL DEFAULT 0;
CREATE INDEX idx_chat_messages_reply ON chat_messages(reply_to_id);
