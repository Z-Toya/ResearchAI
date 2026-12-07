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

func TestEvidenceLinksInheritanceVersionDiffAndMentorAcceptance(t *testing.T) {
	api, call, student, mentor := setupPlanningAPI(t)
	_ = api

	const project = "proj-a"

	// Establish an explicitly shared baseline; lower-numbered private saves are
	// never treated as previously shared by the version-diff view.
	if rr := call("POST", "/projects/"+project+"/mentor-sync", `{"sync_schedule":true}`, student, project); rr.Code != 200 {
		t.Fatalf("could not share the schedule baseline: %d %s", rr.Code, rr.Body)
	}

	// 1. Candidate generation produces evidence_links anchored to real library paper_pages + verifiable experiment specs.
	candRes := call("POST", "/projects/"+project+"/planning/candidates/generate", jsonText(map[string]any{
		"prompt": "紧扣文献库论文B和论文A，设计单卡 RTX 4090 低延迟检索重排序研究方向",
		"count":  2,
		"mode":   "job",
	}), student, project)
	if candRes.Code != 201 {
		t.Fatalf("generate candidates failed: %d %s", candRes.Code, candRes.Body)
	}
	_, candData := decodeEnvelope[service.GenerateCandidatesResult](t, candRes)
	if candData.Meta.LiteratureGuard == nil || len(candData.Items) == 0 {
		t.Fatalf("missing guard or candidates: %+v", candData)
	}
	first := candData.Items[0]
	if len(first.BaselineMethods) == 0 || len(first.PrimaryMetrics) == 0 || len(first.RequiredDatasets) == 0 ||
		strings.TrimSpace(first.RequiredCompute) == "" || strings.TrimSpace(first.QuickCheckPassCriteria) == "" {
		t.Fatalf("expected verifiable experiment specs on candidate: %+v", first)
	}
	if len(first.EvidenceLinks) == 0 {
		t.Fatalf("expected direct evidence_links on generated candidate: %+v", first)
	}
	hasLibExcerpt := false
	for _, ev := range first.EvidenceLinks {
		if ev.SourceType == "library" && ev.PaperID != "" && ev.PageNo > 0 && strings.TrimSpace(ev.Excerpt) != "" {
			hasLibExcerpt = true
		}
	}
	if !hasLibExcerpt {
		t.Fatalf("expected at least one library evidence_link with paper_id, page_no, and verbatim excerpt: %+v", first.EvidenceLinks)
	}

	// Select candidate so its verifiable specs & evidence flow into scheduling + mentor inspect.
	if selRes := call("POST", "/projects/"+project+"/planning/candidates/"+first.ID+"/select", `{}`, student, project); selRes.Code != 200 {
		t.Fatalf("select candidate failed: %d %s", selRes.Code, selRes.Body)
	}

	// 2. Stage generation inherits candidate acceptance_criteria, and ConfirmStages persists them.
	stageGen := call("POST", "/projects/"+project+"/planning/stages/generate", jsonText(map[string]any{
		"force_regenerate": true,
		"reset_locked":     true,
		"stage_count":      3,
		"total_weeks":      8,
	}), student, project)
	if stageGen.Code != 200 {
		t.Fatalf("generate stages failed: %d %s", stageGen.Code, stageGen.Body)
	}
	_, drafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, stageGen)
	if len(drafts) != 3 || drafts[0].AcceptanceCriteria == nil || len(drafts[0].AcceptanceCriteria.Baselines) == 0 ||
		len(drafts[0].AcceptanceCriteria.PrimaryMetrics) == 0 || drafts[0].AcceptanceCriteria.ComputeBudget == "" {
		t.Fatalf("expected inherited acceptance_criteria on stage drafts: %+v", drafts)
	}

	conf := call("POST", "/projects/"+project+"/planning/stages/confirm", jsonText(map[string]any{
		"base_version":   drafts[0].BaseVersion,
		"replace_stages": true,
		"reset_locked":   true,
		"stages":         drafts,
	}), student, project)
	if conf.Code != 200 {
		t.Fatalf("confirm stages failed: %d %s", conf.Code, conf.Body)
	}

	// 3. Modify schedule via PUT: keep stable ID on stage[0] while renumbering E01->E09, delaying week_range, changing deliverable, removing stage[2], and adding a new stage.
	schedRes := call("GET", "/projects/"+project+"/schedule", "", student, project)
	if schedRes.Code != 200 {
		t.Fatalf("get schedule failed: %d %s", schedRes.Code, schedRes.Body)
	}
	_, sched := decodeEnvelope[service.ScheduleResponseDTO](t, schedRes)
	if len(sched.Stages) < 3 {
		t.Fatalf("expected 3 stages, got %+v", sched.Stages)
	}
	if sched.Stages[0].AcceptanceCriteria == nil || sched.Stages[0].Verification == nil {
		t.Fatalf("expected acceptance_criteria and verification hydrated on GET /schedule: %+v", sched.Stages[0])
	}

	renamedStage := sched.Stages[0]
	oldID := renamedStage.ID
	renamedStage.TaskCode = "E09"
	renamedStage.Title = "E09 重新编号与延期调整测试"
	renamedStage.WeekRange = "第4—7周"
	renamedStage.Deliverable = "更新后的单卡延迟对照表与消融记录"

	keptStage := sched.Stages[1]
	newStage := service.PlanStageDTO{
		TaskCode:    "E10",
		Title:       "E10 新增边界压测任务",
		WeekRange:   "第8—9周",
		Deliverable: "并发延迟与显存压测报告",
		Status:      "pending",
	}

	updRes := call("PUT", "/projects/"+project+"/schedule", jsonText(map[string]any{
		"base_version":   sched.CurrentVersion,
		"change_summary": "测试稳定任务ID重编号、延期、交付物变更与增删",
		"stages":         []service.PlanStageDTO{renamedStage, keptStage, newStage},
	}), student, project)
	if updRes.Code != 200 {
		t.Fatalf("update schedule failed: %d %s", updRes.Code, updRes.Body)
	}
	_, updatedSched := decodeEnvelope[service.ScheduleResponseDTO](t, updRes)
	if updatedSched.Stages[0].AcceptanceCriteria == nil || len(updatedSched.Stages[0].AcceptanceCriteria.Baselines) == 0 {
		t.Fatalf("acceptance_criteria should be preserved across UpdateSchedule: %+v", updatedSched.Stages[0])
	}

	verRes := call("GET", "/projects/"+project+"/schedule/versions", "", student, project)
	if verRes.Code != 200 {
		t.Fatalf("list versions failed: %d %s", verRes.Code, verRes.Body)
	}
	_, versions := decodeEnvelope[[]service.PlanVersionDTO](t, verRes)
	if len(versions) < 2 || versions[0].DiffFromPrevious == nil {
		t.Fatalf("expected diff_from_previous on newest version, got %+v", versions)
	}
	diff := versions[0].DiffFromPrevious
	if diff.AddedCount != 1 || diff.RemovedCount != 1 || diff.RenumberedCount != 1 || diff.DelayedCount != 1 || diff.DeliverableChanged != 1 {
		t.Fatalf("unexpected diff counters (oldID=%s): %+v changes=%+v", oldID, diff, diff.Changes)
	}

	// 4. Mentor acceptance workflow & visibility of candidate evidence + version diffs (respecting synced-only isolation).
	// Seed an UNSYNCED experiment matching E09 -> student sees it on GET /schedule, mentor MUST NOT see it!
	createdExp := model.Experiment{
		ID:             "exp-e09-draft",
		ProjectID:      project,
		ExpCode:        "E09",
		VersionTag:     "v1.0",
		Title:          "E09 未同步草稿实验",
		EnvParams:      "RTX 4090 / FP16",
		DatasetVersion: "MS MARCO v2",
		Summary:        "草稿指标待验证",
		SyncedToMentor: false,
	}
	if err := api.DB.Create(&createdExp).Error; err != nil {
		t.Fatalf("seed experiment failed: %v", err)
	}

	schedWithDraft := call("GET", "/projects/"+project+"/schedule", "", student, project)
	_, stuSched := decodeEnvelope[service.ScheduleResponseDTO](t, schedWithDraft)
	var stuE09 *service.PlanStageDTO
	for i := range stuSched.Stages {
		if stuSched.Stages[i].TaskCode == "E09" {
			stuE09 = &stuSched.Stages[i]
			break
		}
	}
	if stuE09 == nil || stuE09.Verification == nil || len(stuE09.Verification.LinkedExperiments) != 1 {
		t.Fatalf("student should see linked local experiment on E09: %+v", stuE09)
	}

	// Before student explicitly uploads revised schedule to mentor, mentor stays on the prior synced snapshot and MUST NOT see unsynced E09!
	inspectUnsyncedSched := call("GET", "/projects/"+project+"/mentor/experiments", "", mentor, project)
	_, mUnsyncedSched := decodeEnvelope[service.MentorInspectDTO](t, inspectUnsyncedSched)
	for _, st := range mUnsyncedSched.Stages {
		if st.TaskCode == "E09" || st.TaskCode == "E10" {
			t.Fatalf("mentor must NOT see unsynced schedule edits before explicit upload: %+v", st)
		}
	}

	// Student explicitly uploads schedule only (without uploading draft experiment exp-e09-draft).
	if syncSchedRes := call("POST", "/projects/"+project+"/mentor-sync", `{"sync_schedule":true}`, student, project); syncSchedRes.Code != 200 {
		t.Fatalf("POST mentor-sync schedule failed: %d %s", syncSchedRes.Code, syncSchedRes.Body)
	}

	inspectBeforeSync := call("GET", "/projects/"+project+"/mentor/experiments", "", mentor, project)
	if inspectBeforeSync.Code != 200 {
		t.Fatalf("mentor inspect failed: %d %s", inspectBeforeSync.Code, inspectBeforeSync.Body)
	}
	_, mBefore := decodeEnvelope[service.MentorInspectDTO](t, inspectBeforeSync)
	if mBefore.SelectedCandidate == nil || len(mBefore.SelectedCandidate.EvidenceLinks) == 0 {
		t.Fatalf("mentor inspect should expose selected_candidate with evidence_links: %+v", mBefore.SelectedCandidate)
	}
	if mBefore.LiteratureGuard != nil {
		t.Fatalf("mentor inspect MUST NOT expose student-private Step 1/2 literature_guard archive: %+v", mBefore.LiteratureGuard)
	}
	if len(mBefore.ScheduleVersions) < 2 || mBefore.ScheduleVersions[0].DiffFromPrevious == nil {
		t.Fatalf("mentor inspect should expose schedule_versions with diff_from_previous: %+v", mBefore.ScheduleVersions)
	}
	for _, st := range mBefore.Stages {
		if st.TaskCode == "E09" && st.Verification != nil && len(st.Verification.LinkedExperiments) != 0 {
			t.Fatalf("mentor MUST NOT see unsynced draft experiment: %+v", st.Verification.LinkedExperiments)
		}
	}

	// Mark experiment synced to mentor, then mentor posts acceptance feedback for E09.
	if err := api.DB.Model(&model.Experiment{}).
		Where("project_id = ? AND id = ?", project, createdExp.ID).
		Updates(map[string]any{"synced_to_mentor": true, "synced_at": model.Now()}).Error; err != nil {
		t.Fatalf("sync experiment failed: %v", err)
	}

	overviewBeforeReview := call("GET", "/mentor/overview", "", mentor, "")
	if overviewBeforeReview.Code != 200 {
		t.Fatalf("mentor overview failed: %d %s", overviewBeforeReview.Code, overviewBeforeReview.Body)
	}
	_, ovDTO := decodeEnvelope[service.MentorOverviewDTO](t, overviewBeforeReview)
	if ovDTO.UnreadNotificationCount == 0 || len(ovDTO.Notifications) == 0 {
		t.Fatalf("expected unread student submission notifications in mentor overview: %+v", ovDTO)
	}

	fbRes := call("POST", "/projects/"+project+"/feedbacks", jsonText(map[string]any{
		"target_ref": "阶段验收 E09",
		"category":   "阶段验收通过",
		"content":    "E09 延迟指标与算力预算符合预期，验收通过。",
	}), mentor, project)
	if fbRes.Code != 201 {
		t.Fatalf("mentor feedback failed: %d %s", fbRes.Code, fbRes.Body)
	}

	inspectAfter := call("GET", "/projects/"+project+"/mentor/experiments", "", mentor, project)
	_, mAfter := decodeEnvelope[service.MentorInspectDTO](t, inspectAfter)
	var mE09 *service.PlanStageDTO
	for i := range mAfter.Stages {
		if mAfter.Stages[i].TaskCode == "E09" {
			mE09 = &mAfter.Stages[i]
			break
		}
	}
	if mE09 == nil || mE09.Verification == nil || len(mE09.Verification.LinkedExperiments) != 1 || mE09.Verification.MentorReview.Verdict != "accepted" {
		t.Fatalf("expected synced experiment + accepted mentor review on mentor inspect E09: %+v", mE09)
	}

	// Verify manual input & saving of an already-decided topic without calling AI.
	manualCfgRes := call("PUT", "/projects/"+project+"/planning/config", jsonText(map[string]any{
		"manual_selected_topic": map[string]any{
			"title":                     "人工确定：单卡多模态文档轻量门控重排方案",
			"what_to_research":          "研究密集表格场景下的动态视觉Token分配",
			"how_to_research":           "构建门控估计器并与全量基线对比延迟和NDCG",
			"baseline_methods":          []string{"ColPali全量基线"},
			"primary_metrics":           []string{"NDCG@5", "P99延迟"},
			"quick_check_pass_criteria": "100条样本P99≤120ms且显存≤20GB",
		},
	}), student, project)
	if manualCfgRes.Code != 200 {
		t.Fatalf("manual selected topic save failed: %d %s", manualCfgRes.Code, manualCfgRes.Body)
	}
	candsAfterManual := call("GET", "/projects/"+project+"/planning/candidates?mode=job", "", student, project)
	_, manualCands := decodeEnvelope[[]service.CandidateTopicDTO](t, candsAfterManual)
	foundManual := false
	for _, c := range manualCands {
		if c.IsSelected && c.Title == "人工确定：单卡多模态文档轻量门控重排方案" {
			foundManual = true
			break
		}
	}
	if !foundManual {
		t.Fatalf("expected manually saved topic to be selected: %+v", manualCands)
	}
}

