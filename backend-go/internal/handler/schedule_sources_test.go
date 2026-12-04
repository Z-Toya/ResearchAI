package handler

import (
	"strings"
	"testing"

	"researchai/internal/model"
	"researchai/internal/service"
)

func TestScheduleSourcesReuseTasksAndVersions(t *testing.T) {
	api, call, student, mentor := setupPlanningAPI(t)
	const project = "proj-a"
	const base = "/projects/proj-a"
	if err := api.DB.Create(&model.QASession{ID: "test-qa", ProjectID: project, Title: "科研验证"}).Error; err != nil {
		t.Fatal(err)
	}
	messages := []model.QAMessage{
		{ID: "question", ProjectID: project, SessionID: "test-qa", ClientRequestID: "turn-1",
			Role: "user", Status: "completed", Content: "如何验证重排延迟？"},
		{ID: "answer", ProjectID: project, SessionID: "test-qa", ClientRequestID: "turn-1",
			Role: "assistant", Status: "completed", Content: "分层记录各组耗时。"},
		{ID: "failed-answer", ProjectID: project, SessionID: "test-qa", ClientRequestID: "turn-2",
			Role: "assistant", Status: "failed"},
	}
	if err := api.DB.Create(&messages).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"question", "failed-answer"} {
		res := call("POST", base+"/qa/messages/"+id+"/convert", `{"target":"task"}`, student, project)
		if res.Code != 400 {
			t.Fatalf("only completed answers may be converted: %d %s", res.Code, res.Body)
		}
	}
	convertPath := base + "/qa/messages/answer/convert"
	if res := call("POST", convertPath, `{"target":"task"}`, mentor, project); res.Code != 403 {
		t.Fatalf("mentor may not convert the student's answers: %d %s", res.Code, res.Body)
	}
	converted := ""
	for i := 0; i < 2; i++ {
		res := call("POST", convertPath, `{"target":"task"}`, student, project)
		_, task := decodeEnvelope[service.ConvertedQATask](t, res)
		if res.Code != 200 || task.CreatedID == "" || (i > 0 && converted != task.CreatedID) ||
			task.Title != "验证科研问答结论：如何验证重排延迟？" {
			t.Fatalf("conversion must return a stable task with its original question: %d %s", res.Code, res.Body)
		}
		converted = task.CreatedID
	}

	res := call("GET", base+"/recommendations", "", student, project)
	_, recs := decodeEnvelope[[]service.RecommendationDTO](t, res)
	if res.Code != 200 || len(recs) != 3 || recs[2].ID != "r3" || recs[2].AdoptTarget != "schedule" {
		t.Fatalf("expected project recommendations and schedule action: %d %s", res.Code, res.Body)
	}
	if res := call("POST", base+"/recommendations/rm1/adopt", `{"target":"schedule"}`, student, project); res.Code != 404 {
		t.Fatalf("cannot adopt a recommendation from a different project: %d %s", res.Code, res.Body)
	}
	adoptPath := base + "/recommendations/r3/adopt"
	if err := api.DB.Exec(`CREATE TRIGGER reject_recommendation_adoption BEFORE UPDATE ON recommendations
		BEGIN SELECT RAISE(ABORT, 'cannot record adoption'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if res := call("POST", adoptPath, `{"target":"schedule"}`, student, project); res.Code != 500 {
		t.Fatalf("adoption must fail when the flag cannot be recorded: %d %s", res.Code, res.Body)
	}
	_, current := decodeEnvelope[service.ScheduleResponseDTO](t, call("GET", base+"/schedule", "", student, project))
	if current.CurrentVersion != "v3.0" || len(current.Stages) != 5 {
		t.Fatalf("failed adoption must roll back the task and version: %+v", current)
	}
	if err := api.DB.Exec("DROP TRIGGER reject_recommendation_adoption").Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		res := call("POST", adoptPath, `{"target":"schedule"}`, student, project)
		_, rec := decodeEnvelope[service.RecommendationDTO](t, res)
		if res.Code != 200 || !rec.Adopted || rec.AdoptedAt == nil {
			t.Fatalf("recommendation adoption failed: %d %s", res.Code, res.Body)
		}
	}
	_, current = decodeEnvelope[service.ScheduleResponseDTO](t, call("GET", base+"/schedule", "", student, project))
	_, versions := decodeEnvelope[[]service.PlanVersionDTO](t, call("GET", base+"/schedule/versions", "", student, project))
	if current.CurrentVersion != "v4.0" || len(current.Stages) != 6 || len(versions) != 4 ||
		len(versions[0].SnapshotTasks) != 6 || len(versions[1].SnapshotTasks) != 5 {
		t.Fatalf("each source must add one task and one revision: schedule=%+v versions=%+v", current, versions)
	}
}

func TestCompletedAnswerBecomesOneEditablePrivateNote(t *testing.T) {
	api, call, student, mentor := setupPlanningAPI(t)
	const project = "proj-a"
	const base = "/projects/" + project
	const question = "如何验证重排延迟？"
	answer := strings.Repeat("逐组记录耗时并核对实验日志。\n", 25)
	if err := api.DB.Create(&model.QASession{ID: "note-qa", ProjectID: project, Title: "问答转笔记"}).Error; err != nil {
		t.Fatal(err)
	}
	messages := []model.QAMessage{
		{ID: "note-question", ProjectID: project, SessionID: "note-qa", ClientRequestID: "note-turn",
			Role: "user", Status: "completed", Content: question},
		{ID: "note-answer", ProjectID: project, SessionID: "note-qa", ClientRequestID: "note-turn",
			Role: "assistant", Status: "completed", Content: answer, CitationsJSON: `[
			  {"kind":"paper","target_id":"pA","page_no":7,"verified":true},
			  {"kind":"paper","target_id":"pA","page_no":2,"verified":false},
			  {"kind":"paper","target_id":"pM1","page_no":1,"verified":true}
			]`},
	}
	if err := api.DB.Create(&messages).Error; err != nil {
		t.Fatal(err)
	}
	convert := base + "/qa/messages/note-answer/convert"
	res := call("POST", convert, `{"target":"note"}`, student, project)
	_, created := decodeEnvelope[service.ConvertedQATask](t, res)
	if res.Code != 200 || created.CreatedID == "" || created.Target != "note" {
		t.Fatalf("convert response: %d %s", res.Code, res.Body)
	}
	notePath := base + "/notes/" + created.CreatedID
	_, note := decodeEnvelope[service.NoteDTO](t, call("GET", notePath, "", student, project))
	if note.Goal != question || note.Observation != answer || note.SourceMessage != "note-answer" ||
		!note.IsPrivate || len(note.PaperRefs) != 1 || note.PaperRefs[0] != "论文A p.7" {
		t.Fatalf("note must preserve question, full answer and verified in-project references: %+v", note)
	}
	if res := call("GET", notePath, "", mentor, project); res.Code != 403 {
		t.Fatalf("mentor may not read converted notes: %d %s", res.Code, res.Body)
	}
	res = call("PUT", notePath, `{"title":"已整理","next_step":"核对实验日志","is_private":false}`, student, project)
	_, edited := decodeEnvelope[service.NoteDTO](t, res)
	if res.Code != 200 || !edited.IsPrivate || edited.Title != "已整理" || edited.NextStep != "核对实验日志" {
		t.Fatalf("note must be editable and stay private: %d %s", res.Code, res.Body)
	}
	_, repeat := decodeEnvelope[service.ConvertedQATask](t, call("POST", convert, `{"target":"note"}`, student, project))
	if repeat.CreatedID != created.CreatedID || repeat.Title != edited.Title {
		t.Fatalf("repeat conversion should return the edited note: %+v", repeat)
	}
	_, notes := decodeEnvelope[[]service.NoteDTO](t, call("GET", base+"/notes", "", student, project))
	count := 0
	for _, item := range notes {
		if item.SourceMessage == "note-answer" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one converted note, got %d", count)
	}
}

func TestRecommendedPapersPersistAndCompareWithVerifiedPages(t *testing.T) {
	api, call, student, _ := setupPlanningAPI(t)
	const project = "proj-a"
	const base = "/projects/" + project
	for _, action := range []struct{ recommendation, target string }{{"r1", "literature"}, {"r2", "compare"}} {
		for i := 0; i < 2; i++ {
			res := call("POST", base+"/recommendations/"+action.recommendation+"/adopt",
				`{"target":"`+action.target+`"}`, student, project)
			_, item := decodeEnvelope[service.RecommendationDTO](t, res)
			if res.Code != 200 || !item.Adopted || item.AdoptedPaperID != "p-rec-"+action.recommendation {
				t.Fatalf("expected a stable library record: %d %s", res.Code, res.Body)
			}
		}
	}
	_, recs := decodeEnvelope[[]service.RecommendationDTO](t, call("GET", base+"/recommendations", "", student, project))
	if len(recs) != 3 || recs[0].AdoptedPaperID != "p-rec-r1" || recs[1].AdoptedPaperID != "p-rec-r2" {
		t.Fatalf("adopted records must be visible after reloading: %+v", recs)
	}
	var sourcePage model.PaperPage
	if err := api.DB.Where("paper_id = ? AND page_no = ?", "pA", 7).Take(&sourcePage).Error; err != nil {
		t.Fatal(err)
	}
	if err := api.DB.Model(&model.Paper{}).Where("id = ?", "pA").Update("focus", sourcePage.Content).Error; err != nil {
		t.Fatal(err)
	}
	compare := base + "/papers/compare"
	res := call("POST", compare, `{"paper_ids":["p-rec-r2","pA","p-rec-r2"]}`, student, project)
	_, data := decodeEnvelope[service.PaperComparison](t, res)
	if res.Code != 200 || len(data.Papers) != 2 || len(data.Rows) != 4 || data.SuggestedTopic != "" ||
		data.Papers[0].PaperID != "p-rec-r2" || data.Papers[0].HasFile || data.Papers[0].ParseStatus != "pending" ||
		data.Papers[0].Venue != "SIGIR" || data.Papers[0].Year != "2026" {
		t.Fatalf("comparison must keep the requested order and placeholder metadata: %d %s", res.Code, res.Body)
	}
	for _, row := range data.Rows {
		cell := row.Cells[0]
		if cell.Text != "原件待上传" || cell.Verified || cell.PageNo != 0 {
			t.Fatalf("placeholder cannot claim evidence: %+v", cell)
		}
	}
	if cell := data.Rows[0].Cells[1]; !cell.Verified || cell.PageNo != 7 {
		t.Fatalf("expected a verified match on page 7: %+v", cell)
	}
	if res := call("POST", compare, `{"paper_ids":["pM1"]}`, student, project); res.Code != 404 {
		t.Fatalf("another project's paper may not be compared: %d %s", res.Code, res.Body)
	}
}

func TestConvertQAMessageAndDirectIdeaToResearchPlanning(t *testing.T) {
	api, call, student, mentor := setupPlanningAPI(t)
	const project = "proj-a"
	const base = "/projects/" + project

	if err := api.DB.Create(&model.QASession{ID: "plan-qa", ProjectID: project, Title: "选题灵感问答"}).Error; err != nil {
		t.Fatal(err)
	}
	messages := []model.QAMessage{
		{
			ID: "plan-q", ProjectID: project, SessionID: "plan-qa", ClientRequestID: "plan-turn-1",
			Role: "user", Status: "completed", Content: "如何结合分差门控把密集表格检索重排延迟压到 80ms 内？",
		},
		{
			ID: "plan-a", ProjectID: project, SessionID: "plan-qa", ClientRequestID: "plan-turn-1",
			Role: "assistant", Status: "completed",
			Content: "建议依据 [[paper:pA:7|论文A p.7]] 在单卡 fp16 下引入查询难度分差门控，仅对边界样本执行重排序。",
			CitationsJSON: `[
			  {"kind":"paper","target_id":"pA","label":"论文A p.7","page_no":7,"excerpt":"分差门控实验设置","verified":true},
			  {"kind":"paper","target_id":"pA","label":"论文A p.99","page_no":99,"excerpt":"未核实页码","verified":false},
			  {"kind":"paper","target_id":"pM1","label":"跨课题论文","page_no":1,"excerpt":"越权引用","verified":true}
			]`,
		},
	}
	if err := api.DB.Create(&messages).Error; err != nil {
		t.Fatal(err)
	}

	// Scope & role isolation checks on both /qa/messages/:mid/convert and /planning/qa-ideas
	if r := call("POST", base+"/planning/qa-ideas", `{"title":"越权测试"}`, mentor, project); r.Code != 403 {
		t.Fatalf("mentor should be forbidden from student planning idea intake: %d %s", r.Code, r.Body)
	}
	if r := call("POST", base+"/planning/qa-ideas", `{"title":"跨课题测试"}`, student, "proj-b"); r.Code != 403 {
		t.Fatalf("mismatched X-Project-ID must return 403: %d %s", r.Code, r.Body)
	}

	// 1. Convert QA message into Research Planning in non-fixed mode -> candidate_kind == "topic" with verified evidence_links & keywords merged
	convRes := call("POST", base+"/qa/messages/plan-a/convert", jsonText(map[string]any{
		"target":   "planning",
		"keywords": "分差门控，密集表格低延迟",
	}), student, project)
	if convRes.Code != 200 {
		t.Fatalf("convert qa message to planning failed: %d %s", convRes.Code, convRes.Body)
	}
	_, imported := decodeEnvelope[service.QAPlanningIdeaResult](t, convRes)
	if imported.Target != "planning" || imported.CreatedID != "c-qa-plan-a" || imported.CandidateKind != "topic" {
		t.Fatalf("unexpected QA planning import result: %+v", imported)
	}
	if len(imported.Candidate.VerifiedRefs) != 1 || imported.Candidate.VerifiedRefs[0] != "论文A p.7" ||
		len(imported.Candidate.EvidenceLinks) != 1 || imported.Candidate.EvidenceLinks[0].PaperID != "pA" {
		t.Fatalf("expected only verified in-project paper evidence on candidate, got refs=%v links=%+v",
			imported.Candidate.VerifiedRefs, imported.Candidate.EvidenceLinks)
	}
	if imported.Candidate.CompositeScore == nil || strings.TrimSpace(imported.Candidate.FeasibilityRationale) == "" {
		t.Fatalf("expected dynamic 3D composite score and feasibility rationale, got %+v", imported.Candidate)
	}

	// Repeat conversion with auto_select=true updates the same c-qa-plan-a idempotently without duplicating
	repeatRes := call("POST", base+"/qa/messages/plan-a/convert", jsonText(map[string]any{
		"target":      "planning",
		"title":       "基于查询难度分差门控的单卡低延迟表格重排研究",
		"auto_select": true,
	}), student, project)
	if repeatRes.Code != 200 {
		t.Fatalf("repeat convert failed: %d %s", repeatRes.Code, repeatRes.Body)
	}
	_, repeated := decodeEnvelope[service.QAPlanningIdeaResult](t, repeatRes)
	if repeated.CreatedID != imported.CreatedID || !repeated.IsSelected ||
		repeated.Title != "基于查询难度分差门控的单卡低延迟表格重排研究" {
		t.Fatalf("expected idempotent update + auto_select on repeat convert: %+v", repeated)
	}

	_, cfgDTO := decodeEnvelope[service.PlanningConfigDTO](t, call("GET", base+"/planning/config", "", student, project))
	if !strings.Contains(cfgDTO.Keywords, "分差门控") {
		t.Fatalf("expected supplementary keywords from QA to merge into planning config, got %q", cfgDTO.Keywords)
	}

	// 2. Switch to mentor_mode == "fixed" -> POST /planning/qa-ideas imports strictly as candidate_kind == "method" without overwriting fixed topic
	fixedTitle := "老师指定题目：多模态金融报表高可靠检索系统"
	if r := call("PUT", base+"/planning/config", jsonText(map[string]any{
		"mentor_mode":         "fixed",
		"mentor_topic_detail": fixedTitle,
	}), student, project); r.Code != 200 {
		t.Fatalf("switch to fixed mode failed: %d %s", r.Code, r.Body)
	}

	directRes := call("POST", base+"/planning/qa-ideas", jsonText(map[string]any{
		"title":        "两阶段粗排剪枝与表格结构重排方法",
		"idea_summary": "先按版面密度粗筛候选页，再对高密度表格页保留完整视觉 Token 重排",
		"auto_select":  true,
	}), student, project)
	if directRes.Code != 200 {
		t.Fatalf("direct planning/qa-ideas failed: %d %s", directRes.Code, directRes.Body)
	}
	_, fixedImport := decodeEnvelope[service.QAPlanningIdeaResult](t, directRes)
	if fixedImport.CandidateKind != "method" || fixedImport.Candidate.LockedTopicTitle != fixedTitle || !fixedImport.IsSelected {
		t.Fatalf("expected fixed mode QA idea to become selected implementation method keeping locked topic, got %+v", fixedImport)
	}

	var proj model.Project
	if err := api.DB.Where("id = ?", project).Take(&proj).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(proj.ResearchQuestion, fixedTitle) || !strings.Contains(proj.ResearchQuestion, "两阶段粗排剪枝与表格结构重排方法") {
		t.Fatalf("expected research_question to preserve fixed topic and bind QA method, got %q", proj.ResearchQuestion)
	}
}
