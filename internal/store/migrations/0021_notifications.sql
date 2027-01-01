-- 0021_notifications: opt-out preference for terminal bell/title notifications.

ALTER TABLE users ADD COLUMN notifications INTEGER NOT NULL DEFAULT 1;