func TestQuickValidationSwitchMentorFeedbackPlacementAndArchiveMultiFormatAPI(t *testing.T) {
	api, call, student, mentor := setupPlanningAPI(t)
	uploadRoot := t.TempDir()
	api.Cfg.Server.Upload = uploadRoot
	if api.Schedule != nil {
		api.Schedule.UploadDir = uploadRoot
	}
	srv := api.Routes()

	const project = "proj-a"

	// 1. Candidate topics carry feasibility_rationale explaining why the research will not fail.
	candRes := call("POST", "/projects/"+project+"/planning/candidates/generate", jsonText(map[string]any{
		"prompt": "基于已入库文献设计单卡可复现检索重排序研究课题",
		"count":  2,
		"mode":   "job",
	}), student, project)
	if candRes.Code != 201 {
		t.Fatalf("generate candidates failed: %d %s", candRes.Code, candRes.Body)
	}
	_, candData := decodeEnvelope[service.GenerateCandidatesResult](t, candRes)
	if len(candData.Items) == 0 || strings.TrimSpace(candData.Items[0].FeasibilityRationale) == "" {
		t.Fatalf("expected non-empty feasibility_rationale on candidate: %+v", candData.Items)
	}
	if selRes := call("POST", "/projects/"+project+"/planning/candidates/"+candData.Items[0].ID+"/select", `{}`, student, project); selRes.Code != 200 {
		t.Fatalf("select candidate failed: %d %s", selRes.Code, selRes.Body)
	}

	// 2. Stage generation branch A (include_quick_validation_phase = true) vs branch B (= false).
	genWithQuick := call("POST", "/projects/"+project+"/planning/stages/generate", jsonText(map[string]any{
		"force_regenerate":               true,
		"reset_locked":                   true,
		"stage_count":                    4,
		"total_weeks":                    10,
		"include_quick_validation_phase": true,
	}), student, project)
	if genWithQuick.Code != 200 {
		t.Fatalf("generate stages (quick=true) failed: %d %s", genWithQuick.Code, genWithQuick.Body)
	}
	_, quickDrafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, genWithQuick)
	if len(quickDrafts) != 4 || !strings.Contains(quickDrafts[0].Title, "可行性") || !strings.Contains(quickDrafts[0].Description, "不代表整个研究") {
		t.Fatalf("expected Stage 1 to be a simple quick feasibility validation when checked: %+v", quickDrafts[0])
	}
	if !strings.Contains(quickDrafts[1].Description, "E01") {
		t.Fatalf("expected Stage 2 to enter formal research refining/supplementing E01: %+v", quickDrafts[1])
	}

	genDirect := call("POST", "/projects/"+project+"/planning/stages/generate", jsonText(map[string]any{
		"force_regenerate":               true,
		"reset_locked":                   true,
		"stage_count":                    4,
		"total_weeks":                    10,
		"include_quick_validation_phase": false,
	}), student, project)
	if genDirect.Code != 200 {
		t.Fatalf("generate stages (quick=false) failed: %d %s", genDirect.Code, genDirect.Body)
	}
	_, directDrafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, genDirect)
	if len(directDrafts) != 4 || strings.Contains(directDrafts[0].Description, "不代表整个研究") ||
		len(directDrafts[0].WorkMilestones) < 2 || len(directDrafts[0].DetailedWork) < 2 {
		t.Fatalf("expected Stage 1 to directly enter full detailed research with milestones when unchecked: %+v", directDrafts[0])
	}
	if quickDrafts[0].Title == directDrafts[0].Title {
		t.Fatalf("expected distinct Stage 1 blueprints between quick=true (%q) and quick=false (%q)", quickDrafts[0].Title, directDrafts[0].Title)
	}

	// Confirm the 4 quick-validation stages into the active schedule.
	confRes := call("POST", "/projects/"+project+"/planning/stages/confirm", jsonText(map[string]any{
		"base_version":   quickDrafts[0].BaseVersion,
		"replace_stages": true,
		"reset_locked":   true,
		"stages":         quickDrafts,
	}), student, project)
	if confRes.Code != 200 {
		t.Fatalf("confirm stages failed: %d %s", confRes.Code, confRes.Body)
	}

	// 3. Mentor sends feedback -> must NOT pre-generate extra schedule tasks; student confirms & inserts at position 2.
	schedBeforeFb := call("GET", "/projects/"+project+"/schedule", "", student, project)
	_, schedBefore := decodeEnvelope[service.ScheduleResponseDTO](t, schedBeforeFb)
	beforeCount := len(schedBefore.Stages)

	fbCreate := call("POST", "/projects/"+project+"/feedbacks", jsonText(map[string]any{
		"target_ref": "阶段 E01 可行性验证",
		"category":   "方法建议",
		"content":    "建议在快检通过后紧接着补充一组密集表格难例分层评测对照。",
	}), mentor, project)
	if fbCreate.Code != 201 {
		t.Fatalf("create mentor feedback failed: %d %s", fbCreate.Code, fbCreate.Body)
	}
	_, fbDTO := decodeEnvelope[service.MentorFeedbackDTO](t, fbCreate)

	schedAfterFb := call("GET", "/projects/"+project+"/schedule", "", student, project)
	_, schedMid := decodeEnvelope[service.ScheduleResponseDTO](t, schedAfterFb)
	if len(schedMid.Stages) != beforeCount {
		t.Fatalf("mentor feedback MUST NOT pre-generate extra schedule stages before student confirms: got %d want %d", len(schedMid.Stages), beforeCount)
	}

	fbConfirm := call("POST", "/projects/"+project+"/feedbacks/"+fbDTO.ID+"/confirm", jsonText(map[string]any{
		"placement_mode":     "insert_at",
		"insert_position":    2,
		"custom_title":       "补充密集表格难例分层评测对照",
		"custom_week_range":  "第3—4周",
		"custom_deliverable": "密集表格难例分层评测对照表与误差分析",
	}), student, project)
	if fbConfirm.Code != 200 {
		t.Fatalf("student confirm feedback with insert_at failed: %d %s", fbConfirm.Code, fbConfirm.Body)
	}

	schedAfterConfirm := call("GET", "/projects/"+project+"/schedule", "", student, project)
	_, schedPlaced := decodeEnvelope[service.ScheduleResponseDTO](t, schedAfterConfirm)
	if len(schedPlaced.Stages) != beforeCount+1 {
		t.Fatalf("expected 1 inserted stage after insert_at confirm, got %d want %d", len(schedPlaced.Stages), beforeCount+1)
	}
	if !strings.Contains(schedPlaced.Stages[1].Title, "补充密集表格难例分层评测对照") || !strings.HasPrefix(schedPlaced.Stages[1].TaskCode, "F") {
		t.Fatalf("expected inserted F-task at position 2 (index 1), got %+v", schedPlaced.Stages[1])
	}

	// 4. Experiment Archives <-> Schedule bidirectional interface: read schedule slots & upload Word/PDF/Image/Excel by task_code.
	archRes := call("GET", "/projects/"+project+"/schedule/archive-materials", "", student, project)
	if archRes.Code != 200 {
		t.Fatalf("GET archive-materials failed: %d %s", archRes.Code, archRes.Body)
	}
	_, archSummary := decodeEnvelope[service.ArchiveMaterialsSummaryDTO](t, archRes)
	if archSummary.ScheduleVersion == "" || len(archSummary.Stages) != len(schedPlaced.Stages) || len(archSummary.AcceptedFormats) == 0 {
		t.Fatalf("expected archive-materials to expose schedule_version, accepted_formats, and stages: %+v", archSummary)
	}

	uploadArchiveFile := func(filename string, content []byte) service.StageDeliverableDTO {
		t.Helper()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatal(err)
		}
		_ = mw.WriteField("note", "实验档案按排期回传："+filename)
		_ = mw.WriteField("source_type", "archive")
		_ = mw.WriteField("source_exp_id", "exp-archive-01")
		_ = mw.WriteField("version_tag", "v1.2")
		_ = mw.WriteField("update_status", "in_progress")
		_ = mw.Close()

		req := httptest.NewRequest("POST", "/api/v1/projects/"+project+"/stages/E01/deliverables", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+student)
		req.Header.Set("X-Project-ID", project)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != 201 {
			t.Fatalf("upload %s to task_code E01 failed: %d %s", filename, rr.Code, rr.Body.String())
		}
		_, resp := decodeEnvelope[struct {
			Stage       service.PlanStageDTO        `json:"stage"`
			Deliverable service.StageDeliverableDTO `json:"deliverable"`
		}](t, rr)
		return resp.Deliverable
	}

	for _, sample := range []struct {
		name string
		data []byte
	}{
		{"stage1_report.docx", []byte("PK\x03\x04mock-word-docx-payload")},
		{"stage1_summary.pdf", []byte("%PDF-1.4\nmock pdf payload\n%%EOF")},
		{"latency_curve.png", []byte("\x89PNG\r\n\x1a\nmock png payload")},
		{"ablation_metrics.xlsx", []byte("PK\x03\x04mock-excel-xlsx-payload")},
	} {
		deliv := uploadArchiveFile(sample.name, sample.data)
		if deliv.SourceType != "archive" || deliv.SourceExpID != "exp-archive-01" || deliv.VersionTag != "v1.2" {
			t.Fatalf("unexpected archive deliverable metadata for %s: %+v", sample.name, deliv)
		}
		dlReq := httptest.NewRequest("GET", "/api/v1/projects/"+project+"/stages/E01/deliverables/"+deliv.ID+"/file", nil)
		dlReq.Header.Set("Authorization", "Bearer "+student)
		dlReq.Header.Set("X-Project-ID", project)
		dlRec := httptest.NewRecorder()
		srv.ServeHTTP(dlRec, dlReq)
		if dlRec.Code != 200 || !bytes.Equal(dlRec.Body.Bytes(), sample.data) {
			t.Fatalf("download %s via task_code E01 failed: %d len=%d", sample.name, dlRec.Code, dlRec.Body.Len())
		}
	}

	archAfter := call("GET", "/projects/"+project+"/schedule/archive-materials", "", student, project)
	_, archSummaryAfter := decodeEnvelope[service.ArchiveMaterialsSummaryDTO](t, archAfter)
	if len(archSummaryAfter.Stages[0].Deliverables) < 4 || archSummaryAfter.Stages[0].Status != "in_progress" {
		t.Fatalf("expected 4 uploaded multi-format archive deliverables and status=in_progress on E01: %+v", archSummaryAfter.Stages[0])
	}
}

