package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"researchai/internal/model"
)

var (
	ErrPaperBusy      = errors.New("文献正在解析，请稍后重试")
	ErrPaperNoFile    = errors.New("该文献没有可解析的 PDF 原件")
	ErrInvalidSearch  = errors.New("请输入检索内容，并选择有效的检索层")
	ErrRAGUnavailable = errors.New("检索服务暂不可用")
)

func (s *PaperLibrary) Reparse(ctx context.Context, project, paper string) (PaperItem, error) {
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var record model.Paper
		if err := tx.Scopes(model.ScopeByProject(project)).Where("id=? AND parse_status NOT IN ('deleting','deleted')", paper).Take(&record).Error; err != nil {
			return err
		}
		if record.FilePath == nil || *record.FilePath == "" {
			return ErrPaperNoFile
		}
		if record.ParseStatus == "processing" {
			return ErrPaperBusy
		}
		if record.ParseStatus == "pending" {
			return nil
		}
		result := tx.Model(&model.Paper{}).Scopes(model.ScopeByProject(project)).
			Where("id=? AND parse_status=? AND parse_version=?", paper, record.ParseStatus, record.ParseVersion).
			Updates(map[string]any{"parse_status": "pending", "lease_until": nil, "last_error": ""})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrPaperBusy
		}
		return nil
	})
	if err != nil {
		return PaperItem{}, err
	}
	return s.Get(ctx, project, paper)
}

func (s *PaperLibrary) MarkDeleting(ctx context.Context, project, paper string) (string, error) {
	status := "deleting"
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var record model.Paper
		if err := tx.Scopes(model.ScopeByProject(project)).Where("id=?", paper).Take(&record).Error; err != nil {
			return err
		}
		if record.ParseStatus == "deleted" || record.ParseStatus == "deleting" {
			status = record.ParseStatus
			return nil
		}
		result := tx.Model(&model.Paper{}).Scopes(model.ScopeByProject(project)).Where("id=? AND parse_status NOT IN ('deleted','deleting')", paper).
			Updates(map[string]any{"parse_status": "deleting", "parse_version": gorm.Expr("parse_version+1"), "lease_until": nil, "last_error": ""})
		if result.Error != nil {
			return result.Error
		}
		if err := cleanupPaperNotesAndAnnotations(tx, project, record.ID, record.Code); err != nil {
			return err
		}
		return tx.Where("project_id=? AND paper_id=?", project, paper).Delete(&model.ChapterCache{}).Error
	})
	return status, err
}

