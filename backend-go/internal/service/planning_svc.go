package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"researchai/internal/config"
	"researchai/internal/model"
)

type DatasetItem struct {
	Name   string `json:"name"`
	Status string `json:"status"` // "ready" | "pending"
}

type MissingInfoItem struct {
	Field    string `json:"field"`
	Label    string `json:"label"`
	Hint     string `json:"hint"`
	Required bool   `json:"required"`
}

type PlanningConfigDTO struct {
	ProjectID         string                    `json:"project_id"`
	MentorMode        string                    `json:"mentor_mode"`
	MentorTopicDetail string                    `json:"mentor_topic_detail"`
	Keywords          string                    `json:"keywords"`
	ProposalDeadline  string                    `json:"proposal_deadline"`
	MidtermDeadline   string                    `json:"midterm_deadline"`
	ThesisDeadline    string                    `json:"thesis_deadline"`
	DegreeReq         string                    `json:"degree_req"`
	GPUSpec           string                    `json:"gpu_spec"`
	WeeklyHours       int                       `json:"weekly_hours"`
	Datasets          []DatasetItem             `json:"datasets"`
	CareerGoal        string                    `json:"career_goal"`
	SkillFocus        string                    `json:"skill_focus"`
	FixedAnalysis     *FixedTopicAnalysisDTO    `json:"fixed_analysis,omitempty"`
	LiteratureGuard   *LiteratureGuardReportDTO `json:"literature_guard,omitempty"`
	MissingFields     []MissingInfoItem         `json:"missing_fields"`
}

type ManualSelectedTopicInput struct {
	CandidateID            string   `json:"candidate_id,omitempty"`
	Title                  string   `json:"title"`
	ResearchQuestion       string   `json:"research_question,omitempty"`
	WhatToResearch         string   `json:"what_to_research,omitempty"`
	HowToResearch          string   `json:"how_to_research,omitempty"`
	InnovationPoint        string   `json:"innovation_point,omitempty"`
	FeasibilityRationale   string   `json:"feasibility_rationale,omitempty"`
	BaselineMethods        []string `json:"baseline_methods,omitempty"`
	PrimaryMetrics         []string `json:"primary_metrics,omitempty"`
	RequiredDatasets       []string `json:"required_datasets,omitempty"`
	RequiredCompute        string   `json:"required_compute,omitempty"`
	QuickCheckPassCriteria string   `json:"quick_check_pass_criteria,omitempty"`
	FocusMode              string   `json:"focus_mode,omitempty"`
}

type UpdatePlanningConfigInput struct {
	MentorMode          *string                   `json:"mentor_mode"`
	MentorTopicDetail   *string                   `json:"mentor_topic_detail"`
	Keywords            *string                   `json:"keywords"`
	ClearOldCandidates  bool                      `json:"clear_old_candidates"`
	ProposalDeadline    *string                   `json:"proposal_deadline"`
	MidtermDeadline     *string                   `json:"midterm_deadline"`
	ThesisDeadline      *string                   `json:"thesis_deadline"`
	DegreeReq           *string                   `json:"degree_req"`
	GPUSpec             *string                   `json:"gpu_spec"`
	WeeklyHours         *int                      `json:"weekly_hours"`
	Datasets            *[]DatasetItem            `json:"datasets"`
	CareerGoal          *string                   `json:"career_goal"`
	SkillFocus          *string                   `json:"skill_focus"`
	FixedAnalysis       *FixedTopicAnalysisDTO    `json:"fixed_analysis,omitempty"`
	ManualSelectedTopic *ManualSelectedTopicInput `json:"manual_selected_topic,omitempty"`
}

type CandidateTopicDTO struct {
	ID                       string                     `json:"id"`
	Code                     string                     `json:"code"`
	Title                    string                     `json:"title"`
	SourceTag                string                     `json:"source_tag"`
	Reason                   string                     `json:"reason"`
	GateStatus               string                     `json:"gate_status"`
	GateReason               string                     `json:"gate_reason,omitempty"`
	Selectable               bool                       `json:"selectable"`
	ScoreMeaning             *float64                   `json:"score_meaning"`
	ScoreInnovation          *float64                   `json:"score_innovation"`
	ScoreFeasibility         *float64                   `json:"score_feasibility"`
	CompositeScore           *float64                   `json:"composite_score"`
	IsSelected               bool                       `json:"is_selected"`
	CandidateKind            string                     `json:"candidate_kind,omitempty"`
	LockedTopicTitle         string                     `json:"locked_topic_title,omitempty"`
	FocusMode                string                     `json:"focus_mode,omitempty"`
	PendingReview            bool                       `json:"pending_review,omitempty"`
	ScopeBasis               string                     `json:"scope_basis,omitempty"`
	WhatToResearch           string                     `json:"what_to_research,omitempty"`
	HowToResearch            string                     `json:"how_to_research,omitempty"`
	InnovationPoint          string                     `json:"innovation_point,omitempty"`
	FeasibilityRationale     string                     `json:"feasibility_rationale,omitempty"`
	DerivedFromGap           string                     `json:"derived_from_gap,omitempty"`
	QuickCheckHint           string                     `json:"quick_check_hint,omitempty"`
	BaselineMethods          []string                   `json:"baseline_methods,omitempty"`
	PrimaryMetrics           []string                   `json:"primary_metrics,omitempty"`
	RequiredDatasets         []string                   `json:"required_datasets,omitempty"`
	RequiredCompute          string                     `json:"required_compute,omitempty"`
	QuickCheckPassCriteria   string                     `json:"quick_check_pass_criteria,omitempty"`
	VerifiedRefs             []string                   `json:"verified_refs,omitempty"`
	EvidenceLinks            []EvidenceLinkDTO          `json:"evidence_links,omitempty"`
	SuggestedScoreMeaning    *float64                   `json:"suggested_score_meaning"`
	SuggestedScoreInnovation *float64                   `json:"suggested_score_innovation"`
	ScoreAdjustments         []CandidateScoreAdjustment `json:"score_adjustments,omitempty"`
}

type CreateCandidateInput struct {
	Title                  string   `json:"title"`
	SourceTag              string   `json:"source_tag"`
	Reason                 string   `json:"reason"`
	FocusMode              string   `json:"focus_mode"`
	CandidateKind          string   `json:"candidate_kind,omitempty"`
	LockedTopicTitle       string   `json:"locked_topic_title,omitempty"`
	SkipAIScoring          bool     `json:"skip_ai_scoring,omitempty"`
	AutoSelect             bool     `json:"auto_select,omitempty"`
	WhatToResearch         string   `json:"what_to_research,omitempty"`
	HowToResearch          string   `json:"how_to_research,omitempty"`
	InnovationPoint        string   `json:"innovation_point,omitempty"`
	FeasibilityRationale   string   `json:"feasibility_rationale,omitempty"`
	BaselineMethods        []string `json:"baseline_methods,omitempty"`
	PrimaryMetrics         []string `json:"primary_metrics,omitempty"`
	RequiredDatasets       []string `json:"required_datasets,omitempty"`
	RequiredCompute        string   `json:"required_compute,omitempty"`
	QuickCheckPassCriteria string   `json:"quick_check_pass_criteria,omitempty"`
}

type SelectCandidateInput struct {
	SubQuestion    string `json:"sub_question"`
	SelectAsMethod bool   `json:"select_as_method,omitempty"`
}

type SelectCandidateResult struct {
	SelectedCandidateID string `json:"selected_candidate_id"`
	ResearchQuestion    string `json:"research_question"`
}

type UnselectCandidateResult struct {
	UnselectedCandidateID string `json:"unselected_candidate_id"`
	ResearchQuestion      string `json:"research_question"`
	ClearedStageCount     int    `json:"cleared_stage_count"`
	ScheduleVersion       string `json:"schedule_version"`
}

type PlanningStageDraftDTO struct {
	ID                 string                      `json:"id"`
	StageID            string                      `json:"stage_id,omitempty"`
	BaseVersion        string                      `json:"base_version,omitempty"`
	StageLabel         string                      `json:"stage_label"`
	TaskCode           string                      `json:"task_code"`
	Title              string                      `json:"title"`
	WeekRange          string                      `json:"week_range"`
	Description        string                      `json:"description"`
	Deliverable        string                      `json:"deliverable,omitempty"`
	PlanningBasis      string                      `json:"planning_basis,omitempty"`
	QuickValidation    string                      `json:"quick_validation,omitempty"`
	WorkMilestones     []string                    `json:"work_milestones,omitempty"`
	DetailedWork       string                      `json:"detailed_work,omitempty"`
	AcceptanceCriteria *StageAcceptanceCriteriaDTO `json:"acceptance_criteria,omitempty"`
	Status             string                      `json:"status"`
	Deliverables       []StageDeliverableDTO       `json:"deliverables,omitempty"`
	AISource           string                      `json:"ai_source,omitempty"`
	AIModel            string                      `json:"ai_model,omitempty"`
	AINotice           string                      `json:"ai_notice,omitempty"`
	ContextSummary     string                      `json:"context_summary,omitempty"`
}

type ConfirmStagesInput struct {
	BaseVersion   string                  `json:"base_version"`
	ResetLocked   bool                    `json:"reset_locked,omitempty"`
	ReplaceStages bool                    `json:"replace_stages,omitempty"`
	Stages        []PlanningStageDraftDTO `json:"stages"`
}

type ConfirmStagesResult struct {
	VersionTag string `json:"version_tag"`
	Count      int    `json:"count"`
}

type PlanningManager struct {
	DB        *gorm.DB
	Cfg       config.Config
	Model     ModelRouter
	Retrieval RetrievalService
}

var _ CandidateService = (*PlanningManager)(nil)

func NewPlanningManager(db *gorm.DB, cfg config.Config, m ModelRouter) *PlanningManager {
	return &PlanningManager{DB: db, Cfg: cfg, Model: m}
}

func isValidMentorMode(mode string) bool {
	switch mode {
	case "fixed", "multiple", "scoped", "open":
		return true
	default:
		return false
	}
}

func strVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func intVal(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func floatPtr(v float64) *float64 {
	return &v
}

func roundTo(v float64, decimals int) float64 {
	pow := math.Pow(10, float64(decimals))
	return math.Round(v*pow) / pow
}

// ComputeCompositeScore implements Doc 03 §2.4 weighted scoring (scale 0..5, 2 decimal places).
func ComputeCompositeScore(gateStatus string, meaning, innovation, feasibility *float64, mode string) *float64 {
	if gateStatus != "ready" || meaning == nil || innovation == nil || feasibility == nil {
		return nil
	}
	var raw float64
	if mode == "academic" {
		raw = 0.35*(*meaning) + 0.40*(*innovation) + 0.25*(*feasibility)
	} else {
		raw = 0.25*(*meaning) + 0.25*(*innovation) + 0.50*(*feasibility)
	}
	val := roundTo(raw, 2)
	return &val
}

func parseDatasets(raw string) []DatasetItem {
	items := []DatasetItem{}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &items)
	}
	if items == nil {
		return []DatasetItem{}
	}
	return items
}

