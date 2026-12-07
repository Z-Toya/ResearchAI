package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode"

	"gorm.io/gorm"
	"researchai/internal/model"
)

// EvidenceSvc 提供课题隔离的论文页码/摘录、实验版本、研究笔记与正文锚点核验能力。
type EvidenceSvc struct {
	DB *gorm.DB
}

var _ EvidenceService = (*EvidenceSvc)(nil)

func NewEvidenceService(db *gorm.DB) *EvidenceSvc {
	return &EvidenceSvc{DB: db}
}

// VerifyPage 核验检索命中页是否存在、已就绪、版本匹配且摘录在页文本内。
func (s *EvidenceSvc) VerifyPage(ctx context.Context, projectID string, hit Hit) (bool, error) {
	if projectID == "" || strings.TrimSpace(hit.PaperID) == "" || hit.PageNo <= 0 {
		return false, nil
	}
	var paper model.Paper
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", hit.PaperID).
		Take(&paper).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if paper.ParseStatus != "ready" {
		return false, nil
	}
	if hit.Version > 0 && paper.PageVersion() != hit.Version {
		return false, nil
	}
	if paper.PageCount != nil && hit.PageNo > *paper.PageCount {
		return false, nil
	}
	var page model.PaperPage
	err = s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("paper_id = ? AND page_no = ?", hit.PaperID, hit.PageNo).
		Take(&page).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(hit.Excerpt) == "" || !containsNormalized(page.Content, hit.Excerpt) {
		return false, nil
	}
	return true, nil
}

// VerifyPaperExcerpt 核验论文指定页是否存在且就绪，并强制比对非空摘录是否在页文本中。
// 空摘录一律返回 verified=false（证据不足）；当论文在本课题不存在或已删除时返回 sourceRemoved=true。
func (s *EvidenceSvc) VerifyPaperExcerpt(ctx context.Context, projectID, paperID string, pageNo int, excerpt string) (bool, bool, error) {
	page, pageValid, removed, err := s.verifyPaperPage(ctx, projectID, paperID, pageNo)
	if err != nil || removed || !pageValid {
		return false, removed, err
	}
	if strings.TrimSpace(excerpt) == "" {
		return false, false, nil
	}
	return containsNormalized(page.Content, excerpt), false, nil
}

// verifyPaperPage 仅核验论文属于当前课题、解析就绪且目标页码存在（供内联页码锚点与摘录核验共用）。
func (s *EvidenceSvc) verifyPaperPage(ctx context.Context, projectID, paperID string, pageNo int) (model.PaperPage, bool, bool, error) {
	if projectID == "" || strings.TrimSpace(paperID) == "" {
		return model.PaperPage{}, false, false, nil
	}
	var paper model.Paper
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", paperID).
		Take(&paper).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.PaperPage{}, false, true, nil
	}
	if err != nil {
		return model.PaperPage{}, false, false, err
	}
	if paper.ParseStatus == "deleting" || paper.ParseStatus == "deleted" {
		return model.PaperPage{}, false, true, nil
	}
	if paper.ParseStatus != "ready" || pageNo <= 0 {
		return model.PaperPage{}, false, false, nil
	}
	if paper.PageCount != nil && pageNo > *paper.PageCount {
		return model.PaperPage{}, false, false, nil
	}

	var page model.PaperPage
	err = s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("paper_id = ? AND page_no = ?", paperID, pageNo).
		Take(&page).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.PaperPage{}, false, false, nil
	}
	if err != nil {
		return model.PaperPage{}, false, false, err
	}
	return page, true, false, nil
}

// VerifyExperiment 核验实验版本是否存在且属于本课题（支持按 expID 或 expCode+versionTag）。
func (s *EvidenceSvc) VerifyExperiment(ctx context.Context, projectID, expID, versionTag string) (bool, error) {
	if projectID == "" || strings.TrimSpace(expID) == "" {
		return false, nil
	}
	exp, found, err := s.findExperiment(ctx, projectID, expID, versionTag)
	if err != nil {
		return false, err
	}
	return found && exp.ID != "", nil
}

