package handler

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"researchai/internal/config"
	"researchai/internal/model"
	"researchai/internal/pkg/ragclient"
	"researchai/internal/router"
	"researchai/internal/service"
	"researchai/internal/worker"
)

func TestBatchPaperUploadLimitsAndPreservesNotesOnPaperDeletion(t *testing.T) {
	api, call, stu, _ := setupPlanningAPI(t)
	api.Cfg.Server.Upload = t.TempDir()
	api.Library.UploadDir = api.Cfg.Server.Upload
	srv := api.Routes()

	buildBatchReq := func(path, projectHeader string, count int, eachBytes int) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for i := 0; i < count; i++ {
			part, err := mw.CreateFormFile("files", fmt.Sprintf("batch_paper_%02d.pdf", i+1))
			if err != nil {
				t.Fatal(err)
			}
			payload := append([]byte(fmt.Sprintf("%%PDF-1.4\n%%%% paper-%d\n", i)), bytes.Repeat([]byte("A"), eachBytes)...)
			payload = append(payload, []byte("\n%%EOF\n")...)
			_, _ = part.Write(payload)
		}
		_ = mw.Close()
		req := httptest.NewRequest("POST", "/api/v1"+path, &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+stu)
		if projectHeader != "" {
			req.Header.Set("X-Project-ID", projectHeader)
		}
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		return rr
	}

	// 1. Cross-project mismatch returns 403 / 40301.
	rrMismatch := buildBatchReq("/projects/proj-a/papers/batch", "proj-b", 1, 64)
	codeMismatch, _ := decodeEnvelope[any](t, rrMismatch)
	if rrMismatch.Code != 403 || codeMismatch != 40301 {
		t.Fatalf("expected 403/40301 on batch upload project mismatch, got %d/%d", rrMismatch.Code, codeMismatch)
	}

	// 2. Reject > 10 files in one batch (400).
	rrTooMany := buildBatchReq("/projects/proj-a/papers/batch", "proj-a", 11, 64)
	if rrTooMany.Code != 400 {
		t.Fatalf("expected 400 when uploading >10 PDFs, got %d %s", rrTooMany.Code, rrTooMany.Body.String())
	}

	// 3. Valid 2-file batch succeeds with 202.
	rrOK := buildBatchReq("/projects/proj-a/papers/batch", "proj-a", 2, 128)
	if rrOK.Code != 202 {
		t.Fatalf("expected 202 on 2-file batch upload, got %d %s", rrOK.Code, rrOK.Body.String())
	}
	_, batchRes := decodeEnvelope[struct {
		UploadedCount int                 `json:"uploaded_count"`
		Papers        []service.PaperItem `json:"papers"`
	}](t, rrOK)
	if batchRes.UploadedCount != 2 || len(batchRes.Papers) != 2 {
		t.Fatalf("unexpected batch result: %+v", batchRes)
	}
	targetPaper := batchRes.Papers[0]
	pageCnt := 1
	if err := api.DB.Model(&model.Paper{}).Where("id = ?", targetPaper.ID).Updates(map[string]any{
		"parse_status":  "ready",
		"index_version": 1,
		"page_count":    &pageCnt,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := api.DB.Create(&model.PaperPage{
		ID:        targetPaper.ID + "_p1",
		PaperID:   targetPaper.ID,
		ProjectID: "proj-a",
		PageNo:    1,
		Content:   "摘录片段所在页面正文",
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 4. Create an annotation on targetPaper, a note bound solely to targetPaper, and a multi-paper note.
	rAnn := call("POST", "/projects/proj-a/annotations", jsonText(map[string]any{
		"paper_id": targetPaper.ID,
		"page_no":  1,
		"quote":    "摘录片段",
		"comment":  "应保留的批注",
	}), stu, "proj-a")
	if rAnn.Code != 201 {
		t.Fatalf("create annotation failed: %d %s", rAnn.Code, rAnn.Body)
	}

	rSoleNote := call("POST", "/projects/proj-a/notes", jsonText(map[string]any{
		"note_type":  "reading",
		"title":      "仅关联待删文献的阅读笔记",
		"paper_refs": []string{targetPaper.Code},
		"goal":       "独立撰写的阅读内容",
	}), stu, "proj-a")
	if rSoleNote.Code != 201 {
		t.Fatalf("create sole note failed: %d %s", rSoleNote.Code, rSoleNote.Body)
	}
	_, soleNote := decodeEnvelope[service.NoteDTO](t, rSoleNote)

	rSharedNote := call("POST", "/projects/proj-a/notes", jsonText(map[string]any{
		"note_type":  "reading",
		"title":      "多篇文献联合对比笔记",
		"paper_refs": []string{targetPaper.Code, "论文A"},
		"goal":       "保留每个参考来源以及阅读内容",
	}), stu, "proj-a")
	if rSharedNote.Code != 201 {
		t.Fatalf("create shared note failed: %d %s", rSharedNote.Code, rSharedNote.Body)
	}
	_, sharedNote := decodeEnvelope[service.NoteDTO](t, rSharedNote)

	// A note which only mentions the code and another paper ID with the same
	// prefix are not matched by substring; a real inline anchor is marked.
	createReading := func(title, observation string, refs ...string) service.NoteDTO {
		t.Helper()
		r := call("POST", "/projects/proj-a/notes", jsonText(map[string]any{
			"note_type": "reading", "title": title, "paper_refs": refs, "observation": observation,
		}), stu, "proj-a")
		if r.Code != 201 {
			t.Fatalf("create note %s: %d %s", title, r.Code, r.Body)
		}
		_, note := decodeEnvelope[service.NoteDTO](t, r)
		return note
	}
	prose := createReading("背景比较 "+targetPaper.Code, "原始笔记内容 "+targetPaper.Code)
	anchor := "[[paper:" + targetPaper.ID + ":1|原阅读摘录]]"
	inline := createReading("正文引用", "手写摘录 "+anchor+"；正文保留")
	exact := createReading("ID 边界", "其他文献 [[paper:"+targetPaper.ID+"-other:1|其他来源]]")
	withAnchor := createReading("结构化锚点", "保留正文", anchor)

	rDelPaper := call("DELETE", "/projects/proj-a/papers/"+targetPaper.ID, "", stu, "proj-a")
	if rDelPaper.Code != 202 && rDelPaper.Code != 200 {
		t.Fatalf("delete paper failed: %d %s", rDelPaper.Code, rDelPaper.Body)
	}
	rAnns := call("GET", "/projects/proj-a/annotations?paper_id="+targetPaper.ID, "", stu, "proj-a")
	_, keptAnns := decodeEnvelope[[]service.AnnotationDTO](t, rAnns)
	if rAnns.Code != 200 || len(keptAnns) != 1 || keptAnns[0].Quote != "摘录片段" ||
		keptAnns[0].Comment != "应保留的批注" || !keptAnns[0].SourceRemoved {
		t.Fatalf("expected intact annotation and removed-source flag: %d %s", rAnns.Code, rAnns.Body)
	}
	for _, tc := range []struct {
		original service.NoteDTO
		removed  string
	}{
		{soleNote, targetPaper.Code}, {sharedNote, targetPaper.Code},
		{prose, ""}, {inline, "原阅读摘录"}, {exact, ""}, {withAnchor, anchor},
	} {
		r := call("GET", "/projects/proj-a/notes/"+tc.original.ID, "", stu, "proj-a")
		_, kept := decodeEnvelope[service.NoteDTO](t, r)
		if r.Code != 200 || kept.Title != tc.original.Title || kept.Goal != tc.original.Goal ||
			kept.Observation != tc.original.Observation || !slices.Equal(kept.PaperRefs, tc.original.PaperRefs) {
			t.Fatalf("note %s not preserved: %d %s", tc.original.Title, r.Code, r.Body)
		}
		if tc.removed == "" && len(kept.RemovedPaperRefs) != 0 ||
			tc.removed != "" && !slices.Equal(kept.RemovedPaperRefs, []string{tc.removed}) {
			t.Fatalf("wrong removed sources for %s: %+v", tc.original.Title, kept.RemovedPaperRefs)
		}
	}

	updated := call("PUT", "/projects/proj-a/notes/"+sharedNote.ID, jsonText(map[string]any{
		"goal": "可以继续编辑", "paper_refs": sharedNote.PaperRefs,
	}), stu, "proj-a")
	_, edited := decodeEnvelope[service.NoteDTO](t, updated)
	if updated.Code != 200 || edited.Goal != "可以继续编辑" || !slices.Equal(edited.RemovedPaperRefs, []string{targetPaper.Code}) {
		t.Fatalf("existing historical refs should not prevent editing a note: %d %s", updated.Code, updated.Body)
	}
	createNew := call("POST", "/projects/proj-a/notes", jsonText(map[string]any{
		"title": "新引用必须验证来源", "paper_refs": []string{anchor},
	}), stu, "proj-a")
	if createNew.Code != 400 {
		t.Fatalf("new references must still pass source validation: %d %s", createNew.Code, createNew.Body)
	}

	// 5. Direct single note delete (DELETE /projects/:id/notes/:nid).
	if rDelNote := call("DELETE", "/projects/proj-a/notes/"+sharedNote.ID, "", stu, "proj-a"); rDelNote.Code != 200 {
		t.Fatalf("expected 200 on DELETE note, got %d %s", rDelNote.Code, rDelNote.Body)
	}
	if rAfterDel := call("GET", "/projects/proj-a/notes/"+sharedNote.ID, "", stu, "proj-a"); rAfterDel.Code != 404 {
		t.Fatalf("expected 404 after DELETE note, got %d", rAfterDel.Code)
	}
}

func TestDualPortalAuthMentorSelectAndMentorStudentManagement(t *testing.T) {
	_, call, _, mentorTok := setupPlanningAPI(t)

	// 1. Register a new mentor account via POST /auth/register.
	rRegMentor := call("POST", "/auth/register", jsonText(map[string]any{
		"login_name": "mentor_wang_new",
		"password":   "secret123",
		"name":       "王教授",
		"role":       "mentor",
	}), "", "")
	if rRegMentor.Code != 201 {
		t.Fatalf("register mentor failed: %d %s", rRegMentor.Code, rRegMentor.Body)
	}
	_, regMentorData := decodeEnvelope[struct {
		Token string       `json:"token"`
		User  service.User `json:"user"`
	}](t, rRegMentor)
	if regMentorData.User.Role != "mentor" || regMentorData.Token == "" {
		t.Fatalf("unexpected registered mentor: %+v", regMentorData)
	}

	// 2. Register a new student account without pre-binding mentor -> onboarded == false!
	rRegStu := call("POST", "/auth/register", jsonText(map[string]any{
		"login_name":   "stu_chen_new",
		"password":     "secret123",
		"name":         "陈同学",
		"role":         "student",
		"grade":        "2026级硕士",
		"project_name": "陈同学自拟课题空间",
	}), "", "")
	if rRegStu.Code != 201 {
		t.Fatalf("register student failed: %d %s", rRegStu.Code, rRegStu.Body)
	}
	_, regStuData := decodeEnvelope[struct {
		Token string       `json:"token"`
		User  service.User `json:"user"`
	}](t, rRegStu)
	if regStuData.User.Onboarded {
		t.Fatalf("newly registered student should have onboarded=false on first login")
	}

	// 3. Portal separation & explicit account-not-found / wrong-password error codes.
	rMissingStu := call("POST", "/auth/login", jsonText(map[string]any{
		"login_name":  "ghost_student_001",
		"password":    "secret123",
		"portal_role": "student",
	}), "", "")
	if rMissingStu.Code != 404 || !strings.Contains(rMissingStu.Body.String(), "不存在") {
		t.Fatalf("expected 404 account not found for unknown student, got %d %s", rMissingStu.Code, rMissingStu.Body)
	}
	rWrongPwd := call("POST", "/auth/login", jsonText(map[string]any{
		"login_name":  "stu_chen_new",
		"password":    "wrong_pwd_999",
		"portal_role": "student",
	}), "", "")
	if rWrongPwd.Code != 401 || !strings.Contains(rWrongPwd.Body.String(), "密码不正确") {
		t.Fatalf("expected 401 wrong password message, got %d %s", rWrongPwd.Code, rWrongPwd.Body)
	}
	rWrongPortal := call("POST", "/auth/login", jsonText(map[string]any{
		"login_name":  "stu_chen_new",
		"password":    "secret123",
		"portal_role": "mentor",
	}), "", "")
	wrongCode, _ := decodeEnvelope[any](t, rWrongPortal)
	if rWrongPortal.Code != 403 || wrongCode != 40302 {
		t.Fatalf("expected 403/40302 when student logs into mentor portal, got %d/%d", rWrongPortal.Code, wrongCode)
	}

	// 4. Mark onboarded -> subsequent /me returns onboarded=true.
	if rOnboard := call("POST", "/me/onboard", `{}`, regStuData.Token, ""); rOnboard.Code != 200 {
		t.Fatalf("POST /me/onboard failed: %d", rOnboard.Code)
	}
	_, meAfter := decodeEnvelope[struct {
		User service.User `json:"user"`
	}](t, call("GET", "/me", "", regStuData.Token, ""))
	if !meAfter.User.Onboarded {
		t.Fatalf("expected onboarded=true after POST /me/onboard")
	}

	// 5. Student binds project to 王教授 directly by mentor login_name ("mentor_wang_new") via PATCH /projects/:id!
	_, stuProjs := decodeEnvelope[[]map[string]any](t, call("GET", "/projects", "", regStuData.Token, ""))
	stuProjID := stuProjs[0]["id"].(string)
	rBind := call("PATCH", "/projects/"+stuProjID, jsonText(map[string]any{
		"mentor_id": "mentor_wang_new",
	}), regStuData.Token, stuProjID)
	if rBind.Code != 200 || !strings.Contains(rBind.Body.String(), "王教授") {
		t.Fatalf("PATCH project mentor failed: %d %s", rBind.Code, rBind.Body)
	}

	// 6. Student cannot call POST /mentor/students (403/40302); Mentor can add new student directly and unbind!
	if rStuAdd := call("POST", "/mentor/students", `{"login_name":"illegal"}`, regStuData.Token, ""); rStuAdd.Code != 403 {
		t.Fatalf("expected 403 when student calls POST /mentor/students, got %d", rStuAdd.Code)
	}
	rMentorAdd := call("POST", "/mentor/students", jsonText(map[string]any{
		"login_name":          "stu_added_by_mentor",
		"name":                "赵同学",
		"grade":               "2025级博士",
		"mentor_mode":         "scoped",
		"mentor_topic_detail": "限定低开销视觉语言模型方向",
	}), mentorTok, "")
	if rMentorAdd.Code != 201 {
		t.Fatalf("POST /mentor/students failed: %d %s", rMentorAdd.Code, rMentorAdd.Body)
	}
	_, addedStu := decodeEnvelope[service.AddMentorStudentResultDTO](t, rMentorAdd)
	if !addedStu.CreatedNewAccount || addedStu.ProjectID == "" {
		t.Fatalf("unexpected added student result: %+v", addedStu)
	}
	_, mOv := decodeEnvelope[service.MentorOverviewDTO](t, call("GET", "/mentor/overview", "", mentorTok, ""))
	foundAdded := false
	for _, s := range mOv.Students {
		if s.StudentID == addedStu.StudentID {
			foundAdded = true
		}
	}
	if !foundAdded {
		t.Fatalf("newly added student missing from mentor overview: %+v", mOv.Students)
	}
	if rUnbind := call("DELETE", "/mentor/students/"+addedStu.StudentID, "", mentorTok, ""); rUnbind.Code != 200 {
		t.Fatalf("DELETE /mentor/students/:sid failed: %d %s", rUnbind.Code, rUnbind.Body)
	}
}

func TestStageReportFreezeUnfreezeAndExplicitMentorSync(t *testing.T) {
	_, call, stu, mentor := setupPlanningAPI(t)

	// Create draft report
	rCreate := call("POST", "/projects/proj-a/reports", jsonText(map[string]any{
		"title":         "阶段报告冻结解冻测试",
		"background_md": "初稿背景内容",
		"results_md":    "初稿结果内容",
		"next_plan_md":  "初稿下一步计划",
	}), stu, "proj-a")
	if rCreate.Code != 201 {
		t.Fatalf("create report failed: %d %s", rCreate.Code, rCreate.Body)
	}
	_, created := decodeEnvelope[service.StageReportDTO](t, rCreate)

	// Freeze report -> review_status == "frozen", synced_to_mentor == false, NOT visible to mentor!
	rFreeze := call("POST", "/projects/proj-a/reports/"+created.ID+"/freeze", `{}`, stu, "proj-a")
	if rFreeze.Code != 200 {
		t.Fatalf("freeze report failed: %d %s", rFreeze.Code, rFreeze.Body)
	}
	_, frozen := decodeEnvelope[service.StageReportDTO](t, rFreeze)
	if frozen.ReviewStatus != "frozen" || frozen.SyncedToMentor {
		t.Fatalf("expected frozen unsynced report, got %+v", frozen)
	}

	// Frozen report blocks edits with 409
	if rEditBlocked := call("PUT", "/projects/proj-a/reports/"+created.ID, `{"title":"尝试篡改冻结报告"}`, stu, "proj-a"); rEditBlocked.Code != 409 {
		t.Fatalf("expected 409 when editing frozen report, got %d", rEditBlocked.Code)
	}

	// Mentor does NOT see locally frozen report before explicit upload
	_, mRepsBefore := decodeEnvelope[[]service.StageReportDTO](t, call("GET", "/projects/proj-a/mentor/reports", "", mentor, "proj-a"))
	for _, mr := range mRepsBefore {
		if mr.ID == created.ID {
			t.Fatalf("frozen unsynced report leaked to mentor before explicit sync: %+v", mr)
		}
	}

	// Unfreeze report -> review_status == "draft", edits succeed directly!
	rUnfreeze := call("POST", "/projects/proj-a/reports/"+created.ID+"/unfreeze", `{}`, stu, "proj-a")
	if rUnfreeze.Code != 200 {
		t.Fatalf("unfreeze report failed: %d %s", rUnfreeze.Code, rUnfreeze.Body)
	}
	rEditOK := call("PUT", "/projects/proj-a/reports/"+created.ID, `{"results_md":"网页端直接修订后的阶段结果"}`, stu, "proj-a")
	if rEditOK.Code != 200 {
		t.Fatalf("edit after unfreeze failed: %d %s", rEditOK.Code, rEditOK.Body)
	}

	// Re-freeze then explicitly sync to mentor -> mentor now sees the updated report!
	if rf2 := call("POST", "/projects/proj-a/reports/"+created.ID+"/freeze", `{}`, stu, "proj-a"); rf2.Code != 200 {
		t.Fatalf("re-freeze failed: %d", rf2.Code)
	}
	rSync := call("POST", "/projects/proj-a/reports/"+created.ID+"/sync", `{}`, stu, "proj-a")
	if rSync.Code != 200 {
		t.Fatalf("sync report failed: %d %s", rSync.Code, rSync.Body)
	}
	_, mRepsAfter := decodeEnvelope[[]service.StageReportDTO](t, call("GET", "/projects/proj-a/mentor/reports", "", mentor, "proj-a"))
	found := false
	for _, mr := range mRepsAfter {
		if mr.ID == created.ID && strings.Contains(mr.ResultsMd, "网页端直接修订后的阶段结果") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected synced frozen report in mentor reports, got %+v", mRepsAfter)
	}
}

func TestGeneralQAWhenRAGDownAndRealModelNamePropagation(t *testing.T) {
	api, call, stu, _ := setupPlanningAPI(t)

	// Configure a live TLS OpenAI-compatible mock server with real model name "deepseek-v4.1-flash" + "qwen-coder-plus".
	var capturedModels []string
	llmSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reqBody struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		capturedModels = append(capturedModels, reqBody.Model)
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"content": "1 + 1 = 2。"}}}}
		raw, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\ndata: {\"usage\":{\"prompt_tokens\":18,\"completion_tokens\":6}}\n\ndata: [DONE]\n\n", string(raw))
	}))
	defer llmSrv.Close()

	pool := x509.NewCertPool()
	pool.AddCert(llmSrv.Certificate())
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}

	epPrimary := config.Endpoint{Provider: "deepseek", Model: "deepseek-v4.1-flash", BaseURL: llmSrv.URL + "/v1", Key: "sk-test-live", InputPrice: 1, OutputPrice: 2}
	epCode := config.Endpoint{Provider: "qwen", Model: "qwen-coder-plus", BaseURL: llmSrv.URL + "/v1", Key: "sk-test-live", InputPrice: 2, OutputPrice: 6}
	api.Cfg.Router.Mode = "live"
	api.Cfg.DeepSeek.ChatModel = "deepseek-v4.1-flash"
	api.Cfg.DeepSeek.ReasonerModel = "deepseek-v4.1-flash"
	api.Cfg.DeepSeek.BaseURL = llmSrv.URL + "/v1"
	api.Cfg.DeepSeek.APIKey = "sk-test-live"
	api.Cfg.Router.Tiers = map[string]config.Pair{
		"light":        {Primary: epPrimary, Backup: epPrimary},
		"long_context": {Primary: epPrimary, Backup: epPrimary},
		"reasoning":    {Primary: epPrimary, Backup: epPrimary},
		"code":         {Primary: epCode, Backup: epPrimary},
	}
	api.Cfg.Router.Models = map[string]config.ConfiguredModel{
		"deepseek-v4.1-flash": {Endpoint: epPrimary, Tier: "light", Label: "deepseek-v4.1-flash"},
		"qwen-coder-plus":     {Endpoint: epCode, Tier: "code", Label: "qwen-coder-plus"},
	}
	api.Model = router.Channel{Config: api.Cfg, HTTP: httpClient}

	// Point RAG to an unreachable closed server to prove general QA still succeeds when rag-python is completely down!
	closedRAG := httptest.NewServer(http.NotFoundHandler())
	closedRAG.Close()
	brokenRAGClient := ragclient.New(closedRAG.URL, strings.Repeat("x", 32), 1)
	api.RAG = brokenRAGClient
	brokenSearch := &service.RetrievalEngine{Library: api.Library, Backend: brokenRAGClient, Notes: service.PrivateNoteSearch{DB: api.DB}}
	api.Search = brokenSearch
	api.Retrieval = brokenSearch

	// Create a brand-new empty project with 0 papers!
	rNewProj := call("POST", "/projects", `{"name":"零文献通用问答验证课题","field":"计算机科学"}`, stu, "")
	if rNewProj.Code != 201 {
		t.Fatalf("create empty project failed: %d %s", rNewProj.Code, rNewProj.Body)
	}
	_, createdProj := decodeEnvelope[map[string]any](t, rNewProj)
	emptyProjID := createdProj["id"].(string)

	// 1. Ask "1+1等于几" on 0-paper project with rag-python DOWN -> succeeds with "1 + 1 = 2" and real model_name!
	rQA := call("POST", "/projects/"+emptyProjID+"/qa/stream", jsonText(map[string]any{
		"query":             "1+1等于几",
		"client_request_id": "req-general-math-1",
	}), stu, emptyProjID)
	if rQA.Code != 200 || !strings.Contains(rQA.Body.String(), "1 + 1 = 2") || !strings.Contains(rQA.Body.String(), `"model_name":"deepseek-v4.1-flash"`) {
		t.Fatalf("expected general QA to succeed with real model_name even when RAG is down: %d %s", rQA.Code, rQA.Body.String())
	}

	_, sessionsBefore := decodeEnvelope[[]map[string]any](t, call("GET", "/projects/"+emptyProjID+"/qa/sessions", "", stu, emptyProjID))
	sid := sessionsBefore[0]["id"].(string)

	// 2. Explicit model_override ("qwen-coder-plus") in the SAME session routes directly to qwen-coder-plus, includes history, and persists model_name!
	rOverride := call("POST", "/projects/"+emptyProjID+"/qa/stream", jsonText(map[string]any{
		"session_id":        sid,
		"query":             "请用Python写一行加法示例承接上一问",
		"client_request_id": "req-override-model-2",
		"model_override":    "qwen-coder-plus",
	}), stu, emptyProjID)
	if rOverride.Code != 200 || !strings.Contains(rOverride.Body.String(), `"model_name":"qwen-coder-plus"`) {
		t.Fatalf("expected model_override qwen-coder-plus in SSE output, got %d %s", rOverride.Code, rOverride.Body.String())
	}
	if len(capturedModels) < 2 || capturedModels[1] != "qwen-coder-plus" {
		t.Fatalf("expected outbound LLM call to use qwen-coder-plus, got %+v", capturedModels)
	}

	rMsgs := call("GET", "/projects/"+emptyProjID+"/qa/sessions/"+sid+"/messages", "", stu, emptyProjID)
	if !strings.Contains(rMsgs.Body.String(), `"model_name":"deepseek-v4.1-flash"`) || !strings.Contains(rMsgs.Body.String(), `"model_name":"qwen-coder-plus"`) {
		t.Fatalf("expected persisted real model_name in QA session messages, got %s", rMsgs.Body.String())
	}

	// 3. Seed a published paper in proj-a: general math QA STILL succeeds when rag-python is down, while grounded verifiable query fails with 50201!
	pCnt := 1
	_ = api.DB.Create(&model.Paper{
		ID:           "paper-rag-down-check",
		ProjectID:    "proj-a",
		Code:         "论文R1",
		Title:        "RAG Fault Drill Paper",
		ParseStatus:  "ready",
		IndexVersion: 1,
		PageCount:    &pCnt,
	}).Error
	rGeneralWhenRAGDownWithPapers := call("POST", "/projects/proj-a/qa/stream", jsonText(map[string]any{
		"query":             "1+1等于几",
		"client_request_id": "req-general-when-rag-down",
	}), stu, "proj-a")
	if rGeneralWhenRAGDownWithPapers.Code != 200 || !strings.Contains(rGeneralWhenRAGDownWithPapers.Body.String(), "1 + 1 = 2") {
		t.Fatalf("expected general QA on project with papers to succeed even when RAG is down, got %d %s", rGeneralWhenRAGDownWithPapers.Code, rGeneralWhenRAGDownWithPapers.Body.String())
	}

	rDrill := call("POST", "/projects/proj-a/qa/stream", jsonText(map[string]any{
		"query":             "断网演练：请给出可核验的结论",
		"client_request_id": "req-offline-drill-check",
	}), stu, "proj-a")
	if !strings.Contains(rDrill.Body.String(), `"code":50201`) {
		t.Fatalf("expected grounded verifiable query to report 50201 when RAG is down, got %s", rDrill.Body.String())
	}
}

