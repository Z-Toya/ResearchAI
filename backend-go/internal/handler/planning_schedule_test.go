package handler

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gopkg.in/yaml.v3"

	"researchai/internal/config"
	"researchai/internal/model"
	"researchai/internal/router"
	"researchai/internal/service"
)

func TestPlanningModelSelectionUsesConfiguredProvider(t *testing.T) {
	api, call, student, _ := setupPlanningAPI(t)
	var qwenRateLimited atomic.Bool
	var calls atomic.Int32
	provider := func(name string, acceptedModels map[string]bool) *httptest.Server {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callNumber := calls.Add(1)
			var body struct{ Model string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !acceptedModels[body.Model] ||
				r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-"+name {
				t.Errorf("wrong endpoint or model for %s: %q", name, body.Model)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if name == "qwen" && qwenRateLimited.Load() {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			content := fmt.Sprintf(`[{"title":"%s 实验计划 %d","reason":"验证实际路由","score_meaning":4.5,"score_innovation":4.5}]`, body.Model, callNumber)
			chunk := map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"content": content}}}}
			fmt.Fprintf(w, "data: %s\n\ndata: {\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n", jsonText(chunk))
		}))
		t.Cleanup(server.Close)
		return server
	}
	deepSeek := provider("deepseek", map[string]bool{"deepseek-chat": true})
	qwen := provider("qwen", map[string]bool{"qwen-long": true, "vendor/custom-review": true})
	deepSeekEndpoint := config.Endpoint{Provider: "deepseek", Model: "deepseek-chat", BaseURL: deepSeek.URL + "/v1", Key: "test-deepseek", InputPrice: 2, OutputPrice: 8}
	qwenEndpoint := config.Endpoint{Provider: "qwen", Model: "qwen-long", BaseURL: qwen.URL + "/v1", Key: "test-qwen", InputPrice: 1, OutputPrice: 3}
	customEndpoint := qwenEndpoint
	customEndpoint.Provider, customEndpoint.Model = "lab", "vendor/custom-review"
	raw, err := yaml.Marshal(map[string]any{
		"tiers": map[string]config.Pair{
			"light":        {Primary: deepSeekEndpoint, Backup: deepSeekEndpoint},
			"long_context": {Primary: deepSeekEndpoint, Backup: deepSeekEndpoint},
		},
		"models": map[string]config.ConfiguredModel{
			"qwen-long":     {Endpoint: qwenEndpoint, Tier: "long_context"},
			"custom-review": {Endpoint: customEndpoint, Tier: "long_context", Label: "组内评审模型"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "api-nodes.yaml")
	if err := os.WriteFile(configPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("API_NODES_CONFIG", configPath)
	t.Setenv("LLM_MODE", "live")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Server.Upload = api.Cfg.Server.Upload
	api.Cfg = cfg
	api.Planning.Cfg = api.Cfg
	pool := x509.NewCertPool()
	pool.AddCert(deepSeek.Certificate())
	pool.AddCert(qwen.Certificate())
	api.Model = router.Channel{
		Config: api.Cfg,
		HTTP:   &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}},
	}

	_, catalog := decodeEnvelope[[]router.ModelInfo](t, call("GET", "/ai/models", "", student, ""))
	modes := map[string]string{}
	for _, item := range catalog {
		modes[item.ID] = item.Mode
	}
	if modes["qwen-long"] != "live" || modes["deepseek-chat"] != "live" || modes["custom-review"] != "live" || modes["qwen-turbo"] != "simulated" {
		t.Fatalf("unexpected catalog modes: %v", modes)
	}
	generate := func(selected, used, source string) {
		t.Helper()
		res := call("POST", "/projects/proj-a/planning/candidates/generate", jsonText(map[string]any{"model": selected, "count": 1}), student, "proj-a")
		_, result := decodeEnvelope[service.GenerateCandidatesResult](t, res)
		if res.Code != http.StatusCreated || result.Meta.ModelName != used || result.Meta.Source != source || len(result.Items) != 1 {
			t.Fatalf("generation for %q used the wrong model: %d %s", selected, res.Code, res.Body)
		}
	}
	generate("deepseek-chat", "deepseek-chat", "live")
	generate("qwen-long", "qwen-long", "live")
	generate("custom-review", "vendor/custom-review", "live")
	generate("qwen-turbo", "qwen-turbo", "simulated")
	if calls.Load() != 3 {
		t.Fatalf("expected one routed request per configured selection, got %d", calls.Load())
	}
	qwenRateLimited.Store(true)
	generate("qwen-long", "deepseek-chat", "live")
	var fallback, primary model.ModelCallLog
	if err := api.DB.Where("project_id = ? AND scene = ? AND is_fallback = ?", "proj-a", "planning_candidates_generate", true).Take(&fallback).Error; err != nil {
		t.Fatal(err)
	}
	if err := api.DB.Where("call_id = ? AND attempt_no = 1", fallback.CallID).Take(&primary).Error; err != nil {
		t.Fatal(err)
	}
	if primary.ProviderUsed != "qwen" || primary.ModelName != "qwen-long" || primary.Status != "failed" ||
		fallback.ProviderUsed != "deepseek" || fallback.ModelName != "deepseek-chat" || fallback.Status != "ok" || fallback.CostCNY == nil || *fallback.CostCNY != 0.00006 {
		t.Fatalf("wrong recorded providers, status or cost: primary=%+v fallback=%+v", primary, fallback)
	}
}

func setupPlanningAPI(t *testing.T) (*API, func(method, path, body, token, scope string) *httptest.ResponseRecorder, string, string) {
	t.Helper()
	t.Setenv("CONFIG_PATH", "../../config.yaml")
	t.Setenv("API_NODES_CONFIG", "")
	t.Setenv("JWT_SECRET", strings.Repeat("a", 40))
	t.Setenv("RAG_SERVICE_TOKEN", strings.Repeat("b", 40))
	t.Setenv("APP_PROFILE", "demo")
	t.Setenv("DEMO_QUICK_SWITCH", "true")
	t.Setenv("LLM_MODE", "mock")
	t.Setenv("DB_DRIVER", "sqlite")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	db, err := model.Open("sqlite", filepath.Join(t.TempDir(), "plan.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := model.Seed(db, "demo"); err != nil {
		t.Fatal(err)
	}
	cfg.Server.Upload = t.TempDir()
	api := New(db, cfg)
	srv := api.Routes()

	call := func(method, path, body, token, scope string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if scope != "" {
			req.Header.Set("X-Project-ID", scope)
		}
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		return rr
	}
	token := func(preset string) string {
		r := call("POST", "/auth/demo-switch", jsonText(map[string]string{"preset": preset}), "", "")
		var env struct {
			Data struct{ Token string }
		}
		if err := json.Unmarshal(r.Body.Bytes(), &env); err != nil || env.Data.Token == "" {
			t.Fatalf("demo-switch failed: %s", r.Body.String())
		}
		return env.Data.Token
	}
	return api, call, token("student_lin"), token("mentor_zhu")
}

func decodeEnvelope[T any](t *testing.T, rr *httptest.ResponseRecorder) (int, T) {
	t.Helper()
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    T      `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatalf("invalid json response (%d): %s", rr.Code, rr.Body.String())
	}
	return env.Code, env.Data
}

func TestPlanningA04Routes(t *testing.T) {
	_, call, stu, mentor := setupPlanningAPI(t)

	// 1. Access isolation & role boundaries.
	if r := call("GET", "/projects/proj-a/planning/config", "", stu, "proj-b"); r.Code != 403 {
		t.Fatalf("expected 403 scope conflict, got %d %s", r.Code, r.Body)
	}
	if r := call("GET", "/projects/proj-zhang/planning/config", "", stu, "proj-zhang"); r.Code != 403 {
		t.Fatalf("expected 403 non-member, got %d %s", r.Code, r.Body)
	}
	if r := call("GET", "/projects/proj-a/planning/config", "", mentor, "proj-a"); r.Code != 403 {
		t.Fatalf("expected 403 mentor blocked on planning config, got %d %s", r.Code, r.Body)
	}

	// 2. GET /planning/config returns parsed datasets array.
	r := call("GET", "/projects/proj-a/planning/config", "", stu, "proj-a")
	if r.Code != 200 {
		t.Fatalf("GET planning/config: %d %s", r.Code, r.Body)
	}
	code, cfg := decodeEnvelope[service.PlanningConfigDTO](t, r)
	if code != 0 || cfg.MentorMode != "multiple" || len(cfg.Datasets) != 2 {
		t.Fatalf("unexpected planning config: %+v", cfg)
	}

	// 3. Weight switching (job vs academic) & hard-gate exclusion.
	rJob := call("GET", "/projects/proj-a/planning/candidates?mode=job", "", stu, "proj-a")
	if rJob.Code != 200 {
		t.Fatalf("GET candidates job: %d %s", rJob.Code, rJob.Body)
	}
	_, jobList := decodeEnvelope[[]service.CandidateTopicDTO](t, rJob)
	if len(jobList) != 4 {
		t.Fatalf("expected 4 candidates, got %d", len(jobList))
	}
	if jobList[0].ID != "c1" || jobList[0].CompositeScore == nil || *jobList[0].CompositeScore != 4.53 {
		t.Fatalf("expected c1 job score 4.53 first, got %+v", jobList[0])
	}
	unselectableCount := 0
	for _, c := range jobList {
		if !c.Selectable {
			unselectableCount++
			if c.CompositeScore != nil {
				t.Fatalf("blocked candidate %s must have null composite_score", c.ID)
			}
		}
	}
	if unselectableCount != 2 {
		t.Fatalf("expected 2 blocked candidates, got %d", unselectableCount)
	}

	rAcad := call("GET", "/projects/proj-a/planning/candidates?mode=academic", "", stu, "proj-a")
	if rAcad.Code != 200 {
		t.Fatalf("GET candidates academic: %d %s", rAcad.Code, rAcad.Body)
	}
	_, acadList := decodeEnvelope[[]service.CandidateTopicDTO](t, rAcad)
	if acadList[0].ID != "c1" || acadList[0].CompositeScore == nil || *acadList[0].CompositeScore != 4.38 {
		t.Fatalf("expected c1 academic score 4.38, got %+v", acadList[0])
	}

	if badMode := call("GET", "/projects/proj-a/planning/candidates?mode=invalid", "", stu, "proj-a"); badMode.Code != 400 {
		t.Fatalf("expected 400 invalid mode, got %d", badMode.Code)
	}

	// 4. Selecting data_pending / over_budget candidate must return 400 / 40010.
	for _, cid := range []string{"c3", "c4"} {
		rSel := call("POST", "/projects/proj-a/planning/candidates/"+cid+"/select", `{}`, stu, "proj-a")
		bCode, _ := decodeEnvelope[any](t, rSel)
		if rSel.Code != 400 || bCode != 40010 {
			t.Fatalf("selecting %s expected 400/40010, got %d/%d %s", cid, rSel.Code, bCode, rSel.Body)
		}
	}

	// 5. Creating a new candidate returns 201 and evaluates gate/scores.
	rCreate := call("POST", "/projects/proj-a/planning/candidates", jsonText(map[string]string{
		"title":      "基于分差门控的动态候选裁剪重排",
		"source_tag": "学生自拟候选",
		"reason":     "在单卡 4090 上进一步降低长尾延迟",
	}), stu, "proj-a")
	if rCreate.Code != 201 {
		t.Fatalf("POST candidates: %d %s", rCreate.Code, rCreate.Body)
	}
	_, created := decodeEnvelope[service.CandidateTopicDTO](t, rCreate)
	if created.Code != "候选 05" || !created.Selectable || created.CompositeScore == nil {
		t.Fatalf("unexpected created candidate: %+v", created)
	}

	// 6. Selecting ready candidate c2 in multiple mode updates research_question & selection.
	rSel2 := call("POST", "/projects/proj-a/planning/candidates/c2/select", `{}`, stu, "proj-a")
	if rSel2.Code != 200 {
		t.Fatalf("select c2 failed: %d %s", rSel2.Code, rSel2.Body)
	}
	_, selRes := decodeEnvelope[service.SelectCandidateResult](t, rSel2)
	if selRes.SelectedCandidateID != "c2" || selRes.ResearchQuestion == "" {
		t.Fatalf("unexpected select result: %+v", selRes)
	}

	// 7. PUT /planning/config switches mentor_mode to fixed and syncs projects overview.
	rPut := call("PUT", "/projects/proj-a/planning/config", jsonText(map[string]any{
		"mentor_mode": "fixed",
		"career_goal": "算法研发与系统优化",
	}), stu, "proj-a")
	if rPut.Code != 200 {
		t.Fatalf("PUT planning/config: %d %s", rPut.Code, rPut.Body)
	}
	rOv := call("GET", "/projects/proj-a/overview", "", stu, "proj-a")
	var ov map[string]any
	_, ov = decodeEnvelope[map[string]any](t, rOv)
	if ov["mentor_mode"] != "fixed" || ov["career_goal"] != "算法研发与系统优化" {
		t.Fatalf("overview did not sync planning config: %+v", ov)
	}
	origName := ov["name"]

	// 8. Fixed mode blocks switching to c1 without sub_question, allows sub_question refinement without changing projects.name.
	if rSwitch := call("POST", "/projects/proj-a/planning/candidates/c1/select", `{}`, stu, "proj-a"); rSwitch.Code != 400 {
		t.Fatalf("expected 400 switching topic in fixed mode, got %d %s", rSwitch.Code, rSwitch.Body)
	}
	rRefine := call("POST", "/projects/proj-a/planning/candidates/c2/select", jsonText(map[string]string{
		"sub_question": "单卡条件下动态阈值裁剪能否稳定降低 30% 延迟？",
	}), stu, "proj-a")
	if rRefine.Code != 200 {
		t.Fatalf("fixed mode sub_question refine failed: %d %s", rRefine.Code, rRefine.Body)
	}
	rOvAfter := call("GET", "/projects/proj-a/overview", "", stu, "proj-a")
	_, ovAfter := decodeEnvelope[map[string]any](t, rOvAfter)
	if ovAfter["name"] != origName {
		t.Fatalf("fixed mode must not alter projects.name: %v vs %v", ovAfter["name"], origName)
	}
	if ovAfter["research_question"] != "单卡条件下动态阈值裁剪能否稳定降低 30% 延迟？" {
		t.Fatalf("research_question not updated: %v", ovAfter["research_question"])
	}

	// 9. Stage drafts generation & confirmation preserves done task E01 and increments version.
	rGen := call("POST", "/projects/proj-a/planning/stages/generate", `{}`, stu, "proj-a")
	if rGen.Code != 200 {
		t.Fatalf("generate stages failed: %d %s", rGen.Code, rGen.Body)
	}
	_, drafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, rGen)
	if len(drafts) != 4 {
		t.Fatalf("expected 4 stage drafts, got %d", len(drafts))
	}
	drafts[2].Title = "E03 消融与显著性检验（草案确认）"
	rConfirm := call("POST", "/projects/proj-a/planning/stages/confirm", jsonText(service.ConfirmStagesInput{
		BaseVersion: drafts[0].BaseVersion,
		Stages:      drafts,
	}), stu, "proj-a")
	if rConfirm.Code != 200 {
		t.Fatalf("confirm stages failed: %d %s", rConfirm.Code, rConfirm.Body)
	}
	_, confirmRes := decodeEnvelope[service.ConfirmStagesResult](t, rConfirm)
	if confirmRes.VersionTag != "v3.0" || confirmRes.Count != 4 {
		t.Fatalf("unexpected confirm result: %+v", confirmRes)
	}
}

func TestPlanningStageConfirmationMergesByID(t *testing.T) {
	_, call, student, _ := setupPlanningAPI(t)
	const project = "proj-a"
	const schedulePath = "/projects/proj-a/schedule"
	const stagePath = "/projects/proj-a/planning/stages"

	loadDrafts := func() []service.PlanningStageDraftDTO {
		res := call("POST", stagePath+"/generate", `{}`, student, project)
		if res.Code != 200 {
			t.Fatalf("generate drafts: %d %s", res.Code, res.Body)
		}
		_, drafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, res)
		if len(drafts) != 4 {
			t.Fatalf("expected four drafts, got %+v", drafts)
		}
		return drafts
	}
	stale := loadDrafts()
	_, schedule := decodeEnvelope[service.ScheduleResponseDTO](t, call("GET", schedulePath, "", student, project))
	schedule.Stages = append(schedule.Stages, service.PlanStageDTO{
		TaskCode: "Z99", Title: "单独录入的待办", WeekRange: "开题节点",
		Status: "pending", ProgressNote: "等待导师复核",
	})
	res := call("PUT", schedulePath, jsonText(service.UpdateScheduleInput{
		BaseVersion: schedule.CurrentVersion, Stages: schedule.Stages,
	}), student, project)
	if res.Code != 200 {
		t.Fatalf("add independent task: %d %s", res.Code, res.Body)
	}
	_, newer := decodeEnvelope[service.ScheduleResponseDTO](t, res)
	staleRequest := service.ConfirmStagesInput{BaseVersion: stale[0].BaseVersion, Stages: stale}
	res = call("POST", stagePath+"/confirm", jsonText(staleRequest), student, project)
	if code, _ := decodeEnvelope[any](t, res); res.Code != 409 || code != 40901 {
		t.Fatalf("expected stale draft conflict: %d %s", res.Code, res.Body)
	}
	_, afterConflict := decodeEnvelope[service.ScheduleResponseDTO](t, call("GET", schedulePath, "", student, project))
	if afterConflict.CurrentVersion != newer.CurrentVersion || len(afterConflict.Stages) != 5 {
		t.Fatalf("stale draft changed the schedule: %+v", afterConflict)
	}

	fresh := loadDrafts()
	if fresh[1].StageID != newer.Stages[1].ID || fresh[1].BaseVersion != newer.CurrentVersion {
		t.Fatalf("draft missing task ID or base version: %+v", fresh[1])
	}
	fresh[0].Title = "草案中的改写不能覆盖已完成任务"
	fresh[1].TaskCode = "E20"
	fresh[1].Title = "更新实验任务"
	res = call("POST", stagePath+"/confirm", jsonText(service.ConfirmStagesInput{
		BaseVersion: fresh[0].BaseVersion, Stages: fresh,
	}), student, project)
	if res.Code != 200 {
		t.Fatalf("confirm fresh drafts: %d %s", res.Code, res.Body)
	}
	_, saved := decodeEnvelope[service.ScheduleResponseDTO](t, call("GET", schedulePath, "", student, project))
	if saved.CurrentVersion != "v4.0" || len(saved.Stages) != 5 {
		t.Fatalf("expected new version with five tasks: %+v", saved)
	}
	for _, stage := range saved.Stages {
		switch stage.TaskCode {
		case "E01":
			if stage.Status != "done" || stage.Title != newer.Stages[0].Title {
				t.Fatalf("completed task changed: %+v", stage)
			}
		case "E20":
			if stage.ID != newer.Stages[1].ID || stage.ProgressNote != newer.Stages[1].ProgressNote || stage.Deliverable != newer.Stages[1].Deliverable {
				t.Fatalf("edited task lost its ID, progress, or deliverable: %+v", stage)
			}
		case "Z99":
			if stage.ID != newer.Stages[4].ID || stage.ProgressNote != "等待导师复核" {
				t.Fatalf("omitted task changed: %+v", stage)
			}
		default:
			continue
		}
	}
	if saved.Stages[1].TaskCode != "E20" || saved.Stages[4].TaskCode != "Z99" {
		t.Fatalf("edited or omitted task missing: %+v", saved.Stages)
	}
	res = call("PUT", schedulePath, jsonText(service.UpdateScheduleInput{
		BaseVersion: saved.CurrentVersion, Stages: saved.Stages[:4],
	}), student, project)
	_, explicitDeletion := decodeEnvelope[service.ScheduleResponseDTO](t, res)
	if res.Code != 200 || len(explicitDeletion.Stages) != 4 || explicitDeletion.CurrentVersion != "v5.0" {
		t.Fatalf("explicit removal must still work in the schedule editor: %d %s", res.Code, res.Body)
	}
}

func TestScheduleA06Routes(t *testing.T) {
	_, call, stu, mentor := setupPlanningAPI(t)

	// 1. Mentor has read-only GET on /schedule, forbidden on PUT /schedule and GET /schedule/versions.
	rMentorGet := call("GET", "/projects/proj-a/schedule", "", mentor, "proj-a")
	if rMentorGet.Code != 200 {
		t.Fatalf("mentor GET schedule expected 200, got %d %s", rMentorGet.Code, rMentorGet.Body)
	}
	if rMentorPut := call("PUT", "/projects/proj-a/schedule", `{}`, mentor, "proj-a"); rMentorPut.Code != 403 {
		t.Fatalf("mentor PUT schedule expected 403, got %d", rMentorPut.Code)
	}
	if rMentorVer := call("GET", "/projects/proj-a/schedule/versions", "", mentor, "proj-a"); rMentorVer.Code != 403 {
		t.Fatalf("mentor GET schedule/versions expected 403, got %d", rMentorVer.Code)
	}

	// 2. Student GET /schedule returns current_version + stages with derived start_slot/span_slots.
	rGet := call("GET", "/projects/proj-a/schedule", "", stu, "proj-a")
	if rGet.Code != 200 {
		t.Fatalf("GET schedule: %d %s", rGet.Code, rGet.Body)
	}
	_, sched := decodeEnvelope[service.ScheduleResponseDTO](t, rGet)
	if sched.CurrentVersion != "v2.0" || len(sched.Stages) != 4 {
		t.Fatalf("unexpected schedule: %+v", sched)
	}
	if sched.Stages[0].TaskCode != "E01" || sched.Stages[0].StartSlot != 0 || sched.Stages[0].SpanSlots != 1 {
		t.Fatalf("unexpected derived slots for E01: %+v", sched.Stages[0])
	}

	// 3. Optimistic concurrency conflict returns 409 / 40901.
	rStale := call("PUT", "/projects/proj-a/schedule", jsonText(map[string]any{
		"base_version":   "v1.0",
		"change_summary": "过期版本提交",
		"stages":         sched.Stages,
	}), stu, "proj-a")
	staleCode, _ := decodeEnvelope[any](t, rStale)
	if rStale.Code != 409 || staleCode != 40901 {
		t.Fatalf("expected 409/40901 for stale version, got %d/%d %s", rStale.Code, staleCode, rStale.Body)
	}

	// 4. Attempting to modify a done task (E01) must be rejected.
	tampered := make([]service.PlanStageDTO, len(sched.Stages))
	copy(tampered, sched.Stages)
	tampered[0].Title = "试图改写已完成任务"
	if rTamper := call("PUT", "/projects/proj-a/schedule", jsonText(map[string]any{
		"base_version":   "v2.0",
		"change_summary": "改写 E01",
		"stages":         tampered,
	}), stu, "proj-a"); rTamper.Code != 400 {
		t.Fatalf("expected 400 when tampering done task, got %d %s", rTamper.Code, rTamper.Body)
	}

	// 5. Attempting to delete a done task (E01) must be rejected.
	if rDeleteDone := call("PUT", "/projects/proj-a/schedule", jsonText(map[string]any{
		"base_version":   "v2.0",
		"change_summary": "删除 E01",
		"stages":         sched.Stages[1:],
	}), stu, "proj-a"); rDeleteDone.Code != 400 {
		t.Fatalf("expected 400 when deleting done task, got %d %s", rDeleteDone.Code, rDeleteDone.Body)
	}

	// 6. Valid revision: keep E01 intact, mark E02 done, update E03 progress, add T05.
	updatedStages := make([]service.PlanStageDTO, len(sched.Stages))
	copy(updatedStages, sched.Stages)
	updatedStages[1].Status = "done"
	updatedStages[1].ProgressNote = "复现与掉点定位完成"
	updatedStages[2].ProgressNote = "正在执行单变量对照"
	updatedStages = append(updatedStages, service.PlanStageDTO{
		TaskCode:     "T05",
		Title:        "T05 补充显著性检验脚本",
		WeekRange:    "第11—13周",
		Deliverable:  "p-value 统计报表",
		Status:       "pending",
		ProgressNote: "待开展",
	})

	rSave := call("PUT", "/projects/proj-a/schedule", jsonText(map[string]any{
		"base_version":   "v2.0",
		"change_summary": "标记 E02 完成并新增显著性检验任务",
		"stages":         updatedStages,
	}), stu, "proj-a")
	if rSave.Code != 200 {
		t.Fatalf("PUT schedule failed: %d %s", rSave.Code, rSave.Body)
	}
	_, saved := decodeEnvelope[service.ScheduleResponseDTO](t, rSave)
	if saved.CurrentVersion != "v3.0" || len(saved.Stages) != 5 {
		t.Fatalf("unexpected saved schedule: %+v", saved)
	}

	// 7. GET /schedule/versions returns newest-first immutable snapshots including v3.0.
	rVers := call("GET", "/projects/proj-a/schedule/versions", "", stu, "proj-a")
	if rVers.Code != 200 {
		t.Fatalf("GET schedule/versions: %d %s", rVers.Code, rVers.Body)
	}
	_, versions := decodeEnvelope[[]service.PlanVersionDTO](t, rVers)
	if len(versions) != 3 || versions[0].VersionTag != "v3.0" || len(versions[0].SnapshotTasks) != 5 {
		t.Fatalf("unexpected versions list: %+v", versions)
	}
	if versions[1].VersionTag != "v2.0" || len(versions[1].SnapshotTasks) != 4 {
		t.Fatalf("v2.0 snapshot must remain immutable: %+v", versions[1])
	}
	if versions[1].SnapshotTasks[0].WeekRange != nil {
		t.Fatal("legacy snapshots must not pick up current schedule details")
	}

	for i := range saved.Stages {
		if saved.Stages[i].TaskCode == "T05" {
			saved.Stages[i].WeekRange = "第14—16周"
		}
	}
	rReschedule := call("PUT", "/projects/proj-a/schedule", jsonText(service.UpdateScheduleInput{
		BaseVersion: saved.CurrentVersion, Stages: saved.Stages,
	}), stu, "proj-a")
	if rReschedule.Code != 200 {
		t.Fatalf("reschedule T05: %d %s", rReschedule.Code, rReschedule.Body)
	}
	rVers = call("GET", "/projects/proj-a/schedule/versions", "", stu, "proj-a")
	_, versions = decodeEnvelope[[]service.PlanVersionDTO](t, rVers)
	for i, want := range []string{"第14—16周", "第11—13周"} {
		if len(versions) <= i {
			t.Fatalf("missing revision: %+v", versions)
		}
		var task service.SnapshotTaskDTO
		for _, row := range versions[i].SnapshotTasks {
			if row.TaskCode == "T05" {
				task = row
				break
			}
		}
		if task.WeekRange == nil || *task.WeekRange != want ||
			task.Deliverable == nil || *task.Deliverable != "p-value 统计报表" ||
			task.ProgressNote == nil || *task.ProgressNote != "待开展" {
			t.Fatalf("unexpected saved details for T05 in %s: %+v", versions[i].VersionTag, task)
		}
	}
}

type stubDeepSeekRouter struct {
	replies map[string]string
	calls   int
}

func (s *stubDeepSeekRouter) Stream(_ context.Context, tier, _, prompt string, delta func(string) error) (*service.Usage, error) {
	return s.StreamWithSystem(context.Background(), tier, "primary", "", prompt, delta)
}

func (s *stubDeepSeekRouter) StreamWithSystem(_ context.Context, _, _, _, prompt string, delta func(string) error) (*service.Usage, error) {
	s.calls++
	for key, reply := range s.replies {
		if strings.Contains(prompt, key) {
			if err := delta(reply); err != nil {
				return nil, err
			}
			return &service.Usage{In: 240, Out: 120}, nil
		}
	}
	return nil, nil
}

func TestDeepSeekPlanningAndIdeationRoutes(t *testing.T) {
	api, call, stu, mentor := setupPlanningAPI(t)

	// 1. Access control on new routes.
	if r := call("POST", "/projects/ideate", `{"prompt":"低延迟检索"}`, mentor, ""); r.Code != 403 {
		t.Fatalf("mentor ideate expected 403, got %d", r.Code)
	}
	if r := call("POST", "/projects/ideate", `{"prompt":""}`, stu, ""); r.Code != 400 {
		t.Fatalf("empty prompt ideate expected 400, got %d", r.Code)
	}
	if r := call("POST", "/projects/proj-a/planning/candidates/generate", `{}`, stu, "proj-b"); r.Code != 403 {
		t.Fatalf("scope conflict candidates/generate expected 403, got %d", r.Code)
	}
	if r := call("POST", "/projects/proj-a/planning/candidates/generate", `{}`, mentor, "proj-a"); r.Code != 403 {
		t.Fatalf("mentor candidates/generate expected 403, got %d", r.Code)
	}

	// 1b. Simulated AI model catalog & OpenAI-compatible mock-chat micro-endpoint.
	rModels := call("GET", "/ai/models", "", stu, "")
	if rModels.Code != 200 {
		t.Fatalf("GET /ai/models failed: %d %s", rModels.Code, rModels.Body)
	}
	_, models := decodeEnvelope[[]map[string]any](t, rModels)
	if len(models) < 4 {
		t.Fatalf("expected multi-model catalog, got %+v", models)
	}
	rMockChat := call("POST", "/ai/mock-chat/completions", jsonText(map[string]any{
		"model":    "qwen-coder-plus",
		"stream":   false,
		"messages": []map[string]string{{"role": "user", "content": "帮我规划一个单卡 RAG 评测实验"}},
	}), stu, "")
	if rMockChat.Code != 200 || !strings.Contains(rMockChat.Body.String(), `"model":"qwen-coder-plus"`) {
		t.Fatalf("POST /ai/mock-chat/completions failed: %d %s", rMockChat.Code, rMockChat.Body)
	}
	rMockStream := call("POST", "/ai/mock-chat/completions", jsonText(map[string]any{
		"model":    "deepseek-chat",
		"stream":   true,
		"messages": []map[string]string{{"role": "user", "content": "测试流式输出"}},
	}), stu, "")
	if rMockStream.Code != 200 || !strings.Contains(rMockStream.Body.String(), "data: [DONE]") {
		t.Fatalf("streaming mock-chat failed: %d %s", rMockStream.Code, rMockStream.Body)
	}

	// 2. Simulated multi-model mode works cleanly without external API key.
	rSim := call("POST", "/projects/ideate", jsonText(map[string]any{
		"prompt": "单卡中文知识库检索增强与重排序优化",
		"model":  "qwen-long",
		"count":  2,
	}), stu, "")
	if rSim.Code != 200 {
		t.Fatalf("ideate simulated failed: %d %s", rSim.Code, rSim.Body)
	}
	_, simRes := decodeEnvelope[service.IdeateProjectsResult](t, rSim)
	if len(simRes.Proposals) != 2 || simRes.Meta.Source != "simulated" || simRes.Meta.ModelName != "qwen-long" {
		t.Fatalf("unexpected simulated ideate result: %+v", simRes)
	}

	// 3. Enable live DeepSeek stub and verify ideation + candidate generation + custom stage planning.
	api.Cfg.Router.Mode = "live"
	api.Cfg.Router.Tiers = map[string]config.Pair{
		"light": {
			Primary: config.Endpoint{Provider: "deepseek", Model: "deepseek-chat", InputPrice: 2, OutputPrice: 8},
			Backup:  config.Endpoint{Provider: "deepseek", Model: "deepseek-chat", InputPrice: 2, OutputPrice: 8},
		},
		"reasoning": {
			Primary: config.Endpoint{Provider: "deepseek", Model: "deepseek-reasoner", InputPrice: 4, OutputPrice: 16},
			Backup:  config.Endpoint{Provider: "deepseek", Model: "deepseek-chat", InputPrice: 2, OutputPrice: 8},
		},
	}
	api.Planning.Cfg = api.Cfg
	stub := &stubDeepSeekRouter{
		replies: map[string]string{
			"课题方案":        `[{"name":"基于动态剪枝的低延迟中文 RAG 重排研究","field":"自然语言处理 · 信息检索","research_question":"单卡 4090 下动态分数剪枝能否降低 40% 重排耗时？","mentor_mode":"open","gpu_spec":"RTX 4090 (24GB) × 1","career_goal":"算法工程就业","degree_req":"学位论文与开源基准","skill_focus":"延迟优化、消融实验","rationale":"单卡可完整复现且指标明确。","suggested_datasets":[{"name":"中文检索基准 v1.2","status":"ready"}],"initial_candidates":[{"title":"分差门控动态候选裁剪重排序","source_tag":"DeepSeek 构思","reason":"单卡可快速验证"}]}]`,
			"高质量候选研究方向":   `[{"title":"基于查询意图分类的自适应检索路由","source_tag":"DeepSeek · 结合论文A/B","reason":"单卡 4090 上避免简单题走重型重排，兼顾召回与速度","score_meaning":4.6,"score_innovation":4.5},{"title":"多卡集群百亿参数强化学习联合重排","source_tag":"DeepSeek · 拓展方向","reason":"需要 8张 A100 多卡集群长期训练","score_meaning":4.5,"score_innovation":4.8}]`,
			"循序渐进的阶段研究计划": `[{"id":"sd-1","stage_label":"第一阶段：基线锁定（第1—2周）","task_code":"E01","title":"试图篡改E01","week_range":"第1—3周","deliverable":"新交付物","description":"测试done保护","status":"pending"},{"id":"sd-2","stage_label":"第二阶段：动态剪枝实现（第3—6周）","task_code":"E02","title":"E02 动态分数剪枝模块实现","week_range":"第3—6周","deliverable":"延迟与召回折中曲线","description":"在单卡 4090 上实现分差门控裁剪并对比延迟变化。","status":"in_progress"},{"id":"sd-3","stage_label":"第三阶段：消融与显著性（第7—10周）","task_code":"E03","title":"E03 单变量消融与统计检验","week_range":"第7—10周","deliverable":"消融实验与 p-value 报表","description":"验证各组件独立贡献并补充配对 t 检验。","status":"pending"}]`,
		},
	}
	api.Model = stub

	// 3a. Live ideate + create project with initial candidates.
	rLiveIdeate := call("POST", "/projects/ideate", jsonText(map[string]any{
		"prompt":           "单卡低延迟中文 RAG 重排序",
		"count":            1,
		"model_preference": "chat",
	}), stu, "")
	if rLiveIdeate.Code != 200 {
		t.Fatalf("live ideate failed: %d %s", rLiveIdeate.Code, rLiveIdeate.Body)
	}
	_, liveIdeate := decodeEnvelope[service.IdeateProjectsResult](t, rLiveIdeate)
	if liveIdeate.Meta.Source != "live" || liveIdeate.Meta.ModelName != "deepseek-chat" || len(liveIdeate.Proposals) != 1 {
		t.Fatalf("unexpected live ideate result: %+v", liveIdeate)
	}
	p0 := liveIdeate.Proposals[0]
	rCreateProj := call("POST", "/projects", jsonText(map[string]any{
		"name":               p0.Name,
		"field":              p0.Field,
		"gpu_spec":           p0.GPUSpec,
		"career_goal":        p0.CareerGoal,
		"research_question":  p0.ResearchQuestion,
		"mentor_mode":        p0.MentorMode,
		"degree_req":         p0.DegreeReq,
		"skill_focus":        p0.SkillFocus,
		"datasets":           p0.SuggestedDatasets,
		"initial_candidates": p0.InitialCandidates,
	}), stu, "")
	if rCreateProj.Code != 201 {
		t.Fatalf("create project from proposal failed: %d %s", rCreateProj.Code, rCreateProj.Body)
	}
	_, createdProj := decodeEnvelope[map[string]any](t, rCreateProj)
	newPID, _ := createdProj["id"].(string)
	rNewCands := call("GET", "/projects/"+newPID+"/planning/candidates?mode=job", "", stu, newPID)
	_, newCands := decodeEnvelope[[]service.CandidateTopicDTO](t, rNewCands)
	if len(newCands) != 1 || newCands[0].Title != "分差门控动态候选裁剪重排序" {
		t.Fatalf("expected seeded initial candidate on new project, got %+v", newCands)
	}

	// 3b. Live candidate generation evaluates hard gates (over_budget blocked!) and persists.
	rGenCands := call("POST", "/projects/proj-a/planning/candidates/generate", jsonText(map[string]any{
		"prompt":           "围绕单卡延迟优化和前沿探索给建议",
		"count":            2,
		"include_papers":   true,
		"include_notes":    true,
		"mode":             "job",
		"model_preference": "chat",
	}), stu, "proj-a")
	if rGenCands.Code != 201 {
		t.Fatalf("candidates/generate failed: %d %s", rGenCands.Code, rGenCands.Body)
	}
	_, genCands := decodeEnvelope[service.GenerateCandidatesResult](t, rGenCands)
	if genCands.Meta.Source != "live" || len(genCands.Items) != 2 {
		t.Fatalf("unexpected generated candidates: %+v", genCands)
	}
	if !genCands.Items[0].Selectable || genCands.Items[1].Selectable || genCands.Items[1].GateStatus != "over_budget" {
		t.Fatalf("hard gate not enforced on AI generated candidates: %+v", genCands.Items)
	}

	// 3c. Live customized stage planning preserves done task E01 verbatim.
	rGenStages := call("POST", "/projects/proj-a/planning/stages/generate", jsonText(map[string]any{
		"prompt":           "重点验证动态剪枝和消融实验",
		"total_weeks":      10,
		"stage_count":      3,
		"model_preference": "reasoner",
		"force_regenerate": true,
	}), stu, "proj-a")
	if rGenStages.Code != 200 {
		t.Fatalf("custom stages/generate failed: %d %s", rGenStages.Code, rGenStages.Body)
	}
	_, stageDrafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, rGenStages)
	if len(stageDrafts) != 3 || stageDrafts[0].AISource != "live" || stageDrafts[0].AIModel != "deepseek-reasoner" {
		t.Fatalf("unexpected live stage drafts: %+v", stageDrafts)
	}
	if stageDrafts[0].Status != "done" || stageDrafts[0].Title != "E01 统一评测集与基线" {
		t.Fatalf("completed E01 must remain locked verbatim: %+v", stageDrafts[0])
	}
}

func TestFixedTopicAnalysisAndMentorSupervision(t *testing.T) {
	api, call, stu, mentor := setupPlanningAPI(t)

	// 1. Switch proj-a to fixed mode with empty mentor_topic_detail -> missing_fields must report required item.
	rPutCfg := call("PUT", "/projects/proj-a/planning/config", jsonText(map[string]any{
		"mentor_mode":         "fixed",
		"mentor_topic_detail": "",
		"keywords":            "",
	}), stu, "proj-a")
	if rPutCfg.Code != 200 {
		t.Fatalf("PUT planning/config failed: %d %s", rPutCfg.Code, rPutCfg.Body)
	}
	_, cfgDTO := decodeEnvelope[service.PlanningConfigDTO](t, rPutCfg)
	if cfgDTO.MentorMode != "fixed" || len(cfgDTO.MissingFields) == 0 || cfgDTO.MissingFields[0].Field != "mentor_topic_detail" {
		t.Fatalf("expected missing mentor_topic_detail in fixed mode, got %+v", cfgDTO)
	}

	// 2. Run POST /planning/fixed-analysis with supplemented teacher-specified topic & selectable model.
	rFixed := call("POST", "/projects/proj-a/planning/fixed-analysis", jsonText(map[string]any{
		"mentor_topic_detail": "单卡 RTX 4090 下基于分差门控的轻量查询改写与知识蒸馏重排序方法研究",
		"keywords":            "分差门控, 轻量重排序, 检索增强生成",
		"include_papers":      true,
		"include_notes":       true,
		"model":               "qwen-max",
	}), stu, "proj-a")
	if rFixed.Code != 200 {
		t.Fatalf("POST planning/fixed-analysis failed: %d %s", rFixed.Code, rFixed.Body)
	}
	_, fixedRes := decodeEnvelope[service.FixedTopicAnalysisResult](t, rFixed)
	if fixedRes.Meta.Source != "simulated" || fixedRes.Meta.ModelName != "qwen-max" {
		t.Fatalf("unexpected fixed-analysis meta: %+v", fixedRes.Meta)
	}
	if len(fixedRes.Analysis.ImplementationSteps) < 2 || fixedRes.Analysis.AcademicSignificance == "" || fixedRes.Analysis.PracticalSignificance == "" {
		t.Fatalf("incomplete fixed-topic analysis: %+v", fixedRes.Analysis)
	}

	// 3. Mentor overview exposes student's selected topic, mentor_mode, and stages_summary.
	rOv := call("GET", "/mentor/overview", "", mentor, "")
	if rOv.Code != 200 {
		t.Fatalf("GET /mentor/overview failed: %d %s", rOv.Code, rOv.Body)
	}
	_, mentorOv := decodeEnvelope[service.MentorOverviewDTO](t, rOv)
	if mentorOv.TotalStudents == 0 || len(mentorOv.Students) == 0 {
		t.Fatalf("expected mentored students in overview, got %+v", mentorOv)
	}
	var foundProjA *service.MentorStudentProgressDTO
	for i := range mentorOv.Students {
		if mentorOv.Students[i].ProjectID == "proj-a" {
			foundProjA = &mentorOv.Students[i]
			break
		}
	}
	if foundProjA == nil || foundProjA.MentorMode != "fixed" || len(foundProjA.StagesSummary) == 0 {
		t.Fatalf("mentor overview missing proj-a topic/progress details: %+v", foundProjA)
	}

	// 4. Mentor inspect returns topic, fixed_analysis, stages, synced experiments, while blocking private notes (40302).
	rInsp := call("GET", "/projects/proj-a/mentor/experiments", "", mentor, "proj-a")
	if rInsp.Code != 200 {
		t.Fatalf("GET mentor/experiments failed: %d %s", rInsp.Code, rInsp.Body)
	}
	_, insp := decodeEnvelope[service.MentorInspectDTO](t, rInsp)
	if insp.FixedAnalysis == nil || len(insp.Stages) == 0 || insp.SelectedQuestion == "" {
		t.Fatalf("mentor inspect missing fixed_analysis or stages: %+v", insp)
	}
	rPriv := call("GET", "/projects/proj-a/notes", "", mentor, "proj-a")
	privCode, _ := decodeEnvelope[any](t, rPriv)
	if rPriv.Code != 403 || privCode != 40302 {
		t.Fatalf("expected 403/40302 on student private notes for mentor, got %d/%d", rPriv.Code, privCode)
	}

	// 5. The acknowledgment and revision must commit together.
	rCreateFb := call("POST", "/projects/proj-a/feedbacks", jsonText(map[string]any{
		"target_ref": "计划任务 E02",
		"category":   "进度提醒",
		"content":    "建议先固定候选截断阈值，完成单跳与多跳分层耗时统计。",
	}), mentor, "proj-a")
	if rCreateFb.Code != 201 {
		t.Fatalf("POST feedbacks failed: %d %s", rCreateFb.Code, rCreateFb.Body)
	}
	_, createdFb := decodeEnvelope[service.MentorFeedbackDTO](t, rCreateFb)
	if createdFb.Status != "unread" || createdFb.Category != "进度提醒" {
		t.Fatalf("unexpected created feedback: %+v", createdFb)
	}

	// Mentor cannot confirm on behalf of student.
	if rBadConfirm := call("POST", "/projects/proj-a/feedbacks/"+createdFb.ID+"/confirm", `{}`, mentor, "proj-a"); rBadConfirm.Code != 403 {
		t.Fatalf("expected 403 when mentor confirms feedback, got %d", rBadConfirm.Code)
	}

	confirmPath := "/projects/proj-a/feedbacks/" + createdFb.ID + "/confirm"
	if err := api.DB.Exec(`CREATE TRIGGER reject_plan_version BEFORE INSERT ON plan_versions
		BEGIN SELECT RAISE(ABORT, 'cannot save schedule revision'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if failed := call("POST", confirmPath, `{}`, stu, "proj-a"); failed.Code != 500 {
		t.Fatalf("expected failed revision to fail acknowledgment: %d %s", failed.Code, failed.Body)
	}
	var unchanged model.MentorFeedback
	if err := api.DB.Where("id = ?", createdFb.ID).Take(&unchanged).Error; err != nil || unchanged.Status != "unread" {
		t.Fatalf("failed revision changed the feedback: %+v %v", unchanged, err)
	}
	if err := api.DB.Exec("DROP TRIGGER reject_plan_version").Error; err != nil {
		t.Fatal(err)
	}
	rConfirmFb := call("POST", confirmPath, `{"create_followup_task":true}`, stu, "proj-a")
	if rConfirmFb.Code != 200 {
		t.Fatalf("student confirm feedback failed: %d %s", rConfirmFb.Code, rConfirmFb.Body)
	}
	_, confirmedFb := decodeEnvelope[service.MentorFeedbackDTO](t, rConfirmFb)
	if confirmedFb.Status != "confirmed" || confirmedFb.ConfirmedAt == "" {
		t.Fatalf("expected confirmed feedback, got %+v", confirmedFb)
	}
	if retry := call("POST", confirmPath, `{}`, stu, "proj-a"); retry.Code != 200 {
		t.Fatalf("repeated acknowledgment failed: %d %s", retry.Code, retry.Body)
	}
	rSchedule := call("GET", "/projects/proj-a/schedule", "", stu, "proj-a")
	_, schedule := decodeEnvelope[service.ScheduleResponseDTO](t, rSchedule)
	if schedule.CurrentVersion != "v3.0" || len(schedule.Stages) != 4 ||
		schedule.Stages[1].TaskCode != "E02" || schedule.Stages[1].Status != "refining" {
		t.Fatalf("expected one revision with E02 refining: %+v", schedule)
	}
	rVersions := call("GET", "/projects/proj-a/schedule/versions", "", stu, "proj-a")
	_, versions := decodeEnvelope[[]service.PlanVersionDTO](t, rVersions)
	if len(versions) != 3 || versions[0].VersionTag != "v3.0" ||
		versions[0].SnapshotTasks[1].Status != "refining" || versions[1].SnapshotTasks[1].Status != "in_progress" {
		t.Fatalf("expected current and previous snapshot states: %+v", versions)
	}
}
