package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func loadCatalogForTest(t *testing.T) []RecommendationFixture {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "fixtures", "recommendations", "catalog.json"))
	if err != nil {
		t.Fatalf("read catalog.json: %v", err)
	}
	var items []RecommendationFixture
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatalf("unmarshal catalog.json: %v", err)
	}
	if len(items) < 10 {
		t.Fatalf("expected rich curated catalog, got %d items", len(items))
	}
	return items
}

func TestRankRecommendations_DomainRelevanceAndMMR(t *testing.T) {
	catalog := loadCatalogForTest(t)
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)

	t.Run("nlp_rag_project_with_alert_gets_diverse_rag_and_skill", func(t *testing.T) {
		profile := ProjectProfile{
			ProjectID:        "proj-nlp",
			Name:             "低资源场景下的检索增强问答研究",
			Field:            "自然语言处理 · 信息检索",
			ResearchQuestion: "单卡算力条件下，查询重写与轻量重排序组合能否兼顾召回率与响应速度？",
			GPUSpec:          "RTX 4090 (24GB)",
			PaperLimitations: []string{"重型重排模型单次耗时达 385ms，普通显卡难运行；复杂多步问答准确率下降"},
			ActiveTaskCodes:  []string{"E03"},
			ActiveTaskTexts:  []string{"E03 单变量对照实验与统计显著性检验"},
			ExperimentAlerts: []string{"当前预研组合同时改动了查询重写与缩减候选两个变量，需补做单变量对照"},
		}
		ranked := RankRecommendations(profile, catalog, 3, now)
		if len(ranked) != 3 {
			t.Fatalf("want 3 recs, got %d", len(ranked))
		}
		types := map[string]int{}
		for _, r := range ranked {
			types[r.Fixture.RecType]++
			// Must NEVER drift into medical imaging or communications.
			if strings.HasPrefix(r.Fixture.Key, "cv-med-") || strings.HasPrefix(r.Fixture.Key, "comm-") {
				t.Fatalf("cross-domain leak in NLP project: %s (%s)", r.Fixture.Key, r.Fixture.Title)
			}
			if r.ExplainReason == "" {
				t.Fatalf("expected explainable reason on %s", r.Fixture.Key)
			}
		}
		if len(types) < 2 {
			t.Fatalf("expected MMR to diversify rec_types, got %+v", types)
		}
		// With explicit single-variable ablation & significance alert, at least one skill item should enter Top-3.
		if types["skill"] == 0 {
			t.Fatalf("expected experiment alert/task boost to surface a skill recommendation, got: %+v", ranked)
		}
	})

	t.Run("medical_cv_project_ranks_med_imaging_top", func(t *testing.T) {
		profile := ProjectProfile{
			ProjectID:        "proj-med",
			Name:             "跨模态医学影像小样本分割研究",
			Field:            "计算机视觉 · 医学图像",
			ResearchQuestion: "少量标注条件下，解剖先验提示能否改善跨模态器官边缘分割断裂？",
			GPUSpec:          "RTX 3090 × 2",
			PaperLimitations: []string{"小器官边缘 Dice 偏低，跨模态 CT/MRI 显存峰值较高"},
			ActiveTaskCodes:  []string{"M01"},
			ActiveTaskTexts:  []string{"M01 小样本器官分割基线整理"},
		}
		ranked := RankRecommendations(profile, catalog, 3, now)
		if len(ranked) != 3 {
			t.Fatalf("want 3 recs, got %d", len(ranked))
		}
		medHits := 0
		for _, r := range ranked {
			if strings.HasPrefix(r.Fixture.Key, "cv-med-") {
				medHits++
			}
			if strings.HasPrefix(r.Fixture.Key, "nlp-rag-") {
				t.Fatalf("unexpected NLP recommendation for medical CV project: %s", r.Fixture.Key)
			}
		}
		if medHits < 2 {
			t.Fatalf("expected at least 2 medical imaging recs in Top-3, got %d (%+v)", medHits, ranked)
		}
	})
}

func TestRankRecommendations_TimeDecay(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	fixtures := []RecommendationFixture{
		{
			Key:           "old-frontier",
			Domains:       []string{"自然语言处理", "检索"},
			Tags:          []string{"重排序", "单卡"},
			RecType:       "frontier",
			Title:         "Older Reranking Paper",
			SourceVenue:   "ACL",
			PubDate:       "2020-01",
			Summary:       "面向单卡检索重排序的低延迟推理优化。",
			SolvesGaps:    "重排序 单卡 低延迟",
			DefaultReason: "旧版方法",
		},
		{
			Key:           "new-frontier",
			Domains:       []string{"自然语言处理", "检索"},
			Tags:          []string{"重排序", "单卡"},
			RecType:       "frontier",
			Title:         "Newer Reranking Paper",
			SourceVenue:   "ACL",
			PubDate:       "2026-06",
			Summary:       "面向单卡检索重排序的低延迟推理优化。",
			SolvesGaps:    "重排序 单卡 低延迟",
			DefaultReason: "新版方法",
		},
	}
	profile := ProjectProfile{
		Name:             "单卡检索重排序低延迟研究",
		Field:            "自然语言处理",
		ResearchQuestion: "如何降低重排序单卡延迟",
	}
	ranked := RankRecommendations(profile, fixtures, 2, now)
	if len(ranked) != 2 || ranked[0].Fixture.Key != "new-frontier" {
		t.Fatalf("expected newer frontier paper ranked first, got %+v", ranked)
	}
	if ranked[0].FreshScore <= ranked[1].FreshScore {
		t.Fatalf("expected higher freshness for 2026-06 vs 2020-01: %f <= %f", ranked[0].FreshScore, ranked[1].FreshScore)
	}
	// Verify skill decays much slower than frontier for the same publication date.
	if freshnessScore("2021-01", "skill", now) <= freshnessScore("2021-01", "frontier", now) {
		t.Fatalf("expected skill time decay to be slower than frontier")
	}
}

