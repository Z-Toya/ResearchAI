package router

import (
	"context"
	"errors"
	"fmt"
	"math"
	"researchai/internal/config"
	"researchai/internal/model"
	"researchai/internal/service"
	"strings"
	"time"

	"gorm.io/gorm"
)

// DispatchRequest holds inputs for a single routed LLM call (stream or non-stream).
type DispatchRequest struct {
	ProjectID    string
	CallID       string
	MessageID    *string
	TraceID      string
	Scene        string // qa | simulate | recommendation | planning | reading | report
	Tier         string
	ModelID      string
	SystemPrompt string
	History      []ChatMessage
	UserPrompt   string
	OnKeepAlive  func()
}

// AttemptLog mirrors a single primary or backup attempt row in model_call_logs.
type AttemptLog struct {
	ID           string
	ProjectID    string
	CallID       string
	AttemptNo    int
	TraceID      string
	MessageID    *string
	Scene        string
	ModelTier    string
	ProviderUsed string
	ModelName    string
	IsFallback   bool
	IsMock       bool
	Status       string
	UsageSource  string
	PriceVersion string
	TokensIn     *int
	TokensOut    *int
	CostCNY      *float64
	LatencyMS    int64
}

// DispatchResult aggregates all attempts of a single call (primary + optional backup).
type DispatchResult struct {
	Text         string
	Tier         string
	ModelName    string
	ProviderUsed string
	UsedFallback bool
	IsMock       bool
	TokensIn     *int
	TokensOut    *int
	CostCNY      *float64
	CostComplete bool
	LatencyMS    int64
	Attempts     []AttemptLog
	Err          error
}

// Engine coordinates classification, primary/backup failover, and per-attempt cost logging.
type Engine struct {
	Cfg   config.Config
	Model service.ModelRouter
	Cache *ChapterCache
}

func NewEngine(cfg config.Config, m service.ModelRouter, cache *ChapterCache) *Engine {
	return &Engine{Cfg: cfg, Model: m, Cache: cache}
}

// ComputeCost calculates CNY cost from supplier usage and endpoint unit prices (CNY per 1M tokens).
func ComputeCost(ep config.Endpoint, u *service.Usage) *float64 {
	if u == nil {
		return nil
	}
	v := (float64(u.In)*ep.InputPrice + float64(u.Out)*ep.OutputPrice) / 1e6
	return &v
}

// TheoreticalReasoningCost computes the "all-reasoning, no-cache" theoretical baseline for a measured call.
func (e *Engine) TheoreticalReasoningCost(tokensIn, tokensOut int) float64 {
	rp := e.Cfg.Router.Tiers[TierReasoning].Primary
	return (float64(tokensIn)*rp.InputPrice + float64(tokensOut)*rp.OutputPrice) / 1e6
}

