package service

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"researchai/internal/config"
	"researchai/internal/model"
)

type fakeHallucinatingRouter struct{}

type planningRetrievalStub struct {
	versions map[string]int
	hits     []Hit
}

func (s *planningRetrievalStub) Search(_ context.Context, _, _, _ string, versions map[string]int) ([]Hit, error) {
	s.versions = versions
	return s.hits, nil
}

func TestPlanningEvidenceRanksWholeProjectBeforeLimitingContext(t *testing.T) {
	_, planning := setupTestDB(t)
	const project = "proj-a"
	for i := range 10 {
		id := fmt.Sprintf("rank-paper-%02d", i)
		paper := model.Paper{ID: id, ProjectID: project, Code: id, Title: "背景文献", ParseStatus: "ready", IndexVersion: 2}
		if err := planning.DB.Create(&paper).Error; err != nil {
			t.Fatal(err)
		}
		for page := 1; page <= 9; page++ {
			content := "通用研究背景"
			if i == 9 && page == 9 {
				content = "全新任务关键词及其定量指标"
			}
			row := model.PaperPage{ID: fmt.Sprintf("%s-%d", id, page), PaperID: id, ProjectID: project, PageNo: page, Content: content, KeyPointsJSON: "[]"}
			if err := planning.DB.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	stub := &planningRetrievalStub{hits: []Hit{
		{PaperID: "other-project", PageNo: 2, Version: 2},
		{PaperID: "rank-paper-00", PageNo: 9, Version: 1},
		{PaperID: "rank-paper-08", PageNo: 7, Version: 2},
	}}
	planning.Retrieval = stub
	out, err := planning.loadProjectPlanningContext(context.Background(), project, "rank-audit", "全新任务关键词", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(stub.versions) != 10 || stub.versions["other-project"] != 0 || len(out.Papers) != planningPaperLimit {
		t.Fatalf("unexpected evidence scope: candidates=%v selected=%d", stub.versions, len(out.Papers))
	}
	if out.Papers[0].ID != "rank-paper-08" || out.PaperPages["rank-paper-08"][0].PageNo != 7 {
		t.Fatalf("expected the eligible index hit to rank first: %+v", out.Papers[0])
	}
	pages := out.PaperPages["rank-paper-09"]
	if len(pages) == 0 || pages[0].PageNo != 9 || pages[0].Content != "全新任务关键词及其定量指标" {
		t.Fatalf("local ranking lost the relevant late page: %+v", pages)
	}
}

func TestResearchGapRequiresAnExplicitParsedPage(t *testing.T) {
	guard := &literatureGuardSession{
		Report: LiteratureGuardReportDTO{
			PaperSyntheses: []PaperSynthesisItemDTO{{RefID: "论文A", AnchorCitations: []string{"[论文A, p.1]"}}},
			VerifiedPapers: []VerifiedPaperRefDTO{{RefID: "论文A", Title: "现有文献"}},
		},
		AllowedCodes: map[string]VerifiedPaperRefDTO{
			"论文A":    {RefID: "论文A", SourceType: "library"},
			"EXT-01": {RefID: "EXT-01", SourceType: "keyword_search"},
		},
		PaperValidPages: map[string]map[int]bool{"论文A": {1: true}},
	}
	guard.MergeSynthesesAndGaps(context.Background(), nil, []ResearchGapItemDTO{
		{Title: "未提交来源的研究空白", SupportRefsValidated: true},
		{Title: "提交了无法核验的来源", SupportRefs: []string{"[论文A, p.2]", "[论文AA, p.1]", "[EXT-01]", "[EXT-01, p.1]"}},
		{Title: "提交了可核对的原文页", SupportRefs: []string{"[论文A, p.1]", "[论文A, p.1]", "[论文A, p.99]"}},
	})
	gaps := guard.Report.ResearchGaps
	for _, gap := range gaps[:2] {
		if gap.SupportRefsValidated || len(gap.SupportRefs) != 0 {
			t.Fatalf("unsupported gap must remain pending: %+v", gap)
		}
	}
	if gap := gaps[2]; !gap.SupportRefsValidated || len(gap.SupportRefs) != 1 || gap.SupportRefs[0] != "[论文A, p.1]" {
		t.Fatalf("expected only the supplied parsed page: %+v", gap)
	}
	if refs := guard.VerifyRefLabels(nil); len(refs) > 0 {
		t.Fatalf("candidate without references must stay without references: %v", refs)
	}
}

func (fakeHallucinatingRouter) Stream(_ context.Context, _, _, prompt string, delta func(string) error) (*Usage, error) {
	if strings.Contains(prompt, "循序渐进的阶段研究计划") {
		stagesRaw := `[
		  {"id":"sd-1","task_code":"E01","title":"E01 文献基线对齐","week_range":"第1—2周","deliverable":"基线指标表","planning_basis":"对齐文献库基线","quick_validation":"1天50条样本快检跑通","work_milestones":["第1周前半：数据切片核对","第1周后半：快检脚本跑通","第2周：全量基线冻结"],"detailed_work":"在单卡4090复现P01基线","status":"in_progress"},
		  {"id":"sd-2","task_code":"E02","title":"E02 瓶颈定位复现","week_range":"第3—4周","deliverable":"错例归因报告","status":"pending"},
		  {"id":"sd-3","task_code":"E03","title":"E03 分差门控改进与消融","week_range":"第5—7周","deliverable":"单变量消融表","status":"pending"},
		  {"id":"sd-4","task_code":"E04","title":"E04 泛化压测与成果冻结","week_range":"第8—10周","deliverable":"开题与阶段报告","status":"pending"}
		]`
		return &Usage{In: 150, Out: 240}, delta(stagesRaw)
	}
	raw := `{
	  "paper_syntheses": [
	    {
	      "ref_id": "论文A",
	      "core_method": "通过交叉编码器重排 50 条初筛候选提升准确率 [论文A, p.4]",
	      "key_limitation": "8张卡环境下单次耗时 385ms，消费级单卡难以实时响应 [论文A, p.9]；另见越界页码 [论文A, p.99]",
	      "anchor_citations": ["[论文A, p.4]", "[论文A, p.7]", "[论文A, p.99]"]
	    }
	  ],
	  "research_gaps": [
	    {
	      "gap_id": "GAP-01",
	      "gap_type": "算力与资源约束缺口",
	      "title": "重型重排 385ms 高开销与单卡 4090 低延迟实时需求之间的矛盾",
	      "analysis": "根据 [论文A, p.4] 与 [论文B, p.6]，多步推理场景缺乏兼顾低耗时与高召回的方案。",
	      "support_refs": ["[论文A, p.4]", "[论文B, p.6]", "[论文A, p.99]"],
	      "suggested_direction": "基于动态分差门控的轻量化检索重排"
	    }
	  ],
	  "candidates": [
	    {
	      "title": "基于动态门控的低延迟检索重排方法",
	      "source_tag": "AI 推荐 · 工程就业向",
	      "derived_from_gap": "GAP-01（依据 [论文A, p.4] 与 [论文B, p.6]）：填补单卡低延迟重排缺口",
	      "what_to_research": "围绕低资源检索问答中的精度与耗时矛盾展开研究，对比《Quantum Imaginary Reranker 2099》与课题文献库基线 [论文A, p.7]。",
	      "how_to_research": "优先对齐文献库 论文A [论文A, p.4] 基线，结合《Self-RAG: Learning to Retrieve, Generate, and Critique through Self-Reflection》构建门控策略。",
	      "innovation_point": "提出无需额外大算力重训的分差门控轻量化重排机制。",
	      "quick_check_hint": "先取 80 条验证集样本在单卡 4090 上跑通 1 天快检，验证 P95 延迟降低 30% 以上再全量。",
	      "cited_papers": ["论文A", "Self-RAG: Learning to Retrieve, Generate, and Critique through Self-Reflection", "Fake Hallucinated Paper 2099"],
	      "reason": "单卡可复现，有效降低 P95 延迟。",
	      "score_meaning": 4.6,
	      "score_innovation": 4.5
	    }
	  ]
	}`
	return &Usage{In: 120, Out: 180}, delta(raw)
}

func TestLiteraturePriorityReSearchAndHallucinationGuard(t *testing.T) {
	db, err := model.Open("sqlite", t.TempDir()+"/guard.db", "")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	if err := model.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := model.Seed(db, "demo"); err != nil {
		t.Fatalf("seed: %v", err)
	}

	cfg := config.Config{}
	cfg.Router.Mode = "live"
	pm := NewPlanningManager(db, cfg, fakeHallucinatingRouter{})

	ctx := context.Background()
	res, err := pm.GenerateCandidates(ctx, "proj-a", "tr-guard-1", GenerateCandidatesInput{
		Keywords: "检索增强, 自适应门控, 低延迟重排",
		Count:    1,
		Mode:     "job",
	})
	if err != nil {
		t.Fatalf("GenerateCandidates: %v", err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(res.Items))
	}
	guard := res.Meta.LiteratureGuard
	if guard == nil {
		t.Fatalf("expected LiteratureGuard report in meta")
	}
	if guard.LibraryPaperCount == 0 || guard.LibraryPagesReadCount == 0 {
		t.Fatalf("expected priority library papers and parsed paper_pages to be loaded first, got %+v", guard)
	}
	if guard.KeywordRetrievedCount == 0 || guard.ReVerifiedCount < guard.LibraryPaperCount+1 {
		t.Fatalf("expected keyword-retrieved papers verified via re-search, got %+v", guard)
	}
	if len(guard.PaperSyntheses) == 0 || len(guard.ResearchGaps) == 0 {
		t.Fatalf("expected per-paper syntheses and research gaps, got %+v", guard)
	}
	// Fabricated paper 《Quantum Imaginary Reranker 2099》, Fake Hallucinated Paper 2099, AND out-of-range page anchor [论文A, p.99] must all be caught & blocked!
	if guard.HallucinationBlockedCount < 3 || guard.InvalidPageAnchorsBlocked == 0 || guard.EvidenceAnchorsVerified == 0 {
		t.Fatalf("expected fabricated titles & out-of-range pages blocked while keeping valid anchors: blocked=%d invalidPg=%d validAnchors=%d",
			guard.HallucinationBlockedCount, guard.InvalidPageAnchorsBlocked, guard.EvidenceAnchorsVerified)
	}
	cand := res.Items[0]
	if strings.Contains(cand.WhatToResearch, "Quantum Imaginary Reranker 2099") {
		t.Fatalf("hallucinated paper title was not scrubbed from WhatToResearch: %s", cand.WhatToResearch)
	}
	if !strings.Contains(cand.HowToResearch, "Self-RAG") || !strings.Contains(cand.HowToResearch, "[论文A, p.4]") {
		t.Fatalf("verified real paper Self-RAG and valid anchor [论文A, p.4] should be preserved in HowToResearch: %s", cand.HowToResearch)
	}
	if cand.DerivedFromGap == "" || cand.QuickCheckHint == "" {
		t.Fatalf("expected DerivedFromGap and QuickCheckHint to be populated: %+v", cand)
	}
	for _, ref := range cand.VerifiedRefs {
		if strings.Contains(ref, "Fake Hallucinated") {
			t.Fatalf("hallucinated paper leaked into VerifiedRefs: %v", cand.VerifiedRefs)
		}
	}

	// Select candidate & verify stage drafts + confirmed schedule persist quick_validation, work_milestones, detailed_work
	if _, err := pm.SelectCandidate(ctx, "proj-a", cand.ID, SelectCandidateInput{}); err != nil {
		t.Fatalf("SelectCandidate: %v", err)
	}
	drafts, err := pm.GenerateStageDrafts(ctx, "proj-a", "tr-stages-1", GenerateStagesInput{
		ForceRegenerate: true,
		ResetLocked:     true,
		StageCount:      4,
		TotalWeeks:      10,
	})
	if err != nil {
		t.Fatalf("GenerateStageDrafts: %v", err)
	}
	if len(drafts) != 4 {
		t.Fatalf("expected 4 stage drafts, got %d", len(drafts))
	}
	for i, d := range drafts {
		if strings.TrimSpace(d.PlanningBasis) == "" || strings.TrimSpace(d.QuickValidation) == "" || len(d.WorkMilestones) < 2 || strings.TrimSpace(d.DetailedWork) == "" {
			t.Fatalf("stage %d missing detailed schedule fields: %+v", i, d)
		}
	}

	confirmed, err := pm.ConfirmStages(ctx, "proj-a", ConfirmStagesInput{
		BaseVersion:   drafts[0].BaseVersion,
		ResetLocked:   true,
		ReplaceStages: true,
		Stages:        drafts,
	})
	if err != nil {
		t.Fatalf("ConfirmStages: %v", err)
	}
	if confirmed.Count != 4 {
		t.Fatalf("expected 4 confirmed stages, got %d", confirmed.Count)
	}

	sm := NewScheduleManager(db)
	sched, err := sm.GetSchedule(ctx, "proj-a")
	if err != nil {
		t.Fatalf("GetSchedule: %v", err)
	}
	if len(sched.Stages) != 4 {
		t.Fatalf("expected 4 schedule stages, got %d", len(sched.Stages))
	}
	if sched.Stages[0].QuickValidation == "" || len(sched.Stages[0].WorkMilestones) == 0 || sched.Stages[0].DetailedWork == "" {
		t.Fatalf("expected persisted quick_validation & work_milestones on schedule stage: %+v", sched.Stages[0])
	}
}
