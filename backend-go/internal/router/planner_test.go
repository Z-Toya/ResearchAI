package router

import (
	"math"
	"strings"
	"testing"
)

func TestOfflineClassifierIntentAndAmbiguity(t *testing.T) {
	for _, tc := range []struct {
		query, tier string
		ambiguous   bool
	}{
		{"Show the showcase", TierLight, true},
		{"编写 Python 代码对比实验条件并分析异常原因", TierCode, false},
		{"只解释为什么失败，不写代码", TierReasoning, false},
		{"summarize the experiment conditions", TierLongContext, false},
		{"rewrite keywords", TierLight, false},
		{"分析异常原因并对比实验条件", TierReasoning, true},
		{"代码：分析实验结果", TierCode, false},
		{"帮我做t检验", TierCode, false},
	} {
		c := ClassifyDetailed(tc.query)
		if c.Tier != tc.tier || c.Ambiguous != tc.ambiguous {
			t.Errorf("%q: %+v", tc.query, c)
		}
	}
}

func TestOfflinePlanBudgetCostsAndNoModelCalls(t *testing.T) {
	fake := NewFakeRouter(FakeBehavior{})
	eng := NewEngine(testRouterConfig("live"), fake, nil)
	result, err := eng.PlanSimulation("case-code", "编写 Python 统计检验代码", PlanInput{ContextTokens: 20000, OutputTokens: 1024, ContextWindow: 8192})
	if err != nil {
		t.Fatal(err)
	}
	a := result.Analysis
	if !result.DryRun || a == nil || !a.OverBudget || result.ActiveTier != TierCode {
		t.Fatalf("%+v", result)
	}
	if a.InputBudget != 8192-1024-256 || a.EstimatedInput != 20000+256+EstimatePromptTokens("编写 Python 统计检验代码") {
		t.Fatalf("budget: %+v", a)
	}
	if len(a.CostEstimates) != 4 {
		t.Fatal("missing cost estimates")
	}
	for _, estimate := range a.CostEstimates {
		ep := eng.Cfg.Router.Tiers[estimate.Tier].Primary
		want := (float64(a.EstimatedInput)*ep.InputPrice + 1024*ep.OutputPrice) / 1e6
		if math.Abs(estimate.Cost-want) > 1e-12 {
			t.Fatalf("cost: %+v want=%v", estimate, want)
		}
	}
	for _, step := range result.Steps {
		if step.CacheHit != nil {
			t.Fatal("planning fabricated a cache hit")
		}
	}
	if fake.CallCount() != 0 {
		t.Fatal("planning invoked a model")
	}
}

func TestOfflinePlanBoundsAndExactBudget(t *testing.T) {
	eng := NewEngine(testRouterConfig("mock"), NewFakeRouter(FakeBehavior{}), nil)
	for _, input := range []PlanInput{{ContextTokens: -1}, {ContextTokens: 1000001}, {OutputTokens: -1}, {OutputTokens: 65537}, {ContextWindow: -1}, {ContextWindow: 1048577}, {OutputTokens: 1024, ContextWindow: 1024}} {
		if _, err := eng.PlanSimulation("case-fast", "分类：test", input); err == nil {
			t.Fatalf("accepted invalid plan: %+v", input)
		}
	}
	base := PlanInput{ContextWindow: 1024, OutputTokens: 128}
	budget := 1024 - 128 - 256
	base.ContextTokens = budget - 256 - EstimatePromptTokens("分类：test")
	result, err := eng.PlanSimulation("case-fast", "分类：test", base)
	if err != nil || result.Analysis.OverBudget {
		t.Fatalf("exact boundary: %+v %v", result.Analysis, err)
	}
	base.ContextTokens++
	result, err = eng.PlanSimulation("case-fast", "分类：test", base)
	if err != nil || !result.Analysis.OverBudget {
		t.Fatalf("exceeded boundary: %+v %v", result.Analysis, err)
	}
}

func TestOfflinePlanWarnsAboutSameModelWithoutExposingCredentials(t *testing.T) {
	cfg := testRouterConfig("live")
	for tier, pair := range cfg.Router.Tiers {
		pair.Primary.BaseURL = "http://localhost/v1"
		pair.Primary.Model = "same-model"
		pair.Primary.Key = "do-not-expose"
		pair.Backup = pair.Primary
		cfg.Router.Tiers[tier] = pair
	}
	result, err := NewEngine(cfg, nil, nil).PlanSimulation("case-fast", "", PlanInput{})
	if err != nil {
		t.Fatal(err)
	}
	warnings := strings.Join(result.Analysis.Warnings, " ")
	if !strings.Contains(warnings, "四档") || !strings.Contains(warnings, "主备") || strings.Contains(warnings, "do-not-expose") {
		t.Fatal(warnings)
	}
}

func BenchmarkOfflineRoutePlan(b *testing.B) {
	eng := NewEngine(testRouterConfig("live"), nil, nil)
	input := PlanInput{ContextTokens: 2000, OutputTokens: 512, ContextWindow: 8192}
	for i := 0; i < b.N; i++ {
		if _, err := eng.PlanSimulation("case-code", "编写Python绘图代码并对比实验结果", input); err != nil {
			b.Fatal(err)
		}
	}
}