// DispatchStream invokes primary and falls back to backup AT MOST ONCE and ONLY before the first delta byte is emitted.
func (e *Engine) DispatchStream(
	ctx context.Context,
	req DispatchRequest,
	onFallback func(),
	onDelta func(string) error,
) DispatchResult {
	started := time.Now()
	isMock := e.Cfg.Router.Mode == "mock"
	var content strings.Builder
	var attempts []AttemptLog
	complete := true
	sumCost := 0.0
	totalIn, totalOut := 0, 0
	usedFallback := false
	var finalErr error

	_, isChannel := e.Model.(Channel)
	var primaryEpUsed config.Endpoint

	for i, side := range []string{"primary", "backup"} {
		if i == 1 {
			usedFallback = true
			if onFallback != nil {
				onFallback()
			}
		}
		at := time.Now()
		var usage *service.Usage
		var err error
		ep := e.endpointFor(req.Tier, side)
		attemptMock := isMock

		wrappedDelta := func(s string) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			content.WriteString(s)
			if onDelta != nil {
				return onDelta(s)
			}
			return nil
		}

		if chatCh, ok := e.Model.(interface {
			StreamChat(context.Context, string, string, string, string, []ChatMessage, string, func(), func(string) error) (*service.Usage, config.Endpoint, bool, error)
		}); ok && (req.ModelID != "" || len(req.History) > 0 || req.OnKeepAlive != nil || isChannel) {
			var usedEp config.Endpoint
			usage, usedEp, attemptMock, err = chatCh.StreamChat(ctx, req.ModelID, req.Tier, side, req.SystemPrompt, req.History, req.UserPrompt, req.OnKeepAlive, wrappedDelta)
			if usedEp.Model != "" || usedEp.Provider != "" {
				ep = usedEp
			}
		} else if req.SystemPrompt != "" {
			if sysModel, ok := e.Model.(interface {
				StreamWithSystem(context.Context, string, string, string, string, func(string) error) (*service.Usage, error)
			}); ok {
				usage, err = sysModel.StreamWithSystem(ctx, req.Tier, side, req.SystemPrompt, req.UserPrompt, wrappedDelta)
			} else {
				usage, err = e.Model.Stream(ctx, req.Tier, side, req.UserPrompt, wrappedDelta)
			}
		} else {
			usage, err = e.Model.Stream(ctx, req.Tier, side, req.UserPrompt, wrappedDelta)
		}

		if i == 0 {
			primaryEpUsed = ep
		}
		isMock = attemptMock
		attempt := e.buildAttemptLog(req, i+1, side, ep, attemptMock, usage, err, time.Since(at).Milliseconds())
		attempts = append(attempts, attempt)

		if attemptMock {
			complete = false
		} else if usage != nil {
			sumCost += *attempt.CostCNY
			totalIn += usage.In
			totalOut += usage.Out
		} else {
			complete = false
		}

		if err == nil {
			finalErr = nil
			break
		}
		finalErr = err
		// Strict failover rule: only on primary attempt, BEFORE any body delta is written, on temporary errors, while ctx alive.
		if i == 0 && content.Len() == 0 && errors.Is(err, ErrTemporary) && ctx.Err() == nil {
			if isChannel {
				backupCandidate := e.endpointFor(req.Tier, "backup")
				if req.ModelID != "" && sameModelTarget(backupCandidate, primaryEpUsed) {
					backupCandidate = e.endpointFor(req.Tier, "primary")
				}
				if !backupCandidate.Configured() || (primaryEpUsed.Configured() && sameModelTarget(primaryEpUsed, backupCandidate)) {
					break
				}
			}
			continue
		}
		break
	}

	resolvedModel := ""
	resolvedProvider := ""
	for idx := len(attempts) - 1; idx >= 0; idx-- {
		if strings.TrimSpace(attempts[idx].ModelName) != "" {
			resolvedModel = strings.TrimSpace(attempts[idx].ModelName)
			resolvedProvider = strings.TrimSpace(attempts[idx].ProviderUsed)
			break
		}
	}

	res := DispatchResult{
		Text:         content.String(),
		Tier:         req.Tier,
		ModelName:    resolvedModel,
		ProviderUsed: resolvedProvider,
		UsedFallback: usedFallback,
		IsMock:       isMock,
		LatencyMS:    time.Since(started).Milliseconds(),
		Attempts:     attempts,
		Err:          finalErr,
	}
	if complete && len(attempts) > 0 {
		res.CostComplete = true
		res.CostCNY = &sumCost
		res.TokensIn = &totalIn
		res.TokensOut = &totalOut
	}
	return res
}