func TestConcreteTopicMethodRecommendationFitScoreAndSchedule(t *testing.T) {
	_, call, student, _ := setupPlanningAPI(t)
	const project = "proj-a"
	const lockedTopic = "单卡24GB显存下基于密集表格布局感知的多模态重排系统"

	// 1. Configure a concrete fixed topic + keywords.
	cfgRes := call("PUT", "/projects/"+project+"/planning/config", jsonText(map[string]any{
		"mentor_mode":         "fixed",
		"mentor_topic_detail": lockedTopic,
		"keywords":            "表格布局感知, 轻量交叉蒸馏, 动态窗口裁剪",
	}), student, project)
	if cfgRes.Code != 200 {
		t.Fatalf("update fixed topic config failed: %d %s", cfgRes.Code, cfgRes.Body)
	}

	// 2. Generating candidates under a concrete topic MUST recommend implementation METHODS (not new topic titles) and score method fit.
	genRes := call("POST", "/projects/"+project+"/planning/candidates/generate", jsonText(map[string]any{
		"count": 3,
		"mode":  "job",
	}), student, project)
	if genRes.Code != 201 {
		t.Fatalf("generate method candidates failed: %d %s", genRes.Code, genRes.Body)
	}
	_, methodData := decodeEnvelope[service.GenerateCandidatesResult](t, genRes)
	if len(methodData.Items) == 0 {
		t.Fatalf("expected implementation method items, got empty")
	}
	bestMethod := methodData.Items[0]
	if bestMethod.CandidateKind != "method" || bestMethod.LockedTopicTitle != lockedTopic ||
		!strings.Contains(bestMethod.Title, "方法方案") || bestMethod.CompositeScore == nil {
		t.Fatalf("expected method candidate with fit score and locked_topic_title=%q, got %+v", lockedTopic, bestMethod)
	}

	// 3. Selecting the implementation method in fixed mode succeeds WITHOUT overwriting the concrete topic, and sets research_question around the method.
	selRes := call("POST", "/projects/"+project+"/planning/candidates/"+bestMethod.ID+"/select", jsonText(map[string]any{
		"select_as_method": true,
	}), student, project)
	if selRes.Code != 200 {
		t.Fatalf("selecting implementation method in fixed mode failed: %d %s", selRes.Code, selRes.Body)
	}
	_, selOut := decodeEnvelope[service.SelectCandidateResult](t, selRes)
	if !strings.Contains(selOut.ResearchQuestion, lockedTopic) || !strings.Contains(selOut.ResearchQuestion, "方法方案") {
		t.Fatalf("expected research_question to bind locked topic and selected method, got %q", selOut.ResearchQuestion)
	}

	cfgAfterRes := call("GET", "/projects/"+project+"/planning/config", "", student, project)
	_, cfgAfter := decodeEnvelope[service.PlanningConfigDTO](t, cfgAfterRes)
	if cfgAfter.MentorTopicDetail != lockedTopic {
		t.Fatalf("locked topic mentor_topic_detail MUST remain unchanged: got %q want %q", cfgAfter.MentorTopicDetail, lockedTopic)
	}

	// 4. Generating stages builds the schedule around the selected implementation method.
	stageRes := call("POST", "/projects/"+project+"/planning/stages/generate", jsonText(map[string]any{
		"force_regenerate":               true,
		"reset_locked":                   true,
		"stage_count":                    4,
		"total_weeks":                    10,
		"include_quick_validation_phase": true,
	}), student, project)
	if stageRes.Code != 200 {
		t.Fatalf("generate stages around selected method failed: %d %s", stageRes.Code, stageRes.Body)
	}
	_, drafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, stageRes)
	if len(drafts) != 4 || (!strings.Contains(drafts[0].Title, "方法方案") && !strings.Contains(drafts[0].Description, "方法方案")) {
		t.Fatalf("expected stage schedule to be anchored to selected implementation method: %+v", drafts[0])
	}
}

