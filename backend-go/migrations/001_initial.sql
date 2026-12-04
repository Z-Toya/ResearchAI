CREATE TABLE users (
 id TEXT PRIMARY KEY, login_name TEXT NOT NULL UNIQUE, name TEXT NOT NULL, role TEXT NOT NULL CHECK(role IN ('student','mentor','admin')),
 grade TEXT NOT NULL DEFAULT '', major TEXT NOT NULL DEFAULT '', advisor_id TEXT REFERENCES users(id), password_hash TEXT NOT NULL DEFAULT ''
);
CREATE TABLE projects (
 id TEXT PRIMARY KEY, code TEXT NOT NULL, student_id TEXT NOT NULL REFERENCES users(id), mentor_id TEXT REFERENCES users(id),
 name TEXT NOT NULL, field TEXT NOT NULL DEFAULT '', gpu_spec TEXT NOT NULL DEFAULT '', career_goal TEXT NOT NULL DEFAULT '',
 mentor_mode TEXT NOT NULL DEFAULT 'open', current_stage_idx INTEGER NOT NULL DEFAULT 0, completion_pct INTEGER NOT NULL DEFAULT 0,
 research_question TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'active'
);
CREATE INDEX projects_members ON projects(student_id,mentor_id);
CREATE TABLE papers (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), code TEXT NOT NULL, title TEXT NOT NULL,
 authors TEXT NOT NULL DEFAULT '', year TEXT NOT NULL DEFAULT '', venue TEXT NOT NULL DEFAULT '', category TEXT NOT NULL DEFAULT '',
 file_sha256 TEXT, file_path TEXT, page_count INTEGER, dataset_info TEXT NOT NULL DEFAULT '', compute_info TEXT NOT NULL DEFAULT '',
 focus TEXT NOT NULL DEFAULT '', limitation TEXT NOT NULL DEFAULT '', parse_status TEXT NOT NULL DEFAULT 'pending'
 CHECK(parse_status IN ('pending','processing','ready','failed','deleting','deleted')), index_version INTEGER NOT NULL DEFAULT 0,
 lease_until TEXT, last_error TEXT NOT NULL DEFAULT '', is_sample BOOLEAN NOT NULL DEFAULT FALSE, UNIQUE(project_id,id)
);
CREATE UNIQUE INDEX papers_active_hash ON papers(project_id,file_sha256) WHERE parse_status <> 'deleted';
CREATE TABLE paper_pages (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), paper_id TEXT NOT NULL, page_no INTEGER NOT NULL CHECK(page_no > 0),
 content TEXT NOT NULL, key_points_json TEXT NOT NULL DEFAULT '[]', UNIQUE(project_id,paper_id,page_no),
 FOREIGN KEY(project_id,paper_id) REFERENCES papers(project_id,id)
);
CREATE TABLE annotations (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), paper_id TEXT NOT NULL, page_no INTEGER NOT NULL CHECK(page_no > 0),
 quote TEXT NOT NULL, comment TEXT NOT NULL, task_ref TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL DEFAULT '',
 FOREIGN KEY(project_id,paper_id) REFERENCES papers(project_id,id)
);
CREATE TABLE notes (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), note_type TEXT NOT NULL, title TEXT NOT NULL, task_ref TEXT NOT NULL DEFAULT '',
 paper_refs_json TEXT NOT NULL DEFAULT '[]', goal TEXT NOT NULL DEFAULT '', setup TEXT NOT NULL DEFAULT '', observation TEXT NOT NULL DEFAULT '',
 next_step TEXT NOT NULL DEFAULT '', is_private BOOLEAN NOT NULL DEFAULT TRUE, updated_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE planning_configs (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL UNIQUE REFERENCES projects(id), mentor_mode TEXT NOT NULL DEFAULT 'open', proposal_deadline TEXT,
 midterm_deadline TEXT, thesis_deadline TEXT, degree_req TEXT NOT NULL DEFAULT '', gpu_spec TEXT NOT NULL DEFAULT '', weekly_hours INTEGER,
 datasets_json TEXT NOT NULL DEFAULT '[]', career_goal TEXT NOT NULL DEFAULT '', skill_focus TEXT NOT NULL DEFAULT '',
 mentor_topic_detail TEXT NOT NULL DEFAULT '', keywords TEXT NOT NULL DEFAULT '', fixed_analysis_json TEXT NOT NULL DEFAULT '',
 literature_guard_json TEXT NOT NULL DEFAULT ''
);
CREATE TABLE candidate_topics (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), code TEXT NOT NULL, title TEXT NOT NULL,
 source_tag TEXT NOT NULL DEFAULT '', reason TEXT NOT NULL DEFAULT '', gate_status TEXT NOT NULL, score_meaning REAL, score_innovation REAL,
 score_feasibility REAL, is_selected BOOLEAN NOT NULL DEFAULT FALSE, pending_scope TEXT NOT NULL DEFAULT '',
 scope_basis TEXT NOT NULL DEFAULT '', score_adjustments_json TEXT NOT NULL DEFAULT '[]', focus_mode TEXT NOT NULL DEFAULT '',
 plan_meta_json TEXT NOT NULL DEFAULT '',
 CHECK(NOT is_selected OR gate_status='ready')
);
CREATE TABLE plan_stages (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), task_code TEXT NOT NULL, title TEXT NOT NULL,
 week_range TEXT NOT NULL, deliverable TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, progress_note TEXT NOT NULL DEFAULT '', plan_version TEXT NOT NULL,
 deliverables_json TEXT NOT NULL DEFAULT '[]', sort_order INTEGER NOT NULL DEFAULT 0, detail_json TEXT NOT NULL DEFAULT ''
);
CREATE TABLE plan_versions (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), version_tag TEXT NOT NULL, change_summary TEXT NOT NULL DEFAULT '',
 snapshot_json TEXT NOT NULL, created_at TEXT NOT NULL, UNIQUE(project_id,version_tag)
);
CREATE TABLE experiments (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), exp_code TEXT NOT NULL, version_tag TEXT NOT NULL, title TEXT NOT NULL,
 env_params TEXT NOT NULL DEFAULT '', dataset_version TEXT NOT NULL DEFAULT '', dataset_verified BOOLEAN NOT NULL DEFAULT FALSE,
 summary TEXT NOT NULL DEFAULT '', design_alert TEXT NOT NULL DEFAULT '', synced_to_mentor BOOLEAN NOT NULL DEFAULT FALSE, synced_at TEXT,
 UNIQUE(project_id,id), UNIQUE(project_id,exp_code,version_tag)
);
CREATE TABLE experiment_metrics (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), experiment_id TEXT NOT NULL, group_name TEXT NOT NULL,
 recall_at_10 REAL, rank_acc REAL, latency_ms REAL, remark_tag TEXT NOT NULL DEFAULT '', is_ours BOOLEAN NOT NULL DEFAULT FALSE,
 FOREIGN KEY(project_id,experiment_id) REFERENCES experiments(project_id,id)
);
CREATE TABLE stage_reports (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), title TEXT NOT NULL, background_md TEXT NOT NULL DEFAULT '',
 results_md TEXT NOT NULL DEFAULT '', next_plan_md TEXT NOT NULL DEFAULT '', bound_paper_ids_json TEXT NOT NULL DEFAULT '[]',
 bound_exp_versions_json TEXT NOT NULL DEFAULT '[]', review_status TEXT NOT NULL DEFAULT 'draft', submitted_at TEXT,
 model_used TEXT NOT NULL DEFAULT ''
);
CREATE TABLE recommendations (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), rec_type TEXT NOT NULL, title TEXT NOT NULL, source_venue TEXT NOT NULL DEFAULT '',
 pub_date TEXT, reason TEXT NOT NULL DEFAULT '', target_task TEXT NOT NULL DEFAULT '', adopted BOOLEAN NOT NULL DEFAULT FALSE, adopted_at TEXT
);
CREATE TABLE qa_sessions (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), title TEXT NOT NULL, updated_at TEXT NOT NULL DEFAULT '', UNIQUE(project_id,id)
);
CREATE TABLE qa_messages (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), session_id TEXT NOT NULL, client_request_id TEXT NOT NULL, input_hash TEXT NOT NULL,
 started_at TEXT NOT NULL, role TEXT NOT NULL CHECK(role IN ('user','assistant')), status TEXT NOT NULL CHECK(status IN ('running','completed','failed','cancelled')),
 content TEXT NOT NULL DEFAULT '', citations_json TEXT NOT NULL DEFAULT '[]', trace_json TEXT NOT NULL DEFAULT '[]', model_tier TEXT NOT NULL DEFAULT '',
 latency_ms INTEGER NOT NULL DEFAULT 0, tokens_in INTEGER, tokens_out INTEGER, cost_cny DOUBLE PRECISION, cost_complete BOOLEAN NOT NULL DEFAULT FALSE,
 is_mock BOOLEAN NOT NULL DEFAULT FALSE, UNIQUE(project_id,client_request_id,role), UNIQUE(project_id,id),
 FOREIGN KEY(project_id,session_id) REFERENCES qa_sessions(project_id,id)
);
CREATE TABLE mentor_feedbacks (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), mentor_id TEXT NOT NULL REFERENCES users(id),
 target_ref TEXT NOT NULL, category TEXT NOT NULL, content TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'unread', created_at TEXT NOT NULL DEFAULT '', confirmed_at TEXT
);
CREATE TABLE chapter_caches (
 project_id TEXT NOT NULL REFERENCES projects(id), cache_key TEXT NOT NULL, paper_id TEXT NOT NULL, index_version INTEGER NOT NULL, summary_text TEXT NOT NULL,
 hit_count INTEGER NOT NULL DEFAULT 0, expires_at TEXT NOT NULL, PRIMARY KEY(project_id,cache_key),
 FOREIGN KEY(project_id,paper_id) REFERENCES papers(project_id,id)
);
CREATE TABLE model_call_logs (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), call_id TEXT NOT NULL, attempt_no INTEGER NOT NULL,
 trace_id TEXT NOT NULL, message_id TEXT, scene TEXT NOT NULL, model_tier TEXT NOT NULL, provider_used TEXT NOT NULL, model_name TEXT NOT NULL,
 is_fallback BOOLEAN NOT NULL, is_mock BOOLEAN NOT NULL, status TEXT NOT NULL, usage_source TEXT NOT NULL, price_version TEXT NOT NULL,
 tokens_in INTEGER, tokens_out INTEGER, cost_cny DOUBLE PRECISION, latency_ms INTEGER NOT NULL, UNIQUE(project_id,call_id,attempt_no),
 FOREIGN KEY(project_id,message_id) REFERENCES qa_messages(project_id,id)
);
