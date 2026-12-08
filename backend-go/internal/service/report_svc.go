package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"researchai/internal/config"
	"researchai/internal/model"
)

type CreateReportInput struct {
	StageID         string   `json:"stage_id"`
	Title           string   `json:"title"`
	BackgroundMd    string   `json:"background_md"`
	ResultsMd       string   `json:"results_md"`
	NextPlanMd      string   `json:"next_plan_md"`
	BoundPaperIDs   []string `json:"bound_paper_ids"`
	BoundExpVersions []string `json:"bound_exp_versions"`
}

type UpdateReportInput struct {
	StageID                  *string   `json:"stage_id,omitempty"`
	Title                    *string   `json:"title"`
	BackgroundMd             *string   `json:"background_md"`
	ResultsMd                *string   `json:"results_md"`
	NextPlanMd               *string   `json:"next_plan_md"`
	BoundPaperIDs            *[]string `json:"bound_paper_ids"`
	BoundExpVersions         *[]string `json:"bound_exp_versions"`
	ExpectedStageID          *string   `json:"expected_stage_id,omitempty"`
	ExpectedTitle            *string   `json:"expected_title,omitempty"`
	ExpectedBackgroundMd     *string   `json:"expected_background_md,omitempty"`
	ExpectedResultsMd        *string   `json:"expected_results_md,omitempty"`
	ExpectedNextPlanMd       *string   `json:"expected_next_plan_md,omitempty"`
	ExpectedBoundPaperIDs    *[]string `json:"expected_bound_paper_ids,omitempty"`
	ExpectedBoundExpVersions *[]string `json:"expected_bound_exp_versions,omitempty"`
}

func (in UpdateReportInput) expectedDraft() SubmitReportInput {
	return SubmitReportInput{
		ExpectedStageID:          in.ExpectedStageID,
		ExpectedTitle:            in.ExpectedTitle,
		ExpectedBackgroundMd:     in.ExpectedBackgroundMd,
		ExpectedResultsMd:        in.ExpectedResultsMd,
		ExpectedNextPlanMd:       in.ExpectedNextPlanMd,
		ExpectedBoundPaperIDs:    in.ExpectedBoundPaperIDs,
		ExpectedBoundExpVersions: in.ExpectedBoundExpVersions,
	}
}

type GenerateReportInput struct {
	StageID       string   `json:"stage_id"`
	PaperIDs      []string `json:"paper_ids"`
	ExperimentIDs []string `json:"experiment_ids"`
}

type SubmitReportInput struct {
	ExpectedStageID          *string   `json:"expected_stage_id,omitempty"`
	ExpectedTitle            *string   `json:"expected_title,omitempty"`
	ExpectedBackgroundMd     *string   `json:"expected_background_md,omitempty"`
	ExpectedResultsMd        *string   `json:"expected_results_md,omitempty"`
	ExpectedNextPlanMd       *string   `json:"expected_next_plan_md,omitempty"`
	ExpectedBoundPaperIDs    *[]string `json:"expected_bound_paper_ids,omitempty"`
	ExpectedBoundExpVersions *[]string `json:"expected_bound_exp_versions,omitempty"`
}

// ReportSvc 管理阶段报告草稿、AI 自动生成、引用核验与提交冻结（单向只读边界）。
type ReportSvc struct {
	DB          *gorm.DB
	Cfg         config.Config
	Model       ModelRouter
	Evidence    EvidenceService
	Experiments *ExperimentSvc
	IsTemporary func(error) bool
}

var _ ReportQueryService = (*ReportSvc)(nil)

func NewReportService(
	db *gorm.DB,
	cfg config.Config,
	mr ModelRouter,
	ev EvidenceService,
	exps *ExperimentSvc,
	isTemp func(error) bool,
) *ReportSvc {
	if ev == nil {
		ev = NewEvidenceService(db)
	}
	if exps == nil {
		exps = NewExperimentService(db)
	}
	return &ReportSvc{
		DB:          db,
		Cfg:         cfg,
		Model:       mr,
		Evidence:    ev,
		Experiments: exps,
		IsTemporary: isTemp,
	}
}

// ListReports 列出本课题全部阶段报告（草稿与最新创建优先）。
func (s *ReportSvc) ListReports(ctx context.Context, projectID string) ([]StageReportDTO, error) {
	var items []model.StageReport
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Order("CASE WHEN review_status = 'draft' THEN 0 ELSE 1 END ASC, COALESCE(submitted_at, '') DESC, id DESC").
		Find(&items).Error; err != nil {
		return nil, err
	}
	return s.hydrateReports(ctx, projectID, items)
}

// ListSubmittedReports 供导师端只读核查调用，严格过滤仅返回已显式上传至导师端的报告，绝不泄露草稿或仅本地冻结未上传报告。
func (s *ReportSvc) ListSubmittedReports(ctx context.Context, projectID string) ([]StageReportDTO, error) {
	var items []model.StageReport
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("synced_to_mentor = ? AND review_status IN ('submitted','reviewed')", true).
		Order("COALESCE(synced_at, submitted_at, '') DESC, id DESC").
		Find(&items).Error; err != nil {
		return nil, err
	}
	return s.hydrateReports(ctx, projectID, items)
}

