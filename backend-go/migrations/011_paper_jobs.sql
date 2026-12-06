ALTER TABLE papers ADD COLUMN parse_version INTEGER NOT NULL DEFAULT 0;
UPDATE papers SET parse_version = index_version;
CREATE INDEX IF NOT EXISTS papers_parse_queue ON papers(parse_status, lease_until);
