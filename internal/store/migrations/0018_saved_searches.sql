-- 0018_saved_searches: persisted search history and named saved searches.

CREATE TABLE search_history (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  query TEXT NOT NULL,
  searched_at INTEGER NOT NULL,
  UNIQUE(user_id, query)
);
CREATE INDEX idx_search_history_user ON search_history(user_id, searched_at DESC);

CREATE TABLE saved_searches (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  query TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  UNIQUE(user_id, name)
);
CREATE INDEX idx_saved_searches_user ON saved_searches(user_id, name COLLATE NOCASE);
