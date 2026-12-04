package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"researchai/internal/model"
)

type NoteDTO struct {
	model.Note
	PaperRefs     []string `json:"paper_refs"`
	SourceMessage string   `json:"source_message_id,omitempty"`
}

type NoteUpdateInput struct {
	Title       *string `json:"title"`
	TaskRef     *string `json:"task_ref"`
	Goal        *string `json:"goal"`
	Setup       *string `json:"setup"`
	Observation *string `json:"observation"`
	NextStep    *string `json:"next_step"`
}

type NoteManager struct {
	DB *gorm.DB
}

const qaNotePrefix = "n-qa-"

func toNoteDTO(note model.Note) NoteDTO {
	var refs []string
	if err := json.Unmarshal([]byte(note.PaperRefsJSON), &refs); err != nil || refs == nil {
		refs = []string{}
	}
	source, fromQA := strings.CutPrefix(note.ID, qaNotePrefix)
	if !fromQA {
		source = ""
	}
	return NoteDTO{Note: note, PaperRefs: refs, SourceMessage: source}
}

func (s *NoteManager) List(ctx context.Context, projectID string) ([]NoteDTO, error) {
	var rows []model.Note
	if err := s.DB.WithContext(ctx).Scopes(model.ScopeByProject(projectID)).
		Order("updated_at DESC, id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	notes := make([]NoteDTO, 0, len(rows))
	for _, row := range rows {
		notes = append(notes, toNoteDTO(row))
	}
	return notes, nil
}

func (s *NoteManager) Get(ctx context.Context, projectID, noteID string) (NoteDTO, error) {
	var note model.Note
	if err := s.DB.WithContext(ctx).Where("project_id = ? AND id = ?", projectID, noteID).Take(&note).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = NotFound("笔记不存在")
		}
		return NoteDTO{}, err
	}
	return toNoteDTO(note), nil
}

func (s *NoteManager) Update(ctx context.Context, projectID, noteID string, input NoteUpdateInput) (NoteDTO, error) {
	updates := map[string]any{"updated_at": model.Now()}
	if input.Title != nil {
		title := strings.TrimSpace(*input.Title)
		if title == "" {
			return NoteDTO{}, BadRequest("笔记标题不能为空")
		}
		updates["title"] = title
	}
	for field, value := range map[string]*string{
		"task_ref": input.TaskRef, "goal": input.Goal, "setup": input.Setup,
		"observation": input.Observation, "next_step": input.NextStep,
	} {
		if value != nil {
			updates[field] = *value
		}
	}
	result := s.DB.WithContext(ctx).Model(&model.Note{}).
		Where("project_id = ? AND id = ?", projectID, noteID).Updates(updates)
	if result.Error != nil {
		return NoteDTO{}, result.Error
	}
	if result.RowsAffected == 0 {
		return NoteDTO{}, NotFound("笔记不存在")
	}
	return s.Get(ctx, projectID, noteID)
}

func (s *NoteManager) CreateFromQA(ctx context.Context, projectID, messageID string) (string, error) {
	answer, question, err := readCompletedQATurn(ctx, s.DB, projectID, messageID)
	if err != nil {
		return "", err
	}
	title := "科研问答整理"
	if short := strings.Join(strings.Fields(question), " "); short != "" {
		title = "问答整理 · " + truncateRunes(short, 64)
	}
	refs, err := s.verifiedPaperRefs(ctx, projectID, answer.CitationsJSON)
	if err != nil {
		return "", err
	}
	note := model.Note{
		ID: qaNotePrefix + answer.ID, ProjectID: projectID, NoteType: "experiment",
		Title: title, Goal: question, Observation: answer.Content, PaperRefsJSON: refs,
		IsPrivate: true, UpdatedAt: model.Now(),
	}
	if err := s.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}}, DoNothing: true,
	}).Create(&note).Error; err != nil {
		return "", err
	}
	return note.ID, nil
}

func (s *NoteManager) verifiedPaperRefs(ctx context.Context, projectID, raw string) (string, error) {
	var citations []struct {
		Kind     string `json:"kind"`
		TargetID string `json:"target_id"`
		PageNo   int    `json:"page_no"`
		Verified bool   `json:"verified"`
	}
	_ = json.Unmarshal([]byte(raw), &citations)
	ids := make([]string, 0, len(citations))
	for _, citation := range citations {
		if citation.Kind == "paper" && citation.Verified && citation.PageNo > 0 {
			ids = append(ids, citation.TargetID)
		}
	}
	if len(ids) == 0 {
		return "[]", nil
	}
	var papers []model.Paper
	if err := activeProjectPapers(s.DB.WithContext(ctx), projectID).
		Where("id IN ?", ids).Select("id, code").Find(&papers).Error; err != nil {
		return "", err
	}
	codes := make(map[string]string, len(papers))
	for _, paper := range papers {
		codes[paper.ID] = paper.Code
	}
	refs := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, citation := range citations {
		if code := codes[citation.TargetID]; code != "" && citation.Kind == "paper" && citation.Verified && citation.PageNo > 0 {
			ref := fmt.Sprintf("%s p.%d", code, citation.PageNo)
			if !seen[ref] {
				refs = append(refs, ref)
				seen[ref] = true
			}
		}
	}
	data, err := json.Marshal(refs)
	return string(data), err
}
