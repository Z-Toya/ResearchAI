package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
		IndexVersion: p.PageVersion(),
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

		lease := PaperJobStamp(time.Now().Add(time.Minute))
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
			ParseStatus:  "processing",
			IndexVersion: 0,
			ParseVersion: 1,
			LeaseUntil:   &lease,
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

	if input.Sync {
		if err := m.parseAndPersist(ctx, paper, traceID); err != nil {
			return UploadPaperResult{}, err
		}
		_ = m.DB.WithContext(ctx).Where("project_id = ? AND id = ?", projectID, paper.ID).Take(&paper).Error
	} else {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_ = m.parseAndPersist(bgCtx, paper, traceID)
		}()
	}

	return UploadPaperResult{
		PaperID:     paper.ID,
		ParseStatus: paper.ParseStatus,
		Paper:       toPaperDetailDTO(paper),
	}, nil
}

func (m *PaperManager) parseAndPersist(parent context.Context, paper model.Paper, traceID string) error {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	var parsed Parsed
	var parseErr error

	// Only a confirmed RAG index can become the published version. Local text
	// extraction cannot prove that search can serve that version.
	if m.Papers == nil {
		parseErr = ErrRAGUnavailable
	} else {
		var ragErr error
		parsed, ragErr = m.Papers.Parse(ctx, traceID, paper.ProjectID, paper.ID, paper.Code, paper.ParseVersion)
		if ragErr != nil {
			parseErr = ragErr
		} else if parsed.Version != paper.ParseVersion || parsed.Count != len(parsed.Pages) ||
			parsed.Count < 1 || parsed.Count > 300 || parsed.Chunks < 1 {
			parseErr = errors.New("解析结果的索引、版本或页数与当前任务不一致")
		} else {
			hasText := false
			for i, page := range parsed.Pages {
				hasText = hasText || strings.TrimSpace(page.Text) != ""
				if page.No != i+1 {
					parseErr = errors.New("解析结果页码不连续")
				}
			}
			if parseErr == nil && !hasText {
				parseErr = errors.New("PDF 没有可提取文本，可能是扫描件")
			}
		}
	}

	if parseErr != nil {
		now := time.Now()
		values := map[string]any{"parse_status": "failed", "last_error": parseErr.Error(), "lease_until": nil}
		if paper.LocalIndexVersion > 0 {
			values = map[string]any{"parse_status": "ready", "lease_until": PaperJobStamp(now.Add(LocalPaperRetryDelay))}
		}
		result := PaperJobOwned(m.DB.WithContext(parent), paper, now).Updates(values)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return Conflict("解析任务已过期或被替换，请刷新文献状态")
		}
		return nil
	}
	publish := PublishParsedPaper
	if parsed.LocalOnly {
		publish = PublishLocalPaper
	}
	if err := publish(ctx, m.DB, paper, parsed.Pages, time.Now()); errors.Is(err, ErrPaperLeaseLost) {
		return Conflict("解析任务已过期或被替换，请刷新文献状态")
	} else {
		return err
	}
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
		if paper.ParseStatus == "pending" || paper.ParseStatus == "processing" {
			return Conflict("文献正在解析，请稍后重试")
		}
		oldStatus, oldVersion := paper.ParseStatus, paper.ParseVersion
		lease := PaperJobStamp(time.Now().Add(time.Minute))
		paper.ParseVersion = max(paper.IndexVersion, paper.ParseVersion) + 1
		paper.ParseStatus = "processing"
		paper.LastError = ""
		paper.LeaseUntil = &lease
		result := tx.Model(&model.Paper{}).
			Where("project_id = ? AND id = ? AND parse_status = ? AND parse_version = ?", projectID, paperID, oldStatus, oldVersion).
			Updates(map[string]any{
				"parse_version": paper.ParseVersion,
				"lease_until":   lease,
				"parse_status":  "processing",
				"last_error":    "",
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return Conflict("文献正在解析，请稍后重试")
		}
		return nil
	})
	if err != nil {
		return PaperDetailDTO{}, err
	}

	pdfPath := filepath.Join(m.uploadRoot(), projectID, paperID+".pdf")
	_, readErr := os.Stat(pdfPath)
	if readErr != nil {
		// If seeded sample has no PDF binary on disk, keep existing pages valid.
		var pageCount int64
		_ = m.DB.WithContext(ctx).Model(&model.PaperPage{}).Where("project_id = ? AND paper_id = ?", projectID, paperID).Count(&pageCount).Error
		if paper.IsSample && pageCount > 0 {
			if err := PaperJobOwned(m.DB.WithContext(ctx), paper, time.Now()).Updates(map[string]any{
				"parse_status": "ready", "lease_until": nil,
			}).Error; err != nil {
				return PaperDetailDTO{}, err
			}
			paper.ParseStatus = "ready"
			return toPaperDetailDTO(paper), nil
		}
		_ = PaperJobOwned(m.DB.WithContext(ctx), paper, time.Now()).
			Updates(map[string]any{"parse_status": "failed", "lease_until": nil, "last_error": "原始 PDF 文件不存在"}).Error
		return PaperDetailDTO{}, NotFound("原始 PDF 文件不存在")
	}

	if syncMode {
		if err := m.parseAndPersist(ctx, paper, traceID); err != nil {
			return PaperDetailDTO{}, err
		}
		_ = m.DB.WithContext(ctx).Where("project_id = ? AND id = ?", projectID, paper.ID).Take(&paper).Error
	} else {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_ = m.parseAndPersist(bgCtx, paper, traceID)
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
