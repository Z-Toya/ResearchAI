-- Keep the Python index version published until a remote rebuild succeeds.
-- A separate version labels the current local fallback text, if any.
ALTER TABLE papers ADD COLUMN local_index_version INTEGER NOT NULL DEFAULT 0;
