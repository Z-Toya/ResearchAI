package handler

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"researchai/internal/model"
	"researchai/internal/service"
)

func TestArchiveImportRejectsChangesToAnExistingVersion(t *testing.T) {
	api, call, student, _ := setupPlanningAPI(t)
	api.Cfg.Server.Upload = t.TempDir()
	const path = "/projects/proj-a/schedule/sync-archives"
	material := service.ExternalArchiveMaterial{
		ExpCode: "E47", VersionTag: "v1.0", Title: "归档版本核对", Summary: "原始结果",
		Metrics: []service.ExternalArchiveMetric{{GroupName: "基线", RecallAt10: 80, LatencyMS: 20}},
	}
	post := func() *httptest.ResponseRecorder {
		return call("POST", path, jsonText(service.SyncArchivesInput{Materials: []service.ExternalArchiveMaterial{material}}), student, "proj-a")
	}
	first := post()
	_, saved := decodeEnvelope[service.SyncArchivesResultDTO](t, first)
	if first.Code != 200 || saved.SyncedCount == 0 {
		t.Fatalf("initial import failed: %d %s", first.Code, first.Body)
	}
	second := post()
	_, repeated := decodeEnvelope[service.SyncArchivesResultDTO](t, second)
	if second.Code != 200 || repeated.SyncedCount != 0 || repeated.Schedule.CurrentVersion != saved.Schedule.CurrentVersion {
		t.Fatalf("identical replay changed the schedule: %d %s", second.Code, second.Body)
	}
	material.Summary = "改写批次摘要"
	if res := post(); res.Code != 409 {
		t.Fatalf("same version with new summary must conflict: %d %s", res.Code, res.Body)
	}
	material.Summary = "原始结果"
	material.Metrics[0].RecallAt10 = 88
	if res := post(); res.Code != 409 {
		t.Fatalf("same version with new metrics must conflict: %d %s", res.Code, res.Body)
	}
	_, current := decodeEnvelope[service.ArchiveMaterialsSummaryDTO](t, call("GET", "/projects/proj-a/schedule/archive-materials", "", student, "proj-a"))
	for _, item := range current.Items {
		if item.ExpCode == "E47" && item.Summary == "原始结果" && len(item.Metrics) == 1 && item.Metrics[0].RecallAt10 == 80 {
			return
		}
	}
	t.Fatalf("conflicts must preserve the original material: %+v", current)
}

