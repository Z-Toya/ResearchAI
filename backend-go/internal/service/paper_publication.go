package service

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"researchai/internal/model"
)

var ErrPaperLeaseLost = errors.New("paper job lease expired or was replaced")

func PaperJobStamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z")
}

// PaperJobOwned fences both synchronous parsers and queue workers with the lease
// captured when the job was claimed, rather than a freshly read replacement lease.
func PaperJobOwned(db *gorm.DB, paper model.Paper, now time.Time) *gorm.DB {
	return db.Model(&model.Paper{}).Scopes(model.ScopeByProject(paper.ProjectID)).
		Where("id=? AND parse_status=? AND parse_version=? AND lease_until=? AND lease_until>?",
			paper.ID, paper.ParseStatus, paper.ParseVersion, paper.LeaseUntil, PaperJobStamp(now))
}

// PublishParsedPaper publishes pages, planning metadata, tags and the index version
// in one fenced transaction. Explicitly supplied metadata remains authoritative.
func PublishParsedPaper(ctx context.Context, db *gorm.DB, paper model.Paper, parsed []Page, now time.Time) error {
	summary := ExtractPaperMetadataFromPages(paper.Title, parsed)
	values := map[string]any{
		"parse_status": "ready", "index_version": paper.ParseVersion, "local_index_version": 0, "page_count": len(parsed),
		"lease_until": nil, "last_error": "",
		"tags_json": EncodePaperTags(ExtractPaperTags(paper.Title, parsed)), "tags_version": PaperTagVersion,
	}
	return publishPaperPages(ctx, db, paper, parsed, summary, values, now)
}

// PublishLocalPaper publishes readable text without advancing the Python index.
// lease_until doubles as a retry cooldown while the report remains ready.
func PublishLocalPaper(ctx context.Context, db *gorm.DB, paper model.Paper, parsed []Page, now time.Time) error {
	summary := ExtractPaperMetadataFromPages(paper.Title, parsed)
	values := map[string]any{
		"parse_status": "ready", "local_index_version": paper.ParseVersion, "page_count": len(parsed),
		"lease_until": PaperJobStamp(now.Add(LocalPaperRetryDelay)), "last_error": "",
		"tags_json": EncodePaperTags(ExtractPaperTags(paper.Title, parsed)), "tags_version": PaperTagVersion,
	}
	return publishPaperPages(ctx, db, paper, parsed, summary, values, now)
}

const LocalPaperRetryDelay = 30 * time.Second

func publishPaperPages(ctx context.Context, db *gorm.DB, paper model.Paper, parsed []Page, summary PaperExtractedSummary, values map[string]any, now time.Time) error {
	for _, field := range []struct{ name, existing, extracted string }{
		{"focus", paper.Focus, summary.Focus},
		{"dataset_info", paper.DatasetInfo, summary.DatasetInfo},
		{"compute_info", paper.ComputeInfo, summary.ComputeInfo},
		{"limitation", paper.Limitation, summary.Limitation},
		{"category", paper.Category, summary.Category},
	} {
		if field.existing == "" || field.existing == "解析完成后提取" || field.existing == "待解析归类" {
			values[field.name] = field.extracted
		}
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := PaperJobOwned(tx, paper, now).Updates(values)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrPaperLeaseLost
		}
		if err := tx.Where("project_id=? AND paper_id=?", paper.ProjectID, paper.ID).Delete(&model.PaperPage{}).Error; err != nil {
			return err
		}
		pages := make([]model.PaperPage, 0, len(parsed))
		for _, page := range parsed {
			points := summary.PageKeyPoint[page.No]
			if points == "" {
				points = "[]"
			}
			pages = append(pages, model.PaperPage{ID: model.ID(), ProjectID: paper.ProjectID,
				PaperID: paper.ID, PageNo: page.No, Content: page.Text, KeyPointsJSON: points})
		}
		if err := tx.CreateInBatches(pages, 50).Error; err != nil {
			return err
		}
		return tx.Where("project_id=? AND paper_id=?", paper.ProjectID, paper.ID).Delete(&model.ChapterCache{}).Error
	})
}