// CreateReport 手动新建阶段报告草稿，校验显式绑定资源归属并提取正文中的有效锚点。
func (s *ReportSvc) CreateReport(ctx context.Context, projectID string, in CreateReportInput) (StageReportDTO, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return StageReportDTO{}, BadRequest("报告标题不能为空")
	}
	stage, err := s.resolveStage(ctx, projectID, in.StageID)
	if err != nil {
		return StageReportDTO{}, err
	}

	boundPapers := cleanStringSlice(in.BoundPaperIDs)
	boundExps := cleanStringSlice(in.BoundExpVersions)
	if err := s.validateExplicitBindings(ctx, projectID, boundPapers, boundExps); err != nil {
		return StageReportDTO{}, err
	}

	mergedPapers, mergedExps, err := s.mergeBindingsFromTexts(ctx, projectID, boundPapers, boundExps, in.BackgroundMd, in.ResultsMd, in.NextPlanMd)
	if err != nil {
		return StageReportDTO{}, err
	}

	rep := model.StageReport{
		ID:                   newReportID(),
		ProjectID:            projectID,
		StageID:              stageIDOf(stage),
		Title:                title,
		BackgroundMd:         in.BackgroundMd,
		ResultsMd:            in.ResultsMd,
		NextPlanMd:           in.NextPlanMd,
		BoundPaperIDsJSON:    mustMarshalJSON(mergedPapers),
		BoundExpVersionsJSON: mustMarshalJSON(mergedExps),
		ReviewStatus:         "draft",
		SubmittedAt:          nil,
	}
	if err := s.DB.WithContext(ctx).Create(&rep).Error; err != nil {
		return StageReportDTO{}, err
	}
	return s.hydrateReport(ctx, projectID, rep)
}

// UpdateReport 编辑阶段报告草稿；若报告已提交冻结或发生并发写冲突则返回 409/40901，绝不反向修改实验数据。
func (s *ReportSvc) UpdateReport(ctx context.Context, projectID, reportID string, in UpdateReportInput) (StageReportDTO, error) {
	var rep model.StageReport
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", reportID).
		Take(&rep).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return StageReportDTO{}, NotFound("找不到已授权的阶段报告")
	}
	if err != nil {
		return StageReportDTO{}, err
	}
	if rep.ReviewStatus != "draft" {
		return StageReportDTO{}, Conflict("已提交的报告处于冻结只读状态，禁止修改")
	}
	if !matchesExpectedDraft(rep, in.expectedDraft()) {
		return StageReportDTO{}, Conflict("报告草稿已被其他窗口更新，请刷新核对最新内容后再保存")
	}
	orig := rep

	if in.StageID != nil {
		stage, err := s.resolveStage(ctx, projectID, *in.StageID)
		if err != nil {
			return StageReportDTO{}, err
		}
		// 空字符串表示手动解绑；resolveStage 对未绑定返回 nil，这里必须经 stageIDOf 转换。
		rep.StageID = stageIDOf(stage)
	}
	if in.Title != nil {
		trimmed := strings.TrimSpace(*in.Title)
		if trimmed == "" {
			return StageReportDTO{}, BadRequest("报告标题不能为空")
		}
		rep.Title = trimmed
	}
	if in.BackgroundMd != nil {
		rep.BackgroundMd = *in.BackgroundMd
	}
	if in.ResultsMd != nil {
		rep.ResultsMd = *in.ResultsMd
	}
	if in.NextPlanMd != nil {
		rep.NextPlanMd = *in.NextPlanMd
	}

	boundPapers := parseStringArray(rep.BoundPaperIDsJSON)
	boundExps := parseStringArray(rep.BoundExpVersionsJSON)
	if in.BoundPaperIDs != nil {
		boundPapers = cleanStringSlice(*in.BoundPaperIDs)
	}
	if in.BoundExpVersions != nil {
		boundExps = cleanStringSlice(*in.BoundExpVersions)
	}
	if in.BoundPaperIDs != nil || in.BoundExpVersions != nil {
		if err := s.validateExplicitBindings(ctx, projectID, boundPapers, boundExps); err != nil {
			return StageReportDTO{}, err
		}
	}

	mergedPapers, mergedExps, err := s.mergeBindingsFromTexts(ctx, projectID, boundPapers, boundExps, rep.BackgroundMd, rep.ResultsMd, rep.NextPlanMd)
	if err != nil {
		return StageReportDTO{}, err
	}
	rep.BoundPaperIDsJSON = mustMarshalJSON(mergedPapers)
	rep.BoundExpVersionsJSON = mustMarshalJSON(mergedExps)

	res := s.DB.WithContext(ctx).
		Model(&model.StageReport{}).
		Scopes(model.ScopeByProject(projectID)).
		Where(
			"id = ? AND review_status = 'draft' AND title = ? AND background_md = ? AND results_md = ? AND next_plan_md = ? AND bound_paper_ids_json = ? AND bound_exp_versions_json = ? AND stage_id = ?",
			reportID,
			orig.Title,
			orig.BackgroundMd,
			orig.ResultsMd,
			orig.NextPlanMd,
			orig.BoundPaperIDsJSON,
			orig.BoundExpVersionsJSON,
			orig.StageID,
		).
		Updates(map[string]any{
			"stage_id":                rep.StageID,
			"title":                   rep.Title,
			"background_md":           rep.BackgroundMd,
			"results_md":              rep.ResultsMd,
			"next_plan_md":            rep.NextPlanMd,
			"bound_paper_ids_json":    rep.BoundPaperIDsJSON,
			"bound_exp_versions_json": rep.BoundExpVersionsJSON,
		})
	if res.Error != nil {
		return StageReportDTO{}, res.Error
	}
	if res.RowsAffected == 0 {
		var latest model.StageReport
		reErr := s.DB.WithContext(ctx).
			Scopes(model.ScopeByProject(projectID)).
			Where("id = ?", reportID).
			Take(&latest).Error
		if errors.Is(reErr, gorm.ErrRecordNotFound) {
			return StageReportDTO{}, NotFound("找不到已授权的阶段报告")
		}
		if reErr != nil {
			return StageReportDTO{}, reErr
		}
		if latest.ReviewStatus != "draft" {
			return StageReportDTO{}, Conflict("已提交的报告处于冻结只读状态，禁止修改")
		}
		if !sameReportDraftContent(latest, rep) {
			return StageReportDTO{}, Conflict("报告草稿已被其他窗口并发更新，请刷新后重试")
		}
		rep = latest
	}

	return s.hydrateReport(ctx, projectID, rep)
}

