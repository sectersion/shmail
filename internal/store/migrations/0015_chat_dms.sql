-- 0015_chat_dms: direct-message conversations reuse chat_channels with a
-- canonical dm:<a>:<b> name and two participant columns.

ALTER TABLE chat_channels ADD COLUMN kind TEXT NOT NULL DEFAULT 'channel' CHECK (kind IN ('channel', 'dm'));
ALTER TABLE chat_channels ADD COLUMN dm_a INTEGER REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE chat_channels ADD COLUMN dm_b INTEGER REFERENCES users(id) ON DELETE CASCADE;

CREATE UNIQUE INDEX idx_chat_dm_pair ON chat_channels(dm_a, dm_b) WHERE kind = 'dm';
