-- 0025_message_unread: per-message read markers and consistent thread unread counts.

ALTER TABLE messages ADD COLUMN read_at INTEGER NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_messages_unread ON messages(thread_id, read_at) WHERE direction = 'in';

UPDATE messages SET read_at = created_at WHERE direction = 'out';
UPDATE messages SET read_at = created_at WHERE direction = 'in' AND is_spam = 1;
UPDATE messages SET read_at = created_at
 WHERE direction = 'in'
   AND thread_id IN (SELECT id FROM threads WHERE unread_count = 0);
UPDATE messages SET read_at = created_at
 WHERE direction = 'in'
   AND thread_id IN (SELECT id FROM threads WHERE unread_count > 0)
   AND (
     SELECT COUNT(*) FROM messages m2
      WHERE m2.thread_id = messages.thread_id
        AND m2.direction = 'in'
        AND (m2.created_at > messages.created_at OR (m2.created_at = messages.created_at AND m2.id > messages.id))
   ) >= (SELECT unread_count FROM threads WHERE threads.id = messages.thread_id);

UPDATE threads SET unread_count = (
  SELECT COUNT(*) FROM messages
   WHERE messages.thread_id = threads.id AND messages.direction = 'in' AND messages.read_at = 0 AND messages.is_spam = 0
);
