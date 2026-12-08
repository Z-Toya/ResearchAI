package model

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"researchai/migrations"
)

const Version = 16

// migrationsSQL lists schema versions in order; entry i upgrades the database to version i+1.
// 001–003 come from dev (#9); 004–009 are the planning/schedule extensions from #10.
var migrationsSQL = []string{
	migrations.Initial,
	migrations.StageFiles,
	migrations.ReportStage,
	migrations.PlanningExt,
	migrations.CandidateReview,
	migrations.CandidateFocus,
	migrations.StageDeliverables,
	migrations.StageSortOrder,
	migrations.PlanningGuardAndScheduleDetail,
	migrations.SessionsFavorites,
	migrations.PaperJobs,
	migrations.PaperTags,
	migrations.IntegrationFixes,
	migrations.PaperSourceURL,
	migrations.MentorScheduleReleases,
	migrations.LocalIndexVersion,
}

func ID() string  { return strings.ToLower(rand.Text()) }
func Now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func Open(driver, path, dsn string) (*gorm.DB, error) {
	var dialect gorm.Dialector
	switch driver {
	case "sqlite":
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil {
			return nil, err
		}
		uriPath := filepath.ToSlash(absolute)
		if !strings.HasPrefix(uriPath, "/") {
			// SQLite file URIs represent drive-letter paths as /C:/dir/file.
			uriPath = "/" + uriPath
		}
		u := url.URL{Scheme: "file", Path: uriPath}
		query := u.Query()
		for _, p := range []string{"foreign_keys(1)", "busy_timeout(10000)", "journal_mode(WAL)"} {
			query.Add("_pragma", p)
		}
		u.RawQuery = query.Encode()
		dialect = sqlite.Open(u.String())
	case "postgres":
		dialect = postgres.Open(dsn)
	default:
		return nil, fmt.Errorf("unsupported DB_DRIVER %q", driver)
	}
	db, err := gorm.Open(dialect, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	if driver == "sqlite" {
		pool.SetMaxOpenConns(1)
	} else {
		pool.SetMaxOpenConns(12)
	}
	return db, nil
}
func Migrate(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("SELECT pg_advisory_xact_lock(60193702)").Error; err != nil {
				return err
			}
		}
		if err := tx.Exec("CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)").Error; err != nil {
			return err
		}
		var version int
		if err := tx.Raw("SELECT COALESCE(MAX(version),0) FROM schema_migrations").Scan(&version).Error; err != nil {
			return err
		}
		if version > Version {
			return errors.New("unsupported schema version")
		}
		for i, sql := range migrationsSQL {
			next := i + 1
			if next == 1 && version >= 1 {
				// The initial schema is never replayed on an existing database.
				continue
			}
			isNewVersion := next > version
			// Steps already recorded are replayed idempotently so a database whose version row
			// was written by a different branch numbering still receives every table and column.
			if err := execIdempotentMigration(tx, sql, isNewVersion); err != nil {
				return fmt.Errorf("migration %d: %w", next, err)
			}
			if isNewVersion {
				if err := tx.Exec("INSERT INTO schema_migrations(version) VALUES (?)", next).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func execIdempotentMigration(tx *gorm.DB, sql string, runDataUpdates bool) error {
	addedColumn := false
	for _, raw := range strings.Split(sql, ";") {
		stmt := strings.TrimSpace(raw)
		if stmt == "" {
			continue
		}
		if table, ok := parseCreateTableStatement(stmt); ok {
			if tx.Migrator().HasTable(table) {
				continue
			}
			if err := tx.Exec(stmt).Error; err != nil {
				return err
			}
			addedColumn = true
			continue
		}
		if isCreateIndexIfNotExists(stmt) {
			if err := tx.Exec(stmt).Error; err != nil {
				return err
			}
			continue
		}
		if table, col, ok := parseAddColumnStatement(stmt); ok {
			if tx.Migrator().HasColumn(table, col) {
				continue
			}
			if err := tx.Exec(stmt).Error; err != nil {
				return err
			}
			addedColumn = true
			continue
		}
		if !runDataUpdates && !addedColumn {
			continue
		}
		if err := tx.Exec(stmt).Error; err != nil {
			return err
		}
	}
	return nil
}

func stripSQLComments(stmt string) string {
	lines := strings.Split(stmt, "\n")
	kept := lines[:0]
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "--") {
			continue
		}
		kept = append(kept, l)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func parseCreateTableStatement(stmt string) (string, bool) {
	fields := strings.Fields(stripSQLComments(stmt))
	if len(fields) < 3 || !strings.EqualFold(fields[0], "CREATE") || !strings.EqualFold(fields[1], "TABLE") {
		return "", false
	}
	name := fields[2]
	if strings.EqualFold(name, "IF") && len(fields) >= 6 {
		name = fields[5]
	}
	if i := strings.Index(name, "("); i >= 0 {
		name = name[:i]
	}
	return strings.Trim(name, "\"`[]"), name != ""
}

func isCreateIndexIfNotExists(stmt string) bool {
	upper := strings.ToUpper(strings.Join(strings.Fields(stripSQLComments(stmt)), " "))
	return strings.HasPrefix(upper, "CREATE INDEX IF NOT EXISTS") || strings.HasPrefix(upper, "CREATE UNIQUE INDEX IF NOT EXISTS")
}

func parseAddColumnStatement(stmt string) (table, col string, ok bool) {
	fields := strings.Fields(stripSQLComments(stmt))
	if len(fields) < 6 {
		return "", "", false
	}
	if !strings.EqualFold(fields[0], "ALTER") ||
		!strings.EqualFold(fields[1], "TABLE") ||
		!strings.EqualFold(fields[3], "ADD") ||
		!strings.EqualFold(fields[4], "COLUMN") {
		return "", "", false
	}
	return strings.Trim(fields[2], "\"`[]"), strings.Trim(fields[5], "\"`[]"), true
}
func Ready(db *gorm.DB) bool {
	var v int
	return db.Raw("SELECT COALESCE(MAX(version),0) FROM schema_migrations").Scan(&v).Error == nil && v == Version
}
func ScopeByProject(id string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB { return db.Where("project_id = ?", id) }
}

// BusinessModels returns the migrated entities in parent-before-child order.
func BusinessModels() []interface{ TableName() string } {
	return []interface{ TableName() string }{
		User{},
		Project{},
		Paper{},
		PaperPage{},
		Annotation{},
		Note{},
		PlanningConfig{},
		CandidateTopic{},
		PlanStage{},
		PlanVersion{},
		MentorScheduleRelease{},
		StageFile{},
		Experiment{},
		ExperimentMetric{},
		StageReport{},
		Recommendation{},
		RecommendationFavorite{},
		QASession{},
		QAMessage{},
		MentorFeedback{},
		ChapterCache{},
		ModelCallLog{},
	}
}