func computeMissingPlanningFields(dto PlanningConfigDTO) []MissingInfoItem {
	items := []MissingInfoItem{}
	detail := strings.TrimSpace(dto.MentorTopicDetail)
	switch dto.MentorMode {
	case "fixed":
		if detail == "" {
			items = append(items, MissingInfoItem{
				Field:    "mentor_topic_detail",
				Label:    "老师指定的课题名称与具体要求",
				Hint:     "当前为「已指定课题」模式，请补全老师给定的具体课题名称、背景或指标要求，以便 AI 直接分析如何实现与研究意义。",
				Required: true,
			})
		}
	case "scoped":
		if detail == "" {
			items = append(items, MissingInfoItem{
				Field:    "mentor_topic_detail",
				Label:    "老师划定的研究方向范围与边界",
				Hint:     "请补充老师划定的领域范围、技术边界或指定场景，AI 推荐研究方向时将严格遵循该范围。",
				Required: true,
			})
		}
	case "multiple":
		if detail == "" {
			items = append(items, MissingInfoItem{
				Field:    "mentor_topic_detail",
				Label:    "老师提供的多个备选方向说明",
				Hint:     "可补充填写老师给出的备选方向或倾向说明，便于结合文献与笔记对比打分。",
				Required: false,
			})
		}
	}
	if dto.MentorMode != "fixed" && strings.TrimSpace(dto.Keywords) == "" {
		items = append(items, MissingInfoItem{
			Field:    "keywords",
			Label:    "研究关键词 / 关注切入点",
			Hint:     "补充 2~5 个关键词（如轻量化重排、少样本分割），有助于更精准结合文献与研究笔记推荐方向。",
			Required: false,
		})
	}
	if strings.TrimSpace(dto.GPUSpec) == "" {
		items = append(items, MissingInfoItem{
			Field:    "gpu_spec",
			Label:    "实验算力规格",
			Hint:     "补充显卡配置以准确评估实现路径与条件可行性分。",
			Required: false,
		})
	}
	return items
}

func toPlanningConfigDTO(row model.PlanningConfig) PlanningConfigDTO {
	var fixedAnalysis *FixedTopicAnalysisDTO
	if strings.TrimSpace(row.FixedAnalysisJSON) != "" {
		var parsed FixedTopicAnalysisDTO
		if json.Unmarshal([]byte(row.FixedAnalysisJSON), &parsed) == nil && parsed.SpecifiedTopic != "" {
			fixedAnalysis = &parsed
		}
	}
	dto := PlanningConfigDTO{
		ProjectID:         row.ProjectID,
		MentorMode:        row.MentorMode,
		MentorTopicDetail: row.MentorTopicDetail,
		Keywords:          row.Keywords,
		ProposalDeadline:  strVal(row.ProposalDeadline),
		MidtermDeadline:   strVal(row.MidtermDeadline),
		ThesisDeadline:    strVal(row.ThesisDeadline),
		DegreeReq:         row.DegreeReq,
		GPUSpec:           row.GPUSpec,
		WeeklyHours:       intVal(row.WeeklyHours),
		Datasets:          parseDatasets(row.DatasetsJSON),
		CareerGoal:        row.CareerGoal,
		SkillFocus:        row.SkillFocus,
		FixedAnalysis:     fixedAnalysis,
		LiteratureGuard:   parseLiteratureGuardReport(row.LiteratureGuardJSON),
	}
	dto.MissingFields = computeMissingPlanningFields(dto)
	return dto
}

func (p *PlanningManager) ensureConfig(tx *gorm.DB, projectID string) (model.PlanningConfig, error) {
	var cfg model.PlanningConfig
	err := tx.Where("project_id = ?", projectID).Take(&cfg).Error
	if err == nil {
		return cfg, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, err
	}
	var proj model.Project
	if err := tx.Where("id = ?", projectID).Take(&proj).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return cfg, NotFound("课题不存在")
		}
		return cfg, err
	}
	mode := proj.MentorMode
	if !isValidMentorMode(mode) {
		mode = "open"
	}
	defaultHours := 20
	cfg = model.PlanningConfig{
		ID:           "config-" + projectID,
		ProjectID:    projectID,
		MentorMode:   mode,
		GPUSpec:      proj.GPUSpec,
		WeeklyHours:  &defaultHours,
		DatasetsJSON: "[]",
		CareerGoal:   proj.CareerGoal,
	}
	if err := tx.Create(&cfg).Error; err != nil {
		return cfg, err
	}
	return cfg, nil
}

func (p *PlanningManager) GetConfig(ctx context.Context, projectID string) (PlanningConfigDTO, error) {
	row, err := p.ensureConfig(p.DB.WithContext(ctx), projectID)
	if err != nil {
		return PlanningConfigDTO{}, err
	}
	return toPlanningConfigDTO(row), nil
}

