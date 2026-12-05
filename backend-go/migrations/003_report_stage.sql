-- 阶段报告绑定进度排期中的阶段；空字符串表示未绑定（历史报告保持未绑定）。
ALTER TABLE stage_reports ADD COLUMN stage_id TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_stage_reports_project_stage ON stage_reports(project_id, stage_id);
