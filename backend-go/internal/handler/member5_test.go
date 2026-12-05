package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"researchai/internal/config"
	"researchai/internal/model"
	"researchai/internal/router"
	"researchai/internal/service"
	"strings"
	"sync/atomic"
	"testing"
)

type stubRetrieval struct {
	hits []service.Hit
}

func (s stubRetrieval) Search(_ context.Context, _, _, _ string, _ map[string]int) ([]service.Hit, error) {
	return s.hits, nil
}

func setupMember5API(t *testing.T, mode string) (*API, func(method, path, body, token, scope string) *httptest.ResponseRecorder, func(preset string) string) {
	t.Helper()
	t.Setenv("CONFIG_PATH", "../../config.yaml")
	t.Setenv("JWT_SECRET", strings.Repeat("a", 40))
	t.Setenv("RAG_SERVICE_TOKEN", strings.Repeat("b", 40))
	t.Setenv("APP_PROFILE", "demo")
	t.Setenv("DEMO_QUICK_SWITCH", "true")
	t.Setenv("LLM_MODE", mode)
	t.Setenv("DB_DRIVER", "sqlite")
	t.Setenv("API_NODES_CONFIG", "")
	t.Setenv("UPLOAD_DIR", t.TempDir())
	if mode == "live" {
		path := filepath.Join(t.TempDir(), "api-nodes.yaml")
		const nodes = `tiers:
  light:
    primary: &light {provider: openai_compat, base_url: 'https://example.invalid/v1', api_key: test-key, model: fixture-light, input_price_per_1m: 0.3, output_price_per_1m: 0.6}
    backup: &backup {provider: openai_compat, base_url: 'https://example.invalid/v1', api_key: test-key, model: fixture-backup, input_price_per_1m: 1.0, output_price_per_1m: 2.0}
  long_context: {primary: *light, backup: *backup}
  reasoning:
    primary: {provider: openai_compat, base_url: 'https://example.invalid/v1', api_key: test-key, model: fixture-reasoning, input_price_per_1m: 4.0, output_price_per_1m: 16.0}
    backup: *backup
  code: {primary: *light, backup: *backup}
`
		if err := os.WriteFile(path, []byte(nodes), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("API_NODES_CONFIG", path)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	db, err := model.Open("sqlite", filepath.Join(t.TempDir(), "m5.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := model.Seed(db, "demo"); err != nil {
		t.Fatal(err)
	}
	api := New(db, cfg)
	api.RecFixtureDir = filepath.Join("..", "..", "..", "contracts", "fixtures", "recommendations")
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
		var env struct{ Data struct{ Token string } }
		_ = json.Unmarshal(r.Body.Bytes(), &env)
		if env.Data.Token == "" {
			t.Fatalf("demo-switch %s failed: %s", preset, r.Body.String())
		}
		return env.Data.Token
	}
	return api, call, token
}

func TestMember5_A05_QA_Verification_History_And_Convert(t *testing.T) {
	api, call, token := setupMember5API(t, "live")
	stu := token("student_lin")
	mentor := token("mentor_zhu")

	// Insert a real parsed paper into proj-a.
	if err := api.DB.Exec("INSERT INTO papers(id,project_id,code,title,file_path,page_count,index_version,parse_status,is_sample) VALUES('p-real-1','proj-a','论文R1','Real Paper','proj-a/p-real-1.pdf',5,1,'ready',FALSE)").Error; err != nil {
		t.Fatal(err)
	}
	if err := api.DB.Exec("INSERT INTO paper_pages(id,project_id,paper_id,page_no,content) VALUES('pp-r1-2','proj-a','p-real-1',2,'查询重写可将复杂题召回率提升至 86.1%')").Error; err != nil {
		t.Fatal(err)
	}

	api.Retrieval = stubRetrieval{hits: []service.Hit{
		{PaperID: "p-real-1", PaperCode: "论文R1", PageNo: 2, Excerpt: "查询重写可将复杂题召回率提升至 86.1%", Score: 0.9, Version: 1},
	}}
	// FakeRouter simulates fallback before first delta and emits 1 valid paper anchor, 1 valid exp anchor, and 1 out-of-range paper anchor.
	api.Model = router.NewFakeRouter(router.FakeBehavior{
		FailPrimaryBeforeBody: true,
		BackupChunks: []string{
			"依据 [[paper:p-real-1:2|论文R1 p.2]] 和 [[exp:exp-e02-v21:v2.1|实验 E02 v2.1]]，",
			"另附越界页码 [[paper:p-real-1:99|论文R1 p.99]]。",
		},
		BackupUsage: &service.Usage{In: 1200, Out: 300},
	})

	reqBody := jsonText(map[string]any{
		"query":             "为什么 E02 复杂多步题召回下降？",
		"scope":             map[string]any{"paper_ids": []string{"p-real-1"}, "experiment_ids": []string{"exp-e02-v21"}},
		"client_request_id": "a05-req-1",
	})
	rr := call("POST", "/projects/proj-a/qa/stream", reqBody, stu, "proj-a")
	if rr.Code != 200 {
		t.Fatalf("qa stream failed: %d %s", rr.Code, rr.Body.String())
	}
	bodyStr := rr.Body.String()
	for _, mustContain := range []string{`"status":"fallback"`, `"status":"completed"`, `"verified":true`, `"verified":false`, `"page_no":99`} {
		if !strings.Contains(bodyStr, mustContain) {
			t.Fatalf("SSE output missing %s:\n%s", mustContain, bodyStr)
		}
	}

	// Fetch sessions and messages; verify trace steps are deduplicated (1..4) and extract message_id.
	sessRR := call("GET", "/projects/proj-a/qa/sessions", "", stu, "proj-a")
	var sessEnv struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(sessRR.Body.Bytes(), &sessEnv)
	if len(sessEnv.Data) == 0 {
		t.Fatalf("no session created: %s", sessRR.Body.String())
	}
	sid := sessEnv.Data[0].ID

	msgRR := call("GET", "/projects/proj-a/qa/sessions/"+sid+"/messages", "", stu, "proj-a")
	var msgEnv struct {
		Data []struct {
			ID        string            `json:"id"`
			Role      string            `json:"role"`
			Status    string            `json:"status"`
			Trace     []map[string]any  `json:"trace"`
			Citations []router.Citation `json:"citations"`
		} `json:"data"`
	}
	_ = json.Unmarshal(msgRR.Body.Bytes(), &msgEnv)
	var assistantID string
	for _, m := range msgEnv.Data {
		if m.Role == "assistant" {
			assistantID = m.ID
			if len(m.Trace) != 4 {
				t.Fatalf("expected 4 deduplicated trace steps in history, got %d: %+v", len(m.Trace), m.Trace)
			}
			if len(m.Citations) != 3 {
				t.Fatalf("expected 3 citations, got %d: %+v", len(m.Citations), m.Citations)
			}
		}
	}
	if assistantID == "" {
		t.Fatal("assistant message not found")
	}

	// Convert completed message to note twice -> idempotent!
	var notesBefore int64
	api.DB.Table("notes").Where("project_id='proj-a'").Count(&notesBefore)

	c1 := call("POST", "/projects/proj-a/qa/messages/"+assistantID+"/convert", `{"target":"note"}`, stu, "proj-a")
	c2 := call("POST", "/projects/proj-a/qa/messages/"+assistantID+"/convert", `{"target":"note"}`, stu, "proj-a")
	if c1.Code != 200 || c2.Code != 200 {
		t.Fatalf("convert note failed: %d/%d %s", c1.Code, c2.Code, c1.Body.String())
	}
	var conv1, conv2 struct {
		Data service.ConvertResult `json:"data"`
	}
	_ = json.Unmarshal(c1.Body.Bytes(), &conv1)
	_ = json.Unmarshal(c2.Body.Bytes(), &conv2)
	if conv1.Data.CreatedID == "" || conv1.Data.CreatedID != conv2.Data.CreatedID {
		t.Fatalf("note convert not idempotent: %+v vs %+v", conv1.Data, conv2.Data)
	}
	var notesAfter int64
	api.DB.Table("notes").Where("project_id='proj-a'").Count(&notesAfter)
	if notesAfter != notesBefore+1 {
		t.Fatalf("expected exactly +1 note, got %d -> %d", notesBefore, notesAfter)
	}

	// Convert completed message to task twice -> idempotent!
	var stagesBefore int64
	api.DB.Table("plan_stages").Where("project_id='proj-a'").Count(&stagesBefore)
	t1 := call("POST", "/projects/proj-a/qa/messages/"+assistantID+"/convert", `{"target":"task"}`, stu, "proj-a")
	t2 := call("POST", "/projects/proj-a/qa/messages/"+assistantID+"/convert", `{"target":"task"}`, stu, "proj-a")
	if t1.Code != 200 || t2.Code != 200 {
		t.Fatalf("convert task failed: %d/%d %s", t1.Code, t2.Code, t1.Body.String())
	}
	var stagesAfter int64
	api.DB.Table("plan_stages").Where("project_id='proj-a'").Count(&stagesAfter)
	if stagesAfter != stagesBefore+1 {
		t.Fatalf("expected exactly +1 stage task, got %d -> %d", stagesBefore, stagesAfter)
	}

	// Non-completed message cannot be converted -> HTTP 400.
	if err := api.DB.Exec("INSERT INTO qa_messages(id,project_id,session_id,client_request_id,input_hash,started_at,role,status,content) VALUES('msg-failed','proj-a',?,'req-fail','h','2026-12-01T00:00:00Z','assistant','failed','partial')", sid).Error; err != nil {
		t.Fatal(err)
	}
	if badConv := call("POST", "/projects/proj-a/qa/messages/msg-failed/convert", `{"target":"note"}`, stu, "proj-a"); badConv.Code != 400 {
		t.Fatalf("expected 400 for failed message convert, got %d %s", badConv.Code, badConv.Body.String())
	}

	// Mentor cannot access student QA convert -> 403/40302.
	if forbid := call("POST", "/projects/proj-a/qa/messages/"+assistantID+"/convert", `{"target":"note"}`, mentor, "proj-a"); forbid.Code != 403 {
		t.Fatalf("expected 403 for mentor convert, got %d", forbid.Code)
	}
	// X-Project-ID conflict -> 403/40301.
	if conflictHdr := call("POST", "/projects/proj-a/qa/messages/"+assistantID+"/convert", `{"target":"note"}`, stu, "proj-b"); conflictHdr.Code != 403 {
		t.Fatalf("expected 403 for X-Project-ID conflict, got %d", conflictHdr.Code)
	}

	// Mark cited paper deleted -> historical messages must flag source_removed=true while keeping excerpt.
	if err := api.DB.Exec("UPDATE papers SET parse_status='deleted' WHERE project_id='proj-a' AND id='p-real-1'").Error; err != nil {
		t.Fatal(err)
	}
	histRR := call("GET", "/projects/proj-a/qa/sessions/"+sid+"/messages", "", stu, "proj-a")
	if !strings.Contains(histRR.Body.String(), `"source_removed":true`) {
		t.Fatalf("expected source_removed=true after paper deletion: %s", histRR.Body.String())
	}
}

func TestMember5_A08_RouterSimulate_And_ThreeBasisMetrics(t *testing.T) {
	api, call, token := setupMember5API(t, "live")
	stu := token("student_lin")
	mentor := token("mentor_zhu")
	admin := token("admin")

	api.Model = router.NewFakeRouter(router.FakeBehavior{
		Chunks: []string{"模拟调度实测返回"},
		Usage:  &service.Usage{In: 1000, Out: 500},
	})

	// 1. Dry-run simulation must NOT write model_call_logs (supports both `scenario` and A08 `scene`).
	dryRR := call("POST", "/router/simulate", `{"scenario":"case-code","dry_run":true}`, stu, "")
	if dryRR.Code != 200 || !strings.Contains(dryRR.Body.String(), `"active_tier":"code"`) {
		t.Fatalf("dry run simulate failed: %d %s", dryRR.Code, dryRR.Body.String())
	}
	sceneRR := call("POST", "/router/simulate", `{"scene":"extract","dry_run":true}`, admin, "")
	if sceneRR.Code != 200 || !strings.Contains(sceneRR.Body.String(), `"active_tier":"long_context"`) {
		t.Fatalf("A08 scene alias simulate failed: %d %s", sceneRR.Code, sceneRR.Body.String())
	}
	var logCount int64
	api.DB.Table("model_call_logs").Count(&logCount)
	if logCount != 0 {
		t.Fatalf("dry_run=true must not write logs, got %d", logCount)
	}

	// 2. Real simulation (dry_run=false) MUST call model and persist scene=simulate.
	liveSimRR := call("POST", "/router/simulate", `{"scenario":"case-fast","dry_run":false,"project_id":"proj-a"}`, stu, "")
	if liveSimRR.Code != 200 || !strings.Contains(liveSimRR.Body.String(), `"dry_run":false`) {
		t.Fatalf("live simulate failed: %d %s", liveSimRR.Code, liveSimRR.Body.String())
	}
	api.DB.Table("model_call_logs").Where("scene='simulate' AND project_id='proj-a'").Count(&logCount)
	if logCount != 1 {
		t.Fatalf("expected 1 simulate call log, got %d", logCount)
	}

	// Non-member explicit project_id on simulate -> 403.
	if badSim := call("POST", "/router/simulate", `{"scenario":"case-fast","dry_run":false,"project_id":"proj-zhang"}`, stu, ""); badSim.Code != 403 {
		t.Fatalf("expected 403 for unauthorized simulate project_id, got %d", badSim.Code)
	}

	// 3. Seed additional model_call_logs across projects and bases:
	// - proj-a already has 1 measured light call (1000 in, 500 out -> cost 0.0006, baseline 0.012)
	// - Add 1 unknown-usage call and 1 mock call in proj-a
	// - Add 1 measured reasoning call in proj-zhang (student_zhang, mentor_zhu)
	for _, q := range []string{
		"INSERT INTO model_call_logs(id,project_id,call_id,attempt_no,trace_id,scene,model_tier,provider_used,model_name,is_fallback,is_mock,status,usage_source,price_version,latency_ms) VALUES('log-unk','proj-a','c-unk',1,'t','qa','long_context','openai_compat','qwen-long',FALSE,FALSE,'ok','unknown','test-v1',120)",
		"INSERT INTO model_call_logs(id,project_id,call_id,attempt_no,trace_id,scene,model_tier,provider_used,model_name,is_fallback,is_mock,status,usage_source,price_version,latency_ms) VALUES('log-mock','proj-a','c-mock',1,'t','qa','light','openai_compat','qwen-turbo',FALSE,TRUE,'ok','mock','test-v1',5)",
		"INSERT INTO model_call_logs(id,project_id,call_id,attempt_no,trace_id,scene,model_tier,provider_used,model_name,is_fallback,is_mock,status,usage_source,price_version,tokens_in,tokens_out,cost_cny,latency_ms) VALUES('log-z','proj-zhang','c-z',1,'t','qa','reasoning','openai_compat','deepseek-reasoner',FALSE,FALSE,'ok','provider','test-v1',1000,500,0.012,400)",
	} {
		if err := api.DB.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}

	type metricsEnv struct {
		Data routerMetricsResponse `json:"data"`
	}

	// Student sees ONLY own projects (proj-a, proj-b) -> 1 measured, 1 mock, 1 unknown!
	stuRR := call("GET", "/router/metrics?range=30d", "", stu, "")
	if stuRR.Code != 200 {
		t.Fatalf("student metrics failed: %d %s", stuRR.Code, stuRR.Body.String())
	}
	var stuM metricsEnv
	_ = json.Unmarshal(stuRR.Body.Bytes(), &stuM)
	if stuM.Data.MeasuredCalls != 1 || stuM.Data.MockCalls != 1 || stuM.Data.UnknownUsageCalls != 1 {
		t.Fatalf("student three-basis counts wrong: %+v", stuM.Data)
	}
	if stuM.Data.MeasuredCostCNY >= stuM.Data.TheoreticalBaselineCostCNY || stuM.Data.TheoreticalSavingPct <= 0 {
		t.Fatalf("expected positive theoretical saving for light call: %+v", stuM.Data)
	}

	// Student querying another student's project_id -> 403/40301.
	if leakRR := call("GET", "/router/metrics?project_id=proj-zhang", "", stu, ""); leakRR.Code != 403 {
		t.Fatalf("expected 403 for cross-student metrics query, got %d", leakRR.Code)
	}

	// Mentor sees all mentored projects (proj-a + proj-zhang) -> 2 measured calls!
	mentorRR := call("GET", "/router/metrics", "", mentor, "")
	var mentorM metricsEnv
	_ = json.Unmarshal(mentorRR.Body.Bytes(), &mentorM)
	if mentorM.Data.MeasuredCalls != 2 || mentorM.Data.MockCalls != 1 || mentorM.Data.UnknownUsageCalls != 1 {
		t.Fatalf("mentor metrics wrong: %+v", mentorM.Data)
	}

	// Admin sees global total -> 2 measured calls, global label!
	adminRR := call("GET", "/router/metrics?range=all", "", admin, "")
	var adminM metricsEnv
	_ = json.Unmarshal(adminRR.Body.Bytes(), &adminM)
	if adminM.Data.MeasuredCalls != 2 || !strings.Contains(adminM.Data.ScopeLabel, "全局") {
		t.Fatalf("admin metrics wrong: %+v", adminM.Data)
	}
}

func TestMember5_Recommendations_And_IdempotentAdopt(t *testing.T) {
	api, call, token := setupMember5API(t, "mock")
	stu := token("student_lin")

	// 1. Existing seeded project returns enriched items with adopt_target & action_label.
	listRR := call("GET", "/projects/proj-a/recommendations", "", stu, "proj-a")
	if listRR.Code != 200 {
		t.Fatalf("list recs failed: %d %s", listRR.Code, listRR.Body.String())
	}
	var listEnv struct {
		Data []service.RecommendationView `json:"data"`
	}
	_ = json.Unmarshal(listRR.Body.Bytes(), &listEnv)
	if len(listEnv.Data) != 3 {
		t.Fatalf("expected 3 seeded recs for proj-a, got %d", len(listEnv.Data))
	}
	for _, r := range listEnv.Data {
		if r.AdoptTarget == "" || r.ActionLabel == "" {
			t.Fatalf("missing adopt_target/action_label on %+v", r)
		}
	}

	// 2. Adopt r1 (frontier -> literature) twice -> strictly idempotent (+1 placeholder paper only).
	var papersBefore int64
	api.DB.Table("papers").Where("project_id='proj-a'").Count(&papersBefore)
	a1 := call("POST", "/projects/proj-a/recommendations/r1/adopt", `{"target":"literature"}`, stu, "proj-a")
	a2 := call("POST", "/projects/proj-a/recommendations/r1/adopt", `{"target":"literature"}`, stu, "proj-a")
	if a1.Code != 200 || a2.Code != 200 || !strings.Contains(a1.Body.String(), `"adopted":true`) {
		t.Fatalf("adopt r1 failed: %d/%d %s", a1.Code, a2.Code, a1.Body.String())
	}
	var papersAfter int64
	api.DB.Table("papers").Where("project_id='proj-a'").Count(&papersAfter)
	if papersAfter != papersBefore+1 {
		t.Fatalf("expected exactly +1 placeholder paper on double adopt, got %d -> %d", papersBefore, papersAfter)
	}

	// 3. Adopt r3 (skill -> schedule) twice -> strictly idempotent (+1 plan_stage only).
	var stagesBefore int64
	api.DB.Table("plan_stages").Where("project_id='proj-a'").Count(&stagesBefore)
	s1 := call("POST", "/projects/proj-a/recommendations/r3/adopt", `{"target":"schedule"}`, stu, "proj-a")
	s2 := call("POST", "/projects/proj-a/recommendations/r3/adopt", `{"target":"schedule"}`, stu, "proj-a")
	if s1.Code != 200 || s2.Code != 200 {
		t.Fatalf("adopt r3 failed: %d/%d", s1.Code, s2.Code)
	}
	var stagesAfter int64
	api.DB.Table("plan_stages").Where("project_id='proj-a'").Count(&stagesAfter)
	if stagesAfter != stagesBefore+1 {
		t.Fatalf("expected exactly +1 plan_stage on double adopt, got %d -> %d", stagesBefore, stagesAfter)
	}

	// 4. Cross-project recommendation ID must return 404.
	if crossRR := call("POST", "/projects/proj-a/recommendations/rm1/adopt", `{"target":"literature"}`, stu, "proj-a"); crossRR.Code != 404 {
		t.Fatalf("expected 404 for proj-b rec adopted under proj-a, got %d", crossRR.Code)
	}

	// 5. Newly created project auto-populates real-source entries from contracts/fixtures/recommendations/catalog.json.
	createRR := call("POST", "/projects", `{"name":"面向低资源检索的轻量化实验","field":"自然语言处理 · 信息检索"}`, stu, "")
	if createRR.Code != 201 {
		t.Fatalf("create project failed: %d %s", createRR.Code, createRR.Body.String())
	}
	var projEnv struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(createRR.Body.Bytes(), &projEnv)
	newRecsRR := call("GET", "/projects/"+projEnv.Data.ID+"/recommendations", "", stu, projEnv.Data.ID)
	if newRecsRR.Code != 200 {
		t.Fatalf("new project recs failed: %d %s", newRecsRR.Code, newRecsRR.Body.String())
	}
	var newRecs struct {
		Data []service.RecommendationView `json:"data"`
	}
	_ = json.Unmarshal(newRecsRR.Body.Bytes(), &newRecs)
	if len(newRecs.Data) != 6 {
		t.Fatalf("expected 6 sharing-portal recommendations for new project, got %d", len(newRecs.Data))
	}
	nlpTitles := 0
	crossDomainCount := 0
	tutorialCount := 0
	recTypes := map[string]bool{}
	for _, r := range newRecs.Data {
		recTypes[r.RecType] = true
		if !strings.HasPrefix(r.SourceURL, "https://") || strings.TrimSpace(r.Summary) == "" {
			t.Fatalf("expected verified source_url and summary on new project rec, got %+v", r)
		}
		if r.IsCrossDomain {
			crossDomainCount++
		}
		if r.ContentKind == "tutorial" {
			tutorialCount++
		}
		if strings.Contains(r.Title, "RankZephyr") || strings.Contains(r.Title, "Adaptive-RAG") || strings.Contains(r.Title, "M3-Embedding") || strings.Contains(r.Title, "Self-RAG") || strings.Contains(r.Title, "Lost in the Middle") {
			nlpTitles++
		}
	}
	if nlpTitles == 0 || len(recTypes) < 3 || crossDomainCount == 0 || tutorialCount == 0 {
		t.Fatalf("expected NLP papers + cross-domain transfer + tutorials in 6-card sharing feed, got %+v", newRecs.Data)
	}

	// 6. Existing seeded project supports ?discover=1 to expand into full real-source sharing feed without duplicating.
	discRR := call("GET", "/projects/proj-a/recommendations?discover=1", "", stu, "proj-a")
	if discRR.Code != 200 {
		t.Fatalf("discover recs failed: %d %s", discRR.Code, discRR.Body.String())
	}
	var discRecs struct {
		Data []service.RecommendationView `json:"data"`
	}
	_ = json.Unmarshal(discRR.Body.Bytes(), &discRecs)
	if len(discRecs.Data) < 6 {
		t.Fatalf("expected discover=1 to enrich seeded project with verified real-source entries, got %d", len(discRecs.Data))
	}

	// 7. DELETE /recommendations/:rid removes unwanted recommendation without affecting already-adopted papers,
	// rejects cross-project & already-deleted IDs with 404, and prevents immediate re-insertion on discover=1.
	if crossDel := call("DELETE", "/projects/proj-a/recommendations/rm1", "", stu, "proj-a"); crossDel.Code != 404 {
		t.Fatalf("expected 404 for cross-project delete, got %d", crossDel.Code)
	}
	var targetRec service.RecommendationView
	for _, r := range discRecs.Data {
		if r.ID == "r1" {
			targetRec = r
			break
		}
	}
	del1 := call("DELETE", "/projects/proj-a/recommendations/r1", "", stu, "proj-a")
	if del1.Code != 200 || !strings.Contains(del1.Body.String(), `"deleted":true`) {
		t.Fatalf("delete r1 failed: %d %s", del1.Code, del1.Body.String())
	}
	if del2 := call("DELETE", "/projects/proj-a/recommendations/r1", "", stu, "proj-a"); del2.Code != 404 {
		t.Fatalf("expected 404 on second delete of r1, got %d", del2.Code)
	}
	// Already-adopted placeholder paper from r1 must remain intact in papers table.
	var papersStillThere int64
	api.DB.Table("papers").Where("project_id='proj-a' AND title=?", targetRec.Title).Count(&papersStillThere)
	if papersStillThere != 1 {
		t.Fatalf("deleting adopted recommendation card must NOT delete adopted paper placeholder, got count=%d", papersStillThere)
	}
	afterDelRR := call("GET", "/projects/proj-a/recommendations?discover=1", "", stu, "proj-a")
	if afterDelRR.Code != 200 {
		t.Fatalf("discover after delete failed: %d %s", afterDelRR.Code, afterDelRR.Body.String())
	}
	var afterDel struct {
		Data []service.RecommendationView `json:"data"`
	}
	_ = json.Unmarshal(afterDelRR.Body.Bytes(), &afterDel)
	for _, r := range afterDel.Data {
		if r.ID == "r1" || r.Title == targetRec.Title {
			t.Fatalf("deleted recommendation %q should not be immediately re-recommended on discover=1", targetRec.Title)
		}
	}
}

type blockingHTTPPaperCreator struct {
	entered chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (b *blockingHTTPPaperCreator) CreatePlaceholder(_ context.Context, _ string, _ model.Recommendation) (string, error) {
	if b.calls.Add(1) == 1 {
		close(b.entered)
		<-b.release
	}
	return "", errors.New("downstream paper store unavailable")
}

func TestMember5_AdoptConcurrentReturns409AndNeverPrematureCompleted(t *testing.T) {
	api, call, token := setupMember5API(t, "mock")
	stu := token("student_lin")

	stub := &blockingHTTPPaperCreator{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	api.Papers = stub

	req1Done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req1Done <- call("POST", "/projects/proj-a/recommendations/r1/adopt", `{"target":"literature"}`, stu, "proj-a")
	}()

	<-stub.entered

	// Concurrent second request must see processing conflict (409/40901) rather than premature adopted=true.
	req2 := call("POST", "/projects/proj-a/recommendations/r1/adopt", `{"target":"literature"}`, stu, "proj-a")
	if req2.Code != 409 || !strings.Contains(req2.Body.String(), `"code":40901`) {
		t.Fatalf("expected 409/40901 while adoption is in flight, got %d %s", req2.Code, req2.Body.String())
	}

	close(stub.release)
	req1 := <-req1Done
	if req1.Code == 200 || strings.Contains(req1.Body.String(), `"adopted":true`) {
		t.Fatalf("failed downstream adoption must not return completed: %d %s", req1.Code, req1.Body.String())
	}

	var adopted bool
	if err := api.DB.Table("recommendations").Select("adopted").Where("project_id='proj-a' AND id='r1'").Scan(&adopted).Error; err != nil {
		t.Fatal(err)
	}
	if adopted {
		t.Fatalf("expected recommendations.adopted to stay false after failed downstream")
	}
}

type recordingPromptModel struct {
	lastPrompt string
	reply      string
}

func (m *recordingPromptModel) Stream(_ context.Context, _, _, prompt string, emit func(string) error) (*service.Usage, error) {
	m.lastPrompt = prompt
	if err := emit(m.reply); err != nil {
		return nil, err
	}
	return &service.Usage{In: 60, Out: 20}, nil
}

func TestMember5_EvidenceSamePagePreservesFirstValidHit(t *testing.T) {
	api, call, token := setupMember5API(t, "mock")
	stu := token("student_lin")

	const (
		paperID   = "p-samepage"
		highHit   = "核心结论：列表蒸馏重排将平均延迟降至 62ms。"
		lowHit    = "次要背景：传统两阶段检索流程简要回顾。"
		pageText  = highHit + "\n" + lowHit
		invalidEx = "该页并不存在的错误摘录片段"
	)

	if err := api.DB.Table("papers").Create(map[string]any{
		"id":            paperID,
		"project_id":    "proj-a",
		"code":          "论文S",
		"title":         "Same-Page Multi-Hit Retrieval Test Paper",
		"authors":       "Test",
		"year":          "2026",
		"venue":         "arXiv",
		"category":      "检索重排",
		"dataset_info":  "N/A",
		"compute_info":  "N/A",
		"focus":         "延迟优化",
		"limitation":    "无",
		"parse_status":  "ready",
		"index_version": 1,
		"is_sample":     false,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := api.DB.Table("paper_pages").Create(map[string]any{
		"project_id": "proj-a",
		"paper_id":   paperID,
		"page_no":    3,
		"content":    pageText,
	}).Error; err != nil {
		t.Fatal(err)
	}

	recModel := &recordingPromptModel{
		reply: "依据 [[paper:" + paperID + ":3|论文S p.3]]，延迟降至 62ms。",
	}
	api.Model = recModel

	// Case 1: Both hits on page 3 are valid; higher-ranked first hit must NOT be overwritten by lower-ranked second hit.
	api.Retrieval = stubRetrieval{hits: []service.Hit{
		{PaperID: paperID, PaperCode: "论文S", PageNo: 3, Version: 1, Excerpt: highHit},
		{PaperID: paperID, PaperCode: "论文S", PageNo: 3, Version: 1, Excerpt: lowHit},
	}}
	rr1 := call("POST", "/projects/proj-a/qa/stream",
		`{"query":"延迟表现如何","scope":{"paper_ids":["`+paperID+`"]},"client_request_id":"samepage-1"}`, stu, "proj-a")
	if rr1.Code != 200 {
		t.Fatalf("qa stream failed: %d %s", rr1.Code, rr1.Body.String())
	}
	if !strings.Contains(recModel.lastPrompt, highHit) {
		t.Fatalf("expected model prompt to include top-ranked excerpt %q, got %q", highHit, recModel.lastPrompt)
	}
	if strings.Contains(recModel.lastPrompt, lowHit) {
		t.Fatalf("lower-ranked same-page excerpt %q must not overwrite top-ranked excerpt in prompt: %q", lowHit, recModel.lastPrompt)
	}
	if !strings.Contains(rr1.Body.String(), highHit) {
		t.Fatalf("expected citation excerpt to preserve top-ranked hit, got %s", rr1.Body.String())
	}

	// Case 2: First hit fails page verification; second valid hit on the same page should still be preserved.
	recModel.lastPrompt = ""
	api.Retrieval = stubRetrieval{hits: []service.Hit{
		{PaperID: paperID, PaperCode: "论文S", PageNo: 3, Version: 1, Excerpt: invalidEx},
		{PaperID: paperID, PaperCode: "论文S", PageNo: 3, Version: 1, Excerpt: lowHit},
	}}
	rr2 := call("POST", "/projects/proj-a/qa/stream",
		`{"query":"传统检索背景是什么","scope":{"paper_ids":["`+paperID+`"]},"client_request_id":"samepage-2"}`, stu, "proj-a")
	if rr2.Code != 200 {
		t.Fatalf("qa stream fallback failed: %d %s", rr2.Code, rr2.Body.String())
	}
	if !strings.Contains(recModel.lastPrompt, lowHit) {
		t.Fatalf("expected valid second hit %q to be preserved when first hit is invalid, got %q", lowHit, recModel.lastPrompt)
	}
}