func hasHighClusterGPU(gpuSpec string) bool {
	lower := strings.ToLower(gpuSpec)
	for _, kw := range []string{"a100", "h100", "h800", "a800", "8张", "8×", "8x", "4×a", "4xa", "集群"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func requiresClusterGPU(text string) bool {
	lower := strings.ToLower(text)
	for _, kw := range []string{"多张高端算力卡", "8张", "a100", "h100", "大规模多智能体", "强化学习重排序训练", "多卡集群", "超出当前设备"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func matchesPendingDataset(text string, datasets []DatasetItem) bool {
	lower := strings.ToLower(text)
	for _, ds := range datasets {
		if ds.Status != "pending" {
			continue
		}
		name := strings.TrimSpace(ds.Name)
		if name != "" && strings.Contains(text, name) {
			return true
		}
		// Match core domain keyword (e.g. "私有病历语料")
		if strings.Contains(name, "私有") && strings.Contains(text, "私有") {
			return true
		}
	}
	for _, kw := range []string{"许可尚未获批", "授权尚未获批", "待确认授权", "数据授权待核实"} {
		if strings.Contains(lower, kw) {
			// Only block if there is still a pending dataset or no ready dataset matches
			hasPending := false
			for _, ds := range datasets {
				if ds.Status == "pending" {
					hasPending = true
					break
				}
			}
			if hasPending || len(datasets) == 0 {
				return true
			}
		}
	}
	return false
}

// InferDefaultFocusMode determines the default candidate orientation ("academic" vs "job")
// from the student's configured personal career/development goal unless explicitly overridden.
func InferDefaultFocusMode(careerGoal string) string {
	lower := strings.ToLower(strings.TrimSpace(careerGoal))
	if lower == "" {
		return "job"
	}
	for _, kw := range []string{
		"读博", "博士", "升学", "深造", "保研", "考研", "直博", "硕博",
		"学术", "高校", "教职", "科研院所", "研究员", "理论研究", "phd", "doctoral", "academic",
	} {
		if strings.Contains(lower, kw) {
			return "academic"
		}
	}
	return "job"
}

func computeCandidateSpecificFeasibility(title, reason, howTo string, cfg PlanningConfigDTO) float64 {
	score := 3.65
	gpu := strings.ToLower(cfg.GPUSpec)
	switch {
	case hasHighClusterGPU(cfg.GPUSpec):
		score += 0.55
	case strings.Contains(gpu, "4090") || strings.Contains(gpu, "3090") || strings.Contains(gpu, "4080") || strings.Contains(gpu, "24gb"):
		score += 0.35
	case strings.Contains(gpu, "16gb") || strings.Contains(gpu, "4070") || strings.Contains(gpu, "4060") || strings.Contains(gpu, "t4"):
		score += 0.15
	case gpu != "":
		score += 0.10
	}
	switch {
	case cfg.WeeklyHours >= 25:
		score += 0.30
	case cfg.WeeklyHours >= 18:
		score += 0.22
	case cfg.WeeklyHours >= 12:
		score += 0.10
	case cfg.WeeklyHours > 0 && cfg.WeeklyHours < 10:
		score -= 0.25
	}
	readyCount := 0
	combined := strings.ToLower(title + " " + reason + " " + howTo)
	matchedReadyDS := false
	for _, ds := range cfg.Datasets {
		if ds.Status == "ready" {
			readyCount++
			dsName := strings.ToLower(strings.TrimSpace(ds.Name))
			if dsName != "" && strings.Contains(combined, dsName) {
				matchedReadyDS = true
			}
		}
	}
	if readyCount >= 2 {
		score += 0.22
	} else if readyCount == 1 {
		score += 0.14
	} else {
		score -= 0.25
	}
	if matchedReadyDS {
		score += 0.10
	}
	if cfg.ProposalDeadline != "" {
		if dl, err := time.Parse("2006-01-02", cfg.ProposalDeadline); err == nil {
			days := time.Until(dl).Hours() / 24
			if days >= 60 {
				score += 0.12
			} else if days < 20 {
				score -= 0.35
			}
		}
	}

	// Candidate-specific execution complexity & resource fit analysis
	for _, lightKw := range []string{"轻量", "门控", "裁剪", "剪枝", "缓存", "半精度", "fp16", "8-bit", "评测流水线", "评测基准", "规则兜底", "少样本"} {
		if strings.Contains(combined, lightKw) {
			score += 0.11
		}
	}
	for _, heavyKw := range []string{"跨场景", "跨域", "分布偏移", "对抗", "不确定性", "信息瓶颈", "多智能体", "强化学习", "全链路", "重新预训练"} {
		if strings.Contains(combined, heavyKw) {
			score -= 0.14
		}
	}

	if score > 4.9 {
		score = 4.9
	}
	if score < 2.6 {
		score = 2.6
	}
	return roundTo(score, 1)
}

func computeFeasibilityByRules(cfg PlanningConfigDTO) float64 {
	return computeCandidateSpecificFeasibility("", "", "", cfg)
}

func evaluateCandidateGate(title, reason string, cfg PlanningConfigDTO) (string, *float64) {
	combined := title + " " + reason
	if requiresClusterGPU(combined) && !hasHighClusterGPU(cfg.GPUSpec) {
		return "over_budget", floatPtr(1.5)
	}
	if matchesPendingDataset(combined, cfg.Datasets) {
		return "data_pending", nil
	}
	return "ready", floatPtr(computeCandidateSpecificFeasibility(title, reason, "", cfg))
}

func candidateGateReason(c model.CandidateTopic, cfg PlanningConfigDTO) string {
	switch c.GateStatus {
	case "data_pending":
		if strings.TrimSpace(c.Reason) != "" {
			return c.Reason
		}
		return "相关数据集授权尚未获批，暂不能作为主线开题。"
	case "over_budget":
		if strings.TrimSpace(cfg.GPUSpec) != "" {
			return fmt.Sprintf("算力需求超出当前 %s 硬件或时间预算。", cfg.GPUSpec)
		}
		return "算力或周期需求超出当前硬件与时间预算。"
	default:
		return ""
	}
}

func toCandidateDTO(c model.CandidateTopic, cfg PlanningConfigDTO, mode string) CandidateTopicDTO {
	history := candidateScoreHistory(c)
	meaning, innovation := c.ScoreMeaning, c.ScoreInnovation
	if len(history) > 0 {
		latest := history[len(history)-1]
		meaning, innovation = latest.ScoreMeaning, latest.ScoreInnovation
	}
	planMeta := parseCandidatePlanMeta(c.PlanMetaJSON)
	if strings.TrimSpace(planMeta.WhatToResearch) == "" && c.GateStatus == "ready" {
		gpu := strings.TrimSpace(cfg.GPUSpec)
		if gpu == "" {
			gpu = "当前实验设备"
		}
		planMeta.WhatToResearch = fmt.Sprintf("围绕「%s」，针对现有文献在受限资源与复杂样本下的性能退化边界开展定向验证。", c.Title)
		planMeta.HowToResearch = fmt.Sprintf("优先对齐课题文献库基线与评价口径，在 %s 条件下实施模块化改进与单变量对照实验。", gpu)
		if strings.TrimSpace(c.Reason) != "" {
			planMeta.InnovationPoint = c.Reason
		}
	}
	if strings.TrimSpace(planMeta.FeasibilityRationale) == "" && c.GateStatus == "ready" {
		gpu := strings.TrimSpace(cfg.GPUSpec)
		if gpu == "" {
			gpu = "当前单卡实验设备"
		}
		planMeta.FeasibilityRationale = fmt.Sprintf("基线方法与评测数据集公开可复现，计算开销适配 %s；即使主模块初期增益有限，也可通过单变量阈值回退与难例分层消融稳定产出有效结论，不会因硬件或数据卡壳而失败。", gpu)
	}
	candKind := strings.TrimSpace(planMeta.CandidateKind)
	if candKind != "method" {
		candKind = "topic"
	}
	return CandidateTopicDTO{
		ID:                       c.ID,
		Code:                     c.Code,
		Title:                    c.Title,
		SourceTag:                c.SourceTag,
		Reason:                   c.Reason,
		GateStatus:               c.GateStatus,
		GateReason:               candidateGateReason(c, cfg),
		Selectable:               c.GateStatus == "ready" && c.PendingScope == "",
		ScoreMeaning:             meaning,
		ScoreInnovation:          innovation,
		ScoreFeasibility:         c.ScoreFeasibility,
		CompositeScore:           ComputeCompositeScore(c.GateStatus, meaning, innovation, c.ScoreFeasibility, mode),
		IsSelected:               c.IsSelected,
		CandidateKind:            candKind,
		LockedTopicTitle:         planMeta.LockedTopicTitle,
		FocusMode:                c.FocusMode,
		PendingReview:            c.PendingScope != "",
		ScopeBasis:               c.ScopeBasis,
		WhatToResearch:           planMeta.WhatToResearch,
		HowToResearch:            planMeta.HowToResearch,
		InnovationPoint:          planMeta.InnovationPoint,
		FeasibilityRationale:     planMeta.FeasibilityRationale,
		DerivedFromGap:           planMeta.DerivedFromGap,
		QuickCheckHint:           planMeta.QuickCheckHint,
		BaselineMethods:          planMeta.BaselineMethods,
		PrimaryMetrics:           planMeta.PrimaryMetrics,
		RequiredDatasets:         planMeta.RequiredDatasets,
		RequiredCompute:          planMeta.RequiredCompute,
		QuickCheckPassCriteria:   planMeta.QuickCheckPassCriteria,
		VerifiedRefs:             planMeta.VerifiedRefs,
		EvidenceLinks:            planMeta.EvidenceLinks,
		SuggestedScoreMeaning:    c.ScoreMeaning,
		SuggestedScoreInnovation: c.ScoreInnovation,
		ScoreAdjustments:         history,
	}
}

func (p *PlanningManager) UpdateConfig(ctx context.Context, projectID string, input UpdatePlanningConfigInput) (PlanningConfigDTO, error) {
	if input.MentorMode != nil && !isValidMentorMode(*input.MentorMode) {
		return PlanningConfigDTO{}, BadRequest("无效的导师选题模式 mentor_mode")
	}
	if input.WeeklyHours != nil && (*input.WeeklyHours < 0 || *input.WeeklyHours > 168) {
		return PlanningConfigDTO{}, BadRequest("每周投入小时数须在 0 到 168 之间")
	}
	if input.Datasets != nil {
		for _, ds := range *input.Datasets {
			if strings.TrimSpace(ds.Name) == "" {
				return PlanningConfigDTO{}, BadRequest("数据集名称不能为空")
			}
			if ds.Status != "ready" && ds.Status != "pending" {
				return PlanningConfigDTO{}, BadRequest("数据集状态仅支持 ready 或 pending")
			}
		}
	}

	var out PlanningConfigDTO
	err := p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		row, err := p.ensureConfig(tx, projectID)
		if err != nil {
			return err
		}

		cfgUpdates := map[string]any{}
		projUpdates := map[string]any{}
		resourcesChanged := false

		if input.MentorMode != nil {
			row.MentorMode = *input.MentorMode
			cfgUpdates["mentor_mode"] = row.MentorMode
			projUpdates["mentor_mode"] = row.MentorMode
		}
		if input.ProposalDeadline != nil {
			v := strings.TrimSpace(*input.ProposalDeadline)
			row.ProposalDeadline = &v
			cfgUpdates["proposal_deadline"] = v
			resourcesChanged = true
		}
		if input.MidtermDeadline != nil {
			v := strings.TrimSpace(*input.MidtermDeadline)
			row.MidtermDeadline = &v
			cfgUpdates["midterm_deadline"] = v
		}
		if input.ThesisDeadline != nil {
			v := strings.TrimSpace(*input.ThesisDeadline)
			row.ThesisDeadline = &v
			cfgUpdates["thesis_deadline"] = v
		}
		if input.DegreeReq != nil {
			row.DegreeReq = strings.TrimSpace(*input.DegreeReq)
			cfgUpdates["degree_req"] = row.DegreeReq
		}
		if input.GPUSpec != nil {
			row.GPUSpec = strings.TrimSpace(*input.GPUSpec)
			cfgUpdates["gpu_spec"] = row.GPUSpec
			projUpdates["gpu_spec"] = row.GPUSpec
			resourcesChanged = true
		}
		if input.WeeklyHours != nil {
			v := *input.WeeklyHours
			row.WeeklyHours = &v
			cfgUpdates["weekly_hours"] = v
			resourcesChanged = true
		}
		if input.Datasets != nil {
			clean := make([]DatasetItem, 0, len(*input.Datasets))
			for _, ds := range *input.Datasets {
				clean = append(clean, DatasetItem{
					Name:   strings.TrimSpace(ds.Name),
					Status: ds.Status,
				})
			}
			raw, err := json.Marshal(clean)
			if err != nil {
				return err
			}
			row.DatasetsJSON = string(raw)
			cfgUpdates["datasets_json"] = row.DatasetsJSON
			resourcesChanged = true
		}
		if input.CareerGoal != nil {
			row.CareerGoal = strings.TrimSpace(*input.CareerGoal)
			cfgUpdates["career_goal"] = row.CareerGoal
			projUpdates["career_goal"] = row.CareerGoal
		}
		if input.SkillFocus != nil {
			row.SkillFocus = strings.TrimSpace(*input.SkillFocus)
			cfgUpdates["skill_focus"] = row.SkillFocus
		}
		if input.MentorTopicDetail != nil {
			row.MentorTopicDetail = strings.TrimSpace(*input.MentorTopicDetail)
			cfgUpdates["mentor_topic_detail"] = row.MentorTopicDetail
		}
		if input.Keywords != nil {
			row.Keywords = strings.TrimSpace(*input.Keywords)
			cfgUpdates["keywords"] = row.Keywords
		}
		if input.FixedAnalysis != nil {
			fa := *input.FixedAnalysis
			fa.SpecifiedTopic = strings.TrimSpace(fa.SpecifiedTopic)
			if fa.SpecifiedTopic == "" {
				fa.SpecifiedTopic = strings.TrimSpace(row.MentorTopicDetail)
			}
			if fa.SpecifiedTopic == "" {
				return BadRequest("请先填写已指定的课题名称")
			}
			fa.RefinedQuestion = strings.TrimSpace(fa.RefinedQuestion)
			if fa.RefinedQuestion == "" {
				fa.RefinedQuestion = fa.SpecifiedTopic
			}
			if strings.TrimSpace(fa.ModelUsed) == "" {
				fa.ModelUsed = "人工录入"
			}
			fa.UpdatedAt = model.Now()
			rawFA, err := json.Marshal(fa)
			if err != nil {
				return err
			}
			row.FixedAnalysisJSON = string(rawFA)
			cfgUpdates["fixed_analysis_json"] = row.FixedAnalysisJSON
			if strings.TrimSpace(row.MentorTopicDetail) == "" {
				row.MentorTopicDetail = fa.SpecifiedTopic
				cfgUpdates["mentor_topic_detail"] = row.MentorTopicDetail
			}
			projUpdates["research_question"] = fa.RefinedQuestion
		}
		if input.ManualSelectedTopic != nil {
			mt := *input.ManualSelectedTopic
			mt.Title = strings.TrimSpace(mt.Title)
			if mt.Title == "" {
				return BadRequest("已选定课题名称不能为空")
			}
			rq := strings.TrimSpace(mt.ResearchQuestion)
			if rq == "" {
				rq = mt.Title
			}
			var prevProj model.Project
			_ = tx.Where("id = ?", projectID).Take(&prevProj).Error
			projUpdates["research_question"] = rq
			row.LiteratureGuardJSON = appendTopicChangeToGuardJSON(row.LiteratureGuardJSON, TopicChangeItemDTO{
				ID:            "tc-" + model.ID()[:8],
				ProjectID:     projectID,
				ProjectName:   prevProj.Name,
				Action:        "manual_updated",
				PreviousTitle: strings.TrimSpace(prevProj.ResearchQuestion),
				CurrentTitle:  mt.Title,
				Detail:        rq,
				ChangedAt:     model.Now(),
			})
			cfgUpdates["literature_guard_json"] = row.LiteratureGuardJSON
		}

		if len(cfgUpdates) > 0 {
			if err := tx.Model(&model.PlanningConfig{}).
				Where("project_id = ?", projectID).
				Updates(cfgUpdates).Error; err != nil {
				return err
			}
		}
		if len(projUpdates) > 0 {
			if err := tx.Table("projects").
				Where("id = ?", projectID).
				Updates(projUpdates).Error; err != nil {
				return err
			}
		}

		out = toPlanningConfigDTO(row)

		if input.ManualSelectedTopic != nil || input.FixedAnalysis != nil {
			mt := ManualSelectedTopicInput{}
			if input.ManualSelectedTopic != nil {
				mt = *input.ManualSelectedTopic
			} else if input.FixedAnalysis != nil {
				fa := *input.FixedAnalysis
				topicTitle := strings.TrimSpace(fa.SpecifiedTopic)
				if topicTitle == "" {
					topicTitle = row.MentorTopicDetail
				}
				stepMethods := make([]string, 0, len(fa.ImplementationSteps))
				metrics := []string{}
				datasets := []string{}
				for _, st := range fa.ImplementationSteps {
					if strings.TrimSpace(st.StepTitle) != "" || strings.TrimSpace(st.Method) != "" {
						stepMethods = append(stepMethods, strings.TrimSpace(st.StepTitle+"："+st.Method))
					}
					if strings.TrimSpace(st.Metrics) != "" {
						metrics = append(metrics, strings.TrimSpace(st.Metrics))
					}
					if strings.TrimSpace(st.DatasetPlan) != "" {
						datasets = append(datasets, strings.TrimSpace(st.DatasetPlan))
					}
				}
				mt = ManualSelectedTopicInput{
					Title:            topicTitle,
					ResearchQuestion: strings.TrimSpace(fa.RefinedQuestion),
					WhatToResearch:   strings.TrimSpace(fa.WhatToResearch + " " + fa.AcademicSignificance),
					HowToResearch:    strings.TrimSpace(strings.Join(stepMethods, "；")),
					BaselineMethods:  []string{"课题指定对照基线"},
					PrimaryMetrics:   metrics,
					RequiredDatasets: datasets,
					RequiredCompute:  out.GPUSpec,
				}
			}
			title := strings.TrimSpace(mt.Title)
			if title != "" {
				if err := tx.Model(&model.CandidateTopic{}).
					Where("project_id = ?", projectID).
					Update("is_selected", false).Error; err != nil {
					return err
				}
				var target model.CandidateTopic
				found := false
				if strings.TrimSpace(mt.CandidateID) != "" {
					if err := tx.Where("project_id = ? AND id = ?", projectID, strings.TrimSpace(mt.CandidateID)).Take(&target).Error; err == nil {
						found = true
					}
				}
				if !found {
					if err := tx.Where("project_id = ? AND source_tag IN ?", projectID, []string{"手动录入已定课题", "手动指定课题方案"}).Order("id DESC").Take(&target).Error; err == nil {
						found = true
					}
				}
				existingMeta := parseCandidatePlanMeta(target.PlanMetaJSON)
				if strings.TrimSpace(mt.WhatToResearch) != "" {
					existingMeta.WhatToResearch = strings.TrimSpace(mt.WhatToResearch)
				}
				if strings.TrimSpace(mt.HowToResearch) != "" {
					existingMeta.HowToResearch = strings.TrimSpace(mt.HowToResearch)
				}
				if strings.TrimSpace(mt.InnovationPoint) != "" {
					existingMeta.InnovationPoint = strings.TrimSpace(mt.InnovationPoint)
				}
				if strings.TrimSpace(mt.FeasibilityRationale) != "" {
					existingMeta.FeasibilityRationale = strings.TrimSpace(mt.FeasibilityRationale)
				}
				if len(mt.BaselineMethods) > 0 {
					existingMeta.BaselineMethods = mt.BaselineMethods
				}
				if len(mt.PrimaryMetrics) > 0 {
					existingMeta.PrimaryMetrics = mt.PrimaryMetrics
				}
				if len(mt.RequiredDatasets) > 0 {
					existingMeta.RequiredDatasets = mt.RequiredDatasets
				}
				if strings.TrimSpace(mt.RequiredCompute) != "" {
					existingMeta.RequiredCompute = strings.TrimSpace(mt.RequiredCompute)
				} else if existingMeta.RequiredCompute == "" {
					existingMeta.RequiredCompute = out.GPUSpec
				}
				if strings.TrimSpace(mt.QuickCheckPassCriteria) != "" {
					existingMeta.QuickCheckPassCriteria = strings.TrimSpace(mt.QuickCheckPassCriteria)
					existingMeta.QuickCheckHint = strings.TrimSpace(mt.QuickCheckPassCriteria)
				}
				reason := existingMeta.WhatToResearch
				if reason == "" {
					reason = "由用户手动录入并锁定的既定课题方案。"
				}
				meaning, innov := heuristicCandidateScores(title, reason)
				feas := 4.5
				metaJSON := encodeCandidatePlanMeta(existingMeta)
				focusMode := strings.TrimSpace(mt.FocusMode)
				if focusMode != "academic" && focusMode != "job" {
					focusMode = ""
				}
				if found {
					updates := map[string]any{
						"title":             title,
						"reason":            reason,
						"gate_status":       "ready",
						"is_selected":       true,
						"pending_scope":     "",
						"plan_meta_json":    metaJSON,
						"score_feasibility": feas,
					}
					if focusMode != "" {
						updates["focus_mode"] = focusMode
					}
					if err := tx.Model(&model.CandidateTopic{}).Where("project_id = ? AND id = ?", projectID, target.ID).Updates(updates).Error; err != nil {
						return err
					}
				} else {
					var existing []model.CandidateTopic
					_ = tx.Scopes(model.ScopeByProject(projectID)).Find(&existing).Error
					tag := "手动录入已定课题"
					if input.FixedAnalysis != nil && input.ManualSelectedTopic == nil {
						tag = "手动指定课题方案"
					}
					created := model.CandidateTopic{
						ID:               "c-" + model.ID()[:10],
						ProjectID:        projectID,
						Code:             nextCandidateCode(existing),
						Title:            title,
						SourceTag:        tag,
						Reason:           reason,
						GateStatus:       "ready",
						ScoreMeaning:     floatPtr(meaning),
						ScoreInnovation:  floatPtr(innov),
						ScoreFeasibility: floatPtr(feas),
						IsSelected:       true,
						FocusMode:        focusMode,
						PlanMetaJSON:     metaJSON,
					}
					if err := tx.Create(&created).Error; err != nil {
						return err
					}
				}
			}
		}

		if input.ClearOldCandidates {
			if err := tx.Where("project_id = ?", projectID).Delete(&model.CandidateTopic{}).Error; err != nil {
				return err
			}
			return nil
		}

		if resourcesChanged {
			var candidates []model.CandidateTopic
			if err := tx.Scopes(model.ScopeByProject(projectID)).Find(&candidates).Error; err != nil {
				return err
			}
			for _, c := range candidates {
				gate, feasibility := evaluateCandidateGate(c.Title, c.Reason, out)
				// A previously selected direction stays selected when its prerequisites change.
				if c.IsSelected && gate != "ready" {
					continue
				}
				if err := tx.Model(&model.CandidateTopic{}).
					Where("project_id = ? AND id = ?", projectID, c.ID).
					Updates(map[string]any{"gate_status": gate, "score_feasibility": feasibility}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	return out, err
}

func (p *PlanningManager) ListCandidates(ctx context.Context, projectID, mode string) ([]CandidateTopicDTO, error) {
	return p.listCandidates(ctx, projectID, mode, false)
}

func (p *PlanningManager) ListPendingCandidates(ctx context.Context, projectID, mode string) ([]CandidateTopicDTO, error) {
	return p.listCandidates(ctx, projectID, mode, true)
}

func (p *PlanningManager) listCandidates(ctx context.Context, projectID, mode string, pending bool) ([]CandidateTopicDTO, error) {
	cfg, err := p.GetConfig(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if mode == "" {
		mode = InferDefaultFocusMode(cfg.CareerGoal)
	}
	if mode != "job" && mode != "academic" {
		return nil, BadRequest("mode 参数仅支持 job 或 academic")
	}
	scope := ""
	if pending {
		if cfg.MentorMode != "scoped" || cfg.MentorTopicDetail == "" {
			return []CandidateTopicDTO{}, nil
		}
		scope = cfg.MentorTopicDetail
	}
	var rows []model.CandidateTopic
	if err := p.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("pending_scope = ? AND (focus_mode = '' OR focus_mode = ?)", scope, mode).
		Find(&rows).Error; err != nil {
		return nil, err
	}

	list := make([]CandidateTopicDTO, 0, len(rows))
	for _, r := range rows {
		list = append(list, toCandidateDTO(r, cfg, mode))
	}

	sort.SliceStable(list, func(i, j int) bool {
		si, sj := -1.0, -1.0
		if list[i].CompositeScore != nil {
			si = *list[i].CompositeScore
		}
		if list[j].CompositeScore != nil {
			sj = *list[j].CompositeScore
		}
		if si != sj {
			return si > sj
		}
		if list[i].Code != list[j].Code {
			return list[i].Code < list[j].Code
		}
		return list[i].ID < list[j].ID
	})
	return list, nil
}

var candidateCodeNumRe = regexp.MustCompile(`\d+`)

func nextCandidateCode(existing []model.CandidateTopic) string {
	maxNum := len(existing)
	for _, c := range existing {
		if m := candidateCodeNumRe.FindString(c.Code); m != "" {
			if n, err := strconv.Atoi(m); err == nil && n > maxNum {
				maxNum = n
			}
		}
	}
	return fmt.Sprintf("候选 %02d", maxNum+1)
}

func extractBalancedJSON(raw string, openCh, closeCh byte) string {
	trimmed := strings.TrimSpace(raw)
	if idx := strings.Index(trimmed, "```"); idx >= 0 {
		trimmed = trimmed[idx+3:]
		if nl := strings.IndexByte(trimmed, '\n'); nl >= 0 && nl < 20 {
			trimmed = trimmed[nl+1:]
		}
		if endFence := strings.LastIndex(trimmed, "```"); endFence >= 0 {
			trimmed = trimmed[:endFence]
		}
		trimmed = strings.TrimSpace(trimmed)
	}
	for start := 0; start < len(trimmed); start++ {
		if trimmed[start] != openCh {
			continue
		}
		depth := 0
		inStr := false
		escaped := false
		for i := start; i < len(trimmed); i++ {
			ch := trimmed[i]
			if escaped {
				escaped = false
				continue
			}
			if inStr {
				if ch == '\\' {
					escaped = true
				} else if ch == '"' {
					inStr = false
				}
				continue
			}
			if ch == '"' {
				inStr = true
				continue
			}
			if ch == openCh {
				depth++
			} else if ch == closeCh {
				depth--
				if depth == 0 {
					cand := trimmed[start : i+1]
					if json.Valid([]byte(cand)) {
						return cand
					}
					break
				}
			}
		}
	}
	return trimmed
}

func extractJSONObject(raw string) string {
	if balanced := extractBalancedJSON(raw, '{', '}'); strings.HasPrefix(strings.TrimSpace(balanced), "{") {
		return balanced
	}
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start >= 0 && end > start {
		return raw[start : end+1]
	}
	return raw
}

func extractJSONArray(raw string) string {
	if balanced := extractBalancedJSON(raw, '[', ']'); strings.HasPrefix(strings.TrimSpace(balanced), "[") {
		return balanced
	}
	start := strings.Index(raw, "[")
	end := strings.LastIndex(raw, "]")
	if start >= 0 && end > start {
		return raw[start : end+1]
	}
	return raw
}

func (p *PlanningManager) callReasoningJSON(ctx context.Context, projectID, traceID, scene, prompt string) (string, error) {
	raw, _, _, _, err := p.callPlanningLLM(ctx, projectID, traceID, scene, "reasoning", prompt)
	return raw, err
}

func analyzeCandidateActualScores(
	title, reason, whatTo, howTo, focusMode string,
	cfg PlanningConfigDTO,
	paperCount, noteCount int,
	llmMeaning, llmInnovation, llmFeasibility float64,
) (float64, float64, *float64, string) {
	combined := title + " " + reason + " " + whatTo + " " + howTo
	lower := strings.ToLower(combined)

	gateStatus, ruleFeasPtr := evaluateCandidateGate(title, reason+" "+howTo, cfg)

	// 1. Dynamic Meaning / Goal Fit Score based on actual project constraints & track
	meaning := 3.75
	if detail := strings.TrimSpace(cfg.MentorTopicDetail); detail != "" {
		hitTokens := 0
		for _, tok := range strings.FieldsFunc(detail, func(r rune) bool {
			return r == ' ' || r == ',' || r == '，' || r == '、' || r == '；' || r == '。' || r == '·'
		}) {
			t := strings.TrimSpace(tok)
			if len([]rune(t)) >= 2 && strings.Contains(combined, t) {
				hitTokens++
			}
		}
		if hitTokens >= 2 {
			meaning += 0.35
		} else if hitTokens == 1 {
			meaning += 0.20
		}
	}
	if kws := strings.TrimSpace(cfg.Keywords); kws != "" {
		kwHits := 0
		for _, kw := range strings.FieldsFunc(kws, func(r rune) bool {
			return r == ',' || r == '，' || r == '、' || r == ';' || r == '；' || r == ' '
		}) {
			k := strings.TrimSpace(kw)
			if k != "" && strings.Contains(lower, strings.ToLower(k)) {
				kwHits++
			}
		}
		if kwHits >= 2 {
			meaning += 0.28
		} else if kwHits == 1 {
			meaning += 0.15
		}
	}
	if focusMode == "academic" {
		for _, akw := range []string{"机理", "理论", "因果", "泛化", "假设", "显著性", "消融", "边界", "表征", "不确定性", "信息瓶颈"} {
			if strings.Contains(lower, akw) {
				meaning += 0.09
			}
		}
	} else {
		for _, jkw := range []string{"低延迟", "延迟", "吞吐", "显存", "部署", "轻量化", "流水线", "工程", "压测", "兜底", "服务"} {
			if strings.Contains(lower, jkw) {
				meaning += 0.09
			}
		}
	}
	if strings.Contains(combined, "%") || strings.Contains(lower, "ms") || strings.Contains(lower, "gb") {
		meaning += 0.10
	}

	// 2. Dynamic Innovation / Method Advantage Score based on mechanism novelty & literature grounding
	innovation := 3.65
	for _, ikw := range []string{"自适应", "动态", "门控", "蒸馏", "因果", "解耦", "不确定性", "信息瓶颈", "先验", "跨粒度", "两阶段", "分级路由", "单变量"} {
		if strings.Contains(lower, ikw) {
			innovation += 0.11
		}
	}
	if paperCount >= 3 {
		innovation += 0.15
	} else if paperCount >= 1 {
		innovation += 0.08
	}
	if noteCount >= 1 {
		innovation += 0.07
	}
	if strings.Contains(combined, "[论文") || strings.Contains(combined, "EXT-") {
		innovation += 0.12
	}
	// Pure engineering benchmark/wrapper naturally has higher feasibility & meaning than theoretical novelty
	if strings.Contains(combined, "评测流水线") || strings.Contains(combined, "接口封装") || strings.Contains(combined, "规则兜底") {
		innovation -= 0.18
	}

	meaning = mathClampFloat(meaning, 3.2, 4.9)
	innovation = mathClampFloat(innovation, 3.1, 4.9)

	if llmMeaning >= 1.0 && llmMeaning <= 5.0 {
		meaning = mathClampFloat(0.55*meaning+0.45*llmMeaning, 3.0, 5.0)
	}
	if llmInnovation >= 1.0 && llmInnovation <= 5.0 {
		innovation = mathClampFloat(0.55*innovation+0.45*llmInnovation, 3.0, 5.0)
	}

	var finalFeas *float64
	if gateStatus == "ready" && ruleFeasPtr != nil {
		f := computeCandidateSpecificFeasibility(title, reason, howTo, cfg)
		if llmFeasibility >= 1.0 && llmFeasibility <= 5.0 {
			f = mathClampFloat(0.60*f+0.40*llmFeasibility, 2.6, 5.0)
		}
		finalFeas = floatPtr(roundTo(f, 1))
	} else {
		finalFeas = ruleFeasPtr
	}

	return roundTo(meaning, 1), roundTo(innovation, 1), finalFeas, gateStatus
}

func mathClampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func heuristicCandidateScores(title, reason string) (float64, float64) {
	sm, si, _, _ := analyzeCandidateActualScores(title, reason, "", "", "job", PlanningConfigDTO{}, 0, 0, 0, 0, 0)
	return sm, si
}

func (p *PlanningManager) CreateCandidate(ctx context.Context, projectID, traceID string, input CreateCandidateInput) (CandidateTopicDTO, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return CandidateTopicDTO{}, BadRequest("候选研究问题标题不能为空")
	}
	if len([]rune(title)) > 300 {
		return CandidateTopicDTO{}, BadRequest("候选标题长度不能超过 300 字")
	}
	sourceTag := strings.TrimSpace(input.SourceTag)
	if sourceTag == "" {
		sourceTag = "学生自拟候选"
	}
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		reason = "结合课题条件与文献差异生成，待三维比选后决定是否纳入主线。"
	}
	focusMode := strings.TrimSpace(input.FocusMode)
	if focusMode != "" && focusMode != "job" && focusMode != "academic" {
		return CandidateTopicDTO{}, BadRequest("focus_mode 仅支持 job 或 academic")
	}

	cfg, err := p.GetConfig(ctx, projectID)
	if err != nil {
		return CandidateTopicDTO{}, err
	}

	scoreMeaning, scoreInnovation := heuristicCandidateScores(title, reason)

	// Optional reasoning-tier suggestion when live LLM mode is enabled (unless explicitly skipped).
	if !input.SkipAIScoring && p.Cfg.Router.Mode == "live" && p.Model != nil {
		prompt := fmt.Sprintf(
			"你是研究生科研选题评审助手。请针对以下候选研究问题给出 1.0~5.0 的研究意义分(score_meaning)、改进空间分(score_innovation)及一句话理由(reason)，仅返回 JSON：{\"score_meaning\":4.4,\"score_innovation\":4.3,\"reason\":\"...\"}\n课题算力：%s\n个人目标：%s\n候选题目：%s\n来源说明：%s",
			cfg.GPUSpec, cfg.CareerGoal, title, reason,
		)
		if raw, llmErr := p.callReasoningJSON(ctx, projectID, traceID, "planning_score", prompt); llmErr == nil {
			var parsed struct {
				ScoreMeaning    float64 `json:"score_meaning"`
				ScoreInnovation float64 `json:"score_innovation"`
				Reason          string  `json:"reason"`
			}
			if json.Unmarshal([]byte(extractJSONObject(raw)), &parsed) == nil {
				if parsed.ScoreMeaning >= 1.0 && parsed.ScoreMeaning <= 5.0 {
					scoreMeaning = roundTo(parsed.ScoreMeaning, 1)
				}
				if parsed.ScoreInnovation >= 1.0 && parsed.ScoreInnovation <= 5.0 {
					scoreInnovation = roundTo(parsed.ScoreInnovation, 1)
				}
				if strings.TrimSpace(input.Reason) == "" && strings.TrimSpace(parsed.Reason) != "" {
					reason = strings.TrimSpace(parsed.Reason)
				}
			}
		}
	}

	var created model.CandidateTopic
	err = p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		current, err := p.ensureConfig(tx, projectID)
		if err != nil {
			return err
		}
		cfg = toPlanningConfigDTO(current)
		gateStatus, scoreFeas := evaluateCandidateGate(title, reason, cfg)
		var existing []model.CandidateTopic
		if err := tx.Scopes(model.ScopeByProject(projectID)).Find(&existing).Error; err != nil {
			return err
		}
		meta := CandidatePlanMeta{
			CandidateKind:          strings.TrimSpace(input.CandidateKind),
			LockedTopicTitle:       strings.TrimSpace(input.LockedTopicTitle),
			WhatToResearch:         strings.TrimSpace(input.WhatToResearch),
			HowToResearch:          strings.TrimSpace(input.HowToResearch),
			InnovationPoint:        strings.TrimSpace(input.InnovationPoint),
			FeasibilityRationale:   strings.TrimSpace(input.FeasibilityRationale),
			BaselineMethods:        input.BaselineMethods,
			PrimaryMetrics:         input.PrimaryMetrics,
			RequiredDatasets:       input.RequiredDatasets,
			RequiredCompute:        strings.TrimSpace(input.RequiredCompute),
			QuickCheckPassCriteria: strings.TrimSpace(input.QuickCheckPassCriteria),
			QuickCheckHint:         strings.TrimSpace(input.QuickCheckPassCriteria),
		}
		autoSelect := input.AutoSelect && gateStatus == "ready"
		if autoSelect {
			if err := tx.Model(&model.CandidateTopic{}).Where("project_id = ?", projectID).Update("is_selected", false).Error; err != nil {
				return err
			}
			if err := tx.Table("projects").Where("id = ?", projectID).Update("research_question", title).Error; err != nil {
				return err
			}
		}
		created = model.CandidateTopic{
			ID:               "c-" + model.ID()[:10],
			ProjectID:        projectID,
			Code:             nextCandidateCode(existing),
			Title:            title,
			SourceTag:        sourceTag,
			Reason:           reason,
			GateStatus:       gateStatus,
			ScoreMeaning:     floatPtr(scoreMeaning),
			ScoreInnovation:  floatPtr(scoreInnovation),
			ScoreFeasibility: scoreFeas,
			IsSelected:       autoSelect,
			FocusMode:        focusMode,
			PlanMetaJSON:     encodeCandidatePlanMeta(meta),
		}
		return tx.Create(&created).Error
	})
	if err != nil {
		return CandidateTopicDTO{}, err
	}
	evalMode := "job"
	if focusMode == "academic" {
		evalMode = "academic"
	}
	return toCandidateDTO(created, cfg, evalMode), nil
}

func (p *PlanningManager) DeleteCandidate(ctx context.Context, projectID, candidateID string) error {
	return p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		if _, err := readCandidate(tx, projectID, candidateID); err != nil {
			return err
		}
		return tx.Where("project_id = ? AND id = ?", projectID, candidateID).Delete(&model.CandidateTopic{}).Error
	})
}

// CreateFromCompare satisfies service.CandidateService for literature multi-paper compare integration.
func (p *PlanningManager) CreateFromCompare(ctx context.Context, projectID, title string) (string, error) {
	created, err := p.CreateCandidate(ctx, projectID, "", CreateCandidateInput{
		Title:     title,
		SourceTag: "多篇文献对比衍生",
		Reason:    "基于多篇文献实验条件差异提炼，待科研规划三维比选。",
	})
	if err != nil {
		return "", err
	}
	return created.ID, nil
}

var (
	qaInlineCiteRe   = regexp.MustCompile(`\[\[(?:paper|exp):[^|\]]+\|([^\]]+)\]\]`)
	qaHeadingCleanRe = regexp.MustCompile(`(?m)^#{1,6}\s*`)
	qaQuestionTrimRe = regexp.MustCompile(`^(请问|请帮我分析|帮我分析|请分析|如何|怎么|怎样|能否|能不能|结合[^，,：:]*[，,：:])\s*`)
)

func cleanQAMarkdownText(raw string) string {
	cleaned := qaInlineCiteRe.ReplaceAllString(raw, "[$1]")
	cleaned = qaHeadingCleanRe.ReplaceAllString(cleaned, "")
	cleaned = strings.ReplaceAll(cleaned, "**", "")
	cleaned = strings.ReplaceAll(cleaned, "`", "")
	lines := strings.Split(cleaned, "\n")
	kept := make([]string, 0, len(lines))
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t != "" {
			kept = append(kept, t)
		}
	}
	return strings.Join(kept, " ")
}

func deriveQAIdeaTitle(question, cleanedAnswer string, isFixed bool) string {
	q := strings.Join(strings.Fields(strings.TrimSpace(question)), " ")
	q = strings.TrimRight(q, "？?。！!；; ")
	q = strings.TrimSpace(qaQuestionTrimRe.ReplaceAllString(q, ""))
	if q != "" {
		base := truncateRunes(q, 56)
		if isFixed && !strings.Contains(base, "方法") && !strings.Contains(base, "方案") && !strings.Contains(base, "策略") && !strings.Contains(base, "机制") {
			return base + " · 实现方案"
		}
		return base
	}
	ans := strings.TrimSpace(cleanedAnswer)
	if ans == "" {
		return ""
	}
	for _, sep := range []string{"。", "；", "\n", "：", ":"} {
		if idx := strings.Index(ans, sep); idx > 12 {
			ans = strings.TrimSpace(ans[:idx])
			break
		}
	}
	base := truncateRunes(ans, 56)
	if isFixed && !strings.Contains(base, "方法") && !strings.Contains(base, "方案") {
		return base + " · 实现方案"
	}
	return base
}

func mergeKeywordCSV(existing, incoming string) string {
	seen := map[string]bool{}
	merged := []string{}
	add := func(raw string) {
		for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == '，' || r == '、' || r == ';' || r == '；'
		}) {
			kw := strings.TrimSpace(part)
			if kw == "" {
				continue
			}
			key := strings.ToLower(kw)
			if !seen[key] {
				seen[key] = true
				merged = append(merged, kw)
			}
		}
	}
	add(existing)
	add(incoming)
	return strings.Join(merged, "，")
}

