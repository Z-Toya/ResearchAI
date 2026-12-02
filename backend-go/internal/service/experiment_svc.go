package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"researchai/internal/model"
)

type CreateExperimentMetricInput struct {
	GroupName  string  `json:"group_name"`
	RecallAt10 float64 `json:"recall_at_10"`
	RankAcc    float64 `json:"rank_acc"`
	LatencyMS  float64 `json:"latency_ms"`
	RemarkTag  string  `json:"remark_tag"`
	IsOurs     bool    `json:"is_ours"`
}

type CreateExperimentInput struct {
	ExpCode         string                        `json:"exp_code"`
	Title           string                        `json:"title"`
	EnvParams       string                        `json:"env_params"`
	DatasetVersion  string                        `json:"dataset_version"`
	DatasetVerified *bool                         `json:"dataset_verified"`
	Summary         string                        `json:"summary"`
	DesignAlert     string                        `json:"design_alert"`
	Metrics         []CreateExperimentMetricInput `json:"metrics"`
}

// ExperimentSvc 管理只增不改的实验档案版本、指标表与导师同步状态。
type ExperimentSvc struct {
	DB *gorm.DB
}

var _ ExperimentQueryService = (*ExperimentSvc)(nil)

func NewExperimentService(db *gorm.DB) *ExperimentSvc {
	return &ExperimentSvc{DB: db}
}

// ListExperiments 列出本课题全部实验版本及其指标（按 exp_code 升序、版本号数值升序）。
func (s *ExperimentSvc) ListExperiments(ctx context.Context, projectID string) ([]ExperimentDTO, error) {
	var exps []model.Experiment
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Find(&exps).Error; err != nil {
		return nil, err
	}
	return s.hydrateExperiments(ctx, projectID, exps)
}

// GetExperiment 查询本课题单个实验版本详情（含全部指标行）。
func (s *ExperimentSvc) GetExperiment(ctx context.Context, projectID, expID string) (ExperimentDTO, error) {
	var exp model.Experiment
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", expID).
		Take(&exp).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ExperimentDTO{}, NotFound("找不到已授权的实验版本")
	}
	if err != nil {
		return ExperimentDTO{}, err
	}
	list, err := s.hydrateExperiments(ctx, projectID, []model.Experiment{exp})
	if err != nil {
		return ExperimentDTO{}, err
	}
	return list[0], nil
}

// CreateExperiment 新增实验版本（Append-only，自动按同 exp_code 最大版本递增 minor，历史版本不可改）。
func (s *ExperimentSvc) CreateExperiment(ctx context.Context, projectID string, in CreateExperimentInput) (ExperimentDTO, error) {
	expCode := strings.TrimSpace(in.ExpCode)
	title := strings.TrimSpace(in.Title)
	if expCode == "" || title == "" {
		return ExperimentDTO{}, BadRequest("exp_code 与 title 不能为空")
	}

	datasetVerified := strings.TrimSpace(in.DatasetVersion) != ""
	if in.DatasetVerified != nil {
		datasetVerified = *in.DatasetVerified
	}

	var created model.Experiment
	var createdMetrics []model.ExperimentMetric

	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existingTags []string
		if err := tx.Model(&model.Experiment{}).
			Scopes(model.ScopeByProject(projectID)).
			Where("exp_code = ?", expCode).
			Pluck("version_tag", &existingTags).Error; err != nil {
			return err
		}

		nextVersion := computeNextVersionTag(existingTags)
		created = model.Experiment{
			ID:              "exp-" + strings.ToLower(expCode) + "-" + model.ID(),
			ProjectID:       projectID,
			ExpCode:         expCode,
			VersionTag:      nextVersion,
			Title:           title,
			EnvParams:       strings.TrimSpace(in.EnvParams),
			DatasetVersion:  strings.TrimSpace(in.DatasetVersion),
			DatasetVerified: datasetVerified,
			Summary:         strings.TrimSpace(in.Summary),
			DesignAlert:     strings.TrimSpace(in.DesignAlert),
			SyncedToMentor:  false,
			SyncedAt:        nil,
		}
		if err := tx.Create(&created).Error; err != nil {
			if isUniqueConstraintError(err) {
				return Conflict("同实验编号版本发生并发冲突，请重试")
			}
			return err
		}

		createdMetrics = make([]model.ExperimentMetric, 0, len(in.Metrics))
		for _, m := range in.Metrics {
			groupName := strings.TrimSpace(m.GroupName)
			if groupName == "" {
				continue
			}
			recall := m.RecallAt10
			rankAcc := m.RankAcc
			latency := m.LatencyMS
			row := model.ExperimentMetric{
				ID:           "m-" + model.ID(),
				ProjectID:    projectID,
				ExperimentID: created.ID,
				GroupName:    groupName,
				RecallAt10:   &recall,
				RankAcc:      &rankAcc,
				LatencyMS:    &latency,
				RemarkTag:    strings.TrimSpace(m.RemarkTag),
				IsOurs:       m.IsOurs,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			createdMetrics = append(createdMetrics, row)
		}
		return nil
	})
	if err != nil {
		return ExperimentDTO{}, err
	}

	return toExperimentDTO(created, createdMetrics), nil
}

