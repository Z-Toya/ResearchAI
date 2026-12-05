package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"researchai/internal/config"
	"researchai/internal/model"
	"researchai/internal/router"
	"researchai/internal/service"
)

func jsonQuote(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

type stubModelRouter struct {
	fn    func(attempt int, tier, side, prompt string, write func(string) error) (*service.Usage, error)
	calls int
}

func (s *stubModelRouter) Stream(_ context.Context, tier, side, prompt string, write func(string) error) (*service.Usage, error) {
	s.calls++
	return s.fn(s.calls, tier, side, prompt, write)
}

type testEnv struct {
	t      *testing.T
	db     *gorm.DB
	cfg    config.Config
	api    *API
	srv    *gin.Engine
	stuTok string
	menTok string
}

func newM4TestEnv(t *testing.T) *testEnv {
	t.Helper()
	t.Setenv("CONFIG_PATH", "../../config.yaml")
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
	cfg.Server.Upload = t.TempDir()

	db, err := model.Open("sqlite", filepath.Join(t.TempDir(), "m4.db"), "")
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

	api := New(db, cfg)
	srv := api.Routes()
	env := &testEnv{t: t, db: db, cfg: cfg, api: api, srv: srv}
	env.stuTok = env.demoToken("student_lin")
	env.menTok = env.demoToken("mentor_zhu")
	return env
}

func (e *testEnv) call(method, path, body, tok, scope string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if scope != "" {
		req.Header.Set("X-Project-ID", scope)
	}
	rr := httptest.NewRecorder()
	e.srv.ServeHTTP(rr, req)
	return rr
}

func (e *testEnv) demoToken(preset string) string {
	rr := e.call("POST", "/auth/demo-switch", jsonText(map[string]string{"preset": preset}), "", "")
	var envlp struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &envlp); err != nil || envlp.Data.Token == "" {
		e.t.Fatalf("demo-switch failed for %s: %d %s", preset, rr.Code, rr.Body.String())
	}
	return envlp.Data.Token
}