func extractVerifiedQAEVIDENCE(ctx context.Context, db *gorm.DB, projectID, rawCitations string) ([]string, []EvidenceLinkDTO, []string) {
	var citations []struct {
		Kind       string `json:"kind"`
		TargetID   string `json:"target_id"`
		Label      string `json:"label"`
		PageNo     int    `json:"page_no"`
		VersionTag string `json:"version_tag"`
		Excerpt    string `json:"excerpt"`
		Verified   bool   `json:"verified"`
	}
	_ = json.Unmarshal([]byte(rawCitations), &citations)
	paperIDs := make([]string, 0, len(citations))
	expLabels := []string{}
	seenExp := map[string]bool{}
	for _, c := range citations {
		if c.Kind == "paper" && c.Verified && c.PageNo > 0 && c.TargetID != "" {
			paperIDs = append(paperIDs, c.TargetID)
		} else if c.Kind == "experiment" && c.Verified {
			lbl := strings.TrimSpace(c.Label)
			if lbl != "" && !seenExp[lbl] {
				seenExp[lbl] = true
				expLabels = append(expLabels, lbl)
			}
		}
	}
	if len(paperIDs) == 0 {
		return nil, nil, expLabels
	}
	var papers []model.Paper
	_ = activeProjectPapers(db.WithContext(ctx), projectID).
		Where("id IN ?", paperIDs).
		Select("id, code, title").
		Find(&papers).Error
	paperByID := make(map[string]model.Paper, len(papers))
	for _, p := range papers {
		paperByID[p.ID] = p
	}
	verifiedRefs := []string{}
	evidenceLinks := []EvidenceLinkDTO{}
	seenRef := map[string]bool{}
	for _, c := range citations {
		if c.Kind != "paper" || !c.Verified || c.PageNo <= 0 {
			continue
		}
		paper, ok := paperByID[c.TargetID]
		if !ok {
			continue
		}
		ref := fmt.Sprintf("%s p.%d", paper.Code, c.PageNo)
		if seenRef[ref] {
			continue
		}
		seenRef[ref] = true
		verifiedRefs = append(verifiedRefs, ref)
		excerpt := strings.TrimSpace(c.Excerpt)
		if excerpt == "" {
			var pg model.PaperPage
			if db.WithContext(ctx).Where("project_id = ? AND paper_id = ? AND page_no = ?", projectID, paper.ID, c.PageNo).Take(&pg).Error == nil {
				excerpt = truncateRunes(strings.TrimSpace(pg.Content), 180)
			}
		}
		evidenceLinks = append(evidenceLinks, EvidenceLinkDTO{
			RefID:       paper.Code,
			PaperID:     paper.ID,
			Title:       firstNonEmptyStr(paper.Title, paper.Code),
			PageNo:      c.PageNo,
			Excerpt:     excerpt,
			WhyRelevant: "源自科研问答核验原文证据",
			SourceType:  "library",
			Verified:    true,
		})
	}
	return verifiedRefs, evidenceLinks, expLabels
}

