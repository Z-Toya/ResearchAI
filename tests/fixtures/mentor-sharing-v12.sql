INSERT INTO users(id,login_name,name,role) VALUES ('legacy-mentor','legacy_mentor','Legacy Mentor','mentor');
INSERT INTO users(id,login_name,name,role,advisor_id) VALUES ('legacy-student','legacy_student','Legacy Student','student','legacy-mentor');
INSERT INTO projects(id,code,student_id,mentor_id,name) VALUES ('legacy-project','LP','legacy-student','legacy-mentor','Legacy Project');
INSERT INTO plan_stages(id,project_id,task_code,title,week_range,status,plan_version) VALUES ('legacy-stage','legacy-project','E01','Legacy schedule content','1-2','todo','v1.0');
INSERT INTO plan_versions(id,project_id,version_tag,change_summary,snapshot_json,created_at) VALUES ('legacy-version','legacy-project','v1.0','Legacy version summary','[{"stage_id":"legacy-stage","task_code":"E01","title":"Legacy schedule content"}]','2026-11-15T12:00:00Z');
INSERT INTO stage_files(id,project_id,stage_id,file_name,stored_path,created_at) VALUES ('legacy-file','legacy-project','legacy-stage','legacy.txt','legacy-project/stage-files/legacy-stage/legacy-file-legacy.txt','2026-11-15T12:00:00Z');
INSERT INTO stage_reports(id,project_id,stage_id,title,review_status,submitted_at) VALUES
 ('legacy-submitted','legacy-project','legacy-stage','Legacy submitted report','submitted','2026-11-15T12:00:00Z'),
 ('legacy-reviewed','legacy-project','legacy-stage','Legacy reviewed report','reviewed','2026-11-14T12:00:00Z'),
 ('legacy-draft','legacy-project','legacy-stage','Legacy report draft','draft',NULL);
