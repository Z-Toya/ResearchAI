package model

import (
	"os"
	"path/filepath"
	"testing"

	"gorm.io/gorm"
)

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
			expected := []string{"users", "projects", "papers", "paper_pages", "annotations", "notes", "planning_configs", "candidate_topics", "plan_stages", "plan_versions", "experiments", "experiment_metrics", "stage_reports", "recommendations", "qa_sessions", "qa_messages", "mentor_feedbacks", "chapter_caches", "model_call_logs"}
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

func TestUpgradeCandidateReviewFromV2(t *testing.T) {
	db, err := Open("sqlite", filepath.Join(t.TempDir(), "v2.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	for _, sql := range []string{
		"CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY)",
		"INSERT INTO schema_migrations (version) VALUES (2)",
		"CREATE TABLE candidate_topics (id TEXT PRIMARY KEY, score_meaning REAL)",
		"INSERT INTO candidate_topics (id, score_meaning) VALUES ('existing', 4.5)",
		"CREATE TABLE plan_stages (id TEXT PRIMARY KEY, task_code TEXT NOT NULL DEFAULT 'E01')",
		"CREATE TABLE stage_reports (id TEXT PRIMARY KEY, title TEXT NOT NULL DEFAULT 'R1')",
		"CREATE TABLE planning_configs (id TEXT PRIMARY KEY, project_id TEXT NOT NULL DEFAULT '')",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	var candidate CandidateTopic
	if err := db.Where("id = ?", "existing").Take(&candidate).Error; err != nil {
		t.Fatal(err)
	}
	if !Ready(db) || candidate.ScoreMeaning == nil || *candidate.ScoreMeaning != 4.5 ||
		candidate.PendingScope != "" || candidate.ScopeBasis != "" || candidate.ScoreAdjustmentsJSON != "[]" {
		t.Fatalf("migration must preserve existing scores and candidates: %+v", candidate)
	}
}

func TestUpgradeFromPR9V3DatabaseBackfillsPlanningAndReviewColumns(t *testing.T) {
	db, err := Open("sqlite", filepath.Join(t.TempDir(), "pr9-v3.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	// Simulate a database upgraded by PR #9 to v3 (schema_migrations=1,2,3) without PR #10's v2/v3 columns.
	for _, sql := range []string{
		"CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY)",
		"INSERT INTO schema_migrations (version) VALUES (1), (2), (3)",
		"CREATE TABLE planning_configs (id TEXT PRIMARY KEY, project_id TEXT NOT NULL DEFAULT '', target_goal TEXT NOT NULL DEFAULT '')",
		"INSERT INTO planning_configs (id, project_id, target_goal) VALUES ('pc1', 'proj-a', '发表顶会')",
		"CREATE TABLE candidate_topics (id TEXT PRIMARY KEY, project_id TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '', score_meaning REAL)",
		"INSERT INTO candidate_topics (id, project_id, title, score_meaning) VALUES ('cand1', 'proj-a', '已有候选', 4.8)",
		"CREATE TABLE plan_stages (id TEXT PRIMARY KEY, task_code TEXT NOT NULL DEFAULT 'E01')",
		"CREATE TABLE stage_reports (id TEXT PRIMARY KEY, title TEXT NOT NULL DEFAULT 'R1', stage_id TEXT NOT NULL DEFAULT '')",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate from v3: %v", err)
	}
	if !Ready(db) {
		t.Fatal("upgraded PR #9 v3 database should be ready")
	}
	for table, cols := range map[string][]string{
		"planning_configs": {"mentor_topic_detail", "keywords", "fixed_analysis_json", "literature_guard_json"},
		"candidate_topics": {"pending_scope", "scope_basis", "score_adjustments_json", "focus_mode", "plan_meta_json"},
		"plan_stages":      {"deliverables_json", "sort_order", "detail_json"},
		"stage_reports":    {"model_used", "stage_id"},
	} {
		for _, col := range cols {
			if !db.Migrator().HasColumn(table, col) {
				t.Fatalf("expected %s.%s to exist after upgrading from PR #9 v3", table, col)
			}
		}
	}
	// A database may already report the latest version while missing a column.
	if err := db.Exec("ALTER TABLE planning_configs DROP COLUMN mentor_topic_detail").Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("repair v%d: %v", Version, err)
	}
	if !db.Migrator().HasColumn("planning_configs", "mentor_topic_detail") {
		t.Fatal("migration did not repair a missing column at the latest version")
	}
	var goal string
	if err := db.Raw("SELECT target_goal FROM planning_configs WHERE id = ?", "pc1").Scan(&goal).Error; err != nil {
		t.Fatal(err)
	}
	if goal != "发表顶会" {
		t.Fatalf("existing planning goal changed: %q", goal)
	}
	var cand CandidateTopic
	if err := db.Where("id = ?", "cand1").Take(&cand).Error; err != nil {
		t.Fatal(err)
	}
	if cand.ScoreMeaning == nil || *cand.ScoreMeaning != 4.8 || cand.ScoreAdjustmentsJSON != "[]" {
		t.Fatalf("unexpected candidate after PR #9 v3 upgrade: %+v", cand)
	}
}
