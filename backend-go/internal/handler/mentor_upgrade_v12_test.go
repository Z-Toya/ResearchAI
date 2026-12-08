package handler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"
	"researchai/internal/config"
	"researchai/internal/model"
	"researchai/internal/pkg/jwt"
	"researchai/internal/service"
	"researchai/migrations"
)

func openLegacyMentorV12(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := model.Open("sqlite", filepath.Join(t.TempDir(), "legacy-v12.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	for i, sql := range []string{
		migrations.Initial, migrations.StageFiles, migrations.ReportStage, migrations.PlanningExt,
		migrations.CandidateReview, migrations.CandidateFocus, migrations.StageDeliverables,
		migrations.StageSortOrder, migrations.PlanningGuardAndScheduleDetail, migrations.SessionsFavorites,
		migrations.PaperJobs, migrations.PaperTags,
	} {
		execLegacyMentorSQL(t, db, sql)
		if i == 0 {
			execLegacyMentorSQL(t, db, "CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY)")
		}
		if err := db.Exec("INSERT INTO schema_migrations VALUES (?)", i+1).Error; err != nil {
			t.Fatal(err)
		}
	}
	fixture, err := os.ReadFile(filepath.Join("..", "..", "..", "tests", "fixtures", "mentor-sharing-v12.sql"))
	if err != nil {
		t.Fatal(err)
	}
	execLegacyMentorSQL(t, db, string(fixture))
	return db
}

func execLegacyMentorSQL(t *testing.T, db *gorm.DB, sql string) {
	t.Helper()
	for _, stmt := range strings.Split(sql, ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("apply migration or fixture SQL: %v", err)
		}
	}
}

func TestLegacyMentorSharingV12Upgrade(t *testing.T) {
	t.Run("v14 schema boundary", func(t *testing.T) {
		db := openLegacyMentorV12(t)
		execLegacyMentorSQL(t, db, migrations.IntegrationFixes)
		execLegacyMentorSQL(t, db, migrations.PaperSourceURL)
		execLegacyMentorSQL(t, db, "INSERT INTO schema_migrations VALUES (13), (14)")

		var version int
		if err := db.Raw("SELECT MAX(version) FROM schema_migrations").Scan(&version).Error; err != nil || version != 14 {
			t.Fatalf("version=%d err=%v", version, err)
		}
		var project model.Project
		if err := db.Where("id = ?", "legacy-project").Take(&project).Error; err != nil {
			t.Fatal(err)
		}
		if project.ScheduleSyncedToMentor || project.ScheduleSyncedVersion != "" || project.SyncedStagesJSON != "[]" {
			t.Fatal("v14 granted sharing without explicit legacy evidence")
		}
		var file model.StageFile
		if err := db.Where("id = ?", "legacy-file").Take(&file).Error; err != nil || file.SyncedToMentor {
			t.Fatalf("stage file not retained privately: %+v, %v", file, err)
		}
		var reports []model.StageReport
		if err := db.Where("project_id = ?", "legacy-project").Order("id").Find(&reports).Error; err != nil || len(reports) != 3 {
			t.Fatalf("legacy reports not retained: %+v, %v", reports, err)
		}
		for _, report := range reports {
			wantShared := report.ReviewStatus != "draft"
			if report.SyncedToMentor != wantShared || (wantShared && (report.SyncedAt == nil || report.SubmittedAt == nil || *report.SyncedAt != *report.SubmittedAt)) {
				t.Fatalf("invalid report backfill: %+v", report)
			}
		}
	})

	t.Run("current API visibility", func(t *testing.T) {
		db := openLegacyMentorV12(t)
		for range 2 {
			if err := model.Migrate(db); err != nil {
				t.Fatal(err)
			}
		}
		if !model.Ready(db) {
			t.Fatal("database not upgraded")
		}
		var cfg config.Config
		cfg.Profile = "local"
		cfg.Auth.Secret = strings.Repeat("x", 40)
		cfg.Server.Upload = t.TempDir()
		routes := New(db, cfg).Routes()
		const projectPath = "/api/v1/projects/legacy-project"
		call := func(method, path, actor, body string) *httptest.ResponseRecorder {
			t.Helper()
			token, err := jwt.Issue(actor, cfg.Auth.Secret)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(method, projectPath+path, strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()
			routes.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("%s %s as %s: %d %s", method, path, actor, rr.Code, rr.Body.String())
			}
			return rr
		}

		m := call("GET", "/mentor/experiments", "legacy-mentor", "")
		_, inspection := decodeEnvelope[service.MentorInspectDTO](t, m)
		if len(inspection.Stages) != 0 || inspection.CurrentVersion != "" || len(inspection.ScheduleVersions) != 0 {
			t.Fatal("upgrade silently shared legacy schedule or history")
		}
		reportTitles := map[string]bool{}
		for _, report := range inspection.Reports {
			reportTitles[report.Title] = true
		}
		if len(reportTitles) != 2 || !reportTitles["Legacy submitted report"] || !reportTitles["Legacy reviewed report"] {
			t.Fatalf("reports visible to migrated mentor: %v", reportTitles)
		}

		const files = "/schedule/stages/legacy-stage/files"
		if rr := call("GET", files, "legacy-mentor", ""); strings.Contains(rr.Body.String(), "legacy.txt") {
			t.Fatal("upgrade silently shared a legacy stage file")
		}
		if rr := call("GET", files, "legacy-student", ""); !strings.Contains(rr.Body.String(), "legacy.txt") {
			t.Fatal("student lost existing stage file")
		}
		if rr := call("GET", "/schedule", "legacy-student", ""); !strings.Contains(rr.Body.String(), "Legacy schedule content") {
			t.Fatal("student lost existing schedule")
		}

		call("POST", "/mentor-sync", "legacy-student", `{"sync_schedule":true}`)
		m = call("GET", "/mentor/experiments", "legacy-mentor", "")
		_, inspection = decodeEnvelope[service.MentorInspectDTO](t, m)
		if len(inspection.Stages) != 1 || inspection.Stages[0].Title != "Legacy schedule content" {
			t.Fatal("explicit re-share did not publish the migrated schedule")
		}
	})
}
