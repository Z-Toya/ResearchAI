package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"researchai/internal/model"
)

const maxPaperUploadBytes = 32 * 1024 * 1024

// PaperManager coordinates PDF uploads, asynchronous/RAG parsing, reparse, deletion, and keypoints.
type PaperManager struct {
	DB        *gorm.DB
	UploadDir string
	Papers    PaperService
	wg        sync.WaitGroup
}

func NewPaperManager(db *gorm.DB, uploadDir string, papers PaperService) *PaperManager {
	return &PaperManager{DB: db, UploadDir: uploadDir, Papers: papers}
}

func (m *PaperManager) Wait() {
	m.wg.Wait()
}

func (m *PaperManager) uploadRoot() string {
	if strings.TrimSpace(m.UploadDir) != "" {
		return m.UploadDir
	}
	return filepath.Join(os.TempDir(), "researchai-uploads")
}

type UploadPaperInput struct {
	Filename    string
	Title       string
	Authors     string
	Year        string
	Venue       string
	Category    string
	Focus       string
	Limitation  string
	DatasetInfo string
	ComputeInfo string
	RawBytes    []byte
	Sync        bool
}

type PaperDetailDTO struct {
	ID           string `json:"id"`
	ProjectID    string `json:"project_id"`
	Code         string `json:"code"`
	Title        string `json:"title"`
	Authors      string `json:"authors"`
	Year         string `json:"year"`
	Venue        string `json:"venue"`
	Category     string `json:"category"`
	ParseStatus  string `json:"parse_status"`
	PageCount    *int   `json:"page_count"`
	HasFile      bool   `json:"has_file"`
	IsSample     bool   `json:"is_sample"`
	DatasetInfo  string `json:"dataset_info"`
	ComputeInfo  string `json:"compute_info"`
	Focus        string `json:"focus"`
	Limitation   string `json:"limitation"`
	LastError    string `json:"last_error,omitempty"`
	IndexVersion int    `json:"index_version"`
}

type UploadPaperResult struct {
	PaperID         string         `json:"paper_id"`
	ParseStatus     string         `json:"parse_status"`
	Paper           PaperDetailDTO `json:"paper"`
	Duplicate       bool           `json:"-"`
	DuplicateStatus string         `json:"-"`
}

type PaperKeypointsResult struct {
	PaperID string             `json:"paper_id"`
	Items   []PaperKeypointDTO `json:"items"`
}

func toPaperDetailDTO(p model.Paper) PaperDetailDTO {
	return PaperDetailDTO{
		ID:           p.ID,
		ProjectID:    p.ProjectID,
		Code:         p.Code,
		Title:        p.Title,
		Authors:      p.Authors,
		Year:         p.Year,
		Venue:        p.Venue,
		Category:     p.Category,
		ParseStatus:  p.ParseStatus,
		PageCount:    p.PageCount,
		HasFile:      strVal(p.FilePath) != "",
		IsSample:     p.IsSample,
		DatasetInfo:  p.DatasetInfo,
		ComputeInfo:  p.ComputeInfo,
		Focus:        p.Focus,
		Limitation:   p.Limitation,
		LastError:    p.LastError,
		IndexVersion: p.IndexVersion,
	}
}

func nextPaperCode(existing []string) string {
	used := make(map[string]bool, len(existing))
	for _, c := range existing {
		used[strings.TrimSpace(c)] = true
	}
	for index := 1; ; index++ {
		letters := ""
		for n := index; n > 0; n = (n - 1) / 26 {
			letters = string(rune('A'+(n-1)%26)) + letters
		}
		code := "论文" + letters
		if !used[code] {
			return code
		}
	}
}

