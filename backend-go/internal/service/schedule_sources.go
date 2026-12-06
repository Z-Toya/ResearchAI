package service

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"
	"researchai/internal/model"
)

type ConvertedQATask struct {
	Target    string `json:"target"`
	CreatedID string `json:"created_id"`
	Title     string `json:"title"`
}

func readCompletedQATurn(ctx context.Context, db *gorm.DB, projectID, messageID string) (model.QAMessage, string, error) {
	var message model.QAMessage
	if err := db.WithContext(ctx).Model(&model.QAMessage{}).
		Joins("JOIN qa_sessions s ON s.id=qa_messages.session_id AND s.project_id=qa_messages.project_id").
		Where("qa_messages.project_id = ? AND qa_messages.id = ? AND s.deleted_at IS NULL", projectID, messageID).
		Select("qa_messages.*").Take(&message).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = NotFound("问答消息不存在")
		}
		return message, "", err
	}
	if message.Role != "assistant" || message.Status != "completed" {
		return message, "", BadRequest("仅已完成的回答可转存")
	}

	var question string
	err := db.WithContext(ctx).Model(&model.QAMessage{}).
		Where("project_id = ? AND session_id = ? AND client_request_id = ? AND role = 'user'",
			projectID, message.SessionID, message.ClientRequestID).
		Select("content").Scan(&question).Error
	return message, question, err
}

func (s *ScheduleManager) ConvertQATask(ctx context.Context, projectID, messageID string) (ConvertedQATask, error) {
	message, question, err := readCompletedQATurn(ctx, s.DB, projectID, messageID)
	if err != nil {
		return ConvertedQATask{}, err
	}
	title := "验证科研问答结论"
	if question = strings.Join(strings.Fields(question), " "); question != "" {
		title += "：" + truncateRunes(question, 64)
	}
	id, err := s.createSourceTask(ctx, projectID, sourceTaskPayload{
		SourceRef:    "qa:" + message.ID,
		Title:        title,
		Deliverable:  "记录验证过程、指标与结论",
		ProgressNote: "由科研问答转为任务",
	})
	if err != nil {
		return ConvertedQATask{}, err
	}
	return ConvertedQATask{Target: "task", CreatedID: id, Title: title}, nil
}

type RecommendationDTO struct {
	model.Recommendation
	AdoptTarget    string `json:"adopt_target"`
	ActionLabel    string `json:"action_label"`
	AdoptedPaperID string `json:"adopted_paper_id,omitempty"`
}

func recommendationDTO(row model.Recommendation) RecommendationDTO {
	dto := RecommendationDTO{Recommendation: row}
	switch row.RecType {
	case "frontier":
		dto.AdoptTarget, dto.ActionLabel = "literature", "加入文献库"
	case "similar":
		dto.AdoptTarget, dto.ActionLabel = "compare", "加入对比表"
	default:
		dto.AdoptTarget, dto.ActionLabel = "schedule", "加入学习任务"
	}
	return dto
}

func (s *ScheduleManager) ListRecommendations(ctx context.Context, projectID string) ([]RecommendationDTO, error) {
	var rows []model.Recommendation
	if err := s.DB.WithContext(ctx).Scopes(model.ScopeByProject(projectID)).Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	paperIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.Adopted {
			paperIDs = append(paperIDs, recommendationPaperID(row.ID))
		}
	}
	var linkedIDs []string
	if len(paperIDs) > 0 {
		if err := activeProjectPapers(s.DB.WithContext(ctx), projectID).
			Where("id IN ?", paperIDs).Pluck("id", &linkedIDs).Error; err != nil {
			return nil, err
		}
	}
	linked := make(map[string]bool, len(linkedIDs))
	for _, id := range linkedIDs {
		linked[id] = true
	}
	items := make([]RecommendationDTO, 0, len(rows))
	for _, row := range rows {
		item := recommendationDTO(row)
		if id := recommendationPaperID(row.ID); linked[id] {
			item.AdoptedPaperID = id
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *ScheduleManager) adoptRecommendation(ctx context.Context, projectID, recommendationID string, apply func(*gorm.DB, model.Recommendation) error) (model.Recommendation, error) {
	var rec model.Recommendation
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		if err := tx.Where("project_id = ? AND id = ?", projectID, recommendationID).Take(&rec).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NotFound("推荐条目不存在")
			}
			return err
		}
		if rec.Adopted {
			return nil
		}
		if err := apply(tx, rec); err != nil {
			return err
		}
		now := model.Now()
		if err := tx.Model(&rec).Where("project_id = ?", projectID).
			Updates(map[string]any{"adopted": true, "adopted_at": now}).Error; err != nil {
			return err
		}
		rec.Adopted, rec.AdoptedAt = true, &now
		return nil
	})
	return rec, err
}

func (s *ScheduleManager) AdoptRecommendationToSchedule(ctx context.Context, projectID, recommendationID string) (RecommendationDTO, error) {
	rec, err := s.adoptRecommendation(ctx, projectID, recommendationID, func(tx *gorm.DB, rec model.Recommendation) error {
		state, err := readScheduleState(tx, projectID)
		if err != nil {
			return err
		}
		_, err = saveSourceTask(tx, projectID, state, sourceTaskPayload{
			SourceRef: "rec:" + rec.ID, Title: rec.Title, Deliverable: rec.Reason,
			ProgressNote: "来自相关推荐采纳",
		})
		return err
	})
	if err != nil {
		return RecommendationDTO{}, err
	}
	return recommendationDTO(rec), nil
}

func (s *ScheduleManager) AdoptRecommendationToPapers(ctx context.Context, projectID, recommendationID string) (RecommendationDTO, error) {
	rec, err := s.adoptRecommendation(ctx, projectID, recommendationID, func(tx *gorm.DB, rec model.Recommendation) error {
		return createRecommendedPaper(tx, rec)
	})
	if err != nil {
		return RecommendationDTO{}, err
	}
	paperID := recommendationPaperID(rec.ID)
	var count int64
	if err := activeProjectPapers(s.DB.WithContext(ctx), projectID).Where("id = ?", paperID).Count(&count).Error; err != nil {
		return RecommendationDTO{}, err
	}
	if count == 0 {
		return RecommendationDTO{}, Conflict("此条推荐已采纳，文献占位不可用")
	}
	dto := recommendationDTO(rec)
	dto.AdoptedPaperID = paperID
	return dto, nil
}