func TestCareerGoalDefaultModeDynamicScoringAndAutoArchiveSections(t *testing.T) {
	_, call, student, _ := setupPlanningAPI(t)
	const project = "proj-a"

	// 1. Set career_goal to PhD/academic -> generating candidates without explicit mode defaults to "academic".
	if cfgRes := call("PUT", "/projects/"+project+"/planning/config", jsonText(map[string]any{
		"mentor_mode": "open",
		"career_goal": "攻读博士学位与学术深造",
		"keywords":    "因果误差分解, 自适应门控",
	}), student, project); cfgRes.Code != 200 {
		t.Fatalf("update career_goal failed: %d %s", cfgRes.Code, cfgRes.Body)
	}

	genAcad := call("POST", "/projects/"+project+"/planning/candidates/generate", jsonText(map[string]any{
		"count": 4,
	}), student, project)
	if genAcad.Code != 201 {
		t.Fatalf("generate academic candidates failed: %d %s", genAcad.Code, genAcad.Body)
	}
	_, acadRes := decodeEnvelope[service.GenerateCandidatesResult](t, genAcad)
	if len(acadRes.Items) < 3 || acadRes.Items[0].FocusMode != "academic" {
		t.Fatalf("expected career_goal PhD to default focus_mode=academic, got %+v", acadRes.Items)
	}

	// Verify 3D scores are dynamically analyzed per candidate (not all identical fixed numbers).
	distinctComposites := map[float64]bool{}
	distinctFeas := map[float64]bool{}
	for _, it := range acadRes.Items {
		if it.CompositeScore != nil {
			distinctComposites[*it.CompositeScore] = true
		}
		if it.ScoreFeasibility != nil {
			distinctFeas[*it.ScoreFeasibility] = true
		}
	}
	if len(distinctComposites) < 2 || len(distinctFeas) < 2 {
		t.Fatalf("expected non-fixed dynamic scores across candidates, got items=%+v", acadRes.Items)
	}

	// 2. Adding a new stage in schedule automatically generates a new archive file section in GET /schedule/archive-materials.
	schedRes := call("GET", "/projects/"+project+"/schedule", "", student, project)
	_, sched := decodeEnvelope[service.ScheduleResponseDTO](t, schedRes)
	nextStages := append(append([]service.PlanStageDTO(nil), sched.Stages...), service.PlanStageDTO{
		TaskCode:    "E05",
		Title:       "E05 新增泛化验证阶段",
		WeekRange:   "第11—12周",
		Deliverable: "泛化验证表格与曲线图",
		Status:      "pending",
	})
	updRes := call("PUT", "/projects/"+project+"/schedule", jsonText(map[string]any{
		"base_version":   sched.CurrentVersion,
		"change_summary": "新增 E05 阶段测试实验档案自动分板块",
		"stages":         nextStages,
	}), student, project)
	if updRes.Code != 200 {
		t.Fatalf("update schedule failed: %d %s", updRes.Code, updRes.Body)
	}

	archRes := call("GET", "/projects/"+project+"/schedule/archive-materials", "", student, project)
	_, archDTO := decodeEnvelope[service.ArchiveMaterialsSummaryDTO](t, archRes)
	foundE05Section := false
	for _, slot := range archDTO.Stages {
		if slot.TaskCode == "E05" && slot.AutoGenerated && strings.Contains(slot.SectionTitle, "E05") {
			foundE05Section = true
			break
		}
	}
	if !foundE05Section {
		t.Fatalf("expected auto-generated E05 archive file section from schedule, got %+v", archDTO.Stages)
	}
}