// GenerateReport 汇总本课题授权文献与实验版本生成带内联引用锚点的阶段报告草稿。
func (s *ReportSvc) GenerateReport(ctx context.Context, projectID string, in GenerateReportInput, traceID string) (StageReportDTO, error) {
	var proj model.Project
	if err := s.DB.WithContext(ctx).Where("id = ?", projectID).Take(&proj).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return StageReportDTO{}, NotFound("找不到已授权的课题")
		}
		return StageReportDTO{}, err
	}

	stage, err := s.resolveStage(ctx, projectID, in.StageID)
	if err != nil {
		return StageReportDTO{}, err
	}
	papers, err := s.resolveReportPapers(ctx, projectID, in.PaperIDs)
	if err != nil {
		return StageReportDTO{}, err
	}
	exps, err := s.resolveReportExperiments(ctx, projectID, in.ExperimentIDs)
	if err != nil {
		return StageReportDTO{}, err
	}
	// 绑定阶段且未显式指定实验版本时，只汇总实验编号与该阶段任务编号相同的版本。
	if stage != nil && len(cleanStringSlice(in.ExperimentIDs)) == 0 {
		exps = filterExperimentsByStage(exps, stage.TaskCode)
	}
	var files []model.StageFile
	if stage != nil {
		if err := s.DB.WithContext(ctx).
			Scopes(model.ScopeByProject(projectID)).
			Where("stage_id = ?", stage.ID).
			Order("created_at ASC, id ASC").
			Find(&files).Error; err != nil {
			return StageReportDTO{}, err
		}
	}

	// 读取论文页码用于生成真实可核验锚点
	pagesByPaper := map[string][]model.PaperPage{}
	if len(papers) > 0 {
		pids := make([]string, 0, len(papers))
		for _, p := range papers {
			pids = append(pids, p.ID)
		}
		var allPages []model.PaperPage
		if err := s.DB.WithContext(ctx).
			Scopes(model.ScopeByProject(projectID)).
			Where("paper_id IN ?", pids).
			Order("paper_id ASC, page_no ASC").
			Find(&allPages).Error; err != nil {
			return StageReportDTO{}, err
		}
		for _, pg := range allPages {
			pagesByPaper[pg.PaperID] = append(pagesByPaper[pg.PaperID], pg)
		}
	}

	var title, backgroundMd, resultsMd, nextPlanMd string
	if s.Cfg.Router.Mode == "live" {
		prompt := buildReportPrompt(proj, stage, papers, pagesByPaper, exps, files)
		outText, err := invokeLongContext(ctx, s.DB, s.Cfg, s.Model, s.IsTemporary, projectID, traceID, "report_generate", prompt)
		if err != nil {
			return StageReportDTO{}, err
		}
		var parsed struct {
			Title        string `json:"title"`
			BackgroundMd string `json:"background_md"`
			ResultsMd    string `json:"results_md"`
			NextPlanMd   string `json:"next_plan_md"`
		}
		payload, ok := extractJSONPayload(outText)
		if !ok || json.Unmarshal(payload, &parsed) != nil || strings.TrimSpace(parsed.BackgroundMd) == "" {
			return StageReportDTO{}, UpstreamUnavailable("模型返回报告格式无效，请稍后重试")
		}
		title = strings.TrimSpace(parsed.Title)
		backgroundMd = strings.TrimSpace(parsed.BackgroundMd)
		resultsMd = strings.TrimSpace(parsed.ResultsMd)
		nextPlanMd = strings.TrimSpace(parsed.NextPlanMd)
	} else {
		start := time.Now()
		title, backgroundMd, resultsMd, nextPlanMd = buildDeterministicReport(proj, stage, papers, pagesByPaper, exps, files)
		_ = recordMockCallLog(ctx, s.DB, s.Cfg, projectID, traceID, "report_generate", time.Since(start).Milliseconds())
	}

	if title == "" {
		title = proj.Name + "阶段研究报告草稿"
	}

	boundPapers := make([]string, 0, len(papers))
	for _, p := range papers {
		boundPapers = append(boundPapers, p.ID)
	}
	boundExps := make([]string, 0, len(exps))
	for _, e := range exps {
		boundExps = append(boundExps, fmt.Sprintf("%s %s", e.ExpCode, e.VersionTag))
	}
	mergedPapers, mergedExps, err := s.mergeBindingsFromTexts(ctx, projectID, boundPapers, boundExps, backgroundMd, resultsMd, nextPlanMd)
	if err != nil {
		return StageReportDTO{}, err
	}

	rep := model.StageReport{
		ID:                   newReportID(),
		ProjectID:            projectID,
		StageID:              stageIDOf(stage),
		Title:                title,
		BackgroundMd:         backgroundMd,
		ResultsMd:            resultsMd,
		NextPlanMd:           nextPlanMd,
		BoundPaperIDsJSON:    mustMarshalJSON(mergedPapers),
		BoundExpVersionsJSON: mustMarshalJSON(mergedExps),
		ReviewStatus:         "draft",
		SubmittedAt:          nil,
	}
	if err := s.DB.WithContext(ctx).Create(&rep).Error; err != nil {
		return StageReportDTO{}, err
	}
	return s.hydrateReport(ctx, projectID, rep)
}

