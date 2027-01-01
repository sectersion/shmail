-- 0019_compose_templates: reusable compose body templates per account.

CREATE TABLE compose_templates (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  body TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  UNIQUE(user_id, name)
);
CREATE INDEX idx_compose_templates_user ON compose_templates(user_id, name COLLATE NOCASE);
