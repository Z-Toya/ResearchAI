package handler

import (
	"net/http"
	"researchai/internal/model"
	"researchai/internal/service"
	"strings"
	"testing"
)

func TestMentorScheduleSnapshotDoesNotExposeLiveStages(t *testing.T) {
	api, call, token := setupMember5API(t, "mock")
	student, mentor := token("student_lin"), token("mentor_zhu")
	const project = "proj-a"
	const route = "/projects/" + project
	const private = "LOCAL DRAFT STAGE"
	const syncedFile = "newly-synced.txt"
	const unsyncedFile = "student-draft.txt"

	// Start from a legitimate explicit sync, then make private draft changes.
	syncResponse := call("POST", route+"/mentor-sync", `{"sync_schedule":true}`, student, project)
	if syncResponse.Code != http.StatusOK {
		t.Fatalf("valid schedule sync failed: %d %s", syncResponse.Code, syncResponse.Body)
	}
	var saved model.Project
	if err := api.DB.Where("id = ?", project).Take(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.ScheduleSyncedVersion != "v2.0" {
		t.Fatalf("fixture should have synced v2.0, got %q", saved.ScheduleSyncedVersion)
	}
	got := call("GET", route+"/schedule", "", mentor, project)
	if got.Code != http.StatusOK {
		t.Fatalf("mentor read failed: %d %s", got.Code, got.Body)
	}
	_, synced := decodeEnvelope[service.ScheduleResponseDTO](t, got)
	if len(synced.Stages) == 0 {
		t.Fatal("legitimate schedule sync published no stages")
	}
	originalStage := synced.Stages[0]

	if err := api.DB.Model(&model.PlanStage{}).Where("id = ?", originalStage.ID).
		Updates(map[string]any{
			"title":             private,
			"plan_version":      "v3.0",
			"deliverables_json": `[{"id":"visible","filename":"` + syncedFile + `","synced_to_mentor":true},{"id":"private","filename":"` + unsyncedFile + `","synced_to_mentor":false}]`,
		}).Error; err != nil {
		t.Fatal(err)
	}
	if err := api.DB.Create(&model.PlanVersion{
		ID: "pv-private-draft", ProjectID: project, VersionTag: "v3.0", ChangeSummary: private,
		SnapshotJSON: `[{"task_code":"E01","title":"` + private + `"}]`, CreatedAt: model.Now(),
	}).Error; err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, raw, version, wantVersion string
		wantStages, wantHistory         bool
	}{
		{"known snapshot with old shared version", saved.SyncedStagesJSON, "v2.0", "v2.0", true, true},
		{"known snapshot with no recorded version", saved.SyncedStagesJSON, "", "", true, false},
		{"explicit empty snapshot", " [ ] ", "v2.0", "v2.0", false, true},
		{"empty snapshot without recorded version", "[]", "", "", false, false},
		{"missing snapshot", "", "v2.0", "", false, false},
		{"null snapshot", "null", "v2.0", "", false, false},
		{"truncated snapshot", `[{"id":"partial"}`, "v2.0", "", false, false},
		{"non-array snapshot", `{"stages":[]}`, "v2.0", "", false, false},
		{"null stage in snapshot", `[null]`, "v2.0", "", false, false},
		{"foreign stage in snapshot", `[{"id":"unrelated","project_id":"proj-b"}]`, "v2.0", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := api.DB.Model(&model.Project{}).Where("id = ?", project).
				Updates(map[string]any{"synced_stages_json": tc.raw, "schedule_synced_version": tc.version}).Error; err != nil {
				t.Fatal(err)
			}
			schedule := call("GET", route+"/schedule", "", mentor, project)
			inspect := call("GET", route+"/mentor/experiments", "", mentor, project)
			overview := call("GET", "/mentor/overview", "", mentor, "")
			for _, r := range []struct {
				name string
				code int
				body string
			}{
				{"schedule", schedule.Code, schedule.Body.String()},
				{"inspect", inspect.Code, inspect.Body.String()},
				{"overview", overview.Code, overview.Body.String()},
			} {
				if r.code != http.StatusOK || strings.Contains(r.body, private) || strings.Contains(r.body, unsyncedFile) {
					t.Fatalf("%s: mentor response displayed private state or failed: %d %s", r.name, r.code, r.body)
				}
			}

			_, gotSchedule := decodeEnvelope[service.ScheduleResponseDTO](t, schedule)
			_, gotInspect := decodeEnvelope[service.MentorInspectDTO](t, inspect)
			_, gotOverview := decodeEnvelope[service.MentorOverviewDTO](t, overview)
			if gotSchedule.CurrentVersion != tc.wantVersion || gotInspect.CurrentVersion != tc.wantVersion ||
				gotSchedule.Stages == nil || gotInspect.Stages == nil {
				t.Fatalf("incorrect version/array shape: schedule=%+v, inspect=%+v", gotSchedule, gotInspect)
			}
			if (len(gotInspect.ScheduleVersions) != 0) != tc.wantHistory {
				t.Fatalf("incorrect history visibility: %+v", gotInspect.ScheduleVersions)
			}
			for _, version := range gotInspect.ScheduleVersions {
				if version.VersionTag == "v3.0" {
					t.Fatal("student's current private version was returned")
				}
			}
			for _, stages := range [][]service.PlanStageDTO{gotSchedule.Stages, gotInspect.Stages} {
				if tc.wantStages {
					if len(stages) != len(synced.Stages) || stages[0].Title != originalStage.Title ||
						len(stages[0].Deliverables) != 1 || stages[0].Deliverables[0].Filename != syncedFile {
						t.Fatalf("shared snapshot or new shared deliverable lost: %+v", stages)
					}
				} else if len(stages) != 0 {
					t.Fatalf("empty or invalid snapshot returned stages: %+v", stages)
				}
			}
			found := false
			for _, row := range gotOverview.Students {
				if row.ProjectID != project {
					continue
				}
				found = true
				if (len(row.StagesSummary) != 0) != tc.wantStages {
					t.Fatalf("mentor overview returned incorrect stage visibility: %+v", row.StagesSummary)
				}
				if tc.wantStages && (row.StagesSummary[0].Title != originalStage.Title ||
					len(row.StagesSummary[0].Deliverables) != 1 || row.StagesSummary[0].Deliverables[0].Filename != syncedFile) {
					t.Fatalf("mentor overview lost shared snapshot or deliverable: %+v", row.StagesSummary[0])
				}
			}
			if !found {
				t.Fatal("test project missing from mentor overview")
			}
		})
	}

	studentSchedule := call("GET", route+"/schedule", "", student, project)
	_, gotStudent := decodeEnvelope[service.ScheduleResponseDTO](t, studentSchedule)
	if studentSchedule.Code != http.StatusOK || gotStudent.CurrentVersion != "v3.0" ||
		!strings.Contains(studentSchedule.Body.String(), private) || !strings.Contains(studentSchedule.Body.String(), unsyncedFile) {
		t.Fatalf("student lost access to own work: %d %s", studentSchedule.Code, studentSchedule.Body)
	}
}

func TestMentorScheduleSyncStoresAnEmptyArray(t *testing.T) {
	api, _, _ := setupMember5API(t, "mock")
	const emptyProject = "empty-snapshot-test"
	if err := api.DB.Exec(`INSERT INTO projects (id, code, student_id, mentor_id, name)
	    SELECT ?, 'EMPTY', student_id, mentor_id, 'Empty schedule project' FROM projects WHERE id = 'proj-a'`, emptyProject).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := api.scheduleSvc().SyncProgressToMentor(t.Context(), emptyProject, service.MentorSyncInput{SyncSchedule: true}); err != nil {
		t.Fatal(err)
	}
	var got model.Project
	if err := api.DB.Where("id = ?", emptyProject).Take(&got).Error; err != nil {
		t.Fatal(err)
	}
	if !got.ScheduleSyncedToMentor || got.SyncedStagesJSON != "[]" {
		t.Fatalf("explicitly synced empty schedule should be stored as []: synced=%t snapshot=%s", got.ScheduleSyncedToMentor, got.SyncedStagesJSON)
	}
}