// SubmitReport 固化关联文献与实验版本快照并冻结报告（同版本幂等，草稿漂移冲突返回 409；绝不反向修改 experiments.synced_to_mentor）。
func (s *ReportSvc) SubmitReport(ctx context.Context, projectID, reportID string, opts ...SubmitReportInput) (StageReportDTO, error) {
	var expected SubmitReportInput
	if len(opts) > 0 {
		expected = opts[0]
	}

	var rep model.StageReport
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", reportID).
		Take(&rep).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return StageReportDTO{}, NotFound("找不到已授权的阶段报告")
	}
	if err != nil {
		return StageReportDTO{}, err
	}

	if !matchesExpectedDraft(rep, expected) {
		if rep.ReviewStatus != "draft" {
			return StageReportDTO{}, Conflict("报告已被其他窗口更新并冻结，请刷新查看最新快照")
		}
		return StageReportDTO{}, Conflict("报告草稿已被其他窗口更新，请刷新核对最新内容后再提交")
	}

	// 同版本重复 submit 幂等返回既有冻结快照，不覆写 submitted_at
	if rep.ReviewStatus != "draft" {
		return s.hydrateReport(ctx, projectID, rep)
	}
	orig := rep

	mergedPapers, mergedExps, err := s.mergeBindingsFromTexts(
		ctx,
		projectID,
		parseStringArray(rep.BoundPaperIDsJSON),
		parseStringArray(rep.BoundExpVersionsJSON),
		rep.BackgroundMd,
		rep.ResultsMd,
		rep.NextPlanMd,
	)
	if err != nil {
		return StageReportDTO{}, err
	}

	now := displayNow()
	rep.BoundPaperIDsJSON = mustMarshalJSON(mergedPapers)
	rep.BoundExpVersionsJSON = mustMarshalJSON(mergedExps)
	rep.ReviewStatus = "submitted"
	rep.SubmittedAt = &now

	res := s.DB.WithContext(ctx).
		Model(&model.StageReport{}).
		Scopes(model.ScopeByProject(projectID)).
		Where(
			"id = ? AND review_status = 'draft' AND stage_id = ? AND title = ? AND background_md = ? AND results_md = ? AND next_plan_md = ? AND bound_paper_ids_json = ? AND bound_exp_versions_json = ?",
			reportID,
			orig.StageID,
			orig.Title,
			orig.BackgroundMd,
			orig.ResultsMd,
			orig.NextPlanMd,
			orig.BoundPaperIDsJSON,
			orig.BoundExpVersionsJSON,
		).
		Updates(map[string]any{
			"bound_paper_ids_json":    rep.BoundPaperIDsJSON,
			"bound_exp_versions_json": rep.BoundExpVersionsJSON,
			"review_status":           "submitted",
			"submitted_at":            now,
			"synced_to_mentor":        true,
			"synced_at":               now,
		})
	rep.SyncedToMentor = true
	rep.SyncedAt = &now
	if res.Error != nil {
		return StageReportDTO{}, res.Error
	}
	if res.RowsAffected == 0 {
		var latest model.StageReport
		reErr := s.DB.WithContext(ctx).
			Scopes(model.ScopeByProject(projectID)).
			Where("id = ?", reportID).
			Take(&latest).Error
		if errors.Is(reErr, gorm.ErrRecordNotFound) {
			return StageReportDTO{}, NotFound("找不到已授权的阶段报告")
		}
		if reErr != nil {
			return StageReportDTO{}, reErr
		}
		if latest.ReviewStatus != "draft" &&
			sameReportDraftContent(latest, rep) {
			return s.hydrateReport(ctx, projectID, latest)
		}
		return StageReportDTO{}, Conflict("报告草稿在提交期间发生变更，请刷新核对最新内容后再提交")
	}

	return s.hydrateReport(ctx, projectID, rep)
}

// FreezeReport 确认内容并冻结阶段报告为本地只读状态（review_status='frozen'），不会自动上传至导师端。
func (s *ReportSvc) FreezeReport(ctx context.Context, projectID, reportID string, in SubmitReportInput) (StageReportDTO, error) {
	var rep model.StageReport
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", reportID).
		Take(&rep).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return StageReportDTO{}, NotFound("找不到已授权的阶段报告")
	}
	if err != nil {
		return StageReportDTO{}, err
	}
	if rep.ReviewStatus != "draft" {
		return s.hydrateReport(ctx, projectID, rep)
	}
	if !matchesExpectedDraft(rep, in) {
		return StageReportDTO{}, Conflict("报告草稿在确认冻结前已发生变更，请刷新核对最新内容后再冻结")
	}

	mergedPapers, mergedExps, err := s.mergeBindingsFromTexts(
		ctx,
		projectID,
		parseStringArray(rep.BoundPaperIDsJSON),
		parseStringArray(rep.BoundExpVersionsJSON),
		rep.BackgroundMd,
		rep.ResultsMd,
		rep.NextPlanMd,
	)
	if err != nil {
		return StageReportDTO{}, err
	}
	now := model.Now()
	rep.BoundPaperIDsJSON = mustMarshalJSON(mergedPapers)
	rep.BoundExpVersionsJSON = mustMarshalJSON(mergedExps)
	rep.ReviewStatus = "frozen"
	rep.SubmittedAt = &now
	rep.SyncedToMentor = false
	rep.SyncedAt = nil

	if err := s.DB.WithContext(ctx).
		Model(&model.StageReport{}).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", reportID).
		Updates(map[string]any{
			"bound_paper_ids_json":    rep.BoundPaperIDsJSON,
			"bound_exp_versions_json": rep.BoundExpVersionsJSON,
			"review_status":           "frozen",
			"submitted_at":            now,
			"synced_to_mentor":        false,
			"synced_at":               nil,
		}).Error; err != nil {
		return StageReportDTO{}, err
	}
	return s.hydrateReport(ctx, projectID, rep)
}

