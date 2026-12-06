package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"researchai/internal/config"
	"researchai/internal/model"
)

const planningJSONSystemPrompt = "你是研究生科研规划与导师协同助手。请严格遵循用户给定的约束条件、课题上下文与输出结构，仅返回合法 JSON，不要输出 Markdown 代码块之外的多余解释。"

type systemModelRouter interface {
	StreamWithSystem(ctx context.Context, tier, side, systemPrompt, prompt string, delta func(string) error) (*Usage, error)
}

type modelSelectableRouter interface {
	StreamForModel(ctx context.Context, modelID, tier, side, systemPrompt, prompt string, delta func(string) error) (*Usage, config.Endpoint, bool, error)
}

type AIGenerationMeta struct {
	Source          string                    `json:"source"`               // "live" | "simulated" | "fallback" | "existing"
	ModelName       string                    `json:"model_name"`           // e.g. "deepseek-chat" | "qwen-long" | "qwen-coder-plus"
	ModelTier       string                    `json:"model_tier,omitempty"` // "light" | "long_context" | "reasoning" | "code"
	Endpoint        string                    `json:"endpoint,omitempty"`   // "/api/v1/ai/mock-chat/completions" when simulated
	LatencyMs       int64                     `json:"latency_ms"`
	TokensIn        *int                      `json:"tokens_in,omitempty"`
	TokensOut       *int                      `json:"tokens_out,omitempty"`
	ContextSummary  string                    `json:"context_summary,omitempty"`
	FallbackReason  string                    `json:"fallback_reason,omitempty"`
	LiteratureGuard *LiteratureGuardReportDTO `json:"literature_guard,omitempty"`
}

type IdeateProjectsInput struct {
	Prompt          string `json:"prompt"`
	Field           string `json:"field"`
	GPUSpec         string `json:"gpu_spec"`
	CareerGoal      string `json:"career_goal"`
	MentorMode      string `json:"mentor_mode"`
	Count           int    `json:"count"`
	Model           string `json:"model"`            // e.g. "deepseek-chat" | "deepseek-reasoner" | "qwen-long" | "qwen-max" | "qwen-coder-plus" | "qwen-turbo"
	ModelPreference string `json:"model_preference"` // backward compatible: "chat" | "reasoner"
}

type IdeatedProjectProposal struct {
	Name              string                 `json:"name"`
	Field             string                 `json:"field"`
	ResearchQuestion  string                 `json:"research_question"`
	MentorMode        string                 `json:"mentor_mode"`
	GPUSpec           string                 `json:"gpu_spec"`
	CareerGoal        string                 `json:"career_goal"`
	DegreeReq         string                 `json:"degree_req"`
	SkillFocus        string                 `json:"skill_focus"`
	Rationale         string                 `json:"rationale"`
	SuggestedDatasets []DatasetItem          `json:"suggested_datasets"`
	InitialCandidates []CreateCandidateInput `json:"initial_candidates"`
}

type IdeateProjectsResult struct {
	Proposals []IdeatedProjectProposal `json:"proposals"`
	Meta      AIGenerationMeta         `json:"meta"`
}

type GenerateCandidatesInput struct {
	Prompt            string `json:"prompt"`
	MentorTopicDetail string `json:"mentor_topic_detail"` // optional inline completion
	Keywords          string `json:"keywords"`            // optional inline completion
	TargetType        string `json:"target_type"`         // "topic" | "method" (auto "method" when concrete topic exists)
	Count             int    `json:"count"`
	IncludePapers     *bool  `json:"include_papers"`
	IncludeNotes      *bool  `json:"include_notes"`
	ReplaceExisting   bool   `json:"replace_existing"` // replace previous candidates when re-generating for a new scope/topic
	Mode              string `json:"mode"`             // "job" | "academic"
	Model             string `json:"model"`            // selected model ID
	ModelPreference   string `json:"model_preference"` // backward compatible
}

type GenerateCandidatesResult struct {
	Items []CandidateTopicDTO `json:"items"`
	Meta  AIGenerationMeta    `json:"meta"`
}

type FixedTopicStepDTO struct {
	StepTitle   string `json:"step_title"`
	Method      string `json:"method"`
	DatasetPlan string `json:"dataset_plan"`
	Metrics     string `json:"metrics"`
}

type FixedTopicAnalysisDTO struct {
	SpecifiedTopic        string                    `json:"specified_topic"`
	RefinedQuestion       string                    `json:"refined_question"`
	WhatToResearch        string                    `json:"what_to_research,omitempty"`
	HowToResearch         string                    `json:"how_to_research,omitempty"`
	InnovationPoints      []string                  `json:"innovation_points,omitempty"`
	FeasibilityRationale  string                    `json:"feasibility_rationale,omitempty"`
	AcademicSignificance  string                    `json:"academic_significance"`
	PracticalSignificance string                    `json:"practical_significance"`
	LiteratureConnection  string                    `json:"literature_connection"`
	ImplementationSteps   []FixedTopicStepDTO       `json:"implementation_steps"`
	ResearchGaps          []ResearchGapItemDTO      `json:"research_gaps,omitempty"`
	KeyChallengesAndFixes string                    `json:"key_challenges_and_fixes"`
	LiteratureGuard       *LiteratureGuardReportDTO `json:"literature_guard,omitempty"`
	UpdatedAt             string                    `json:"updated_at"`
	ModelUsed             string                    `json:"model_used"`
}

type AnalyzeFixedTopicInput struct {
	MentorTopicDetail string `json:"mentor_topic_detail"` // optional inline completion
	Keywords          string `json:"keywords"`            // optional inline completion
	Prompt            string `json:"prompt"`
	IncludePapers     *bool  `json:"include_papers"`
	IncludeNotes      *bool  `json:"include_notes"`
	Model             string `json:"model"`
	ModelPreference   string `json:"model_preference"`
}

type FixedTopicAnalysisResult struct {
	Analysis FixedTopicAnalysisDTO `json:"analysis"`
	Meta     AIGenerationMeta      `json:"meta"`
}

type GenerateStagesInput struct {
	Prompt                      string `json:"prompt"`
	StagePrompt                 string `json:"stage_prompt"`
	TotalWeeks                  int    `json:"total_weeks"`
	StageCount                  int    `json:"stage_count"`
	StartDate                   string `json:"start_date"`
	TargetDeadline              string `json:"target_deadline"`
	WeeklyHours                 int    `json:"weekly_hours"`
	TimePlanNote                string `json:"time_plan_note"`
	ScheduleNotes               string `json:"schedule_notes"`
	IncludePapers               *bool  `json:"include_papers"`
	IncludeNotes                *bool  `json:"include_notes"`
	IncludeQuickValidationPhase *bool  `json:"include_quick_validation_phase"`
	Model                       string `json:"model"`            // selected model ID
	ModelPreference             string `json:"model_preference"` // backward compatible
	OnlyExisting                bool   `json:"only_existing"`
	ForceRegenerate             bool   `json:"force_regenerate"`
	ResetLocked                 bool   `json:"reset_locked"`
}

type projectPlanningContext struct {
	Project             model.Project
	Config              PlanningConfigDTO
	Candidates          []model.CandidateTopic
	SelectedTitle       string
	SelectedMethodTitle string
	SelectedMethodHow   string
	SelectedCandidate   *model.CandidateTopic
	Papers              []model.Paper
	PaperPages          map[string][]model.PaperPage
	Notes               []model.Note
	Annotations         []model.Annotation
	Stages              []model.PlanStage
	ScheduleVersion     string
	ContextText         string
	ContextSummary      string
}

func boolDefault(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

func (p *PlanningManager) resolveSelectedModel(modelID, preference string) (string, string) {
	m := strings.TrimSpace(modelID)
	if m != "" {
		id := strings.ToLower(m)
		if entry, ok := p.Cfg.Router.Models[id]; ok {
			return id, entry.Tier
		}
		switch id {
		case "deepseek-reasoner", "qwen-max":
			return m, "reasoning"
		case "qwen-long":
			return m, "long_context"
		case "qwen-coder-plus":
			return m, "code"
		default:
			if tier := p.Cfg.ConfiguredTier(m); tier != "" {
				return m, tier
			}
			return m, "light"
		}
	}
	if strings.EqualFold(strings.TrimSpace(preference), "reasoner") {
		return "deepseek-reasoner", "reasoning"
	}
	return "", "light"
}

func (p *PlanningManager) configuredModelName(tier string) string {
	if pair, ok := p.Cfg.Router.Tiers[tier]; ok && pair.Primary.Model != "" {
		return pair.Primary.Model
	}
	if tier == "reasoning" {
		if p.Cfg.DeepSeek.ReasonerModel != "" {
			return p.Cfg.DeepSeek.ReasonerModel
		}
		return "deepseek-reasoner"
	}
	if p.Cfg.DeepSeek.ChatModel != "" {
		return p.Cfg.DeepSeek.ChatModel
	}
	return "deepseek-chat"
}

func (p *PlanningManager) callPlanningLLM(ctx context.Context, projectID, traceID, scene, tier, prompt string) (string, string, int64, *Usage, error) {
	raw, modelName, _, latencyMs, usage, err := p.callPlanningModel(ctx, projectID, traceID, scene, "", tier, prompt)
	return raw, modelName, latencyMs, usage, err
}

func (p *PlanningManager) callPlanningModel(ctx context.Context, projectID, traceID, scene, modelID, tier, prompt string) (string, string, bool, int64, *Usage, error) {
	if p.Model == nil {
		return "", "", false, 0, nil, errors.New("model router disabled")
	}
	if tier == "" {
		tier = "light"
	}
	callID := model.ID()
	var buf strings.Builder
	var lastErr error
	var totalLatency int64

	// If router supports explicit multi-model + local simulated micro-endpoint, use it directly.
	if selectable, ok := p.Model.(modelSelectableRouter); ok {
		sides := []string{"primary", "backup"}
		if p.Cfg.Router.Mode != "live" {
			sides = []string{"primary"}
		}
		for i, side := range sides {
			buf.Reset()
			started := time.Now()
			usage, ep, isSimulated, err := selectable.StreamForModel(ctx, modelID, tier, side, planningJSONSystemPrompt, prompt, func(delta string) error {
				buf.WriteString(delta)
				return nil
			})
			elapsed := time.Since(started).Milliseconds()
			totalLatency += elapsed
			usageSource := "unknown"
			if isSimulated {
				usageSource = "mock"
			}
			status := "ok"
			if err != nil {
				status = "failed"
			}
			if projectID != "" && p.DB != nil && ep.Model != "" {
				logRow := map[string]any{
					"id":            model.ID(),
					"project_id":    projectID,
					"call_id":       callID,
					"attempt_no":    i + 1,
					"trace_id":      traceID,
					"message_id":    nil,
					"scene":         scene,
					"model_tier":    tier,
					"provider_used": ep.Provider,
					"model_name":    ep.Model,
					"is_fallback":   i == 1,
					"is_mock":       isSimulated,
					"status":        status,
					"usage_source":  usageSource,
					"price_version": p.Cfg.Router.Prices,
					"latency_ms":    elapsed,
				}
				if usage != nil {
					logRow["tokens_in"] = usage.In
					logRow["tokens_out"] = usage.Out
					if !isSimulated {
						logRow["usage_source"] = "provider"
						if ep.InputPrice != 0 || ep.OutputPrice != 0 {
							logRow["cost_cny"] = (float64(usage.In)*ep.InputPrice + float64(usage.Out)*ep.OutputPrice) / 1e6
						}
					}
				}
				_ = p.DB.WithContext(ctx).Table("model_call_logs").Create(logRow).Error
			}
			if err == nil {
				return buf.String(), ep.Model, isSimulated, totalLatency, usage, nil
			}
			if ep.Model != "" || lastErr == nil {
				lastErr = err
			}
			if i == 0 && buf.Len() == 0 && strings.Contains(err.Error(), "temporary model failure") && ctx.Err() == nil {
				continue
			}
			break
		}
		return "", "", false, totalLatency, nil, lastErr
	}

	if p.Cfg.Router.Mode != "live" {
		return "", "", false, 0, nil, errors.New("live model disabled")
	}

	for i, side := range []string{"primary", "backup"} {
		buf.Reset()
		started := time.Now()
		var usage *Usage
		var err error
		if sysRouter, ok := p.Model.(systemModelRouter); ok {
			usage, err = sysRouter.StreamWithSystem(ctx, tier, side, planningJSONSystemPrompt, prompt, func(delta string) error {
				buf.WriteString(delta)
				return nil
			})
		} else {
			usage, err = p.Model.Stream(ctx, tier, side, prompt, func(delta string) error {
				buf.WriteString(delta)
				return nil
			})
		}
		elapsed := time.Since(started).Milliseconds()
		totalLatency += elapsed
		ep := p.Cfg.Router.Tiers[tier].Primary
		if i == 1 {
			ep = p.Cfg.Router.Tiers[tier].Backup
		}
		modelName := ep.Model
		if modelName == "" {
			modelName = p.configuredModelName(tier)
		}
		status := "ok"
		if err != nil {
			status = "failed"
		}
		if projectID != "" && p.DB != nil {
			logRow := map[string]any{
				"id":            model.ID(),
				"project_id":    projectID,
				"call_id":       callID,
				"attempt_no":    i + 1,
				"trace_id":      traceID,
				"message_id":    nil,
				"scene":         scene,
				"model_tier":    tier,
				"provider_used": ep.Provider,
				"model_name":    modelName,
				"is_fallback":   i == 1,
				"is_mock":       false,
				"status":        status,
				"usage_source":  "unknown",
				"price_version": p.Cfg.Router.Prices,
				"latency_ms":    elapsed,
			}
			if usage != nil {
				cost := (float64(usage.In)*ep.InputPrice + float64(usage.Out)*ep.OutputPrice) / 1e6
				logRow["usage_source"] = "provider"
				logRow["tokens_in"] = usage.In
				logRow["tokens_out"] = usage.Out
				logRow["cost_cny"] = cost
			}
			_ = p.DB.WithContext(ctx).Table("model_call_logs").Create(logRow).Error
		}
		if err == nil {
			return buf.String(), modelName, false, totalLatency, usage, nil
		}
		lastErr = err
		if i == 0 && buf.Len() == 0 && strings.Contains(err.Error(), "temporary model failure") && ctx.Err() == nil {
			continue
		}
		break
	}
	return "", "", false, totalLatency, nil, lastErr
}

func formatFallbackReason(cfgMode string, err error) string {
	if cfgMode != "live" {
		return "当前使用本地生成方案。配置模型服务地址和凭据后，可启用实时生成。"
	}
	if err == nil {
		return "模型返回格式无法解析，已使用本地规划方案。"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "HTTP 401"):
		return "模型服务鉴权失败（401），请核对该模型的 API Key。本次已使用本地规划方案。"
	case strings.Contains(msg, "HTTP 402"):
		return "模型服务返回余额不足（402），本次已使用本地规划方案。"
	case strings.Contains(msg, "HTTP 429"):
		return "模型请求频率受限（429），本次已使用本地规划方案。"
	case msg == "selected model unavailable":
		return "所选模型未配置为实时可用，本次已使用本地规划方案。"
	default:
		return "模型调用未成功，本次已使用本地规划方案。"
	}
}