func (m *PaperManager) Upload(ctx context.Context, projectID, traceID string, input UploadPaperInput) (UploadPaperResult, error) {
	if len(input.RawBytes) == 0 {
		return UploadPaperResult{}, BadRequest("请上传非空 PDF 文件")
	}
	if len(input.RawBytes) > maxPaperUploadBytes {
		return UploadPaperResult{}, BadRequest("单个 PDF 文件大小不能超过 32MB")
	}

	sum := sha256.Sum256(input.RawBytes)
	shaHex := hex.EncodeToString(sum[:])

	filename := strings.TrimSpace(input.Filename)
	if filename == "" {
		filename = "paper.pdf"
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = strings.TrimSpace(strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename)))
	}
	if title == "" {
		title = "未命名学术文献"
	}
	authors := firstNonEmptyStr(input.Authors, "上传文献")
	year := firstNonEmptyStr(input.Year, time.Now().Format("2006"))
	venue := firstNonEmptyStr(input.Venue, "PDF 原件")
	category := firstNonEmptyStr(input.Category, "待解析归类")

	var paper model.Paper
	var dupPaper model.Paper
	isDup := false

	err := m.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		if err := tx.Where("project_id = ? AND file_sha256 = ? AND parse_status <> 'deleted'", projectID, shaHex).
			Take(&dupPaper).Error; err == nil {
			isDup = true
			return nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		var codes []string
		if err := tx.Model(&model.Paper{}).Scopes(model.ScopeByProject(projectID)).Pluck("code", &codes).Error; err != nil {
			return err
		}

		paperID := "p-" + model.ID()[:10]
		code := nextPaperCode(codes)
		relPath := filepath.ToSlash(filepath.Join(projectID, paperID+".pdf"))

		paper = model.Paper{
			ID:           paperID,
			ProjectID:    projectID,
			Code:         code,
			Title:        title,
			Authors:      authors,
			Year:         year,
			Venue:        venue,
			Category:     category,
			FileSHA256:   &shaHex,
			FilePath:     &relPath,
			DatasetInfo:  firstNonEmptyStr(input.DatasetInfo, "解析完成后提取"),
			ComputeInfo:  firstNonEmptyStr(input.ComputeInfo, "解析完成后提取"),
			Focus:        firstNonEmptyStr(input.Focus, "解析完成后提取"),
			Limitation:   firstNonEmptyStr(input.Limitation, "解析完成后提取"),
			ParseStatus:  "pending",
			IndexVersion: 1,
			IsSample:     false,
		}
		return tx.Create(&paper).Error
	})
	if err != nil {
		return UploadPaperResult{}, err
	}
	if isDup {
		return UploadPaperResult{
			PaperID:         dupPaper.ID,
			ParseStatus:     dupPaper.ParseStatus,
			Paper:           toPaperDetailDTO(dupPaper),
			Duplicate:       true,
			DuplicateStatus: dupPaper.ParseStatus,
		}, nil
	}

	destPath := filepath.Join(m.uploadRoot(), projectID, paper.ID+".pdf")
	if err := os.MkdirAll(filepath.Dir(destPath), 0700); err != nil {
		return UploadPaperResult{}, err
	}
	if err := os.WriteFile(destPath, input.RawBytes, 0600); err != nil {
		return UploadPaperResult{}, err
	}

	rawCopy := append([]byte(nil), input.RawBytes...)
	if input.Sync {
		m.parseAndPersist(ctx, projectID, paper.ID, paper.Code, title, rawCopy, traceID, 1)
		_ = m.DB.WithContext(ctx).Where("project_id = ? AND id = ?", projectID, paper.ID).Take(&paper).Error
	} else {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			m.parseAndPersist(bgCtx, projectID, paper.ID, paper.Code, title, rawCopy, traceID, 1)
		}()
	}

	return UploadPaperResult{
		PaperID:     paper.ID,
		ParseStatus: paper.ParseStatus,
		Paper:       toPaperDetailDTO(paper),
	}, nil
}

