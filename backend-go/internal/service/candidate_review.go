package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"

	"gorm.io/gorm"
	"researchai/internal/model"
)

type ScoreAdjustmentInput struct {
	ScoreMeaning    *float64 `json:"score_meaning"`
	ScoreInnovation *float64 `json:"score_innovation"`
	Reason          string   `json:"reason"`
}

type CandidateScoreAdjustment struct {
	ScoreMeaning    *float64 `json:"score_meaning"`
	ScoreInnovation *float64 `json:"score_innovation"`
	Reason          string   `json:"reason"`
	AdjustedAt      string   `json:"adjusted_at"`
	UserID          string   `json:"user_id"`
}

func candidateScoreHistory(candidate model.CandidateTopic) []CandidateScoreAdjustment {
	var history []CandidateScoreAdjustment
	_ = json.Unmarshal([]byte(candidate.ScoreAdjustmentsJSON), &history)
	return history
}

func readCandidate(tx *gorm.DB, projectID, candidateID string) (model.CandidateTopic, error) {
	var candidate model.CandidateTopic
	err := tx.Where("project_id = ? AND id = ?", projectID, candidateID).Take(&candidate).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = NotFound("候选研究问题不存在")
	}
	return candidate, err
}

func withinSuggestedScore(score, suggested *float64) bool {
	return score == nil || (suggested != nil && *score >= 1 && *score <= 5 &&
		math.Abs(*score-*suggested) <= 1+1e-9 && math.Abs(roundTo(*score, 1)-*suggested) <= 1+1e-9)
}

func (p *PlanningManager) AdjustCandidateScore(ctx context.Context, projectID, candidateID, userID string, input ScoreAdjustmentInput) (CandidateTopicDTO, error) {
	reason := strings.TrimSpace(input.Reason)
	if reason == "" || len([]rune(reason)) > 1000 {
		return CandidateTopicDTO{}, BadRequest("请填写评分调整理由，最多 1000 字")
	}
	if input.ScoreMeaning == nil && input.ScoreInnovation == nil {
		return CandidateTopicDTO{}, BadRequest("请至少填写一项待调整的分数")
	}

	var result CandidateTopicDTO
	err := p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		candidate, err := readCandidate(tx, projectID, candidateID)
		if err != nil {
			return err
		}
		if candidate.PendingScope != "" {
			return PlanningNotReady("请先确认候选方向入池")
		}
		if !withinSuggestedScore(input.ScoreMeaning, candidate.ScoreMeaning) ||
			!withinSuggestedScore(input.ScoreInnovation, candidate.ScoreInnovation) {
			return BadRequest("分数须为 1 至 5 分，且与原始建议分的差值不超过 1 分")
		}

		cfg, err := p.ensureConfig(tx, projectID)
		if err != nil {
			return err
		}
		dto := toCandidateDTO(candidate, toPlanningConfigDTO(cfg), "job")
		meaning, innovation := dto.ScoreMeaning, dto.ScoreInnovation
		if input.ScoreMeaning != nil {
			meaning = floatPtr(roundTo(*input.ScoreMeaning, 1))
		}
		if input.ScoreInnovation != nil {
			innovation = floatPtr(roundTo(*input.ScoreInnovation, 1))
		}
		history := append(dto.ScoreAdjustments, CandidateScoreAdjustment{
			ScoreMeaning: meaning, ScoreInnovation: innovation, Reason: reason, AdjustedAt: model.Now(), UserID: userID,
		})
		raw, err := json.Marshal(history)
		if err != nil {
			return err
		}
		if err := tx.Model(&candidate).Where("project_id = ?", projectID).
			Update("score_adjustments_json", string(raw)).Error; err != nil {
			return err
		}
		candidate.ScoreAdjustmentsJSON = string(raw)
		result = toCandidateDTO(candidate, toPlanningConfigDTO(cfg), "job")
		return nil
	})
	return result, err
}

func (p *PlanningManager) ApproveCandidate(ctx context.Context, projectID, candidateID string) (CandidateTopicDTO, error) {
	var result CandidateTopicDTO
	err := p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		candidate, err := readCandidate(tx, projectID, candidateID)
		if err != nil {
			return err
		}
		cfg, err := p.ensureConfig(tx, projectID)
		if err != nil {
			return err
		}
		config := toPlanningConfigDTO(cfg)
		if candidate.PendingScope != "" {
			if config.MentorMode != "scoped" || candidate.PendingScope != config.MentorTopicDetail {
				return Conflict("导师划定范围已更新，请重新生成候选方向")
			}
			candidate.PendingScope = ""
			candidate.GateStatus, candidate.ScoreFeasibility = evaluateCandidateGate(candidate.Title, candidate.Reason, config)
			if err := tx.Model(&candidate).Where("project_id = ?", projectID).Updates(map[string]any{
				"pending_scope": "", "gate_status": candidate.GateStatus, "score_feasibility": candidate.ScoreFeasibility,
			}).Error; err != nil {
				return err
			}
		}
		evalMode := "job"
		if candidate.FocusMode == "academic" {
			evalMode = "academic"
		}
		result = toCandidateDTO(candidate, config, evalMode)
		return nil
	})
	return result, err
}