func (p *PlanningManager) loadProjectPlanningContext(ctx context.Context, projectID, traceID, prompt string, includePapers, includeNotes bool) (projectPlanningContext, error) {
	var out projectPlanningContext
	if err := p.DB.WithContext(ctx).Where("id = ?", projectID).Take(&out.Project).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return out, NotFound("课题不存在")
		}
		return out, err
	}
	cfg, err := p.GetConfig(ctx, projectID)
	if err != nil {
		return out, err
	}
	out.Config = cfg

	if err := p.DB.WithContext(ctx).Scopes(model.ScopeByProject(projectID)).Where("pending_scope = ''").Find(&out.Candidates).Error; err != nil {
		return out, err
	}
	var selectedCandID string
	for i := range out.Candidates {
		c := &out.Candidates[i]
		if c.IsSelected {
			selMeta := parseCandidatePlanMeta(c.PlanMetaJSON)
			if selMeta.CandidateKind == "method" {
				out.SelectedMethodTitle = c.Title
				out.SelectedMethodHow = selMeta.HowToResearch
				out.SelectedTitle = firstNonEmptyStr(selMeta.LockedTopicTitle, strings.TrimSpace(cfg.MentorTopicDetail), strings.TrimSpace(out.Project.Name))
			} else {
				out.SelectedTitle = c.Title
			}
			out.SelectedCandidate = c
			selectedCandID = c.ID
			break
		}
	}
	detailTrimmed := strings.TrimSpace(cfg.MentorTopicDetail)
	if cfg.MentorMode == "fixed" && detailTrimmed != "" {
		out.SelectedTitle = detailTrimmed
		if cfg.FixedAnalysis != nil && strings.TrimSpace(cfg.FixedAnalysis.SpecifiedTopic) != "" {
			out.SelectedTitle = strings.TrimSpace(cfg.FixedAnalysis.SpecifiedTopic)
		}
	} else if detailTrimmed != "" && out.SelectedMethodTitle == "" && (selectedCandID == "" || ((selectedCandID == "c1" || selectedCandID == "c2" || selectedCandID == "c3" || selectedCandID == "c4" || selectedCandID == "cm1") && !strings.Contains(out.SelectedTitle, detailTrimmed))) {
		out.SelectedTitle = detailTrimmed
	}
	schedule, err := readScheduleState(p.DB.WithContext(ctx), projectID)
	if err != nil {
		return out, err
	}
	out.Stages = schedule.stages
	out.ScheduleVersion = schedule.currentVersion()
	sortPlanStages(out.Stages)

	summaryParts := []string{"课题条件"}
	out.PaperPages = make(map[string][]model.PaperPage)
	if includePapers {
		if err := p.loadPlanningEvidence(ctx, traceID, prompt, &out); err != nil {
			return out, err
		}
		if len(out.Papers) > 0 {
			pageCount := 0
			for _, pages := range out.PaperPages {
				pageCount += len(pages)
			}
			summaryParts = append(summaryParts, fmt.Sprintf("全库筛选 %d 篇文献(%d 页正文)", len(out.Papers), pageCount))
		}
	}
	if includeNotes {
		_ = p.DB.WithContext(ctx).
			Scopes(model.ScopeByProject(projectID)).
			Order("updated_at DESC").
			Limit(6).
			Find(&out.Notes).Error
		_ = p.DB.WithContext(ctx).
			Scopes(model.ScopeByProject(projectID)).
			Order("created_at DESC").
			Limit(6).
			Find(&out.Annotations).Error
		if len(out.Notes) > 0 {
			summaryParts = append(summaryParts, fmt.Sprintf("%d 条笔记", len(out.Notes)))
		}
		if len(out.Annotations) > 0 {
			summaryParts = append(summaryParts, fmt.Sprintf("%d 条批注", len(out.Annotations)))
		}
	}
	out.ContextSummary = "已结合" + strings.Join(summaryParts, "、")

	var sb strings.Builder
	fmt.Fprintf(&sb, "【课题基本信息】\n- 课题名称：%s\n- 研究领域：%s\n- 当前研究问题：%s\n", out.Project.Name, out.Project.Field, out.Project.ResearchQuestion)
	if out.SelectedTitle != "" {
		fmt.Fprintf(&sb, "- 当前已选定主线方向：%s\n", out.SelectedTitle)
	}
	if out.SelectedMethodTitle != "" {
		fmt.Fprintf(&sb, "- 当前选定实现方法方案：%s\n", out.SelectedMethodTitle)
	}
	oneLineDetail := strings.Join(strings.Fields(cfg.MentorTopicDetail), " ")
	oneLineKeywords := strings.Join(strings.Fields(cfg.Keywords), " ")
	fmt.Fprintf(&sb, "\n【选题与资源约束】\n- 导师模式：%s\n- 导师课题/范围说明：%s\n- 研究关键词：%s\n- 算力设备：%s\n- 每周投入：%d 小时\n- 开题节点：%s | 中期：%s | 论文提交：%s\n- 学位/成果要求：%s\n- 毕业去向：%s\n- 能力侧重：%s\n",
		cfg.MentorMode, oneLineDetail, oneLineKeywords, cfg.GPUSpec, cfg.WeeklyHours, cfg.ProposalDeadline, cfg.MidtermDeadline, cfg.ThesisDeadline, cfg.DegreeReq, cfg.CareerGoal, cfg.SkillFocus)
	if cfg.FixedAnalysis != nil && cfg.FixedAnalysis.SpecifiedTopic != "" {
		fmt.Fprintf(&sb, "- 已确认既定课题实现主线：%s（细化问题：%s）\n", cfg.FixedAnalysis.SpecifiedTopic, cfg.FixedAnalysis.RefinedQuestion)
		if cfg.FixedAnalysis.WhatToResearch != "" {
			fmt.Fprintf(&sb, "  做什么研究：%s\n", cfg.FixedAnalysis.WhatToResearch)
		}
		if cfg.FixedAnalysis.HowToResearch != "" {
			fmt.Fprintf(&sb, "  怎么做研究：%s\n", cfg.FixedAnalysis.HowToResearch)
		}
		if len(cfg.FixedAnalysis.InnovationPoints) > 0 {
			fmt.Fprintf(&sb, "  核心创新点：%s\n", strings.Join(cfg.FixedAnalysis.InnovationPoints, "；"))
		}
		for i, st := range cfg.FixedAnalysis.ImplementationSteps {
			fmt.Fprintf(&sb, "  实现步骤%d：%s -> %s（指标：%s）\n", i+1, st.StepTitle, st.Method, st.Metrics)
		}
	}
	if out.SelectedCandidate != nil {
		selMeta := parseCandidatePlanMeta(out.SelectedCandidate.PlanMetaJSON)
		if selMeta.WhatToResearch != "" || selMeta.HowToResearch != "" || selMeta.InnovationPoint != "" || len(selMeta.BaselineMethods) > 0 || selMeta.CandidateKind == "method" {
			if selMeta.CandidateKind == "method" {
				fmt.Fprintf(&sb, "【已选定课题实现方法方案（排期必须围绕该具体方法展开，保持原课题题目不变）】\n- 选定方法名称：%s\n", out.SelectedCandidate.Title)
			} else {
				sb.WriteString("【已选定研究方向规划细则（排期必须严格紧扣）】\n")
			}
			if selMeta.WhatToResearch != "" {
				fmt.Fprintf(&sb, "- 做什么研究：%s\n", selMeta.WhatToResearch)
			}
			if selMeta.HowToResearch != "" {
				fmt.Fprintf(&sb, "- 怎么做研究：%s\n", selMeta.HowToResearch)
			}
			if selMeta.InnovationPoint != "" {
				fmt.Fprintf(&sb, "- 拟验证核心创新点：%s\n", selMeta.InnovationPoint)
			}
			if len(selMeta.BaselineMethods) > 0 {
				fmt.Fprintf(&sb, "- 对照基线：%s\n", strings.Join(selMeta.BaselineMethods, "、"))
			}
			if len(selMeta.PrimaryMetrics) > 0 {
				fmt.Fprintf(&sb, "- 核心评价指标：%s\n", strings.Join(selMeta.PrimaryMetrics, "、"))
			}
			if len(selMeta.RequiredDatasets) > 0 {
				fmt.Fprintf(&sb, "- 所需数据集：%s\n", strings.Join(selMeta.RequiredDatasets, "、"))
			}
			if selMeta.RequiredCompute != "" {
				fmt.Fprintf(&sb, "- 算力预算约束：%s\n", selMeta.RequiredCompute)
			}
			if selMeta.QuickCheckPassCriteria != "" {
				fmt.Fprintf(&sb, "- 第一轮快检通过条件：%s\n", selMeta.QuickCheckPassCriteria)
			}
			if len(selMeta.VerifiedRefs) > 0 {
				fmt.Fprintf(&sb, "- 锚定核实文献：%s\n", strings.Join(selMeta.VerifiedRefs, "、"))
			}
		}
	}
	if cfg.LiteratureGuard != nil && (len(cfg.LiteratureGuard.VerifiedPapers) > 0 || len(cfg.LiteratureGuard.ResearchGaps) > 0) {
		sb.WriteString("【科研规划文献与研究空白汇总】\n")
		if strings.TrimSpace(cfg.LiteratureGuard.SynthesisWhat) != "" {
			fmt.Fprintf(&sb, "- 规划结论·做什么研究：%s\n", cfg.LiteratureGuard.SynthesisWhat)
		}
		if strings.TrimSpace(cfg.LiteratureGuard.SynthesisHow) != "" {
			fmt.Fprintf(&sb, "- 规划结论·怎么做研究：%s\n", cfg.LiteratureGuard.SynthesisHow)
		}
		if len(cfg.LiteratureGuard.SynthesisInnovations) > 0 {
			fmt.Fprintf(&sb, "- 规划结论·拟验证创新点：%s\n", strings.Join(cfg.LiteratureGuard.SynthesisInnovations, "；"))
		}
		for i, g := range cfg.LiteratureGuard.ResearchGaps {
			if i >= 3 {
				break
			}
			evidence := "证据待核实"
			if g.SupportRefsValidated && len(g.SupportRefs) > 0 {
				evidence = strings.Join(g.SupportRefs, "、")
			}
			fmt.Fprintf(&sb, "- %s（%s，%s）：%s -> %s\n", g.GapID, g.GapType, evidence, g.Title, g.SuggestedDirection)
		}
		for _, vp := range cfg.LiteratureGuard.VerifiedPapers {
			fmt.Fprintf(&sb, "- [%s · %s] 《%s》(%s)\n", vp.SourceType, vp.RefID, vp.Title, vp.Year)
		}
	}
	if len(cfg.Datasets) > 0 {
		sb.WriteString("- 数据集状态：")
		dsStrs := make([]string, 0, len(cfg.Datasets))
		for _, ds := range cfg.Datasets {
			statusLabel := "已可用"
			if ds.Status != "ready" {
				statusLabel = "待授权"
			}
			dsStrs = append(dsStrs, fmt.Sprintf("%s(%s)", ds.Name, statusLabel))
		}
		sb.WriteString(strings.Join(dsStrs, "；") + "\n")
	}

	if len(out.Candidates) > 0 {
		sb.WriteString("\n【已有候选研究方向（请避免重复）】\n")
		for _, c := range out.Candidates {
			fmt.Fprintf(&sb, "- %s（%s）：%s\n", c.Code, c.GateStatus, c.Title)
		}
	}

	if len(out.Papers) > 0 {
		sb.WriteString("\n【课题内文献库要点与解析正文（优先级第一 · 请基于以下真实页码汇总并提炼 Gap）】\n")
		for _, paper := range out.Papers {
			pageTotal := 0
			if paper.PageCount != nil {
				pageTotal = *paper.PageCount
			}
			fmt.Fprintf(&sb, "- %s《%s》(%s %s · 共%d页)：核心关注=%s；数据集=%s；算力=%s；局限=%s\n",
				paper.Code, paper.Title, paper.Venue, paper.Year, pageTotal, paper.Focus, paper.DatasetInfo, paper.ComputeInfo, paper.Limitation)
			for pIdx, pg := range out.PaperPages[paper.ID] {
				if pIdx >= 4 {
					break
				}
				snippet := strings.Join(strings.Fields(pg.Content), " ")
				if snippet == "" {
					snippet = pg.KeyPointsJSON
				}
				if snippet != "" {
					fmt.Fprintf(&sb, "  * [%s, p.%d] %s\n", paper.Code, pg.PageNo, truncateRunes(snippet, 160))
				}
			}
		}
	}

	if len(out.Notes) > 0 {
		sb.WriteString("\n【研究笔记观察与下一步】\n")
		for _, n := range out.Notes {
			fmt.Fprintf(&sb, "- [%s] %s：观察=%s；下一步=%s\n", n.TaskRef, n.Title, n.Observation, n.NextStep)
		}
	}
	if len(out.Annotations) > 0 {
		sb.WriteString("\n【原文页码批注】\n")
		for _, a := range out.Annotations {
			fmt.Fprintf(&sb, "- (p.%d) %s\n", a.PageNo, a.Comment)
		}
	}
	if len(out.Stages) > 0 {
		sb.WriteString("\n【当前已有阶段任务】\n")
		for _, st := range out.Stages {
			fmt.Fprintf(&sb, "- %s [%s] %s（%s）：%s\n", st.TaskCode, st.Status, st.Title, st.WeekRange, st.Deliverable)
		}
	}
	out.ContextText = sb.String()
	return out, nil
}

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}

func buildFallbackProjectProposals(input IdeateProjectsInput, count int) []IdeatedProjectProposal {
	topic := truncateRunes(input.Prompt, 36)
	field := strings.TrimSpace(input.Field)
	if field == "" {
		field = "人工智能 · 应用研究"
	}
	gpu := strings.TrimSpace(input.GPUSpec)
	if gpu == "" {
		gpu = "RTX 4090 (24GB) × 1"
	}
	goal := strings.TrimSpace(input.CareerGoal)
	if goal == "" {
		goal = "算法工程就业"
	}
	mode := strings.TrimSpace(input.MentorMode)
	if !isValidMentorMode(mode) {
		mode = "open"
	}

	templates := []IdeatedProjectProposal{
		{
			Name:             fmt.Sprintf("面向「%s」的低资源高效方法与系统验证研究", topic),
			Field:            field,
			ResearchQuestion: fmt.Sprintf("在 %s 受限算力条件下，如何针对「%s」设计兼顾准确率与推理延迟的轻量化方案？", gpu, topic),
			MentorMode:       mode,
			GPUSpec:          gpu,
			CareerGoal:       goal,
			DegreeReq:        "学位论文、可复现评测基准与消融实验报告",
			SkillFocus:       "基线复现、效率优化、单变量消融与统计显著性检验",
			Rationale:        fmt.Sprintf("紧扣你的描述「%s」与 %s 资源边界，切口具体、可快速建立基线并在开题前形成可量化对照数据。", topic, gpu),
			SuggestedDatasets: []DatasetItem{
				{Name: "领域公开标准评测集（主实验）", Status: "ready"},
				{Name: "场景扩展验证子集（鲁棒性测试）", Status: "pending"},
			},
			InitialCandidates: []CreateCandidateInput{
				{
					Title:     fmt.Sprintf("基于轻量化结构压缩的「%s」延迟与精度权衡优化", topic),
					SourceTag: "AI 构思 · 工程落地向",
					Reason:    fmt.Sprintf("直接适配 %s 单卡环境，实验周期可控，便于形成系统级性能对比。", gpu),
				},
				{
					Title:     fmt.Sprintf("面向「%s」难例样本的自适应特征增强与误差分析", topic),
					SourceTag: "AI 构思 · 方法改进向",
					Reason:    "聚焦典型失误案例，创新切口清晰，适合补充消融分析与论文写作。",
				},
			},
		},
		{
			Name:             fmt.Sprintf("「%s」中的鲁棒性增强与跨场景泛化机制研究", topic),
			Field:            field,
			ResearchQuestion: fmt.Sprintf("针对「%s」在分布偏移与复杂样本下的性能退化问题，自适应约束机制能否显著提升泛化稳定性？", topic),
			MentorMode:       mode,
			GPUSpec:          gpu,
			CareerGoal:       goal,
			DegreeReq:        "高水平期刊/会议论文初稿与完整开源复现代码",
			SkillFocus:       "理论建模、跨数据集泛化评测、误差归因与可视化分析",
			Rationale:        "从方法机理与泛化瓶颈切入，学术延展性强，能够自然衔接后续小论文与学位论文核心章节。",
			SuggestedDatasets: []DatasetItem{
				{Name: "公开基准数据集 A（源域训练）", Status: "ready"},
				{Name: "跨场景评测数据集 B（目标域测试）", Status: "ready"},
			},
			InitialCandidates: []CreateCandidateInput{
				{
					Title:     fmt.Sprintf("引入不确定性估计的「%s」跨场景自适应框架", topic),
					SourceTag: "AI 构思 · 学术创新向",
					Reason:    "无需超大算力集群即可验证核心假设，理论动机明确，利于撰写方法章节。",
				},
				{
					Title:     fmt.Sprintf("「%s」多维度评价体系构建与关键因子消融研究", topic),
					SourceTag: "AI 构思 · 评测基准向",
					Reason:    "先统一评价口径并沉淀可复现评测脚本，为后续算法迭代打牢底座。",
				},
			},
		},
		{
			Name:             fmt.Sprintf("结合先验知识约束的「%s」可解释协同框架研究", topic),
			Field:            field,
			ResearchQuestion: fmt.Sprintf("将领域先验约束融入「%s」推理流程，能否在少量标注样本下兼顾决策可解释性与准确率？", topic),
			MentorMode:       mode,
			GPUSpec:          gpu,
			CareerGoal:       goal,
			DegreeReq:        "学位论文、原型系统与案例分析材料",
			SkillFocus:       "先验知识融合、少样本微调、可解释性评估与原型开发",
			Rationale:        "兼顾小样本场景实用价值与可解释性展示效果，答辩演示直观，工程与科研平衡度好。",
			SuggestedDatasets: []DatasetItem{
				{Name: "公开少样本评测基准", Status: "ready"},
				{Name: "课题组领域标注样本（待核实）", Status: "pending"},
			},
			InitialCandidates: []CreateCandidateInput{
				{
					Title:     fmt.Sprintf("融合领域先验提示的「%s」少样本自适应方法", topic),
					SourceTag: "AI 构思 · 少样本向",
					Reason:    "对数据规模与算力要求适中，适合研究生在有限周期内完成闭环实验。",
				},
			},
		},
	}
	if count < len(templates) {
		return templates[:count]
	}
	return templates
}

