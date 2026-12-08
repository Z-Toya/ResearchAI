package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"researchai/internal/model"
)

// AnnotationDTO 与前端 domain.ts 中的 AnnotationItem 字段完全对齐。
type AnnotationDTO struct {
	ID            string `json:"id"`
	ProjectID     string `json:"project_id"`
	PaperID       string `json:"paper_id"`
	PaperCode     string `json:"paper_code"`
	PageNo        int    `json:"page_no"`
	Quote         string `json:"quote"`
	Comment       string `json:"comment"`
	TaskRef       string `json:"task_ref"`
	CreatedAt     string `json:"created_at"`
	SourceRemoved bool   `json:"source_removed,omitempty"`
}

// NoteDTO 与前端 domain.ts 中的 NoteItem 字段完全对齐。
type NoteDTO struct {
	ID               string   `json:"id"`
	ProjectID        string   `json:"project_id"`
	NoteType         string   `json:"note_type"`
	Title            string   `json:"title"`
	TaskRef          string   `json:"task_ref"`
	PaperRefs        []string `json:"paper_refs"`
	RemovedPaperRefs []string `json:"removed_paper_refs,omitempty"`
	Goal             string   `json:"goal"`
	Setup            string   `json:"setup"`
	Observation      string   `json:"observation"`
	NextStep         string   `json:"next_step"`
	IsPrivate        bool     `json:"is_private"`
	UpdatedAt        string   `json:"updated_at"`
}

type CreateAnnotationInput struct {
	PaperID string `json:"paper_id"`
	PageNo  int    `json:"page_no"`
	Quote   string `json:"quote"`
	Comment string `json:"comment"`
	TaskRef string `json:"task_ref"`
}

type UpdateAnnotationInput struct {
	Comment *string `json:"comment"`
	TaskRef *string `json:"task_ref"`
}

type CreateNoteInput struct {
	NoteType    string   `json:"note_type"`
	Title       string   `json:"title"`
	TaskRef     string   `json:"task_ref"`
	PaperRefs   []string `json:"paper_refs"`
	Goal        string   `json:"goal"`
	Setup       string   `json:"setup"`
	Observation string   `json:"observation"`
	NextStep    string   `json:"next_step"`
}

type UpdateNoteInput struct {
	NoteType    *string   `json:"note_type"`
	Title       *string   `json:"title"`
	TaskRef     *string   `json:"task_ref"`
	PaperRefs   *[]string `json:"paper_refs"`
	Goal        *string   `json:"goal"`
	Setup       *string   `json:"setup"`
	Observation *string   `json:"observation"`
	NextStep    *string   `json:"next_step"`
}

// NoteSvc 管理阅读批注、结构化私有笔记、三层检索（批注/笔记层）与问答转存。
type NoteSvc struct {
	DB       *gorm.DB
	Evidence EvidenceService

	// beforeCreateFromQAInsert 仅供并发单测同步屏障注入，生产环境恒为 nil。
	beforeCreateFromQAInsert func()
}

var _ NoteService = (*NoteSvc)(nil)

func NewNoteService(db *gorm.DB, ev EvidenceService) *NoteSvc {
	if ev == nil {
		ev = NewEvidenceService(db)
	}
	return &NoteSvc{DB: db, Evidence: ev}
}

const annotationPaperRemovedSQL = "CASE WHEN p.id IS NULL OR p.parse_status IN ('deleting','deleted') THEN TRUE ELSE FALSE END"

// ListAnnotations 查询本课题阅读批注，可选按 paper_id 过滤，保留已删文献的历史批注与原论文代号。
func (s *NoteSvc) ListAnnotations(ctx context.Context, projectID, paperID string) ([]AnnotationDTO, error) {
	type annRow struct {
		ID            string
		ProjectID     string
		PaperID       string
		PaperCode     string
		PageNo        int
		Quote         string
		Comment       string
		TaskRef       string
		CreatedAt     string
		SourceRemoved bool
	}
	q := s.DB.WithContext(ctx).
		Table("annotations AS a").
		Joins("LEFT JOIN papers p ON p.project_id = a.project_id AND p.id = a.paper_id").
		Select("a.id, a.project_id, a.paper_id, COALESCE(p.code, '') AS paper_code, a.page_no, a.quote, a.comment, a.task_ref, a.created_at, "+annotationPaperRemovedSQL+" AS source_removed").
		Where("a.project_id = ?", projectID)
	if strings.TrimSpace(paperID) != "" {
		q = q.Where("a.paper_id = ?", strings.TrimSpace(paperID))
	}
	var rows []annRow
	if err := q.Order("a.created_at DESC, a.id DESC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]AnnotationDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, AnnotationDTO{
			ID:            r.ID,
			ProjectID:     r.ProjectID,
			PaperID:       r.PaperID,
			PaperCode:     r.PaperCode,
			PageNo:        r.PageNo,
			Quote:         r.Quote,
			Comment:       r.Comment,
			TaskRef:       r.TaskRef,
			CreatedAt:     r.CreatedAt,
			SourceRemoved: r.SourceRemoved,
		})
	}
	return out, nil
}