// ImportIdeaFromQA converts a completed QA answer or a student's QA-sparked idea directly into Research Planning.
func (p *PlanningManager) ImportIdeaFromQA(ctx context.Context, projectID, traceID string, input QAPlanningIdeaInput) (QAPlanningIdeaResult, error) {
	_ = traceID
	focusMode := strings.TrimSpace(input.FocusMode)
	if focusMode != "" && focusMode != "job" && focusMode != "academic" {
		return QAPlanningIdeaResult{}, BadRequest("focus_mode 仅支持 job 或 academic")
	}

	msgID := strings.TrimSpace(input.MessageID)
	var question, cleanedAnswer string
	var verifiedRefs []string
	var evidenceLinks []EvidenceLinkDTO
	var expLabels []string

	if msgID != "" {
		answer, q, err := readCompletedQATurn(ctx, p.DB, projectID, msgID)
		if err != nil {
			return QAPlanningIdeaResult{}, err
		}
		question = strings.TrimSpace(q)
		cleanedAnswer = cleanQAMarkdownText(answer.Content)
		verifiedRefs, evidenceLinks, expLabels = extractVerifiedQAEVIDENCE(ctx, p.DB, projectID, answer.CitationsJSON)
	}

	rawIdea := cleanQAMarkdownText(strings.TrimSpace(input.IdeaSummary))
	if rawIdea == "" {
		rawIdea = cleanedAnswer
	}

	var created model.CandidateTopic
	var cfgDTO PlanningConfigDTO
	var evalMode string

	err := p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		cfgRow, err := p.ensureConfig(tx, projectID)
		if err != nil {
			return err
		}
		if incomingKW := strings.TrimSpace(input.Keywords); incomingKW != "" {
			mergedKW := mergeKeywordCSV(cfgRow.Keywords, incomingKW)
			if mergedKW != cfgRow.Keywords {
				cfgRow.Keywords = mergedKW
				if err := tx.Model(&model.PlanningConfig{}).
					Where("project_id = ?", projectID).
					Update("keywords", mergedKW).Error; err != nil {
					return err
				}
			}
		}
		cfgDTO = toPlanningConfigDTO(cfgRow)

		var proj model.Project
		if err := tx.Where("id = ?", projectID).Take(&proj).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NotFound("课题不存在")
			}
			return err
		}

		isFixed := cfgDTO.MentorMode == "fixed"
		title := strings.TrimSpace(input.Title)
		if title == "" {
			title = deriveQAIdeaTitle(question, rawIdea, isFixed)
		}
		if title == "" && rawIdea == "" {
			return BadRequest("请提供问答消息 ID 或要转入科研规划的想法标题与思路")
		}
		if title == "" {
			title = deriveQAIdeaTitle("", rawIdea, isFixed)
		}
		if len([]rune(title)) > 300 {
			title = truncateRunes(title, 300)
		}

		evalMode = focusMode
		if evalMode == "" {
			evalMode = InferDefaultFocusMode(cfgDTO.CareerGoal)
		}

		candidateKind := "topic"
		lockedTopic := ""
		sourceTag := "科研问答灵感转入"
		if isFixed {
			candidateKind = "method"
			sourceTag = "科研问答好想法 · 实现方法"
			lockedTopic = firstNonEmptyStr(cfgDTO.MentorTopicDetail, proj.ResearchQuestion, proj.Name)
		}

		whatTo := strings.TrimSpace(input.WhatToResearch)
		if whatTo == "" {
			if isFixed {
				whatTo = fmt.Sprintf("围绕既定课题「%s」，针对问答探讨的核心问题（%s）设计可验证实现方法。",
					lockedTopic, truncateRunes(firstNonEmptyStr(question, title), 100))
			} else {
				whatTo = fmt.Sprintf("基于科研问答灵感（%s），聚焦验证「%s」在当前课题场景下的有效性与边界。",
					truncateRunes(firstNonEmptyStr(question, title), 80), title)
			}
		}

		gpuLabel := firstNonEmptyStr(cfgDTO.GPUSpec, "当前单卡实验设备")
		howTo := strings.TrimSpace(input.HowToResearch)
		if howTo == "" {
			howTo = truncateRunes(firstNonEmptyStr(
				rawIdea,
				fmt.Sprintf("结合科研问答结论与课题现有基线，在 %s 条件下实施单变量对照与消融验证。", gpuLabel),
			), 280)
		}

		innovation := strings.TrimSpace(input.InnovationPoint)
		if innovation == "" {
			refSummary := "课题现有文献与实验结论"
			if len(verifiedRefs) > 0 {
				refSummary = strings.Join(verifiedRefs, "、")
			}
			innovation = truncateRunes(fmt.Sprintf("源自科研问答针对 %s 的交叉推理，形成低试错成本且可直接衔接阶段排期的改进方案。", refSummary), 200)
		}

		hours := cfgDTO.WeeklyHours
		if hours <= 0 {
			hours = 20
		}
		feasRationale := strings.TrimSpace(input.FeasibilityRationale)
		if feasRationale == "" {
			feasRationale = fmt.Sprintf("该思路直接建立在本课题科研问答已核验资料之上，算力开销适配 %s（每周约 %d 小时），可先在子集完成快速验证再扩展完整实验，风险可控、不会因前置条件缺失而失败。", gpuLabel, hours)
		}

		reason := truncateRunes(firstNonEmptyStr(rawIdea, whatTo), 240)

		readyDatasets := input.RequiredDatasets
		if len(readyDatasets) == 0 {
			for _, ds := range cfgDTO.Datasets {
				if ds.Status == "ready" && strings.TrimSpace(ds.Name) != "" {
					readyDatasets = append(readyDatasets, strings.TrimSpace(ds.Name))
				}
			}
		}
		baselines := input.BaselineMethods
		if len(baselines) == 0 {
			if len(expLabels) > 0 {
				baselines = append([]string{}, expLabels...)
			} else if len(verifiedRefs) > 0 {
				baselines = []string{fmt.Sprintf("文献基线（%s）", verifiedRefs[0]), "单变量消融对照基线"}
			} else {
				baselines = []string{"课题现有标准基线", "未引入问答改进项的对照基线"}
			}
		}
		metrics := input.PrimaryMetrics
		if len(metrics) == 0 {
			metrics = []string{"核心任务主评价指标", "端到端耗时与显存占用"}
		}
		quickPass := strings.TrimSpace(input.QuickCheckPassCriteria)
		if quickPass == "" {
			quickPass = fmt.Sprintf("在 %s 小样本评测集跑通流程，主指标优于或持平对照基线且无显存溢出", gpuLabel)
		}

		var paperCount, noteCount int64
		_ = activeProjectPapers(tx, projectID).Count(&paperCount).Error
		_ = tx.Model(&model.Note{}).Where("project_id = ?", projectID).Count(&noteCount).Error

		scoreMeaning, scoreInnovation, scoreFeas, gateStatus := analyzeCandidateActualScores(
			title, reason, whatTo, howTo, evalMode, cfgDTO, int(paperCount), int(noteCount), 0, 0, 0,
		)

		scopeBasis := ""
		if cfgDTO.MentorMode == "scoped" && strings.TrimSpace(cfgDTO.MentorTopicDetail) != "" {
			scopeBasis = fmt.Sprintf("学生通过科研问答提炼输入，契合导师划定范围：%s", truncateRunes(cfgDTO.MentorTopicDetail, 80))
		}

		meta := CandidatePlanMeta{
			CandidateKind:          candidateKind,
			LockedTopicTitle:       lockedTopic,
			WhatToResearch:         whatTo,
			HowToResearch:          howTo,
			InnovationPoint:        innovation,
			FeasibilityRationale:   feasRationale,
			DerivedFromGap:         firstNonEmptyStr(strings.Join(verifiedRefs, " · "), "科研问答推理沉淀"),
			QuickCheckHint:         quickPass,
			BaselineMethods:        baselines,
			PrimaryMetrics:         metrics,
			RequiredDatasets:       readyDatasets,
			RequiredCompute:        gpuLabel,
			QuickCheckPassCriteria: quickPass,
			VerifiedRefs:           verifiedRefs,
			EvidenceLinks:          evidenceLinks,
		}
		metaJSON := encodeCandidatePlanMeta(meta)

		autoSelect := input.AutoSelect && gateStatus == "ready"
		if autoSelect {
			var prevSel model.CandidateTopic
			prevTitle := ""
			if err := tx.Where("project_id = ? AND is_selected = ?", projectID, true).Take(&prevSel).Error; err == nil {
				prevTitle = strings.TrimSpace(prevSel.Title)
			}
			if err := tx.Model(&model.CandidateTopic{}).Where("project_id = ?", projectID).Update("is_selected", false).Error; err != nil {
				return err
			}
			rq := title
			if isFixed {
				rq = fmt.Sprintf("围绕既定课题「%s」，采用实现方法：%s", lockedTopic, title)
			}
			if err := tx.Table("projects").Where("id = ?", projectID).Update("research_question", rq).Error; err != nil {
				return err
			}
			action := "selected"
			if prevTitle != "" && prevTitle != title {
				action = "switched"
			}
			nextGuard := appendTopicChangeToGuardJSON(cfgRow.LiteratureGuardJSON, TopicChangeItemDTO{
				ID:            "tc-" + model.ID()[:8],
				ProjectID:     projectID,
				ProjectName:   proj.Name,
				Action:        action,
				PreviousTitle: prevTitle,
				CurrentTitle:  title,
				Detail:        rq,
				ChangedAt:     model.Now(),
			})
			_ = tx.Model(&model.PlanningConfig{}).
				Where("project_id = ?", projectID).
				Update("literature_guard_json", nextGuard).Error
		}

		if msgID != "" {
			candID := "c-qa-" + msgID
			var existingCand model.CandidateTopic
			if err := tx.Where("project_id = ? AND id = ?", projectID, candID).Take(&existingCand).Error; err == nil {
				selectedNow := existingCand.IsSelected || autoSelect
				updates := map[string]any{
					"title":             title,
					"source_tag":        sourceTag,
					"reason":            reason,
					"gate_status":       gateStatus,
					"score_meaning":     scoreMeaning,
					"score_innovation":  scoreInnovation,
					"score_feasibility": scoreFeas,
					"is_selected":       selectedNow,
					"focus_mode":        focusMode,
					"pending_scope":     "",
					"scope_basis":       scopeBasis,
					"plan_meta_json":    metaJSON,
				}
				if err := tx.Model(&model.CandidateTopic{}).
					Where("project_id = ? AND id = ?", projectID, candID).
					Updates(updates).Error; err != nil {
					return err
				}
				return tx.Where("project_id = ? AND id = ?", projectID, candID).Take(&created).Error
			}
		}

		var existing []model.CandidateTopic
		if err := tx.Scopes(model.ScopeByProject(projectID)).Find(&existing).Error; err != nil {
			return err
		}
		newID := "c-qa-" + model.ID()[:8]
		if msgID != "" {
			newID = "c-qa-" + msgID
		}
		created = model.CandidateTopic{
			ID:               newID,
			ProjectID:        projectID,
			Code:             nextCandidateCode(existing),
			Title:            title,
			SourceTag:        sourceTag,
			Reason:           reason,
			GateStatus:       gateStatus,
			ScoreMeaning:     floatPtr(scoreMeaning),
			ScoreInnovation:  floatPtr(scoreInnovation),
			ScoreFeasibility: scoreFeas,
			IsSelected:       autoSelect,
			FocusMode:        focusMode,
			PendingScope:     "",
			ScopeBasis:       scopeBasis,
			PlanMetaJSON:     metaJSON,
		}
		return tx.Create(&created).Error
	})
	if err != nil {
		return QAPlanningIdeaResult{}, err
	}

	candDTO := toCandidateDTO(created, cfgDTO, evalMode)
	return QAPlanningIdeaResult{
		Target:          "planning",
		CreatedID:       candDTO.ID,
		Title:           candDTO.Title,
		CandidateKind:   candDTO.CandidateKind,
		IsSelected:      candDTO.IsSelected,
		FocusMode:       evalMode,
		DestinationPath: fmt.Sprintf("/student/%s/planning/candidates", projectID),
		Candidate:       candDTO,
	}, nil
}

