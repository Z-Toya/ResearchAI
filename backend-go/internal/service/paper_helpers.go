package service

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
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

type ImportPlanningPaperInput struct {
	Title       string `json:"title"`
	Authors     string `json:"authors"`
	Year        string `json:"year"`
	Venue       string `json:"venue"`
	Category    string `json:"category"`
	DOI         string `json:"doi"`
	ExternalURL string `json:"external_url"`
	URL         string `json:"url"`
	Summary     string `json:"summary"`
	Limitation  string `json:"limitation"`
}

type ImportPlanningPaperResult struct {
	Paper          PaperItem `json:"paper"`
	AlreadyExisted bool      `json:"already_existed"`
	DownloadedPDF  bool      `json:"downloaded_pdf"`
	SourceURL      string    `json:"source_url,omitempty"`
}

// ResolveLandingSourceURL guarantees a safe, clickable external link so students can visit and download non-OA papers.
func ResolveLandingSourceURL(title, externalURL, doi string) string {
	ext := strings.TrimSpace(externalURL)
	if strings.HasPrefix(ext, "https://") || strings.HasPrefix(ext, "http://") {
		return ext
	}
	d := strings.TrimSpace(doi)
	d = strings.TrimPrefix(strings.TrimPrefix(d, "https://doi.org/"), "http://doi.org/")
	if d != "" && !strings.ContainsAny(d, " \t\r\n") {
		return "https://doi.org/" + d
	}
	if strings.TrimSpace(title) != "" {
		return "https://scholar.google.com/scholar?q=" + url.QueryEscape(strings.TrimSpace(title))
	}
	return ""
}