// SyncToMentor 将实验版本单向同步至导师端（幂等：已同步时保留原 synced_at）。
func (s *ExperimentSvc) SyncToMentor(ctx context.Context, projectID, expID string) (ExperimentDTO, error) {
	var exp model.Experiment
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", expID).
		Take(&exp).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ExperimentDTO{}, NotFound("找不到已授权的实验版本")
	}
	if err != nil {
		return ExperimentDTO{}, err
	}

	if !exp.SyncedToMentor {
		now := displayNow()
		if err := s.DB.WithContext(ctx).
			Model(&model.Experiment{}).
			Scopes(model.ScopeByProject(projectID)).
			Where("id = ?", expID).
			Updates(map[string]any{
				"synced_to_mentor": true,
				"synced_at":        now,
			}).Error; err != nil {
			return ExperimentDTO{}, err
		}
		exp.SyncedToMentor = true
		exp.SyncedAt = &now
	}

	list, err := s.hydrateExperiments(ctx, projectID, []model.Experiment{exp})
	if err != nil {
		return ExperimentDTO{}, err
	}
	return list[0], nil
}

// ListSyncedExperiments 供导师只读核查与风险计算调用，严格仅返回 synced_to_mentor=true 的实验记录。
func (s *ExperimentSvc) ListSyncedExperiments(ctx context.Context, projectID string) ([]ExperimentDTO, error) {
	var exps []model.Experiment
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("synced_to_mentor = ?", true).
		Find(&exps).Error; err != nil {
		return nil, err
	}
	return s.hydrateExperiments(ctx, projectID, exps)
}

// CountExperiments 返回本课题不同 exp_code 的数量，供课题总览统计使用。
func (s *ExperimentSvc) CountExperiments(ctx context.Context, projectID string) (int64, error) {
	var count int64
	err := s.DB.WithContext(ctx).
		Model(&model.Experiment{}).
		Scopes(model.ScopeByProject(projectID)).
		Distinct("exp_code").
		Count(&count).Error
	return count, err
}

func (s *ExperimentSvc) hydrateExperiments(ctx context.Context, projectID string, exps []model.Experiment) ([]ExperimentDTO, error) {
	sort.Slice(exps, func(i, j int) bool {
		if exps[i].ExpCode != exps[j].ExpCode {
			return exps[i].ExpCode < exps[j].ExpCode
		}
		majI, minI, okI := parseVersionTag(exps[i].VersionTag)
		majJ, minJ, okJ := parseVersionTag(exps[j].VersionTag)
		if okI && okJ {
			if majI != majJ {
				return majI < majJ
			}
			if minI != minJ {
				return minI < minJ
			}
		}
		if exps[i].VersionTag != exps[j].VersionTag {
			return exps[i].VersionTag < exps[j].VersionTag
		}
		return exps[i].ID < exps[j].ID
	})

	if len(exps) == 0 {
		return []ExperimentDTO{}, nil
	}

	ids := make([]string, 0, len(exps))
	for _, e := range exps {
		ids = append(ids, e.ID)
	}
	var allMetrics []model.ExperimentMetric
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("experiment_id IN ?", ids).
		Order("id ASC").
		Find(&allMetrics).Error; err != nil {
		return nil, err
	}
	byExp := make(map[string][]model.ExperimentMetric, len(exps))
	for _, m := range allMetrics {
		byExp[m.ExperimentID] = append(byExp[m.ExperimentID], m)
	}

	out := make([]ExperimentDTO, 0, len(exps))
	for _, e := range exps {
		out = append(out, toExperimentDTO(e, byExp[e.ID]))
	}
	return out, nil
}

func toExperimentDTO(e model.Experiment, metrics []model.ExperimentMetric) ExperimentDTO {
	metricDTOs := make([]ExperimentMetricDTO, 0, len(metrics))
	for _, m := range metrics {
		metricDTOs = append(metricDTOs, ExperimentMetricDTO{
			ID:         m.ID,
			GroupName:  m.GroupName,
			RecallAt10: derefFloat(m.RecallAt10),
			RankAcc:    derefFloat(m.RankAcc),
			LatencyMS:  derefFloat(m.LatencyMS),
			RemarkTag:  m.RemarkTag,
			IsOurs:     m.IsOurs,
		})
	}
	createdAt := "版本 " + e.VersionTag
	if e.SyncedAt != nil && strings.TrimSpace(*e.SyncedAt) != "" {
		createdAt = *e.SyncedAt
	}
	return ExperimentDTO{
		ID:              e.ID,
		ProjectID:       e.ProjectID,
		ExpCode:         e.ExpCode,
		VersionTag:      e.VersionTag,
		Title:           e.Title,
		EnvParams:       e.EnvParams,
		DatasetVersion:  e.DatasetVersion,
		DatasetVerified: e.DatasetVerified,
		Summary:         e.Summary,
		DesignAlert:     e.DesignAlert,
		SyncedToMentor:  e.SyncedToMentor,
		SyncedAt:        e.SyncedAt,
		CreatedAt:       createdAt,
		Metrics:         metricDTOs,
	}
}

var reSemVersion = regexp.MustCompile(`^[vV](\d+)\.(\d+)$`)

func parseVersionTag(tag string) (int, int, bool) {
	m := reSemVersion.FindStringSubmatch(strings.TrimSpace(tag))
	if len(m) != 3 {
		return 0, 0, false
	}
	maj, err1 := strconv.Atoi(m[1])
	min, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return maj, min, true
}

func computeNextVersionTag(existing []string) string {
	if len(existing) == 0 {
		return "v1.0"
	}
	hasValid := false
	maxMaj, maxMin := 1, 0
	for _, tag := range existing {
		maj, min, ok := parseVersionTag(tag)
		if !ok {
			continue
		}
		if !hasValid || maj > maxMaj || (maj == maxMaj && min > maxMin) {
			hasValid = true
			maxMaj, maxMin = maj, min
		}
	}
	if !hasValid {
		return fmt.Sprintf("v1.%d", len(existing))
	}
	return fmt.Sprintf("v%d.%d", maxMaj, maxMin+1)
}

func derefFloat(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "23505")
}