func (p *PlanningManager) IdeateProjects(ctx context.Context, traceID string, input IdeateProjectsInput) (IdeateProjectsResult, error) {
	userPrompt := strings.TrimSpace(input.Prompt)
	if userPrompt == "" {
		return IdeateProjectsResult{}, BadRequest("请描述你的研究兴趣、方向想法或现有背景资料")
	}
	if len([]rune(userPrompt)) > 2000 {
		return IdeateProjectsResult{}, BadRequest("研究描述长度不能超过 2000 字")
	}
	count := input.Count
	if count <= 0 {
		count = 3
	}
	if count > 4 {
		count = 4
	}
	selectedModel, tier := p.resolveSelectedModel(input.Model, input.ModelPreference)

	llmPrompt := fmt.Sprintf(
		`请根据以下研究生提供的背景与研究构想，自主生成 %d 个差异化、具体可执行、适合研究生开题与学位论文的课题方案。
请严格仅返回 JSON 数组（不要包裹 markdown 或解释），每个元素格式如下：
[
  {
    "name": "具体课题名称（25字以内）",
    "field": "学科 · 子方向",
    "research_question": "可验证的核心研究问题（问句）",
    "mentor_mode": "open",
    "gpu_spec": "建议或沿用的算力规格",
    "career_goal": "算法工程就业 或 学术深造",
    "degree_req": "成果要求简述",
    "skill_focus": "核心能力侧重（3-4个关键词）",
    "rationale": "为什么这个课题切口可行且有价值（2句话）",
    "suggested_datasets": [{"name": "具体公开数据集名称", "status": "ready"}],
    "initial_candidates": [
      {"title": "候选子方向1", "source_tag": "AI 构思", "reason": "切入点与可行性理由"},
      {"title": "候选子方向2", "source_tag": "AI 构思", "reason": "切入点与可行性理由"}
    ]
  }
]

【用户需求与研究构想】
%s
【补充约束】
- 期望学科方向：%s
- 现有算力条件：%s
- 毕业发展目标：%s
- 导师选题模式：%s`,
		count, userPrompt, strings.TrimSpace(input.Field), strings.TrimSpace(input.GPUSpec), strings.TrimSpace(input.CareerGoal), strings.TrimSpace(input.MentorMode),
	)

	raw, modelName, isSimulated, latencyMs, usage, llmErr := p.callPlanningModel(ctx, "", traceID, "project_ideate", selectedModel, tier, llmPrompt)
	if ctx.Err() != nil {
		return IdeateProjectsResult{}, ctx.Err()
	}
	if llmErr == nil {
		var proposals []IdeatedProjectProposal
		parsed := json.Unmarshal([]byte(extractJSONArray(raw)), &proposals) == nil && len(proposals) > 0
		if !parsed {
			var wrapped struct {
				Proposals []IdeatedProjectProposal `json:"proposals"`
			}
			if json.Unmarshal([]byte(extractJSONObject(raw)), &wrapped) == nil && len(wrapped.Proposals) > 0 {
				proposals = wrapped.Proposals
				parsed = true
			}
		}
		if parsed && len(proposals) > 0 {
			clean := make([]IdeatedProjectProposal, 0, len(proposals))
			for _, pr := range proposals {
				pr.Name = strings.TrimSpace(pr.Name)
				if pr.Name == "" {
					continue
				}
				if strings.TrimSpace(pr.Field) == "" {
					pr.Field = strings.TrimSpace(input.Field)
				}
				if strings.TrimSpace(pr.GPUSpec) == "" {
					pr.GPUSpec = strings.TrimSpace(input.GPUSpec)
				}
				if strings.TrimSpace(pr.CareerGoal) == "" {
					pr.CareerGoal = strings.TrimSpace(input.CareerGoal)
				}
				if !isValidMentorMode(pr.MentorMode) {
					if isValidMentorMode(input.MentorMode) {
						pr.MentorMode = input.MentorMode
					} else {
						pr.MentorMode = "open"
					}
				}
				if pr.SuggestedDatasets == nil {
					pr.SuggestedDatasets = []DatasetItem{}
				}
				for i := range pr.SuggestedDatasets {
					if pr.SuggestedDatasets[i].Status != "ready" && pr.SuggestedDatasets[i].Status != "pending" {
						pr.SuggestedDatasets[i].Status = "ready"
					}
				}
				clean = append(clean, pr)
				if len(clean) >= count {
					break
				}
			}
			if len(clean) > 0 {
				source := "live"
				endpoint := ""
				summary := "已通过外部真实模型接口结合你的研究构想生成"
				if isSimulated {
					source = "simulated"
					endpoint = "/api/v1/ai/mock-chat/completions"
					summary = "已通过本地模拟 AI 模型接口结合你的研究构想生成"
				}
				meta := AIGenerationMeta{
					Source:         source,
					ModelName:      modelName,
					ModelTier:      tier,
					Endpoint:       endpoint,
					LatencyMs:      latencyMs,
					ContextSummary: summary,
				}
				if usage != nil {
					in, out := usage.In, usage.Out
					meta.TokensIn = &in
					meta.TokensOut = &out
				}
				return IdeateProjectsResult{Proposals: clean, Meta: meta}, nil
			}
		}
	}

	if p.Cfg.Profile == "production" {
		return IdeateProjectsResult{}, UpstreamUnavailable("未能生成课题方案，请检查模型服务后重试")
	}

	fallback := buildFallbackProjectProposals(input, count)
	return IdeateProjectsResult{
		Proposals: fallback,
		Meta: AIGenerationMeta{
			Source:         "fallback",
			ModelName:      "local-template",
			ModelTier:      tier,
			LatencyMs:      latencyMs,
			ContextSummary: "已结合你的研究构想与资源约束生成本地参考方案",
			FallbackReason: formatFallbackReason(p.Cfg.Router.Mode, llmErr),
		},
	}, nil
}

type generatedCandidateRaw struct {
	Title                  string            `json:"title"`
	CandidateKind          string            `json:"candidate_kind,omitempty"`
	LockedTopicTitle       string            `json:"locked_topic_title,omitempty"`
	SourceTag              string            `json:"source_tag"`
	Reason                 string            `json:"reason"`
	ScopeBasis             string            `json:"scope_basis"`
	WhatToResearch         string            `json:"what_to_research"`
	HowToResearch          string            `json:"how_to_research"`
	InnovationPoint        string            `json:"innovation_point"`
	FeasibilityRationale   string            `json:"feasibility_rationale"`
	DerivedFromGap         string            `json:"derived_from_gap"`
	QuickCheckHint         string            `json:"quick_check_hint"`
	BaselineMethods        []string          `json:"baseline_methods"`
	PrimaryMetrics         []string          `json:"primary_metrics"`
	RequiredDatasets       []string          `json:"required_datasets"`
	RequiredCompute        string            `json:"required_compute"`
	QuickCheckPassCriteria string            `json:"quick_check_pass_criteria"`
	CitedPapers            []string          `json:"cited_papers"`
	EvidenceLinks          []EvidenceLinkDTO `json:"-"`
	ScoreMeaning           float64           `json:"score_meaning"`
	ScoreInnovation        float64           `json:"score_innovation"`
	ScoreFeasibility       float64           `json:"score_feasibility"`
}

type generatedCandidatesEnvelope struct {
	PaperSyntheses []PaperSynthesisItemDTO `json:"paper_syntheses"`
	ResearchGaps   []ResearchGapItemDTO    `json:"research_gaps"`
	Candidates     []generatedCandidateRaw `json:"candidates"`
}

func buildFallbackGeneratedCandidates(pctx projectPlanningContext, userPrompt, mode string, count int, isMethodMode bool, lockedTopic string) []generatedCandidateRaw {
	focus := truncateRunes(userPrompt, 28)
	if isMethodMode && strings.TrimSpace(lockedTopic) != "" {
		focus = truncateRunes(lockedTopic, 28)
	} else if focus == "" {
		if strings.TrimSpace(pctx.Config.MentorTopicDetail) != "" {
			focus = truncateRunes(pctx.Config.MentorTopicDetail, 28)
		} else if strings.TrimSpace(pctx.Config.Keywords) != "" {
			focus = truncateRunes(pctx.Config.Keywords, 24)
		} else if pctx.SelectedTitle != "" {
			focus = truncateRunes(pctx.SelectedTitle, 24)
		} else {
			focus = truncateRunes(pctx.Project.Name, 24)
		}
	}
	gpu := strings.TrimSpace(pctx.Config.GPUSpec)
	if gpu == "" {
		gpu = "当前实验显卡"
	}
	paperHint := "课题现有文献对照"
	if len(pctx.Papers) > 0 {
		paperHint = fmt.Sprintf("%s方法迁移", pctx.Papers[0].Code)
	}

	if isMethodMode {
		var methodPool []generatedCandidateRaw
		if mode == "academic" {
			methodPool = []generatedCandidateRaw{
				{
					Title:            fmt.Sprintf("方法方案一：基于置信度分差门控与单变量解耦的实现架构（适配「%s」）", truncateRunes(focus, 18)),
					CandidateKind:    "method",
					LockedTopicTitle: lockedTopic,
					SourceTag:        "AI 方法推荐 · 学术机理路线 · " + paperHint,
					Reason:           fmt.Sprintf("紧扣具体课题「%s」与关键词，吸收上传文献基线框架并引入可证伪门控判据，方法目标契合度高且便于做配对显著性消融。", focus),
					ScoreMeaning:     4.7,
					ScoreInnovation:  4.6,
				},
				{
					Title:            fmt.Sprintf("方法方案二：结合跨粒度特征蒸馏与难例重加权的两阶段实现方法（适配「%s」）", truncateRunes(focus, 18)),
					CandidateKind:    "method",
					LockedTopicTitle: lockedTopic,
					SourceTag:        "AI 方法推荐 · 文献融合路线",
					Reason:           fmt.Sprintf("综合课题文献与外部检索相关文献，在 %s 单卡显存预算内缓解复杂长尾样本退化。", gpu),
					ScoreMeaning:     4.6,
					ScoreInnovation:  4.6,
				},
				{
					Title:            fmt.Sprintf("方法方案三：引入结构先验约束的少样本正则化实现方法（适配「%s」）", truncateRunes(focus, 18)),
					CandidateKind:    "method",
					LockedTopicTitle: lockedTopic,
					SourceTag:        "AI 方法推荐 · 先验约束路线",
					Reason:           "通过轻量先验损失降低标注样本依赖，兼顾方法可解释性与收敛稳定性。",
					ScoreMeaning:     4.5,
					ScoreInnovation:  4.5,
				},
			}
		} else {
			methodPool = []generatedCandidateRaw{
				{
					Title:            fmt.Sprintf("方法方案一：轻量查询/特征门控 + 动态候选裁剪低延迟实现方案（适配「%s」）", truncateRunes(focus, 18)),
					CandidateKind:    "method",
					LockedTopicTitle: lockedTopic,
					SourceTag:        "AI 方法推荐 · 工程高效路线 · " + paperHint,
					Reason:           fmt.Sprintf("围绕既定课题「%s」，采用上传文献基线 + 动态剪枝门控组合，在 %s 上高适配度达成精度与低延迟双指标。", focus, gpu),
					ScoreMeaning:     4.7,
					ScoreInnovation:  4.5,
				},
				{
					Title:            fmt.Sprintf("方法方案二：两阶段蒸馏压缩 + 半精度批处理加速实现方案（适配「%s」）", truncateRunes(focus, 18)),
					CandidateKind:    "method",
					LockedTopicTitle: lockedTopic,
					SourceTag:        "AI 方法推荐 · 低显存部署路线",
					Reason:           fmt.Sprintf("结合相关文献的蒸馏策略与 FP16/8-bit 推理管线，显存与吞吐适配 %s，工程落地稳健。", gpu),
					ScoreMeaning:     4.6,
					ScoreInnovation:  4.4,
				},
				{
					Title:            fmt.Sprintf("方法方案三：规则预筛缓存 + 难例自适应回退兜底实现方案（适配「%s」）", truncateRunes(focus, 18)),
					CandidateKind:    "method",
					LockedTopicTitle: lockedTopic,
					SourceTag:        "AI 方法推荐 · 高稳健兜底路线",
					Reason:           "高频简单样本快速直出、复杂难例精细计算，工程可复现性与容错性极强。",
					ScoreMeaning:     4.5,
					ScoreInnovation:  4.3,
				},
			}
		}
		if count < len(methodPool) {
			return methodPool[:count]
		}
		return methodPool
	}

	prefix := ""
	if pctx.Config.MentorMode == "scoped" {
		focus = truncateRunes(pctx.Config.MentorTopicDetail, 28)
	}

	var pool []generatedCandidateRaw
	if mode == "academic" {
		tagPrefix := "AI 推荐 · 学术深造向 · "
		pool = []generatedCandidateRaw{
			{
				Title:           fmt.Sprintf("%s基于因果误差分解的「%s」细粒度消融与机制研究", prefix, focus),
				SourceTag:       tagPrefix + paperHint,
				Reason:          fmt.Sprintf("剥离多模块耦合混杂变量，在 %s 上建立严格单变量消融与配对统计显著性论证。", gpu),
				ScoreMeaning:    4.6,
				ScoreInnovation: 4.7,
			},
			{
				Title:           fmt.Sprintf("%s分布偏移下「%s」的不确定性感知自适应门控建模", prefix, focus),
				SourceTag:       tagPrefix + "理论建模",
				Reason:          fmt.Sprintf("围绕「%s」形式化刻画不确定性门控准则与泛化边界，支撑高质量学术论文立论。", focus),
				ScoreMeaning:    4.6,
				ScoreInnovation: 4.6,
			},
			{
				Title:           fmt.Sprintf("%s面向「%s」跨场景泛化退化机理与边界实证研究", prefix, focus),
				SourceTag:       tagPrefix + "泛化机理",
				Reason:          "构建多分布对照评测协议，系统揭示长尾与跨域样本失效机理。",
				ScoreMeaning:    4.5,
				ScoreInnovation: 4.5,
			},
			{
				Title:           fmt.Sprintf("%s融合结构先验的「%s」少样本可解释表征对齐研究", prefix, focus),
				SourceTag:       tagPrefix + "表征创新",
				Reason:          "在受限标注与算力下兼顾理论创新度与可视化可解释性分析。",
				ScoreMeaning:    4.4,
				ScoreInnovation: 4.6,
			},
		}
	} else {
		tagPrefix := "AI 推荐 · 工程就业向 · "
		pool = []generatedCandidateRaw{
			{
				Title:           fmt.Sprintf("%s面向「%s」的低延迟轻量化推理与动态裁剪管线", prefix, focus),
				SourceTag:       tagPrefix + paperHint,
				Reason:          fmt.Sprintf("紧扣 %s 算力预算优化端到端 P95 响应耗时与显存占用，形成可部署工程方案。", gpu),
				ScoreMeaning:    4.5,
				ScoreInnovation: 4.3,
			},
			{
				Title:           fmt.Sprintf("%s「%s」高可复现自动化评测基准与吞吐压测系统", prefix, focus),
				SourceTag:       tagPrefix + "评测流水线",
				Reason:          fmt.Sprintf("固化数据版本、随机种子与并发吞吐监控指标，适配 %s 并沉淀工程求职作品。", gpu),
				ScoreMeaning:    4.5,
				ScoreInnovation: 4.2,
			},
			{
				Title:           fmt.Sprintf("%s基于热点缓存与算子加速的「%s」系统吞吐优化", prefix, focus),
				SourceTag:       tagPrefix + "系统部署",
				Reason:          fmt.Sprintf("围绕「%s」减少在线重复计算开销，兼顾业务准确率与服务稳定性。", focus),
				ScoreMeaning:    4.4,
				ScoreInnovation: 4.3,
			},
			{
				Title:           fmt.Sprintf("%s针对「%s」线上长尾坏例的规则兜底与协同重排工程方案", prefix, focus),
				SourceTag:       tagPrefix + "工程稳健性",
				Reason:          "面向真实业务长尾波动建立可观测诊断日志与分层降级机制。",
				ScoreMeaning:    4.4,
				ScoreInnovation: 4.2,
			},
		}
	}
	if pctx.Config.MentorMode == "scoped" {
		for i := range pool {
			pool[i].ScopeBasis = fmt.Sprintf("拟以导师限定的「%s」为研究对象。%s请核对该切入点是否符合范围。", focus, pool[i].Reason)
		}
	}
	if count < len(pool) {
		return pool[:count]
	}
	return pool
}

