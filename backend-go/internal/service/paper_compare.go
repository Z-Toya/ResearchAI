package service

import (
	"context"
	"strings"

	"gorm.io/gorm"
	"researchai/internal/model"
)

func activeProjectPapers(db *gorm.DB, projectID string) *gorm.DB {
	return db.Model(&model.Paper{}).Scopes(model.ScopeByProject(projectID)).
		Where("parse_status NOT IN ('deleted', 'deleting')")
}

func recommendationPaperID(recommendationID string) string {
	return "p-rec-" + recommendationID
}

func createRecommendedPaper(tx *gorm.DB, rec model.Recommendation) error {
	var existing []string
	if err := tx.Model(&model.Paper{}).Scopes(model.ScopeByProject(rec.ProjectID)).Pluck("code", &existing).Error; err != nil {
		return err
	}
	used := make(map[string]bool, len(existing))
	for _, code := range existing {
		used[code] = true
	}
	code := ""
	for index := 1; ; index++ {
		letters := ""
		for n := index; n > 0; n = (n - 1) / 26 {
			letters = string(rune('A'+(n-1)%26)) + letters
		}
		code = "论文" + letters
		if !used[code] {
			break
		}
	}
	year, _, _ := strings.Cut(strVal(rec.PubDate), "-")
	return tx.Create(&model.Paper{
		ID: recommendationPaperID(rec.ID), ProjectID: rec.ProjectID, Code: code,
		Title: rec.Title, Venue: rec.SourceVenue, Year: year, Category: "推荐拓展", ParseStatus: "pending",
	}).Error
}

type PaperCompareColumn struct {
	PaperID     string `json:"paper_id"`
	PaperCode   string `json:"paper_code"`
	Title       string `json:"title"`
	Venue       string `json:"venue"`
	Year        string `json:"year"`
	ParseStatus string `json:"parse_status"`
	HasFile     bool   `json:"has_file"`
}

type PaperCompareCell struct {
	PaperID  string `json:"paper_id"`
	Text     string `json:"text"`
	PageNo   int    `json:"page_no,omitempty"`
	Verified bool   `json:"verified"`
}

type PaperCompareRow struct {
	Dimension string             `json:"dimension"`
	Cells     []PaperCompareCell `json:"cells"`
	Insight   string             `json:"insight"`
}

type PaperComparison struct {
	Papers         []PaperCompareColumn `json:"papers"`
	Rows           []PaperCompareRow    `json:"rows"`
	SuggestedTopic string               `json:"suggested_topic"`
}

func CompareProjectPapers(ctx context.Context, db *gorm.DB, projectID string, paperIDs []string) (PaperComparison, error) {
	db = db.WithContext(ctx)
	result := PaperComparison{Papers: []PaperCompareColumn{}, Rows: []PaperCompareRow{}}
	query := activeProjectPapers(db, projectID)
	var selected []model.Paper
	if len(paperIDs) == 0 {
		if err := query.Where("parse_status = 'ready'").Order("code, id").Limit(2).Find(&selected).Error; err != nil {
			return result, err
		}
	} else {
		var matches []model.Paper
		if err := query.Where("id IN ?", paperIDs).Find(&matches).Error; err != nil {
			return result, err
		}
		byID := make(map[string]model.Paper, len(matches))
		for _, paper := range matches {
			byID[paper.ID] = paper
		}
		seen := make(map[string]bool, len(paperIDs))
		for _, id := range paperIDs {
			paper, found := byID[id]
			if !found {
				return result, NotFound("对比文献不存在或已移除")
			}
			if !seen[id] {
				selected = append(selected, paper)
				seen[id] = true
			}
		}
	}
	if len(selected) == 0 {
		return result, nil
	}

	var readyIDs, readyTitles []string
	for _, paper := range selected {
		result.Papers = append(result.Papers, PaperCompareColumn{
			PaperID: paper.ID, PaperCode: paper.Code, Title: paper.Title, Venue: paper.Venue, Year: paper.Year,
			ParseStatus: paper.ParseStatus, HasFile: strVal(paper.FilePath) != "",
		})
		if paper.ParseStatus == "ready" {
			readyIDs = append(readyIDs, paper.ID)
			readyTitles = append(readyTitles, paper.Title)
		}
	}
	pagesByPaper := make(map[string][]model.PaperPage)
	if len(readyIDs) > 0 {
		var pages []model.PaperPage
		if err := db.Scopes(model.ScopeByProject(projectID)).Where("paper_id IN ?", readyIDs).
			Select("paper_id, page_no, content").Order("page_no").Find(&pages).Error; err != nil {
			return result, err
		}
		for _, page := range pages {
			page.Content = strings.Join(strings.Fields(page.Content), "")
			pagesByPaper[page.PaperID] = append(pagesByPaper[page.PaperID], page)
		}
	}
	for _, dimension := range []struct {
		label   string
		insight string
		value   func(model.Paper) string
	}{
		{"研究重点", "对齐研究对象、目标与评价指标。", func(p model.Paper) string { return p.Focus }},
		{"数据集与条件", "核对数据版本、划分及评测口径。", func(p model.Paper) string { return p.DatasetInfo }},
		{"算力配置", "比较硬件与训练或推理开销。", func(p model.Paper) string { return p.ComputeInfo }},
		{"方法局限", "结合原文缺口确定后续对照实验。", func(p model.Paper) string { return p.Limitation }},
	} {
		row := PaperCompareRow{Dimension: dimension.label, Insight: dimension.insight, Cells: make([]PaperCompareCell, 0, len(selected))}
		for _, paper := range selected {
			cell := PaperCompareCell{PaperID: paper.ID, Text: strings.TrimSpace(dimension.value(paper))}
			if paper.ParseStatus == "pending" && strVal(paper.FilePath) == "" {
				cell.Text = "原件待上传"
			} else if cell.Text == "" {
				cell.Text = "文献台账暂无记录"
			} else {
				value := strings.Join(strings.Fields(cell.Text), "")
				for _, page := range pagesByPaper[paper.ID] {
					if strings.Contains(page.Content, value) {
						cell.PageNo, cell.Verified = page.PageNo, true
						break
					}
				}
			}
			row.Cells = append(row.Cells, cell)
		}
		result.Rows = append(result.Rows, row)
	}
	if len(readyTitles) >= 2 {
		result.SuggestedTopic = "在统一数据与算力条件下验证「" + truncateRunes(readyTitles[0], 40) +
			"」与「" + truncateRunes(readyTitles[1], 40) + "」的适用差异"
	}
	return result, nil
}
