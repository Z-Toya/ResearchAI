ALTER TABLE planning_configs ADD COLUMN literature_guard_json TEXT NOT NULL DEFAULT '';
ALTER TABLE candidate_topics ADD COLUMN plan_meta_json TEXT NOT NULL DEFAULT '';
ALTER TABLE plan_stages ADD COLUMN detail_json TEXT NOT NULL DEFAULT '';