func (p *PlanningManager) SelectCandidate(ctx context.Context, projectID, candidateID string, input SelectCandidateInput) (SelectCandidateResult, error) {
	var result SelectCandidateResult
	err := p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		cand, err := readCandidate(tx, projectID, candidateID)
		if err != nil {
			return err
		}
		if cand.PendingScope != "" {
			return PlanningNotReady("请先确认候选方向入池")
		}
		if cand.GateStatus != "ready" {
			return PlanningNotReady("该候选尚未满足前置条件，不能选定")
		}

		cfg, err := p.ensureConfig(tx, projectID)
		if err != nil {
			return err
		}
		var proj model.Project
		if err := tx.Where("id = ?", projectID).Take(&proj).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NotFound("课题不存在")
			}
			return err
		}

		subQ := strings.TrimSpace(input.SubQuestion)
		candMeta := parseCandidatePlanMeta(cand.PlanMetaJSON)
		isMethodSelection := candMeta.CandidateKind == "method" || input.SelectAsMethod

		if cfg.MentorMode == "fixed" && !isMethodSelection {
			if subQ == "" {
				if !cand.IsSelected {
					return BadRequest("当前为固定课题模式，禁止更换主课题方向，仅支持细化子问题")
				}
				result = SelectCandidateResult{
					SelectedCandidateID: cand.ID,
					ResearchQuestion:    proj.ResearchQuestion,
				}
				return nil
			}
			// Fixed mode: keep projects.name and candidate selection untouched; only refine research_question.
			if err := tx.Table("projects").Where("id = ?", projectID).Update("research_question", subQ).Error; err != nil {
				return err
			}
			selectedID := cand.ID
			var currentSelected model.CandidateTopic
			if err := tx.Where("project_id = ? AND is_selected = ?", projectID, true).Take(&currentSelected).Error; err == nil {
				selectedID = currentSelected.ID
			}
			result = SelectCandidateResult{
				SelectedCandidateID: selectedID,
				ResearchQuestion:    subQ,
			}
			return nil
		}

		var prevSelected model.CandidateTopic
		prevTitle := ""
		if err := tx.Where("project_id = ? AND is_selected = ?", projectID, true).Take(&prevSelected).Error; err == nil {
			prevTitle = strings.TrimSpace(prevSelected.Title)
		}

		if err := tx.Model(&model.CandidateTopic{}).
			Where("project_id = ?", projectID).
			Update("is_selected", false).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.CandidateTopic{}).
			Where("project_id = ? AND id = ?", projectID, cand.ID).
			Update("is_selected", true).Error; err != nil {
			return err
		}

		rq := subQ
		if isMethodSelection && rq == "" {
			lockedTopic := strings.TrimSpace(candMeta.LockedTopicTitle)
			if lockedTopic == "" {
				lockedTopic = strings.TrimSpace(cfg.MentorTopicDetail)
			}
			if lockedTopic == "" {
				lockedTopic = strings.TrimSpace(proj.ResearchQuestion)
			}
			if lockedTopic == "" {
				lockedTopic = strings.TrimSpace(proj.Name)
			}
			rq = fmt.Sprintf("围绕既定课题「%s」，采用实现方法：%s", lockedTopic, cand.Title)
		}
		if rq == "" {
			rq = cand.Title
		}
		if err := tx.Table("projects").Where("id = ?", projectID).Update("research_question", rq).Error; err != nil {
			return err
		}
		action := "selected"
		if prevTitle != "" && prevTitle != cand.Title {
			action = "switched"
		}
		nextGuard := appendTopicChangeToGuardJSON(cfg.LiteratureGuardJSON, TopicChangeItemDTO{
			ID:            "tc-" + model.ID()[:8],
			ProjectID:     projectID,
			ProjectName:   proj.Name,
			Action:        action,
			PreviousTitle: prevTitle,
			CurrentTitle:  cand.Title,
			Detail:        rq,
			ChangedAt:     model.Now(),
		})
		_ = tx.Model(&model.PlanningConfig{}).
			Where("project_id = ?", projectID).
			Update("literature_guard_json", nextGuard).Error
		result = SelectCandidateResult{
			SelectedCandidateID: cand.ID,
			ResearchQuestion:    rq,
		}
		return nil
	})
	return result, err
}

