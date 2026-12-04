package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"researchai/internal/model"
)

type ResearchRecords struct {
	DB *gorm.DB
}

func (r ResearchRecords) ListExperiments(ctx context.Context, projectID string) ([]ExperimentDTO, error) {
	return loadProjectExperiments(ctx, r.DB, projectID, false)
}

func (r ResearchRecords) GetExperiment(ctx context.Context, projectID, id string) (ExperimentDTO, error) {
	experiments, err := loadProjectExperiments(ctx, r.DB, projectID, false, id)
	if err != nil {
		return ExperimentDTO{}, err
	}
	if len(experiments) == 0 {
		return ExperimentDTO{}, NotFound("实验版本不存在")
	}
	return experiments[0], nil
}

func (r ResearchRecords) CreateExperiment(ctx context.Context, projectID string, input ExternalArchiveMaterial) (ExperimentDTO, error) {
	experiment := archiveExperiment(projectID, input)
	if experiment.ExpCode == "" || experiment.Title == "" {
		return ExperimentDTO{}, BadRequest("实验编号和标题不能为空")
	}
	err := r.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		var versions []string
		if err := tx.Model(&model.Experiment{}).Where("project_id = ? AND exp_code = ?", projectID, experiment.ExpCode).
			Pluck("version_tag", &versions).Error; err != nil {
			return err
		}
		major, minor := 1, -1
		for _, tag := range versions {
			m, n, ok := parseVersionTag(tag)
			if ok && (m > major || (m == major && n > minor)) {
				major, minor = m, n
			}
		}
		experiment.VersionTag = fmt.Sprintf("v%d.%d", major, minor+1)
		return createArchiveExperiment(tx, &experiment, input.Metrics)
	})
	if err != nil {
		return ExperimentDTO{}, err
	}
	return r.GetExperiment(ctx, projectID, experiment.ID)
}

func (r ResearchRecords) SyncExperiment(ctx context.Context, projectID, id string) (ExperimentDTO, error) {
	if err := r.DB.WithContext(ctx).Model(&model.Experiment{}).
		Where("project_id = ? AND id = ? AND synced_to_mentor = ?", projectID, id, false).
		Updates(map[string]any{"synced_to_mentor": true, "synced_at": model.Now()}).Error; err != nil {
		return ExperimentDTO{}, err
	}
	return r.GetExperiment(ctx, projectID, id)
}

type ReportFields struct {
	Title        *string `json:"title"`
	BackgroundMd *string `json:"background_md"`
	ResultsMd    *string `json:"results_md"`
	NextPlanMd   *string `json:"next_plan_md"`
}

type GenerateReportInput struct {
	PaperIDs      []string `json:"paper_ids"`
	ExperimentIDs []string `json:"experiment_ids"`
}

func applyReportFields(report *model.StageReport, fields ReportFields) error {
	if fields.Title != nil {
		report.Title = strings.TrimSpace(*fields.Title)
	}
	if report.Title == "" {
		return BadRequest("报告标题不能为空")
	}
	if fields.BackgroundMd != nil {
		report.BackgroundMd = *fields.BackgroundMd
	}
	if fields.ResultsMd != nil {
		report.ResultsMd = *fields.ResultsMd
	}
	if fields.NextPlanMd != nil {
		report.NextPlanMd = *fields.NextPlanMd
	}
	return nil
}

