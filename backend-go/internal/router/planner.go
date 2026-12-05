package router

import (
	"fmt"
	"strings"
	"unicode"
)

// PlanInput is a user-supplied planning budget, never provider-reported usage.
type PlanInput struct {
	ContextTokens int `json:"context_tokens"`
	OutputTokens  int `json:"output_tokens"`
	ContextWindow int `json:"context_window"`
}

func (p PlanInput) Normalize() (PlanInput, error) {
	if p.OutputTokens == 0 {
		p.OutputTokens = 512
	}
	if p.ContextWindow == 0 {
		p.ContextWindow = 8192
	}
	if p.ContextTokens < 0 || p.ContextTokens > 1000000 || p.OutputTokens < 1 || p.OutputTokens > 65536 || p.ContextWindow < 512 || p.ContextWindow > 1048576 || p.OutputTokens+256 >= p.ContextWindow {
		return p, fmt.Errorf("invalid planning budget")
	}
	return p, nil
}

type CostEstimate struct {
	Tier        string  `json:"tier"`
	InputPrice  float64 `json:"input_price_per_1m"`
	OutputPrice float64 `json:"output_price_per_1m"`
	Cost        float64 `json:"cost_cny"`
}

type RouteAnalysis struct {
	PolicyVersion  string         `json:"policy_version"`
	MatchedBy      string         `json:"matched_by"`
	MatchedHits    []string       `json:"matched_hits"`
	Scores         map[string]int `json:"scores"`
	Ambiguous      bool           `json:"ambiguous"`
	EstimatedInput int            `json:"estimated_input_tokens"`
	PlannedOutput  int            `json:"planned_output_tokens"`
	InputBudget    int            `json:"input_budget_tokens"`
	OverBudget     bool           `json:"over_budget"`
	ContextAction  string         `json:"context_action"`
	Warnings       []string       `json:"warnings"`
	PriceVersion   string         `json:"price_version"`
	CostEstimates  []CostEstimate `json:"cost_estimates"`
}

// EstimatePromptTokens uses CJK characters and non-CJK character groups as a rough
// planning heuristic. It is not a tokenizer, accounting record or capacity guarantee.
func EstimatePromptTokens(text string) int {
	cjk, other := 0, 0
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			cjk++
		} else {
			other++
		}
	}
	return cjk + (other+3)/4
}

func (e *Engine) PlanSimulation(scenario, prompt string, input PlanInput) (SimulateResponse, error) {
	p, err := input.Normalize()
	if err != nil {
		return SimulateResponse{}, err
	}
	res, question := e.BuildSimulation(scenario, prompt, true)
	cls := ClassifyDetailed(question)
	plan := &RouteAnalysis{
		PolicyVersion: "rules-v2", MatchedBy: cls.MatchedBy, MatchedHits: cls.MatchedHits, Scores: cls.Scores, Ambiguous: cls.Ambiguous,
		EstimatedInput: EstimatePromptTokens(question) + p.ContextTokens + 256, PlannedOutput: p.OutputTokens,
		InputBudget: p.ContextWindow - p.OutputTokens - 256, ContextAction: "预计输入在规划预算内；最终以实际模型 tokenizer 和容量为准。",
		Warnings: []string{}, PriceVersion: e.Cfg.Router.Prices, CostEstimates: []CostEstimate{},
	}
	if plan.MatchedHits == nil {
		plan.MatchedHits = []string{}
	}
	if plan.Scores == nil {
		plan.Scores = map[string]int{}
	}
	plan.OverBudget = plan.EstimatedInput > plan.InputBudget
	if plan.OverBudget {
		plan.ContextAction = "预计超出输入预算：建议按问题检索并去重证据，减少无关内容；本次只给出建议，不实际截断或调用摘要模型。"
	}
	if cls.Ambiguous {
		plan.Warnings = append(plan.Warnings, "特征不足或多个任务得分接近，建议人工复核通道；规则得分不代表正确概率。")
	}
	endpoints := map[string]bool{}
	for _, tier := range tierPriority {
		pair := e.Cfg.Router.Tiers[tier]
		endpoints[strings.TrimRight(pair.Primary.BaseURL, "/")+"|"+pair.Primary.Model] = true
		plan.CostEstimates = append(plan.CostEstimates, CostEstimate{Tier: tier, InputPrice: pair.Primary.InputPrice, OutputPrice: pair.Primary.OutputPrice, Cost: (float64(plan.EstimatedInput)*pair.Primary.InputPrice + float64(p.OutputTokens)*pair.Primary.OutputPrice) / 1e6})
	}
	if len(endpoints) == 1 {
		plan.Warnings = append(plan.Warnings, "四档主通道映射到同一模型端点，目前不能据此证明多模型调度收益。")
	}
	pair := e.Cfg.Router.Tiers[res.ActiveTier]
	if strings.TrimRight(pair.Primary.BaseURL, "/") == strings.TrimRight(pair.Backup.BaseURL, "/") && pair.Primary.Model == pair.Backup.Model {
		plan.Warnings = append(plan.Warnings, "当前通道主备映射相同，不能作为独立故障容错的证明。")
	}
	plan.Warnings = append(plan.Warnings, "费用为规划 Token × 配置费率的参考折算，不是实际账单；本地硬件与电费未计入。")
	res.Analysis = plan
	// This response is a real execution of deterministic rules, not a model response.
	res.IsMock = false
	res.SpeedLabel = "离线规则分析"
	res.Description = "仅规划任务通道、上下文预算和参考费用；实际答案质量、时延、缓存收益与引用正确率待全员合并后验证。"
	for i := range res.Steps {
		step := &res.Steps[i]
		step.CacheHit = nil
		switch step.StepNo {
		case 1:
			step.Detail = "未读取课题资料；实际执行时仍须检查资料权限和版本。"
		case 3:
			step.Title = "上下文预算规划"
			step.Detail = plan.ContextAction
		case 4:
			step.Detail = "推荐通道：" + res.ActiveTier + "；配置模型仅供对接检查，本轮不发起调用。"
		case 5:
			step.Title = "引用核验待集成"
			step.Detail = "本次没有生成答案或核验原文，不显示已核验结果。"
		}
	}
	return res, nil
}