func ImportPlanningPaper(ctx context.Context, db *gorm.DB, lib *PaperLibrary, projectID string, in ImportPlanningPaperInput) (ImportPlanningPaperResult, error) {
	if strings.TrimSpace(in.ExternalURL) == "" && strings.TrimSpace(in.URL) != "" {
		in.ExternalURL = strings.TrimSpace(in.URL)
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return ImportPlanningPaperResult{}, BadRequest("请提供要加入文献库的论文标题")
	}
	sourceURL := ResolveLandingSourceURL(title, in.ExternalURL, in.DOI)
	pdfURLs := ResolveDirectPDFURLs(in.ExternalURL, in.DOI)

	var existing model.Paper
	err := db.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("LOWER(TRIM(title)) = LOWER(?) AND parse_status NOT IN ('deleted','deleting')", title).
		Take(&existing).Error
	if err == nil {
		downloaded := existing.FilePath != nil && *existing.FilePath != ""
		if !downloaded && lib != nil && lib.UploadDir != "" && len(pdfURLs) > 0 {
			if pdfBytes, derr := tryDownloadOpenAccessPDF(ctx, pdfURLs); derr == nil {
				if attached, aerr := lib.AttachPDF(ctx, projectID, existing.ID, PaperUpload{
					Filename:    "paper.pdf",
					ContentType: "application/pdf",
					Body:        bytes.NewReader(pdfBytes),
				}); aerr == nil {
					if sourceURL != "" && existing.SourceURL == "" {
						_ = db.WithContext(ctx).Model(&model.Paper{}).Where("id = ?", existing.ID).Update("source_url", sourceURL).Error
						attached.SourceURL = sourceURL
					}
					return ImportPlanningPaperResult{
						Paper:          attached,
						AlreadyExisted: true,
						DownloadedPDF:  true,
						SourceURL:      firstNonEmptyStr(attached.SourceURL, sourceURL),
					}, nil
				}
			}
		}
		if sourceURL != "" && existing.SourceURL == "" {
			_ = db.WithContext(ctx).Model(&model.Paper{}).Where("id = ?", existing.ID).Update("source_url", sourceURL).Error
		}
		if lib != nil {
			if item, gerr := lib.Get(ctx, projectID, existing.ID); gerr == nil {
				return ImportPlanningPaperResult{
					Paper:          item,
					AlreadyExisted: true,
					DownloadedPDF:  item.HasFile,
					SourceURL:      firstNonEmptyStr(item.SourceURL, sourceURL),
				}, nil
			}
		}
		return ImportPlanningPaperResult{
			Paper: PaperItem{
				ID: existing.ID, Code: existing.Code, Title: existing.Title,
				Authors: existing.Authors, Year: existing.Year, Venue: existing.Venue,
				Category: existing.Category, ParseStatus: existing.ParseStatus,
				HasFile:   downloaded,
				SourceURL: firstNonEmptyStr(existing.SourceURL, sourceURL),
			},
			AlreadyExisted: true,
			DownloadedPDF:  downloaded,
			SourceURL:      firstNonEmptyStr(existing.SourceURL, sourceURL),
		}, nil
	}

	var pdfBytes []byte
	if lib != nil && lib.UploadDir != "" && len(pdfURLs) > 0 {
		if raw, derr := tryDownloadOpenAccessPDF(ctx, pdfURLs); derr == nil {
			pdfBytes = raw
		}
	}

	category := firstNonEmptyStr(strings.TrimSpace(in.Category), "科研规划检索")
	venue := firstNonEmptyStr(strings.TrimSpace(in.Venue), category)

	var paperID string
	txErr := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var codes []string
		if err := tx.Model(&model.Paper{}).Scopes(model.ScopeByProject(projectID)).Pluck("code", &codes).Error; err != nil {
			return err
		}
		used := make(map[string]bool, len(codes))
		for _, c := range codes {
			used[c] = true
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
		paperID = "p-plan-" + model.ID()[:12]
		one := 1
		summary := strings.TrimSpace(in.Summary)
		limitation := strings.TrimSpace(in.Limitation)
		if summary == "" {
			summary = "由外部学术检索加入文献库"
		}
		rec := model.Paper{
			ID:           paperID,
			ProjectID:    projectID,
			Code:         code,
			Title:        title,
			Authors:      strings.TrimSpace(in.Authors),
			Year:         strings.TrimSpace(in.Year),
			Venue:        venue,
			Category:     category,
			ParseStatus:  "ready",
			PageCount:    &one,
			IndexVersion: 1,
			ParseVersion: 1,
			Focus:        summary,
			Limitation:   limitation,
			SourceURL:    sourceURL,
		}
		if err := tx.Create(&rec).Error; err != nil {
			return err
		}
		pageBody := fmt.Sprintf("《%s》\n作者：%s\n发表出处：%s (%s)\n核心方法与相关摘要：%s",
			title,
			firstNonEmptyStr(rec.Authors, "未标注"),
			rec.Venue,
			firstNonEmptyStr(rec.Year, "近期"),
			summary,
		)
		if limitation != "" {
			pageBody += "\n主要局限与空白：" + limitation
		}
		if strings.TrimSpace(in.DOI) != "" {
			pageBody += "\nDOI: " + strings.TrimSpace(in.DOI)
		}
		if sourceURL != "" {
			pageBody += "\n原文获取网址: " + sourceURL
		}
		return tx.Create(&model.PaperPage{
			ID:            "pg-" + model.ID()[:10],
			ProjectID:     projectID,
			PaperID:       paperID,
			PageNo:        1,
			Content:       pageBody,
			KeyPointsJSON: "[]",
		}).Error
	})
	if txErr != nil {
		return ImportPlanningPaperResult{}, txErr
	}

	downloaded := false
	if len(pdfBytes) > 0 && lib != nil && lib.UploadDir != "" {
		if attached, aerr := lib.AttachPDF(ctx, projectID, paperID, PaperUpload{
			Filename:    "downloaded.pdf",
			ContentType: "application/pdf",
			Body:        bytes.NewReader(pdfBytes),
		}); aerr == nil {
			return ImportPlanningPaperResult{
				Paper:          attached,
				AlreadyExisted: false,
				DownloadedPDF:  true,
				SourceURL:      sourceURL,
			}, nil
		}
	}

	if lib != nil {
		item, gerr := lib.Get(ctx, projectID, paperID)
		if gerr == nil {
			return ImportPlanningPaperResult{
				Paper:          item,
				AlreadyExisted: false,
				DownloadedPDF:  downloaded,
				SourceURL:      sourceURL,
			}, nil
		}
	}
	return ImportPlanningPaperResult{
		Paper:          PaperItem{ID: paperID, Title: title, ParseStatus: "ready", SourceURL: sourceURL},
		AlreadyExisted: false,
		DownloadedPDF:  downloaded,
		SourceURL:      sourceURL,
	}, nil
}