// CreateAnnotation 创建批注并严格校验论文归属、解析就绪状态与页码合法性。
func (s *NoteSvc) CreateAnnotation(ctx context.Context, projectID string, in CreateAnnotationInput) (AnnotationDTO, error) {
	paperID := strings.TrimSpace(in.PaperID)
	comment := strings.TrimSpace(in.Comment)
	if paperID == "" || comment == "" || in.PageNo <= 0 {
		return AnnotationDTO{}, BadRequest("paper_id、comment 与正整数 page_no 不能为空")
	}

	var paper model.Paper
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ? AND parse_status NOT IN ('deleting','deleted')", paperID).
		Take(&paper).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AnnotationDTO{}, NotFound("找不到已授权的文献")
	}
	if err != nil {
		return AnnotationDTO{}, err
	}
	if paper.ParseStatus != "ready" || paper.PageCount == nil || *paper.PageCount <= 0 {
		return AnnotationDTO{}, BadRequest("文献尚未解析就绪，暂不可添加批注")
	}
	if in.PageNo > *paper.PageCount {
		return AnnotationDTO{}, BadRequest(fmt.Sprintf("页码 %d 超出文献总页数 %d", in.PageNo, *paper.PageCount))
	}

	var page model.PaperPage
	pageErr := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("paper_id = ? AND page_no = ?", paperID, in.PageNo).
		Take(&page).Error
	if pageErr != nil && !errors.Is(pageErr, gorm.ErrRecordNotFound) {
		return AnnotationDTO{}, pageErr
	}
	// 真实 PDF 强制校验该页文本已解析入库；演示样例（is_sample=true）放行 1..page_count 兼容 A03
	if !paper.IsSample && errors.Is(pageErr, gorm.ErrRecordNotFound) {
		return AnnotationDTO{}, BadRequest(fmt.Sprintf("文献第 %d 页尚未生成解析文本", in.PageNo))
	}

	quote := strings.TrimSpace(in.Quote)
	if quote == "" {
		if pageErr == nil && strings.TrimSpace(page.Content) != "" {
			quote = clipRunes(page.Content, 60)
		} else {
			quote = "原文摘录"
		}
	}

	ann := model.Annotation{
		ID:        "a-" + model.ID(),
		ProjectID: projectID,
		PaperID:   paper.ID,
		PageNo:    in.PageNo,
		Quote:     quote,
		Comment:   comment,
		TaskRef:   strings.TrimSpace(in.TaskRef),
		CreatedAt: displayNow(),
	}
	if err := s.DB.WithContext(ctx).Create(&ann).Error; err != nil {
		return AnnotationDTO{}, err
	}
	return AnnotationDTO{
		ID:        ann.ID,
		ProjectID: ann.ProjectID,
		PaperID:   ann.PaperID,
		PaperCode: paper.Code,
		PageNo:    ann.PageNo,
		Quote:     ann.Quote,
		Comment:   ann.Comment,
		TaskRef:   ann.TaskRef,
		CreatedAt: ann.CreatedAt,
	}, nil
}