func (r ResearchRecords) ListReports(ctx context.Context, projectID string) ([]StageReportDTO, error) {
	var rows []model.StageReport
	if err := r.DB.WithContext(ctx).Scopes(model.ScopeByProject(projectID)).
		Order("CASE WHEN review_status = 'draft' THEN 0 ELSE 1 END, submitted_at DESC, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	return hydrateStageReports(ctx, r.DB, projectID, rows)
}

func (r ResearchRecords) reportDTO(ctx context.Context, row model.StageReport) (StageReportDTO, error) {
	items, err := hydrateStageReports(ctx, r.DB, row.ProjectID, []model.StageReport{row})
	if err != nil {
		return StageReportDTO{}, err
	}
	return items[0], nil
}

func (r ResearchRecords) CreateReport(ctx context.Context, projectID string, fields ReportFields) (StageReportDTO, error) {
	row := model.StageReport{
		ID: "rep-" + model.ID()[:10], ProjectID: projectID, ReviewStatus: "draft",
		BoundPaperIDsJSON: "[]", BoundExpVersionsJSON: "[]",
	}
	if err := applyReportFields(&row, fields); err != nil {
		return StageReportDTO{}, err
	}
	if err := r.DB.WithContext(ctx).Create(&row).Error; err != nil {
		return StageReportDTO{}, err
	}
	return r.reportDTO(ctx, row)
}

func reportEvidenceText(value string) string {
	return strings.TrimSpace(reportCitationRe.ReplaceAllString(value, ""))
}

func reportExperimentLabel(code, version string) string {
	return code + " " + version
}

func (r ResearchRecords) GenerateReport(ctx context.Context, projectID string, input GenerateReportInput) (StageReportDTO, error) {
	db := r.DB.WithContext(ctx)
	var project model.Project
	if err := db.Where("id = ?", projectID).Take(&project).Error; err != nil {
		return StageReportDTO{}, err
	}
	var papers []model.Paper
	ready := db.Where("project_id = ? AND parse_status = 'ready'", projectID).Order("is_sample ASC, code, id")
	if len(input.PaperIDs) > 0 {
		ready = ready.Where("id IN ?", input.PaperIDs)
	} else {
		ready = ready.Limit(3)
	}
	if err := ready.Find(&papers).Error; err != nil {
		return StageReportDTO{}, err
	}
	if len(input.PaperIDs) > 0 && len(papers) != len(uniqueReportIDs(input.PaperIDs)) {
		return StageReportDTO{}, BadRequest("报告所选文献不存在或尚未就绪")
	}
	experiments, err := loadProjectExperiments(ctx, r.DB, projectID, false, input.ExperimentIDs...)
	if err != nil {
		return StageReportDTO{}, err
	}
	if len(input.ExperimentIDs) > 0 && len(experiments) != len(uniqueReportIDs(input.ExperimentIDs)) {
		return StageReportDTO{}, BadRequest("报告所选实验版本不存在")
	}
	if len(input.ExperimentIDs) == 0 {
		experiments = selectLatestExperimentsByCode(experiments)
	}

	var background, results, next strings.Builder
	fmt.Fprintf(&background, "## 研究问题\n\n%s\n\n## 文献依据\n\n", reportEvidenceText(project.ResearchQuestion))
	paperIDs := make([]string, 0, len(papers))
	for _, paper := range papers {
		paperIDs = append(paperIDs, paper.ID)
		var page model.PaperPage
		e := db.Where("project_id = ? AND paper_id = ? AND TRIM(content) <> ''", projectID, paper.ID).Order("page_no").Take(&page).Error
		if e == nil {
			fmt.Fprintf(&background, "- [[paper:%s:%d|%s p.%d]] %s\n", paper.ID, page.PageNo, paper.Code, page.PageNo, truncateRunes(reportEvidenceText(page.Content), 150))
		} else if !errors.Is(e, gorm.ErrRecordNotFound) {
			return StageReportDTO{}, e
		} else {
			fmt.Fprintf(&background, "- %s：待核对原文。\n", reportEvidenceText(paper.Title))
		}
	}
	if len(papers) == 0 {
		background.WriteString("待补充文献证据。\n")
	}

	results.WriteString("## 已归档实验\n\n")
	experimentIDs := make([]string, 0, len(experiments))
	for _, exp := range experiments {
		experimentIDs = append(experimentIDs, exp.ID)
	}
	metricsByExperiment := make(map[string][]model.ExperimentMetric)
	if len(experimentIDs) > 0 {
		var metrics []model.ExperimentMetric
		if err := db.Where("project_id = ? AND experiment_id IN ?", projectID, experimentIDs).Order("id").Find(&metrics).Error; err != nil {
			return StageReportDTO{}, err
		}
		for _, metric := range metrics {
			metricsByExperiment[metric.ExperimentID] = append(metricsByExperiment[metric.ExperimentID], metric)
		}
	}
	versions := make([]string, 0, len(experiments))
	for _, exp := range experiments {
		label := reportExperimentLabel(exp.ExpCode, exp.VersionTag)
		versions = append(versions, label)
		fmt.Fprintf(&results, "- [[exp:%s:%s|实验 %s]] %s\n", exp.ID, exp.VersionTag, label, reportEvidenceText(exp.Summary))
		for _, metric := range metricsByExperiment[exp.ID] {
			var values []string
			if metric.RecallAt10 != nil {
				values = append(values, fmt.Sprintf("召回率 %.1f%%", *metric.RecallAt10))
			}
			if metric.RankAcc != nil {
				values = append(values, fmt.Sprintf("准确率 %.1f%%", *metric.RankAcc))
			}
			if metric.LatencyMS != nil {
				values = append(values, fmt.Sprintf("延迟 %.1f ms", *metric.LatencyMS))
			}
			if len(values) > 0 {
				fmt.Fprintf(&results, "  - %s：%s。\n", reportEvidenceText(metric.GroupName), strings.Join(values, "，"))
			}
		}
	}
	if len(experiments) == 0 {
		results.WriteString("待补充实验结果。\n")
	}

	state, err := readScheduleState(db, projectID)
	if err != nil {
		return StageReportDTO{}, err
	}
	sortPlanStages(state.stages)
	next.WriteString("## 待完成任务\n\n")
	for _, stage := range state.stages {
		if stage.Status != "done" {
			fmt.Fprintf(&next, "- %s（%s），交付物：%s。\n", reportEvidenceText(stage.Title), reportEvidenceText(stage.WeekRange), reportEvidenceText(stage.Deliverable))
		}
	}
	paperJSON, _ := json.Marshal(paperIDs)
	versionJSON, _ := json.Marshal(versions)
	row := model.StageReport{
		ID: "rep-" + model.ID()[:10], ProjectID: projectID, Title: project.Name + " · 阶段报告",
		BackgroundMd: background.String(), ResultsMd: results.String(), NextPlanMd: next.String(),
		BoundPaperIDsJSON: string(paperJSON), BoundExpVersionsJSON: string(versionJSON),
		ModelUsed: "local-template", ReviewStatus: "draft",
	}
	if err := db.Create(&row).Error; err != nil {
		return StageReportDTO{}, err
	}
	return r.reportDTO(ctx, row)
}

func uniqueReportIDs(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

func readReport(tx *gorm.DB, projectID, id string) (model.StageReport, error) {
	var row model.StageReport
	err := tx.Where("project_id = ? AND id = ?", projectID, id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = NotFound("报告不存在")
	}
	return row, err
}

func (r ResearchRecords) UpdateReport(ctx context.Context, projectID, id string, fields ReportFields) (StageReportDTO, error) {
	var row model.StageReport
	err := r.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		var err error
		row, err = readReport(tx, projectID, id)
		if err != nil {
			return err
		}
		if row.ReviewStatus != "draft" {
			return Conflict("已提交的报告处于冻结只读状态")
		}
		if err := applyReportFields(&row, fields); err != nil {
			return err
		}
		return tx.Model(&row).Where("project_id = ?", projectID).Updates(map[string]any{
			"title": row.Title, "background_md": row.BackgroundMd, "results_md": row.ResultsMd, "next_plan_md": row.NextPlanMd,
		}).Error
	})
	if err != nil {
		return StageReportDTO{}, err
	}
	return r.reportDTO(ctx, row)
}

func (r ResearchRecords) SubmitReport(ctx context.Context, projectID, id string) (StageReportDTO, error) {
	var row model.StageReport
	err := r.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		var err error
		row, err = readReport(tx, projectID, id)
		if err != nil || row.ReviewStatus != "draft" {
			return err
		}
		var versions []string
		if err := json.Unmarshal([]byte(row.BoundExpVersionsJSON), &versions); err != nil {
			return err
		}
		now := model.Now()
		if len(versions) > 0 {
			if err := tx.Model(&model.Experiment{}).
				Where("project_id = ? AND synced_to_mentor = ? AND (exp_code || ' ' || version_tag) IN ?", projectID, false, versions).
				Updates(map[string]any{"synced_to_mentor": true, "synced_at": now}).Error; err != nil {
				return err
			}
		}
		row.ReviewStatus, row.SubmittedAt = "submitted", &now
		return tx.Model(&row).Where("project_id = ?", projectID).
			Updates(map[string]any{"review_status": row.ReviewStatus, "submitted_at": now}).Error
	})
	if err != nil {
		return StageReportDTO{}, err
	}
	return r.reportDTO(ctx, row)
}
