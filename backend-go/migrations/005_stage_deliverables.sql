ALTER TABLE plan_stages ADD COLUMN deliverables_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE stage_reports ADD COLUMN model_used TEXT NOT NULL DEFAULT '';
