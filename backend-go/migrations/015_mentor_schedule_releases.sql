CREATE TABLE IF NOT EXISTS mentor_schedule_releases (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    version_tag TEXT NOT NULL,
    stages_json TEXT NOT NULL,
    shared_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_mentor_schedule_releases_project ON mentor_schedule_releases(project_id, shared_at, id);
