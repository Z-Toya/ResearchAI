package handler

import (
	"fmt"
	"math"
	"researchai/internal/middleware"
	"researchai/internal/model"
	"researchai/internal/pkg/response"
	"researchai/internal/router"
	"researchai/internal/service"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type routerTierMetric struct {
	Tier              string  `json:"tier"`
	TierName          string  `json:"tier_name"`
	SceneDesc         string  `json:"scene_desc"`
	EstimatedSharePct int     `json:"estimated_share_pct"`
	PrimaryModel      string  `json:"primary_model"`
	BackupModel       string  `json:"backup_model"`
	PriceRatio        string  `json:"price_ratio"`
	SavingStrategy    string  `json:"saving_strategy"`
	MeasuredCalls     int     `json:"measured_calls"`
	MeasuredCostCNY   float64 `json:"measured_cost_cny"`
}

type routerMetricsResponse struct {
	ScopeLabel                 string             `json:"scope_label"`
	MeasuredCostCNY            float64            `json:"measured_cost_cny"`
	MeasuredCalls              int                `json:"measured_calls"`
	TheoreticalBaselineCostCNY float64            `json:"theoretical_baseline_cost_cny"`
	TheoreticalSavingPct       float64            `json:"theoretical_saving_pct"`
	MockCalls                  int                `json:"mock_calls"`
	UnknownUsageCalls          int                `json:"unknown_usage_calls"`
	LightTaskSharePct          int                `json:"light_task_share_pct"`
	PriceGapLabel              string             `json:"price_gap_label"`
	Tiers                      []routerTierMetric `json:"tiers"`
}

func (a *API) simulateRouter(c *gin.Context) {
	var body struct {
		Scenario  string            `json:"scenario"`
		Scene     string            `json:"scene"`
		DryRun    *bool             `json:"dry_run"`
		Prompt    string            `json:"prompt"`
		ProjectID string            `json:"project_id"`
		Planning  *router.PlanInput `json:"planning"`
	}
	if c.ShouldBindJSON(&body) != nil || len(body.Prompt) > 16000 {
		bad(c)
		return
	}
	scenario, ok := router.NormalizeScenario(body.Scenario, body.Scene)
	if !ok {
		bad(c)
		return
	}
	dryRun := body.DryRun == nil || *body.DryRun

	u := middleware.Identity(c)
	engine := a.engine()
	if body.Planning != nil {
		if !dryRun {
			bad(c)
			return
		}
		plan, err := engine.PlanSimulation(scenario, body.Prompt, *body.Planning)
		if err != nil {
			bad(c)
			return
		}
		response.OK(c, plan)
		return
	}
	if a.Cfg.Profile == "production" && (dryRun || strings.TrimSpace(body.Prompt) == "") {
		response.Fail(c, 400, 40001, "请输入实际测试任务并发起真实模型调用")
		return
	}
	simResp, promptToRun := engine.BuildSimulation(scenario, body.Prompt, dryRun)
	if a.Cfg.Profile == "production" {
		classification, modelSelection := simResp.Steps[1], simResp.Steps[3]
		classification.Tag = "任务识别"
		modelSelection.Tag = "模型通道"
		simResp.Steps = []router.SimulateStep{classification, modelSelection}
		simResp.SpeedLabel = ""
		simResp.Description = ""
	}

	if dryRun {
		response.OK(c, simResp)
		return
	}

	// Non-dry-run: resolve authorized project_id via AccessPolicy for model_call_logs foreign key & accounting.
	pid := strings.TrimSpace(body.ProjectID)
	if pid == "" {
		pid = strings.TrimSpace(c.GetHeader("X-Project-ID"))
	}
	if pid != "" {
		rel, err := (service.AccessPolicy{DB: a.DB}).Relation(pid, u)
		if err != nil {
			dbError(c)
			return
		}
		if rel == service.RelationNone {
			response.Fail(c, 403, 40301, "课题不在授权范围")
			return
		}
	} else {
		var err error
		pid, err = a.firstAuthorizedProject(u)
		if err != nil {
			dbError(c)
			return
		}
		if pid == "" {
			response.Fail(c, 400, 40001, "当前账号下无可记账课题，请先创建课题或使用 dry_run 模式")
			return
		}
	}

	dispatchRes := engine.DispatchComplete(c.Request.Context(), router.DispatchRequest{
		ProjectID:    pid,
		CallID:       model.ID(),
		TraceID:      c.GetString("trace_id"),
		Scene:        "simulate",
		Tier:         simResp.ActiveTier,
		SystemPrompt: simulateSystemPrompt(simResp.ActiveTier),
		UserPrompt:   promptToRun,
	})
	if err := a.DB.Transaction(func(tx *gorm.DB) error {
		return router.PersistAttemptLogs(tx, dispatchRes.Attempts)
	}); err != nil {
		dbError(c)
		return
	}
	if dispatchRes.Err != nil {
		response.Fail(c, 503, 50301, "模型通道暂不可用")
		return
	}
	simResp.DryRun = false
	simResp.IsMock = dispatchRes.IsMock
	simResp.OutputPreview = dispatchRes.Text
	simResp.LatencyMS = dispatchRes.LatencyMS
	response.OK(c, simResp)
}

func (a *API) routerMetrics(c *gin.Context) {
	rangeParam := strings.TrimSpace(c.DefaultQuery("range", "30d"))
	var cutoff string
	switch rangeParam {
	case "", "all":
		cutoff = ""
	case "7d":
		cutoff = time.Now().UTC().AddDate(0, 0, -7).Format(time.RFC3339Nano)
	case "30d":
		cutoff = time.Now().UTC().AddDate(0, 0, -30).Format(time.RFC3339Nano)
	case "90d":
		cutoff = time.Now().UTC().AddDate(0, 0, -90).Format(time.RFC3339Nano)
	default:
		bad(c)
		return
	}

	u := middleware.Identity(c)
	explicitPID := strings.TrimSpace(c.Query("project_id"))
	if explicitPID == "" {
		explicitPID = strings.TrimSpace(c.GetHeader("X-Project-ID"))
	}

	var projectIDs []string
	var scopeLabel string
	filterByProjects := true

	if explicitPID != "" {
		projectIDs = []string{explicitPID}
		var proj struct{ Code string }
		_ = a.DB.Table("projects").Select("code").Where("id=?", explicitPID).Take(&proj).Error
		if proj.Code != "" {
			scopeLabel = fmt.Sprintf("单课题统计（%s）", proj.Code)
		} else {
			scopeLabel = fmt.Sprintf("单课题统计（%s）", explicitPID)
		}
	} else {
		switch service.RoleRelation(u) {
		case service.RelationAdmin:
			filterByProjects = false
			scopeLabel = "全局统计（全部课题）"
		case service.RelationMentor:
			if err := a.DB.Table("projects").Where("mentor_id=?", u.ID).Pluck("id", &projectIDs).Error; err != nil {
				dbError(c)
				return
			}
			scopeLabel = fmt.Sprintf("所指导课题统计（%d 个课题）", len(projectIDs))
		case service.RelationOwner:
			if err := a.DB.Table("projects").Where("student_id=?", u.ID).Pluck("id", &projectIDs).Error; err != nil {
				dbError(c)
				return
			}
			scopeLabel = fmt.Sprintf("本人课题统计（%d 个课题）", len(projectIDs))
		default:
			response.Fail(c, 403, 40301, "课题不在授权范围")
			return
		}
	}

	type callRow struct {
		ModelTier   string
		IsMock      bool
		UsageSource string
		TokensIn    *int
		TokensOut   *int
		CostCNY     *float64
	}
	var logs []callRow
	if !filterByProjects || len(projectIDs) > 0 {
		q := a.DB.Table("model_call_logs l").
			Select("l.model_tier, l.is_mock, l.usage_source, l.tokens_in, l.tokens_out, l.cost_cny")
		if filterByProjects {
			q = q.Where("l.project_id IN ?", projectIDs)
		}
		if cutoff != "" {
			q = q.Joins("LEFT JOIN qa_messages m ON m.id=l.message_id AND m.project_id=l.project_id").
				Where("l.message_id IS NULL OR m.started_at >= ?", cutoff)
		}
		if err := q.Find(&logs).Error; err != nil {
			dbError(c)
			return
		}
	}

	engine := a.engine()
	measuredCalls := 0
	measuredCost := 0.0
	theoreticalBaseline := 0.0
	mockCalls := 0
	unknownUsageCalls := 0
	tierCalls := map[string]int{}
	tierCost := map[string]float64{}

	for _, l := range logs {
		if l.IsMock {
			mockCalls++
			continue
		}
		if l.UsageSource == "provider" && l.TokensIn != nil && l.TokensOut != nil && l.CostCNY != nil {
			measuredCalls++
			measuredCost += *l.CostCNY
			theoreticalBaseline += engine.TheoreticalReasoningCost(*l.TokensIn, *l.TokensOut)
			tierCalls[l.ModelTier]++
			tierCost[l.ModelTier] += *l.CostCNY
			continue
		}
		unknownUsageCalls++
	}

	savingPct := 0.0
	if theoreticalBaseline > 0 {
		savingPct = roundTo((theoreticalBaseline-measuredCost)/theoreticalBaseline*100, 1)
	}
	lightShare := 40
	if measuredCalls > 0 {
		lightShare = int(math.Round(float64(tierCalls[router.TierLight]) / float64(measuredCalls) * 100))
	}

	tierMeta := []struct {
		tier     string
		scene    string
		estShare int
		strategy string
	}{
		{router.TierLight, "文献分类、标签提取、检索改写", 40, "短文本直接结构化处理"},
		{router.TierLongContext, "单篇要点提取、多篇条件对比", 30, "缓存已解析章节与页码"},
		{router.TierReasoning, "选题可行性评估、实验异常分析", 18, "传入关键摘要替代整篇原文"},
		{router.TierCode, "数据整理、统计检验与画图脚本", 12, "带入实验表格字段减少返工"},
	}

	tiers := make([]routerTierMetric, 0, len(tierMeta))
	for _, tm := range tierMeta {
		pair := a.Cfg.Router.Tiers[tm.tier]
		share := tm.estShare
		if measuredCalls > 0 {
			share = int(math.Round(float64(tierCalls[tm.tier]) / float64(measuredCalls) * 100))
		}
		tiers = append(tiers, routerTierMetric{
			Tier:              tm.tier,
			TierName:          router.TierDisplayName(tm.tier),
			SceneDesc:         tm.scene,
			EstimatedSharePct: share,
			PrimaryModel:      pair.Primary.Model,
			BackupModel:       pair.Backup.Model,
			PriceRatio:        engine.TierPriceRatioLabel(tm.tier),
			SavingStrategy:    tm.strategy,
			MeasuredCalls:     tierCalls[tm.tier],
			MeasuredCostCNY:   roundTo(tierCost[tm.tier], 4),
		})
	}

	response.OK(c, routerMetricsResponse{
		ScopeLabel:                 scopeLabel,
		MeasuredCostCNY:            roundTo(measuredCost, 4),
		MeasuredCalls:              measuredCalls,
		TheoreticalBaselineCostCNY: roundTo(theoreticalBaseline, 4),
		TheoreticalSavingPct:       savingPct,
		MockCalls:                  mockCalls,
		UnknownUsageCalls:          unknownUsageCalls,
		LightTaskSharePct:          lightShare,
		PriceGapLabel:              engine.PriceGapLabel(),
		Tiers:                      tiers,
	})
}

func (a *API) firstAuthorizedProject(u service.User) (string, error) {
	var row struct{ ID string }
	q := a.DB.Table("projects").Select("id").Order("id")
	switch service.RoleRelation(u) {
	case service.RelationAdmin:
		// Any project in DB
	case service.RelationMentor:
		q = q.Where("mentor_id=?", u.ID)
	case service.RelationOwner:
		q = q.Where("student_id=?", u.ID)
	default:
		return "", nil
	}
	res := q.Limit(1).Scan(&row)
	return row.ID, res.Error
}

func roundTo(v float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	return math.Round(v*p) / p
}

func simulateSystemPrompt(tier string) string {
	switch tier {
	case router.TierCode:
		return "你是科研代码辅助助手。请直接给出简洁、规范、可执行的统计检验或数据绘图代码片段，不编造外部实验数据。"
	case router.TierLongContext:
		return "你是学术文献精读与多篇对比助手。请结构化提炼对比维度与核心要点，不编造未提供的文献数据。"
	case router.TierReasoning:
		return "你是科研方法与实验设计分析助手。请逻辑清晰地给出归因分析与可执行单变量对照建议。"
	default:
		return "你是轻量科研文本处理助手。请用简洁条目完成分类打标、关键词扩展或改写。"
	}
}