func cleanupPaperNotesAndAnnotations(tx *gorm.DB, projectID, paperID, paperCode string) error {
	if err := tx.Where("project_id = ? AND paper_id = ?", projectID, paperID).Delete(&model.Annotation{}).Error; err != nil {
		return err
	}
	var notes []model.Note
	if err := tx.Where("project_id = ?", projectID).Find(&notes).Error; err != nil {
		return err
	}
	codeTrim := strings.TrimSpace(paperCode)
	anchorPrefix := "[[paper:" + paperID + ":"
	barePrefix := "paper:" + paperID + ":"

	refMatchesPaper := func(ref string) bool {
		r := strings.TrimSpace(ref)
		if r == "" {
			return false
		}
		if strings.Contains(r, anchorPrefix) || strings.HasPrefix(r, barePrefix) || r == paperID {
			return true
		}
		if codeTrim != "" {
			if r == codeTrim || strings.HasPrefix(r, codeTrim+" ") || strings.HasPrefix(r, codeTrim+"p.") || strings.Contains(r, "|"+codeTrim) {
				return true
			}
		}
		return false
	}

	for _, n := range notes {
		var refs []string
		_ = json.Unmarshal([]byte(n.PaperRefsJSON), &refs)
		matchedInRefs := false
		keptRefs := make([]string, 0, len(refs))
		for _, r := range refs {
			if refMatchesPaper(r) {
				matchedInRefs = true
				continue
			}
			keptRefs = append(keptRefs, r)
		}
		contentCombined := n.Goal + "\n" + n.Setup + "\n" + n.Observation + "\n" + n.NextStep
		matchedInBody := strings.Contains(contentCombined, anchorPrefix) ||
			(codeTrim != "" && n.NoteType == "reading" && len(refs) == 0 && strings.Contains(n.Title+" "+contentCombined, codeTrim))

		if matchedInRefs {
			if len(keptRefs) == 0 {
				if err := tx.Where("project_id = ? AND id = ?", projectID, n.ID).Delete(&model.Note{}).Error; err != nil {
					return err
				}
			} else {
				encoded, _ := json.Marshal(keptRefs)
				if err := tx.Model(&model.Note{}).Where("project_id = ? AND id = ?", projectID, n.ID).Update("paper_refs_json", string(encoded)).Error; err != nil {
					return err
				}
			}
		} else if matchedInBody && len(refs) == 0 {
			if err := tx.Where("project_id = ? AND id = ?", projectID, n.ID).Delete(&model.Note{}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// RemoveOriginal accepts only server-owned filenames, including during deletion retries.
func (s *PaperLibrary) RemoveOriginal(ctx context.Context, project, paper string) error {
	if !validPaperID.MatchString(project) || !validPaperID.MatchString(paper) {
		return ErrInvalidPDF
	}
	root, err := s.storageRoot()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, project)
	resolved, err := filepath.EvalSymlinks(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if resolved != dir {
		return errors.New("invalid project upload directory")
	}
	err = os.Remove(filepath.Join(dir, paper+".pdf"))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// CreatePlaceholder lets recommendation adoption remain idempotent without scheduling a missing file.
func (s *PaperLibrary) CreatePlaceholder(ctx context.Context, project, title, sourceRef string) (PaperItem, error) {
	if !validPaperID.MatchString(project) || strings.TrimSpace(title) == "" || sourceRef == "" {
		return PaperItem{}, ErrInvalidSearch
	}
	digest := sha256.Sum256([]byte(project + "\x00" + sourceRef))
	id := fmt.Sprintf("rec-%x", digest[:16])
	record := model.Paper{ID: id, ProjectID: project, Code: "论文-" + id[4:12], Title: strings.TrimSpace(title), ParseStatus: "pending"}
	if err := s.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&record).Error; err != nil {
		return PaperItem{}, err
	}
	return s.Get(ctx, project, id)
}

func (s *PaperLibrary) PublishedVersions(ctx context.Context, project string, selected map[string]int) (map[string]int, error) {
	versions := map[string]int{}
	if selected != nil && len(selected) == 0 {
		return versions, nil
	}
	q := s.DB.WithContext(ctx).Model(&model.Paper{}).Scopes(model.ScopeByProject(project)).
		Where("parse_status NOT IN ('deleted','deleting') AND index_version>0 AND is_sample=FALSE")
	if selected != nil {
		ids := make([]string, 0, len(selected))
		for id := range selected {
			ids = append(ids, id)
		}
		q = q.Where("id IN ?", ids)
	}
	var papers []model.Paper
	if err := q.Select("id,index_version").Find(&papers).Error; err != nil {
		return nil, err
	}
	for _, paper := range papers {
		if version, ok := selected[paper.ID]; selected == nil || ok && version == paper.IndexVersion {
			versions[paper.ID] = paper.IndexVersion
		}
	}
	return versions, nil
}

func (s *PaperLibrary) Count(ctx context.Context, project string) (int64, error) {
	var count int64
	err := s.DB.WithContext(ctx).Model(&model.Paper{}).Scopes(model.ScopeByProject(project)).Where("parse_status NOT IN ('deleted','deleting')").Count(&count).Error
	return count, err
}

// CleanupOrphans never traverses symlinks and only touches old generated upload filenames.
// A grace period keeps files being streamed or committed by a live request safe.
func (s *PaperLibrary) CleanupOrphans(ctx context.Context, before time.Time) error {
	root, err := s.storageRoot()
	if err != nil {
		return err
	}
	projects, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, project := range projects {
		if !project.IsDir() || !validPaperID.MatchString(project.Name()) {
			continue
		}
		folder := filepath.Join(root, project.Name())
		files, err := os.ReadDir(folder)
		if err != nil {
			return err
		}
		for _, file := range files {
			if err := ctx.Err(); err != nil {
				return err
			}
			if file.IsDir() || file.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := file.Name()
			temporary := strings.HasPrefix(name, ".upload-") && strings.HasSuffix(name, ".tmp")
			id := strings.TrimSuffix(name, ".pdf")
			original := strings.HasSuffix(name, ".pdf") && validPaperID.MatchString(id)
			if !temporary && !original {
				continue
			}
			info, err := file.Info()
			if err != nil {
				return err
			}
			if !info.ModTime().Before(before) {
				continue
			}
			if original {
				var count int64
				if err := s.DB.WithContext(ctx).Model(&model.Paper{}).Scopes(model.ScopeByProject(project.Name())).Where("id=? AND parse_status<>'deleted'", id).Count(&count).Error; err != nil {
					return err
				}
				if count != 0 {
					continue
				}
			}
			if err := os.Remove(filepath.Join(folder, name)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}
