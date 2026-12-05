ALTER TABLE candidate_topics ADD COLUMN pending_scope TEXT NOT NULL DEFAULT '';
ALTER TABLE candidate_topics ADD COLUMN scope_basis TEXT NOT NULL DEFAULT '';
ALTER TABLE candidate_topics ADD COLUMN score_adjustments_json TEXT NOT NULL DEFAULT '[]';
