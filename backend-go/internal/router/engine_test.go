package router

import (
	"context"
	"math"
	"path/filepath"
	"researchai/internal/config"
	"researchai/internal/model"
	"researchai/internal/service"
	"strings"
	"testing"
)

func testRouterConfig(mode string) config.Config {
	var c config.Config
	c.Router.Mode = mode
	c.Router.Primary = 2
	c.Router.Backup = 2
	c.Router.Idle = 2
	c.Router.Budget = 15
	c.Router.Prices = "test-v1"
	c.Router.CacheHours = 24
	c.Router.Tiers = map[string]config.Pair{
		TierLight: {
			Primary: config.Endpoint{Provider: "openai_compat", Model: "qwen-turbo", InputPrice: 0.3, OutputPrice: 0.6},
			Backup:  config.Endpoint{Provider: "openai_compat", Model: "deepseek-chat", InputPrice: 1.0, OutputPrice: 2.0},
		},
		TierLongContext: {
			Primary: config.Endpoint{Provider: "openai_compat", Model: "qwen-long", InputPrice: 0.5, OutputPrice: 2.0},
			Backup:  config.Endpoint{Provider: "openai_compat", Model: "deepseek-chat", InputPrice: 1.0, OutputPrice: 2.0},
		},
		TierReasoning: {
			Primary: config.Endpoint{Provider: "openai_compat", Model: "deepseek-reasoner", InputPrice: 4.0, OutputPrice: 16.0},
			Backup:  config.Endpoint{Provider: "openai_compat", Model: "qwen-max", InputPrice: 4.0, OutputPrice: 12.0},
		},
		TierCode: {
			Primary: config.Endpoint{Provider: "openai_compat", Model: "qwen-coder-plus", InputPrice: 1.5, OutputPrice: 4.5},
			Backup:  config.Endpoint{Provider: "openai_compat", Model: "deepseek-chat", InputPrice: 1.0, OutputPrice: 2.0},
		},
	}
	return c
}

func TestClassifyDetailed(t *testing.T) {
	cases := []struct {
		name  string
		query string
		want  string
	}{
		{"prefix_code", "代码：帮我写一个 Wilcoxon 检验", TierCode},
		{"prefix_reasoning", "[reasoning] 分析问题", TierReasoning},
		{"prefix_long", "对比：论文A和论文B", TierLongContext},
		{"prefix_light", "分类：给这篇论文打标签", TierLight},
		{"feature_code", "帮我生成统计显著性检验和绘图脚本", TierCode},
		{"feature_reasoning", "E02 中复杂多步题召回下降的主要原因是什么？请给出单变量消融方案", TierReasoning},
		{"feature_long", "对比论文A和论文B的实验条件并整理控制变量", TierLongContext},
		{"feature_light", "帮我做文献分类和中文检索词改写", TierLight},
		{"long_text_fallback", strings.Repeat("这是一段较长的学术背景描述。", 60), TierLongContext},
		{"default_light", "你好", TierLight},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyDetailed(tc.query)
			if got.Tier != tc.want {
				t.Fatalf("query=%q got=%s want=%s (%+v)", tc.query, got.Tier, tc.want, got)
			}
		})
	}
}

func TestChapterCacheStoreInvalidation(t *testing.T) {
	db, err := model.Open("sqlite", filepath.Join(t.TempDir(), "cache.db"), "")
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
	if err := db.Exec("INSERT INTO papers(id,project_id,code,title,parse_status,index_version,is_sample) VALUES('p-real','proj-a','论文R','Real PDF','ready',1,FALSE)").Error; err != nil {
		t.Fatal(err)
	}

	store := &ChapterStore{DB: db, Mem: NewChapterCache(8), TTLHours: 24}
	if err := store.PutSummary("proj-a", "p-real", 1, "p1-3", "keypoints", "v1", "关键结论摘要"); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.GetSummary("proj-a", "p-real", 1, "p1-3", "keypoints", "v1")
	if err != nil || !ok || got != "关键结论摘要" {
		t.Fatalf("expected cache hit, got=%q ok=%v err=%v", got, ok, err)
	}

	// Simulate paper deletion: even though memory LRU still holds the key, GetSummary MUST refuse and evict.
	if err := db.Exec("UPDATE papers SET parse_status='deleting' WHERE project_id='proj-a' AND id='p-real'").Error; err != nil {
		t.Fatal(err)
	}
	_, ok, err = store.GetSummary("proj-a", "p-real", 1, "p1-3", "keypoints", "v1")
	if err != nil || ok {
		t.Fatalf("deleted paper must not return cached summary, ok=%v err=%v", ok, err)
	}
}