// DispatchComplete performs a non-streaming call with the same primary->backup failover and per-attempt logging.
func (e *Engine) DispatchComplete(ctx context.Context, req DispatchRequest) DispatchResult {
	if comp, ok := e.Model.(Completer); ok {
		started := time.Now()
		isMock := e.Cfg.Router.Mode == "mock"
		sysPrompt := req.SystemPrompt
		if sysPrompt == "" {
			sysPrompt = defaultQASystemPrompt
		}
		var attempts []AttemptLog
		complete := true
		sumCost := 0.0
		totalIn, totalOut := 0, 0
		usedFallback := false
		text := ""
		var finalErr error

		for i, side := range []string{"primary", "backup"} {
			if i == 1 {
				usedFallback = true
			}
			at := time.Now()
			out, usage, err := comp.Complete(ctx, req.Tier, side, sysPrompt, req.UserPrompt)
			ep := e.endpointFor(req.Tier, side)
			attempt := e.buildAttemptLog(req, i+1, side, ep, isMock, usage, err, time.Since(at).Milliseconds())
			attempts = append(attempts, attempt)

			if isMock {
				complete = false
			} else if usage != nil {
				sumCost += *attempt.CostCNY
				totalIn += usage.In
				totalOut += usage.Out
			} else {
				complete = false
			}

			if err == nil {
				text = out
				finalErr = nil
				break
			}
			finalErr = err
			if i == 0 && errors.Is(err, ErrTemporary) && ctx.Err() == nil {
				if _, isCh := e.Model.(Channel); isCh {
					bEp := e.endpointFor(req.Tier, "backup")
					if !bEp.Configured() || (ep.Configured() && sameModelTarget(ep, bEp)) {
						break
					}
				}
				continue
			}
			break
		}

		resolvedModel := ""
		resolvedProvider := ""
		for idx := len(attempts) - 1; idx >= 0; idx-- {
			if strings.TrimSpace(attempts[idx].ModelName) != "" {
				resolvedModel = strings.TrimSpace(attempts[idx].ModelName)
				resolvedProvider = strings.TrimSpace(attempts[idx].ProviderUsed)
				break
			}
		}

		res := DispatchResult{
			Text:         text,
			Tier:         req.Tier,
			ModelName:    resolvedModel,
			ProviderUsed: resolvedProvider,
			UsedFallback: usedFallback,
			IsMock:       isMock,
			LatencyMS:    time.Since(started).Milliseconds(),
			Attempts:     attempts,
			Err:          finalErr,
		}
		if complete && len(attempts) > 0 {
			res.CostComplete = true
			res.CostCNY = &sumCost
			res.TokensIn = &totalIn
			res.TokensOut = &totalOut
		}
		return res
	}
	return e.DispatchStream(ctx, req, nil, nil)
}

func (e *Engine) endpointFor(tier, side string) config.Endpoint {
	pair := e.Cfg.Router.Tiers[tier]
	if side == "backup" {
		return pair.Backup
	}
	return pair.Primary
}

func (e *Engine) buildAttemptLog(
	req DispatchRequest,
	attemptNo int,
	side string,
	ep config.Endpoint,
	isMock bool,
	usage *service.Usage,
	err error,
	latencyMS int64,
) AttemptLog {
	status := "ok"
	if err != nil {
		status = "failed"
	}
	usageSource := "unknown"
	var tokIn, tokOut *int
	var cost *float64
	if isMock {
		usageSource = "mock"
	} else if usage != nil {
		usageSource = "provider"
		inV, outV := usage.In, usage.Out
		tokIn, tokOut = &inV, &outV
		cost = ComputeCost(ep, usage)
	}
	return AttemptLog{
		ID:           model.ID(),
		ProjectID:    req.ProjectID,
		CallID:       req.CallID,
		AttemptNo:    attemptNo,
		TraceID:      req.TraceID,
		MessageID:    req.MessageID,
		Scene:        req.Scene,
		ModelTier:    req.Tier,
		ProviderUsed: ep.Provider,
		ModelName:    ep.Model,
		IsFallback:   side == "backup",
		IsMock:       isMock,
		Status:       status,
		UsageSource:  usageSource,
		PriceVersion: e.Cfg.Router.Prices,
		TokensIn:     tokIn,
		TokensOut:    tokOut,
		CostCNY:      cost,
		LatencyMS:    latencyMS,
	}
}