func TestUnselectCandidateClearsTopicAndScheduleAndRegeneratesOnReselect(t *testing.T) {
	api, call, student, mentor := setupPlanningAPI(t)
	const project = "proj-a"
	const base = "/projects/" + project

	// Access control checks
	if r := call("POST", base+"/planning/candidates/c1/unselect", `{}`, mentor, project); r.Code != 403 {
		t.Fatalf("mentor should be forbidden from unselecting student topic: %d %s", r.Code, r.Body)
	}
	if r := call("POST", base+"/planning/candidates/c1/unselect", `{}`, student, "proj-b"); r.Code != 403 {
		t.Fatalf("mismatched X-Project-ID must return 403: %d %s", r.Code, r.Body)
	}
	if r := call("POST", base+"/planning/candidates/nonexistent/unselect", `{}`, student, project); r.Code != 404 {
		t.Fatalf("missing candidate must return 404: %d %s", r.Code, r.Body)
	}

	if r := call("POST", base+"/planning/candidates/c2/unselect", `{}`, student, project); r.Code != 409 {
		t.Fatalf("unselected candidate must leave the current schedule intact: %d %s", r.Code, r.Body)
	}
	setArchive := func(raw string) {
		t.Helper()
		if err := api.DB.Exec("UPDATE plan_stages SET deliverables_json = ? WHERE project_id = ? AND task_code = 'E01'", raw, project).Error; err != nil {
			t.Fatal(err)
		}
	}
	setArchive(`[{"id":"retained-file","filename":"results.pdf","source_type":"archive"}]`)
	if r := call("POST", base+"/planning/candidates/c1/unselect", `{}`, student, project); r.Code != 409 {
		t.Fatalf("archived files must prevent clearing the schedule: %d %s", r.Code, r.Body)
	}
	setArchive(`[]`)

	// 1. Unselect c1 -> clears selected candidate AND cancels all 4 existing schedule stages (including done E01)
	unselRes := call("POST", base+"/planning/candidates/c1/unselect", `{}`, student, project)
	if unselRes.Code != 200 {
		t.Fatalf("unselect candidate failed: %d %s", unselRes.Code, unselRes.Body)
	}
	_, unselDTO := decodeEnvelope[service.UnselectCandidateResult](t, unselRes)
	if unselDTO.UnselectedCandidateID != "c1" || unselDTO.ResearchQuestion != "" || unselDTO.ClearedStageCount != 4 {
		t.Fatalf("unexpected unselect result: %+v", unselDTO)
	}

	_, candsAfter := decodeEnvelope[[]service.CandidateTopicDTO](t, call("GET", base+"/planning/candidates", "", student, project))
	var nextSelectableID, nextSelectableTitle string
	for _, c := range candsAfter {
		if c.IsSelected {
			t.Fatalf("expected all candidates unselected after unselect, got %+v", c)
		}
		if c.ID != "c1" && c.Selectable && nextSelectableID == "" {
			nextSelectableID = c.ID
			nextSelectableTitle = c.Title
		}
	}
	if nextSelectableID == "" {
		t.Fatalf("expected another selectable candidate in pool: %+v", candsAfter)
	}

	_, emptySched := decodeEnvelope[service.ScheduleResponseDTO](t, call("GET", base+"/schedule", "", student, project))
	if len(emptySched.Stages) != 0 {
		t.Fatalf("expected all schedule stages cleared after unselect, got %+v", emptySched.Stages)
	}

	// Stage draft endpoint returns empty list while no topic is selected
	_, emptyDrafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, call("POST", base+"/planning/stages/generate", `{}`, student, project))
	if len(emptyDrafts) != 0 {
		t.Fatalf("expected empty stage drafts while no topic is selected, got %+v", emptyDrafts)
	}

	// 2. Select another candidate -> regenerate fresh stages from scratch (no old done E01 locked) and confirm
	if r := call("POST", base+"/planning/candidates/"+nextSelectableID+"/select", `{}`, student, project); r.Code != 200 {
		t.Fatalf("select new candidate failed: %d %s", r.Code, r.Body)
	}

	genRes := call("POST", base+"/planning/stages/generate", `{}`, student, project)
	if genRes.Code != 200 {
		t.Fatalf("generate stages for new topic failed: %d %s", genRes.Code, genRes.Body)
	}
	_, freshDrafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, genRes)
	if len(freshDrafts) == 0 || freshDrafts[0].Status == "done" {
		t.Fatalf("expected fresh unlocked stage drafts for newly selected topic %q, got %+v", nextSelectableTitle, freshDrafts)
	}

	confRes := call("POST", base+"/planning/stages/confirm", jsonText(map[string]any{
		"base_version": freshDrafts[0].BaseVersion,
		"stages":       freshDrafts,
	}), student, project)
	if confRes.Code != 200 {
		t.Fatalf("confirm fresh stages failed: %d %s", confRes.Code, confRes.Body)
	}
	_, rebuiltSched := decodeEnvelope[service.ScheduleResponseDTO](t, call("GET", base+"/schedule", "", student, project))
	if len(rebuiltSched.Stages) != len(freshDrafts) || rebuiltSched.Stages[0].Status == "done" {
		t.Fatalf("expected newly confirmed schedule stages for new topic, got %+v", rebuiltSched.Stages)
	}
}