func TestRankRecommendations_DeduplicatesAlreadyReadPapers(t *testing.T) {
	catalog := loadCatalogForTest(t)
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	profile := ProjectProfile{
		Name:             "跨模态医学影像小样本分割研究",
		Field:            "计算机视觉 · 医学图像",
		ResearchQuestion: "跨模态器官分割与提示框鲁棒性",
		PaperTitles:      []string{"BiomedParse: a biomedical foundation model for image parsing of everything everywhere all at once"},
	}
	ranked := RankRecommendations(profile, catalog, 3, now)
	for _, r := range ranked {
		if r.Fixture.Key == "cv-med-biomedparse" {
			t.Fatalf("already-read paper BiomedParse should be excluded from Top-3, got %+v", ranked)
		}
	}
}

func TestRankRecommendations_MMRAntiClustering(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	fixtures := []RecommendationFixture{
		{
			Key: "dup-1", Domains: []string{"检索"}, Tags: []string{"重排序", "蒸馏", "单卡"}, RecType: "frontier",
			Title: "Fast Listwise Reranking Alpha", PubDate: "2026-05",
			Summary: "面向单卡低延迟的列表蒸馏重排序方法。", SolvesGaps: "重排序 耗时",
		},
		{
			Key: "dup-2", Domains: []string{"检索"}, Tags: []string{"重排序", "蒸馏", "单卡"}, RecType: "frontier",
			Title: "Fast Listwise Reranking Beta", PubDate: "2026-04",
			Summary: "面向单卡低延迟的列表蒸馏重排序方法。", SolvesGaps: "重排序 耗时",
		},
		{
			Key: "diverse-similar", Domains: []string{"检索"}, Tags: []string{"动态候选", "查询重写"}, RecType: "similar",
			Title: "Adaptive Query Rewriting for Retrieval", PubDate: "2026-04",
			Summary: "按问题复杂度做查询重写并动态调整候选数量。", SolvesGaps: "复杂题 召回",
		},
	}
	profile := ProjectProfile{
		Name:             "低资源检索重排序与查询重写",
		Field:            "信息检索",
		ResearchQuestion: "结合列表蒸馏重排序与查询重写降低单卡耗时",
	}
	ranked := RankRecommendations(profile, fixtures, 2, now)
	if len(ranked) != 2 {
		t.Fatalf("want 2 recs, got %d", len(ranked))
	}
	// Top-1 picks dup-1; Top-2 MUST prefer diverse-similar over near-identical dup-2 via MMR penalty.
	if ranked[0].Fixture.Key != "dup-1" || ranked[1].Fixture.Key != "diverse-similar" {
		t.Fatalf("expected MMR to pick [dup-1, diverse-similar], got [%s, %s] (scores: %+v)", ranked[0].Fixture.Key, ranked[1].Fixture.Key, ranked)
	}
}

func TestRankRecommendations_Sub10msCPU(t *testing.T) {
	catalog := loadCatalogForTest(t)
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	profile := ProjectProfile{
		Name:             "低资源场景下的检索增强问答研究",
		Field:            "自然语言处理 · 信息检索",
		ResearchQuestion: "单卡算力下查询重写与轻量重排序如何兼顾召回率与延迟",
	}
	start := time.Now()
	for i := 0; i < 20; i++ {
		_ = RankRecommendations(profile, catalog, 3, now)
	}
	avg := time.Since(start) / 20
	if avg > 10*time.Millisecond {
		t.Fatalf("expected lightweight <10ms average ranking latency, got %v", avg)
	}
	t.Logf("average pure-Go BM25+TF-IDF+MMR ranking latency on %d items: %v", len(catalog), avg)
}

func TestRankRecommendations_SharingFeedHasFrontierCrossDomainAndTutorials(t *testing.T) {
	catalog := loadCatalogForTest(t)
	for _, entry := range catalog {
		if !strings.HasPrefix(entry.SourceURL, "https://") {
			t.Fatalf("catalog entry %s must carry a verified https source_url, got %q", entry.Key, entry.SourceURL)
		}
		if strings.TrimSpace(entry.Summary) == "" {
			t.Fatalf("catalog entry %s must include an abstract/tutorial summary", entry.Key)
		}
	}

	now := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	profile := ProjectProfile{
		Name:             "面向单卡环境的中文多文档检索增强问答延迟优化",
		Field:            "自然语言处理 · 信息检索 · RAG",
		ResearchQuestion: "如何在单卡显存下通过列表蒸馏降低重排序延迟并避免幻觉？",
		GPUSpec:          "单卡 RTX 4090",
		ActiveTaskCodes:  []string{"E02", "E03"},
		ActiveTaskTexts:  []string{"重排序耗时优化与消融对比绘图、显著性检验"},
	}
	ranked := RankRecommendations(profile, catalog, 6, now)
	if len(ranked) != 6 {
		t.Fatalf("expected 6 sharing-feed items, got %d", len(ranked))
	}

	var frontiers, crossDomain, tutorials int
	for _, r := range ranked {
		if r.Fixture.RecType == "frontier" {
			frontiers++
		}
		if r.IsCrossDomain {
			crossDomain++
		}
		if r.Fixture.RecType == "skill" {
			tutorials++
		}
	}
	if frontiers == 0 || crossDomain == 0 || tutorials == 0 {
		t.Fatalf("expected sharing feed to include frontier(%d), cross-domain(%d), and tutorials(%d): %+v",
			frontiers, crossDomain, tutorials, ranked)
	}
}