// PersistAttemptLogs inserts AttemptLog slices into model_call_logs inside tx.
func PersistAttemptLogs(tx *gorm.DB, logs []AttemptLog) error {
	for _, l := range logs {
		row := map[string]any{
			"id":            l.ID,
			"project_id":    l.ProjectID,
			"call_id":       l.CallID,
			"attempt_no":    l.AttemptNo,
			"trace_id":      l.TraceID,
			"message_id":    l.MessageID,
			"scene":         l.Scene,
			"model_tier":    l.ModelTier,
			"provider_used": l.ProviderUsed,
			"model_name":    l.ModelName,
			"is_fallback":   l.IsFallback,
			"is_mock":       l.IsMock,
			"status":        l.Status,
			"usage_source":  l.UsageSource,
			"price_version": l.PriceVersion,
			"tokens_in":     l.TokensIn,
			"tokens_out":    l.TokensOut,
			"cost_cny":      l.CostCNY,
			"latency_ms":    l.LatencyMS,
		}
		if err := tx.Table("model_call_logs").Create(row).Error; err != nil {
			return err
		}
	}
	return nil
}

// Simulation types matching frontend RouterSimulateRequest / RouterSimulateResponse (UI-18).
type SimulateStep struct {
	StepNo       int    `json:"step_no"`
	Tag          string `json:"tag"`
	Title        string `json:"title"`
	Detail       string `json:"detail"`
	CacheHit     *bool  `json:"cache_hit,omitempty"`
	SelectedTier string `json:"selected_tier,omitempty"`
}

type SimulateResponse struct {
	Analysis        *RouteAnalysis `json:"analysis,omitempty"`
	Scenario        string         `json:"scenario"`
	Title           string         `json:"title"`
	LevelLabel      string         `json:"level_label"`
	ActiveTier      string         `json:"active_tier"`
	PriceRatioLabel string         `json:"price_ratio_label"`
	SpeedLabel      string         `json:"speed_label"`
	DryRun          bool           `json:"dry_run"`
	IsMock          bool           `json:"is_mock"`
	Description     string         `json:"description"`
	Steps           []SimulateStep `json:"steps"`
	OutputPreview   string         `json:"output_preview,omitempty"`
	LatencyMS       int64          `json:"latency_ms,omitempty"`
}

type scenarioSpec struct {
	scenario    string
	tier        string
	title       string
	levelLabel  string
	speedLabel  string
	description string
	scopeDetail string
	cacheTitle  string
	cacheDetail string
	cacheHit    bool
	verifyTitle string
	verifyDesc  string
	sampleQuery string
}

