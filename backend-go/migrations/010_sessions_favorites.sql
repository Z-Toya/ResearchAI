ALTER TABLE qa_sessions ADD COLUMN archived BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE qa_sessions ADD COLUMN deleted_at TEXT;
ALTER TABLE qa_messages ADD COLUMN error_message TEXT NOT NULL DEFAULT '';
ALTER TABLE recommendations ADD COLUMN feed_visible BOOLEAN NOT NULL DEFAULT TRUE;
CREATE TABLE recommendation_favorites (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id),
  snapshot_json TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_favorites_project ON recommendation_favorites(project_id, created_at);
