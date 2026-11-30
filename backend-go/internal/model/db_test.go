package model

import (
	"gorm.io/gorm"
	"os"
	"path/filepath"
	"testing"
)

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