// VerifyExperimentMetric 核验本课题指定实验是否包含目标指标组。
func (s *EvidenceSvc) VerifyExperimentMetric(ctx context.Context, projectID, expID, groupName string) (bool, error) {
	if projectID == "" || strings.TrimSpace(expID) == "" || strings.TrimSpace(groupName) == "" {
		return false, nil
	}
	var count int64
	err := s.DB.WithContext(ctx).
		Model(&model.ExperimentMetric{}).
		Scopes(model.ScopeByProject(projectID)).
		Where("experiment_id = ? AND group_name = ?", expID, groupName).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// VerifyNote 核验研究笔记是否存在且属于本课题。
func (s *EvidenceSvc) VerifyNote(ctx context.Context, projectID, noteID string) (bool, error) {
	if projectID == "" || strings.TrimSpace(noteID) == "" {
		return false, nil
	}
	var count int64
	err := s.DB.WithContext(ctx).
		Model(&model.Note{}).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ?", noteID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

type parsedAnchor struct {
	key      string
	kind     string // paper | exp | note | file
	targetID string
	locator  string
	label    string
}

// ParseAnchors 解析正文中所有未转义的引用锚点，与前端 CitationText.tsx 规则保持一致。
func ParseAnchors(texts ...string) []parsedAnchor {
	var anchors []parsedAnchor
	seen := make(map[string]bool)

	for _, input := range texts {
		cursor := 0
		for cursor < len(input) {
			// 跳过转义锚点 \[[...]]
			if input[cursor] == '\\' && cursor+2 < len(input) && input[cursor+1:cursor+3] == "[[" {
				cursor += 3
				continue
			}
			if cursor+1 < len(input) && input[cursor:cursor+2] == "[[" {
				closeIdx := strings.Index(input[cursor+2:], "]]")
				if closeIdx == -1 {
					break
				}
				closePos := cursor + 2 + closeIdx
				inner := input[cursor+2 : closePos]
				if strings.Contains(inner, "[[") {
					cursor += 2
					continue
				}
				pipeIdx := strings.IndexByte(inner, '|')
				if pipeIdx == -1 {
					cursor = closePos + 2
					continue
				}
				metaPart := strings.TrimSpace(inner[:pipeIdx])
				label := strings.TrimSpace(inner[pipeIdx+1:])
				parts := strings.Split(metaPart, ":")
				for i := range parts {
					parts[i] = strings.TrimSpace(parts[i])
				}
				if len(parts) < 2 || label == "" || parts[1] == "" {
					cursor = closePos + 2
					continue
				}
				kind := parts[0]
				targetID := parts[1]
				locator := ""
				if len(parts) >= 3 {
					locator = parts[2]
				}
				if kind != "paper" && kind != "exp" && kind != "note" && kind != "file" {
					cursor = closePos + 2
					continue
				}
				if kind == "paper" && locator == "" {
					cursor = closePos + 2
					continue
				}
				key := kind + ":" + targetID
				if locator != "" {
					key += ":" + locator
				}
				if !seen[key] {
					seen[key] = true
					anchors = append(anchors, parsedAnchor{
						key:      key,
						kind:     kind,
						targetID: targetID,
						locator:  locator,
						label:    label,
					})
				}
				cursor = closePos + 2
				continue
			}
			cursor++
		}
	}
	return anchors
}

// VerifyAnchors 解析并逐条核验正文中的全部引用锚点，跨课题、越界页码与不存在版本均标记 verified=false。
func (s *EvidenceSvc) VerifyAnchors(ctx context.Context, projectID string, texts ...string) ([]CitationRef, error) {
	parsed := ParseAnchors(texts...)
	out := make([]CitationRef, 0, len(parsed))

	for _, a := range parsed {
		switch a.kind {
		case "paper":
			pageNo, convErr := strconv.Atoi(a.locator)
			ref := CitationRef{
				Kind:     "paper",
				TargetID: a.targetID,
				Label:    a.label,
				PageNo:   pageNo,
			}
			if convErr != nil || pageNo <= 0 {
				ref.PageNo = 0
				ref.Verified = false
				out = append(out, ref)
				continue
			}
			page, pageValid, removed, err := s.verifyPaperPage(ctx, projectID, a.targetID, pageNo)
			if err != nil {
				return nil, err
			}
			ref.Verified = pageValid
			ref.SourceRemoved = removed
			if removed {
				ref.Excerpt = "来源已移除"
			} else if pageValid {
				ref.Excerpt = clipRunes(strings.TrimSpace(page.Content), 80)
			}
			out = append(out, ref)

		case "exp":
			ref := CitationRef{
				Kind:       "experiment",
				TargetID:   a.targetID,
				Label:      a.label,
				VersionTag: a.locator,
			}
			exp, found, err := s.findExperiment(ctx, projectID, a.targetID, a.locator)
			if err != nil {
				return nil, err
			}
			if found {
				ref.Verified = true
				ref.TargetID = exp.ID
				ref.VersionTag = exp.VersionTag
				summary := strings.TrimSpace(exp.Summary)
				if summary == "" {
					summary = exp.Title
				}
				ref.Excerpt = clipRunes(summary, 80)
			}
			out = append(out, ref)

		case "note":
			ref := CitationRef{
				Kind:     "note",
				TargetID: a.targetID,
				Label:    a.label,
			}
			var note model.Note
			err := s.DB.WithContext(ctx).
				Scopes(model.ScopeByProject(projectID)).
				Where("id = ?", a.targetID).
				Take(&note).Error
			if err == nil {
				ref.Verified = true
				obs := strings.TrimSpace(note.Observation)
				if obs == "" {
					obs = note.Title
				}
				ref.Excerpt = clipRunes(obs, 80)
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, err
			}
			out = append(out, ref)

		case "file":
			// [[file:<file_id>|label]] 指向阶段归档文件；文件被删除后标记为未核验，引用文字保留。
			ref := CitationRef{
				Kind:     "stage_file",
				TargetID: a.targetID,
				Label:    a.label,
			}
			var file model.StageFile
			err := s.DB.WithContext(ctx).
				Scopes(model.ScopeByProject(projectID)).
				Where("id = ?", a.targetID).
				Take(&file).Error
			if err == nil {
				ref.Verified = true
				ref.Excerpt = clipRunes(strings.TrimSpace(file.FileName+" "+file.Note), 80)
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, err
			}
			out = append(out, ref)
		}
	}
	return out, nil
}

func (s *EvidenceSvc) findExperiment(ctx context.Context, projectID, expIDOrCode, versionTag string) (model.Experiment, bool, error) {
	var exp model.Experiment
	q := s.DB.WithContext(ctx).Scopes(model.ScopeByProject(projectID)).Where("id = ?", expIDOrCode)
	if strings.TrimSpace(versionTag) != "" {
		q = q.Where("version_tag = ?", strings.TrimSpace(versionTag))
	}
	err := q.Take(&exp).Error
	if err == nil {
		return exp, true, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Experiment{}, false, err
	}
	if strings.TrimSpace(versionTag) != "" {
		err = s.DB.WithContext(ctx).
			Scopes(model.ScopeByProject(projectID)).
			Where("exp_code = ? AND version_tag = ?", strings.TrimSpace(expIDOrCode), strings.TrimSpace(versionTag)).
			Take(&exp).Error
		if err == nil {
			return exp, true, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return model.Experiment{}, false, err
		}
	}
	return model.Experiment{}, false, nil
}

// containsNormalized 先尝试原串包含，再做空白归一化（处理 PDF 双栏换行与多空格）与大小写不敏感匹配。
func containsNormalized(content, excerpt string) bool {
	if strings.TrimSpace(excerpt) == "" {
		return true
	}
	if strings.Contains(content, excerpt) {
		return true
	}
	normContent := normalizeSpace(content)
	normExcerpt := normalizeSpace(excerpt)
	if normExcerpt == "" {
		return true
	}
	return strings.Contains(normContent, normExcerpt)
}

func normalizeSpace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inSpace := false
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		b.WriteRune(unicode.ToLower(r))
		inSpace = false
	}
	return b.String()
}

func clipRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max]) + "…"
}