func (p *PlanningManager) GenerateCandidates(ctx context.Context, projectID, traceID string, input GenerateCandidatesInput) (GenerateCandidatesResult, error) {
	mode := strings.TrimSpace(input.Mode)
	if mode != "" && mode != "job" && mode != "academic" {
		return GenerateCandidatesResult{}, BadRequest("mode 参数仅支持 job 或 academic")
	}
	count := input.Count
	if count <= 0 {
		count = 3
	}
	if count > 5 {
		count = 5
	}
	userPrompt := strings.TrimSpace(input.Prompt)
	if len([]rune(userPrompt)) > 1500 {
		return GenerateCandidatesResult{}, BadRequest("生成要求长度不能超过 1500 字")
	}

	// Persist inline mentor_topic_detail / keywords completions before loading context.
	if strings.TrimSpace(input.MentorTopicDetail) != "" || strings.TrimSpace(input.Keywords) != "" {
		var patch UpdatePlanningConfigInput
		if v := strings.TrimSpace(input.MentorTopicDetail); v != "" {
			patch.MentorTopicDetail = &v
		}
		if v := strings.TrimSpace(input.Keywords); v != "" {
			patch.Keywords = &v
		}
		if _, err := p.UpdateConfig(ctx, projectID, patch); err != nil {
			return GenerateCandidatesResult{}, err
		}
	}

	pctx, err := p.loadProjectPlanningContext(ctx, projectID, traceID, userPrompt, boolDefault(input.IncludePapers, true), boolDefault(input.IncludeNotes, true))
	if err != nil {
		return GenerateCandidatesResult{}, err
	}
	if mode == "" {
		mode = InferDefaultFocusMode(pctx.Config.CareerGoal)
	}
	if input.ReplaceExisting {
		pctx.Candidates = nil
	}

	// Strictly determined by mentor_mode:
	// - "fixed": topic is already specified -> recommend concrete implementation methods & score method fit
	// - "multiple" / "scoped" / "open": generate candidate research topics & compare 3D scores
	isMethodMode := pctx.Config.MentorMode == "fixed"
	lockedTopic := firstNonEmptyStr(
		strings.TrimSpace(input.MentorTopicDetail),
		strings.TrimSpace(pctx.Config.MentorTopicDetail),
		pctx.SelectedTitle,
		strings.TrimSpace(pctx.Project.ResearchQuestion),
		strings.TrimSpace(pctx.Project.Name),
	)
	if isMethodMode && strings.TrimSpace(pctx.Config.MentorTopicDetail) == "" && strings.TrimSpace(pctx.Project.ResearchQuestion) == "" {
		return GenerateCandidatesResult{}, BadRequest("请先填写已指定的具体课题题目与要求，再检索文献推荐实现方法")
	}

	modeInstruction := "当前为自主选题模式（open），请按三级优先级生成与现有候选互补、不重复的新研究课题。"
	pendingScope := ""
	switch pctx.Config.MentorMode {
	case "fixed":
		modeInstruction = fmt.Sprintf("【硬性限制：已指定课题模式 —— 默认只推荐实现方法，严禁更改或另起课题题目！】当前已锁定的具体课题题目为：「%s」（关键词：%s）。请先分析该题目与关键词及课题资源条件，再结合上传文献与外部检索相关文献，给出最适合实现该项目的 %d 套具体技术方法方案，并围绕每套方法对本项目实际情况的适配程度动态打分。", lockedTopic, pctx.Config.Keywords, count)
	case "scoped":
		pendingScope = strings.TrimSpace(pctx.Config.MentorTopicDetail)
		if pendingScope == "" {
			return GenerateCandidatesResult{}, BadRequest("请先填写导师划定的研究范围")
		}
		modeInstruction = fmt.Sprintf("注意：当前为导师划定范围模式（scoped），所有推荐课题必须严格收敛在导师划定的范围「%s」之内，先紧扣选题分析信息与资源约束，再结合文献给出具体课题切口。", pendingScope)
	case "multiple":
		if strings.TrimSpace(pctx.Config.MentorTopicDetail) != "" {
			modeInstruction = fmt.Sprintf("当前为多候选模式（multiple），优先依据导师给出的备选方向说明「%s」与课题资源条件，再结合文献与笔记提炼可比较、可落地的候选课题。", pctx.Config.MentorTopicDetail)
		}
	}
	extraReq := userPrompt
	if extraReq == "" {
		if isMethodMode {
			extraReq = fmt.Sprintf("题目已确定为「%s」，请不要推荐新题目，专注对比用什么具体方法实现该项目最合适，并根据本项目实际硬件、数据与周期动态给出各方法的适配度评分。", lockedTopic)
		} else {
			extraReq = "请严格按「① 选题分析信息（导师范围/备选说明、关键词、研究诉求）→ ② 课题约束与资源条件（算力、工时、数据集状态、截止节点、个人发展去向）→ ③ 结合文献分析支撑研究」的先后顺序生成符合当前侧重要求的候选课题，并依据每个课题的实际落地难度与匹配度动态给出差异化三维评分（严禁给所有候选固定相同分数）。"
		}
	}

	trackInstruction := fmt.Sprintf("- 目标侧重方向：job（工程就业侧重，个人发展目标：%s）——【硬性侧重要求】生成的每一项都必须紧扣工程落地价值：聚焦低延迟推理、显存/吞吐效率优化、高可复现自动化评测管线与业务场景系统稳定性，严禁生成脱离工程落地的纯抽象理论推导课题，source_tag 中请注明「工程就业向」。", firstNonEmptyStr(pctx.Config.CareerGoal, "工程就业"))
	if mode == "academic" {
		trackInstruction = fmt.Sprintf("- 目标侧重方向：academic（学术深造侧重，个人发展目标：%s）——【硬性侧重要求】生成的每一项都必须紧扣学术深造与高水平论文/读博要求：聚焦科学假设建模、机理因果解耦、跨分布泛化理论边界、细粒度单变量消融与统计显著性论证，严禁生成缺乏学术新意的纯工程封装课题，source_tag 中请注明「学术深造向」。", firstNonEmptyStr(pctx.Config.CareerGoal, "学术深造/读博"))
	}

	selectedModel, tier := p.resolveSelectedModel(input.Model, input.ModelPreference)
	guardQuery := userPrompt
	if isMethodMode {
		guardQuery = strings.TrimSpace(lockedTopic + " " + pctx.Config.Keywords + " " + userPrompt)
	}
	guard := buildLiteratureGuardSession(ctx, p.Cfg, pctx, guardQuery)

	candidateSchemaInstruction := fmt.Sprintf(`请严格按以下三级优先级顺序完成推导并生成 %d 个高质量候选研究方向（候选研究课题）：
【第一优先级】先依据「选题分析信息」（导师模式与范围/备选说明、研究关键词、学生补充诉求与研究笔记观察）锁定核心方向；
【第二优先级】严格对齐「课题约束与资源条件」（显卡算力 %s、每周投入 %d 小时、数据集就绪状态、开题节点与个人发展方向 %s）筛除不可行路线并校准侧重；
【第三优先级】在上述两级约束边界内，结合课题上传文献与相关文献提炼方法切口、对照基线与研究空白支撑研究。
【动态实况评分硬约束】score_meaning、score_innovation、score_feasibility 三项分数（1.0~5.0，保留1位小数）必须针对该候选课题在本项目实际算力、数据、工时、文献与侧重方向下的真实情况独立评估，不同候选之间必须体现真实优劣差异，严禁输出固定模板分！`,
		count, firstNonEmptyStr(pctx.Config.GPUSpec, "单卡环境"), pctx.Config.WeeklyHours, firstNonEmptyStr(pctx.Config.CareerGoal, mode))
	candidateFieldsSpec := `"title": "候选课题标题（简洁具体且严格符合侧重要求，不超过 45 字）",
      "source_tag": "AI 推荐 · 工程就业向/学术深造向 · 依据GAP-01",
      "derived_from_gap": "明确结合选题约束与文献证据提炼的切入依据（如 GAP-01 · [论文A, p.7]）",
      "what_to_research": "做什么研究（先紧扣选题信息与资源边界，再结合文献界定待验证核心问题，40-80字）",
      "how_to_research": "怎么做研究（匹配当前算力与数据集给出技术路线与控制变量对比实验设计，50-90字）",
      "innovation_point": "核心创新点或工程突破点（契合当前学术深造/工程就业侧重，40-80字）",
      "feasibility_rationale": "可行性分析：结合本项目实际显卡、数据与工时说明为什么该研究能顺利推进而不会失败（45-90字）",
      "baseline_methods": ["对照基线方法1", "对照基线方法2"],
      "primary_metrics": ["主评价指标1", "资源与耗时指标"],
      "required_datasets": ["所需数据集与划分版本"],
      "required_compute": "所需算力规格（需匹配现有显卡与时间预算）",
      "quick_check_hint": "1~2天小样本快速验证可行性的步骤（35-70字）",
      "quick_check_pass_criteria": "第一轮快检明确量化通过阈值",
      "cited_papers": ["仅限上文白名单编号/标题，严禁编造"],
      "reason": "结合本课题实际情况的评分与适配分析依据（点明意义、创新与完成条件得分理由）",
      "scope_basis": "限定方向模式必填：说明该候选如何严格满足导师范围约束",
      "score_meaning": 4.5,
      "score_innovation": 4.3,
      "score_feasibility": 4.6`
	if isMethodMode {
		candidateSchemaInstruction = fmt.Sprintf(`请严格遵循「已指定课题默认锁定 → 先解析题目、关键词与课题资源约束 → 再研读已上传文献并结合外部检索相关文献 → 推荐 %d 套实现该课题的最佳方法方案并按实际适配度独立打分」的流程完成分析。严禁生成新的研究题目！三项适配度分数必须根据每套方法在本项目实际算力（%s）、数据集与周期下的真实优劣差异化给出，严禁固定同分！`, count, firstNonEmptyStr(pctx.Config.GPUSpec, "单卡环境"))
		candidateFieldsSpec = fmt.Sprintf(`"title": "具体实现方法方案名称（如：方法方案一：基于动态分差门控与轻量蒸馏的两阶段实现路线；严禁写成新论文题目）",
      "candidate_kind": "method",
      "locked_topic_title": %q,
      "source_tag": "AI 方法推荐 · 工程就业向/学术深造向 · 文献方法支撑",
      "derived_from_gap": "该方法源自哪些上传文献与检索文献的支撑（附 [编号, p.页码]）",
      "what_to_research": "用该方法解决既定课题「%s」中的哪个具体技术瓶颈与目标定位（40-80字）",
      "how_to_research": "具体怎么用该方法实现本项目：模型/算法模块设计、训练或推理流程、控制变量实验方案（50-100字）",
      "innovation_point": "该方法相比常规基线的技术优势与针对本项目的定制改进点（40-80字）",
      "feasibility_rationale": "方法适配与防失败分析：结合实际显卡、数据集与工时说明为什么该方法稳妥可跑通（45-90字）",
      "baseline_methods": ["用于检验该方法有效性的对照基线1", "对照基线2"],
      "primary_metrics": ["验证该方法适配效果的主指标", "资源与耗时指标"],
      "required_datasets": ["该方法使用的数据集与划分版本"],
      "required_compute": "运行该方法所需的算力规格（须匹配当前显卡预算）",
      "quick_check_hint": "1~2天小样本快速验证该实现方法能跑通的步骤（35-70字）",
      "quick_check_pass_criteria": "该方法首轮快检量化通过标准",
      "cited_papers": ["仅限上文白名单编号/标题，严禁编造"],
      "reason": "该方法对本具体课题实际条件的适配度打分依据",
      "scope_basis": "",
      "score_meaning": 4.7,
      "score_innovation": 4.4,
      "score_feasibility": 4.6`, lockedTopic, truncateRunes(lockedTopic, 24))
	}

	llmPrompt := fmt.Sprintf(
		`%s
%s
%s
%s
请严格仅返回如下 JSON 对象（其中 candidates 包含 %d 项）：
{
  "paper_syntheses": [
    {
      "ref_id": "论文A 或 EXT-01（仅限上文白名单编号）",
      "core_method": "该篇核心方法与技术设计（30-70字，可附 [编号, p.页码]）",
      "resource_condition": "评测数据集规模与硬件算力要求",
      "key_limitation": "作者自述或正文暴露的具体局限，附证据 [编号, p.页码]",
      "anchor_citations": ["[编号, p.页码]"]
    }
  ],
  "research_gaps": [
    {
      "gap_id": "GAP-01",
      "gap_type": "算力与资源约束缺口 | 方法机制与精度缺口 | 跨场景泛化与消融缺口",
      "title": "横向对比多篇文献提炼的核心痛点或方法缺口（30字以内）",
      "analysis": "对比哪些文献后发现的方法优劣或瓶颈，必须附真实 [编号, p.页码] 依据",
      "support_refs": ["[编号, p.页码]"],
      "suggested_direction": "适配本项目的推荐实现方法切口"
    }
  ],
  "candidates": [
    {
      %s
    }
  ]
}

%s
【学生补充诉求】
%s`,
		candidateSchemaInstruction, modeInstruction, trackInstruction, guard.PromptConstraintBlock, count, candidateFieldsSpec, pctx.ContextText, extraReq,
	)

	var rawItems []generatedCandidateRaw
	var parsedSyntheses []PaperSynthesisItemDTO
	var parsedGaps []ResearchGapItemDTO
	meta := AIGenerationMeta{
		ModelTier:      tier,
		ContextSummary: fmt.Sprintf("%s（优先文献库 %d 篇/%d 页 + 关键词检索复搜核实 %d 篇）", pctx.ContextSummary, guard.Report.LibraryPaperCount, guard.Report.LibraryPagesReadCount, guard.Report.KeywordRetrievedCount),
	}

	raw, modelName, isSimulated, latencyMs, usage, llmErr := p.callPlanningModel(ctx, projectID, traceID, "planning_candidates_generate", selectedModel, tier, llmPrompt)
	if ctx.Err() != nil {
		return GenerateCandidatesResult{}, ctx.Err()
	}
	meta.LatencyMs = latencyMs
	if llmErr == nil {
		var env generatedCandidatesEnvelope
		if json.Unmarshal([]byte(extractJSONObject(raw)), &env) == nil && len(env.Candidates) > 0 {
			parsedSyntheses = env.PaperSyntheses
			parsedGaps = env.ResearchGaps
			for _, item := range env.Candidates {
				if strings.TrimSpace(item.Title) != "" && (pendingScope == "" || strings.TrimSpace(item.ScopeBasis) != "") {
					rawItems = append(rawItems, item)
				}
			}
		} else {
			var parsed []generatedCandidateRaw
			if json.Unmarshal([]byte(extractJSONArray(raw)), &parsed) == nil && len(parsed) > 0 {
				for _, item := range parsed {
					if strings.TrimSpace(item.Title) != "" && (pendingScope == "" || strings.TrimSpace(item.ScopeBasis) != "") {
						rawItems = append(rawItems, item)
					}
				}
			}
		}
	}

	if len(rawItems) > 0 {
		if isSimulated {
			meta.Source = "simulated"
			meta.Endpoint = "/api/v1/ai/mock-chat/completions"
		} else {
			meta.Source = "live"
		}
		meta.ModelName = modelName
		if usage != nil {
			in, out := usage.In, usage.Out
			meta.TokensIn = &in
			meta.TokensOut = &out
		}
	} else {
		if p.Cfg.Profile == "production" {
			return GenerateCandidatesResult{}, UpstreamUnavailable("未能生成候选方向，请检查模型服务后重试")
		}
		rawItems = buildFallbackGeneratedCandidates(pctx, userPrompt, mode, count, isMethodMode, lockedTopic)
		meta.Source = "fallback"
		meta.ModelName = "local-template"
		meta.FallbackReason = formatFallbackReason(p.Cfg.Router.Mode, llmErr)
	}

	if len(rawItems) > count {
		rawItems = rawItems[:count]
	}

	// Merge & validate multi-paper syntheses and Research Gaps first (anti-hallucination + page-range bounds)
	guard.MergeSynthesesAndGaps(ctx, parsedSyntheses, parsedGaps)

	// Post-LLM Citation Re-Search & Evidence-Anchor Verification Guardrail!
	for i := range rawItems {
		if isMethodMode {
			rawItems[i].CandidateKind = "method"
			rawItems[i].LockedTopicTitle = lockedTopic
		} else if strings.TrimSpace(rawItems[i].CandidateKind) == "" {
			rawItems[i].CandidateKind = "topic"
		}
		rawItems[i].Title = guard.VerifyAndScrubText(ctx, rawItems[i].Title)
		rawItems[i].Reason = guard.VerifyAndScrubText(ctx, rawItems[i].Reason)
		rawItems[i].ScopeBasis = guard.VerifyAndScrubText(ctx, rawItems[i].ScopeBasis)
		rawItems[i].WhatToResearch = guard.VerifyAndScrubText(ctx, rawItems[i].WhatToResearch)
		rawItems[i].HowToResearch = guard.VerifyAndScrubText(ctx, rawItems[i].HowToResearch)
		rawItems[i].InnovationPoint = guard.VerifyAndScrubText(ctx, rawItems[i].InnovationPoint)
		rawItems[i].DerivedFromGap = guard.VerifyAndScrubText(ctx, rawItems[i].DerivedFromGap)
		rawItems[i].QuickCheckHint = guard.VerifyAndScrubText(ctx, rawItems[i].QuickCheckHint)
		if strings.TrimSpace(rawItems[i].WhatToResearch) == "" {
			rawItems[i].WhatToResearch = fmt.Sprintf("紧扣选题要求围绕「%s」研究低开销与高稳定性权衡问题。", rawItems[i].Title)
		}
		if strings.TrimSpace(rawItems[i].HowToResearch) == "" {
			rawItems[i].HowToResearch = guard.Report.SynthesisHow
		}
		if strings.TrimSpace(rawItems[i].InnovationPoint) == "" {
			rawItems[i].InnovationPoint = rawItems[i].Reason
		}
		if strings.TrimSpace(rawItems[i].DerivedFromGap) == "" && len(guard.Report.ResearchGaps) > 0 {
			g := guard.Report.ResearchGaps[i%len(guard.Report.ResearchGaps)]
			refStr := strings.Join(g.SupportRefs, "、")
			if refStr != "" {
				rawItems[i].DerivedFromGap = fmt.Sprintf("%s（%s）：%s", g.GapID, refStr, g.Title)
			} else {
				rawItems[i].DerivedFromGap = fmt.Sprintf("%s（证据待核实）：%s", g.GapID, g.Title)
			}
		}
		if strings.TrimSpace(rawItems[i].QuickCheckHint) == "" {
			hw := strings.TrimSpace(pctx.Config.GPUSpec)
			if hw == "" {
				hw = "当前实验环境"
			}
			rawItems[i].QuickCheckHint = fmt.Sprintf("先取 50~100 条难例样本在 %s 上跑通 1~2 天单变量 A/B 快检，验证指标正向提升且耗时受控后全面展开。", hw)
		}
		enrichCandidateVerifiableSpec(&rawItems[i], pctx, guard)
		rawItems[i].CitedPapers = guard.VerifyRefLabels(rawItems[i].CitedPapers)
		rawItems[i].EvidenceLinks = resolveCandidateEvidenceLinks(rawItems[i], guard)
	}
	if len(rawItems) > 0 {
		guard.Report.SynthesisWhat = rawItems[0].WhatToResearch
		guard.Report.SynthesisHow = rawItems[0].HowToResearch
		var innoList []string
		for _, it := range rawItems {
			if strings.TrimSpace(it.InnovationPoint) != "" && len(innoList) < 3 {
				innoList = append(innoList, strings.TrimSpace(it.InnovationPoint))
			}
		}
		if len(innoList) > 0 {
			guard.Report.SynthesisInnovations = innoList
		}
	}
	meta.LiteratureGuard = &guard.Report
	guardRaw, _ := json.Marshal(guard.Report)

	return persistGeneratedCandidates(ctx, p, projectID, pendingScope, mode, input, pctx, rawItems, meta, guardRaw)
}