func TestArchiveMaterialSyncEditableScheduleAndMentorVisibility(t *testing.T) {
	api, call, stu, mentor := setupPlanningAPI(t)
	api.Cfg.Server.Upload = t.TempDir()
	srv := api.Routes()

	// 2. Inspect materials submitted in Experiment Archives (seeded E01 v1.0 & E02 v2.1).
	rInspArch := call("GET", "/projects/proj-a/schedule/archive-materials", "", stu, "proj-a")
	if rInspArch.Code != 200 {
		t.Fatalf("GET schedule/archive-materials failed: %d %s", rInspArch.Code, rInspArch.Body)
	}
	_, archSummary := decodeEnvelope[service.ArchiveMaterialsSummaryDTO](t, rInspArch)
	if archSummary.TotalArchives < 2 || len(archSummary.Items) < 2 {
		t.Fatalf("expected seeded archive materials to be detected, got %+v", archSummary)
	}

	// 3. Sync archive materials into schedule (including a newly submitted E03 archive material):
	//    verifies automatic completion determination ("done") + automatic result file entry into schedule!
	rSync := call("POST", "/projects/proj-a/schedule/sync-archives", jsonText(service.SyncArchivesInput{
		Materials: []service.ExternalArchiveMaterial{
			{
				ExpCode:        "E03",
				VersionTag:     "v1.0",
				Title:          "单变量门控消融对照实验",
				EnvParams:      "RTX 4090 × 1 · 半精度",
				DatasetVersion: "中文检索评测集 v1.2",
				Summary:        "单独引入分差门控后复杂题召回率达 86.2%，平均耗时降至 38ms",
				Metrics: []service.ExternalArchiveMetric{
					{GroupName: "无门控基线", RecallAt10: 81.0, RankAcc: 72.5, LatencyMS: 64.0, RemarkTag: "Baseline", IsOurs: false},
					{GroupName: "分差门控（本方案）", RecallAt10: 86.2, RankAcc: 78.4, LatencyMS: 38.0, RemarkTag: "Ours", IsOurs: true},
				},
			},
		},
	}), stu, "proj-a")
	if rSync.Code != 200 {
		t.Fatalf("POST schedule/sync-archives failed: %d %s", rSync.Code, rSync.Body)
	}
	_, syncRes := decodeEnvelope[service.SyncArchivesResultDTO](t, rSync)
	if syncRes.SyncedCount < 3 {
		t.Fatalf("expected >= 3 archive items synced into schedule, got %+v", syncRes)
	}

	var e03Stage service.PlanStageDTO
	for _, st := range syncRes.Schedule.Stages {
		if st.TaskCode == "E03" {
			e03Stage = st
			break
		}
	}
	if e03Stage.Status != "done" || len(e03Stage.Deliverables) == 0 {
		t.Fatalf("expected E03 determined as done with auto-imported result file, got %+v", e03Stage)
	}
	autoDeliv := e03Stage.Deliverables[0]
	if autoDeliv.SourceType != "archive" || !strings.Contains(autoDeliv.Filename, "E03_v1.0") {
		t.Fatalf("unexpected auto-imported archive deliverable: %+v", autoDeliv)
	}

	// 4. Student can modify BOTH the auto-imported result file (note + content) AND the completed schedule stage!
	editedNote := "经人工复核确认：分差门控单变量消融已完成，耗时稳定在 38ms"
	editedMd := "# E03 v1.0 人工修订版实验结果\n\n- 召回率：86.2%\n- 响应耗时：38.0 ms（满足单卡实时目标）\n"
	rEditDeliv := call(
		"PUT",
		"/projects/proj-a/stages/"+e03Stage.ID+"/deliverables/"+autoDeliv.ID,
		jsonText(service.UpdateDeliverableInput{
			Note:    &editedNote,
			Content: &editedMd,
		}),
		stu,
		"proj-a",
	)
	if rEditDeliv.Code != 200 {
		t.Fatalf("PUT deliverable edit failed: %d %s", rEditDeliv.Code, rEditDeliv.Body)
	}

	// Also upload an extra custom attachment file on E03.
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("file", "E03_ablation_curve.csv")
	_, _ = fw.Write([]byte("threshold,recall,latency_ms\n0.15,86.2,38.0\n"))
	_ = mw.WriteField("note", "阈值敏感度原始 CSV 数据")
	_ = mw.Close()
	upReq := httptest.NewRequest("POST", "/api/v1/projects/proj-a/stages/"+e03Stage.ID+"/deliverables", &mpBuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("Authorization", "Bearer "+stu)
	upReq.Header.Set("X-Project-ID", "proj-a")
	upRR := httptest.NewRecorder()
	srv.ServeHTTP(upRR, upReq)
	if upRR.Code != 201 {
		t.Fatalf("supplement deliverable upload failed: %d %s", upRR.Code, upRR.Body.String())
	}

	// Unlock & modify completed stage E03 fields in schedule.
	stagesToEdit := append([]service.PlanStageDTO(nil), syncRes.Schedule.Stages...)
	for i := range stagesToEdit {
		if stagesToEdit[i].ID == e03Stage.ID {
			stagesToEdit[i].Deliverable = "E03 单变量消融对照表与 CSV 曲线（已人工修订）"
		}
	}
	rEditSched := call("PUT", "/projects/proj-a/schedule", jsonText(service.UpdateScheduleInput{
		BaseVersion:   syncRes.Schedule.CurrentVersion,
		ChangeSummary: "人工微调实验档案自动入排期后的交付物描述",
		ResetLocked:   true,
		Stages:        stagesToEdit,
	}), stu, "proj-a")
	if rEditSched.Code != 200 {
		t.Fatalf("PUT unlocked schedule failed: %d %s", rEditSched.Code, rEditSched.Body)
	}
	_, revised := decodeEnvelope[service.ScheduleResponseDTO](t, rEditSched)

	// Reading the same experiment versions again preserves both the file and the edited task.
	rReplay := call("POST", "/projects/proj-a/schedule/sync-archives", `{}`, stu, "proj-a")
	_, replay := decodeEnvelope[service.SyncArchivesResultDTO](t, rReplay)
	if rReplay.Code != 200 || replay.SyncedCount != 0 || replay.ArchiveStatus.PendingSyncCount != 0 || replay.Schedule.CurrentVersion != revised.CurrentVersion {
		t.Fatalf("replay should be an unchanged schedule: %d %s", rReplay.Code, rReplay.Body)
	}
	for _, stage := range replay.Schedule.Stages {
		if stage.ID == e03Stage.ID && (!strings.Contains(stage.Deliverable, "已人工修订") || len(stage.Deliverables) != 2) {
			t.Fatalf("replay changed manually revised task: %+v", stage)
		}
	}

	rNewVersion := call("POST", "/projects/proj-a/schedule/sync-archives", jsonText(service.SyncArchivesInput{
		Materials: []service.ExternalArchiveMaterial{{ExpCode: "E03", VersionTag: "v1.1", Title: "新增复现实验批次", Summary: "复核单变量实验结果"}},
	}), stu, "proj-a")
	_, newVersion := decodeEnvelope[service.SyncArchivesResultDTO](t, rNewVersion)
	if rNewVersion.Code != 200 || newVersion.SyncedCount != 1 || newVersion.Schedule.CurrentVersion == replay.Schedule.CurrentVersion {
		t.Fatalf("new experiment version should add exactly one new material: %d %s", rNewVersion.Code, rNewVersion.Body)
	}
	for _, stage := range newVersion.Schedule.Stages {
		if stage.ID == e03Stage.ID && len(stage.Deliverables) != 3 {
			t.Fatalf("expected the previous results and the new result to coexist: %+v", stage.Deliverables)
		}
	}

	// Upload a #9 stage_files attachment on E03 and verify it bridges into MentorInspect while unsynced E03 archive stays hidden.
	var sfBuf bytes.Buffer
	sfW := multipart.NewWriter(&sfBuf)
	sfPart, _ := sfW.CreateFormFile("file", "E03_stage_archive_chart.pdf")
	_, _ = sfPart.Write([]byte("%PDF-1.4\nmock stage archive pdf\n"))
	_ = sfW.WriteField("note", "阶段归档页直接上传的补充 PDF")
	_ = sfW.Close()
	sfReq := httptest.NewRequest("POST", "/api/v1/projects/proj-a/schedule/stages/"+e03Stage.ID+"/files", &sfBuf)
	sfReq.Header.Set("Content-Type", sfW.FormDataContentType())
	sfReq.Header.Set("Authorization", "Bearer "+stu)
	sfReq.Header.Set("X-Project-ID", "proj-a")
	sfRR := httptest.NewRecorder()
	srv.ServeHTTP(sfRR, sfReq)
	if sfRR.Code != 201 {
		t.Fatalf("POST stage_files failed: %d %s", sfRR.Code, sfRR.Body.String())
	}

	_, sfCreated := decodeEnvelope[model.StageFile](t, sfRR)

	// 5. Entering schedule or archiving stage_files does NOT auto-share unsynced E03 or unsynced stage_files with mentor!
	dlBeforeSyncReq := httptest.NewRequest("GET", autoDeliv.FileURL, nil)
	dlBeforeSyncReq.Header.Set("Authorization", "Bearer "+mentor)
	dlBeforeSyncReq.Header.Set("X-Project-ID", "proj-a")
	dlBeforeSyncRR := httptest.NewRecorder()
	srv.ServeHTTP(dlBeforeSyncRR, dlBeforeSyncReq)
	if dlBeforeSyncRR.Code != 404 {
		t.Fatalf("mentor must NOT download unsynced archive deliverable (%d): %q", dlBeforeSyncRR.Code, dlBeforeSyncRR.Body.String())
	}
	_, mInspBefore := decodeEnvelope[service.MentorInspectDTO](t, call("GET", "/projects/proj-a/mentor/experiments", "", mentor, "proj-a"))
	for _, st := range mInspBefore.Stages {
		if st.TaskCode == "E03" {
			for _, d := range st.Deliverables {
				if d.SourceType == "archive" || d.Filename == "E03_stage_archive_chart.pdf" {
					t.Fatalf("unsynced deliverable leaked to mentor inspect before explicit upload: %+v", d)
				}
			}
		}
	}

	// Once student explicitly selects and uploads schedule, stage_files, deliverables, and E03 experiment to mentor, mentor can inspect & download them!
	_, syncStatusBefore := decodeEnvelope[service.MentorSyncOverviewDTO](t, call("GET", "/projects/proj-a/mentor-sync", "", stu, "proj-a"))
	delivIDs := make([]string, 0, len(syncStatusBefore.StageFiles))
	for _, item := range syncStatusBefore.StageFiles {
		if item.SourceKind == "deliverable" {
			delivIDs = append(delivIDs, item.ID)
		}
	}
	if rMentorSync := call("POST", "/projects/proj-a/mentor-sync", jsonText(service.MentorSyncInput{
		SyncSchedule:   true,
		StageFileIDs:   []string{sfCreated.ID},
		DeliverableIDs: delivIDs,
		ExperimentIDs:  []string{autoDeliv.SourceExpID},
	}), stu, "proj-a"); rMentorSync.Code != 200 {
		t.Fatalf("POST /projects/proj-a/mentor-sync failed: %d %s", rMentorSync.Code, rMentorSync.Body)
	}

	dlReq := httptest.NewRequest("GET", autoDeliv.FileURL, nil)
	dlReq.Header.Set("Authorization", "Bearer "+mentor)
	dlReq.Header.Set("X-Project-ID", "proj-a")
	dlRR := httptest.NewRecorder()
	srv.ServeHTTP(dlRR, dlReq)
	if dlRR.Code != 200 || dlRR.Body.String() != editedMd {
		t.Fatalf("mentor download of edited archive result failed (%d): %q", dlRR.Code, dlRR.Body.String())
	}

	_, mOv := decodeEnvelope[service.MentorOverviewDTO](t, call("GET", "/mentor/overview", "", mentor, ""))
	foundStudent := false
	for _, s := range mOv.Students {
		if s.ProjectID == "proj-a" && s.DeliverableCount >= 4 {
			foundStudent = true
		}
	}
	if !foundStudent {
		t.Fatalf("mentor overview missing synced experimental deliverables count: %+v", mOv.Students)
	}

	_, mInsp := decodeEnvelope[service.MentorInspectDTO](t, call("GET", "/projects/proj-a/mentor/experiments", "", mentor, "proj-a"))
	foundE03Exp := false
	for _, e := range mInsp.Experiments {
		if e.ExpCode == "E03" && e.SyncedToMentor {
			foundE03Exp = true
		}
	}
	if !foundE03Exp {
		t.Fatalf("mentor inspect missing synced E03 experimental achievement: %+v", mInsp.Experiments)
	}
}

func TestSyncArchiveMaterialsOnlySyncsCurrentExperimentVersion(t *testing.T) {
	api, call, student, mentor := setupPlanningAPI(t)
	api.Cfg.Server.Upload = t.TempDir()
	const project = "proj-a"

	if rr := call("POST", "/projects/"+project+"/mentor-sync", `{"sync_schedule":true}`, student, project); rr.Code != 200 {
		t.Fatalf("could not share the schedule baseline: %d %s", rr.Code, rr.Body)
	}

	oldExp := model.Experiment{
		ID:             "exp-e55-v10",
		ProjectID:      project,
		ExpCode:        "E55",
		VersionTag:     "v1.0",
		Title:          "旧版本草稿实验",
		Summary:        "不应随自动入排期同步给导师的旧版本",
		SyncedToMentor: false,
	}
	latestExp := model.Experiment{
		ID:             "exp-e55-v11",
		ProjectID:      project,
		ExpCode:        "E55",
		VersionTag:     "v1.1",
		Title:          "当前版本正式实验",
		Summary:        "应随自动入排期同步给导师的当前版本",
		SyncedToMentor: false,
	}
	for _, exp := range []model.Experiment{oldExp, latestExp} {
		if err := api.DB.Create(&exp).Error; err != nil {
			t.Fatal(err)
		}
	}

	metricValue := 97.3
	if err := api.DB.Create(&model.ExperimentMetric{
		ID: "metric-e55-v11", ProjectID: project, ExperimentID: latestExp.ID,
		GroupName: "主实验", RecallAt10: &metricValue,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// Default sync-archives ({}) enters schedule WITHOUT sharing with mentor ("入排期不等于分享").
	res := call("POST", "/projects/"+project+"/schedule/sync-archives", "{}", student, project)
	if res.Code != 200 {
		t.Fatalf("sync-archives failed: %d %s", res.Code, res.Body)
	}

	var gotOld, gotLatest model.Experiment
	if err := api.DB.Where("id = ?", oldExp.ID).Take(&gotOld).Error; err != nil {
		t.Fatal(err)
	}
	if err := api.DB.Where("id = ?", latestExp.ID).Take(&gotLatest).Error; err != nil {
		t.Fatal(err)
	}
	if gotOld.SyncedToMentor || gotLatest.SyncedToMentor {
		t.Fatalf("default sync-archives must NOT share unsynced experiments with mentor: old=%v latest=%v", gotOld.SyncedToMentor, gotLatest.SyncedToMentor)
	}
	_, mOvBefore := decodeEnvelope[service.MentorOverviewDTO](t, call("GET", "/mentor/overview", "", mentor, ""))
	for _, n := range mOvBefore.Notifications {
		if strings.Contains(n.Title, "E55") || strings.Contains(n.Detail, "E55") {
			t.Fatalf("unsynced E55 archive summary leaked into mentor overview notifications: %+v", n)
		}
	}
	_, mSchedBefore := decodeEnvelope[service.ScheduleResponseDTO](t, call("GET", "/projects/"+project+"/schedule", "", mentor, project))
	for _, st := range mSchedBefore.Stages {
		if st.TaskCode == "E55" && (len(st.Deliverables) > 0 || strings.Contains(st.ProgressNote, "正式实验")) {
			t.Fatalf("unsynced E55 deliverable/note leaked on mentor GET /schedule: %+v", st)
		}
	}

	const metricText = "97.3%"
	studentHistory := call("GET", "/projects/"+project+"/schedule/versions", "", student, project)
	if studentHistory.Code != 200 || !strings.Contains(studentHistory.Body.String(), latestExp.Summary) ||
		!strings.Contains(studentHistory.Body.String(), metricText) {
		t.Fatalf("student history should retain the private experiment summary and metric: %d %s", studentHistory.Code, studentHistory.Body)
	}
	// Until another explicit schedule release, mentor history shows only the initial release.
	inspectPath := "/projects/" + project + "/mentor/experiments"
	mentorBefore := call("GET", inspectPath, "", mentor, project)
	_, privateInspect := decodeEnvelope[service.MentorInspectDTO](t, mentorBefore)
	if mentorBefore.Code != 200 || len(privateInspect.ScheduleVersions) != 1 ||
		privateInspect.ScheduleVersions[0].DiffFromPrevious != nil ||
		strings.Contains(mentorBefore.Body.String(), latestExp.Summary) ||
		strings.Contains(mentorBefore.Body.String(), metricText) {
		t.Fatalf("mentor history and differences must hide the private summary and metrics: %d %s", mentorBefore.Code, mentorBefore.Body)
	}

	// Explicit auto_sync_mentor=true shares ONLY the current version (v1.1), keeping v1.0 private.
	resExplicit := call("POST", "/projects/"+project+"/schedule/sync-archives", `{"auto_sync_mentor":true}`, student, project)
	if resExplicit.Code != 200 {
		t.Fatalf("explicit sync-archives failed: %d %s", resExplicit.Code, resExplicit.Body)
	}
	if err := api.DB.Where("id = ?", oldExp.ID).Take(&gotOld).Error; err != nil {
		t.Fatal(err)
	}
	if err := api.DB.Where("id = ?", latestExp.ID).Take(&gotLatest).Error; err != nil {
		t.Fatal(err)
	}
	if gotOld.SyncedToMentor {
		t.Fatalf("older experiment version %s should NOT be auto-synced to mentor", gotOld.VersionTag)
	}
	if !gotLatest.SyncedToMentor {
		t.Fatalf("latest experiment version %s should be synced when auto_sync_mentor=true", gotLatest.VersionTag)
	}

	mentorAfter := call("GET", inspectPath, "", mentor, project)
	_, sharedInspect := decodeEnvelope[service.MentorInspectDTO](t, mentorAfter)
	if mentorAfter.Code != 200 || sharedInspect.CurrentVersion != privateInspect.CurrentVersion ||
		len(sharedInspect.ScheduleVersions) != 1 || sharedInspect.ScheduleVersions[0].ID != privateInspect.ScheduleVersions[0].ID {
		t.Fatalf("archive-only action must not publish a schedule release: %d %s", mentorAfter.Code, mentorAfter.Body)
	}
	foundStandaloneArchive := false
	for _, file := range sharedInspect.SharedStageFiles {
		if file.SourceType == "archive" && strings.Contains(file.Filename, "E55_v1.1") {
			foundStandaloneArchive = true
			result := call("GET", strings.TrimPrefix(file.FileURL, "/api/v1"), "", mentor, project)
			if result.Code != 200 {
				t.Fatalf("shared archive is not downloadable: %d %s", result.Code, result.Body)
			}
		}
	}
	if !foundStandaloneArchive {
		t.Fatalf("shared archive not listed independently of the schedule: %+v", sharedInspect.SharedStageFiles)
	}
	if rr := call("POST", "/projects/"+project+"/mentor-sync", `{"sync_schedule":true}`, student, project); rr.Code != 200 {
		t.Fatalf("explicit schedule release failed: %d %s", rr.Code, rr.Body)
	}
	mentorAfter = call("GET", inspectPath, "", mentor, project)
	_, sharedInspect = decodeEnvelope[service.MentorInspectDTO](t, mentorAfter)
	foundSharedNote := false
	for _, version := range sharedInspect.ScheduleVersions {
		for _, task := range version.SnapshotTasks {
			if task.TaskCode == latestExp.ExpCode && task.ProgressNote != nil &&
				strings.Contains(*task.ProgressNote, latestExp.Summary) &&
				strings.Contains(*task.ProgressNote, metricText) {
				foundSharedNote = true
			}
		}
	}
	if mentorAfter.Code != 200 || !foundSharedNote {
		t.Fatalf("mentor history should show the experiment summary after sharing: %d %s", mentorAfter.Code, mentorAfter.Body)
	}

	_, shared := decodeEnvelope[[]service.ExperimentDTO](t, call("GET", "/projects/"+project+"/mentor/experiments?raw=1", "", mentor, project))
	foundLatest := false
	for _, exp := range shared {
		if exp.ID == oldExp.ID {
			t.Fatalf("older unsynced version %s leaked to mentor: %+v", oldExp.ID, exp)
		}
		if exp.ID == latestExp.ID {
			foundLatest = true
		}
	}
	if !foundLatest {
		t.Fatalf("latest synced version %s missing from mentor experiments: %+v", latestExp.ID, shared)
	}
}