func TestMentorSingleStudentBindingTopicHistoryAndSequentialSchedule(t *testing.T) {
	_, call, student, mentor := setupPlanningAPI(t)

	// 1. Even when student_lin owns proj-a, proj-b, and creates an extra project, /mentor/overview binds 1 student = 1 entry.
	createRes := call("POST", "/projects", `{"name":"林同学新探索课题","field":"自然语言处理"}`, student, "")
	if createRes.Code != 201 {
		t.Fatalf("POST /projects failed: %d %s", createRes.Code, createRes.Body)
	}
	_, createdProj := decodeEnvelope[struct {
		ID string `json:"id"`
	}](t, createRes)

	// Switch topic on proj-a -> records topic_history and emits kind="topic" notification for mentor.
	_, cands := decodeEnvelope[[]service.CandidateTopicDTO](t, call("GET", "/projects/proj-a/planning/candidates", "", student, "proj-a"))
	var altID string
	for _, c := range cands {
		if !c.IsSelected && c.Selectable {
			altID = c.ID
			break
		}
	}
	if altID == "" {
		t.Fatalf("expected alternate selectable candidate in proj-a: %+v", cands)
	}
	if r := call("POST", "/projects/proj-a/planning/candidates/"+altID+"/select", `{}`, student, "proj-a"); r.Code != 200 {
		t.Fatalf("select alternate candidate failed: %d %s", r.Code, r.Body)
	}

	ovRes := call("GET", "/mentor/overview", "", mentor, "")
	if ovRes.Code != 200 {
		t.Fatalf("GET /mentor/overview failed: %d %s", ovRes.Code, ovRes.Body)
	}
	_, ov := decodeEnvelope[service.MentorOverviewDTO](t, ovRes)

	linEntries := 0
	var linRow *service.MentorStudentProgressDTO
	for i := range ov.Students {
		if ov.Students[i].StudentID == "stu-lin" || ov.Students[i].StudentName == "林同学" {
			linEntries++
			linRow = &ov.Students[i]
		}
	}
	if linEntries != 1 || linRow == nil {
		t.Fatalf("expected exactly 1 student entry for 林同学 regardless of multiple projects (%s), got %d: %+v", createdProj.ID, linEntries, ov.Students)
	}
	if len(linRow.RelatedProjects) < 3 || len(linRow.TopicHistory) == 0 {
		t.Fatalf("expected related_projects (>=3) and topic_history on single student entry: %+v", linRow)
	}
	hasTopicNotice := false
	for _, n := range ov.Notifications {
		if n.Kind == "topic" && n.ProjectID == "proj-a" && n.Unreviewed {
			hasTopicNotice = true
			break
		}
	}
	if !hasTopicNotice {
		t.Fatalf("expected unreviewed kind=topic notification after student topic selection: %+v", ov.Notifications)
	}

	// 2. Mentor inspect exposes topic_history and related_projects inside the student's page.
	_, insp := decodeEnvelope[service.MentorInspectDTO](t, call("GET", "/projects/proj-a/mentor/experiments", "", mentor, "proj-a"))
	if len(insp.TopicHistory) == 0 || len(insp.RelatedProjects) < 3 {
		t.Fatalf("expected topic_history and related_projects in mentor inspect: %+v", insp)
	}

	// 3. Generated 6-stage 16-week schedule has sequential, non-overlapping weeks and zero 开题节点 suffix.
	genRes := call("POST", "/projects/proj-a/planning/stages/generate", `{"force_regenerate":true,"reset_locked":true,"stage_count":6,"total_weeks":16}`, student, "proj-a")
	if genRes.Code != 200 {
		t.Fatalf("POST stages/generate failed: %d %s", genRes.Code, genRes.Body)
	}
	_, drafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, genRes)
	if len(drafts) != 6 {
		t.Fatalf("expected 6 stage drafts, got %d", len(drafts))
	}
	for _, d := range drafts {
		if strings.Contains(d.WeekRange, "开题节点") {
			t.Fatalf("expected no 开题节点 label in generated week_range, got %q", d.WeekRange)
		}
	}

	// 4. DELETE /projects/:id enforces isolation (40301), role (40302), 404, and immediately removes the project from mentor overview + records project_deleted.
	if r := call("DELETE", "/projects/"+createdProj.ID, "", student, "proj-a"); r.Code != 403 {
		t.Fatalf("expected 40301 on mismatched X-Project-ID, got %d %s", r.Code, r.Body)
	}
	if r := call("DELETE", "/projects/"+createdProj.ID, "", mentor, createdProj.ID); r.Code != 403 {
		t.Fatalf("expected 40302 when mentor attempts delete, got %d %s", r.Code, r.Body)
	}
	delRes := call("DELETE", "/projects/"+createdProj.ID, "", student, createdProj.ID)
	if delRes.Code != 200 {
		t.Fatalf("DELETE /projects/%s failed: %d %s", createdProj.ID, delRes.Code, delRes.Body)
	}
	if r := call("DELETE", "/projects/"+createdProj.ID, "", student, createdProj.ID); r.Code != 404 && r.Code != 403 {
		t.Fatalf("expected 404/403 on deleting already removed project, got %d %s", r.Code, r.Body)
	}

	_, ovAfterDel := decodeEnvelope[service.MentorOverviewDTO](t, call("GET", "/mentor/overview", "", mentor, ""))
	var linAfterDel *service.MentorStudentProgressDTO
	for i := range ovAfterDel.Students {
		if ovAfterDel.Students[i].StudentID == "stu-lin" {
			linAfterDel = &ovAfterDel.Students[i]
			break
		}
	}
	if linAfterDel == nil {
		t.Fatalf("expected 林同学 to remain via remaining projects: %+v", ovAfterDel.Students)
	}
	for _, rp := range linAfterDel.RelatedProjects {
		if rp.ProjectID == createdProj.ID {
			t.Fatalf("expected deleted project %s removed from mentor related_projects: %+v", createdProj.ID, linAfterDel.RelatedProjects)
		}
	}
	hasDeletedNotice := false
	for _, n := range ovAfterDel.Notifications {
		if n.Kind == "topic" && strings.Contains(n.Title, "移除了课题") {
			hasDeletedNotice = true
			break
		}
	}
	if !hasDeletedNotice {
		t.Fatalf("expected project_deleted notification in mentor overview: %+v", ovAfterDel.Notifications)
	}
}