func cleanStringList(items []string, limit int) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]bool)
	for _, raw := range items {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func enrichCandidateVerifiableSpec(item *generatedCandidateRaw, pctx projectPlanningContext, guard *literatureGuardSession) {
	item.BaselineMethods = cleanStringList(item.BaselineMethods, 4)
	if len(item.BaselineMethods) == 0 {
		for i, paper := range pctx.Papers {
			if i >= 2 {
				break
			}
			item.BaselineMethods = append(item.BaselineMethods, fmt.Sprintf("%s 基线（《%s》）", paper.Code, truncateRunes(paper.Title, 22)))
		}
		if len(item.BaselineMethods) == 0 {
			item.BaselineMethods = []string{"标准基线方法（固定划分复现版本）"}
		}
	}

	item.PrimaryMetrics = cleanStringList(item.PrimaryMetrics, 4)
	if len(item.PrimaryMetrics) == 0 {
		fieldLower := strings.ToLower(pctx.Project.Field + " " + pctx.Config.MentorTopicDetail + " " + item.Title)
		switch {
		case strings.Contains(fieldLower, "分割") || strings.Contains(fieldLower, "医学") || strings.Contains(fieldLower, "detection"):
			item.PrimaryMetrics = []string{"Dice / mIoU 主精度指标", "单帧推理延迟 (ms) 与显存峰值 (GB)"}
		case strings.Contains(fieldLower, "检索") || strings.Contains(fieldLower, "重排") || strings.Contains(fieldLower, "rag"):
			item.PrimaryMetrics = []string{"Recall@10 / NDCG@5 主准确率", "P99 端到端延迟 (ms) 与峰值显存 (GB)"}
		default:
			item.PrimaryMetrics = []string{"主任务准确率/效果指标", "单卡推理延迟 (ms) 与资源开销"}
		}
	}

	item.RequiredDatasets = cleanStringList(item.RequiredDatasets, 4)
	if len(item.RequiredDatasets) == 0 {
		for _, ds := range pctx.Config.Datasets {
			if strings.TrimSpace(ds.Name) != "" {
				suffix := ""
				if ds.Status != "ready" {
					suffix = "（待确认授权）"
				}
				item.RequiredDatasets = append(item.RequiredDatasets, strings.TrimSpace(ds.Name)+suffix)
			}
		}
		if len(item.RequiredDatasets) == 0 {
			item.RequiredDatasets = []string{"课题核心公开基准评测集"}
		}
	}

	if strings.TrimSpace(item.RequiredCompute) == "" {
		item.RequiredCompute = firstNonEmptyStr(pctx.Config.GPUSpec, "单卡实验显卡")
	}
	if strings.TrimSpace(item.QuickCheckPassCriteria) == "" {
		item.QuickCheckPassCriteria = truncateRunes(firstNonEmptyStr(item.QuickCheckHint, "小样本冒烟无 OOM，主指标较基线提升 >= 1% 且耗时不超预算"), 96)
	}
	if strings.TrimSpace(item.FeasibilityRationale) == "" {
		item.FeasibilityRationale = fmt.Sprintf(
			"依托已就绪数据集（%s）与可复现基线（%s），在 %s 上具备充足显存与迭代余量；若主改进模块增益低于预期，可无缝回退至轻量化门控/参数冻结对照方案，确保研究稳步产出结论而不会中途卡死。",
			strings.Join(item.RequiredDatasets, "、"),
			item.BaselineMethods[0],
			item.RequiredCompute,
		)
	}
}

func resolveCandidateEvidenceLinks(item generatedCandidateRaw, guard *literatureGuardSession) []EvidenceLinkDTO {
	if guard == nil {
		return nil
	}
	why := fmt.Sprintf("支撑选题「%s」依据", truncateRunes(item.Title, 24))
	direct := guard.ExtractEvidenceLinks(
		why,
		item.DerivedFromGap,
		item.WhatToResearch,
		item.HowToResearch,
		item.InnovationPoint,
		item.Reason,
		strings.Join(item.CitedPapers, " "),
	)
	out := make([]EvidenceLinkDTO, 0, len(direct)+2)
	seen := make(map[string]bool)
	push := func(ev EvidenceLinkDTO) {
		key := fmt.Sprintf("%s:%s:%d:%s", ev.SourceType, ev.RefID, ev.PageNo, ev.Title)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, ev)
	}
	for _, ev := range direct {
		push(ev)
	}
	upperGap := strings.ToUpper(item.DerivedFromGap)
	for _, g := range guard.Report.ResearchGaps {
		if g.GapID != "" && strings.Contains(upperGap, strings.ToUpper(g.GapID)) {
			for _, ev := range g.EvidenceLinks {
				push(ev)
			}
		}
	}
	if len(out) == 0 {
		for _, g := range guard.Report.ResearchGaps {
			for _, ev := range g.EvidenceLinks {
				push(ev)
			}
			if len(out) >= 3 {
				break
			}
		}
	}
	if len(out) > 6 {
		out = out[:6]
	}
	return out
}

func persistGeneratedCandidates(
	ctx context.Context,
	p *PlanningManager,
	projectID, pendingScope, mode string,
	input GenerateCandidatesInput,
	pctx projectPlanningContext,
	rawItems []generatedCandidateRaw,
	meta AIGenerationMeta,
	guardRaw []byte,
) (GenerateCandidatesResult, error) {

	createdDTOs := make([]CandidateTopicDTO, 0, len(rawItems))
	err := p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		row, err := p.ensureConfig(tx, projectID)
		if err != nil {
			return err
		}
		current := toPlanningConfigDTO(row)
		if current.MentorMode != pctx.Config.MentorMode || (pendingScope != "" && current.MentorTopicDetail != pendingScope) {
			return Conflict("选题模式或导师范围已更新，请重新生成候选方向")
		}
		if input.ReplaceExisting {
			if err := tx.Where("project_id = ?", projectID).Delete(&model.CandidateTopic{}).Error; err != nil {
				return err
			}
		} else if pendingScope != "" {
			if err := tx.Where("project_id = ? AND pending_scope <> '' AND pending_scope <> ?", projectID, pendingScope).Delete(&model.CandidateTopic{}).Error; err != nil {
				return err
			}
		}
		var existing []model.CandidateTopic
		if err := tx.Scopes(model.ScopeByProject(projectID)).Find(&existing).Error; err != nil {
			return err
		}
		existingTitles := make(map[string]bool, len(existing))
		for _, c := range existing {
			if (c.PendingScope == "" || c.PendingScope == pendingScope) && (c.FocusMode == "" || c.FocusMode == mode) {
				existingTitles[strings.ToLower(strings.TrimSpace(c.Title))] = true
			}
		}

		for _, item := range rawItems {
			title := strings.TrimSpace(item.Title)
			if title == "" {
				continue
			}
			normTitle := strings.ToLower(title)
			if existingTitles[normTitle] {
				continue
			}
			existingTitles[normTitle] = true

			sourceTag := strings.TrimSpace(item.SourceTag)
			if sourceTag == "" {
				if meta.ModelName != "" && meta.ModelName != "local-template" {
					sourceTag = meta.ModelName + " 智能生成"
				} else {
					sourceTag = "智能规划推荐"
				}
			}
			reason := strings.TrimSpace(item.Reason)
			if reason == "" {
				reason = "结合课题条件与文献差异生成，待三维比选后决定是否纳入主线。"
			}
			sm, si, scoreFeas, gateStatus := analyzeCandidateActualScores(
				title,
				reason,
				item.WhatToResearch,
				item.HowToResearch,
				mode,
				current,
				len(pctx.Papers),
				len(pctx.Notes),
				item.ScoreMeaning,
				item.ScoreInnovation,
				item.ScoreFeasibility,
			)

			rec := model.CandidateTopic{
				ID:               "c-" + model.ID()[:10],
				ProjectID:        projectID,
				Code:             nextCandidateCode(existing),
				Title:            title,
				SourceTag:        sourceTag,
				Reason:           reason,
				GateStatus:       gateStatus,
				ScoreMeaning:     floatPtr(sm),
				ScoreInnovation:  floatPtr(si),
				ScoreFeasibility: scoreFeas,
				IsSelected:       false,
				FocusMode:        mode,
				PendingScope:     pendingScope,
				ScopeBasis:       strings.TrimSpace(item.ScopeBasis),
				PlanMetaJSON: encodeCandidatePlanMeta(CandidatePlanMeta{
					CandidateKind:          item.CandidateKind,
					LockedTopicTitle:       item.LockedTopicTitle,
					WhatToResearch:         item.WhatToResearch,
					HowToResearch:          item.HowToResearch,
					InnovationPoint:        item.InnovationPoint,
					FeasibilityRationale:   item.FeasibilityRationale,
					DerivedFromGap:         item.DerivedFromGap,
					QuickCheckHint:         item.QuickCheckHint,
					BaselineMethods:        item.BaselineMethods,
					PrimaryMetrics:         item.PrimaryMetrics,
					RequiredDatasets:       item.RequiredDatasets,
					RequiredCompute:        item.RequiredCompute,
					QuickCheckPassCriteria: item.QuickCheckPassCriteria,
					VerifiedRefs:           item.CitedPapers,
					EvidenceLinks:          item.EvidenceLinks,
				}),
			}
			if err := tx.Create(&rec).Error; err != nil {
				return err
			}
			existing = append(existing, rec)
			createdDTOs = append(createdDTOs, toCandidateDTO(rec, current, mode))
		}
		if len(guardRaw) > 0 {
			var parsedGuard LiteratureGuardReportDTO
			if json.Unmarshal(guardRaw, &parsedGuard) == nil {
				if mergedGuard := mergeTopicHistoryIntoReportJSON(row.LiteratureGuardJSON, parsedGuard); len(mergedGuard) > 0 {
					guardRaw = mergedGuard
				}
			}
			_ = tx.Model(&model.PlanningConfig{}).
				Where("project_id = ?", projectID).
				Update("literature_guard_json", string(guardRaw)).Error
		}
		return nil
	})
	if err != nil {
		return GenerateCandidatesResult{}, err
	}

	return GenerateCandidatesResult{
		Items: createdDTOs,
		Meta:  meta,
	}, nil
}