var scenarioSpecs = map[string]scenarioSpec{
	"case-fast": {
		scenario:    "case-fast",
		tier:        TierLight,
		title:       "文献分类与检索词扩展",
		levelLabel:  "高频轻量任务",
		speedLabel:  "响应快",
		description: "识别为分类打标与检索词改写请求，交由轻量快速模型处理，避免占用高价推理通道。",
		scopeDetail: "仅读取当前课题空间内的文献、笔记与实验记录，不跨课题混用。",
		cacheTitle:  "短文本直通",
		cacheDetail: "直接处理标题与摘要，无需重复读取整篇 PDF 原文。",
		cacheHit:    true,
		verifyTitle: "结构化标签校验",
		verifyDesc:  "校验输出标签与检索词格式，确保不引入跨课题实体。",
		sampleQuery: "分类：对本课题论文按检索策略打标签并扩展中文检索词",
	},
	"case-long": {
		scenario:    "case-long",
		tier:        TierLongContext,
		title:       "多篇论文实验条件提取对比",
		levelLabel:  "长文本阅读任务",
		speedLabel:  "复用章节缓存",
		description: "先在当前课题文献中定位相关章节，再由长文本阅读模型提取对比并核对页码。",
		scopeDetail: "仅读取当前课题空间内 parse_status=ready 的指定论文及版本号。",
		cacheTitle:  "已读文献缓存",
		cacheDetail: "读取已解析章节记录，避免每次提问重复传入整篇 PDF 原文。",
		cacheHit:    true,
		verifyTitle: "页码与摘录核验",
		verifyDesc:  "逐项核对提取参数所在页码，原文未提及字段强制输出“原文未提及”。",
		sampleQuery: "对比多篇论文的实验条件、数据集与局限性并标注页码",
	},
	"case-reasoning": {
		scenario:    "case-reasoning",
		tier:        TierReasoning,
		title:       "实验异常分析与选题可行性评估",
		levelLabel:  "复杂分析与评估任务",
		speedLabel:  "仅传入关键依据",
		description: "先汇总文献要点与实验指标，再交由深度推理模型分析原因，避免反复传入整篇论文。",
		scopeDetail: "仅读取当前课题空间内的文献、笔记与实验记录，不跨课题混用。",
		cacheTitle:  "已读文献缓存",
		cacheDetail: "提炼文献与实验摘要，避免每次提问重复传入整篇 PDF 原文。",
		cacheHit:    true,
		verifyTitle: "页码与实验核验",
		verifyDesc:  "核对回答中的论文页码与实验编号，缺乏原文依据处标为待核实。",
		sampleQuery: "归因：分析实验 E02 复杂多步题召回率下降原因并提出单变量对照方案",
	},
	"case-code": {
		scenario:    "case-code",
		tier:        TierCode,
		title:       "统计检验与实验绘图脚本生成",
		levelLabel:  "代码辅助任务",
		speedLabel:  "带入表格字段",
		description: "交由代码辅助模型结合实验记录字段，生成规范的数据整理与画图脚本。",
		scopeDetail: "仅读取当前课题实验档案结构与指标表字段。",
		cacheTitle:  "读取实验数据结构",
		cacheDetail: "仅传入实验指标 schema 与均值，不发送无关正文。",
		cacheHit:    false,
		verifyTitle: "字段一致性检查",
		verifyDesc:  "核对脚本引用的实验指标列与数据集版本号。",
		sampleQuery: "脚本：生成 Python 统计显著性检验与耗时对比柱状图绘图脚本",
	},
}

// ValidScenario checks whether s is one of the 4 UI-18 scenarios.
func ValidScenario(s string) bool {
	_, ok := scenarioSpecs[s]
	return ok
}

// NormalizeScenario resolves either UI-18 `scenario` values (case-fast/long/reasoning/code)
// or semantic `scene` aliases used by acceptance tests (e.g. classify/extract/reasoning/code).
func NormalizeScenario(scenario, scene string) (string, bool) {
	raw := strings.TrimSpace(scenario)
	if raw == "" {
		raw = strings.TrimSpace(scene)
	}
	if raw == "" {
		return "case-reasoning", true
	}
	lower := strings.ToLower(raw)
	if _, ok := scenarioSpecs[lower]; ok {
		return lower, true
	}
	switch lower {
	case "fast", "light", "classify", "tag", "rewrite":
		return "case-fast", true
	case "long", "long_context", "extract", "keypoints", "compare", "report":
		return "case-long", true
	case "reasoning", "qa", "diagnose", "eval", "planning":
		return "case-reasoning", true
	case "code", "script", "plot", "stats":
		return "case-code", true
	default:
		return "", false
	}
}

