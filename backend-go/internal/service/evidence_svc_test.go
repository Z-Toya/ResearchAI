package service

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
	"researchai/internal/config"
	"researchai/internal/model"
)

func openSeededServiceDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := model.Open("sqlite", filepath.Join(t.TempDir(), "svc.db"), "")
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
	return db
}

func TestEvidenceService_VerifyPageAndExcerpt(t *testing.T) {
	db := openSeededServiceDB(t)
	svc := NewEvidenceService(db)
	ctx := context.Background()

	// 插入一篇真实解析 PDF（带 index_version=2）用于验证版本号与换行归一化匹配
	pageCount := 3
	realPaper := model.Paper{
		ID:           "p-real-1",
		ProjectID:    "proj-a",
		Code:         "论文R1",
		Title:        "Real PDF Paper",
		ParseStatus:  "ready",
		PageCount:    &pageCount,
		IndexVersion: 2,
		IsSample:     false,
	}
	if err := db.Create(&realPaper).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.PaperPage{
		ID:        "p-real-1-p2",
		ProjectID: "proj-a",
		PaperID:   "p-real-1",
		PageNo:    2,
		Content:   "We evaluate hybrid\n\tretrieval on   500k passages with 62ms latency.",
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 精确与空白归一化匹配均通过
	ok, err := svc.VerifyPage(ctx, "proj-a", Hit{
		PaperID: "p-real-1",
		PageNo:  2,
		Excerpt: "hybrid retrieval on 500k passages",
		Version: 2,
	})
	if err != nil || !ok {
		t.Fatalf("expected verified=true for normalized excerpt, got ok=%v err=%v", ok, err)
	}

	// 2. index_version 不匹配被拒绝
	ok, err = svc.VerifyPage(ctx, "proj-a", Hit{
		PaperID: "p-real-1",
		PageNo:  2,
		Excerpt: "hybrid retrieval",
		Version: 1,
	})
	if err != nil || ok {
		t.Fatalf("expected index_version mismatch rejected, got ok=%v err=%v", ok, err)
	}

	// 3. 越界页码返回 verified=false, sourceRemoved=false
	verified, removed, err := svc.VerifyPaperExcerpt(ctx, "proj-a", "pA", 99, "")
	if err != nil || verified || removed {
		t.Fatalf("expected out-of-range page verified=false removed=false, got verified=%v removed=%v err=%v", verified, removed, err)
	}

	// 4. 摘录不在页文本内返回 verified=false
	verified, removed, err = svc.VerifyPaperExcerpt(ctx, "proj-a", "pA", 4, "完全不存在的编造数字999ms")
	if err != nil || verified || removed {
		t.Fatalf("expected mismatched excerpt verified=false, got verified=%v removed=%v err=%v", verified, removed, err)
	}

	// 5. 跨课题访问 proj-b 的论文 pM1 必须拒绝
	verified, _, err = svc.VerifyPaperExcerpt(ctx, "proj-a", "pM1", 5, "")
	if err != nil || verified {
		t.Fatalf("expected cross-project paper rejected, got verified=%v err=%v", verified, err)
	}

	// 6. 已删除文献返回 sourceRemoved=true
	if err := db.Model(&model.Paper{}).Where("project_id=? AND id=?", "proj-a", "pD").Update("parse_status", "deleted").Error; err != nil {
		t.Fatal(err)
	}
	verified, removed, err = svc.VerifyPaperExcerpt(ctx, "proj-a", "pD", 1, "")
	if err != nil || verified || !removed {
		t.Fatalf("expected deleted paper verified=false removed=true, got verified=%v removed=%v err=%v", verified, removed, err)
	}
}

func TestEvidenceService_VerifyExperimentNoteAndAnchors(t *testing.T) {
	db := openSeededServiceDB(t)
	svc := NewEvidenceService(db)
	ctx := context.Background()

	// 实验按 ID 和按 expCode+versionTag 核验
	ok, err := svc.VerifyExperiment(ctx, "proj-a", "exp-e02-v21", "v2.1")
	if err != nil || !ok {
		t.Fatalf("expected exp-e02-v21 verified, got ok=%v err=%v", ok, err)
	}
	ok, err = svc.VerifyExperiment(ctx, "proj-a", "E02", "v2.1")
	if err != nil || !ok {
		t.Fatalf("expected E02 v2.1 verified, got ok=%v err=%v", ok, err)
	}
	// 跨课题实验拒绝
	ok, err = svc.VerifyExperiment(ctx, "proj-a", "exp-m01-v04", "v0.4")
	if err != nil || ok {
		t.Fatalf("expected cross-project experiment rejected, got ok=%v err=%v", ok, err)
	}

	// 指标组核验
	ok, err = svc.VerifyExperimentMetric(ctx, "proj-a", "exp-e02-v21", "轻量查询重写＋缩至15条（本课题）")
	if err != nil || !ok {
		t.Fatalf("expected metric verified, got ok=%v err=%v", ok, err)
	}

	// 笔记核验与跨课题隔离
	ok, err = svc.VerifyNote(ctx, "proj-a", "n-exp-1")
	if err != nil || !ok {
		t.Fatalf("expected note verified, got ok=%v err=%v", ok, err)
	}
	ok, err = svc.VerifyNote(ctx, "proj-a", "nm1")
	if err != nil || ok {
		t.Fatalf("expected cross-project note rejected, got ok=%v err=%v", ok, err)
	}

	// 将 pC 标记为已删，测试混合锚点核验（含转义锚点、重复去重、越界页码、跨课题、已删文献）
	if err := db.Model(&model.Paper{}).Where("project_id=? AND id=?", "proj-a", "pC").Update("parse_status", "deleted").Error; err != nil {
		t.Fatal(err)
	}
	text := `忽略转义 \[[paper:pA:4|转义不应解析]]；有效文献 [[paper:pA:4|论文A p.4]] 与重复 [[paper:pA:4|重复]]，` +
		`越界 [[paper:pA:99|论文A p.99]]，已删 [[paper:pC:1|论文C p.1]]，跨课题 [[paper:pM1:5|论文M1 p.5]]，` +
		`有效实验 [[exp:exp-e02-v21:v2.1|实验 E02 v2.1]]，跨课题实验 [[exp:exp-m01-v04:v0.4|实验 M01]]，` +
		`有效笔记 [[note:n-exp-1|实验笔记]]。`

	refs, err := svc.VerifyAnchors(ctx, "proj-a", text)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 7 {
		t.Fatalf("expected 7 deduplicated anchors, got %d: %+v", len(refs), refs)
	}
	// pA:4 -> verified=true
	if !refs[0].Verified || refs[0].SourceRemoved || refs[0].PageNo != 4 || refs[0].Excerpt == "" {
		t.Fatalf("unexpected ref[0] pA:4: %+v", refs[0])
	}
	// pA:99 -> verified=false, sourceRemoved=false
	if refs[1].Verified || refs[1].SourceRemoved || refs[1].PageNo != 99 {
		t.Fatalf("unexpected ref[1] pA:99: %+v", refs[1])
	}
	// pC:1 -> verified=false, sourceRemoved=true
	if refs[2].Verified || !refs[2].SourceRemoved || refs[2].Excerpt != "来源已移除" {
		t.Fatalf("unexpected ref[2] pC:1: %+v", refs[2])
	}
	// pM1:5 -> verified=false
	if refs[3].Verified {
		t.Fatalf("expected cross-project ref[3] verified=false: %+v", refs[3])
	}
	// exp-e02-v21 -> verified=true
	if refs[4].Kind != "experiment" || !refs[4].Verified || refs[4].VersionTag != "v2.1" {
		t.Fatalf("unexpected ref[4] exp-e02-v21: %+v", refs[4])
	}
	// exp-m01-v04 -> verified=false
	if refs[5].Kind != "experiment" || refs[5].Verified {
		t.Fatalf("expected cross-project exp ref[5] verified=false: %+v", refs[5])
	}
	// n-exp-1 -> verified=true
	if refs[6].Kind != "note" || !refs[6].Verified || refs[6].Excerpt == "" {
		t.Fatalf("unexpected ref[6] n-exp-1: %+v", refs[6])
	}
}

type raceHookEvidence struct {
	EvidenceService
	onVerifyAnchors func()
}

func (h *raceHookEvidence) VerifyAnchors(ctx context.Context, projectID string, texts ...string) ([]CitationRef, error) {
	if h.onVerifyAnchors != nil {
		fn := h.onVerifyAnchors
		h.onVerifyAnchors = nil
		fn()
	}
	return h.EvidenceService.VerifyAnchors(ctx, projectID, texts...)
}

type staticLiveModel struct {
	reply string
}

func (m staticLiveModel) Stream(_ context.Context, _, _, _ string, write func(string) error) (*Usage, error) {
	return &Usage{In: 20, Out: 40}, write(m.reply)
}

func TestEvidenceAndReading_StrictExcerptAndMissingEvidenceSeparation(t *testing.T) {
	db := openSeededServiceDB(t)
	ev := NewEvidenceService(db)
	ctx := context.Background()

	// 1. 存在的页码但摘录为空/空白时，VerifyPaperExcerpt 与 VerifyPage 均必须返回 verified=false
	verified, removed, err := ev.VerifyPaperExcerpt(ctx, "proj-a", "pA", 4, "   ")
	if err != nil || verified || removed {
		t.Fatalf("expected empty excerpt on valid page to return verified=false removed=false, got verified=%v removed=%v err=%v", verified, removed, err)
	}
	pageOk, err := ev.VerifyPage(ctx, "proj-a", Hit{PaperID: "pA", PageNo: 4, Excerpt: ""})
	if err != nil || pageOk {
		t.Fatalf("expected VerifyPage with empty excerpt to return false, got ok=%v err=%v", pageOk, err)
	}

	// 2. Live 要点提取：区分 (a) 摘录匹配 (b) 页码有效但空摘录 (c) 缺页码证据不足 (d) 显式原文未提及
	cfg := config.Config{}
	cfg.Router.Mode = "live"
	llmJSON := `{"items":[` +
		`{"key":"matched","label":"研究问题","value":"大规模语料评测","page_no":4,"excerpt":"880 万文档","is_not_mentioned":false},` +
		`{"key":"empty_excerpt","label":"空摘录项","value":"模型未给摘录","page_no":4,"excerpt":"","is_not_mentioned":false},` +
		`{"key":"missing_page","label":"学习率设置","value":"采用余弦退火学习率 2e-5","page_no":null,"excerpt":"","is_not_mentioned":false},` +
		`{"key":"not_mentioned","label":"温度参数","value":"原文未提及","page_no":null,"excerpt":"","is_not_mentioned":true}` +
		`]}`
	readSvc := NewReadingService(db, cfg, staticLiveModel{reply: llmJSON}, ev, nil, nil)
	resp, err := readSvc.GetPaperKeypoints(ctx, "proj-a", "pA", "trace-pr5")
	if err != nil || len(resp.Items) != 4 {
		t.Fatalf("unexpected keypoints resp: %+v err=%v", resp, err)
	}

	// (a) 页码有效且摘录匹配 -> verified=true, is_not_mentioned=false
	if !resp.Items[0].Verified || resp.Items[0].IsNotMentioned || resp.Items[0].PageNo == nil || *resp.Items[0].PageNo != 4 {
		t.Fatalf("expected item[0] verified=true: %+v", resp.Items[0])
	}
	// (b) 页码有效但摘录为空 -> verified=false, is_not_mentioned=false
	if resp.Items[1].Verified || resp.Items[1].IsNotMentioned || resp.Items[1].PageNo == nil || *resp.Items[1].PageNo != 4 {
		t.Fatalf("expected item[1] empty excerpt verified=false: %+v", resp.Items[1])
	}
	// (c) 有结论但未定位到页码 -> verified=false, is_not_mentioned=false（绝不标成原文未提及）
	if resp.Items[2].Verified || resp.Items[2].IsNotMentioned || resp.Items[2].PageNo != nil {
		t.Fatalf("expected item[2] missing page to keep is_not_mentioned=false and verified=false: %+v", resp.Items[2])
	}
	// (d) 显式原文未提及 -> is_not_mentioned=true, verified=true, page_no=nil
	if !resp.Items[3].IsNotMentioned || !resp.Items[3].Verified || resp.Items[3].PageNo != nil {
		t.Fatalf("expected item[3] explicit not mentioned: %+v", resp.Items[3])
	}
}

func TestReportService_ConcurrentSaveAndSubmit_Conflict409(t *testing.T) {
	db := openSeededServiceDB(t)
	ev := &raceHookEvidence{EvidenceService: NewEvidenceService(db)}
	repSvc := NewReportService(db, config.Config{}, nil, ev, nil, nil)
	ctx := context.Background()

	// 场景 A：提交先落库 -> 并发晚到的保存必须返回 409/40901，不得伪造保存成功
	rep1, err := repSvc.CreateReport(ctx, "proj-a", CreateReportInput{
		Title:        "并发测试报告 1",
		BackgroundMd: "初始背景 [[paper:pA:2|论文A p.2]]",
	})
	if err != nil {
		t.Fatal(err)
	}
	ev.onVerifyAnchors = func() {
		if _, subErr := repSvc.SubmitReport(ctx, "proj-a", rep1.ID); subErr != nil {
			t.Errorf("concurrent submit failed: %v", subErr)
		}
	}
	lateBg := "晚到的未入库修改 [[paper:pB:6|论文B p.6]]"
	_, updErr := repSvc.UpdateReport(ctx, "proj-a", rep1.ID, UpdateReportInput{
		BackgroundMd: &lateBg,
	})
	appErr, ok := AsAppError(updErr)
	if !ok || appErr.Status != 409 || appErr.Code != 40901 {
		t.Fatalf("expected 409/40901 when save loses race to submit, got err=%v", updErr)
	}

	// 场景 B：保存先落库 -> 拿着旧快照计算的并发提交必须返回 409/40901，绝不把新版正文和旧绑定混冻
	rep2, err := repSvc.CreateReport(ctx, "proj-a", CreateReportInput{
		Title:        "并发测试报告 2",
		BackgroundMd: "旧版正文仅含 pA [[paper:pA:2|论文A p.2]]",
	})
	if err != nil {
		t.Fatal(err)
	}
	ev.onVerifyAnchors = func() {
		newerBg := "新版正文新增了 pB [[paper:pA:2|论文A p.2]] [[paper:pB:6|论文B p.6]]"
		if _, saveErr := repSvc.UpdateReport(ctx, "proj-a", rep2.ID, UpdateReportInput{
			BackgroundMd: &newerBg,
		}); saveErr != nil {
			t.Errorf("concurrent save failed: %v", saveErr)
		}
	}
	_, subErr := repSvc.SubmitReport(ctx, "proj-a", rep2.ID)
	appErr2, ok2 := AsAppError(subErr)
	if !ok2 || appErr2.Status != 409 || appErr2.Code != 40901 {
		t.Fatalf("expected 409/40901 when submit loses race to save, got err=%v", subErr)
	}
	var dbRow2 model.StageReport
	if err := db.Where("id = ?", rep2.ID).Take(&dbRow2).Error; err != nil {
		t.Fatal(err)
	}
	if dbRow2.ReviewStatus != "draft" || !strings.Contains(dbRow2.BoundPaperIDsJSON, "pB") {
		t.Fatalf("expected rep2 to remain uncorrupted draft with pB binding, got status=%s bound=%s", dbRow2.ReviewStatus, dbRow2.BoundPaperIDsJSON)
	}

	// 场景 C：跨标签页携带陈旧 expected_background_md 提交时返回 409/40901
	staleBg := "旧标签页看到的过时背景"
	_, staleSubErr := repSvc.SubmitReport(ctx, "proj-a", rep2.ID, SubmitReportInput{
		ExpectedBackgroundMd: &staleBg,
	})
	appErr3, ok3 := AsAppError(staleSubErr)
	if !ok3 || appErr3.Status != 409 || appErr3.Code != 40901 {
		t.Fatalf("expected 409/40901 for stale expected_background_md, got err=%v", staleSubErr)
	}
}

func expectedFromDTO(dto StageReportDTO) SubmitReportInput {
	title := dto.Title
	bg := dto.BackgroundMd
	res := dto.ResultsMd
	plan := dto.NextPlanMd
	papers := append([]string(nil), dto.BoundPaperIDs...)
	exps := append([]string(nil), dto.BoundExpVersions...)
	stage := dto.StageID
	return SubmitReportInput{
		ExpectedStageID:          &stage,
		ExpectedTitle:            &title,
		ExpectedBackgroundMd:     &bg,
		ExpectedResultsMd:        &res,
		ExpectedNextPlanMd:       &plan,
		ExpectedBoundPaperIDs:    &papers,
		ExpectedBoundExpVersions: &exps,
	}
}

func TestReportService_SequentialStaleWindow_DoesNotOverwriteNewDraft(t *testing.T) {
	db := openSeededServiceDB(t)
	ev := NewEvidenceService(db)
	repSvc := NewReportService(db, config.Config{}, nil, ev, nil, nil)
	ctx := context.Background()

	// 两个窗口同时从服务端草稿 A 开始编辑
	draftA, err := repSvc.CreateReport(ctx, "proj-a", CreateReportInput{
		Title:            "阶段报告 A",
		BackgroundMd:     "初始草稿 A [[paper:pA:2|论文A p.2]]",
		ResultsMd:        "初始结果 A",
		NextPlanMd:       "初始计划 A",
		BoundPaperIDs:    []string{"pA"},
		BoundExpVersions: []string{"E01 v1.0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	win1Base := expectedFromDTO(draftA)
	win2Base := expectedFromDTO(draftA)

	// 1. 窗口 1 先完成保存草稿 B（请求已落库返回）
	bgB := "窗口 1 保存的新草稿 B [[paper:pA:4|论文A p.4]]"
	draftB, err := repSvc.UpdateReport(ctx, "proj-a", draftA.ID, UpdateReportInput{
		BackgroundMd:             &bgB,
		ExpectedTitle:            win1Base.ExpectedTitle,
		ExpectedBackgroundMd:     win1Base.ExpectedBackgroundMd,
		ExpectedResultsMd:        win1Base.ExpectedResultsMd,
		ExpectedNextPlanMd:       win1Base.ExpectedNextPlanMd,
		ExpectedBoundPaperIDs:    win1Base.ExpectedBoundPaperIDs,
		ExpectedBoundExpVersions: win1Base.ExpectedBoundExpVersions,
	})
	if err != nil {
		t.Fatalf("window 1 save B failed: %v", err)
	}

	// 2. 窗口 2 随后（先后到达，非同时交错）尝试保存基于 A 编辑的 C -> 必须返回 409/40901 且不覆盖 B
	bgC := "窗口 2 基于过期 A 编辑的草稿 C"
	_, staleSaveErr := repSvc.UpdateReport(ctx, "proj-a", draftA.ID, UpdateReportInput{
		BackgroundMd:             &bgC,
		ExpectedTitle:            win2Base.ExpectedTitle,
		ExpectedBackgroundMd:     win2Base.ExpectedBackgroundMd,
		ExpectedResultsMd:        win2Base.ExpectedResultsMd,
		ExpectedNextPlanMd:       win2Base.ExpectedNextPlanMd,
		ExpectedBoundPaperIDs:    win2Base.ExpectedBoundPaperIDs,
		ExpectedBoundExpVersions: win2Base.ExpectedBoundExpVersions,
	})
	if appErr, ok := AsAppError(staleSaveErr); !ok || appErr.Status != 409 || appErr.Code != 40901 {
		t.Fatalf("expected 409/40901 on sequential stale save from window 2, got %v", staleSaveErr)
	}

	// 窗口 2 尝试直接按旧基准 A 提交 -> 同样返回 409/40901
	_, staleSubmitErr := repSvc.SubmitReport(ctx, "proj-a", draftA.ID, win2Base)
	if appErr, ok := AsAppError(staleSubmitErr); !ok || appErr.Status != 409 || appErr.Code != 40901 {
		t.Fatalf("expected 409/40901 on sequential stale submit from window 2, got %v", staleSubmitErr)
	}

	// 验证数据库中 B 完好无损，既未被 C 覆盖也未被冻结
	var rowAfterTextConflict model.StageReport
	if err := db.Where("id = ?", draftA.ID).Take(&rowAfterTextConflict).Error; err != nil {
		t.Fatal(err)
	}
	if rowAfterTextConflict.ReviewStatus != "draft" || rowAfterTextConflict.BackgroundMd != bgB {
		t.Fatalf("expected draft B preserved intact, got status=%s bg=%q", rowAfterTextConflict.ReviewStatus, rowAfterTextConflict.BackgroundMd)
	}

	// 3. 显式绑定变更场景：两个窗口均同步到 B，窗口 1 仅新增显式绑定（pB 与 E02 v2.1），正文不变
	win1BaseB := expectedFromDTO(draftB)
	win2BaseB := expectedFromDTO(draftB)
	newPapers := []string{"pA", "pB"}
	newExps := []string{"E01 v1.0", "E02 v2.1"}
	draftB2, err := repSvc.UpdateReport(ctx, "proj-a", draftA.ID, UpdateReportInput{
		BoundPaperIDs:            &newPapers,
		BoundExpVersions:         &newExps,
		ExpectedTitle:            win1BaseB.ExpectedTitle,
		ExpectedBackgroundMd:     win1BaseB.ExpectedBackgroundMd,
		ExpectedResultsMd:        win1BaseB.ExpectedResultsMd,
		ExpectedNextPlanMd:       win1BaseB.ExpectedNextPlanMd,
		ExpectedBoundPaperIDs:    win1BaseB.ExpectedBoundPaperIDs,
		ExpectedBoundExpVersions: win1BaseB.ExpectedBoundExpVersions,
	})
	if err != nil {
		t.Fatalf("window 1 explicit binding update failed: %v", err)
	}

	// 窗口 2 仍持旧绑定基准 win2BaseB 保存或提交 -> 必须返回 409/40901 且保留窗口 1 的新显式绑定
	_, bindSaveErr := repSvc.UpdateReport(ctx, "proj-a", draftA.ID, UpdateReportInput{
		BackgroundMd:             &bgC,
		ExpectedTitle:            win2BaseB.ExpectedTitle,
		ExpectedBackgroundMd:     win2BaseB.ExpectedBackgroundMd,
		ExpectedResultsMd:        win2BaseB.ExpectedResultsMd,
		ExpectedNextPlanMd:       win2BaseB.ExpectedNextPlanMd,
		ExpectedBoundPaperIDs:    win2BaseB.ExpectedBoundPaperIDs,
		ExpectedBoundExpVersions: win2BaseB.ExpectedBoundExpVersions,
	})
	if appErr, ok := AsAppError(bindSaveErr); !ok || appErr.Status != 409 || appErr.Code != 40901 {
		t.Fatalf("expected 409/40901 when explicit bindings changed in other window (save), got %v", bindSaveErr)
	}
	_, bindSubmitErr := repSvc.SubmitReport(ctx, "proj-a", draftA.ID, win2BaseB)
	if appErr, ok := AsAppError(bindSubmitErr); !ok || appErr.Status != 409 || appErr.Code != 40901 {
		t.Fatalf("expected 409/40901 when explicit bindings changed in other window (submit), got %v", bindSubmitErr)
	}

	var rowAfterBindConflict model.StageReport
	if err := db.Where("id = ?", draftA.ID).Take(&rowAfterBindConflict).Error; err != nil {
		t.Fatal(err)
	}
	if rowAfterBindConflict.ReviewStatus != "draft" ||
		rowAfterBindConflict.BackgroundMd != draftB2.BackgroundMd ||
		!strings.Contains(rowAfterBindConflict.BoundPaperIDsJSON, "pB") ||
		!strings.Contains(rowAfterBindConflict.BoundExpVersionsJSON, "E02 v2.1") {
		t.Fatalf("expected explicit bindings from B2 preserved intact, got %+v", rowAfterBindConflict)
	}
}

func TestNoteService_ConcurrentCreateFromQA_SingleRecordSameID(t *testing.T) {
	db := openSeededServiceDB(t)
	ev := NewEvidenceService(db)
	noteSvc := NewNoteService(db, ev)
	ctx := context.Background()

	if err := db.Create(&model.QASession{
		ID:        "qa-sess-race",
		ProjectID: "proj-a",
		Title:     "并发转存回归会话",
		UpdatedAt: model.Now(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.QAMessage{
		ID:              "qa-msg-race",
		ProjectID:       "proj-a",
		SessionID:       "qa-sess-race",
		ClientRequestID: "req-race-1",
		InputHash:       "hash-race-1",
		StartedAt:       model.Now(),
		Role:            "assistant",
		Status:          "completed",
		Content:         "两阶段重排在低资源场景下显著降低尾部延迟。",
		CitationsJSON:   `[{"kind":"paper","target_id":"pA","label":"论文A p.4","page_no":4,"verified":true}]`,
		ModelTier:       "reasoning",
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 同步屏障：确保两个并发调用均已完成前置空查询后再同时执行冲突安全插入
	ready := make(chan struct{}, 2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	noteSvc.beforeCreateFromQAInsert = func() {
		ready <- struct{}{}
		<-release
	}

	type result struct {
		id  string
		err error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			id, err := noteSvc.CreateFromQA(ctx, "proj-a", "qa-msg-race")
			results <- result{id: id, err: err}
		}()
	}

	for range 2 {
		select {
		case <-ready:
		case <-time.After(5 * time.Second):
			releaseOnce.Do(func() { close(release) })
			t.Fatal("timed out waiting for both concurrent CreateFromQA calls to pass pre-check")
		}
	}
	releaseOnce.Do(func() { close(release) })

	r1 := <-results
	r2 := <-results
	if r1.err != nil || r2.err != nil {
		t.Fatalf("expected both concurrent CreateFromQA calls to succeed, got err1=%v err2=%v", r1.err, r2.err)
	}
	wantID := deterministicQANoteID("proj-a", "qa-msg-race")
	if r1.id != wantID || r2.id != wantID || r1.id != r2.id {
		t.Fatalf("expected both calls to return deterministic ID %q, got %q and %q", wantID, r1.id, r2.id)
	}

	var count int64
	if err := db.Model(&model.Note{}).
		Where("project_id = ? AND (id = ? OR task_ref = ?)", "proj-a", wantID, "QA:qa-msg-race").
		Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 converted note row in DB, got %d", count)
	}
}