func decodeEnvelope[T any](t *testing.T, rr *httptest.ResponseRecorder) (int, T) {
	t.Helper()
	var envlp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    T      `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &envlp); err != nil {
		t.Fatalf("failed to decode response %d %s: %v", rr.Code, rr.Body.String(), err)
	}
	return envlp.Code, envlp.Data
}

func TestM4_AuthAndProjectIsolation(t *testing.T) {
	env := newM4TestEnv(t)

	cases := []struct {
		name         string
		method, path string
		body         string
		tok, scope   string
		wantStatus   int
		wantCode     int
	}{
		{"路径与Header冲突-批注", "GET", "/projects/proj-a/annotations", "", env.stuTok, "proj-b", 403, 40301},
		{"路径与Header冲突-笔记", "GET", "/projects/proj-a/notes", "", env.stuTok, "proj-b", 403, 40301},
		{"路径与Header冲突-实验", "GET", "/projects/proj-a/experiments", "", env.stuTok, "proj-b", 403, 40301},
		{"路径与Header冲突-报告", "GET", "/projects/proj-a/reports", "", env.stuTok, "proj-b", 403, 40301},
		{"跨课题访问他人课题-实验", "GET", "/projects/proj-zhang/experiments", "", env.stuTok, "", 403, 40301},
		{"导师读私有批注", "GET", "/projects/proj-a/annotations", "", env.menTok, "", 403, 40302},
		{"导师读私有笔记", "GET", "/projects/proj-a/notes", "", env.menTok, "", 403, 40302},
		{"导师读论文要点", "GET", "/projects/proj-a/papers/pA/keypoints", "", env.menTok, "", 403, 40302},
		{"导师调多篇对比", "POST", "/projects/proj-a/papers/compare", `{"paper_ids":["pA","pB"]}`, env.menTok, "", 403, 40302},
		{"导师读学生全量实验", "GET", "/projects/proj-a/experiments", "", env.menTok, "", 403, 40302},
		{"导师读阶段报告草稿", "GET", "/projects/proj-a/reports", "", env.menTok, "", 403, 40302},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := env.call(tc.method, tc.path, tc.body, tc.tok, tc.scope)
			code, _ := decodeEnvelope[any](t, rr)
			if rr.Code != tc.wantStatus || code != tc.wantCode {
				t.Fatalf("got HTTP %d code=%d body=%s, want HTTP %d code=%d", rr.Code, code, rr.Body.String(), tc.wantStatus, tc.wantCode)
			}
		})
	}
}

func TestM4_AnnotationsAndNotes_A03_And_QA(t *testing.T) {
	env := newM4TestEnv(t)

	// 1. 样例文献 pA p.1 允许写入（兼容 A03）
	rr := env.call("POST", "/projects/proj-a/annotations", `{"paper_id":"pA","page_no":1,"quote":"验收摘录","comment":"验收批注","task_ref":"E02"}`, env.stuTok, "proj-a")
	if rr.Code != 201 {
		t.Fatalf("expected 201 for sample pA p.1, got %d %s", rr.Code, rr.Body.String())
	}
	_, ann := decodeEnvelope[service.AnnotationDTO](t, rr)
	if ann.ID == "" || ann.PaperCode != "论文A" || ann.PageNo != 1 {
		t.Fatalf("unexpected created annotation: %+v", ann)
	}

	// 2. 样例文献越界页码拒绝（pA 仅 12 页）
	rr = env.call("POST", "/projects/proj-a/annotations", `{"paper_id":"pA","page_no":99,"comment":"越界页码"}`, env.stuTok, "proj-a")
	if rr.Code != 400 {
		t.Fatalf("expected 400 for out-of-range page 99, got %d %s", rr.Code, rr.Body.String())
	}

	// 3. 跨课题论文 pM1 拒绝
	rr = env.call("POST", "/projects/proj-a/annotations", `{"paper_id":"pM1","page_no":1,"comment":"跨课题"}`, env.stuTok, "proj-a")
	if rr.Code != 404 {
		t.Fatalf("expected 404 for cross-project paper, got %d %s", rr.Code, rr.Body.String())
	}

	// 4. 真实 PDF 缺失页拒绝，已解析页放行
	pc := 5
	if err := env.db.Create(&model.Paper{ID: "p-real", ProjectID: "proj-a", Code: "论文R", Title: "Real", ParseStatus: "ready", PageCount: &pc, IsSample: false, IndexVersion: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.db.Create(&model.PaperPage{ID: "p-real-p2", ProjectID: "proj-a", PaperID: "p-real", PageNo: 2, Content: "真实第2页内容"}).Error; err != nil {
		t.Fatal(err)
	}
	rr = env.call("POST", "/projects/proj-a/annotations", `{"paper_id":"p-real","page_no":3,"comment":"未入库页"}`, env.stuTok, "proj-a")
	if rr.Code != 400 {
		t.Fatalf("expected 400 for real PDF missing page 3, got %d %s", rr.Code, rr.Body.String())
	}
	rr = env.call("POST", "/projects/proj-a/annotations", `{"paper_id":"p-real","page_no":2,"comment":"真实页批注"}`, env.stuTok, "proj-a")
	if rr.Code != 201 {
		t.Fatalf("expected 201 for real PDF existing page 2, got %d %s", rr.Code, rr.Body.String())
	}

	// 5. PATCH 与 DELETE 批注
	rr = env.call("PATCH", "/projects/proj-a/annotations/"+ann.ID, `{"comment":"更新后的批注","task_ref":"E03"}`, env.stuTok, "proj-a")
	if rr.Code != 200 {
		t.Fatalf("expected 200 on PATCH annotation, got %d %s", rr.Code, rr.Body.String())
	}
	_, updatedAnn := decodeEnvelope[service.AnnotationDTO](t, rr)
	if updatedAnn.Comment != "更新后的批注" || updatedAnn.TaskRef != "E03" {
		t.Fatalf("unexpected patched annotation: %+v", updatedAnn)
	}
	rr = env.call("DELETE", "/projects/proj-a/annotations/"+ann.ID, "", env.stuTok, "proj-a")
	if rr.Code != 200 {
		t.Fatalf("expected 200 on DELETE annotation, got %d %s", rr.Code, rr.Body.String())
	}
	rr = env.call("DELETE", "/projects/proj-a/annotations/"+ann.ID, "", env.stuTok, "proj-a")
	if rr.Code != 404 {
		t.Fatalf("expected 404 on second DELETE annotation, got %d %s", rr.Code, rr.Body.String())
	}

	// 6. 笔记创建：兼容前端 "论文A/B" 简写与 "论文A p.4"、"E02 v2.1"
	rr = env.call("POST", "/projects/proj-a/notes", `{"note_type":"experiment","title":"E03 消融实验记录","task_ref":"E03","paper_refs":["论文A/B","论文A p.4","E02 v2.1"],"goal":"单变量测试","observation":"待补"}`, env.stuTok, "proj-a")
	if rr.Code != 201 {
		t.Fatalf("expected 201 creating note with shorthand refs, got %d %s", rr.Code, rr.Body.String())
	}
	_, note := decodeEnvelope[service.NoteDTO](t, rr)
	if !note.IsPrivate || len(note.PaperRefs) != 3 {
		t.Fatalf("unexpected created note: %+v", note)
	}

	// 7. 笔记创建拦截跨课题引用 "论文M1 p.5" 与越界页码 "论文A p.99"
	rr = env.call("POST", "/projects/proj-a/notes", `{"title":"越权引用","paper_refs":["论文M1 p.5"]}`, env.stuTok, "proj-a")
	if rr.Code != 400 {
		t.Fatalf("expected 400 rejecting cross-project note ref, got %d %s", rr.Code, rr.Body.String())
	}
	rr = env.call("POST", "/projects/proj-a/notes", `{"title":"越界页码","paper_refs":["论文A p.99"]}`, env.stuTok, "proj-a")
	if rr.Code != 400 {
		t.Fatalf("expected 400 rejecting out-of-range note ref, got %d %s", rr.Code, rr.Body.String())
	}

	// 8. GET / PUT 笔记详情与局部更新
	rr = env.call("GET", "/projects/proj-a/notes/"+note.ID, "", env.stuTok, "proj-a")
	if rr.Code != 200 {
		t.Fatalf("expected 200 GET note detail, got %d %s", rr.Code, rr.Body.String())
	}
	rr = env.call("PUT", "/projects/proj-a/notes/"+note.ID, `{"observation":"查询重写单独提升4.1%"}`, env.stuTok, "proj-a")
	if rr.Code != 200 {
		t.Fatalf("expected 200 PUT note, got %d %s", rr.Code, rr.Body.String())
	}
	_, updatedNote := decodeEnvelope[service.NoteDTO](t, rr)
	if updatedNote.Observation != "查询重写单独提升4.1%" || !updatedNote.IsPrivate {
		t.Fatalf("unexpected updated note: %+v", updatedNote)
	}

	// 9. NoteSvc.SearchStructured 三层定位与隔离
	hits, err := env.api.Notes.SearchStructured(context.Background(), "proj-a", "查询重写", []string{"annotation", "note"})
	if err != nil || len(hits) < 2 {
		t.Fatalf("expected hits from both annotation and note, got %d err=%v", len(hits), err)
	}
	// proj-b 搜不到 proj-a 的笔记
	bHits, err := env.api.Notes.SearchStructured(context.Background(), "proj-b", "查询重写单独提升4.1%", nil)
	if err != nil || len(bHits) != 0 {
		t.Fatalf("expected cross-project search isolation, got %+v err=%v", bHits, err)
	}

	// 10. NoteSvc.CreateFromQA 仅允许 completed 消息且幂等
	if err := env.db.Create(&model.QASession{ID: "qa-s1", ProjectID: "proj-a", Title: "测试会话", UpdatedAt: model.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.db.Create(&model.QAMessage{
		ID: "qa-fail", ProjectID: "proj-a", SessionID: "qa-s1", ClientRequestID: "req-fail", InputHash: "h1",
		StartedAt: model.Now(), Role: "assistant", Status: "failed", Content: "partial",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := env.api.Notes.CreateFromQA(context.Background(), "proj-a", "qa-fail"); err == nil {
		t.Fatal("expected failed QA message rejected from CreateFromQA")
	}

	if err := env.db.Create(&model.QAMessage{
		ID: "qa-ok", ProjectID: "proj-a", SessionID: "qa-s1", ClientRequestID: "req-ok", InputHash: "h2",
		StartedAt: model.Now(), Role: "assistant", Status: "completed", Content: "查询重写有效提升复杂多步召回率",
		CitationsJSON: `[{"kind":"paper","target_id":"pA","label":"论文A p.4","page_no":4,"verified":true}]`,
		ModelTier:     "reasoning",
	}).Error; err != nil {
		t.Fatal(err)
	}
	nid1, err := env.api.Notes.CreateFromQA(context.Background(), "proj-a", "qa-ok")
	if err != nil || nid1 == "" {
		t.Fatalf("CreateFromQA failed: %v", err)
	}
	nid2, err := env.api.Notes.CreateFromQA(context.Background(), "proj-a", "qa-ok")
	if err != nil || nid2 != nid1 {
		t.Fatalf("expected idempotent CreateFromQA returning %s, got %s err=%v", nid1, nid2, err)
	}
}

func TestM4_ReadingKeypointsAndCompare_MockAndLive(t *testing.T) {
	env := newM4TestEnv(t)

	// 1. Mock 模式要点提取 + chapter_caches 命中 + model_call_logs 记账
	rr := env.call("GET", "/projects/proj-a/papers/pA/keypoints", "", env.stuTok, "proj-a")
	if rr.Code != 200 {
		t.Fatalf("expected 200 keypoints, got %d %s", rr.Code, rr.Body.String())
	}
	_, kp := decodeEnvelope[service.PaperKeypointsResponse](t, rr)
	if kp.PaperID != "pA" || len(kp.Items) < 4 {
		t.Fatalf("unexpected keypoints: %+v", kp)
	}
	hasNotMentioned := false
	hasVerifiedPage := false
	for _, item := range kp.Items {
		if item.IsNotMentioned && item.PageNo == nil {
			hasNotMentioned = true
		}
		if item.PageNo != nil && item.Verified {
			hasVerifiedPage = true
		}
	}
	if !hasNotMentioned || !hasVerifiedPage {
		t.Fatalf("expected both is_not_mentioned and verified page items, got %+v", kp.Items)
	}

	var logCount1 int64
	env.db.Model(&model.ModelCallLog{}).Where("project_id=? AND scene='keypoints' AND is_mock=?", "proj-a", true).Count(&logCount1)
	if logCount1 != 1 {
		t.Fatalf("expected 1 mock model_call_log for keypoints, got %d", logCount1)
	}

	// 二次请求命中缓存，不应新增 model_call_logs
	rr2 := env.call("GET", "/projects/proj-a/papers/pA/keypoints", "", env.stuTok, "proj-a")
	if rr2.Code != 200 {
		t.Fatalf("expected 200 cached keypoints, got %d %s", rr2.Code, rr2.Body.String())
	}
	var logCount2 int64
	env.db.Model(&model.ModelCallLog{}).Where("project_id=? AND scene='keypoints'", "proj-a").Count(&logCount2)
	if logCount2 != 1 {
		t.Fatalf("expected cache hit with still 1 model_call_log, got %d", logCount2)
	}

	// 2. Mock 模式多篇对比（含默认空参、指定两篇、跨课题 403、单篇 400）
	rr = env.call("POST", "/projects/proj-a/papers/compare", `{"paper_ids":["pA","pB"]}`, env.stuTok, "proj-a")
	if rr.Code != 200 {
		t.Fatalf("expected 200 compare, got %d %s", rr.Code, rr.Body.String())
	}
	_, cmp := decodeEnvelope[service.PaperCompareResponse](t, rr)
	if len(cmp.Papers) != 2 || len(cmp.Rows) != 4 || cmp.SuggestedTopic == "" {
		t.Fatalf("unexpected compare response: %+v", cmp)
	}
	rr = env.call("POST", "/projects/proj-a/papers/compare", `{"paper_ids":["pA","pM1"]}`, env.stuTok, "proj-a")
	if rr.Code != 403 {
		t.Fatalf("expected 403 for cross-project compare, got %d %s", rr.Code, rr.Body.String())
	}
	rr = env.call("POST", "/projects/proj-a/papers/compare", `{"paper_ids":["pA"]}`, env.stuTok, "proj-a")
	if rr.Code != 400 {
		t.Fatalf("expected 400 for single-paper compare, got %d %s", rr.Code, rr.Body.String())
	}

	// 3. Live 模式可控替身：首包前临时故障切备 + 幻觉越界页码标 verified=false
	env.api.Reading.Cfg.Router.Mode = "live"
	env.api.Reading.Cache = router.NewChapterCache(64)
	stub := &stubModelRouter{
		fn: func(attempt int, tier, side, _ string, write func(string) error) (*service.Usage, error) {
			if attempt == 1 {
				return nil, router.ErrTemporary
			}
			_ = write(`{"items":[{"key":"focus","label":"研究重点","value":"轻量蒸馏重排","page_no":1,"excerpt":"前置轻量查询重写与 6 层知识蒸馏重排序框架","is_not_mentioned":false},{"key":"fake","label":"幻觉项","value":"伪造99页","page_no":99,"excerpt":"不存在","is_not_mentioned":false},{"key":"temp","label":"温度参数","value":"原文未提及","page_no":null,"is_not_mentioned":true}]}`)
			return &service.Usage{In: 1200, Out: 200}, nil
		},
	}
	env.api.Reading.Model = stub
	rr = env.call("GET", "/projects/proj-a/papers/pB/keypoints", "", env.stuTok, "proj-a")
	if rr.Code != 200 {
		t.Fatalf("expected 200 after live fallback, got %d %s", rr.Code, rr.Body.String())
	}
	_, liveKP := decodeEnvelope[service.PaperKeypointsResponse](t, rr)
	if stub.calls != 2 || len(liveKP.Items) != 3 {
		t.Fatalf("expected 2 attempts and 3 items, got calls=%d items=%+v", stub.calls, liveKP.Items)
	}
	if !liveKP.Items[0].Verified || liveKP.Items[1].Verified || !liveKP.Items[2].IsNotMentioned {
		t.Fatalf("unexpected anti-hallucination flags: %+v", liveKP.Items)
	}
	var liveLogs []model.ModelCallLog
	env.db.Where("project_id=? AND scene='keypoints' AND is_mock=?", "proj-a", false).Order("attempt_no ASC").Find(&liveLogs)
	if len(liveLogs) != 2 || liveLogs[0].Status != "failed" || liveLogs[1].Status != "ok" || !liveLogs[1].IsFallback || liveLogs[1].UsageSource != "provider" {
		t.Fatalf("unexpected live fallback logs: %+v", liveLogs)
	}

	// 4. Live 模式非法 JSON 返回 503/50301
	env.api.Reading.Model = &stubModelRouter{
		fn: func(_ int, _, _, _ string, write func(string) error) (*service.Usage, error) {
			_ = write("这不是合法JSON输出")
			return &service.Usage{In: 500, Out: 30}, nil
		},
	}
	rr = env.call("GET", "/projects/proj-a/papers/pC/keypoints", "", env.stuTok, "proj-a")
	code, _ := decodeEnvelope[any](t, rr)
	if rr.Code != 503 || code != 50301 {
		t.Fatalf("expected 503/50301 for invalid JSON, got HTTP %d code=%d body=%s", rr.Code, code, rr.Body.String())
	}
}

func TestM4_ExperimentsAndReports_A06_A07_And_SourceRemoved(t *testing.T) {
	env := newM4TestEnv(t)

	// 1. 实验版本递增（E02 已有 v2.1 -> 新增 v2.2 -> 再新增 v2.3），历史 v2.1 不变
	rr := env.call("POST", "/projects/proj-a/experiments", `{
		"exp_code":"E02",
		"title":"E02 · 仅查询重写单变量对照",
		"env_params":"RTX 4090",
		"dataset_version":"中文检索评测集 v1.2",
		"summary":"仅启用查询重写召回 83.4%",
		"metrics":[{"group_name":"仅查询重写","recall_at_10":83.4,"rank_acc":74.2,"latency_ms":55,"remark_tag":"单变量","is_ours":true}]
	}`, env.stuTok, "proj-a")
	if rr.Code != 201 {
		t.Fatalf("expected 201 creating E02 v2.2, got %d %s", rr.Code, rr.Body.String())
	}
	_, exp22 := decodeEnvelope[service.ExperimentDTO](t, rr)
	if exp22.VersionTag != "v2.2" || exp22.SyncedToMentor || len(exp22.Metrics) != 1 {
		t.Fatalf("unexpected E02 v2.2: %+v", exp22)
	}

	// 检查历史 v2.1 未被覆写
	rrOld := env.call("GET", "/projects/proj-a/experiments/exp-e02-v21", "", env.stuTok, "proj-a")
	if rrOld.Code != 200 {
		t.Fatalf("expected 200 reading old v2.1, got %d", rrOld.Code)
	}
	_, exp21 := decodeEnvelope[service.ExperimentDTO](t, rrOld)
	if exp21.VersionTag != "v2.1" || len(exp21.Metrics) != 4 {
		t.Fatalf("historical E02 v2.1 was unexpectedly altered: %+v", exp21)
	}

	// 新实验组 E03 从 v1.0 起步
	rrE03 := env.call("POST", "/projects/proj-a/experiments", `{"exp_code":"E03","title":"E03 消融实验"}`, env.stuTok, "proj-a")
	if rrE03.Code != 201 {
		t.Fatalf("expected 201 creating E03, got %d %s", rrE03.Code, rrE03.Body.String())
	}
	_, exp30 := decodeEnvelope[service.ExperimentDTO](t, rrE03)
	if exp30.VersionTag != "v1.0" {
		t.Fatalf("expected E03 first version v1.0, got %s", exp30.VersionTag)
	}

	// 2. 导师只读查询只见已同步实验（不含未同步的 E02 v2.2 与 E03 v1.0）
	syncedBefore, err := env.api.Experiments.ListSyncedExperiments(context.Background(), "proj-a")
	if err != nil || len(syncedBefore) != 2 {
		t.Fatalf("expected 2 synced experiments before sync, got %d err=%v", len(syncedBefore), err)
	}
	cnt, err := env.api.Experiments.CountExperiments(context.Background(), "proj-a")
	if err != nil || cnt != 3 {
		t.Fatalf("expected 3 distinct exp_codes (E01/E02/E03), got %d err=%v", cnt, err)
	}

	// 3. 同步 E02 v2.2 至导师端并验证幂等
	rrSync1 := env.call("POST", "/projects/proj-a/experiments/"+exp22.ID+"/sync", `{}`, env.stuTok, "proj-a")
	if rrSync1.Code != 200 {
		t.Fatalf("expected 200 syncing exp22, got %d %s", rrSync1.Code, rrSync1.Body.String())
	}
	_, synced1 := decodeEnvelope[service.ExperimentDTO](t, rrSync1)
	if !synced1.SyncedToMentor || synced1.SyncedAt == nil {
		t.Fatalf("expected synced_to_mentor=true with synced_at, got %+v", synced1)
	}
	rrSync2 := env.call("POST", "/projects/proj-a/experiments/"+exp22.ID+"/sync", `{}`, env.stuTok, "proj-a")
	_, synced2 := decodeEnvelope[service.ExperimentDTO](t, rrSync2)
	if synced2.SyncedAt == nil || *synced2.SyncedAt != *synced1.SyncedAt {
		t.Fatalf("expected idempotent sync keeping synced_at, got %v vs %v", synced2.SyncedAt, synced1.SyncedAt)
	}

	// 4. 报告生成（含真实锚点核验与 pending_exp_note 提示未同步的 E03 v1.0）
	rrGen := env.call("POST", "/projects/proj-a/reports/generate", `{}`, env.stuTok, "proj-a")
	if rrGen.Code != 201 {
		t.Fatalf("expected 201 generating report, got %d %s", rrGen.Code, rrGen.Body.String())
	}
	_, genRep := decodeEnvelope[service.StageReportDTO](t, rrGen)
	if genRep.ReviewStatus != "draft" || len(genRep.Citations) == 0 || !strings.Contains(genRep.PendingExpNote, "E03 v1.0") {
		t.Fatalf("unexpected generated report: %+v", genRep)
	}

	// 4b. 先后到达跨窗口防覆盖：窗口 1 先保存 B，窗口 2 再携带初始草稿基准保存 C 或提交均返回 409/40901，且 B 未被覆盖
	rrSaveB := env.call("PUT", "/projects/proj-a/reports/"+genRep.ID, `{
		"background_md":"窗口1已保存的新版研究背景 [[paper:pA:4|论文A p.4]]",
		"bound_paper_ids":["pA","pB"],
		"expected_background_md":`+jsonQuote(genRep.BackgroundMd)+`
	}`, env.stuTok, "proj-a")
	if rrSaveB.Code != 200 {
		t.Fatalf("expected 200 saving report B in window 1, got %d %s", rrSaveB.Code, rrSaveB.Body.String())
	}
	_, savedB := decodeEnvelope[service.StageReportDTO](t, rrSaveB)

	rrStalePutText := env.call("PUT", "/projects/proj-a/reports/"+genRep.ID, `{
		"background_md":"窗口2基于旧草稿尝试覆盖的 C",
		"expected_background_md":`+jsonQuote(genRep.BackgroundMd)+`
	}`, env.stuTok, "proj-a")
	stalePutCode, _ := decodeEnvelope[any](t, rrStalePutText)
	if rrStalePutText.Code != 409 || stalePutCode != 40901 {
		t.Fatalf("expected 409/40901 on stale PUT from window 2, got HTTP %d code=%d body=%s", rrStalePutText.Code, stalePutCode, rrStalePutText.Body.String())
	}

	rrStalePutBind := env.call("PUT", "/projects/proj-a/reports/"+genRep.ID, `{
		"background_md":"窗口2携带过期显式绑定的 C",
		"expected_background_md":`+jsonQuote(savedB.BackgroundMd)+`,
		"expected_bound_paper_ids":["pA"]
	}`, env.stuTok, "proj-a")
	staleBindCode, _ := decodeEnvelope[any](t, rrStalePutBind)
	if rrStalePutBind.Code != 409 || staleBindCode != 40901 {
		t.Fatalf("expected 409/40901 on stale bound_paper_ids PUT, got HTTP %d code=%d body=%s", rrStalePutBind.Code, staleBindCode, rrStalePutBind.Body.String())
	}

	rrStaleSub := env.call("POST", "/projects/proj-a/reports/"+genRep.ID+"/submit", `{"expected_background_md":"过时的旧草稿内容"}`, env.stuTok, "proj-a")
	staleCode, _ := decodeEnvelope[any](t, rrStaleSub)
	if rrStaleSub.Code != 409 || staleCode != 40901 {
		t.Fatalf("expected 409/40901 submitting with stale expected_background_md, got HTTP %d code=%d body=%s", rrStaleSub.Code, staleCode, rrStaleSub.Body.String())
	}

	rrCheckB := env.call("GET", "/projects/proj-a/reports", "", env.stuTok, "proj-a")
	_, checkList := decodeEnvelope[[]service.StageReportDTO](t, rrCheckB)
	verifiedBIntact := false
	for _, item := range checkList {
		if item.ID == genRep.ID && item.ReviewStatus == "draft" && item.BackgroundMd == savedB.BackgroundMd {
			verifiedBIntact = true
		}
	}
	if !verifiedBIntact {
		t.Fatalf("expected report B to remain intact after stale window save/submit rejections: %+v", checkList)
	}

	// 5. 提交冻结（单向只读：不修改未同步的 E03 v1.0；重复 submit 幂等；冻结后 PUT 返回 409/40901）
	rrSub1 := env.call("POST", "/projects/proj-a/reports/"+genRep.ID+"/submit", `{}`, env.stuTok, "proj-a")
	if rrSub1.Code != 200 {
		t.Fatalf("expected 200 submitting report, got %d %s", rrSub1.Code, rrSub1.Body.String())
	}
	_, sub1 := decodeEnvelope[service.StageReportDTO](t, rrSub1)
	if sub1.ReviewStatus != "submitted" || sub1.SubmittedAt == nil {
		t.Fatalf("unexpected submitted report: %+v", sub1)
	}
	rrSub2 := env.call("POST", "/projects/proj-a/reports/"+genRep.ID+"/submit", `{}`, env.stuTok, "proj-a")
	_, sub2 := decodeEnvelope[service.StageReportDTO](t, rrSub2)
	if sub2.SubmittedAt == nil || *sub2.SubmittedAt != *sub1.SubmittedAt {
		t.Fatalf("expected idempotent submit keeping submitted_at")
	}

	// 确认 E03 v1.0 依然未被自动同步给导师
	rrE03Check := env.call("GET", "/projects/proj-a/experiments/"+exp30.ID, "", env.stuTok, "proj-a")
	_, exp30After := decodeEnvelope[service.ExperimentDTO](t, rrE03Check)
	if exp30After.SyncedToMentor {
		t.Fatalf("report submit must NOT mutate experiments.synced_to_mentor")
	}

	// 冻结后编辑返回 409/40901
	rrFrozen := env.call("PUT", "/projects/proj-a/reports/"+genRep.ID, `{"results_md":"尝试篡改"}`, env.stuTok, "proj-a")
	code, _ := decodeEnvelope[any](t, rrFrozen)
	if rrFrozen.Code != 409 || code != 40901 {
		t.Fatalf("expected 409/40901 editing submitted report, got HTTP %d code=%d body=%s", rrFrozen.Code, code, rrFrozen.Body.String())
	}

	// 6. 导师只读查询报告仅返回已提交报告，不泄露种子草稿 rep-a1
	submittedList, err := env.api.Reports.ListSubmittedReports(context.Background(), "proj-a")
	if err != nil || len(submittedList) != 1 || submittedList[0].ID != genRep.ID {
		t.Fatalf("expected only 1 submitted report for mentor, got %+v err=%v", submittedList, err)
	}

	// 7. 文献 pA 软删除后，阶段报告 citations 自动体现 source_removed=true
	if err := env.db.Model(&model.Paper{}).Where("project_id=? AND id=?", "proj-a", "pA").Update("parse_status", "deleted").Error; err != nil {
		t.Fatal(err)
	}
	rrList := env.call("GET", "/projects/proj-a/reports", "", env.stuTok, "proj-a")
	if rrList.Code != 200 {
		t.Fatalf("expected 200 listing reports after paper delete, got %d %s", rrList.Code, rrList.Body.String())
	}
	_, reps := decodeEnvelope[[]service.StageReportDTO](t, rrList)
	foundRemovedCite := false
	foundRemovedLabel := false
	for _, r := range reps {
		for _, c := range r.Citations {
			if c.Kind == "paper" && c.TargetID == "pA" && c.SourceRemoved && !c.Verified {
				foundRemovedCite = true
			}
		}
		for _, l := range r.BoundPaperLabels {
			if strings.Contains(l, "论文A") && strings.Contains(l, "来源已移除") {
				foundRemovedLabel = true
			}
		}
	}
	if !foundRemovedCite || !foundRemovedLabel {
		t.Fatalf("expected deleted paper pA reflected as source_removed in report citations & labels: %+v", reps)
	}
}
