package model

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"
	"researchai/migrations"
)

func TestUpgradePreservesExistingSessionsAndMessages(t *testing.T) {
	for _, base := range []string{"dev-v3", "dev-v9", "local-member5-v4"} {
		t.Run(base, func(t *testing.T) {
			db, err := Open("sqlite", filepath.Join(t.TempDir(), "upgrade.db"), "")
			if err != nil {
				t.Fatal(err)
			}
			pool, _ := db.DB()
			defer pool.Close()
			steps := 3
			if base == "dev-v9" {
				steps = 9
			}
			for _, sql := range migrationsSQL[:steps] {
				for _, statement := range strings.Split(sql, ";") {
					if strings.TrimSpace(statement) != "" {
						if err := db.Exec(statement).Error; err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			if err := db.Exec("CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY)").Error; err != nil {
				t.Fatal(err)
			}
			version := steps
			if base == "local-member5-v4" {
				applySQL(t, db, migrations.SessionsFavorites)
				version = 4
			}
			if err := db.Exec("INSERT INTO schema_migrations VALUES (?)", version).Error; err != nil {
				t.Fatal(err)
			}
			applySQL(t, db, `INSERT INTO users(id,login_name,name,role) VALUES('u1','u1','student','student');
INSERT INTO projects(id,code,student_id,name) VALUES('proj-a','P1','u1','project')`)
			if base == "local-member5-v4" {
				applySQL(t, db, `INSERT INTO recommendation_favorites(id,project_id,snapshot_json,created_at) VALUES('saved','proj-a','{}','2026-12-01')`)
			}
			if err := db.Exec("INSERT INTO qa_sessions(id,project_id,title) VALUES('existing','proj-a','existing chat')").Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("INSERT INTO qa_messages(id,project_id,session_id,client_request_id,input_hash,started_at,role,status,content) VALUES('existing-message','proj-a','existing','existing-request','digest','2026-12-01','assistant','completed','keep this answer')").Error; err != nil {
				t.Fatal(err)
			}
			var before, after int64
			db.Table("qa_messages").Count(&before)
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
			db.Table("qa_messages").Count(&after)
			if before == 0 || before != after || !Ready(db) {
				t.Fatalf("messages before=%d after=%d ready=%v", before, after, Ready(db))
			}
			var hidden int64
			db.Table("qa_sessions").Where("archived=TRUE OR deleted_at IS NOT NULL").Count(&hidden)
			if hidden != 0 {
				t.Fatal("migration hid existing sessions")
			}
			if base == "local-member5-v4" {
				var saved int64
				db.Table("recommendation_favorites").Where("id = 'saved'").Count(&saved)
				if saved != 1 {
					t.Fatal("migration lost existing favorite")
				}
			}
		})
	}
}

func TestSQLiteFilePath(t *testing.T) {
	t.Chdir(t.TempDir())
	path := filepath.Join("研究 data #1%", "m0.db")
	db, err := Open("sqlite", path, "")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var foreignKeys, busyTimeout int
	var journalMode string
	for _, pragma := range []struct {
		query string
		value any
	}{
		{"PRAGMA foreign_keys", &foreignKeys},
		{"PRAGMA busy_timeout", &busyTimeout},
		{"PRAGMA journal_mode", &journalMode},
	} {
		if err := pool.QueryRow(pragma.query).Scan(pragma.value); err != nil {
			t.Fatal(err)
		}
	}
	if foreignKeys != 1 || busyTimeout != 10000 || journalMode != "wal" {
		t.Fatalf("foreign_keys=%d busy_timeout=%d journal_mode=%s", foreignKeys, busyTimeout, journalMode)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestSchemaAndSeed(t *testing.T) {
	engines := []string{"sqlite"}
	if os.Getenv("POSTGRES_TEST_DSN") != "" {
		engines = append(engines, "postgres")
	}
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			db, e := Open(engine, filepath.Join(t.TempDir(), "m0.db"), os.Getenv("POSTGRES_TEST_DSN"))
			if e != nil {
				t.Fatal(e)
			}
			pool, e := db.DB()
			if e != nil {
				t.Fatal(e)
			}
			defer pool.Close()
			for i := 0; i < 2; i++ {
				if e = Migrate(db); e != nil {
					t.Fatal(e)
				}
				if e = Seed(db, "demo"); e != nil {
					t.Fatal(e)
				}
				if i == 0 {
					if e = db.Exec("UPDATE projects SET name='edited' WHERE id='proj-a'").Error; e != nil {
						t.Fatal(e)
					}
				}
			}
			list, e := db.Migrator().GetTables()
			if e != nil {
				t.Fatal(e)
			}
			tables := map[string]bool{}
			for _, v := range list {
				if v != "schema_migrations" && v != "sqlite_sequence" {
					tables[v] = true
				}
			}
			expected := []string{"users", "projects", "papers", "paper_pages", "annotations", "notes", "planning_configs", "candidate_topics", "plan_stages", "plan_versions", "mentor_schedule_releases", "stage_files", "experiments", "experiment_metrics", "stage_reports", "recommendations", "recommendation_favorites", "qa_sessions", "qa_messages", "mentor_feedbacks", "chapter_caches", "model_call_logs"}
			if len(tables) != len(expected) {
				t.Fatalf("tables: %v", tables)
			}
			for _, name := range expected {
				if !tables[name] {
					t.Fatal(name)
				}
			}
			for _, entity := range BusinessModels() {
				stmt := &gorm.Statement{DB: db}
				if err := stmt.Parse(entity); err != nil {
					t.Fatal(err)
				}
				cols, err := db.Migrator().ColumnTypes(entity.TableName())
				if err != nil {
					t.Fatal(err)
				}
				if len(cols) != len(stmt.Schema.DBNames) {
					t.Fatalf("%s model column count mismatch", entity.TableName())
				}
				for _, c := range cols {
					if stmt.Schema.LookUpField(c.Name()) == nil {
						t.Fatalf("%s.%s missing from model", entity.TableName(), c.Name())
					}
				}
			}
			if !Ready(db) {
				t.Fatal("not ready")
			}
			var name string
			db.Raw("SELECT name FROM projects WHERE id='proj-a'").Scan(&name)
			if name != "edited" {
				t.Fatal("seed overwrote edit")
			}
			var b string
			db.Raw("SELECT id FROM experiments WHERE project_id='proj-b'").Scan(&b)
			e = db.Transaction(func(tx *gorm.DB) error {
				return tx.Exec("INSERT INTO experiment_metrics(id,project_id,experiment_id,group_name) VALUES('bad','proj-a',?,'bad')", b).Error
			})
			if e == nil {
				t.Fatal("cross-project foreign key accepted")
			}
			for _, c := range []struct {
				table string
				count int64
			}{{"papers", 4}, {"notes", 2}, {"annotations", 2}, {"candidate_topics", 4}, {"mentor_feedbacks", 2}} {
				var n int64
				db.Table(c.table).Where("project_id='proj-a'").Count(&n)
				if n != c.count {
					t.Fatalf("%s: %d", c.table, n)
				}
			}
			if Seed(db, "production") == nil {
				t.Fatal("seed outside demo accepted")
			}
		})
	}
}

func applySQL(t *testing.T, db *gorm.DB, script string) {
	t.Helper()
	for _, stmt := range strings.Split(script, ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("apply %q: %v", stmt, err)
		}
	}
}

func openTestDB(t *testing.T, name string) *gorm.DB {
	t.Helper()
	db, err := Open("sqlite", filepath.Join(t.TempDir(), name), "")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	return db
}

func assertPlanningAndScheduleColumns(t *testing.T, db *gorm.DB) {
	t.Helper()
	if !db.Migrator().HasTable("stage_files") {
		t.Fatal("stage_files table missing")
	}
	for table, cols := range map[string][]string{
		"planning_configs": {"mentor_topic_detail", "keywords", "fixed_analysis_json", "literature_guard_json"},
		"candidate_topics": {"pending_scope", "scope_basis", "score_adjustments_json", "focus_mode", "plan_meta_json"},
		"plan_stages":      {"deliverables_json", "sort_order", "detail_json"},
		"stage_reports":    {"model_used", "stage_id"},
		"papers":           {"source_url"},
	} {
		for _, col := range cols {
			if !db.Migrator().HasColumn(table, col) {
				t.Fatalf("expected %s.%s after migration", table, col)
			}
		}
	}
	var versions []int
	if err := db.Raw("SELECT version FROM schema_migrations ORDER BY version").Scan(&versions).Error; err != nil {
		t.Fatal(err)
	}
	if !Ready(db) || versions[len(versions)-1] != Version {
		t.Fatalf("schema not at v%d: %v", Version, versions)
	}
}

// A database created by dev at v3 (001 initial + 002 stage_files + 003 report stage) gains the
// planning/schedule columns from 004–009 without losing existing rows.
func TestUpgradeDevV3Database(t *testing.T) {
	db := openTestDB(t, "dev-v3.db")
	applySQL(t, db, migrations.Initial)
	applySQL(t, db, migrations.StageFiles)
	applySQL(t, db, migrations.ReportStage)
	applySQL(t, db, "CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY); INSERT INTO schema_migrations(version) VALUES (1),(2),(3)")
	applySQL(t, db, `INSERT INTO users(id,login_name,name,role) VALUES('u1','u1','学生','student');
INSERT INTO projects(id,code,student_id,name) VALUES('p1','P1','u1','课题');
INSERT INTO candidate_topics(id,project_id,code,title,gate_status,score_meaning) VALUES('c9','p1','C9','已有候选','ready',4.8);
INSERT INTO plan_stages(id,project_id,task_code,title,week_range,status,plan_version) VALUES('s1','p1','E01','阶段','第1—2周','done','v1.0');
INSERT INTO stage_files(id,project_id,stage_id,file_name,stored_path,created_at) VALUES('f1','p1','s1','a.pdf','p1/stage-files/s1/f1-a.pdf','now')`)
	for i := 0; i < 2; i++ {
		if err := Migrate(db); err != nil {
			t.Fatalf("migrate pass %d: %v", i+1, err)
		}
	}
	assertPlanningAndScheduleColumns(t, db)
	var cand CandidateTopic
	if err := db.Where("id = ?", "c9").Take(&cand).Error; err != nil {
		t.Fatal(err)
	}
	if cand.ScoreMeaning == nil || *cand.ScoreMeaning != 4.8 || cand.ScoreAdjustmentsJSON != "[]" || cand.FocusMode != "job" {
		t.Fatalf("existing candidate not preserved/backfilled: %+v", cand)
	}
	var files int64
	db.Table("stage_files").Count(&files)
	if files != 1 {
		t.Fatalf("stage file lost: %d", files)
	}
}

// A database migrated by the earlier #10 numbering (recorded up to v7 but without dev's
// stage_files/stage_id) is repaired in place.
func TestRepairEarlierPR10Database(t *testing.T) {
	db := openTestDB(t, "pr10-v7.db")
	applySQL(t, db, migrations.Initial)
	for _, sql := range []string{migrations.PlanningExt, migrations.CandidateReview, migrations.CandidateFocus, migrations.StageDeliverables, migrations.StageSortOrder, migrations.PlanningGuardAndScheduleDetail} {
		applySQL(t, db, sql)
	}
	applySQL(t, db, "CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY); INSERT INTO schema_migrations(version) VALUES (1),(2),(3),(4),(5),(6),(7)")
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	assertPlanningAndScheduleColumns(t, db)
	if err := Migrate(db); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
}

// Earlier member-3 uploads used versions 2 and 3 for the paper queue and tags.
// Applying the shared dev migrations must retain both the paper data and new planning columns.
func TestUpgradeEarlierMember3Database(t *testing.T) {
	db := openTestDB(t, "member3-v3.db")
	applySQL(t, db, migrations.Initial)
	applySQL(t, db, migrations.PaperJobs)
	applySQL(t, db, migrations.PaperTags)
	applySQL(t, db, "CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY); INSERT INTO schema_migrations(version) VALUES(1),(2),(3)")
	applySQL(t, db, `INSERT INTO users(id,login_name,name,role) VALUES('u1','u1','学生','student');
 INSERT INTO projects(id,code,student_id,name) VALUES('p1','P1','u1','课题');
 INSERT INTO papers(id,project_id,code,title,parse_status,index_version,parse_version,tags_json,tags_version) VALUES('paper1','p1','P1','已有文献','ready',2,2,'["信息检索"]',2)`)
	for i := 0; i < 2; i++ {
		if err := Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	assertPlanningAndScheduleColumns(t, db)
	var paper Paper
	if err := db.Where("id=?", "paper1").Take(&paper).Error; err != nil {
		t.Fatal(err)
	}
	if paper.IndexVersion != 2 || paper.ParseVersion != 2 || paper.TagsVersion != 2 || paper.TagsJSON != `["信息检索"]` {
		t.Fatalf("paper data changed: %+v", paper)
	}
}

func TestUpgradePR15MigrationNumbering(t *testing.T) {
	for _, source := range []string{"dev-v10", "paper-v11"} {
		t.Run(source, func(t *testing.T) {
			db := openTestDB(t, source+".db")
			steps := append([]string(nil), migrationsSQL[:9]...)
			if source == "dev-v10" {
				steps = append(steps, migrations.SessionsFavorites)
			} else {
				steps = append(steps, migrations.PaperJobs, migrations.PaperTags)
			}
			applySQL(t, db, "CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY)")
			for i, step := range steps {
				applySQL(t, db, step)
				if err := db.Exec("INSERT INTO schema_migrations(version) VALUES (?)", i+1).Error; err != nil {
					t.Fatal(err)
				}
			}
			applySQL(t, db, `INSERT INTO users(id,login_name,name,role) VALUES('u1','u1','学生','student');
INSERT INTO projects(id,code,student_id,name) VALUES('p1','P1','u1','课题')`)
			if source == "dev-v10" {
				applySQL(t, db, `INSERT INTO recommendation_favorites(id,project_id,snapshot_json,created_at) VALUES('f1','p1','{}','now')`)
			} else {
				applySQL(t, db, `INSERT INTO papers(id,project_id,code,title,parse_status,index_version,parse_version,tags_json,tags_version) VALUES('paper1','p1','P1','已有文献','pending',2,3,'["信息检索"]',1)`)
			}
			for i := 0; i < 2; i++ {
				if err := Migrate(db); err != nil {
					t.Fatal(err)
				}
			}
			assertPlanningAndScheduleColumns(t, db)
			for table, columns := range map[string][]string{
				"qa_sessions": {"archived", "deleted_at"},
				"papers":      {"parse_version", "tags_json", "tags_version"},
			} {
				for _, column := range columns {
					if !db.Migrator().HasColumn(table, column) {
						t.Fatalf("missing %s.%s", table, column)
					}
				}
			}
			if !db.Migrator().HasTable("recommendation_favorites") {
				t.Fatal("favorites table missing")
			}
			if source == "dev-v10" {
				var count int64
				if err := db.Table("recommendation_favorites").Where("id = ?", "f1").Count(&count).Error; err != nil || count != 1 {
					t.Fatalf("favorite lost: count=%d err=%v", count, err)
				}
			} else {
				var paper Paper
				if err := db.Where("id = ?", "paper1").Take(&paper).Error; err != nil {
					t.Fatal(err)
				}
				if paper.IndexVersion != 2 || paper.ParseVersion != 3 || paper.TagsVersion != 1 || paper.TagsJSON != `["信息检索"]` || paper.ParseStatus != "pending" {
					t.Fatalf("paper state changed: %+v", paper)
				}
			}
		})
	}
}