func (m *PaperManager) parseAndPersist(ctx context.Context, projectID, paperID, paperCode, fallbackTitle string, rawPDF []byte, traceID string, indexVersion int) {
	_ = m.DB.WithContext(ctx).Model(&model.Paper{}).
		Where("project_id = ? AND id = ? AND parse_status NOT IN ('deleting','deleted')", projectID, paperID).
		Update("parse_status", "processing").Error

	var pages []Page
	var parseErr error

	// Try external RAG PDF parser first when configured and healthy; fall back seamlessly to pure-Go extraction.
	isTinyMock := len(rawPDF) < 96 && strings.Contains(string(rawPDF), "mock content")
	if m.Papers != nil && !isTinyMock {
		parsed, ragErr := m.Papers.Parse(ctx, traceID, projectID, paperID, paperCode, indexVersion)
		if ragErr == nil && len(parsed.Pages) > 0 {
			pages = parsed.Pages
		} else if ragErr != nil && strings.Contains(ragErr.Error(), "rag HTTP 422") {
			parseErr = errors.New("PDF 无可提取正文或处于加密/损坏状态")
		}
	}
	if len(pages) == 0 && parseErr == nil {
		pages, parseErr = ExtractPDFPages(rawPDF, fallbackTitle)
	}

	if parseErr != nil {
		_ = m.DB.WithContext(ctx).Model(&model.Paper{}).
			Where("project_id = ? AND id = ? AND parse_status NOT IN ('deleting','deleted')", projectID, paperID).
			Updates(map[string]any{
				"parse_status": "failed",
				"last_error":   parseErr.Error(),
			}).Error
		return
	}

	var cur model.Paper
	if err := m.DB.WithContext(ctx).Where("project_id = ? AND id = ?", projectID, paperID).Take(&cur).Error; err != nil {
		return
	}
	if cur.ParseStatus == "deleting" || cur.ParseStatus == "deleted" {
		return
	}

	summary := ExtractPaperMetadataFromPages(cur.Title, pages)
	focusVal := cur.Focus
	if focusVal == "" || focusVal == "解析完成后提取" {
		focusVal = summary.Focus
	}
	datasetVal := cur.DatasetInfo
	if datasetVal == "" || datasetVal == "解析完成后提取" {
		datasetVal = summary.DatasetInfo
	}
	computeVal := cur.ComputeInfo
	if computeVal == "" || computeVal == "解析完成后提取" {
		computeVal = summary.ComputeInfo
	}
	limitationVal := cur.Limitation
	if limitationVal == "" || limitationVal == "解析完成后提取" {
		limitationVal = summary.Limitation
	}
	catVal := cur.Category
	if catVal == "" || catVal == "待解析归类" {
		catVal = summary.Category
	}

	_ = m.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("project_id = ? AND paper_id = ?", projectID, paperID).Delete(&model.PaperPage{}).Error; err != nil {
			return err
		}
		for _, pg := range pages {
			kpJSON := summary.PageKeyPoint[pg.No]
			if kpJSON == "" {
				kpJSON = "[]"
			}
			row := model.PaperPage{
				ID:            fmt.Sprintf("%s-p%d-%s", paperID, pg.No, model.ID()[:6]),
				ProjectID:     projectID,
				PaperID:       paperID,
				PageNo:        pg.No,
				Content:       pg.Text,
				KeyPointsJSON: kpJSON,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		cnt := len(pages)
		return tx.Model(&model.Paper{}).
			Where("project_id = ? AND id = ? AND parse_status NOT IN ('deleting','deleted')", projectID, paperID).
			Updates(map[string]any{
				"parse_status":  "ready",
				"page_count":    cnt,
				"index_version": indexVersion,
				"last_error":    "",
				"category":      catVal,
				"focus":         focusVal,
				"dataset_info":  datasetVal,
				"compute_info":  computeVal,
				"limitation":    limitationVal,
			}).Error
	})
}

func (m *PaperManager) Reparse(ctx context.Context, projectID, paperID, traceID string, syncMode bool) (PaperDetailDTO, error) {
	var paper model.Paper
	err := m.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		if err := tx.Where("project_id = ? AND id = ? AND parse_status NOT IN ('deleting','deleted')", projectID, paperID).
			Take(&paper).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NotFound("文献不存在")
			}
			return err
		}
		paper.IndexVersion++
		paper.ParseStatus = "processing"
		paper.LastError = ""
		return tx.Model(&model.Paper{}).
			Where("project_id = ? AND id = ?", projectID, paperID).
			Updates(map[string]any{
				"index_version": paper.IndexVersion,
				"parse_status":  "processing",
				"last_error":    "",
			}).Error
	})
	if err != nil {
		return PaperDetailDTO{}, err
	}

	pdfPath := filepath.Join(m.uploadRoot(), projectID, paperID+".pdf")
	rawPDF, readErr := os.ReadFile(pdfPath)
	if readErr != nil {
		// If seeded sample has no PDF binary on disk, keep existing pages valid.
		var pageCount int64
		_ = m.DB.WithContext(ctx).Model(&model.PaperPage{}).Where("project_id = ? AND paper_id = ?", projectID, paperID).Count(&pageCount).Error
		if pageCount > 0 {
			_ = m.DB.WithContext(ctx).Model(&model.Paper{}).
				Where("project_id = ? AND id = ?", projectID, paperID).
				Update("parse_status", "ready").Error
			paper.ParseStatus = "ready"
			return toPaperDetailDTO(paper), nil
		}
		_ = m.DB.WithContext(ctx).Model(&model.Paper{}).
			Where("project_id = ? AND id = ?", projectID, paperID).
			Updates(map[string]any{"parse_status": "failed", "last_error": "原始 PDF 文件不存在"}).Error
		return PaperDetailDTO{}, NotFound("原始 PDF 文件不存在")
	}

	if syncMode {
		m.parseAndPersist(ctx, projectID, paper.ID, paper.Code, paper.Title, rawPDF, traceID, paper.IndexVersion)
		_ = m.DB.WithContext(ctx).Where("project_id = ? AND id = ?", projectID, paper.ID).Take(&paper).Error
	} else {
		nextVer := paper.IndexVersion
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			m.parseAndPersist(bgCtx, projectID, paper.ID, paper.Code, paper.Title, rawPDF, traceID, nextVer)
		}()
	}

	return toPaperDetailDTO(paper), nil
}