func TestPlanningImportPaperAndManualStageTrigger(t *testing.T) {
	_, call, stu, _ := setupPlanningAPI(t)

	// 1. Import external verified paper from planning into project literature library
	rImp := call("POST", "/projects/proj-b/planning/papers", jsonText(map[string]any{
		"title":   "Planning Retrieved Paper on Low-Resource Adaptation",
		"authors": "Zhang et al.",
		"year":    "2025",
		"venue":   "NeurIPS",
		"summary": "Proposes lightweight gating for low-resource domain adaptation.",
	}), stu, "proj-b")
	if rImp.Code != 201 {
		t.Fatalf("POST /planning/papers failed: %d %s", rImp.Code, rImp.Body)
	}
	// Duplicate import is idempotent (200, already_existed=true)
	rDup := call("POST", "/projects/proj-b/planning/papers", jsonText(map[string]any{
		"title": "Planning Retrieved Paper on Low-Resource Adaptation",
	}), stu, "proj-b")
	if rDup.Code != 200 || !strings.Contains(rDup.Body.String(), `"already_existed":true`) {
		t.Fatalf("expected idempotent 200 on duplicate planning paper import, got %d %s", rDup.Code, rDup.Body)
	}

	// 2. Create new empty project -> calling /planning/stages/generate with only_existing=true returns [] without auto-generating AI drafts!
	rNew := call("POST", "/projects", `{"name":"手动生成排期测试课题","field":"人工智能"}`, stu, "")
	_, newProj := decodeEnvelope[map[string]any](t, rNew)
	pid := newProj["id"].(string)

	rOnlyExisting := call("POST", "/projects/"+pid+"/planning/stages/generate", `{"only_existing":true}`, stu, pid)
	_, initialDrafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, rOnlyExisting)
	if rOnlyExisting.Code != 200 || len(initialDrafts) != 0 {
		t.Fatalf("expected 0 auto-generated stages when only_existing=true on empty schedule, got %d %+v", rOnlyExisting.Code, initialDrafts)
	}
}

