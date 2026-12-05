package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"
	"researchai/internal/model"
	"researchai/internal/service"
)

var ErrLeaseLost = errors.New("paper job lease expired or was replaced")

type VersionCleaner interface {
	Prune(context.Context, string, string, string, int) error
}

type Worker struct {
	DB      *gorm.DB
	RAG     service.PaperService
	Library *service.PaperLibrary
	Lease   time.Duration
	Timeout time.Duration
	Now     func() time.Time
}

func New(db *gorm.DB, rag service.PaperService, library *service.PaperLibrary, timeout time.Duration) *Worker {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Worker{DB: db, RAG: rag, Library: library, Timeout: timeout, Lease: timeout + 30*time.Second, Now: time.Now}
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000000Z") }

func (w *Worker) claim(ctx context.Context, deleting bool) (model.Paper, error) {
	now := stamp(w.Now())
	lease := stamp(w.Now().Add(w.Lease))
	state := "pending"
	if deleting {
		state = "deleting"
	}
	var candidate model.Paper
	query := w.DB.WithContext(ctx).Where("parse_status=? AND (lease_until IS NULL OR lease_until<=?)", state, now)
	if !deleting {
		query = query.Where("file_path IS NOT NULL AND file_path<>''")
	}
	if err := query.Order("id").Take(&candidate).Error; err != nil {
		return candidate, err
	}
	nextState := "processing"
	if deleting {
		nextState = "deleting"
	}
	nextVersion := max(candidate.ParseVersion, candidate.IndexVersion) + 1
	result := w.DB.WithContext(ctx).Model(&model.Paper{}).Scopes(model.ScopeByProject(candidate.ProjectID)).
		Where("id=? AND parse_status=? AND parse_version=? AND (lease_until IS NULL OR lease_until<=?)", candidate.ID, state, candidate.ParseVersion, now).
		Updates(map[string]any{"parse_status": nextState, "parse_version": nextVersion, "lease_until": lease, "last_error": ""})
	if result.Error != nil {
		return candidate, result.Error
	}
	if result.RowsAffected != 1 {
		return candidate, ErrLeaseLost
	}
	candidate.ParseStatus = nextState
	candidate.ParseVersion = nextVersion
	candidate.LeaseUntil = &lease
	return candidate, nil
}

func (w *Worker) owned(db *gorm.DB, paper model.Paper) *gorm.DB {
	return db.Model(&model.Paper{}).Scopes(model.ScopeByProject(paper.ProjectID)).
		Where("id=? AND parse_status=? AND parse_version=? AND lease_until=? AND lease_until>?", paper.ID, paper.ParseStatus, paper.ParseVersion, *paper.LeaseUntil, stamp(w.Now()))
}

func validateParsed(parsed service.Parsed, version int) error {
	if parsed.Version != version || parsed.Count < 1 || parsed.Count > 300 || len(parsed.Pages) != parsed.Count || parsed.Chunks < 1 {
		return errors.New("解析服务返回了无效的页数或索引版本")
	}
	text := false
	for i, page := range parsed.Pages {
		if page.No != i+1 {
			return errors.New("解析服务返回的页码不连续")
		}
		text = text || strings.TrimSpace(page.Text) != ""
	}
	if !text {
		return errors.New("PDF 没有可提取文本，可能是扫描件")
	}
	return nil
}

func (w *Worker) publish(ctx context.Context, paper model.Paper, parsed service.Parsed) error {
	if err := validateParsed(parsed, paper.ParseVersion); err != nil {
		return err
	}
	return w.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := w.owned(tx, paper).Updates(map[string]any{"tags_json": service.EncodePaperTags(service.ExtractPaperTags(paper.Title, parsed.Pages)), "tags_version": service.PaperTagVersion, "parse_status": "ready", "index_version": paper.ParseVersion, "page_count": parsed.Count, "lease_until": nil, "last_error": ""})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrLeaseLost
		}
		if err := tx.Where("project_id=? AND paper_id=?", paper.ProjectID, paper.ID).Delete(&model.PaperPage{}).Error; err != nil {
			return err
		}
		pages := make([]model.PaperPage, 0, len(parsed.Pages))
		for _, page := range parsed.Pages {
			pages = append(pages, model.PaperPage{ID: model.ID(), ProjectID: paper.ProjectID, PaperID: paper.ID, PageNo: page.No, Content: page.Text, KeyPointsJSON: "[]"})
		}
		if err := tx.CreateInBatches(pages, 50).Error; err != nil {
			return err
		}
		return tx.Where("project_id=? AND paper_id=?", paper.ProjectID, paper.ID).Delete(&model.ChapterCache{}).Error
	})
}

