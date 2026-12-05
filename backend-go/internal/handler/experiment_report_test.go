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
	_, call, student, _ := setupPlanningAPI(t)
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
	srv := api.Routes()

	if res := call("GET", "/projects/proj-a/reports", "", stu, "proj-a"); res.Code != 200 {
		t.Fatalf("student report list should be available: %d %s", res.Code, res.Body)
	}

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

	// 5. Mentor sees BOTH the experimental result files on the schedule stages AND the synced experiment metrics,
	//    and can download the student's edited result file!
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

func TestStudentExperimentAndReportLifecycle(t *testing.T) {
	_, call, student, mentor := setupPlanningAPI(t)
	const project = "proj-a"
	const base = "/projects/" + project

	for _, path := range []string{"/experiments", "/reports"} {
		if res := call("GET", base+path, "", mentor, project); res.Code != 403 {
			t.Fatalf("mentor must use the shared routes for %s: %d", path, res.Code)
		}
		if res := call("GET", base+path, "", student, "proj-b"); res.Code != 403 {
			t.Fatalf("mismatched scope for %s should be forbidden: %d", path, res.Code)
		}
	}

	createExperiment := func(summary string, score float64) service.ExperimentDTO {
		t.Helper()
		body := service.ExternalArchiveMaterial{ExpCode: "E49", Title: "对照批次", Summary: summary,
			Metrics: []service.ExternalArchiveMetric{{GroupName: "基线", RecallAt10: score, RankAcc: 80, LatencyMS: 38}}}
		res := call("POST", base+"/experiments", jsonText(body), student, project)
		if res.Code != 201 {
			t.Fatalf("create experiment failed: %d %s", res.Code, res.Body)
		}
		_, out := decodeEnvelope[service.ExperimentDTO](t, res)
		return out
	}
	first := createExperiment("首次测量", 84)
	second := createExperiment("增加一个对照", 88)
	if first.VersionTag != "v1.0" || second.VersionTag != "v1.1" || first.ID == second.ID {
		t.Fatalf("expected independent, incrementing experiment versions: %+v %+v", first, second)
	}
	_, original := decodeEnvelope[service.ExperimentDTO](t, call("GET", base+"/experiments/"+first.ID, "", student, project))
	if original.Summary != first.Summary || original.Metrics[0].RecallAt10 != 84 {
		t.Fatalf("creating a new experiment should preserve the previous batch: %+v", original)
	}
	if res := call("POST", base+"/experiments/"+second.ID+"/sync", "{}", student, project); res.Code != 200 {
		t.Fatalf("publish experiment failed: %d %s", res.Code, res.Body)
	}
	_, shared := decodeEnvelope[[]service.ExperimentDTO](t, call("GET", base+"/mentor/experiments?raw=1", "", mentor, project))
	for _, exp := range shared {
		if exp.ID == first.ID {
			t.Fatal("unshared experiment should remain private")
		}
	}

	if res := call("POST", base+"/reports", `{"title":"手写报告"}`, student, project); res.Code != 201 {
		t.Fatalf("create report draft failed: %d %s", res.Code, res.Body)
	}
	if res := call("POST", base+"/reports/generate", `{"paper_ids":["pM1"]}`, student, project); res.Code != 400 {
		t.Fatalf("foreign paper should not be used to generate a report: %d %s", res.Code, res.Body)
	}
	request := service.GenerateReportInput{PaperIDs: []string{"pA"}, ExperimentIDs: []string{first.ID}}
	res := call("POST", base+"/reports/generate", jsonText(request), student, project)
	_, report := decodeEnvelope[service.StageReportDTO](t, res)
	if res.Code != 201 || report.ReviewStatus != "draft" || len(report.Citations) != 2 ||
		!report.Citations[0].Verified || !report.Citations[1].Verified ||
		len(report.BoundExpVersions) != 1 || report.BoundExpVersions[0] != "E49 v1.0" || !strings.Contains(report.ResultsMd, "84.0%") {
		t.Fatalf("expected selected paper, metrics and experiment version in draft: %d %s", res.Code, res.Body)
	}
	reportPath := base + "/reports/" + report.ID
	res = call("PUT", reportPath, `{"next_plan_md":"检查泛化 [[paper:pA:999|无效页]]"}`, student, project)
	_, revised := decodeEnvelope[service.StageReportDTO](t, res)
	if res.Code != 200 || len(revised.Citations) != 3 || revised.Citations[2].Verified {
		t.Fatalf("a draft edit must not verify a missing page: %d %s", res.Code, res.Body)
	}
	res = call("POST", reportPath+"/submit", "{}", student, project)
	_, submitted := decodeEnvelope[service.StageReportDTO](t, res)
	if res.Code != 200 || submitted.ReviewStatus != "submitted" || submitted.SubmittedAt == "" {
		t.Fatalf("submit report failed: %d %s", res.Code, res.Body)
	}
	if res := call("PUT", reportPath, `{"title":"尝试修改已提交的报告"}`, student, project); res.Code != 409 {
		t.Fatalf("submitted report must be frozen: %d %s", res.Code, res.Body)
	}
	_, mentorReports := decodeEnvelope[[]service.StageReportDTO](t, call("GET", base+"/mentor/reports", "", mentor, project))
	if len(mentorReports) != 1 || mentorReports[0].ID != report.ID || mentorReports[0].BoundExpVersions[0] != "E49 v1.0" {
		t.Fatalf("mentor should read only submitted reports with frozen bindings: %+v", mentorReports)
	}
	res = call("GET", base+"/experiments/"+first.ID, "", student, project)
	_, frozen := decodeEnvelope[service.ExperimentDTO](t, res)
	if !frozen.SyncedToMentor || frozen.Metrics[0].RecallAt10 != 84 {
		t.Fatalf("submitting the report must share its original bound batch: %+v", frozen)
	}
	res = call("POST", base+"/schedule/sync-archives", "{}", student, project)
	_, synced := decodeEnvelope[service.SyncArchivesResultDTO](t, res)
	for _, stage := range synced.Schedule.Stages {
		if stage.TaskCode == "E49" && len(stage.Deliverables) == 1 && stage.Deliverables[0].SourceExpID == second.ID {
			return
		}
	}
	t.Fatalf("normal experiment creation should be importable into schedule: %d %s", res.Code, res.Body)
}

func TestSyncArchiveMaterialsOnlySyncsCurrentExperimentVersion(t *testing.T) {
	api, call, student, mentor := setupPlanningAPI(t)
	api.Cfg.Server.Upload = t.TempDir()
	const project = "proj-a"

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
	if gotOld.SyncedToMentor {
		t.Fatalf("older experiment version %s should NOT be auto-synced to mentor", gotOld.VersionTag)
	}
	if !gotLatest.SyncedToMentor {
		t.Fatalf("latest experiment version %s should be auto-synced to mentor", gotLatest.VersionTag)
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