// UnfreezeReport 解冻已冻结报告，恢复为可编辑草稿状态（同时撤回导师端可见标记，待修改重新确认后再上传）。
func (s *ReportSvc) UnfreezeReport(ctx context.Context, projectID, reportID string) (StageReportDTO, error) {
	var rep model.StageReport
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", reportID).
		Take(&rep).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return StageReportDTO{}, NotFound("找不到已授权的阶段报告")
	}
	if err != nil {
		return StageReportDTO{}, err
	}
	rep.ReviewStatus = "draft"
	rep.SyncedToMentor = false
	rep.SyncedAt = nil
	if err := s.DB.WithContext(ctx).
		Model(&model.StageReport{}).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", reportID).
		Updates(map[string]any{
			"review_status":    "draft",
			"synced_to_mentor": false,
			"synced_at":        nil,
		}).Error; err != nil {
		return StageReportDTO{}, err
	}
	return s.hydrateReport(ctx, projectID, rep)
}

// SyncReportToMentor 将已确认冻结的阶段报告显式上传同步至导师端。
func (s *ReportSvc) SyncReportToMentor(ctx context.Context, projectID, reportID string) (StageReportDTO, error) {
	var rep model.StageReport
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", reportID).
		Take(&rep).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return StageReportDTO{}, NotFound("找不到已授权的阶段报告")
	}
	if err != nil {
		return StageReportDTO{}, err
	}
	if rep.ReviewStatus == "draft" {
		return StageReportDTO{}, BadRequest("请先点击「内容确认冻结报告」锁定内容后再上传至导师端")
	}
	now := model.Now()
	rep.ReviewStatus = "submitted"
	rep.SyncedToMentor = true
	rep.SyncedAt = &now
	if rep.SubmittedAt == nil {
		rep.SubmittedAt = &now
	}
	if err := s.DB.WithContext(ctx).
		Model(&model.StageReport{}).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", reportID).
		Updates(map[string]any{
			"review_status":    "submitted",
			"synced_to_mentor": true,
			"synced_at":        now,
			"submitted_at":     rep.SubmittedAt,
		}).Error; err != nil {
		return StageReportDTO{}, err
	}
	return s.hydrateReport(ctx, projectID, rep)
}

func matchesExpectedDraft(rep model.StageReport, exp SubmitReportInput) bool {
	// 所属阶段与正文一样属于草稿内容：阶段被其他窗口改动后，旧页面不能再按旧版本保存或提交。
	if exp.ExpectedStageID != nil && *exp.ExpectedStageID != rep.StageID {
		return false
	}
	if exp.ExpectedTitle != nil && *exp.ExpectedTitle != rep.Title {
		return false
	}
	if exp.ExpectedBackgroundMd != nil && *exp.ExpectedBackgroundMd != rep.BackgroundMd {
		return false
	}
	if exp.ExpectedResultsMd != nil && *exp.ExpectedResultsMd != rep.ResultsMd {
		return false
	}
	if exp.ExpectedNextPlanMd != nil && *exp.ExpectedNextPlanMd != rep.NextPlanMd {
		return false
	}
	if exp.ExpectedBoundPaperIDs != nil {
		actualPapers := dedupeStrings(cleanStringSlice(parseStringArray(rep.BoundPaperIDsJSON)))
		wantPapers := dedupeStrings(cleanStringSlice(*exp.ExpectedBoundPaperIDs))
		if !equalStringSlices(actualPapers, wantPapers) {
			return false
		}
	}
	if exp.ExpectedBoundExpVersions != nil {
		actualExps := dedupeStrings(cleanStringSlice(parseStringArray(rep.BoundExpVersionsJSON)))
		wantExps := dedupeStrings(cleanStringSlice(*exp.ExpectedBoundExpVersions))
		if !equalStringSlices(actualExps, wantExps) {
			return false
		}
	}
	return true
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameReportDraftContent(a, b model.StageReport) bool {
	return a.StageID == b.StageID &&
		a.Title == b.Title &&
		a.BackgroundMd == b.BackgroundMd &&
		a.ResultsMd == b.ResultsMd &&
		a.NextPlanMd == b.NextPlanMd &&
		a.BoundPaperIDsJSON == b.BoundPaperIDsJSON &&
		a.BoundExpVersionsJSON == b.BoundExpVersionsJSON
}

// --- 内部校验、合并与 DTO 派生 ---

// resolveStage 校验报告绑定的排期阶段属于当前课题；未绑定（空字符串）时返回 nil。
func (s *ReportSvc) resolveStage(ctx context.Context, projectID, stageID string) (*model.PlanStage, error) {
	stageID = strings.TrimSpace(stageID)
	if stageID == "" {
		return nil, nil
	}
	var stage model.PlanStage
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", stageID).
		Take(&stage).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, BadRequest("所选排期阶段不属于当前课题或已被移除")
	}
	if err != nil {
		return nil, err
	}
	return &stage, nil
}

func filterExperimentsByStage(exps []ExperimentDTO, taskCode string) []ExperimentDTO {
	taskCode = strings.TrimSpace(taskCode)
	if taskCode == "" {
		return exps
	}
	out := make([]ExperimentDTO, 0, len(exps))
	for _, e := range exps {
		if strings.TrimSpace(e.ExpCode) == taskCode {
			out = append(out, e)
		}
	}
	return out
}