func (w *Worker) recordFailure(ctx context.Context, paper model.Paper, cause error) error {
	message := []rune(cause.Error())
	if len(message) > 500 {
		message = message[:500]
	}
	values := map[string]any{"lease_until": nil, "last_error": string(message)}
	if paper.ParseStatus == "processing" {
		values["parse_status"] = "failed"
	} else {
		values["lease_until"] = stamp(w.Now().Add(5 * time.Second))
	}
	return w.owned(w.DB.WithContext(ctx), paper).Updates(values).Error
}

func (w *Worker) remove(ctx context.Context, paper model.Paper) error {
	if err := w.RAG.Delete(ctx, "delete-"+paper.ID, paper.ProjectID, paper.ID); err != nil {
		return err
	}
	if err := w.Library.RemoveOriginal(ctx, paper.ProjectID, paper.ID); err != nil {
		return err
	}
	return w.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := w.owned(tx, paper).Updates(map[string]any{"parse_status": "deleted", "lease_until": nil, "last_error": "", "tags_json": "[]", "tags_version": 0})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrLeaseLost
		}
		if err := tx.Where("project_id=? AND paper_id=?", paper.ProjectID, paper.ID).Delete(&model.PaperPage{}).Error; err != nil {
			return err
		}
		return tx.Where("project_id=? AND paper_id=?", paper.ProjectID, paper.ID).Delete(&model.ChapterCache{}).Error
	})
}

// RunOnce is also used by integration tests and maintenance/rebuild commands.
func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := w.DB.WithContext(ctx).Model(&model.Paper{}).Where("parse_status='processing' AND (lease_until IS NULL OR lease_until<=?)", stamp(w.Now())).
		Updates(map[string]any{"parse_status": "pending", "lease_until": nil}).Error; err != nil {
		return false, err
	}
	paper, err := w.claim(ctx, true)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		paper, err = w.claim(ctx, false)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return w.Library.BackfillTags(ctx)
	}
	if err != nil {
		return false, err
	}
	jobCtx, cancel := context.WithTimeout(ctx, w.Timeout)
	defer cancel()
	if paper.ParseStatus == "deleting" {
		err = w.remove(jobCtx, paper)
	} else {
		var parsed service.Parsed
		parsed, err = w.RAG.Parse(jobCtx, "parse-"+paper.ID, paper.ProjectID, paper.ID, paper.Code, paper.ParseVersion)
		if err == nil {
			err = w.publish(jobCtx, paper, parsed)
		}
		if err == nil {
			if cleaner, ok := w.RAG.(VersionCleaner); ok {
				if cleanErr := cleaner.Prune(jobCtx, "prune-"+paper.ID, paper.ProjectID, paper.ID, paper.ParseVersion); cleanErr != nil {
					slog.WarnContext(ctx, "index cleanup deferred", "error", cleanErr)
				}
			}
		}
	}
	if err != nil && !errors.Is(err, ErrLeaseLost) && ctx.Err() == nil {
		// A job timeout must not prevent recording its failure with the parent context.
		if saveErr := w.recordFailure(ctx, paper, err); saveErr != nil {
			return true, fmt.Errorf("%v; record failure: %w", err, saveErr)
		}
	}
	return true, err
}

func (w *Worker) Prune(ctx context.Context) error {
	cleaner, ok := w.RAG.(VersionCleaner)
	if !ok {
		return nil
	}
	var papers []model.Paper
	if err := w.DB.WithContext(ctx).Where("index_version>0 AND is_sample=FALSE AND parse_status NOT IN ('deleted','deleting')").Find(&papers).Error; err != nil {
		return err
	}
	for _, paper := range papers {
		if err := cleaner.Prune(ctx, "prune-"+paper.ID, paper.ProjectID, paper.ID, paper.IndexVersion); err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) Run(ctx context.Context) {
	pruneAt := w.Now().Add(time.Minute)
	for ctx.Err() == nil {
		worked, err := w.RunOnce(ctx)
		if err != nil && !errors.Is(err, ErrLeaseLost) && ctx.Err() == nil {
			slog.WarnContext(ctx, "paper job failed", "error", err)
		}
		if w.Now().After(pruneAt) {
			if err := w.Prune(ctx); err != nil {
				slog.WarnContext(ctx, "index cleanup failed", "error", err)
			}
			if err := w.Library.CleanupOrphans(ctx, w.Now().Add(-time.Hour)); err != nil {
				slog.WarnContext(ctx, "orphan upload cleanup failed", "error", err)
			}
			pruneAt = w.Now().Add(time.Minute)
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