func (p *PlanningManager) UnselectCandidate(ctx context.Context, projectID, candidateID string) (UnselectCandidateResult, error) {
	var result UnselectCandidateResult
	err := p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		cand, err := readCandidate(tx, projectID, candidateID)
		if err != nil {
			return err
		}
		if !cand.IsSelected {
			return Conflict("当前选题已变化，请刷新后重试")
		}
		state, err := readScheduleState(tx, projectID)
		if err != nil {
			return err
		}
		for _, stage := range state.stages {
			if len(parseStoredDeliverables(stage.DeliverablesJSON)) > 0 {
				return Conflict("当前排期有已归档的成果文件，无法清空排期")
			}
		}
		cfg, err := p.ensureConfig(tx, projectID)
		if err != nil {
			return err
		}
		var proj model.Project
		if err := tx.Where("id = ?", projectID).Take(&proj).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NotFound("课题不存在")
			}
			return err
		}

		if err := tx.Model(&model.CandidateTopic{}).
			Where("project_id = ?", projectID).
			Update("is_selected", false).Error; err != nil {
			return err
		}

		rq := ""
		if cfg.MentorMode == "fixed" {
			rq = firstNonEmptyStr(cfg.MentorTopicDetail, proj.Name)
		}
		if err := tx.Table("projects").Where("id = ?", projectID).Update("research_question", rq).Error; err != nil {
			return err
		}
		nextGuard := appendTopicChangeToGuardJSON(cfg.LiteratureGuardJSON, TopicChangeItemDTO{
			ID:            "tc-" + model.ID()[:8],
			ProjectID:     projectID,
			ProjectName:   proj.Name,
			Action:        "unselected",
			PreviousTitle: cand.Title,
			CurrentTitle:  "已取消原选题（待重新选择课题方向）",
			Detail:        fmt.Sprintf("取消选题《%s》并清空原课题排期", cand.Title),
			ChangedAt:     model.Now(),
		})
		if err := tx.Model(&model.PlanningConfig{}).
			Where("project_id = ?", projectID).
			Update("literature_guard_json", nextGuard).Error; err != nil {
			return err
		}

		clearedCount := len(state.stages)
		schedVer := state.currentVersion()
		if clearedCount > 0 {
			schedVer, err = saveScheduleVersionOpts(
				tx,
				projectID,
				state,
				[]model.PlanStage{},
				"取消当前选题并清空原课题关联阶段排期，待重选课题后重新生成",
				true,
			)
			if err != nil {
				return err
			}
		} else if err := syncProjectProgress(tx, projectID, nil); err != nil {
			return err
		}

		result = UnselectCandidateResult{
			UnselectedCandidateID: cand.ID,
			ResearchQuestion:      rq,
			ClearedStageCount:     clearedCount,
			ScheduleVersion:       schedVer,
		}
		return nil
	})
	return result, err
}

