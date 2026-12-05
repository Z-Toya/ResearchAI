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

const Version = 7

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
		if version == 0 {
			for _, s := range strings.Split(migrations.Initial, ";") {
				if strings.TrimSpace(s) != "" {
					if err := tx.Exec(s).Error; err != nil {
						return fmt.Errorf("migration v1: %w", err)
					}
				}
			}
			return tx.Exec("INSERT INTO schema_migrations(version) VALUES (?)", Version).Error
		}
		if version < 1 || version > Version {
			return errors.New("unsupported schema version")
		}
		for i, sql := range []string{migrations.PlanningExt, migrations.CandidateReview, migrations.CandidateFocus, migrations.StageDeliverables, migrations.StageSortOrder, migrations.PlanningGuardAndScheduleDetail} {
			next := i + 2
			isNewVersion := next > version
			if err := execIdempotentMigration(tx, sql, isNewVersion); err != nil {
				return fmt.Errorf("migration v%d: %w", next, err)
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

func parseAddColumnStatement(stmt string) (table, col string, ok bool) {
	fields := strings.Fields(stmt)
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
		Experiment{},
		ExperimentMetric{},
		StageReport{},
		Recommendation{},
		QASession{},
		QAMessage{},
		MentorFeedback{},
		ChapterCache{},
		ModelCallLog{},
	}
}