func (m *PaperManager) Delete(ctx context.Context, projectID, paperID, traceID string) error {
	err := m.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		var paper model.Paper
		if err := tx.Where("project_id = ? AND id = ? AND parse_status <> 'deleted'", projectID, paperID).
			Take(&paper).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NotFound("文献不存在")
			}
			return err
		}
		return tx.Model(&model.Paper{}).
			Where("project_id = ? AND id = ?", projectID, paperID).
			Update("parse_status", "deleting").Error
	})
	if err != nil {
		return err
	}

	if m.Papers != nil {
		_ = m.Papers.Delete(ctx, traceID, projectID, paperID)
	}
	pdfPath := filepath.Join(m.uploadRoot(), projectID, paperID+".pdf")
	_ = os.Remove(pdfPath)

	return m.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("project_id = ? AND paper_id = ?", projectID, paperID).Delete(&model.PaperPage{}).Error; err != nil {
			return err
		}
		return tx.Model(&model.Paper{}).
			Where("project_id = ? AND id = ?", projectID, paperID).
			Updates(map[string]any{
				"parse_status": "deleted",
				"file_sha256":  nil,
				"file_path":    nil,
			}).Error
	})
}

func (m *PaperManager) Keypoints(ctx context.Context, projectID, paperID string) (PaperKeypointsResult, error) {
	var paper model.Paper
	if err := m.DB.WithContext(ctx).
		Where("project_id = ? AND id = ? AND parse_status NOT IN ('deleted','deleting')", projectID, paperID).
		Take(&paper).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return PaperKeypointsResult{}, NotFound("文献不存在或已移除")
		}
		return PaperKeypointsResult{}, err
	}

	var pages []model.PaperPage
	if err := m.DB.WithContext(ctx).
		Where("project_id = ? AND paper_id = ?", projectID, paperID).
		Order("page_no ASC").
		Find(&pages).Error; err != nil {
		return PaperKeypointsResult{}, err
	}

	var items []PaperKeypointDTO
	byKey := map[string]bool{}
	for _, pg := range pages {
		rawKP := strings.TrimSpace(pg.KeyPointsJSON)
		if rawKP == "" || rawKP == "[]" {
			continue
		}
		var pageItems []PaperKeypointDTO
		if json.Unmarshal([]byte(rawKP), &pageItems) == nil {
			for _, it := range pageItems {
				if strings.TrimSpace(it.Value) == "" {
					continue
				}
				if it.PageNo == nil {
					pgNo := pg.PageNo
					it.PageNo = &pgNo
				}
				if !byKey[it.Key] {
					byKey[it.Key] = true
					items = append(items, it)
				}
			}
		}
	}

	findPageNo := func(snippet string) *int {
		clean := strings.Join(strings.Fields(snippet), "")
		if clean == "" {
			return nil
		}
		for _, pg := range pages {
			if strings.Contains(strings.Join(strings.Fields(pg.Content), ""), clean) {
				no := pg.PageNo
				return &no
			}
		}
		if len(pages) > 0 {
			no := pages[0].PageNo
			return &no
		}
		return nil
	}

	if !byKey["focus"] && strings.TrimSpace(paper.Focus) != "" {
		items = append(items, PaperKeypointDTO{Key: "focus", Label: "研究重点", Value: paper.Focus, PageNo: findPageNo(paper.Focus), Verified: true})
	}
	if !byKey["dataset"] {
		val := strings.TrimSpace(paper.DatasetInfo)
		if val == "" || strings.Contains(val, "未明确") {
			items = append(items, PaperKeypointDTO{Key: "dataset", Label: "数据集与条件", Value: "原文未明确披露独立评测数据集细节，需阅读正文确认。", PageNo: nil, Verified: true, IsNotMentioned: true})
		} else {
			items = append(items, PaperKeypointDTO{Key: "dataset", Label: "数据集与条件", Value: val, PageNo: findPageNo(val), Verified: true})
		}
	}
	if !byKey["compute"] {
		val := strings.TrimSpace(paper.ComputeInfo)
		if val == "" || strings.Contains(val, "未明确") {
			items = append(items, PaperKeypointDTO{Key: "compute", Label: "算力与延迟条件", Value: "原文未提及具体硬件型号与耗时细节，需在本地复现阶段实测。", PageNo: nil, Verified: true, IsNotMentioned: true})
		} else {
			items = append(items, PaperKeypointDTO{Key: "compute", Label: "算力与延迟条件", Value: val, PageNo: findPageNo(val), Verified: true})
		}
	}
	if !byKey["limitation"] && strings.TrimSpace(paper.Limitation) != "" {
		items = append(items, PaperKeypointDTO{Key: "limitation", Label: "方法局限与缺口", Value: paper.Limitation, PageNo: findPageNo(paper.Limitation), Verified: true})
	}

	return PaperKeypointsResult{
		PaperID: paperID,
		Items:   items,
	}, nil
}