// AnalyzeFixedTopic analyzes implementation methodology and research significance directly
// when mentor_mode is fixed (no extra multi-topic switching risk comparison needed).
func (p *PlanningManager) AnalyzeFixedTopic(ctx context.Context, projectID, traceID string, input AnalyzeFixedTopicInput) (FixedTopicAnalysisResult, error) {
	if strings.TrimSpace(input.MentorTopicDetail) != "" || strings.TrimSpace(input.Keywords) != "" {
		var patch UpdatePlanningConfigInput
		if v := strings.TrimSpace(input.MentorTopicDetail); v != "" {
			patch.MentorTopicDetail = &v
		}
		if v := strings.TrimSpace(input.Keywords); v != "" {
			patch.Keywords = &v
		}
		if _, err := p.UpdateConfig(ctx, projectID, patch); err != nil {
			return FixedTopicAnalysisResult{}, err
		}
	}

	pctx, err := p.loadProjectPlanningContext(ctx, projectID, traceID, input.Prompt, boolDefault(input.IncludePapers, true), boolDefault(input.IncludeNotes, true))
	if err != nil {
		return FixedTopicAnalysisResult{}, err
	}

	specified := strings.TrimSpace(pctx.Config.MentorTopicDetail)
	if specified == "" {
		return FixedTopicAnalysisResult{}, BadRequest("请先填写老师指定的课题名称与具体要求，再由 AI 分析如何实现与研究意义")
	}

	selectedModel, tier := p.resolveSelectedModel(input.Model, input.ModelPreference)
	extraPrompt := strings.TrimSpace(input.Prompt)
	if extraPrompt == "" {
		extraPrompt = "请直接围绕老师指定的课题，结合已放入的文献库、关键词检索核实文献、研究笔记与现有算力/数据集条件，给出做什么研究、怎么做研究、核心创新点与研究意义分析。"
	}
	guard := buildLiteratureGuardSession(ctx, p.Cfg, pctx, extraPrompt)

	llmPrompt := fmt.Sprintf(
		`当前课题处于「导师已指定课题」模式，无需做多方向换题风险比选。请围绕老师指定的课题内容，优先依据文献库并结合关键词检索复搜核实文献，分析既定课题实现方法与研究意义，严格仅返回如下 JSON 对象：
{
  "specified_topic": "导师指定课题的核心概括",
  "refined_question": "结合资源条件细化后的单一可验证研究问题（问句）",
  "what_to_research": "做什么研究（明确研究对象、问题边界与核心目标，50-90字）",
  "how_to_research": "怎么做研究（结合已核实文献提出完整技术路径与实验控制方式，60-110字）",
  "innovation_points": [
    "创新点1：针对已核实文献局限提出的具体方法/机制创新",
    "创新点2：面向受限资源或复杂场景的评估/协同创新"
  ],
  "academic_significance": "学术研究意义与理论贡献点（2-3句，紧扣已核实文献空白）",
  "practical_significance": "工程/应用落地价值（2句，结合部署或场景痛点）",
  "literature_connection": "如何衔接课题文献库优先文献与关键词检索复搜文献（仅允许引用下方已核实清单文献）",
  "implementation_steps": [
    {"step_title": "第一步：数据与基线对齐", "method": "具体技术方法与实现动作", "dataset_plan": "使用的数据集与划分方式", "metrics": "核心评价指标"},
    {"step_title": "第二步：核心模块实现", "method": "核心改进实现细节", "dataset_plan": "训练与验证配置", "metrics": "对比指标"},
    {"step_title": "第三步：消融与显著性验证", "method": "单变量对照与鲁棒性验证方案", "dataset_plan": "测试子集与难例构造", "metrics": "统计检验与耗时指标"}
  ],
  "key_challenges_and_fixes": "当前算力与数据条件下的主要实现难点及务实解决策略"
}
%s
【老师指定的课题与要求】
%s
%s
【补充分析诉求】
%s`,
		guard.PromptConstraintBlock, specified, pctx.ContextText, extraPrompt,
	)

	var analysis FixedTopicAnalysisDTO
	meta := AIGenerationMeta{
		ModelTier:      tier,
		ContextSummary: fmt.Sprintf("%s（优先文献库 %d 篇 + 关键词检索复搜核实 %d 篇）", pctx.ContextSummary, guard.Report.LibraryPaperCount, guard.Report.KeywordRetrievedCount),
	}

	raw, modelName, isSimulated, latencyMs, usage, llmErr := p.callPlanningModel(ctx, projectID, traceID, "planning_fixed_analysis", selectedModel, tier, llmPrompt)
	if ctx.Err() != nil {
		return FixedTopicAnalysisResult{}, ctx.Err()
	}
	meta.LatencyMs = latencyMs
	parsedOK := false
	if llmErr == nil {
		if json.Unmarshal([]byte(extractJSONObject(raw)), &analysis) == nil && len(analysis.ImplementationSteps) > 0 {
			parsedOK = true
			meta.ModelName = modelName
			if isSimulated {
				meta.Source = "simulated"
				meta.Endpoint = "/api/v1/ai/mock-chat/completions"
			} else {
				meta.Source = "live"
			}
			if usage != nil {
				in, out := usage.In, usage.Out
				meta.TokensIn = &in
				meta.TokensOut = &out
			}
		}
	}

	if !parsedOK {
		if p.Cfg.Profile == "production" {
			return FixedTopicAnalysisResult{}, UpstreamUnavailable("未能分析课题，请检查模型服务后重试")
		}
		gpu := strings.TrimSpace(pctx.Config.GPUSpec)
		if gpu == "" {
			gpu = "当前实验显卡"
		}
		paperSummary := "课题现有参考文献"
		if len(pctx.Papers) > 0 {
			paperSummary = fmt.Sprintf("%s《%s》等 %d 篇课题文献", pctx.Papers[0].Code, pctx.Papers[0].Title, len(pctx.Papers))
		}
		shortTopic := truncateRunes(specified, 36)
		analysis = FixedTopicAnalysisDTO{
			SpecifiedTopic:        specified,
			RefinedQuestion:       fmt.Sprintf("在 %s 条件下，如何围绕「%s」构建可复现技术路线并在核心指标与耗时之间取得可验证增益？", gpu, shortTopic),
			AcademicSignificance:  fmt.Sprintf("针对「%s」中的关键瓶颈建立严格的单变量控制实验，弥补现有文献在不同评测口径下难以直接横向比较的空白。", shortTopic),
			PracticalSignificance: fmt.Sprintf("立足 %s 真实资源边界，形成低开销、易复现的实现管线，具备直接服务实际业务或原型系统的工程价值。", gpu),
			LiteratureConnection:  fmt.Sprintf("直接衔接 %s 与现有实验笔记中的误差观察，将文献局限转化为可量化的改进模块。", paperSummary),
			ImplementationSteps: []FixedTopicStepDTO{
				{
					StepTitle:   "第一步：评价口径对齐与基线复现",
					Method:      "固定随机种子与预处理流水线，复现导师指定方向下的代表性基线模型并记录错例。",
					DatasetPlan: "优先使用当前已确认可用的公开基准集完成统一划分。",
					Metrics:     "主准确率/召回率指标、单条推理延迟（ms）与显存峰值",
				},
				{
					StepTitle:   "第二步：核心方法模块实现与算力适配",
					Method:      fmt.Sprintf("围绕「%s」实现核心改进策略，结合 %s 采用半精度与批处理优化控制训练开销。", shortTopic, gpu),
					DatasetPlan: "在标准验证集上做超参数网格调优并冻结主配置。",
					Metrics:     "相对基线净提升幅度、复杂难例子集表现",
				},
				{
					StepTitle:   "第三步：单变量消融与统计显著性检验",
					Method:      "逐一剥离改进子模块验证各自独立贡献，并输出可复现图表支撑开题与论文撰写。",
					DatasetPlan: "全量测试集 + 难例分层子集。",
					Metrics:     "消融增益分解表、配对显著性 p-value 与耗时对比曲线",
				},
			},
			KeyChallengesAndFixes: fmt.Sprintf("需注意 %s 下的显存与长尾样本退化风险；建议通过梯度累积、难例重采样及冻结主干特征层稳步推进。", gpu),
		}
		meta.Source = "fallback"
		meta.ModelName = "local-template"
		meta.FallbackReason = formatFallbackReason(p.Cfg.Router.Mode, llmErr)
	}

	if strings.TrimSpace(analysis.SpecifiedTopic) == "" {
		analysis.SpecifiedTopic = specified
	}
	if strings.TrimSpace(analysis.RefinedQuestion) == "" {
		analysis.RefinedQuestion = pctx.Project.ResearchQuestion
	}
	analysis.WhatToResearch = guard.VerifyAndScrubText(ctx, analysis.WhatToResearch)
	analysis.HowToResearch = guard.VerifyAndScrubText(ctx, analysis.HowToResearch)
	analysis.AcademicSignificance = guard.VerifyAndScrubText(ctx, analysis.AcademicSignificance)
	analysis.PracticalSignificance = guard.VerifyAndScrubText(ctx, analysis.PracticalSignificance)
	analysis.FeasibilityRationale = guard.VerifyAndScrubText(ctx, analysis.FeasibilityRationale)
	if strings.TrimSpace(analysis.FeasibilityRationale) == "" {
		analysis.FeasibilityRationale = fmt.Sprintf("该指定课题拥有明确的公开对比基准与评价口径，实验开销严格控制在 %s 内，且可通过分阶段小样本快检与单变量消融逐步锁定增益，不会因数据缺失或算力瓶颈导致失败。", firstNonEmptyStr(pctx.Config.GPUSpec, "当前单卡实验环境"))
	}
	analysis.LiteratureConnection = guard.VerifyAndScrubText(ctx, analysis.LiteratureConnection)
	analysis.KeyChallengesAndFixes = guard.VerifyAndScrubText(ctx, analysis.KeyChallengesAndFixes)
	for i := range analysis.ImplementationSteps {
		analysis.ImplementationSteps[i].Method = guard.VerifyAndScrubText(ctx, analysis.ImplementationSteps[i].Method)
	}
	cleanInno := make([]string, 0, len(analysis.InnovationPoints))
	for _, pt := range analysis.InnovationPoints {
		scrubbed := strings.TrimSpace(guard.VerifyAndScrubText(ctx, pt))
		if scrubbed != "" {
			cleanInno = append(cleanInno, scrubbed)
		}
	}
	if strings.TrimSpace(analysis.WhatToResearch) == "" {
		analysis.WhatToResearch = guard.Report.SynthesisWhat
	}
	if strings.TrimSpace(analysis.HowToResearch) == "" {
		analysis.HowToResearch = guard.Report.SynthesisHow
	}
	if len(cleanInno) == 0 {
		cleanInno = guard.Report.SynthesisInnovations
	}
	analysis.InnovationPoints = cleanInno
	guard.MergeSynthesesAndGaps(ctx, nil, analysis.ResearchGaps)
	analysis.ResearchGaps = guard.Report.ResearchGaps
	guard.Report.SynthesisWhat = analysis.WhatToResearch
	guard.Report.SynthesisHow = analysis.HowToResearch
	guard.Report.SynthesisInnovations = cleanInno

	analysis.LiteratureGuard = &guard.Report
	meta.LiteratureGuard = &guard.Report
	analysis.UpdatedAt = time.Now().Format("2006-01-02 15:04")
	analysis.ModelUsed = meta.ModelName

	rawJSON, err := json.Marshal(analysis)
	if err != nil {
		return FixedTopicAnalysisResult{}, err
	}
	guardJSON, _ := json.Marshal(guard.Report)

	err = p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		cfgRow, _ := p.ensureConfig(tx, projectID)
		mergedGuard := mergeTopicHistoryIntoReportJSON(cfgRow.LiteratureGuardJSON, guard.Report)
		if len(mergedGuard) == 0 {
			mergedGuard = guardJSON
		}
		if err := tx.Model(&model.PlanningConfig{}).
			Where("project_id = ?", projectID).
			Updates(map[string]any{
				"fixed_analysis_json":   string(rawJSON),
				"literature_guard_json": string(mergedGuard),
			}).Error; err != nil {
			return err
		}
		if strings.TrimSpace(analysis.RefinedQuestion) != "" {
			if err := tx.Table("projects").
				Where("id = ?", projectID).
				Update("research_question", strings.TrimSpace(analysis.RefinedQuestion)).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return FixedTopicAnalysisResult{}, err
	}

	return FixedTopicAnalysisResult{
		Analysis: analysis,
		Meta:     meta,
	}, nil
}

func buildCustomizedFallbackStageDrafts(pctx projectPlanningContext, input GenerateStagesInput, notice string) []PlanningStageDraftDTO {
	totalWeeks := input.TotalWeeks
	if totalWeeks < 4 {
		totalWeeks = 10
	}
	if totalWeeks > 24 {
		totalWeeks = 24
	}
	stageCount := input.StageCount
	if stageCount < 3 {
		stageCount = 4
	}
	if stageCount > 6 {
		stageCount = 6
	}

	focus := strings.TrimSpace(pctx.SelectedTitle)
	if focus == "" {
		focus = strings.TrimSpace(pctx.Project.ResearchQuestion)
	}
	if focus == "" {
		focus = pctx.Project.Name
	}
	methodAnchor := strings.TrimSpace(pctx.SelectedMethodTitle)
	methodFocus := focus
	if methodAnchor != "" {
		methodFocus = fmt.Sprintf("%s（采用方法：%s）", truncateRunes(focus, 16), truncateRunes(methodAnchor, 22))
	}
	userFocus := strings.TrimSpace(input.Prompt)
	gpu := strings.TrimSpace(pctx.Config.GPUSpec)
	if gpu == "" {
		gpu = "当前实验环境"
	}
	degreeReq := strings.TrimSpace(pctx.Config.DegreeReq)
	if degreeReq == "" {
		degreeReq = "开题报告与可复现实验图表"
	}

	// Preserve existing completed ("done") stages verbatim first unless reset_locked is requested.
	doneStages := make([]model.PlanStage, 0)
	if !input.ResetLocked {
		for _, st := range pctx.Stages {
			if st.Status == "done" {
				doneStages = append(doneStages, st)
			}
		}
	}

	cnNums := []string{"一", "二", "三", "四", "五", "六"}
	quickFirst := boolDefault(input.IncludeQuickValidationPhase, true)
	type stageBP struct {
		code  string
		title string
		deliv string
		desc  string
	}
	var blueprints []stageBP
	if quickFirst {
		blueprints = []stageBP{
			{"E01", "最小闭环简单可行性快速验证", "小样本可行性快检记录与跑通脚本", fmt.Sprintf("围绕「%s」在 %s 上抽取小样本跑通最小验证脚本，仅快速验证该实现方法与资源可行性（不代表整个研究）。", methodFocus, gpu)},
			{"E02", "全量评测基线构建与验证结论完善", "统一评测管线与完整基线对比表", fmt.Sprintf("在 E01 简单可行性验证通过的基础上正式展开详细研究：围绕「%s」固定全量数据集划分，完善评估脚本并复现核心对比基线（%s）。", methodFocus, gpu)},
			{"E03", "核心实现方法模块落地与深度补充实验", "选定方法完整实现与对比实验结果", fmt.Sprintf("针对「%s」对前期快检原型做方法模块完善与训练策略补充，在全量集上完成主对比实验与误差归因。", methodFocus)},
			{"E04", "单变量消融检验与跨场景泛化分析", "消融实验分解表与显著性报告", fmt.Sprintf("围绕「%s」开展细粒度单变量消融、超参敏感度与推理开销测试，固化最终模型配置。", methodFocus)},
			{"T05", "阶段实验材料归档与开题/报告汇总", degreeReq, fmt.Sprintf("汇总前期快速验证与各阶段详细实验证据图表，形成%s。", degreeReq)},
			{"T06", "论文初稿撰写与导师审阅修订", "完整论文初稿与答辩材料", "系统整理研究动机、方法细节、完整实验证据与局限讨论，完成审阅闭环。"},
		}
	} else {
		blueprints = []stageBP{
			{"E01", "统一评测管线构建与全量基线复现", "标准评测管线与全量基线指标表", fmt.Sprintf("直接进入正式详细研究：围绕「%s」固定全量数据集划分与评价口径，在 %s 上完成全部代表性基线完整复现与错例统计。", methodFocus, gpu)},
			{"E02", "选定核心方法架构实现与主对比实验", "核心方法代码与主实验对照表", fmt.Sprintf("针对「%s」完整实现核心方法模块，在 %s 上开展全量训练/推理与多组主对比实验。", methodFocus, gpu)},
			{"E03", "细粒度单变量消融与统计显著性检验", "单变量消融分解表与显著性检验", "逐项拆解核心子模块开展单变量消融实验与多随机种子显著性检验，量化各组件独立增益。"},
			{"E04", "跨场景泛化评测与效率/边界分析", "跨分布鲁棒性与资源开销报告", "在难例分层子集与受限资源条件下测试参数敏感度、显存峰值与推理延迟，固化最优配置。"},
			{"T05", "实验档案全量汇总与报告/开题定稿", degreeReq, fmt.Sprintf("整合全部冻结实验版本数据与对比图表，完成%s。", degreeReq)},
			{"T06", "论文初稿撰写与预答辩修改闭环", "完整论文初稿与答辩 PPT", "梳理完整方法论、实验证据链与误差边界讨论，根据导师意见修订定稿。"},
		}
	}

	out := make([]PlanningStageDraftDTO, 0, stageCount)
	usedCodes := map[string]bool{}
	for idx, st := range doneStages {
		if len(out) >= stageCount {
			break
		}
		usedCodes[st.TaskCode] = true
		cleanTitle := strings.TrimSpace(strings.TrimPrefix(st.Title, st.TaskCode))
		if cleanTitle == "" {
			cleanTitle = st.Title
		}
		deliv := strings.TrimSpace(st.Deliverable)
		desc := deliv
		if desc != "" {
			desc = fmt.Sprintf("任务 %s：%s（当前状态：已完成）。", st.TaskCode, deliv)
		}
		out = append(out, PlanningStageDraftDTO{
			ID:             fmt.Sprintf("sd-%d", idx+1),
			StageLabel:     fmt.Sprintf("第%s阶段：%s（%s）", cnNums[clampInt(idx, 0, 5)], cleanTitle, st.WeekRange),
			TaskCode:       st.TaskCode,
			Title:          st.Title,
			WeekRange:      st.WeekRange,
			Description:    desc,
			Deliverable:    deliv,
			Status:         "done",
			AISource:       "fallback",
			AIModel:        "local-template",
			AINotice:       notice,
			ContextSummary: pctx.ContextSummary,
		})
	}

	bpIdx := 0
	for len(out) < stageCount && bpIdx < len(blueprints) {
		bp := blueprints[bpIdx]
		bpIdx++
		if usedCodes[bp.code] {
			continue
		}
		idx := len(out)
		startW := idx*totalWeeks/stageCount + 1
		endW := (idx + 1) * totalWeeks / stageCount
		if endW < startW {
			endW = startW
		}
		weekRange := fmt.Sprintf("第%d—%d周", startW, endW)
		if startW == endW {
			weekRange = fmt.Sprintf("第%d周", startW)
		}
		desc := bp.desc
		if userFocus != "" && (idx == len(doneStages) || idx == stageCount-2) {
			desc = fmt.Sprintf("%s 重点结合你的规划要求：%s。", desc, truncateRunes(userFocus, 60))
		}
		status := "pending"
		if idx == len(doneStages) {
			status = "in_progress"
		}
		out = append(out, PlanningStageDraftDTO{
			ID:             fmt.Sprintf("sd-%d", idx+1),
			StageLabel:     fmt.Sprintf("第%s阶段：%s（%s）", cnNums[clampInt(idx, 0, 5)], bp.title, weekRange),
			TaskCode:       bp.code,
			Title:          bp.code + " " + bp.title,
			WeekRange:      weekRange,
			Description:    desc,
			Deliverable:    bp.deliv,
			Status:         status,
			AISource:       "fallback",
			AIModel:        "local-template",
			AINotice:       notice,
			ContextSummary: pctx.ContextSummary,
		})
	}
	innoHint := ""
	if pctx.SelectedCandidate != nil {
		innoHint = parseCandidatePlanMeta(pctx.SelectedCandidate.PlanMetaJSON).InnovationPoint
	} else if pctx.Config.FixedAnalysis != nil && len(pctx.Config.FixedAnalysis.InnovationPoints) > 0 {
		innoHint = pctx.Config.FixedAnalysis.InnovationPoints[0]
	}
	for i := range out {
		def := buildDefaultStageDetail(out[i].TaskCode, out[i].Title, out[i].WeekRange, out[i].Deliverable, out[i].Description, focus, innoHint, gpu, i)
		out[i].PlanningBasis = def.PlanningBasis
		out[i].QuickValidation = def.QuickValidation
		out[i].WorkMilestones = def.WorkMilestones
		out[i].DetailedWork = def.DetailedWork
		out[i].AcceptanceCriteria = inheritStageAcceptanceCriteria(out[i], pctx, i)
	}
	return out
}