// stageIDOf maps an unbound stage (nil) to the empty string stored in the database.
func stageIDOf(stage *model.PlanStage) string {
	if stage == nil {
		return ""
	}
	return stage.ID
}

// stageTitle strips a repeated leading task code: seeded titles look like "E01 统一评测集与基线".
func stageTitle(stage *model.PlanStage) string {
	if stage == nil {
		return ""
	}
	code := strings.TrimSpace(stage.TaskCode)
	title := strings.TrimSpace(stage.Title)
	if code != "" && strings.HasPrefix(title, code) {
		return strings.TrimSpace(strings.TrimPrefix(title, code))
	}
	return title
}

func (s *ReportSvc) validateExplicitBindings(ctx context.Context, projectID string, paperIDs, expVersions []string) error {
	if len(paperIDs) > 0 {
		unique := dedupeStrings(paperIDs)
		var count int64
		if err := s.DB.WithContext(ctx).
			Model(&model.Paper{}).
			Scopes(model.ScopeByProject(projectID)).
			Where("id IN ? AND parse_status NOT IN ('deleting','deleted')", unique).
			Count(&count).Error; err != nil {
			return err
		}
		if int(count) != len(unique) {
			return ForbiddenScope("绑定的文献不属于当前课题或已移除")
		}
	}
	for _, ev := range expVersions {
		parts := strings.Fields(ev)
		if len(parts) == 2 {
			ok, err := s.Evidence.VerifyExperiment(ctx, projectID, parts[0], parts[1])
			if err != nil {
				return err
			}
			if !ok {
				return ForbiddenScope(fmt.Sprintf("绑定的实验版本 %s 不属于当前课题或不存在", ev))
			}
		} else if len(parts) == 1 {
			ok, err := s.Evidence.VerifyExperiment(ctx, projectID, parts[0], "")
			if err != nil {
				return err
			}
			if !ok {
				return ForbiddenScope(fmt.Sprintf("绑定的实验 %s 不属于当前课题或不存在", ev))
			}
		}
	}
	return nil
}

func (s *ReportSvc) mergeBindingsFromTexts(
	ctx context.Context,
	projectID string,
	basePapers, baseExps []string,
	texts ...string,
) ([]string, []string, error) {
	papers := dedupeStrings(basePapers)
	exps := dedupeStrings(baseExps)
	paperSeen := toStringSet(papers)
	expSeen := toStringSet(exps)

	citations, err := s.Evidence.VerifyAnchors(ctx, projectID, texts...)
	if err != nil {
		return nil, nil, err
	}
	for _, ref := range citations {
		if !ref.Verified {
			continue
		}
		switch ref.Kind {
		case "paper":
			if !paperSeen[ref.TargetID] {
				paperSeen[ref.TargetID] = true
				papers = append(papers, ref.TargetID)
			}
		case "experiment":
			var exp model.Experiment
			if err := s.DB.WithContext(ctx).
				Scopes(model.ScopeByProject(projectID)).
				Where("id = ?", ref.TargetID).
				Take(&exp).Error; err == nil {
				tag := fmt.Sprintf("%s %s", exp.ExpCode, exp.VersionTag)
				if !expSeen[tag] {
					expSeen[tag] = true
					exps = append(exps, tag)
				}
			}
		}
	}
	return papers, exps, nil
}

func (s *ReportSvc) resolveReportPapers(ctx context.Context, projectID string, requested []string) ([]model.Paper, error) {
	cleaned := dedupeStrings(cleanStringSlice(requested))
	if len(cleaned) == 0 {
		var papers []model.Paper
		err := s.DB.WithContext(ctx).
			Scopes(model.ScopeByProject(projectID)).
			Where("parse_status = 'ready'").
			Order("code ASC, id ASC").
			Find(&papers).Error
		return papers, err
	}
	var papers []model.Paper
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id IN ? AND parse_status NOT IN ('deleting','deleted')", cleaned).
		Find(&papers).Error; err != nil {
		return nil, err
	}
	if len(papers) != len(cleaned) {
		return nil, ForbiddenScope("指定文献不属于当前课题或已移除")
	}
	byID := make(map[string]model.Paper, len(papers))
	for _, p := range papers {
		byID[p.ID] = p
	}
	ordered := make([]model.Paper, 0, len(cleaned))
	for _, id := range cleaned {
		ordered = append(ordered, byID[id])
	}
	return ordered, nil
}