// BuildSimulation constructs the 5-step pipeline decision using live config model names and price ratios.
func (e *Engine) BuildSimulation(scenario, customPrompt string, dryRun bool) (SimulateResponse, string) {
	spec, ok := scenarioSpecs[scenario]
	if !ok {
		spec = scenarioSpecs["case-reasoning"]
	}
	tier := spec.tier
	classifyDetail := fmt.Sprintf("当前识别为：%s，进入 %s 通道。", spec.levelLabel, tier)
	promptToRun := spec.sampleQuery
	if strings.TrimSpace(customPrompt) != "" {
		promptToRun = strings.TrimSpace(customPrompt)
		cls := ClassifyDetailed(promptToRun)
		tier = cls.Tier
		classifyDetail = fmt.Sprintf("根据自定义输入判定：%s。", cls.FormatReason())
	}

	pair := e.Cfg.Router.Tiers[tier]
	tierTitle := TierDisplayName(tier)
	priceLabel := e.TierPriceRatioLabel(tier)
	hitVal := spec.cacheHit

	resp := SimulateResponse{
		Scenario:        spec.scenario,
		Title:           spec.title,
		LevelLabel:      spec.levelLabel,
		ActiveTier:      tier,
		PriceRatioLabel: priceLabel,
		SpeedLabel:      spec.speedLabel,
		DryRun:          dryRun,
		IsMock:          dryRun || e.Cfg.Router.Mode == "mock",
		Description:     spec.description,
		Steps: []SimulateStep{
			{
				StepNo: 1,
				Tag:    "1. 范围限定",
				Title:  "当前课题隔离",
				Detail: spec.scopeDetail,
			},
			{
				StepNo: 2,
				Tag:    "2. 任务识别",
				Title:  "区分难易程度",
				Detail: classifyDetail,
			},
			{
				StepNo:   3,
				Tag:      "3. 内容缓存",
				Title:    spec.cacheTitle,
				Detail:   spec.cacheDetail,
				CacheHit: &hitVal,
			},
			{
				StepNo:       4,
				Tag:          "4. 选用模型",
				Title:        tierTitle,
				Detail:       fmt.Sprintf("主通道 %s · 备用 %s", pair.Primary.Model, pair.Backup.Model),
				SelectedTier: tier,
			},
			{
				StepNo: 5,
				Tag:    "5. 来源核对",
				Title:  spec.verifyTitle,
				Detail: spec.verifyDesc,
			},
		},
	}
	return resp, promptToRun
}

// TierDisplayName returns the Chinese UI name for a model tier.
func TierDisplayName(tier string) string {
	switch tier {
	case TierLight:
		return "轻量快速模型"
	case TierLongContext:
		return "长文本阅读模型"
	case TierReasoning:
		return "深度推理模型"
	case TierCode:
		return "代码辅助模型"
	default:
		return tier
	}
}

// TierPriceRatioLabel computes an honest price-ratio label relative to reasoning.primary from config.
func (e *Engine) TierPriceRatioLabel(tier string) string {
	if tier == TierReasoning {
		return "1×（基准价格）"
	}
	base := e.Cfg.Router.Tiers[TierReasoning].Primary
	cur := e.Cfg.Router.Tiers[tier].Primary
	baseAvg := base.InputPrice + base.OutputPrice
	curAvg := cur.InputPrice + cur.OutputPrice
	if baseAvg <= 0 || curAvg <= 0 {
		return "按配置费率"
	}
	ratio := math.Round(baseAvg / curAvg)
	if ratio <= 1 {
		return "约 1×"
	}
	return fmt.Sprintf("约 1/%.0f（相对推理基准）", ratio)
}

// PriceGapLabel computes the light vs reasoning price gap string from config.
func (e *Engine) PriceGapLabel() string {
	r := e.Cfg.Router.Tiers[TierReasoning].Primary
	l := e.Cfg.Router.Tiers[TierLight].Primary
	if l.InputPrice <= 0 || l.OutputPrice <= 0 || r.InputPrice <= 0 || r.OutputPrice <= 0 {
		return "1 : 10~20"
	}
	lo := math.Round(r.InputPrice / l.InputPrice)
	hi := math.Round(r.OutputPrice / l.OutputPrice)
	if lo > hi {
		lo, hi = hi, lo
	}
	return fmt.Sprintf("1 : %.0f~%.0f", lo, hi)
}