// UpdateAnnotation 局部更新批注的 comment 与 task_ref。
func (s *NoteSvc) UpdateAnnotation(ctx context.Context, projectID, annotationID string, in UpdateAnnotationInput) (AnnotationDTO, error) {
	var ann model.Annotation
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", annotationID).
		Take(&ann).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AnnotationDTO{}, NotFound("找不到已授权的批注")
	}
	if err != nil {
		return AnnotationDTO{}, err
	}

	updates := map[string]any{}
	if in.Comment != nil {
		trimmed := strings.TrimSpace(*in.Comment)
		if trimmed == "" {
			return AnnotationDTO{}, BadRequest("批注内容不能为空")
		}
		ann.Comment = trimmed
		updates["comment"] = trimmed
	}
	if in.TaskRef != nil {
		trimmed := strings.TrimSpace(*in.TaskRef)
		ann.TaskRef = trimmed
		updates["task_ref"] = trimmed
	}
	if len(updates) > 0 {
		if err := s.DB.WithContext(ctx).
			Model(&model.Annotation{}).
			Scopes(model.ScopeByProject(projectID)).
			Where("id = ?", annotationID).
			Updates(updates).Error; err != nil {
			return AnnotationDTO{}, err
		}
	}

	var paper model.Paper
	err = s.DB.WithContext(ctx).Scopes(model.ScopeByProject(projectID)).
		Select("code", "parse_status").Where("id = ?", ann.PaperID).Take(&paper).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return AnnotationDTO{}, err
	}

	return AnnotationDTO{
		ID:            ann.ID,
		ProjectID:     ann.ProjectID,
		PaperID:       ann.PaperID,
		PaperCode:     paper.Code,
		SourceRemoved: errors.Is(err, gorm.ErrRecordNotFound) || paper.ParseStatus == "deleted" || paper.ParseStatus == "deleting",
		PageNo:        ann.PageNo,
		Quote:         ann.Quote,
		Comment:       ann.Comment,
		TaskRef:       ann.TaskRef,
		CreatedAt:     ann.CreatedAt,
	}, nil
}

// DeleteAnnotation 删除本课题内指定批注。
func (s *NoteSvc) DeleteAnnotation(ctx context.Context, projectID, annotationID string) error {
	res := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", annotationID).
		Delete(&model.Annotation{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return NotFound("找不到已授权的批注")
	}
	return nil
}

// ListNotes 列出本课题全部研究笔记（按 updated_at 倒序）。
func (s *NoteSvc) ListNotes(ctx context.Context, projectID string) ([]NoteDTO, error) {
	var items []model.Note
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Order("updated_at DESC, id DESC").
		Find(&items).Error; err != nil {
		return nil, err
	}
	out := make([]NoteDTO, 0, len(items))
	removed, err := s.removedNotePapers(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for _, n := range items {
		out = append(out, toNoteDTO(n, removed))
	}
	return out, nil
}

// GetNote 获取本课题单条研究笔记。
func (s *NoteSvc) GetNote(ctx context.Context, projectID, noteID string) (NoteDTO, error) {
	var note model.Note
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", noteID).
		Take(&note).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return NoteDTO{}, NotFound("找不到已授权的笔记")
	}
	if err != nil {
		return NoteDTO{}, err
	}
	return s.noteWithRemovedSources(ctx, note)
}

// CreateNote 创建结构化研究笔记（默认 is_private=true），校验 paper_refs 中可识别引用归属本课题。
func (s *NoteSvc) CreateNote(ctx context.Context, projectID string, in CreateNoteInput) (NoteDTO, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return NoteDTO{}, BadRequest("笔记标题不能为空")
	}
	noteType := strings.TrimSpace(in.NoteType)
	if noteType == "" {
		noteType = "experiment"
	}
	if noteType != "experiment" && noteType != "reading" {
		return NoteDTO{}, BadRequest("note_type 仅支持 experiment 或 reading")
	}

	refs := cleanStringSlice(in.PaperRefs)
	if err := s.validateNoteRefs(ctx, projectID, refs); err != nil {
		return NoteDTO{}, err
	}

	note := model.Note{
		ID:            "n-" + model.ID(),
		ProjectID:     projectID,
		NoteType:      noteType,
		Title:         title,
		TaskRef:       strings.TrimSpace(in.TaskRef),
		PaperRefsJSON: mustMarshalJSON(refs),
		Goal:          in.Goal,
		Setup:         in.Setup,
		Observation:   in.Observation,
		NextStep:      in.NextStep,
		IsPrivate:     true,
		UpdatedAt:     displayNow(),
	}
	if err := s.DB.WithContext(ctx).Create(&note).Error; err != nil {
		return NoteDTO{}, err
	}
	return s.noteWithRemovedSources(ctx, note)
}