func inheritStageAcceptanceCriteria(draft PlanningStageDraftDTO, pctx projectPlanningContext, idx int) *StageAcceptanceCriteriaDTO {
	var baselines, metrics, datasets []string
	var compute, passThreshold string

	if pctx.SelectedCandidate != nil {
		selMeta := parseCandidatePlanMeta(pctx.SelectedCandidate.PlanMetaJSON)
		baselines = append(baselines, selMeta.BaselineMethods...)
		metrics = append(metrics, selMeta.PrimaryMetrics...)
		datasets = append(datasets, selMeta.RequiredDatasets...)
		compute = strings.TrimSpace(selMeta.RequiredCompute)
		passThreshold = strings.TrimSpace(selMeta.QuickCheckPassCriteria)
	} else if pctx.Config.FixedAnalysis != nil {
		for _, st := range pctx.Config.FixedAnalysis.ImplementationSteps {
			if strings.TrimSpace(st.Metrics) != "" {
				metrics = append(metrics, strings.TrimSpace(st.Metrics))
			}
			if strings.TrimSpace(st.DatasetPlan) != "" {
				datasets = append(datasets, strings.TrimSpace(st.DatasetPlan))
			}
		}
	}

	if draft.AcceptanceCriteria != nil {
		if len(draft.AcceptanceCriteria.Baselines) > 0 {
			baselines = draft.AcceptanceCriteria.Baselines
		}
		if len(draft.AcceptanceCriteria.PrimaryMetrics) > 0 {
			metrics = draft.AcceptanceCriteria.PrimaryMetrics
		}
		if len(draft.AcceptanceCriteria.Datasets) > 0 {
			datasets = draft.AcceptanceCriteria.Datasets
		}
		if strings.TrimSpace(draft.AcceptanceCriteria.ComputeBudget) != "" {
			compute = strings.TrimSpace(draft.AcceptanceCriteria.ComputeBudget)
		}
		if strings.TrimSpace(draft.AcceptanceCriteria.PassThreshold) != "" {
			passThreshold = strings.TrimSpace(draft.AcceptanceCriteria.PassThreshold)
		}
	}

	baselines = cleanStringList(baselines, 4)
	if len(baselines) == 0 {
		for i, paper := range pctx.Papers {
			if i >= 2 {
				break
			}
			baselines = append(baselines, fmt.Sprintf("%s 基线（《%s》）", paper.Code, truncateRunes(paper.Title, 20)))
		}
		if len(baselines) == 0 {
			baselines = []string{"固定划分基线对照"}
		}
	}

	metrics = cleanStringList(metrics, 4)
	if len(metrics) == 0 {
		metrics = []string{"主评价指标较基线提升", "单卡延时与显存预算达标"}
	}

	datasets = cleanStringList(datasets, 4)
	if len(datasets) == 0 {
		for _, ds := range pctx.Config.Datasets {
			if strings.TrimSpace(ds.Name) != "" {
				datasets = append(datasets, strings.TrimSpace(ds.Name))
			}
		}
		if len(datasets) == 0 {
			datasets = []string{"课题核心公开基准"}
		}
	}

	compute = firstNonEmptyStr(compute, pctx.Config.GPUSpec, "当前单卡实验环境")
	passThreshold = firstNonEmptyStr(passThreshold, truncateRunes(draft.QuickValidation, 96), "阶段快检指标达到设定阈值且无 OOM/异常")

	var checks []string
	if draft.AcceptanceCriteria != nil {
		checks = cleanStringList(draft.AcceptanceCriteria.CheckItems, 4)
	}
	if len(checks) == 0 {
		checks = []string{
			fmt.Sprintf("已对齐基线（%s）与统一数据口径", strings.Join(baselines, " / ")),
			fmt.Sprintf("在 %s 下完成可复现实验归档并达标：%s", compute, passThreshold),
		}
		if strings.TrimSpace(draft.Deliverable) != "" {
			checks = append(checks, fmt.Sprintf("产出并提交阶段交付物：%s", strings.TrimSpace(draft.Deliverable)))
		}
		if idx == 0 {
			checks = append(checks, "完成首轮 1~3 天小样本快检验证，确认方向可行")
		}
	}

	return &StageAcceptanceCriteriaDTO{
		Baselines:      baselines,
		PrimaryMetrics: metrics,
		Datasets:       datasets,
		ComputeBudget:  compute,
		PassThreshold:  passThreshold,
		CheckItems:     checks,
	}
}

func (p *PlanningManager) GenerateStageDrafts(ctx context.Context, projectID, traceID string, input GenerateStagesInput) ([]PlanningStageDraftDTO, error) {
	userPrompt := strings.TrimSpace(input.Prompt)
	if len([]rune(userPrompt)) > 1500 {
		return nil, BadRequest("规划说明长度不能超过 1500 字")
	}

	pctx, err := p.loadProjectPlanningContext(ctx, projectID, traceID, userPrompt, boolDefault(input.IncludePapers, true), boolDefault(input.IncludeNotes, true))
	if err != nil {
		return nil, err
	}

	hasSelectedTopic := pctx.SelectedCandidate != nil || pctx.Config.MentorMode == "fixed" || strings.TrimSpace(pctx.Project.ResearchQuestion) != ""
	if !input.ForceRegenerate && len(pctx.Stages) == 0 && !hasSelectedTopic {
		var candCount int64
		_ = p.DB.WithContext(ctx).Model(&model.CandidateTopic{}).Where("project_id = ?", projectID).Count(&candCount).Error
		if candCount > 0 {
			return []PlanningStageDraftDTO{}, nil
		}
	}

	drafts, err := p.generateStageDrafts(ctx, projectID, traceID, input, pctx, userPrompt)
	if err != nil {
		return nil, err
	}
	stagesByCode := make(map[string]model.PlanStage, len(pctx.Stages))
	for _, stage := range pctx.Stages {
		if previous, exists := stagesByCode[stage.TaskCode]; !exists || previous.Status != "done" {
			stagesByCode[stage.TaskCode] = stage
		}
	}
	for i := range drafts {
		draft := &drafts[i]
		if len(pctx.Stages) == 0 || input.ResetLocked {
			draft.Status = "pending"
			if i == 0 {
				draft.Status = "in_progress"
			}
		}
		draft.BaseVersion = pctx.ScheduleVersion
		if draft.StageID == "" {
			if stage, ok := stagesByCode[strings.TrimSpace(draft.TaskCode)]; ok {
				draft.StageID = stage.ID
				draft.Deliverables = parseStageDeliverables(projectID, stage.ID, stage.DeliverablesJSON)
				if !input.ResetLocked {
					draft.Status = stage.Status
				}
			}
		}
	}
	return drafts, nil
}

