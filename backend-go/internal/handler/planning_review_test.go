package handler

import (
	"strings"
	"testing"

	"researchai/internal/service"
)

func TestCandidateScoreAdjustmentAndFeasibilityRefresh(t *testing.T) {
	_, call, student, mentor := setupPlanningAPI(t)
	const project = "proj-a"
	const base = "/projects/proj-a/planning"
	const scorePath = base + "/candidates/c1/score-adjustments"

	request := `{"score_meaning":3.7,"reason":"补充文献后调低意义分"}`
	if res := call("POST", scorePath, request, mentor, project); res.Code != 403 {
		t.Fatalf("mentor must not adjust scores: %d %s", res.Code, res.Body)
	}
	if res := call("POST", scorePath, request, student, "proj-b"); res.Code != 403 {
		t.Fatalf("mismatched project header: %d %s", res.Code, res.Body)
	}
	res := call("POST", scorePath, request, student, project)
	if res.Code != 200 {
		t.Fatalf("adjust meaning: %d %s", res.Code, res.Body)
	}
	if res := call("POST", scorePath, `{"score_meaning":3.3,"reason":"再次调低"}`, student, project); res.Code != 400 {
		t.Fatalf("must bound changes against the initial suggestion: %d %s", res.Code, res.Body)
	}
	res = call("POST", scorePath, `{"score_innovation":4.4,"reason":"增加难例对照"}`, student, project)
	if res.Code != 200 {
		t.Fatalf("adjust innovation: %d %s", res.Code, res.Body)
	}
	_, candidate := decodeEnvelope[service.CandidateTopicDTO](t, res)
	if len(candidate.ScoreAdjustments) != 2 || candidate.ScoreAdjustments[1].Reason != "增加难例对照" ||
		candidate.ScoreAdjustments[0].AdjustedAt == "" || candidate.ScoreAdjustments[0].UserID == "" {
		t.Fatalf("unexpected score history: %+v", candidate.ScoreAdjustments)
	}
	if *candidate.ScoreMeaning != 3.7 || *candidate.ScoreInnovation != 4.4 ||
		*candidate.SuggestedScoreMeaning != 4.5 || *candidate.SuggestedScoreInnovation != 4.0 {
		t.Fatalf("suggested scores and effective scores must be separate: %+v", candidate)
	}

	res = call("PUT", base+"/config", `{"gpu_spec":"CPU","weekly_hours":3}`, student, project)
	if res.Code != 200 {
		t.Fatalf("change conditions: %d %s", res.Code, res.Body)
	}
	list := call("GET", base+"/candidates?mode=academic", "", student, project)
	_, candidates := decodeEnvelope[[]service.CandidateTopicDTO](t, list)
	for _, after := range candidates {
		if after.ID != "c1" {
			continue
		}
		if after.GateStatus != "ready" || after.ScoreFeasibility == nil ||
			*after.ScoreFeasibility >= *candidate.ScoreFeasibility || len(after.ScoreAdjustments) != 2 {
			t.Fatalf("ready candidate conditions must refresh and keep history: %+v", after)
		}
		expected := service.ComputeCompositeScore("ready", after.ScoreMeaning, after.ScoreInnovation, after.ScoreFeasibility, "academic")
		if after.CompositeScore == nil || *after.CompositeScore != *expected {
			t.Fatalf("academic ranking must use adjusted scores: %+v", after)
		}
		return
	}
	t.Fatal("adjusted candidate missing")
}