// UpdateNote 局部更新研究笔记内容，始终保持 is_private=true。
func (s *NoteSvc) UpdateNote(ctx context.Context, projectID, noteID string, in UpdateNoteInput) (NoteDTO, error) {
	var note model.Note
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", noteID).
		Take(&note).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return NoteDTO{}, NotFound("找不到已授权的笔记")
	}
	if err != nil {
		return NoteDTO{}, err
	}

	updates := map[string]any{
		"is_private": true,
		"updated_at": displayNow(),
	}
	note.IsPrivate = true
	note.UpdatedAt = updates["updated_at"].(string)

	if in.Title != nil {
		trimmed := strings.TrimSpace(*in.Title)
		if trimmed == "" {
			return NoteDTO{}, BadRequest("笔记标题不能为空")
		}
		note.Title = trimmed
		updates["title"] = trimmed
	}
	if in.NoteType != nil {
		trimmed := strings.TrimSpace(*in.NoteType)
		if trimmed != "experiment" && trimmed != "reading" {
			return NoteDTO{}, BadRequest("note_type 仅支持 experiment 或 reading")
		}
		note.NoteType = trimmed
		updates["note_type"] = trimmed
	}
	if in.TaskRef != nil {
		trimmed := strings.TrimSpace(*in.TaskRef)
		note.TaskRef = trimmed
		updates["task_ref"] = trimmed
	}
	if in.PaperRefs != nil {
		refs := cleanStringSlice(*in.PaperRefs)
		// A saved historical reference is allowed to remain during an edit;
		// only new values must pass the live, project-scoped validation.
		var priorRefs []string
		_ = json.Unmarshal([]byte(note.PaperRefsJSON), &priorRefs)
		prior := make(map[string]bool, len(priorRefs))
		for _, ref := range priorRefs {
			prior[strings.TrimSpace(ref)] = true
		}
		var additions []string
		for _, ref := range refs {
			if !prior[ref] {
				additions = append(additions, ref)
			}
		}
		if err := s.validateNoteRefs(ctx, projectID, additions); err != nil {
			return NoteDTO{}, err
		}
		encoded := mustMarshalJSON(refs)
		note.PaperRefsJSON = encoded
		updates["paper_refs_json"] = encoded
	}
	if in.Goal != nil {
		note.Goal = *in.Goal
		updates["goal"] = *in.Goal
	}
	if in.Setup != nil {
		note.Setup = *in.Setup
		updates["setup"] = *in.Setup
	}
	if in.Observation != nil {
		note.Observation = *in.Observation
		updates["observation"] = *in.Observation
	}
	if in.NextStep != nil {
		note.NextStep = *in.NextStep
		updates["next_step"] = *in.NextStep
	}

	if err := s.DB.WithContext(ctx).
		Model(&model.Note{}).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", noteID).
		Updates(updates).Error; err != nil {
		return NoteDTO{}, err
	}
	return s.noteWithRemovedSources(ctx, note)
}

// Search 向后兼容的文本检索签名，返回命中的摘要条目。
func (s *NoteSvc) Search(ctx context.Context, projectID, query string) ([]string, error) {
	hits, err := s.SearchStructured(ctx, projectID, query, []string{"annotation", "note"})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, fmt.Sprintf("[%s] %s: %s", h.Layer, h.Label, h.Excerpt))
	}
	return out, nil
}

