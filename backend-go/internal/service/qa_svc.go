package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"researchai/internal/model"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrNotFound            = errors.New("resource not found")
	ErrInvalidInput        = errors.New("invalid input")
	ErrMessageNotCompleted = errors.New("only completed assistant messages can be converted")
)

func deterministicID(prefix, key string) string {
	sum := sha256.Sum256([]byte(key))
	return prefix + "-" + hex.EncodeToString(sum[:8])
}

// DefaultEvidenceService verifies paper page excerpts against ready non-sample papers in SQL.
// Member 4 can replace this with their full EvidenceService implementation without changing QA handlers.
type DefaultEvidenceService struct {
	DB *gorm.DB
}

func (s DefaultEvidenceService) VerifyPage(ctx context.Context, projectID string, hit Hit) (bool, error) {
	if hit.PaperID == "" || hit.PageNo <= 0 || hit.Excerpt == "" {
		return false, nil
	}
	var pg struct{ Content string }
	q := s.DB.WithContext(ctx).
		Table("paper_pages pg").
		Joins("JOIN papers p ON p.id=pg.paper_id AND p.project_id=pg.project_id").
		Select("pg.content").
		Where("p.project_id=? AND p.id=? AND pg.page_no=? AND p.parse_status='ready' AND p.is_sample=FALSE", projectID, hit.PaperID, hit.PageNo)
	if hit.Version > 0 {
		q = q.Where("(CASE WHEN p.local_index_version>0 THEN p.local_index_version ELSE p.index_version END)=?", hit.Version)
	}
	res := q.Limit(1).Scan(&pg)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1 && strings.Contains(pg.Content, hit.Excerpt), nil
}

// DefaultNoteService provides idempotent QA-to-note creation and scoped search until Member 4 swaps in their implementation.
type DefaultNoteService struct {
	DB *gorm.DB
}

func (s DefaultNoteService) Search(ctx context.Context, projectID, query string) ([]string, error) {
	like := "%" + strings.TrimSpace(query) + "%"
	var ids []string
	err := s.DB.WithContext(ctx).
		Table("notes").
		Where("project_id=? AND (title LIKE ? OR observation LIKE ? OR goal LIKE ? OR next_step LIKE ?)", projectID, like, like, like, like).
		Pluck("id", &ids).Error
	return ids, err
}

func (s DefaultNoteService) CreateFromQA(ctx context.Context, projectID, messageID string) (string, error) {
	noteID := deterministicID("note-qa", projectID+":"+messageID)
	var existing int64
	if err := s.DB.WithContext(ctx).Table("notes").Where("project_id=? AND id=?", projectID, noteID).Count(&existing).Error; err != nil {
		return "", err
	}
	if existing == 1 {
		return noteID, nil
	}

	var msg struct {
		Content       string
		CitationsJSON string
		Role          string
		Status        string
	}
	if err := s.DB.WithContext(ctx).Table("qa_messages").
		Select("content, citations_json, role, status").
		Where("project_id=? AND id=?", projectID, messageID).
		Take(&msg).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", ErrNotFound
		}
		return "", err
	}
	if msg.Role != "assistant" || msg.Status != "completed" {
		return "", ErrMessageNotCompleted
	}

	var proj struct {
		Code    string
		GPUSpec string
	}
	_ = s.DB.WithContext(ctx).Table("projects").Select("code, gpu_spec").Where("id=?", projectID).Take(&proj).Error

	var citeObjs []struct {
		Label string `json:"label"`
	}
	_ = json.Unmarshal([]byte(msg.CitationsJSON), &citeObjs)
	labels := make([]string, 0, len(citeObjs))
	for _, c := range citeObjs {
		if c.Label != "" {
			labels = append(labels, c.Label)
		}
	}
	refsRaw, _ := json.Marshal(labels)

	obs := strings.TrimSpace(msg.Content)
	runes := []rune(obs)
	if len(runes) > 360 {
		obs = string(runes[:360]) + "…"
	}
	titlePrefix := "问答整理"
	if proj.Code != "" {
		titlePrefix = "问答整理 · " + proj.Code
	}
	row := map[string]any{
		"id":              noteID,
		"project_id":      projectID,
		"note_type":       "experiment",
		"title":           titlePrefix + " 溯源结论",
		"task_ref":        latestActiveTaskCode(s.DB.WithContext(ctx), projectID),
		"paper_refs_json": string(refsRaw),
		"goal":            "沉淀科研问答中的可核验结论与后续对照思路。",
		"setup":           proj.GPUSpec,
		"observation":     obs,
		"next_step":       "结合当前排期推进验证并补充实验记录。",
		"is_private":      true,
		"updated_at":      model.Now(),
	}
	if err := s.DB.WithContext(ctx).Table("notes").
		Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).
		Create(row).Error; err != nil {
		return "", err
	}
	return noteID, nil
}

// DefaultScheduleService provides idempotent source_ref task creation until Member 2 swaps in their implementation.
type DefaultScheduleService struct {
	DB *gorm.DB
}

