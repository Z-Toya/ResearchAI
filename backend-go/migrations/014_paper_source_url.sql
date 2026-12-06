-- Migration 014: External source URL on papers for manual upload link when open-access PDF is unavailable
ALTER TABLE papers ADD COLUMN source_url TEXT NOT NULL DEFAULT '';