func TestEngineFailoverAndAccounting(t *testing.T) {
	t.Run("fallback_before_first_delta_succeeds_once", func(t *testing.T) {
		cfg := testRouterConfig("live")
		fake := NewFakeRouter(FakeBehavior{
			FailPrimaryBeforeBody: true,
			BackupChunks:          []string{"备用", "回复"},
			BackupUsage:           &service.Usage{In: 1000, Out: 500},
		})
		eng := NewEngine(cfg, fake, NewChapterCache(16))
		fallbackNotified := 0
		res := eng.DispatchStream(context.Background(), DispatchRequest{
			ProjectID: "proj-a", CallID: "c1", TraceID: "t1", Scene: "qa", Tier: TierLight, UserPrompt: "q",
		}, func() { fallbackNotified++ }, nil)

		if res.Err != nil || !res.UsedFallback || fallbackNotified != 1 {
			t.Fatalf("unexpected fallback result: %+v notified=%d", res, fallbackNotified)
		}
		if res.Text != "备用回复" || len(res.Attempts) != 2 {
			t.Fatalf("text=%q attempts=%d", res.Text, len(res.Attempts))
		}
		// Attempt 1 failed without usage -> CostComplete must be false because one attempt lacks usage.
		if res.CostComplete {
			t.Fatalf("expected CostComplete=false when primary attempt lacked usage")
		}
		if res.Attempts[0].IsFallback || !res.Attempts[1].IsFallback {
			t.Fatalf("attempt fallback flags wrong: %+v", res.Attempts)
		}
		if res.Attempts[1].CostCNY == nil || math.Abs(*res.Attempts[1].CostCNY-0.002) > 1e-9 {
			t.Fatalf("unexpected backup cost: %v", res.Attempts[1].CostCNY)
		}
	})

	t.Run("no_fallback_after_first_delta", func(t *testing.T) {
		cfg := testRouterConfig("live")
		fake := NewFakeRouter(FakeBehavior{
			FailPrimaryAfterBody: true,
			Chunks:               []string{"前半句"},
		})
		eng := NewEngine(cfg, fake, NewChapterCache(16))
		fallbackNotified := 0
		res := eng.DispatchStream(context.Background(), DispatchRequest{
			ProjectID: "proj-a", CallID: "c2", TraceID: "t2", Scene: "qa", Tier: TierReasoning, UserPrompt: "q",
		}, func() { fallbackNotified++ }, nil)

		if res.Err == nil || res.UsedFallback || fallbackNotified != 0 || len(res.Attempts) != 1 || fake.CallCount() != 1 {
			t.Fatalf("must not fallback after first delta: res=%+v calls=%d", res, fake.CallCount())
		}
		if res.Text != "前半句" {
			t.Fatalf("expected partial text preserved, got %q", res.Text)
		}
	})

	t.Run("measured_cost_complete_and_theoretical_baseline", func(t *testing.T) {
		cfg := testRouterConfig("live")
		fake := NewFakeRouter(FakeBehavior{
			Chunks: []string{"完成"},
			Usage:  &service.Usage{In: 2000, Out: 1000},
		})
		eng := NewEngine(cfg, fake, NewChapterCache(16))
		res := eng.DispatchComplete(context.Background(), DispatchRequest{
			ProjectID: "proj-a", CallID: "c3", TraceID: "t3", Scene: "qa", Tier: TierLight, UserPrompt: "q",
		})
		if res.Err != nil || !res.CostComplete || res.CostCNY == nil {
			t.Fatalf("expected complete measured cost: %+v", res)
		}
		// light primary: (2000*0.3 + 1000*0.6)/1e6 = 0.0012
		if math.Abs(*res.CostCNY-0.0012) > 1e-9 {
			t.Fatalf("cost=%v want=0.0012", *res.CostCNY)
		}
		// reasoning primary: (2000*4.0 + 1000*16.0)/1e6 = 0.024
		base := eng.TheoreticalReasoningCost(2000, 1000)
		if math.Abs(base-0.024) > 1e-9 {
			t.Fatalf("baseline=%v want=0.024", base)
		}
	})
}

func TestParseCitationsPreservesUnverifiedPageAndVersion(t *testing.T) {
	allowed := map[string]Citation{
		"paper:pA:4": {Kind: "paper", TargetID: "pA", Label: "论文A p.4", PageNo: 4, Excerpt: "单次耗时 385ms", Verified: true},
	}
	text := "依据 [[paper:pA:4|论文A p.4]] 与越界 [[paper:pA:99|论文A p.99]] 及 [[exp:exp-99:v9.9|实验 E99 v9.9]] 以及重复 [[paper:pA:4|论文A p.4]]。"
	cites := ParseCitations(text, allowed)
	if len(cites) != 3 {
		t.Fatalf("want 3 deduplicated citations, got %d: %+v", len(cites), cites)
	}
	if !cites[0].Verified || cites[0].PageNo != 4 {
		t.Fatalf("first citation invalid: %+v", cites[0])
	}
	if cites[1].Verified || cites[1].PageNo != 99 || cites[1].TargetID != "pA" {
		t.Fatalf("unverified paper anchor should keep page_no=99: %+v", cites[1])
	}
	if cites[2].Verified || cites[2].Kind != "experiment" || cites[2].VersionTag != "v9.9" {
		t.Fatalf("unverified exp anchor should keep version_tag=v9.9: %+v", cites[2])
	}
}

func TestBuildSimulationAllScenarios(t *testing.T) {
	eng := NewEngine(testRouterConfig("mock"), NewFakeRouter(FakeBehavior{}), NewChapterCache(8))
	wantTiers := map[string]string{
		"case-fast":      TierLight,
		"case-long":      TierLongContext,
		"case-reasoning": TierReasoning,
		"case-code":      TierCode,
	}
	for sc, wantTier := range wantTiers {
		resp, _ := eng.BuildSimulation(sc, "", true)
		if resp.ActiveTier != wantTier || len(resp.Steps) != 5 || !resp.DryRun {
			t.Fatalf("scenario=%s resp=%+v", sc, resp)
		}
	}
}