func buildTemplateStageDrafts(proj model.Project, cfg PlanningConfigDTO, selectedTitle string, existing []model.PlanStage) []PlanningStageDraftDTO {
	focus := strings.TrimSpace(selectedTitle)
	if focus == "" {
		focus = strings.TrimSpace(proj.ResearchQuestion)
	}
	if focus == "" {
		focus = proj.Name
	}
	gpu := strings.TrimSpace(cfg.GPUSpec)
	if gpu == "" {
		gpu = "当前实验环境"
	}
	deliverableHint := strings.TrimSpace(cfg.DegreeReq)
	if deliverableHint == "" {
		deliverableHint = "开题报告与阶段实验图表"
	}

	stageOrder := []string{"第一阶段", "第二阶段", "第三阶段", "第四阶段", "第五阶段", "第六阶段"}
	defaults := []PlanningStageDraftDTO{
		{
			ID:          "sd-1",
			StageLabel:  "第一阶段：基准构建与基线测试（第1—2周）",
			TaskCode:    "E01",
			Title:       "统一评测数据集与基线跑通",
			WeekRange:   "第1—2周",
			Description: fmt.Sprintf("围绕「%s」对齐评价口径与公开数据集版本，在 %s 上跑通基础基线并固定实验脚本。", focus, gpu),
			Status:      "pending",
		},
		{
			ID:          "sd-2",
			StageLabel:  "第二阶段：核心方法复现与瓶颈分析（第3—4周）",
			TaskCode:    "E02",
			Title:       "核心方法复现与关键指标分析",
			WeekRange:   "第3—4周",
			Description: fmt.Sprintf("在 %s 条件下复现核心对比方法，记录准确率、响应耗时及典型失误案例，定位改进切入点。", gpu),
			Status:      "pending",
		},
		{
			ID:          "sd-3",
			StageLabel:  "第三阶段：单变量对照与消融验证（第5—7周）",
			TaskCode:    "E03",
			Title:       "改进方案单变量对照与统计检验",
			WeekRange:   "第5—7周",
			Description: fmt.Sprintf("针对「%s」拆分单变量对照实验，验证各项改进的独立贡献并补充统计显著性检验。", focus),
			Status:      "pending",
		},
		{
			ID:          "sd-4",
			StageLabel:  "第四阶段：开题材料与论文初稿整理（第8—10周）",
			TaskCode:    "T04",
			Title:       "整理开题报告与阶段研究论文",
			WeekRange:   "第8—10周",
			Description: fmt.Sprintf("汇总文献对比表与全部冻结实验版本图表，形成%s。", deliverableHint),
			Status:      "pending",
		},
	}

	for k := range defaults {
		defDetail := buildDefaultStageDetail(
			defaults[k].TaskCode, defaults[k].Title, defaults[k].WeekRange,
			deliverableHint, defaults[k].Description, focus, "", gpu, k,
		)
		defaults[k].PlanningBasis = defDetail.PlanningBasis
		defaults[k].QuickValidation = defDetail.QuickValidation
		defaults[k].WorkMilestones = defDetail.WorkMilestones
		defaults[k].DetailedWork = defDetail.DetailedWork
	}

	if len(existing) == 0 {
		return defaults
	}

	sortPlanStages(existing)
	out := make([]PlanningStageDraftDTO, 0, len(existing))
	usedCodes := make(map[string]bool, len(existing))
	for i, st := range existing {
		if i >= len(defaults) && (strings.HasPrefix(st.ID, "st-src-") || st.TaskCode == "Z99") {
			continue
		}
		if i >= len(stageOrder) {
			break
		}
		usedCodes[st.TaskCode] = true
		cleanTitle := strings.TrimSpace(strings.TrimPrefix(st.Title, st.TaskCode))
		if cleanTitle == "" {
			cleanTitle = st.Title
		}
		desc := strings.TrimSpace(st.Deliverable)
		if desc == "" {
			if i < len(defaults) {
				desc = defaults[i].Description
			} else {
				desc = fmt.Sprintf("围绕「%s」推进阶段验证与成果整理。", focus)
			}
		} else {
			desc = fmt.Sprintf("任务 %s：%s（当前状态：%s）。", st.TaskCode, desc, defaultProgressNote(st.Status))
		}
		detail := parseStageDetailMeta(st.DetailJSON)
		if detail.QuickValidation == "" && len(detail.WorkMilestones) == 0 && detail.DetailedWork == "" {
			detail = buildDefaultStageDetail(st.TaskCode, st.Title, st.WeekRange, st.Deliverable, desc, focus, "", gpu, i)
		} else if strings.TrimSpace(detail.DetailedWork) != "" {
			desc = detail.DetailedWork
		}
		out = append(out, PlanningStageDraftDTO{
			ID:                 fmt.Sprintf("sd-%d", i+1),
			StageID:            st.ID,
			StageLabel:         fmt.Sprintf("%s：%s（%s）", stageOrder[i], cleanTitle, st.WeekRange),
			TaskCode:           st.TaskCode,
			Title:              st.Title,
			WeekRange:          st.WeekRange,
			Description:        desc,
			Deliverable:        st.Deliverable,
			PlanningBasis:      detail.PlanningBasis,
			QuickValidation:    detail.QuickValidation,
			WorkMilestones:     detail.WorkMilestones,
			DetailedWork:       detail.DetailedWork,
			AcceptanceCriteria: detail.AcceptanceCriteria,
			Status:             st.Status,
			Deliverables:       parseStageDeliverables(st.ProjectID, st.ID, st.DeliverablesJSON),
		})
	}
	for _, draft := range defaults {
		if len(out) == len(defaults) {
			break
		}
		if !usedCodes[draft.TaskCode] {
			draft.ID = fmt.Sprintf("sd-%d", len(out)+1)
			out = append(out, draft)
		}
	}
	return out
}

func (p *PlanningManager) ConfirmStages(ctx context.Context, projectID string, input ConfirmStagesInput) (ConfirmStagesResult, error) {
	baseVersion := strings.TrimSpace(input.BaseVersion)
	if baseVersion == "" {
		return ConfirmStagesResult{}, BadRequest("缺少草案基准版本，请重新生成草案")
	}
	if len(input.Stages) == 0 {
		return ConfirmStagesResult{}, BadRequest("阶段草案不能为空")
	}
	for _, draft := range input.Stages {
		if strings.TrimSpace(draft.TaskCode) == "" || strings.TrimSpace(draft.Title) == "" {
			return ConfirmStagesResult{}, BadRequest("阶段任务编号与标题不能为空")
		}
		if draft.Status != "" && !isValidTaskStatus(draft.Status) {
			return ConfirmStagesResult{}, BadRequest("阶段草案包含无效的任务状态")
		}
	}

	var result ConfirmStagesResult
	err := p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		state, err := readScheduleState(tx, projectID)
		if err != nil {
			return err
		}
		if baseVersion != state.currentVersion() {
			return Conflict("排期已更新，请重新生成阶段草案后再确认")
		}

		if input.ReplaceStages {
			existingByID := make(map[string]model.PlanStage, len(state.stages))
			for _, st := range state.stages {
				existingByID[st.ID] = st
			}
			seenIDs := make(map[string]bool, len(input.Stages))
			usedCodes := make(map[string]bool, len(input.Stages)+len(state.stages))
			finalStages := make([]model.PlanStage, 0, len(input.Stages)+2)

			if !input.ResetLocked {
				incomingIDs := make(map[string]bool, len(input.Stages))
				for _, d := range input.Stages {
					if d.StageID != "" {
						incomingIDs[d.StageID] = true
					}
				}
				for _, old := range state.stages {
					if old.Status == "done" && !incomingIDs[old.ID] {
						finalStages = append(finalStages, old)
						usedCodes[old.TaskCode] = true
					}
				}
			}

			for i, draft := range input.Stages {
				stage := model.PlanStage{ProjectID: projectID, DeliverablesJSON: "[]"}
				hasExisting := false
				if draft.StageID != "" {
					old, exists := existingByID[draft.StageID]
					if !exists {
						return BadRequest("草案引用的排期任务不存在")
					}
					if seenIDs[draft.StageID] {
						return BadRequest("草案包含重复的排期任务")
					}
					seenIDs[draft.StageID] = true
					hasExisting = true
					stage = old
					if stage.Status == "done" && !input.ResetLocked {
						usedCodes[stage.TaskCode] = true
						finalStages = append(finalStages, stage)
						continue
					}
				}

				code := strings.TrimSpace(draft.TaskCode)
				if usedCodes[code] {
					return BadRequest(fmt.Sprintf("任务编号 %s 已被使用", code))
				}
				usedCodes[code] = true
				title := strings.TrimSpace(draft.Title)
				if (!hasExisting || title != stage.Title || code != stage.TaskCode) && !strings.HasPrefix(title, code) {
					title = code + " " + title
				}
				stage.TaskCode = code
				stage.Title = title
				stage.WeekRange = strings.TrimSpace(draft.WeekRange)
				if stage.WeekRange == "" {
					stage.WeekRange = fmt.Sprintf("第%d—%d周", i*2+1, i*2+2)
				}
				stage.Deliverable = strings.TrimSpace(draft.Deliverable)
				if stage.Deliverable == "" {
					stage.Deliverable = strings.TrimSpace(draft.Description)
				}
				if stage.Deliverable == "" {
					stage.Deliverable = title
				}
				encodedDetail := encodeStageDetailMeta(StageDetailMeta{
					PlanningBasis:      draft.PlanningBasis,
					QuickValidation:    draft.QuickValidation,
					WorkMilestones:     draft.WorkMilestones,
					DetailedWork:       firstNonEmptyStr(draft.DetailedWork, draft.Description),
					AcceptanceCriteria: draft.AcceptanceCriteria,
				})
				if encodedDetail != "" {
					stage.DetailJSON = encodedDetail
				}
				if !hasExisting {
					stage.ID = "st-" + model.ID()[:10]
					stage.Status = draft.Status
					if stage.Status == "" {
						stage.Status = "pending"
					}
					stage.ProgressNote = defaultProgressNote(stage.Status)
				} else if draft.Status != "" && draft.Status != stage.Status {
					stage.Status = draft.Status
					stage.ProgressNote = defaultProgressNote(stage.Status)
				}
				finalStages = append(finalStages, stage)
			}
			for k := range finalStages {
				finalStages[k].SortOrder = k + 1
			}

			version, err := saveScheduleVersionOpts(tx, projectID, state, finalStages, "由科研规划阶段草案更新并同步至进度排期", input.ResetLocked)
			if err != nil {
				return err
			}
			result = ConfirmStagesResult{VersionTag: version, Count: len(finalStages)}
			return nil
		}

		finalStages := append([]model.PlanStage(nil), state.stages...)
		indexByID := make(map[string]int, len(finalStages))
		usedCodes := make(map[string]bool, len(finalStages))
		for i, stage := range finalStages {
			indexByID[stage.ID] = i
			usedCodes[stage.TaskCode] = true
		}
		seenIDs := make(map[string]bool, len(input.Stages))

		for i, draft := range input.Stages {
			index, exists := indexByID[draft.StageID]
			stage := model.PlanStage{ProjectID: projectID, DeliverablesJSON: "[]"}
			if draft.StageID != "" {
				if !exists {
					return BadRequest("草案引用的排期任务不存在")
				}
				if seenIDs[draft.StageID] {
					return BadRequest("草案包含重复的排期任务")
				}
				seenIDs[draft.StageID] = true
				stage = finalStages[index]
				if stage.Status == "done" && !input.ResetLocked {
					continue
				}
			}

			code := strings.TrimSpace(draft.TaskCode)
			if code != stage.TaskCode && usedCodes[code] {
				return BadRequest(fmt.Sprintf("任务编号 %s 已被使用", code))
			}
			if exists && code != stage.TaskCode {
				delete(usedCodes, stage.TaskCode)
			}
			usedCodes[code] = true
			title := strings.TrimSpace(draft.Title)
			if (title != stage.Title || code != stage.TaskCode) && !strings.HasPrefix(title, code) {
				title = code + " " + title
			}
			stage.TaskCode = code
			stage.Title = title
			stage.WeekRange = strings.TrimSpace(draft.WeekRange)
			if stage.WeekRange == "" {
				stage.WeekRange = fmt.Sprintf("第%d—%d周", i*2+1, i*2+2)
			}
			stage.Deliverable = strings.TrimSpace(draft.Deliverable)
			if stage.Deliverable == "" {
				stage.Deliverable = strings.TrimSpace(draft.Description)
			}
			if stage.Deliverable == "" {
				stage.Deliverable = title
			}
			encodedDetail := encodeStageDetailMeta(StageDetailMeta{
				PlanningBasis:      draft.PlanningBasis,
				QuickValidation:    draft.QuickValidation,
				WorkMilestones:     draft.WorkMilestones,
				DetailedWork:       firstNonEmptyStr(draft.DetailedWork, draft.Description),
				AcceptanceCriteria: draft.AcceptanceCriteria,
			})
			if encodedDetail != "" {
				stage.DetailJSON = encodedDetail
			}

			if exists {
				if draft.Status != "" && draft.Status != stage.Status {
					stage.Status = draft.Status
					stage.ProgressNote = defaultProgressNote(stage.Status)
				}
				finalStages[index] = stage
				continue
			}
			stage.ID = "st-" + model.ID()[:10]
			stage.Status = draft.Status
			if stage.Status == "" {
				stage.Status = "pending"
			}
			stage.ProgressNote = defaultProgressNote(stage.Status)
			finalStages = append(finalStages, stage)
		}

		version, err := saveScheduleVersionOpts(tx, projectID, state, finalStages, "由科研规划阶段草案确认并同步至进度排期", input.ResetLocked)
		if err != nil {
			return err
		}
		result = ConfirmStagesResult{VersionTag: version, Count: len(finalStages)}
		return nil
	})
	return result, err
}
