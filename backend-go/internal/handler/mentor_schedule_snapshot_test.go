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
		{"release without a recorded version", saved.SyncedStagesJSON, "", "", false, false},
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
			if err := api.DB.Model(&model.MentorScheduleRelease{}).Where("project_id = ?", project).
				Updates(map[string]any{"stages_json": tc.raw, "version_tag": tc.version}).Error; err != nil {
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

func TestMentorScheduleOnlyShowsExplicitImmutableReleases(t *testing.T) {
	env := newM4TestEnv(t)
	const project = "proj-a"
	const base = "/projects/" + project
	const privateIntermediate = "Private intermediate version"
	const releasedTitle = "Explicitly shared later task"
	const privateAfterRelease = "Current unsynced draft"

	release := func() {
		t.Helper()
		resp := env.call("POST", base+"/mentor-sync", `{"sync_schedule":true}`, env.stuTok, project)
		if resp.Code != http.StatusOK {
			t.Fatalf("release failed: %d %s", resp.Code, resp.Body)
		}
	}
	inspect := func() service.MentorInspectDTO {
		t.Helper()
		resp := env.call("GET", base+"/mentor/experiments", "", env.menTok, project)
		if resp.Code != http.StatusOK {
			t.Fatalf("inspect failed: %d %s", resp.Code, resp.Body)
		}
		for _, marker := range []string{privateIntermediate, privateAfterRelease} {
			if strings.Contains(resp.Body.String(), marker) {
				t.Fatalf("unsynced draft was included in mentor state or diff: %s", resp.Body)
			}
		}
		_, value := decodeEnvelope[service.MentorInspectDTO](t, resp)
		return value
	}
	release()
	first := inspect()
	if len(first.ScheduleVersions) != 1 || first.ScheduleVersions[0].VersionTag != "v2.0" ||
		first.ScheduleVersions[0].DiffFromPrevious != nil {
		t.Fatalf("initial release exposed an earlier private save: %+v", first.ScheduleVersions)
	}
	for _, v := range []model.PlanVersion{
		{ID: "pv-private-mid", ProjectID: project, VersionTag: "v3.0", ChangeSummary: privateIntermediate, SnapshotJSON: `[{"task_code":"PRIVATE","title":"Private intermediate version"}]`, CreatedAt: model.Now()},
		{ID: "pv-publish-next", ProjectID: project, VersionTag: "v4.0", ChangeSummary: "Private internal change log", SnapshotJSON: `[]`, CreatedAt: model.Now()},
	} {
		if err := env.db.Create(&v).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := env.db.Model(&model.PlanStage{}).Where("project_id = ? AND id = ?", project, "st-e03").
		Updates(map[string]any{"title": releasedTitle, "plan_version": "v4.0"}).Error; err != nil {
		t.Fatal(err)
	}
	release()

	if err := env.db.Model(&model.PlanStage{}).Where("project_id = ? AND id = ?", project, "st-e03").
		Updates(map[string]any{"title": privateAfterRelease, "status": "done"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.db.Model(&model.PlanVersion{}).Where("id = ?", "pv-publish-next").
		Update("snapshot_json", `[{"task_code":"DRAFT","title":"Current unsynced draft"}]`).Error; err != nil {
		t.Fatal(err)
	}
	got := inspect()
	if got.CurrentVersion != "v4.0" || len(got.ScheduleVersions) != 2 ||
		got.ScheduleVersions[0].VersionTag != "v4.0" || got.ScheduleVersions[1].ID != first.ScheduleVersions[0].ID ||
		got.ScheduleVersions[0].DiffFromPrevious == nil || got.ScheduleVersions[1].DiffFromPrevious != nil {
		t.Fatalf("only explicit consecutive releases may be compared: %+v", got.ScheduleVersions)
	}
	found := false
	for _, task := range got.ScheduleVersions[0].SnapshotTasks {
		if task.StageID == "st-e03" && task.Title == releasedTitle && task.Status != "done" {
			found = true
		}
	}
	if !found || got.CompletionPct != first.CompletionPct {
		t.Fatalf("a released snapshot must be independent of subsequent live/plan-version edits: %+v", got)
	}
}

func TestMentorFileOnlySyncDoesNotReleaseSchedule(t *testing.T) {
	env := newM4TestEnv(t)
	const project = "proj-a"
	const base = "/projects/" + project
	const filesRoute = "/schedule/stages/st-e03/files"
	const sharedName = "selected-file.csv"
	const otherName = "unsynced-file.csv"
	const privateStageTitle = "Private live schedule stage"
	const privateLegacyTitle = "Unverifiable legacy schedule"

	// Older versions filled the same columns for both explicit and implicit
	// shares. Do not infer release permission from that data after upgrade.
	if err := env.db.Model(&model.Project{}).Where("id = ?", project).Updates(map[string]any{
		"schedule_synced_to_mentor": true,
		"schedule_synced_version":   "v2.0",
		"synced_stages_json":        `[{"id":"ambiguous","project_id":"proj-a","title":"Unverifiable legacy schedule"}]`,
		"completion_pct":            99,
		"current_stage_idx":         4,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.db.Model(&model.PlanStage{}).Where("id = ?", "st-e03").Update("title", privateStageTitle).Error; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{sharedName, otherName} {
		resp := env.uploadStageFile(base+filesRoute, name, "Not needed for the download", env.stuTok)
		if resp.Code != http.StatusCreated {
			t.Fatalf("file upload failed: %d %s", resp.Code, resp.Body)
		}
	}
	var picked model.StageFile
	if err := env.db.Where("project_id = ? AND file_name = ?", project, sharedName).Take(&picked).Error; err != nil {
		t.Fatal(err)
	}
	sync := env.call("POST", base+"/mentor-sync", jsonText(service.MentorSyncInput{StageFileIDs: []string{picked.ID}}), env.stuTok, project)
	_, result := decodeEnvelope[service.MentorSyncResultDTO](t, sync)
	if sync.Code != http.StatusOK || result.SyncedSchedule || result.SyncedFilesCount != 1 ||
		result.Status.Schedule.SyncedToMentor || !result.Status.Schedule.NeedsSync {
		t.Fatalf("file-only share must not release a schedule: %d %s", sync.Code, sync.Body)
	}
	var releaseCount int64
	if err := env.db.Model(&model.MentorScheduleRelease{}).Where("project_id = ?", project).Count(&releaseCount).Error; err != nil || releaseCount != 0 {
		t.Fatalf("file-only action created a release: %d, %v", releaseCount, err)
	}
	direct := env.call("GET", base+"/schedule", "", env.menTok, project)
	_, schedule := decodeEnvelope[service.ScheduleResponseDTO](t, direct)
	if direct.Code != http.StatusOK || len(schedule.Stages) != 0 || schedule.CurrentVersion != "" {
		t.Fatalf("mentor saw a schedule without permission: %d %s", direct.Code, direct.Body)
	}
	resp := env.call("GET", base+"/mentor/experiments", "", env.menTok, project)
	_, inspect := decodeEnvelope[service.MentorInspectDTO](t, resp)
	if resp.Code != http.StatusOK || len(inspect.Stages) != 0 || len(inspect.ScheduleVersions) != 0 ||
		inspect.CurrentVersion != "" || inspect.CompletionPct != 0 || len(inspect.SharedStageFiles) != 1 ||
		inspect.SharedStageFiles[0].ID != picked.ID || inspect.SharedStageFiles[0].Note != "" {
		t.Fatalf("mentor should only see the independently shared file: %d %s", resp.Code, resp.Body)
	}
	download := env.call("GET", strings.TrimPrefix(inspect.SharedStageFiles[0].FileURL, "/api/v1"), "", env.menTok, project)
	if download.Code != http.StatusOK || download.Body.String() != "stage result content" {
		t.Fatalf("mentor failed to download explicitly selected file: %d %s", download.Code, download.Body)
	}
	// The shared frontend download/preview component uses the generic deliverable route.
	generic := env.call("GET", base+"/stages/"+picked.StageID+"/deliverables/"+picked.ID+"/file", "", env.menTok, project)
	if generic.Code != http.StatusOK || generic.Body.String() != "stage result content" {
		t.Fatalf("mentor failed to fetch selected file through the common route: %d %s", generic.Code, generic.Body)
	}
	over := env.call("GET", "/mentor/overview", "", env.menTok, "")
	for _, marker := range []string{privateStageTitle, privateLegacyTitle, otherName, "Not needed for the download"} {
		if strings.Contains(resp.Body.String(), marker) || strings.Contains(over.Body.String(), marker) {
			t.Fatalf("mentor views exposed unrelated live context: %s", marker)
		}
	}
	_, overview := decodeEnvelope[service.MentorOverviewDTO](t, over)
	var found bool
	for _, row := range overview.Students {
		if row.ProjectID == project {
			found = len(row.StagesSummary) == 0 && row.CompletionPct == 0 && row.DeliverableCount == 1
		}
	}
	if over.Code != http.StatusOK || !found || !strings.Contains(over.Body.String(), sharedName) {
		t.Fatalf("overview should show file notification only, without schedule: %d %s", over.Code, over.Body)
	}
}