// SearchStructured 在本课题 annotations 与 notes 中执行大小写不敏感检索，返回可回跳定位的 SearchHit。
func (s *NoteSvc) SearchStructured(ctx context.Context, projectID, query string, layers []string) ([]SearchHit, error) {
	wantAnn, wantNote := false, false
	if len(layers) == 0 {
		wantAnn, wantNote = true, true
	} else {
		for _, layer := range layers {
			switch strings.TrimSpace(strings.ToLower(layer)) {
			case "annotation":
				wantAnn = true
			case "note":
				wantNote = true
			}
		}
	}

	q := strings.ToLower(strings.TrimSpace(query))
	likePattern := "%" + q + "%"
	hits := make([]SearchHit, 0)

	if wantAnn {
		type annRow struct {
			ID            string
			PaperID       string
			PaperCode     string
			PageNo        int
			Quote         string
			Comment       string
			SourceRemoved bool
		}
		stmt := s.DB.WithContext(ctx).
			Table("annotations AS a").
			Joins("LEFT JOIN papers p ON p.project_id = a.project_id AND p.id = a.paper_id").
			Select("a.id, a.paper_id, COALESCE(p.code, '') AS paper_code, a.page_no, a.quote, a.comment, "+annotationPaperRemovedSQL+" AS source_removed").
			Where("a.project_id = ?", projectID)
		if q != "" {
			stmt = stmt.Where("LOWER(a.comment) LIKE ? OR LOWER(a.quote) LIKE ? OR LOWER(a.task_ref) LIKE ?", likePattern, likePattern, likePattern)
		}
		var rows []annRow
		if err := stmt.Order("a.created_at DESC, a.id DESC").Limit(20).Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, r := range rows {
			label := r.PaperCode
			if label == "" {
				label = r.PaperID
			}
			hits = append(hits, SearchHit{
				ID:            "hit-ann-" + r.ID,
				Layer:         "annotation",
				TargetID:      r.PaperID,
				Label:         fmt.Sprintf("%s p.%d", label, r.PageNo),
				PageNo:        r.PageNo,
				Excerpt:       clipRunes(r.Comment, 80),
				SourceRemoved: r.SourceRemoved,
			})
		}
	}

	if wantNote {
		var notes []model.Note
		stmt := s.DB.WithContext(ctx).Scopes(model.ScopeByProject(projectID))
		if q != "" {
			stmt = stmt.Where(
				"LOWER(title) LIKE ? OR LOWER(goal) LIKE ? OR LOWER(setup) LIKE ? OR LOWER(observation) LIKE ? OR LOWER(next_step) LIKE ?",
				likePattern, likePattern, likePattern, likePattern, likePattern,
			)
		}
		if err := stmt.Order("updated_at DESC, id DESC").Limit(20).Find(&notes).Error; err != nil {
			return nil, err
		}
		for _, n := range notes {
			excerpt := strings.TrimSpace(n.Observation)
			if excerpt == "" {
				excerpt = strings.TrimSpace(n.Goal)
			}
			if excerpt == "" {
				excerpt = n.Title
			}
			hits = append(hits, SearchHit{
				ID:       "hit-note-" + n.ID,
				Layer:    "note",
				TargetID: n.ID,
				Label:    n.Title,
				Excerpt:  clipRunes(excerpt, 80),
			})
		}
	}

	return hits, nil
}

func (s *NoteSvc) DeleteNote(ctx context.Context, projectID, noteID string) error {
	id := strings.TrimSpace(noteID)
	if id == "" {
		return BadRequest("note_id 不能为空")
	}
	res := s.DB.WithContext(ctx).Scopes(model.ScopeByProject(projectID)).Where("id = ?", id).Delete(&model.Note{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return NotFound("找不到已授权的研究笔记")
	}
	return nil
}

func deterministicQANoteID(projectID, messageID string) string {
	sum := sha256.Sum256([]byte(projectID + ":" + messageID))
	return "note-qa-" + hex.EncodeToString(sum[:8])
}

// CreateFromQA 将本课题已完成的 assistant 问答消息转存为私有研究笔记（同课题+消息固定主键冲突安全幂等）。
func (s *NoteSvc) CreateFromQA(ctx context.Context, projectID, qaMessageID string) (string, error) {
	msgID := strings.TrimSpace(qaMessageID)
	if projectID == "" || msgID == "" {
		return "", BadRequest("qa_message_id 不能为空")
	}

	var msg model.QAMessage
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ? AND role = 'assistant'", msgID).
		Take(&msg).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", NotFound("找不到已授权的问答消息")
	}
	if err != nil {
		return "", err
	}
	if msg.Status != "completed" {
		return "", Conflict("仅已完成的问答消息可转存为研究笔记")
	}

	noteID := deterministicQANoteID(projectID, msg.ID)
	taskRef := "QA:" + msg.ID
	var existing model.Note
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ? OR task_ref = ?", noteID, taskRef).
		Order("id ASC").
		Take(&existing).Error; err == nil {
		return existing.ID, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}

	// 提取问答引用标签
	var cites []CitationRef
	_ = json.Unmarshal([]byte(msg.CitationsJSON), &cites)
	refLabels := make([]string, 0, len(cites))
	seenRef := map[string]bool{}
	for _, c := range cites {
		label := strings.TrimSpace(c.Label)
		if label != "" && !seenRef[label] {
			seenRef[label] = true
			refLabels = append(refLabels, label)
		}
	}

	// 优先以同轮用户提问构造标题，否则截取问答正文前 40 字
	var userMsg model.QAMessage
	titleSource := msg.Content
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("session_id = ? AND client_request_id = ? AND role = 'user'", msg.SessionID, msg.ClientRequestID).
		Take(&userMsg).Error; err == nil && strings.TrimSpace(userMsg.Content) != "" {
		titleSource = userMsg.Content
	}
	title := "问答沉淀 · " + clipRunes(strings.TrimSpace(titleSource), 40)

	if s.beforeCreateFromQAInsert != nil {
		s.beforeCreateFromQAInsert()
	}

	note := model.Note{
		ID:            noteID,
		ProjectID:     projectID,
		NoteType:      "reading",
		Title:         title,
		TaskRef:       taskRef,
		PaperRefsJSON: mustMarshalJSON(refLabels),
		Goal:          clipRunes(strings.TrimSpace(titleSource), 120),
		Setup:         fmt.Sprintf("源自溯源问答消息 %s（通道：%s）", msg.ID, msg.ModelTier),
		Observation:   msg.Content,
		NextStep:      "",
		IsPrivate:     true,
		UpdatedAt:     displayNow(),
	}
	if err := s.DB.WithContext(ctx).
		Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).
		Create(&note).Error; err != nil {
		return "", err
	}

	var saved model.Note
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", noteID).
		Take(&saved).Error; err != nil {
		return "", err
	}
	return saved.ID, nil
}