func (s *ReportSvc) resolveReportExperiments(ctx context.Context, projectID string, requested []string) ([]ExperimentDTO, error) {
	cleaned := dedupeStrings(cleanStringSlice(requested))
	all, err := s.Experiments.ListExperiments(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if len(cleaned) == 0 {
		return all, nil
	}
	byID := make(map[string]ExperimentDTO, len(all))
	for _, e := range all {
		byID[e.ID] = e
	}
	selected := make([]ExperimentDTO, 0, len(cleaned))
	for _, id := range cleaned {
		item, ok := byID[id]
		if !ok {
			return nil, ForbiddenScope("指定实验版本不属于当前课题或不存在")
		}
		selected = append(selected, item)
	}
	return selected, nil
}

func (s *ReportSvc) hydrateReports(ctx context.Context, projectID string, items []model.StageReport) ([]StageReportDTO, error) {
	out := make([]StageReportDTO, 0, len(items))
	for _, item := range items {
		dto, err := s.hydrateReport(ctx, projectID, item)
		if err != nil {
			return nil, err
		}
		out = append(out, dto)
	}
	return out, nil
}

func (s *ReportSvc) hydrateReport(ctx context.Context, projectID string, rep model.StageReport) (StageReportDTO, error) {
	boundPaperIDs := parseStringArray(rep.BoundPaperIDsJSON)
	boundExpVersions := parseStringArray(rep.BoundExpVersionsJSON)

	// 1. 派生 bound_paper_labels（对已删文献保留来源已移除提示）
	boundPaperLabels := make([]string, 0, len(boundPaperIDs))
	if len(boundPaperIDs) > 0 {
		var papers []model.Paper
		if err := s.DB.WithContext(ctx).
			Scopes(model.ScopeByProject(projectID)).
			Where("id IN ?", boundPaperIDs).
			Find(&papers).Error; err != nil {
			return StageReportDTO{}, err
		}
		byID := make(map[string]model.Paper, len(papers))
		for _, p := range papers {
			byID[p.ID] = p
		}
		for _, pid := range boundPaperIDs {
			p, ok := byID[pid]
			if !ok {
				boundPaperLabels = append(boundPaperLabels, pid+"（来源已移除）")
			} else if p.ParseStatus == "deleting" || p.ParseStatus == "deleted" {
				boundPaperLabels = append(boundPaperLabels, p.Code+"（来源已移除）")
			} else {
				boundPaperLabels = append(boundPaperLabels, p.Code)
			}
		}
	}

	// 2. 实时核验正文内联锚点（含已删文献 source_removed 自动感知）
	citations, err := s.Evidence.VerifyAnchors(ctx, projectID, rep.BackgroundMd, rep.ResultsMd, rep.NextPlanMd)
	if err != nil {
		return StageReportDTO{}, err
	}

	// 3. 派生 pending_exp_note（不修改 experiments，仅只读检查未同步版本与设计提醒）
	pendingExpNote := s.derivePendingExpNote(ctx, projectID, boundExpVersions)

	return StageReportDTO{
		ID:               rep.ID,
		ProjectID:        rep.ProjectID,
		StageID:          rep.StageID,
		Title:            rep.Title,
		BackgroundMd:     rep.BackgroundMd,
		ResultsMd:        rep.ResultsMd,
		NextPlanMd:       rep.NextPlanMd,
		BoundPaperIDs:    boundPaperIDs,
		BoundPaperLabels: boundPaperLabels,
		BoundExpVersions: boundExpVersions,
		PendingExpNote:   pendingExpNote,
		ReviewStatus:     rep.ReviewStatus,
		SubmittedAt:      rep.SubmittedAt,
		SyncedToMentor:   rep.SyncedToMentor,
		SyncedAt:         rep.SyncedAt,
		Citations:        citations,
	}, nil
}

func (s *ReportSvc) derivePendingExpNote(ctx context.Context, projectID string, boundExpVersions []string) string {
	var allExps []model.Experiment
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Order("exp_code ASC, version_tag ASC").
		Find(&allExps).Error; err != nil || len(allExps) == 0 {
		return ""
	}

	boundSet := toStringSet(boundExpVersions)
	unsynced := make([]string, 0)
	alerts := make([]string, 0)
	for _, e := range allExps {
		tag := fmt.Sprintf("%s %s", e.ExpCode, e.VersionTag)
		inScope := len(boundSet) == 0 || boundSet[tag]
		if !inScope {
			continue
		}
		if !e.SyncedToMentor {
			unsynced = append(unsynced, tag)
		}
		if strings.TrimSpace(e.DesignAlert) != "" {
			alerts = append(alerts, fmt.Sprintf("%s：%s", tag, strings.TrimSpace(e.DesignAlert)))
		}
	}

	notes := make([]string, 0, 2)
	if len(unsynced) > 0 {
		notes = append(notes, fmt.Sprintf("关联实验 %s 尚未同步至导师端（提交报告不会自动同步实验记录，如需导师核查请在实验档案中手动同步）", strings.Join(unsynced, "、")))
	}
	if len(alerts) > 0 {
		notes = append(notes, strings.Join(alerts, "；"))
	}
	return strings.Join(notes, "；")
}

// --- 确定性 Mock 报告生成器 & Live Prompt ---

func buildDeterministicReport(
	proj model.Project,
	stage *model.PlanStage,
	papers []model.Paper,
	pagesByPaper map[string][]model.PaperPage,
	exps []ExperimentDTO,
	files []model.StageFile,
) (title, backgroundMd, resultsMd, nextPlanMd string) {
	title = proj.Name + "阶段研究报告草稿"
	if stage != nil {
		title = fmt.Sprintf("%s 阶段报告：%s", strings.TrimSpace(stage.TaskCode), stageTitle(stage))
	}

	var bgParts []string
	if stage != nil {
		bgParts = append(bgParts, fmt.Sprintf("本报告对应进度排期中的阶段 **%s %s**（%s），预期交付为「%s」。", stage.TaskCode, stageTitle(stage), stage.WeekRange, fallbackText(stage.Deliverable, "见进度排期")))
	}
	if q := strings.TrimSpace(proj.ResearchQuestion); q != "" {
		bgParts = append(bgParts, fmt.Sprintf("本阶段围绕核心研究问题「%s」开展文献调研与方案验证。", q))
	} else {
		bgParts = append(bgParts, fmt.Sprintf("本阶段围绕课题《%s》开展文献调研与阶段性实验分析。", proj.Name))
	}
	for i, p := range papers {
		if i >= 3 {
			break
		}
		pages := pagesByPaper[p.ID]
		anchor := ""
		if len(pages) > 0 {
			pg := pages[0].PageNo
			anchor = fmt.Sprintf(" [[paper:%s:%d|%s p.%d]]", p.ID, pg, p.Code, pg)
		}
		desc := strings.TrimSpace(p.Focus)
		if desc == "" {
			desc = p.Title
		}
		bgParts = append(bgParts, fmt.Sprintf("%s 关注「%s」，其主要局限在于%s%s。", p.Code, desc, fallbackText(p.Limitation, "仍需在受限算力下验证"), anchor))
	}
	backgroundMd = strings.Join(bgParts, " ")

	if len(exps) == 0 {
		resultsMd = "当前课题暂无已归档的实验版本，待完成基线复现后补充定量对比指标。"
	} else {
		var resParts []string
		for _, e := range exps {
			anchor := fmt.Sprintf("[[exp:%s:%s|实验 %s %s]]", e.ID, e.VersionTag, e.ExpCode, e.VersionTag)
			line := fmt.Sprintf("完成 %s（%s），%s %s。", e.Title, fallbackText(e.DatasetVersion, "标准评测集"), fallbackText(e.Summary, "已记录完整对照指标"), anchor)
			resParts = append(resParts, line)
		}
		resultsMd = strings.Join(resParts, " ")
	}
	// 归档的阶段成果文件以可核验锚点列出，便于导师从报告直接回到文件。
	if len(files) > 0 {
		fileParts := make([]string, 0, len(files))
		for _, f := range files {
			fileParts = append(fileParts, fmt.Sprintf("%s [[file:%s|%s]]", f.FileName, f.ID, f.FileName))
		}
		resultsMd = strings.TrimSpace(resultsMd + " 本阶段归档的成果文件：" + strings.Join(fileParts, "、") + "。")
	}

	var alerts []string
	for _, e := range exps {
		if strings.TrimSpace(e.DesignAlert) != "" {
			alerts = append(alerts, e.DesignAlert)
		}
	}
	if len(alerts) > 0 {
		nextPlanMd = "针对当前实验记录中的待完善点（" + strings.Join(alerts, "；") + "），下一阶段将补齐单变量消融对照与显著性检验，并更新阶段文档。"
	} else {
		nextPlanMd = "下一阶段将补齐多组消融实验与鲁棒性分析，并整理开题/中期评审所需图表。"
	}
	if stage != nil && strings.TrimSpace(stage.ProgressNote) != "" {
		nextPlanMd = fmt.Sprintf("阶段进度备注：%s。%s", strings.TrimSpace(stage.ProgressNote), nextPlanMd)
	}
	return title, backgroundMd, resultsMd, nextPlanMd
}

func buildReportPrompt(
	proj model.Project,
	stage *model.PlanStage,
	papers []model.Paper,
	pagesByPaper map[string][]model.PaperPage,
	exps []ExperimentDTO,
	files []model.StageFile,
) string {
	var b strings.Builder
	b.WriteString("你是严谨的学术阶段报告撰写助手。仅依据下方本课题授权文献、实验版本与阶段归档文件生成阶段报告草稿，严禁编造文献页码或实验指标。\n")
	b.WriteString("请在正文中适当嵌入引用锚点：文献锚点格式 [[paper:<paper_id>:<page_no>|<paper_code> p.<page_no>]]，实验锚点格式 [[exp:<exp_id>:<version_tag>|实验 <exp_code> <version_tag>]]，阶段文件锚点格式 [[file:<file_id>|<file_name>]]。\n")
	b.WriteString("仅返回严格 JSON：\n")
	b.WriteString(`{"title":"报告标题","background_md":"研究背景与问题界定","results_md":"实验设置与阶段结果","next_plan_md":"下一步实验计划"}` + "\n\n")
	fmt.Fprintf(&b, "课题：%s\n研究问题：%s\n算力条件：%s\n", proj.Name, proj.ResearchQuestion, proj.GPUSpec)
	if stage != nil {
		fmt.Fprintf(&b, "所属阶段：%s %s（%s，状态 %s）\n预期交付：%s\n进度备注：%s\n", stage.TaskCode, stageTitle(stage), stage.WeekRange, stage.Status, stage.Deliverable, stage.ProgressNote)
	}
	b.WriteString("\n[授权文献]\n")
	for _, p := range papers {
		fmt.Fprintf(&b, "- paper_id=%s code=%s title=%s focus=%s limitation=%s\n", p.ID, p.Code, p.Title, p.Focus, p.Limitation)
		for _, pg := range pagesByPaper[p.ID] {
			fmt.Fprintf(&b, "  [Page %d] %s\n", pg.PageNo, clipRunes(pg.Content, 160))
		}
	}
	b.WriteString("\n[授权实验版本]\n")
	for _, e := range exps {
		fmt.Fprintf(&b, "- exp_id=%s code=%s version=%s title=%s summary=%s alert=%s\n", e.ID, e.ExpCode, e.VersionTag, e.Title, e.Summary, e.DesignAlert)
	}
	if len(files) > 0 {
		b.WriteString("\n[本阶段归档成果文件]\n")
		for _, f := range files {
			fmt.Fprintf(&b, "- file_id=%s name=%s note=%s\n", f.ID, f.FileName, f.Note)
		}
	}
	return b.String()
}

func newReportID() string {
	return fmt.Sprintf("rep-z%019d-%s", time.Now().UTC().UnixNano(), model.ID()[:8])
}

func parseStringArray(raw string) []string {
	out := []string{}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	if out == nil {
		return []string{}
	}
	return out
}

func dedupeStrings(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func toStringSet(in []string) map[string]bool {
	set := make(map[string]bool, len(in))
	for _, s := range in {
		set[s] = true
	}
	return set
}

func fallbackText(s, def string) string {
	if trimmed := strings.TrimSpace(s); trimmed != "" {
		return trimmed
	}
	return def
}