func TestScopedCandidatesRequireApprovalBeforeJoiningPool(t *testing.T) {
	_, call, student, mentor := setupPlanningAPI(t)
	const project = "proj-a"
	const base = "/projects/proj-a/planning"

	res := call("PUT", base+"/config", `{"mentor_mode":"scoped","mentor_topic_detail":""}`, student, project)
	if res.Code != 200 {
		t.Fatalf("prepare scoped mode: %d %s", res.Code, res.Body)
	}
	if res := call("POST", base+"/candidates/generate", `{}`, student, project); res.Code != 400 {
		t.Fatalf("generation requires a defined scope: %d %s", res.Code, res.Body)
	}
	res = call("POST", base+"/candidates/generate", `{"model":"qwen-max","count":2,"mentor_topic_detail":"限定单卡中文检索评测"}`, student, project)
	if res.Code != 201 {
		t.Fatalf("generate review items: %d %s", res.Code, res.Body)
	}
	_, generated := decodeEnvelope[service.GenerateCandidatesResult](t, res)
	if len(generated.Items) != 2 || generated.Meta.Source != "simulated" ||
		generated.Items[0].ScopeBasis == "" || !generated.Items[0].PendingReview || generated.Items[0].Selectable {
		t.Fatalf("expected scoped drafts with model evidence: %+v", generated)
	}
	pool := call("GET", base+"/candidates", "", student, project)
	_, before := decodeEnvelope[[]service.CandidateTopicDTO](t, pool)
	if len(before) != 4 {
		t.Fatalf("unapproved candidates must stay outside the pool: %+v", before)
	}
	pending := call("GET", base+"/candidates?pending=true", "", student, project)
	_, reviewQueue := decodeEnvelope[[]service.CandidateTopicDTO](t, pending)
	if len(reviewQueue) != 2 {
		t.Fatalf("pending items must survive reload: %+v", reviewQueue)
	}

	path := base + "/candidates/" + generated.Items[0].ID
	if res := call("POST", path+"/select", `{}`, student, project); res.Code != 400 {
		t.Fatalf("cannot select unapproved item: %d %s", res.Code, res.Body)
	}
	if res := call("POST", path+"/approve", "", mentor, project); res.Code != 403 {
		t.Fatalf("mentor may not approve on behalf of the student: %d %s", res.Code, res.Body)
	}
	res = call("POST", path+"/approve", "", student, project)
	_, approved := decodeEnvelope[service.CandidateTopicDTO](t, res)
	if res.Code != 200 || approved.PendingReview || approved.ScopeBasis == "" {
		t.Fatalf("approval must preserve scope evidence: %d %s", res.Code, res.Body)
	}
	pool = call("GET", base+"/candidates", "", student, project)
	_, after := decodeEnvelope[[]service.CandidateTopicDTO](t, pool)
	if len(after) != 5 {
		t.Fatalf("expected one item admitted: %+v", after)
	}
	res = call("PUT", base+"/config", `{"mentor_topic_detail":"改为长文档摘要评测"}`, student, project)
	if res.Code != 200 {
		t.Fatalf("change scope: %d %s", res.Code, res.Body)
	}
	path = base + "/candidates/" + generated.Items[1].ID
	if res = call("POST", path+"/approve", "", student, project); res.Code != 409 {
		t.Fatalf("stale scope must require regeneration: %d %s", res.Code, res.Body)
	}
}