// --- 笔记引用校验 ---

var (
	rePaperCodePage = regexp.MustCompile(`^(.+?)\s+[pP]\.?(\d+)$`)
	reExpVersion    = regexp.MustCompile(`^(?:实验\s*)?([A-Za-z]\d+)\s+(v\d+(?:\.\d+)*)$`)
	reBarePaperRef  = regexp.MustCompile(`^paper:([^:\s]+):(\d+)$`)
)

func (s *NoteSvc) validateNoteRefs(ctx context.Context, projectID string, refs []string) error {
	for _, raw := range refs {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			continue
		}

		// 1. 锚点格式 [[paper:pid:page|...]] / [[exp:eid:ver|...]] / [[note:nid|...]]
		if strings.HasPrefix(ref, "[[") && strings.HasSuffix(ref, "]]") {
			anchors := ParseAnchors(ref)
			if len(anchors) == 0 {
				return BadRequest(fmt.Sprintf("无法识别的引用锚点格式：%s", ref))
			}
			for _, a := range anchors {
				switch a.kind {
				case "paper":
					pageNo, err := strconv.Atoi(a.locator)
					if err != nil || pageNo <= 0 {
						return BadRequest(fmt.Sprintf("文献引用页码无效：%s", ref))
					}
					if err := s.checkProjectPaperPageByID(ctx, projectID, a.targetID, pageNo); err != nil {
						return err
					}
				case "exp":
					ok, err := s.Evidence.VerifyExperiment(ctx, projectID, a.targetID, a.locator)
					if err != nil {
						return err
					}
					if !ok {
						return BadRequest(fmt.Sprintf("实验引用不属于当前课题或版本不存在：%s", ref))
					}
				case "note":
					ok, err := s.Evidence.VerifyNote(ctx, projectID, a.targetID)
					if err != nil {
						return err
					}
					if !ok {
						return BadRequest(fmt.Sprintf("笔记引用不属于当前课题：%s", ref))
					}
				}
			}
			continue
		}

		// 2. 裸 paper:pid:page 格式
		if m := reBarePaperRef.FindStringSubmatch(ref); len(m) == 3 {
			pageNo, _ := strconv.Atoi(m[2])
			if err := s.checkProjectPaperPageByID(ctx, projectID, m[1], pageNo); err != nil {
				return err
			}
			continue
		}

		// 3. 实验版本格式，例如 "E02 v2.1" 或 "实验 E02 v2.1"
		if m := reExpVersion.FindStringSubmatch(ref); len(m) == 3 {
			ok, err := s.Evidence.VerifyExperiment(ctx, projectID, m[1], m[2])
			if err != nil {
				return err
			}
			if !ok {
				return BadRequest(fmt.Sprintf("实验版本引用不属于当前课题或不存在：%s", ref))
			}
			continue
		}

		// 4. 论文代号 + 页码格式，例如 "论文A p.4"
		if m := rePaperCodePage.FindStringSubmatch(ref); len(m) == 3 {
			code := strings.TrimSpace(m[1])
			pageNo, _ := strconv.Atoi(m[2])
			if err := s.checkProjectPaperPageByCode(ctx, projectID, code, pageNo); err != nil {
				return err
			}
			continue
		}

		// 5. 简写多篇格式（兼容前端 NotesPage.tsx 的 "论文A/B"）或单篇论文代号（如 "论文A"）
		if strings.HasPrefix(ref, "论文") {
			codes := expandPaperCodeShorthand(ref)
			for _, code := range codes {
				if err := s.checkProjectPaperExistsByCode(ctx, projectID, code); err != nil {
					return err
				}
			}
			continue
		}
	}
	return nil
}

