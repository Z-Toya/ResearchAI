package service

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"researchai/internal/model"
)

const (
	DefaultMaterialLimit    = 20
	MaxMaterialLimit        = 100
	DefaultMaterialPages    = 3
	MaxMaterialPages        = 10
	MaxMaterialExcerptChars = 1200
)

var (
	ErrInvalidMaterialOptions = errors.New("资料参数无效：limit 为 1 至 100，offset 不小于 0，pages_per_paper 为 1 至 10，最多选择 100 篇文献")
	ErrPlanningMaterialScope  = errors.New("所选文献不存在、已移除或不属于当前课题")
)

type PlanningMaterialOptions struct {
	// nil selects all available papers; a non-nil empty slice selects none.
	PaperIDs      []string
	Offset        int
	Limit         int
	PagesPerPaper int
}

type PlanningMaterialPage struct {
	PageNo       int    `json:"page_no"`
	Excerpt      string `json:"excerpt"`
	IndexVersion int    `json:"index_version"`
	Truncated    bool   `json:"truncated"`
}

type PlanningMaterial struct {
	Paper PaperItem              `json:"paper"`
	Pages []PlanningMaterialPage `json:"pages"`
}

type PlanningMaterialBundle struct {
	ProjectID string             `json:"project_id"`
	Total     int64              `json:"total"`
	Offset    int                `json:"offset"`
	Limit     int                `json:"limit"`
	Materials []PlanningMaterial `json:"materials"`
}

var _ PlanningMaterialService = (*PaperLibrary)(nil)

func (s *PaperLibrary) GetPlanningMaterials(ctx context.Context, project string, options PlanningMaterialOptions) (PlanningMaterialBundle, error) {
	if options.Limit == 0 {
		options.Limit = DefaultMaterialLimit
	}
	if options.PagesPerPaper == 0 {
		options.PagesPerPaper = DefaultMaterialPages
	}
	out := PlanningMaterialBundle{ProjectID: project, Offset: options.Offset, Limit: options.Limit, Materials: []PlanningMaterial{}}
	if !validPaperID.MatchString(project) || options.Offset < 0 || options.Limit < 1 || options.Limit > MaxMaterialLimit || options.PagesPerPaper < 1 || options.PagesPerPaper > MaxMaterialPages || len(options.PaperIDs) > MaxMaterialLimit {
		return out, ErrInvalidMaterialOptions
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, id := range options.PaperIDs {
		if !validPaperID.MatchString(id) {
			return out, ErrInvalidMaterialOptions
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if options.PaperIDs != nil && len(ids) == 0 {
		return out, nil
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// SQLite read transactions already retain a snapshot. PostgreSQL needs this explicitly.
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY").Error; err != nil {
				return err
			}
		}
		if options.PaperIDs != nil {
			var count int64
			if err := tx.Model(&model.Paper{}).Scopes(model.ScopeByProject(project)).Where("id IN ? AND parse_status NOT IN ('deleted','deleting')", ids).Count(&count).Error; err != nil {
				return err
			}
			if count != int64(len(ids)) {
				return ErrPlanningMaterialScope
			}
		}
		q := tx.Model(&model.Paper{}).Scopes(model.ScopeByProject(project)).Where("parse_status NOT IN ('deleted','deleting') AND (index_version>0 OR local_index_version>0) AND is_sample=FALSE")
		if options.PaperIDs != nil {
			q = q.Where("id IN ?", ids)
		}
		if err := q.Count(&out.Total).Error; err != nil {
			return err
		}
		var papers []model.Paper
		if err := q.Order("code,id").Offset(options.Offset).Limit(options.Limit).Find(&papers).Error; err != nil {
			return err
		}
		for _, paper := range papers {
			material := PlanningMaterial{Paper: PaperItem{
				ID: paper.ID, Code: paper.Code, Title: paper.Title, Authors: paper.Authors, Year: paper.Year, Venue: paper.Venue,
				Category: paper.Category, Tags: DecodePaperTags(paper.TagsJSON), TagsReady: paper.TagsVersion >= PaperTagVersion, ParseStatus: paper.ParseStatus, PageCount: paper.PageCount, DatasetInfo: paper.DatasetInfo,
				ComputeInfo: paper.ComputeInfo, Focus: paper.Focus, Limitation: paper.Limitation, LastError: paper.LastError,
				IndexVersion: paper.PageVersion(), IsSample: paper.IsSample, HasFile: paper.FilePath != nil && *paper.FilePath != "",
			}, Pages: []PlanningMaterialPage{}}
			var pages []model.PaperPage
			if err := tx.Scopes(model.ScopeByProject(project)).Where("paper_id=?", paper.ID).Order("page_no").Limit(options.PagesPerPaper).Find(&pages).Error; err != nil {
				return err
			}
			for _, page := range pages {
				runes := []rune(page.Content)
				truncated := len(runes) > MaxMaterialExcerptChars
				if truncated {
					runes = runes[:MaxMaterialExcerptChars]
				}
				material.Pages = append(material.Pages, PlanningMaterialPage{PageNo: page.PageNo, Excerpt: string(runes), IndexVersion: paper.PageVersion(), Truncated: truncated})
			}
			out.Materials = append(out.Materials, material)
		}
		return nil
	})
	if err != nil {
		out.Materials = []PlanningMaterial{}
		out.Total = 0
	}
	return out, err
}
