package model

import (
	"os"
	"path/filepath"
	"researchai/migrations"
	"strings"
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

func TestUpgradePaperJobsFromV1(t *testing.T) {
	db, err := Open("sqlite", filepath.Join(t.TempDir(), "v1.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	for _, sql := range strings.Split(migrations.Initial, ";") {
		if strings.TrimSpace(sql) != "" {
			if err := db.Exec(sql).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, sql := range []string{
		"CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY)", "INSERT INTO schema_migrations VALUES(1)",
		"INSERT INTO users(id,login_name,name,role) VALUES('s','s','Student','student')",
		"INSERT INTO projects(id,code,student_id,name) VALUES('p','p','s','Project')",
		"INSERT INTO papers(id,project_id,code,title,parse_status,index_version) VALUES('paper','p','A','Existing','ready',7)",
		"INSERT INTO paper_pages(id,project_id,paper_id,page_no,content) VALUES('page','p','paper',1,'retained text')",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	var paper Paper
	if err := db.Where("id='paper'").Take(&paper).Error; err != nil {
		t.Fatal(err)
	}
	if paper.IndexVersion != 7 || paper.ParseVersion != 7 || paper.TagsJSON != "[]" || paper.TagsVersion != 0 || !Ready(db) {
		t.Fatalf("migration lost published state: %+v", paper)
	}
	var page PaperPage
	if err := db.Where("id='page'").Take(&page).Error; err != nil || page.Content != "retained text" {
		t.Fatal(page, err)
	}
}

func TestSQLiteFilePaths(t *testing.T) {
	for _, relative := range []bool{false, true} {
		t.Run(map[bool]string{false: "absolute", true: "relative"}[relative], func(t *testing.T) {
			filename := filepath.Join(t.TempDir(), "研究 # percent%", "library #%.db")
			connectionPath := filename
			if relative {
				cwd, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				connectionPath, err = filepath.Rel(cwd, filename)
				if err != nil {
					t.Fatal(err)
				}
			}
			db, err := Open("sqlite", connectionPath, "")
			if err != nil {
				t.Fatal(err)
			}
			pool, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = pool.Close() })
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filename); err != nil {
				t.Fatalf("database was not created at the requested path: %v", err)
			}
			if !Ready(db) {
				t.Fatal("database is not ready")
			}
		})
	}
}