func TestReplaceExistingAndDeleteCandidateOnScopeChange(t *testing.T) {
	_, call, student, mentor := setupPlanningAPI(t)
	const project = "proj-a"
	const base = "/projects/proj-a/planning"

	// 1. Delete single candidate enforces student role and removes c3.
	if res := call("DELETE", base+"/candidates/c3", "", mentor, project); res.Code != 403 {
		t.Fatalf("mentor must not delete candidate: %d %s", res.Code, res.Body)
	}
	if res := call("DELETE", base+"/candidates/c3", "", student, project); res.Code != 200 {
		t.Fatalf("delete c3 failed: %d %s", res.Code, res.Body)
	}
	_, afterDel := decodeEnvelope[[]service.CandidateTopicDTO](t, call("GET", base+"/candidates", "", student, project))
	if len(afterDel) != 3 {
		t.Fatalf("expected 3 remaining candidates after deleting c3, got %d", len(afterDel))
	}

	// 2. Regenerating with replace_existing=true on a new topic/scope clears all old candidates and uses the new scope (job track).
	resGen := call("POST", base+"/candidates/generate", jsonText(map[string]any{
		"mentor_topic_detail": "面向金融研报表格的轻量化数值校验问答",
		"keywords":            "表格问答, 数值一致性",
		"count":               2,
		"replace_existing":    true,
		"mode":                "job",
		"model":               "deepseek-chat",
	}), student, project)
	if resGen.Code != 201 {
		t.Fatalf("replace_existing generate failed: %d %s", resGen.Code, resGen.Body)
	}
	_, poolAfterReplace := decodeEnvelope[[]service.CandidateTopicDTO](t, call("GET", base+"/candidates?mode=job", "", student, project))
	if len(poolAfterReplace) != 2 || poolAfterReplace[0].FocusMode != "job" {
		t.Fatalf("expected 2 job-focused candidates after replace_existing, got %+v", poolAfterReplace)
	}
	codes := poolAfterReplace[0].Code + "," + poolAfterReplace[1].Code
	if codes != "候选 01,候选 02" && codes != "候选 02,候选 01" {
		t.Fatalf("expected old candidates cleared and renumbered as 候选 01/02, got %s", codes)
	}
	if !strings.Contains(poolAfterReplace[0].Title, "面向金融研报表格") {
		t.Fatalf("expected new scope reflected in candidate title, got %s", poolAfterReplace[0].Title)
	}

	// 2b. Academic pool is isolated from job-focused candidates until academic candidates are generated;
	// clicking AI generate again (replace_existing=false) preserves existing cards!
	_, acadBefore := decodeEnvelope[[]service.CandidateTopicDTO](t, call("GET", base+"/candidates?mode=academic", "", student, project))
	if len(acadBefore) != 0 {
		t.Fatalf("academic pool must not show job-only candidates, got %+v", acadBefore)
	}
	resJobMore := call("POST", base+"/candidates/generate", jsonText(map[string]any{
		"count":            2,
		"replace_existing": false,
		"mode":             "job",
		"model":            "deepseek-chat",
	}), student, project)
	if resJobMore.Code != 201 {
		t.Fatalf("second job generate failed: %d %s", resJobMore.Code, resJobMore.Body)
	}
	_, jobAfterMore := decodeEnvelope[[]service.CandidateTopicDTO](t, call("GET", base+"/candidates?mode=job", "", student, project))
	if len(jobAfterMore) != 4 {
		t.Fatalf("repeat AI analysis must preserve first 2 job cards and add 2 more (4 total), got %d", len(jobAfterMore))
	}
	resAcadGen := call("POST", base+"/candidates/generate", jsonText(map[string]any{
		"count":            2,
		"replace_existing": false,
		"mode":             "academic",
		"model":            "deepseek-reasoner",
	}), student, project)
	if resAcadGen.Code != 201 {
		t.Fatalf("academic generate failed: %d %s", resAcadGen.Code, resAcadGen.Body)
	}
	_, acadAfter := decodeEnvelope[[]service.CandidateTopicDTO](t, call("GET", base+"/candidates?mode=academic", "", student, project))
	if len(acadAfter) != 2 || acadAfter[0].FocusMode != "academic" || !strings.Contains(acadAfter[0].SourceTag, "学术深造向") {
		t.Fatalf("expected 2 isolated academic candidates, got %+v", acadAfter)
	}
	_, jobStillIntact := decodeEnvelope[[]service.CandidateTopicDTO](t, call("GET", base+"/candidates?mode=job", "", student, project))
	if len(jobStillIntact) != 4 {
		t.Fatalf("generating academic candidates must keep all 4 job candidates intact, got %d", len(jobStillIntact))
	}

	// 3. Updating config with clear_old_candidates=true empties stale pool immediately.
	resClear := call("PUT", base+"/config", jsonText(map[string]any{
		"mentor_mode":          "scoped",
		"mentor_topic_detail":  "限定代码缺陷定位检索",
		"clear_old_candidates": true,
	}), student, project)
	if resClear.Code != 200 {
		t.Fatalf("clear_old_candidates config update failed: %d %s", resClear.Code, resClear.Body)
	}
	_, emptyPool := decodeEnvelope[[]service.CandidateTopicDTO](t, call("GET", base+"/candidates", "", student, project))
	if len(emptyPool) != 0 {
		t.Fatalf("expected 0 candidates after clear_old_candidates, got %+v", emptyPool)
	}
}