func (s DefaultScheduleService) CreateTaskFromSource(ctx context.Context, projectID, sourceRef string) (string, error) {
	sourceRef = strings.TrimSpace(sourceRef)
	if sourceRef == "" {
		return "", ErrInvalidInput
	}
	stageID := deterministicID("stage", projectID+":"+sourceRef)
	var existing int64
	if err := s.DB.WithContext(ctx).Table("plan_stages").Where("project_id=? AND id=?", projectID, stageID).Count(&existing).Error; err != nil {
		return "", err
	}
	if existing == 1 {
		return stageID, nil
	}

	var count int64
	if err := s.DB.WithContext(ctx).Table("plan_stages").Where("project_id=?", projectID).Count(&count).Error; err != nil {
		return "", err
	}
	planVersion := latestPlanVersion(s.DB.WithContext(ctx), projectID)

	taskCode := fmt.Sprintf("T%02d", count+1)
	title := "衍生研究任务"
	deliverable := "验证记录与阶段小结"
	progressNote := "由外部来源自动转入"

	switch {
	case strings.HasPrefix(sourceRef, "qa:"):
		mid := strings.TrimPrefix(sourceRef, "qa:")
		var msg struct{ Content string }
		_ = s.DB.WithContext(ctx).Table("qa_messages").Select("content").Where("project_id=? AND id=?", projectID, mid).Take(&msg).Error
		taskCode = fmt.Sprintf("E%02d", count+1)
		title = taskCode + " 问答衍生对照验证"
		if snippet := firstSentence(msg.Content, 36); snippet != "" {
			deliverable = snippet
		}
		progressNote = "由科研问答转为任务"

	case strings.HasPrefix(sourceRef, "rec:"):
		rid := strings.TrimPrefix(sourceRef, "rec:")
		var rec struct {
			Title      string
			Reason     string
			TargetTask string
		}
		_ = s.DB.WithContext(ctx).Table("recommendations").Select("title, reason, target_task").Where("project_id=? AND id=?", projectID, rid).Take(&rec).Error
		taskCode = fmt.Sprintf("S%02d", count+1)
		if rec.Title != "" {
			title = rec.Title
		}
		if rec.Reason != "" {
			deliverable = rec.Reason
		}
		progressNote = "来自相关推荐采纳"
	}

	row := map[string]any{
		"id":            stageID,
		"project_id":    projectID,
		"task_code":     taskCode,
		"title":         title,
		"week_range":    "待排期",
		"deliverable":   deliverable,
		"status":        "pending",
		"progress_note": progressNote,
		"plan_version":  planVersion,
	}
	if err := s.DB.WithContext(ctx).Table("plan_stages").
		Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).
		Create(row).Error; err != nil {
		return "", err
	}
	return stageID, nil
}

// ConvertResult matches frontend convertQaMessage return schema.
type ConvertResult struct {
	Target    string `json:"target"`
	CreatedID string `json:"created_id"`
	Title     string `json:"title"`
}

// QAConvertService handles idempotent conversion of completed QA messages into notes or tasks.
type QAConvertService struct {
	DB       *gorm.DB
	Notes    NoteService
	Schedule ScheduleService
}

func (s QAConvertService) ConvertMessage(ctx context.Context, projectID, messageID, target string) (ConvertResult, error) {
	if target != "note" && target != "task" {
		return ConvertResult{}, ErrInvalidInput
	}
	var msg struct {
		ID     string
		Role   string
		Status string
	}
	if err := s.DB.WithContext(ctx).Table("qa_messages").
		Select("id, role, status").
		Where("project_id=? AND id=?", projectID, messageID).
		Take(&msg).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ConvertResult{}, ErrNotFound
		}
		return ConvertResult{}, err
	}
	if msg.Role != "assistant" || msg.Status != "completed" {
		return ConvertResult{}, ErrMessageNotCompleted
	}

	if target == "note" {
		notes := s.Notes
		if notes == nil {
			// 成员 4 的完整实现已合入：未注入时回退到它，而不是只实现旧接口的占位实现。
			notes = NewNoteService(s.DB, NewEvidenceService(s.DB))
		}
		id, err := notes.CreateFromQA(ctx, projectID, messageID)
		if err != nil {
			return ConvertResult{}, err
		}
		return ConvertResult{Target: "note", CreatedID: id, Title: "已存入研究笔记"}, nil
	}

	sched := s.Schedule
	if sched == nil {
		sched = DefaultScheduleService{DB: s.DB}
	}
	id, err := sched.CreateTaskFromSource(ctx, projectID, "qa:"+messageID)
	if err != nil {
		return ConvertResult{}, err
	}
	return ConvertResult{Target: "task", CreatedID: id, Title: "已转为计划任务"}, nil
}

func latestActiveTaskCode(db *gorm.DB, projectID string) string {
	var row struct{ TaskCode string }
	if db.Table("plan_stages").
		Select("task_code").
		Where("project_id=? AND status IN ('in_progress','refining')", projectID).
		Order("task_code").
		Limit(1).
		Scan(&row).RowsAffected == 1 {
		return row.TaskCode
	}
	return ""
}

func latestPlanVersion(db *gorm.DB, projectID string) string {
	var row struct{ VersionTag string }
	if db.Table("plan_versions").
		Select("version_tag").
		Where("project_id=?", projectID).
		Order("created_at DESC, version_tag DESC").
		Limit(1).
		Scan(&row).RowsAffected == 1 && row.VersionTag != "" {
		return row.VersionTag
	}
	return "v1.0"
}

func firstSentence(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	r := []rune(s)
	if len(r) > maxRunes {
		return string(r[:maxRunes]) + "…"
	}
	return s
}
