package handler

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"researchai/internal/service"
)

func TestEvidenceLinksInheritanceVersionDiffAndMentorAcceptance(t *testing.T) {
	api, call, student, mentor := setupPlanningAPI(t)
	_ = api

	const project = "proj-a"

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
	// Create an UNSYNCED experiment matching E09 -> student sees it on GET /schedule, mentor MUST NOT see it!
	expRes := call("POST", "/projects/"+project+"/experiments", jsonText(map[string]any{
		"exp_code":        "E09",
		"version_tag":     "v1.0",
		"title":           "E09 未同步草稿实验",
		"env_params":      "RTX 4090 / FP16",
		"dataset_version": "MS MARCO v2",
		"summary":         "草稿指标待验证",
	}), student, project)
	if expRes.Code != 201 {
		t.Fatalf("create experiment failed: %d %s", expRes.Code, expRes.Body)
	}
	_, createdExp := decodeEnvelope[struct {
		ID string `json:"id"`
	}](t, expRes)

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

	// Sync experiment to mentor, then mentor posts acceptance feedback for E09.
	if syncRes := call("POST", fmt.Sprintf("/projects/%s/experiments/%s/sync", project, createdExp.ID), `{}`, student, project); syncRes.Code != 200 {
		t.Fatalf("sync experiment failed: %d %s", syncRes.Code, syncRes.Body)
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