func (s *NoteSvc) checkProjectPaperPageByID(ctx context.Context, projectID, paperID string, pageNo int) error {
	var paper model.Paper
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ? AND parse_status NOT IN ('deleting','deleted')", paperID).
		Take(&paper).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return BadRequest(fmt.Sprintf("引用的文献 %s 不属于当前课题或已删除", paperID))
	}
	if err != nil {
		return err
	}
	return s.checkPaperPageRange(ctx, projectID, paper, pageNo)
}

func (s *NoteSvc) checkProjectPaperPageByCode(ctx context.Context, projectID, code string, pageNo int) error {
	var paper model.Paper
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("code = ? AND parse_status NOT IN ('deleting','deleted')", code).
		Take(&paper).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return BadRequest(fmt.Sprintf("引用的文献 %s 不属于当前课题或已删除", code))
	}
	if err != nil {
		return err
	}
	return s.checkPaperPageRange(ctx, projectID, paper, pageNo)
}

func (s *NoteSvc) checkProjectPaperExistsByCode(ctx context.Context, projectID, code string) error {
	var count int64
	err := s.DB.WithContext(ctx).
		Model(&model.Paper{}).
		Scopes(model.ScopeByProject(projectID)).
		Where("code = ? AND parse_status NOT IN ('deleting','deleted')", code).
		Count(&count).Error
	if err != nil {
		return err
	}
	if count == 0 {
		return BadRequest(fmt.Sprintf("引用的文献 %s 不属于当前课题或已删除", code))
	}
	return nil
}

func (s *NoteSvc) checkPaperPageRange(ctx context.Context, projectID string, paper model.Paper, pageNo int) error {
	if pageNo <= 0 {
		return BadRequest(fmt.Sprintf("文献 %s 页码必须为正整数", paper.Code))
	}
	if paper.PageCount != nil && pageNo > *paper.PageCount {
		return BadRequest(fmt.Sprintf("文献 %s 页码 %d 超出总页数 %d", paper.Code, pageNo, *paper.PageCount))
	}
	if !paper.IsSample {
		var count int64
		if err := s.DB.WithContext(ctx).
			Model(&model.PaperPage{}).
			Scopes(model.ScopeByProject(projectID)).
			Where("paper_id = ? AND page_no = ?", paper.ID, pageNo).
			Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return BadRequest(fmt.Sprintf("文献 %s 第 %d 页不存在解析文本", paper.Code, pageNo))
		}
	}
	return nil
}

// expandPaperCodeShorthand 将 "论文A/B"、"论文A、论文B" 等展开为 ["论文A", "论文B"]。
func expandPaperCodeShorthand(ref string) []string {
	parts := strings.FieldsFunc(ref, func(r rune) bool {
		return r == '/' || r == '、' || r == ',' || r == '，'
	})
	out := make([]string, 0, len(parts))
	for i, part := range parts {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if i > 0 && !strings.HasPrefix(p, "论文") {
			p = "论文" + p
		}
		out = append(out, p)
	}
	return out
}

func toNoteDTO(n model.Note, removed removedNotePaperSet) NoteDTO {
	refs := []string{}
	if strings.TrimSpace(n.PaperRefsJSON) != "" {
		_ = json.Unmarshal([]byte(n.PaperRefsJSON), &refs)
	}
	if refs == nil {
		refs = []string{}
	}
	return NoteDTO{
		ID:               n.ID,
		ProjectID:        n.ProjectID,
		NoteType:         n.NoteType,
		Title:            n.Title,
		TaskRef:          n.TaskRef,
		PaperRefs:        refs,
		RemovedPaperRefs: removed.forNote(n, refs),
		Goal:             n.Goal,
		Setup:            n.Setup,
		Observation:      n.Observation,
		NextStep:         n.NextStep,
		IsPrivate:        n.IsPrivate,
		UpdatedAt:        n.UpdatedAt,
	}
}

func cleanStringSlice(in []string) []string {
	out := make([]string, 0, len(in))
	for _, item := range in {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func mustMarshalJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(raw)
}