func (p *PlanningManager) generateStageDrafts(ctx context.Context, projectID, traceID string, input GenerateStagesInput, pctx projectPlanningContext, userPrompt string) ([]PlanningStageDraftDTO, error) {
	if strings.TrimSpace(userPrompt) == "" && strings.TrimSpace(input.StagePrompt) != "" {
		userPrompt = strings.TrimSpace(input.StagePrompt)
	}
	if strings.TrimSpace(input.TimePlanNote) == "" && strings.TrimSpace(input.ScheduleNotes) != "" {
		input.TimePlanNote = strings.TrimSpace(input.ScheduleNotes)
	}
	if input.OnlyExisting {
		if len(pctx.Stages) == 0 {
			return []PlanningStageDraftDTO{}, nil
		}
		existingDrafts := buildTemplateStageDrafts(pctx.Project, pctx.Config, pctx.SelectedTitle, pctx.Stages)
		for i := range existingDrafts {
			existingDrafts[i].AISource = "existing"
			existingDrafts[i].ContextSummary = pctx.ContextSummary
			if existingDrafts[i].AcceptanceCriteria == nil {
				existingDrafts[i].AcceptanceCriteria = inheritStageAcceptanceCriteria(existingDrafts[i], pctx, i)
			}
		}
		return existingDrafts, nil
	}

	var parsedStart, parsedEnd time.Time
	hasStart, hasEnd := false, false
	if s := strings.TrimSpace(input.StartDate); s != "" {
		if t, err := time.Parse("2006-01-02", s); err == nil {
			parsedStart, hasStart = t, true
		} else {
			return nil, BadRequest("计划开始日期格式无效，请选择正确的年-月-日")
		}
	}
	if s := strings.TrimSpace(input.TargetDeadline); s != "" {
		if t, err := time.Parse("2006-01-02", s); err == nil {
			parsedEnd, hasEnd = t, true
		} else {
			return nil, BadRequest("目标截止日期格式无效，请选择正确的年-月-日")
		}
	}
	if hasStart && hasEnd && parsedEnd.Before(parsedStart) {
		return nil, BadRequest("目标截止日期不能早于计划开始日期")
	}
	hasTimeConstraint := hasStart || hasEnd || input.WeeklyHours > 0 || strings.TrimSpace(input.TimePlanNote) != ""

	// Fast path for initial page load when the project already has stages and the user didn't request AI regeneration.
	if !input.ForceRegenerate && !input.ResetLocked && userPrompt == "" && !hasTimeConstraint && input.StageCount == 0 && input.TotalWeeks == 0 && len(pctx.Stages) > 0 {
		existingDrafts := buildTemplateStageDrafts(pctx.Project, pctx.Config, pctx.SelectedTitle, pctx.Stages)
		for i := range existingDrafts {
			existingDrafts[i].AISource = "existing"
			existingDrafts[i].ContextSummary = pctx.ContextSummary
			if existingDrafts[i].AcceptanceCriteria == nil {
				existingDrafts[i].AcceptanceCriteria = inheritStageAcceptanceCriteria(existingDrafts[i], pctx, i)
			}
		}
		return existingDrafts, nil
	}
	if p.Cfg.Profile == "production" && !input.ForceRegenerate && !input.ResetLocked && userPrompt == "" && !hasTimeConstraint && input.StageCount == 0 && input.TotalWeeks == 0 {
		return []PlanningStageDraftDTO{}, nil
	}

	totalWeeks := input.TotalWeeks
	if hasStart && hasEnd {
		days := int(parsedEnd.Sub(parsedStart).Hours()/24) + 1
		derivedWeeks := (days + 6) / 7
		if derivedWeeks >= 2 {
			totalWeeks = derivedWeeks
		}
	}
	if totalWeeks <= 0 {
		totalWeeks = 10
	}
	totalWeeks = clampInt(totalWeeks, 2, 52)

	stageCount := input.StageCount
	if stageCount <= 0 {
		stageCount = 4
	}
	stageCount = clampInt(stageCount, 3, 8)

	selectedModel, tier := p.resolveSelectedModel(input.Model, input.ModelPreference)
	timePlanParts := make([]string, 0, 4)
	if strings.TrimSpace(input.StartDate) != "" {
		timePlanParts = append(timePlanParts, "计划起始日期："+strings.TrimSpace(input.StartDate))
	}
	if strings.TrimSpace(input.TargetDeadline) != "" {
		timePlanParts = append(timePlanParts, "目标完成/节点日期："+strings.TrimSpace(input.TargetDeadline))
	}
	if input.WeeklyHours > 0 {
		timePlanParts = append(timePlanParts, fmt.Sprintf("每周可投入科研工时：%d 小时/周", input.WeeklyHours))
	}
	if strings.TrimSpace(input.TimePlanNote) != "" {
		timePlanParts = append(timePlanParts, "额外时间与节奏规划："+strings.TrimSpace(input.TimePlanNote))
	}
	extraReq := userPrompt
	if len(timePlanParts) > 0 {
		if extraReq != "" {
			extraReq = extraReq + "\n时间规划约束：" + strings.Join(timePlanParts, "；")
		} else {
			extraReq = "时间规划约束：" + strings.Join(timePlanParts, "；")
		}
	}
	if extraReq == "" {
		extraReq = "请结合选定研究方向、当前算力/数据集条件、文献与实验笔记，生成循序渐进、可执行、可验收的阶段研究规划。"
	}

	doneByCode := map[string]model.PlanStage{}
	contextForPrompt := pctx.ContextText
	doneRule := "1. 如果上下文中存在状态为 done 的已完成任务，必须原样保留其 task_code、title、week_range 与 status=\"done\"，在其之后继续规划剩余阶段。"
	if input.ResetLocked {
		doneRule = "1. 本次为全新课题方向重置排期，请忽略历史旧阶段，直接围绕当前已选定主线方向从第一阶段（E01）起完整定制全部阶段。"
		if idx := strings.Index(contextForPrompt, "\n【当前已有阶段任务】"); idx >= 0 {
			contextForPrompt = contextForPrompt[:idx]
		}
	} else {
		for _, st := range pctx.Stages {
			if st.Status == "done" {
				doneByCode[st.TaskCode] = st
			}
		}
	}

	quickFirst := boolDefault(input.IncludeQuickValidationPhase, true)
	phaseModeRule := "2. 【已勾选：首阶段设为简单可行性快速验证】第一阶段（E01）必须专门设计为 1~2 周的「简单低成本可行性快速验证」（仅用小样本/最小脚本快速试错验证路线能跑通，明确说明不代表完整研究）；从第二阶段（E02）起正式进入详细、完整的科研研究与全量实验（仅比常规排期顺延一步），且第二阶段及后续阶段必须是对第一阶段快速验证原型的完善、扩展与深度补充，给出详尽的按周进程（work_milestones）与详细工作内容（detailed_work）。"
	if !quickFirst {
		phaseModeRule = "2. 【未勾选首阶段简单快检：直接进入正式详细排期】不要把第一阶段做成简单冒烟测试！请从第一阶段（E01）起直接进入正式、完整、详细的科研排期与全量实验推进，为从 E01 开始的每一个阶段都给出详尽的按周/半周工作进程（work_milestones，不少于3步）与详细实验工作内容（detailed_work）。"
	}

	methodBindingRule := ""
	if strings.TrimSpace(pctx.SelectedMethodTitle) != "" {
		methodBindingRule = fmt.Sprintf("\n- 【已选定具体实现方法限制】：本课题题目已锁定为「%s」，学生已选定采用「%s」来实现该项目（实现路线：%s）。所有阶段的排期必须严格围绕「如何搭建、对比验证并消融这套选定实现方法」来建立，不得偏离该实现方法！", pctx.SelectedTitle, pctx.SelectedMethodTitle, truncateRunes(pctx.SelectedMethodHow, 100))
	}

	hardUserConstraints := ""
	{
		var items []string
		if hasStart && hasEnd {
			items = append(items, fmt.Sprintf("起止日历区间固定为 %s 至 %s（共约 %d 周），请在 stage_label 与 work_milestones 中对齐对应周次与日期节奏", parsedStart.Format("2006-01-02"), parsedEnd.Format("2006-01-02"), totalWeeks))
		} else if hasStart {
			items = append(items, fmt.Sprintf("计划自 %s 启动推进", parsedStart.Format("2006-01-02")))
		} else if hasEnd {
			items = append(items, fmt.Sprintf("全部阶段须在目标截止日期 %s 前完成收敛验收", parsedEnd.Format("2006-01-02")))
		}
		if input.WeeklyHours > 0 {
			items = append(items, fmt.Sprintf("每周可投入科研时长严格按 %d 小时/周评估单阶段工作量，禁止安排超出该工时负荷的任务密度", input.WeeklyHours))
		}
		if strings.TrimSpace(input.TimePlanNote) != "" {
			items = append(items, fmt.Sprintf("必须将学生填写的额外时间节点与分配规划纳入对应阶段里程碑：「%s」", strings.TrimSpace(input.TimePlanNote)))
		}
		if userPrompt != "" {
			items = append(items, fmt.Sprintf("必须落实学生填写的阶段任务具体要求：「%s」", userPrompt))
		}
		if len(items) > 0 {
			hardUserConstraints = "\n- 【学生指定时间与阶段要求硬约束（必须逐条体现在生成结果中）】：" + strings.Join(items, "；")
		}
	}

	llmPrompt := fmt.Sprintf(
		`请严格紧扣以下研究生课题的「科研规划结论（做什么研究、怎么做研究、核心创新点与已核实文献）」，判断完成本课题所需的全部核心工作，并制定 %d 个循序渐进的阶段研究计划（总周期约 %d 周）。
硬性排期限制：
%s
%s%s%s
3. 排期必须严格承接科研规划已明确的主题与创新点，逐阶段回答「对应哪项规划目标（planning_basis）」、「阶段可行性验证/核对方式（quick_validation）」、「按周/半周拆分的细致工作进程（work_milestones，3条具体进程节点）」与「详细工作内容（detailed_work）」。
4. week_range 字段请严格使用“第X—Y周”格式（不要在 week_range 内直接写年份数字），严格仅返回 JSON 数组，每项字段如下：`,
		stageCount, totalWeeks, doneRule, phaseModeRule, methodBindingRule, hardUserConstraints,
	) + fmt.Sprintf(`
[
  {
    "id": "sd-1",
    "stage_label": "第一阶段：简明阶段名（第1—2周）",
    "task_code": "E01",
    "title": "E01 具体任务标题",
    "week_range": "第1—2周",
    "deliverable": "核心交付物（24字以内）",
    "planning_basis": "本阶段对应科研规划中的哪项核心任务或创新验证目标（30-60字）",
    "quick_validation": "本阶段可行性核验与通过判据（40-90字）",
    "work_milestones": [
      "第1周前半：具体推进节点1",
      "第1周后半：具体推进节点2",
      "第2周：具体推进节点3与成果归档"
    ],
    "detailed_work": "详细工作内容：具体技术方法、实验控制变量、评价指标与交付验收标准（60-140字）",
    "acceptance_criteria": {
      "baselines": ["继承选定规划的对照基线"],
      "primary_metrics": ["本阶段主评测与资源指标"],
      "datasets": ["本阶段使用的数据集或子集"],
      "compute_budget": "匹配算力规格（如 RTX 4090 (24GB) × 1）",
      "pass_threshold": "可核查量化验收阈值",
      "check_items": ["验收检查项1", "验收检查项2"]
    },
    "description": "本阶段工作概览摘要（50-100字）",
    "status": "pending"
  }
]
新任务的 status 只能取 in_progress 或 pending。只有上下文中已经完成、且本次保留的历史任务可以标为 done。

%s
【学生个性化规划要求】
%s`,
		contextForPrompt, extraReq,
	)

	raw, modelName, isSimulated, _, _, llmErr := p.callPlanningModel(ctx, projectID, traceID, "planning_stages", selectedModel, tier, llmPrompt)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if llmErr == nil {
		var drafts []PlanningStageDraftDTO
		parsedOK := json.Unmarshal([]byte(extractJSONArray(raw)), &drafts) == nil && len(drafts) > 0
		if !parsedOK {
			var wrapped struct {
				Stages []PlanningStageDraftDTO `json:"stages"`
				Drafts []PlanningStageDraftDTO `json:"drafts"`
				Tasks  []PlanningStageDraftDTO `json:"tasks"`
			}
			if json.Unmarshal([]byte(extractJSONObject(raw)), &wrapped) == nil {
				switch {
				case len(wrapped.Stages) > 0:
					drafts, parsedOK = wrapped.Stages, true
				case len(wrapped.Drafts) > 0:
					drafts, parsedOK = wrapped.Drafts, true
				case len(wrapped.Tasks) > 0:
					drafts, parsedOK = wrapped.Tasks, true
				}
			}
		}
		if parsedOK && len(drafts) > 0 {
			aiSource := "live"
			aiNotice := ""
			if isSimulated {
				aiSource = "simulated"
				aiNotice = "本次由所选 AI 模型模拟接口自动生成。配置外部服务地址和 API Key 后可无缝启用实时生成。"
			}
			cnNums := []string{"一", "二", "三", "四", "五", "六"}
			includedDone := map[string]bool{}
			for i := range drafts {
				drafts[i].StageID = ""
				if strings.TrimSpace(drafts[i].ID) == "" {
					drafts[i].ID = fmt.Sprintf("sd-%d", i+1)
				}
				if strings.TrimSpace(drafts[i].TaskCode) == "" {
					drafts[i].TaskCode = fmt.Sprintf("E%02d", i+1)
				}
				if strings.TrimSpace(drafts[i].WeekRange) == "" {
					drafts[i].WeekRange = fmt.Sprintf("第%d—%d周", i*2+1, i*2+2)
				}
				if !isValidTaskStatus(drafts[i].Status) || drafts[i].Status == "done" {
					drafts[i].Status = "pending"
				}
				if strings.TrimSpace(drafts[i].StageLabel) == "" {
					drafts[i].StageLabel = fmt.Sprintf("第%s阶段：%s（%s）", cnNums[clampInt(i, 0, 5)], drafts[i].Title, drafts[i].WeekRange)
				}
				if !input.ResetLocked {
					if doneTask, ok := doneByCode[drafts[i].TaskCode]; ok {
						drafts[i].Title = doneTask.Title
						drafts[i].WeekRange = doneTask.WeekRange
						drafts[i].Deliverable = doneTask.Deliverable
						drafts[i].Status = "done"
						includedDone[doneTask.TaskCode] = true
					}
				}
				drafts[i].AISource = aiSource
				drafts[i].AIModel = modelName
				drafts[i].AINotice = aiNotice
				drafts[i].ContextSummary = pctx.ContextSummary
			}
			// Prepend any existing done tasks omitted by the model so completed records are never lost unless reset_locked is set.
			if !input.ResetLocked {
				for _, st := range pctx.Stages {
					if st.Status == "done" && !includedDone[st.TaskCode] {
						savedDetail := parseStageDetailMeta(st.DetailJSON)
						locked := PlanningStageDraftDTO{
							ID:                 "sd-done-" + strings.ToLower(st.TaskCode),
							StageLabel:         fmt.Sprintf("已完成阶段：%s（%s）", st.Title, st.WeekRange),
							TaskCode:           st.TaskCode,
							Title:              st.Title,
							WeekRange:          st.WeekRange,
							Description:        fmt.Sprintf("任务 %s：%s（已完成，原始记录已锁定）。", st.TaskCode, st.Deliverable),
							Deliverable:        st.Deliverable,
							PlanningBasis:      savedDetail.PlanningBasis,
							QuickValidation:    savedDetail.QuickValidation,
							WorkMilestones:     savedDetail.WorkMilestones,
							DetailedWork:       savedDetail.DetailedWork,
							AcceptanceCriteria: savedDetail.AcceptanceCriteria,
							Status:             "done",
							AISource:           aiSource,
							AIModel:            modelName,
							AINotice:           aiNotice,
							ContextSummary:     pctx.ContextSummary,
						}
						drafts = append([]PlanningStageDraftDTO{locked}, drafts...)
					}
				}
			}
			innoHint := ""
			if pctx.SelectedCandidate != nil {
				innoHint = parseCandidatePlanMeta(pctx.SelectedCandidate.PlanMetaJSON).InnovationPoint
			} else if pctx.Config.FixedAnalysis != nil && len(pctx.Config.FixedAnalysis.InnovationPoints) > 0 {
				innoHint = pctx.Config.FixedAnalysis.InnovationPoints[0]
			}
			ensureNonOverlappingDraftWeeks(drafts)
			for i := range drafts {
				def := buildDefaultStageDetail(
					drafts[i].TaskCode, drafts[i].Title, drafts[i].WeekRange,
					drafts[i].Deliverable, drafts[i].Description, pctx.SelectedTitle,
					innoHint, pctx.Config.GPUSpec, i,
				)
				if strings.TrimSpace(drafts[i].PlanningBasis) == "" {
					drafts[i].PlanningBasis = def.PlanningBasis
				}
				if strings.TrimSpace(drafts[i].QuickValidation) == "" {
					drafts[i].QuickValidation = def.QuickValidation
				}
				if len(drafts[i].WorkMilestones) == 0 {
					drafts[i].WorkMilestones = def.WorkMilestones
				}
				if strings.TrimSpace(drafts[i].DetailedWork) == "" {
					drafts[i].DetailedWork = def.DetailedWork
				}
				if strings.TrimSpace(drafts[i].Description) == "" {
					drafts[i].Description = drafts[i].DetailedWork
				}
				drafts[i].AcceptanceCriteria = inheritStageAcceptanceCriteria(drafts[i], pctx, i)
			}
			enrichStageDraftsWithScheduleConstraints(drafts, parsedStart, hasStart, parsedEnd, hasEnd, input.WeeklyHours, input.TimePlanNote, userPrompt)
			return drafts, nil
		}
	}
	if p.Cfg.Profile == "production" {
		return nil, UpstreamUnavailable("未能生成阶段计划，请检查模型服务后重试")
	}

	notice := formatFallbackReason(p.Cfg.Router.Mode, llmErr)
	if !input.ForceRegenerate && !input.ResetLocked && userPrompt == "" && !hasTimeConstraint && input.StageCount == 0 && input.TotalWeeks == 0 {
		fallback := buildTemplateStageDrafts(pctx.Project, pctx.Config, pctx.SelectedTitle, pctx.Stages)
		ensureNonOverlappingDraftWeeks(fallback)
		for i := range fallback {
			fallback[i].AISource = "fallback"
			fallback[i].AIModel = "local-template"
			fallback[i].AINotice = notice
			fallback[i].ContextSummary = pctx.ContextSummary
			fallback[i].AcceptanceCriteria = inheritStageAcceptanceCriteria(fallback[i], pctx, i)
		}
		return fallback, nil
	}
	customFallback := buildCustomizedFallbackStageDrafts(pctx, input, notice)
	ensureNonOverlappingDraftWeeks(customFallback)
	enrichStageDraftsWithScheduleConstraints(customFallback, parsedStart, hasStart, parsedEnd, hasEnd, input.WeeklyHours, input.TimePlanNote, userPrompt)
	return customFallback, nil
}

func enrichStageDraftsWithScheduleConstraints(
	drafts []PlanningStageDraftDTO,
	startDate time.Time,
	hasStart bool,
	endDate time.Time,
	hasEnd bool,
	weeklyHours int,
	timePlanNote string,
	stagePrompt string,
) {
	if len(drafts) == 0 {
		return
	}
	noteTrim := strings.TrimSpace(timePlanNote)
	promptTrim := strings.TrimSpace(stagePrompt)
	for i := range drafts {
		if drafts[i].Status == "done" {
			continue
		}
		matches := draftWeekNumRe.FindAllString(drafts[i].WeekRange, 2)
		startW, endW := i*2+1, i*2+2
		if len(matches) >= 1 {
			if v, err := strconv.Atoi(matches[0]); err == nil && v >= 1 {
				startW, endW = v, v
			}
		}
		if len(matches) >= 2 {
			if v, err := strconv.Atoi(matches[1]); err == nil && v >= startW {
				endW = v
			}
		}
		if hasStart {
			st := startDate.AddDate(0, 0, (startW-1)*7)
			ed := startDate.AddDate(0, 0, endW*7-1)
			if hasEnd && i == len(drafts)-1 {
				ed = endDate
			} else if hasEnd && ed.After(endDate) {
				ed = endDate
			}
			calSpan := fmt.Sprintf("%s ~ %s", st.Format("2006-01-02"), ed.Format("2006-01-02"))
			if !strings.Contains(drafts[i].StageLabel, "~") && !strings.Contains(drafts[i].StageLabel, st.Format("2006-01-02")) {
				drafts[i].StageLabel = fmt.Sprintf("%s · %s", drafts[i].StageLabel, calSpan)
			}
			if !strings.Contains(drafts[i].PlanningBasis, calSpan) {
				drafts[i].PlanningBasis = strings.TrimSpace(drafts[i].PlanningBasis) + fmt.Sprintf("（排期区间：%s）", calSpan)
			}
		} else if hasEnd && i == len(drafts)-1 {
			deadlineNote := fmt.Sprintf("目标截止：%s", endDate.Format("2006-01-02"))
			if !strings.Contains(drafts[i].PlanningBasis, endDate.Format("2006-01-02")) {
				drafts[i].PlanningBasis = strings.TrimSpace(drafts[i].PlanningBasis) + fmt.Sprintf("（%s）", deadlineNote)
			}
		}
		if weeklyHours > 0 && !strings.Contains(drafts[i].PlanningBasis, "小时") {
			drafts[i].PlanningBasis = strings.TrimSpace(drafts[i].PlanningBasis) + fmt.Sprintf("（每周投入约 %d 小时）", weeklyHours)
		}
		if weeklyHours > 0 && !strings.Contains(drafts[i].DetailedWork, "小时") {
			spanWeeks := max(1, endW-startW+1)
			drafts[i].DetailedWork = strings.TrimSpace(drafts[i].DetailedWork) + fmt.Sprintf("（按每周 %d 小时投入测算，本阶段约 %d 学时科研工作量）", weeklyHours, weeklyHours*spanWeeks)
		}
		if noteTrim != "" && i == len(drafts)-1 && !strings.Contains(drafts[i].DetailedWork, noteTrim) && !strings.Contains(strings.Join(drafts[i].WorkMilestones, " "), noteTrim) {
			drafts[i].WorkMilestones = append(drafts[i].WorkMilestones, "时间节点协同："+noteTrim)
		}
		if promptTrim != "" && i == 0 && !strings.Contains(drafts[i].PlanningBasis, promptTrim) && !strings.Contains(drafts[i].DetailedWork, promptTrim) {
			drafts[i].PlanningBasis = strings.TrimSpace(drafts[i].PlanningBasis) + " · 落实阶段要求：" + truncateRunes(promptTrim, 80)
		}
		drafts[i].Description = drafts[i].DetailedWork
	}
}

var draftWeekNumRe = regexp.MustCompile(`\d+`)

// ensureNonOverlappingDraftWeeks enforces sequential, non-overlapping week ranges across dependent stages
// and removes legacy "开题节点" suffixes so week ranges stay cleanly selectable as start/end weeks.
func ensureNonOverlappingDraftWeeks(drafts []PlanningStageDraftDTO) {
	prevEnd := 0
	for i := range drafts {
		oldWR := strings.TrimSpace(drafts[i].WeekRange)
		cleanWR := strings.ReplaceAll(oldWR, "·开题节点", "")
		cleanWR = strings.ReplaceAll(cleanWR, "开题节点", "")
		matches := draftWeekNumRe.FindAllString(cleanWR, 2)
		startW, endW := 0, 0
		if len(matches) >= 1 {
			startW, _ = strconv.Atoi(matches[0])
			endW = startW
		}
		if len(matches) >= 2 {
			endW, _ = strconv.Atoi(matches[1])
		}
		if startW < 1 {
			startW = prevEnd + 1
			endW = startW + 1
		}
		if endW < startW {
			endW = startW
		}
		if drafts[i].Status == "done" {
			if endW > prevEnd {
				prevEnd = endW
			}
		} else {
			span := endW - startW + 1
			if span < 1 {
				span = 2
			}
			if startW <= prevEnd {
				startW = prevEnd + 1
				endW = startW + span - 1
			}
			prevEnd = endW
		}
		var formatted string
		if startW == endW {
			formatted = fmt.Sprintf("第%d周", startW)
		} else {
			formatted = fmt.Sprintf("第%d—%d周", startW, endW)
		}
		drafts[i].WeekRange = formatted
		if oldWR != "" && oldWR != formatted && strings.Contains(drafts[i].StageLabel, oldWR) {
			drafts[i].StageLabel = strings.ReplaceAll(drafts[i].StageLabel, oldWR, formatted)
		}
	}
}

// SeedInitialCandidates persists optional AI-ideated candidate topics inside the project creation transaction.
func SeedInitialCandidates(tx *gorm.DB, projectID string, cfg PlanningConfigDTO, items []CreateCandidateInput) error {
	if len(items) == 0 || cfg.MentorMode == "scoped" {
		return nil
	}
	existing := make([]model.CandidateTopic, 0, len(items))
	for _, item := range items {
		title := strings.TrimSpace(item.Title)
		if title == "" {
			continue
		}
		sourceTag := strings.TrimSpace(item.SourceTag)
		if sourceTag == "" {
			sourceTag = "AI 课题构思"
		}
		reason := strings.TrimSpace(item.Reason)
		if reason == "" {
			reason = "课题初始化自动生成的候选研究方向。"
		}
		gateStatus, scoreFeas := evaluateCandidateGate(title, reason, cfg)
		sm, si := heuristicCandidateScores(title, reason)
		rec := model.CandidateTopic{
			ID:               "c-" + model.ID()[:10],
			ProjectID:        projectID,
			Code:             nextCandidateCode(existing),
			Title:            title,
			SourceTag:        sourceTag,
			Reason:           reason,
			GateStatus:       gateStatus,
			ScoreMeaning:     floatPtr(sm),
			ScoreInnovation:  floatPtr(si),
			ScoreFeasibility: scoreFeas,
			IsSelected:       false,
		}
		if err := tx.Create(&rec).Error; err != nil {
			return err
		}
		existing = append(existing, rec)
	}
	return nil
}