func buildMinimalReadablePDF(text string) []byte {
	stream := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	off1 := b.Len()
	b.WriteString("1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n")
	off2 := b.Len()
	b.WriteString("2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n")
	off3 := b.Len()
	b.WriteString("3 0 obj << /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >> endobj\n")
	off4 := b.Len()
	fmt.Fprintf(&b, "4 0 obj << /Length %d >> stream\n%s\nendstream endobj\n", len(stream), stream)
	off5 := b.Len()
	b.WriteString("5 0 obj << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> endobj\n")
	xrefOff := b.Len()
	fmt.Fprintf(&b, "xref\n0 6\n0000000000 65535 f \n%010d 00000 n \n%010d 00000 n \n%010d 00000 n \n%010d 00000 n \n%010d 00000 n \n", off1, off2, off3, off4, off5)
	fmt.Fprintf(&b, "trailer << /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefOff)
	return b.Bytes()
}

func TestLocalFallbackPDFParseSourceURLAndAttachFile(t *testing.T) {
	api, call, stu, _ := setupPlanningAPI(t)
	api.Cfg.Server.Upload = t.TempDir()
	api.Library.UploadDir = api.Cfg.Server.Upload
	srv := api.Routes()

	// 1. Import a paper whose PDF cannot be auto-downloaded -> preserves source_url and has_file=false.
	rImp := call("POST", "/projects/proj-b/planning/papers", jsonText(map[string]any{
		"title":   "Closed Access Scheduling Optimization Paper",
		"authors": "Chen et al.",
		"year":    "2026",
		"venue":   "IEEE TWC",
		"url":     "https://ieeexplore.ieee.org/document/99887766",
		"summary": "Dynamic scheduling under edge constraints.",
	}), stu, "proj-b")
	if rImp.Code != 201 {
		t.Fatalf("expected 201 on planning import, got %d %s", rImp.Code, rImp.Body.String())
	}
	_, impBody := decodeEnvelope[struct {
		Paper             model.Paper `json:"paper"`
		SourceURL         string      `json:"source_url"`
		AutoDownloadedPDF bool        `json:"auto_downloaded_pdf"`
	}](t, rImp)
	if impBody.AutoDownloadedPDF || impBody.SourceURL != "https://ieeexplore.ieee.org/document/99887766" {
		t.Fatalf("expected source_url preserved without auto download, got %+v", impBody)
	}

	// Verify GET /projects/proj-b/papers returns source_url and has_file=false.
	rList := call("GET", "/projects/proj-b/papers", "", stu, "proj-b")
	_, items := decodeEnvelope[[]service.PaperItem](t, rList)
	var found *service.PaperItem
	for i := range items {
		if items[i].ID == impBody.Paper.ID {
			found = &items[i]
			break
		}
	}
	if found == nil || found.HasFile || found.SourceURL != "https://ieeexplore.ieee.org/document/99999999" && found.SourceURL != "https://ieeexplore.ieee.org/document/99887766" {
		t.Fatalf("expected imported paper in list with source_url and has_file=false, got %+v", found)
	}

	// 2. Attach user-downloaded PDF via POST /projects/proj-b/papers/:pid/file.
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("file", "closed_access.pdf")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(buildMinimalReadablePDF("Dynamic Edge Scheduling Reinforcement Learning"))
	_ = mw.Close()

	req := httptest.NewRequest("POST", "/api/v1/projects/proj-b/papers/"+impBody.Paper.ID+"/file", &mpBuf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+stu)
	req.Header.Set("X-Project-ID", "proj-b")
	rrAttach := httptest.NewRecorder()
	srv.ServeHTTP(rrAttach, req)
	if rrAttach.Code != 202 {
		t.Fatalf("expected 202 attaching PDF to existing paper, got %d %s", rrAttach.Code, rrAttach.Body.String())
	}

	// 3. Process pending job when rag-python (127.0.0.1:1) refuses connection -> LocalFallbackRAG parses via built-in Go parser!
	offlineRAG := ragclient.New("http://127.0.0.1:1", "0123456789abcdef0123456789abcdef", 1)
	fallback := service.NewLocalFallbackRAG(offlineRAG, api.Library)
	w := worker.New(api.DB, fallback, api.Library, 2*time.Second)
	worked, err := w.RunOnce(context.Background())
	if err != nil || !worked {
		t.Fatalf("expected worker RunOnce with LocalFallbackRAG to succeed when rag-python is offline, worked=%v err=%v", worked, err)
	}

	rAfter := call("GET", "/projects/proj-b/papers/"+impBody.Paper.ID, "", stu, "proj-b")
	_, parsedItem := decodeEnvelope[service.PaperItem](t, rAfter)
	if parsedItem.ParseStatus != "ready" || !parsedItem.HasFile || parsedItem.LastError != "" || parsedItem.PageCount == nil || *parsedItem.PageCount < 1 {
		t.Fatalf("expected paper to become ready via pure-Go fallback parser, got %+v", parsedItem)
	}
}

func TestPlanningStageDateValidationConstraintsAndSeedPasswordSync(t *testing.T) {
	api, call, stu, _ := setupPlanningAPI(t)

	// 1. Invalid date range (target_deadline < start_date) returns 400.
	rInvalid := call("POST", "/projects/proj-a/planning/stages/generate", jsonText(map[string]any{
		"start_date":      "2026-06-15",
		"target_deadline": "2026-05-01",
	}), stu, "proj-a")
	if rInvalid.Code != 400 || !strings.Contains(rInvalid.Body.String(), "目标截止日期不能早于计划开始日期") {
		t.Fatalf("expected 400 on inverted stage dates, got %d %s", rInvalid.Code, rInvalid.Body.String())
	}

	// 2. Valid dates + weekly_hours + schedule_notes + stage_prompt enrich stage drafts with date spans & constraints.
	rValid := call("POST", "/projects/proj-a/planning/stages/generate", jsonText(map[string]any{
		"start_date":      "2026-03-01",
		"target_deadline": "2026-05-24",
		"weekly_hours":    18,
		"schedule_notes":  "4月中旬预留中期答辩准备",
		"stage_prompt":    "每阶段必须产出可复现消融脚本",
	}), stu, "proj-a")
	if rValid.Code != 200 {
		t.Fatalf("expected 200 generating constrained stage drafts, got %d %s", rValid.Code, rValid.Body.String())
	}
	_, drafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, rValid)
	hasEnriched := false
	for _, d := range drafts {
		if d.Status != "done" && strings.Contains(d.StageLabel, "2026-") && strings.Contains(d.PlanningBasis, "每周投入约 18 小时") {
			hasEnriched = true
			break
		}
	}
	if len(drafts) == 0 || !hasEnriched {
		t.Fatalf("expected non-done stage drafts enriched with calendar span and constraints, got %+v", drafts)
	}

	// 3. Re-running model.Seed updates existing student_lin & mentor_zhu passwords idempotently.
	t.Setenv("DEMO_PASSWORD_STUDENT_LIN", "stu_fixed_pw_check_123")
	t.Setenv("DEMO_PASSWORD_MENTOR_ZHU", "mentor_fixed_pw_check_456")
	t.Setenv("DEMO_PASSWORD_ADMIN", "admin_fixed_pw_check_789")
	if err := model.Seed(api.DB, "demo"); err != nil {
		t.Fatalf("re-seed failed: %v", err)
	}
	rStuLogin := call("POST", "/auth/login", `{"login_name":"student_lin","password":"stu_fixed_pw_check_123","expected_role":"student"}`, "", "")
	if rStuLogin.Code != 200 {
		t.Fatalf("expected student_lin login with synced password to return 200, got %d %s", rStuLogin.Code, rStuLogin.Body.String())
	}
	rMentorLogin := call("POST", "/auth/login", `{"login_name":"mentor_zhu","password":"mentor_fixed_pw_check_456","expected_role":"mentor"}`, "", "")
	if rMentorLogin.Code != 200 {
		t.Fatalf("expected mentor_zhu login with synced password to return 200, got %d %s", rMentorLogin.Code, rMentorLogin.Body.String())
	}
}
