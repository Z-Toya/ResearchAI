package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"researchai/internal/config"
	"researchai/internal/model"
)

// ChapterCacheStore 抽象内存 LRU 缓存接口，避免 service 反向依赖 router 导致循环导入。
type ChapterCacheStore interface {
	Get(key string) (string, bool)
	Put(key, text string, expires time.Time)
}

// PaperKeypointItem 与 frontend/src/types/domain.ts 完全对齐。
type PaperKeypointItem struct {
	Key            string `json:"key"`
	Label          string `json:"label"`
	Value          string `json:"value"`
	PageNo         *int   `json:"page_no"`
	Verified       bool   `json:"verified"`
	IsNotMentioned bool   `json:"is_not_mentioned,omitempty"`
}

type PaperKeypointsResponse struct {
	PaperID string              `json:"paper_id"`
	Items   []PaperKeypointItem `json:"items"`
}

type PaperCompareColumn struct {
	PaperID   string `json:"paper_id"`
	PaperCode string `json:"paper_code"`
	Title     string `json:"title"`
	Venue     string `json:"venue"`
	Year      string `json:"year"`
}

type PaperCompareCell struct {
	PaperID string `json:"paper_id"`
	Text    string `json:"text"`
	// Excerpt 是模型给出的原文摘录，仅在该格已定位到有效页码时返回，供前端展示与跳转原文高亮。
	Excerpt  string `json:"excerpt,omitempty"`
	PageNo   *int   `json:"page_no,omitempty"`
	Verified bool   `json:"verified"`
}

type PaperCompareDimension struct {
	Dimension string             `json:"dimension"`
	Cells     []PaperCompareCell `json:"cells"`
	Insight   string             `json:"insight"`
}

type PaperCompareResponse struct {
	Papers         []PaperCompareColumn    `json:"papers"`
	Rows           []PaperCompareDimension `json:"rows"`
	SuggestedTopic string                  `json:"suggested_topic"`
}

type rawKeypoint struct {
	Key            string `json:"key"`
	Label          string `json:"label"`
	Value          string `json:"value"`
	PageNo         *int   `json:"page_no"`
	Excerpt        string `json:"excerpt"`
	IsNotMentioned bool   `json:"is_not_mentioned"`
}

type rawCompareCell struct {
	PaperID string `json:"paper_id"`
	Text    string `json:"text"`
	PageNo  *int   `json:"page_no"`
	Excerpt string `json:"excerpt"`
}

type rawCompareDimension struct {
	Dimension string           `json:"dimension"`
	Cells     []rawCompareCell `json:"cells"`
	Insight   string           `json:"insight"`
}

// ReadingSvc 负责防编造论文要点提取（带 chapter_caches）与多篇文献条件对比。
type ReadingSvc struct {
	DB          *gorm.DB
	Cfg         config.Config
	Model       ModelRouter
	Evidence    EvidenceService
	Cache       ChapterCacheStore
	IsTemporary func(error) bool
}

func NewReadingService(db *gorm.DB, cfg config.Config, mr ModelRouter, ev EvidenceService, cache ChapterCacheStore, isTemp func(error) bool) *ReadingSvc {
	if ev == nil {
		ev = NewEvidenceService(db)
	}
	return &ReadingSvc{
		DB:          db,
		Cfg:         cfg,
		Model:       mr,
		Evidence:    ev,
		Cache:       cache,
		IsTemporary: isTemp,
	}
}

// GetPaperKeypoints 提取论文结构化要点（带双层章节缓存与防编造页码核验）。
func (s *ReadingSvc) GetPaperKeypoints(ctx context.Context, projectID, paperID, traceID string) (PaperKeypointsResponse, error) {
	var paper model.Paper
	err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id = ? AND parse_status NOT IN ('deleting','deleted')", paperID).
		Take(&paper).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return PaperKeypointsResponse{}, NotFound("文献不存在或已移除")
	}
	if err != nil {
		return PaperKeypointsResponse{}, err
	}
	if paper.ParseStatus != "ready" {
		return PaperKeypointsResponse{}, Conflict("文献尚未解析就绪，暂不可提取要点")
	}

	var pages []model.PaperPage
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("paper_id = ?", paper.ID).
		Order("page_no ASC").
		Find(&pages).Error; err != nil {
		return PaperKeypointsResponse{}, err
	}

	pageRange := "empty"
	if len(pages) > 0 {
		pageRange = fmt.Sprintf("%d-%d", pages[0].PageNo, pages[len(pages)-1].PageNo)
	}
	cacheKey := sha256Hex(fmt.Sprintf("%s|%s|%d|%s|keypoints|v2", projectID, paper.ID, paper.PageVersion(), pageRange))

	// 1. 内存 LRU 缓存命中
	if s.Cache != nil {
		if raw, ok := s.Cache.Get(cacheKey); ok {
			var cachedItems []PaperKeypointItem
			if json.Unmarshal([]byte(raw), &cachedItems) == nil && len(cachedItems) > 0 {
				return PaperKeypointsResponse{PaperID: paper.ID, Items: cachedItems}, nil
			}
		}
	}

	// 2. DB chapter_caches 命中
	nowStr := model.Now()
	var saved model.ChapterCache
	dbCacheErr := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("cache_key = ? AND paper_id = ? AND index_version = ? AND expires_at > ?", cacheKey, paper.ID, paper.PageVersion(), nowStr).
		Take(&saved).Error
	if dbCacheErr == nil {
		var cachedItems []PaperKeypointItem
		if json.Unmarshal([]byte(saved.SummaryText), &cachedItems) == nil && len(cachedItems) > 0 {
			_ = s.DB.WithContext(ctx).
				Model(&model.ChapterCache{}).
				Scopes(model.ScopeByProject(projectID)).
				Where("cache_key = ?", cacheKey).
				UpdateColumn("hit_count", gorm.Expr("hit_count + 1")).Error
			if s.Cache != nil {
				if exp, parseErr := time.Parse(time.RFC3339Nano, saved.ExpiresAt); parseErr == nil {
					s.Cache.Put(cacheKey, saved.SummaryText, exp)
				}
			}
			return PaperKeypointsResponse{PaperID: paper.ID, Items: cachedItems}, nil
		}
	} else if !errors.Is(dbCacheErr, gorm.ErrRecordNotFound) {
		return PaperKeypointsResponse{}, dbCacheErr
	}

	// 3. 未命中：按 LLM_MODE 执行 live 或 mock 抽取
	var rawItems []rawKeypoint
	if s.Cfg.Router.Mode == "live" {
		prompt := buildKeypointsPrompt(paper, pages)
		outText, err := invokeLongContext(ctx, s.DB, s.Cfg, s.Model, s.IsTemporary, projectID, traceID, "keypoints", prompt)
		if err != nil {
			return PaperKeypointsResponse{}, err
		}
		var parsed struct {
			Items []rawKeypoint `json:"items"`
		}
		payload, ok := extractJSONPayload(outText)
		if !ok || json.Unmarshal(payload, &parsed) != nil || len(parsed.Items) == 0 {
			return PaperKeypointsResponse{}, UpstreamUnavailable("模型返回要点格式无效，请稍后重试")
		}
		rawItems = parsed.Items
	} else {
		start := time.Now()
		rawItems = buildDeterministicKeypoints(paper, pages)
		_ = recordMockCallLog(ctx, s.DB, s.Cfg, projectID, traceID, "keypoints", time.Since(start).Milliseconds())
	}

	// 4. 强制经 EvidenceService 核验防编造
	items := make([]PaperKeypointItem, 0, len(rawItems))
	for _, r := range rawItems {
		item := PaperKeypointItem{
			Key:            strings.TrimSpace(r.Key),
			Label:          strings.TrimSpace(r.Label),
			Value:          strings.TrimSpace(r.Value),
			PageNo:         r.PageNo,
			IsNotMentioned: r.IsNotMentioned,
		}
		if item.Key == "" {
			item.Key = fmt.Sprintf("item-%d", len(items)+1)
		}
		if item.Label == "" {
			item.Label = item.Key
		}
		if item.IsNotMentioned || isExplicitNotMentionedText(item.Value) {
			item.IsNotMentioned = true
			item.PageNo = nil
			item.Verified = true
			if item.Value == "" {
				item.Value = "原文未提及，需在复现实验中自行验证。"
			}
		} else if item.Value == "" {
			item.Value = "证据不足，待人工核对原文。"
			item.IsNotMentioned = false
			item.PageNo = nil
			item.Verified = false
		} else if item.PageNo == nil || *item.PageNo <= 0 {
			// 模型给出了结论但未给出有效页码：属于“缺少定位证据（证据不足）”，绝不伪装为“原文未提及”
			item.IsNotMentioned = false
			item.PageNo = nil
			item.Verified = false
		} else {
			verified, _, verifyErr := s.Evidence.VerifyPaperExcerpt(ctx, projectID, paper.ID, *item.PageNo, r.Excerpt)
			if verifyErr != nil {
				return PaperKeypointsResponse{}, verifyErr
			}
			item.Verified = verified
		}
		items = append(items, item)
	}

	// 5. 写回 chapter_caches 与内存 LRU
	encoded := mustMarshalJSON(items)
	ttlHours := s.Cfg.Router.CacheHours
	if ttlHours <= 0 {
		ttlHours = 24
	}
	expiresAt := time.Now().UTC().Add(time.Duration(ttlHours) * time.Hour)
	cacheRow := model.ChapterCache{
		ProjectID:    projectID,
		CacheKey:     cacheKey,
		PaperID:      paper.ID,
		IndexVersion: paper.PageVersion(),
		SummaryText:  encoded,
		HitCount:     0,
		ExpiresAt:    expiresAt.Format(time.RFC3339Nano),
	}
	_ = s.DB.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "project_id"}, {Name: "cache_key"}},
			DoUpdates: clause.AssignmentColumns([]string{"index_version", "summary_text", "expires_at"}),
		}).
		Create(&cacheRow).Error
	if s.Cache != nil {
		s.Cache.Put(cacheKey, encoded, expiresAt)
	}

	return PaperKeypointsResponse{
		PaperID: paper.ID,
		Items:   items,
	}, nil
}

// ComparePapers 生成多篇文献的条件对比表，所有页码均经 EvidenceService 核验。
func (s *ReadingSvc) ComparePapers(ctx context.Context, projectID string, paperIDs []string, traceID string) (PaperCompareResponse, error) {
	selected, err := s.resolveComparePapers(ctx, projectID, paperIDs)
	if err != nil {
		return PaperCompareResponse{}, err
	}

	var proj model.Project
	_ = s.DB.WithContext(ctx).Where("id = ?", projectID).Take(&proj).Error

	// 读取全部所选论文的页文本
	selectedIDs := make([]string, 0, len(selected))
	for _, p := range selected {
		selectedIDs = append(selectedIDs, p.ID)
	}
	var allPages []model.PaperPage
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("paper_id IN ?", selectedIDs).
		Order("paper_id ASC, page_no ASC").
		Find(&allPages).Error; err != nil {
		return PaperCompareResponse{}, err
	}
	pagesByPaper := make(map[string][]model.PaperPage, len(selected))
	for _, pg := range allPages {
		pagesByPaper[pg.PaperID] = append(pagesByPaper[pg.PaperID], pg)
	}

	columns := make([]PaperCompareColumn, 0, len(selected))
	for _, p := range selected {
		columns = append(columns, PaperCompareColumn{
			PaperID:   p.ID,
			PaperCode: p.Code,
			Title:     p.Title,
			Venue:     p.Venue,
			Year:      p.Year,
		})
	}

	var rawRows []rawCompareDimension
	var suggestedTopic string

	if s.Cfg.Router.Mode == "live" {
		prompt := buildComparePrompt(proj, selected, pagesByPaper)
		outText, err := invokeLongContext(ctx, s.DB, s.Cfg, s.Model, s.IsTemporary, projectID, traceID, "compare", prompt)
		if err != nil {
			return PaperCompareResponse{}, err
		}
		var parsed struct {
			Rows           []rawCompareDimension `json:"rows"`
			SuggestedTopic string                `json:"suggested_topic"`
		}
		payload, ok := extractJSONPayload(outText)
		if !ok || json.Unmarshal(payload, &parsed) != nil || len(parsed.Rows) == 0 {
			return PaperCompareResponse{}, UpstreamUnavailable("模型返回对比表格式无效，请稍后重试")
		}
		rawRows = parsed.Rows
		suggestedTopic = strings.TrimSpace(parsed.SuggestedTopic)
	} else {
		start := time.Now()
		rawRows, suggestedTopic = buildDeterministicCompare(proj, selected, pagesByPaper)
		_ = recordMockCallLog(ctx, s.DB, s.Cfg, projectID, traceID, "compare", time.Since(start).Milliseconds())
	}

	// 强制核验每个 cell 的页码与摘录，并确保每行 cell 顺序与 papers 列一致
	rows := make([]PaperCompareDimension, 0, len(rawRows))
	for _, rr := range rawRows {
		byPaper := make(map[string]rawCompareCell, len(rr.Cells))
		for _, cell := range rr.Cells {
			byPaper[cell.PaperID] = cell
		}
		verifiedCells := make([]PaperCompareCell, 0, len(selected))
		for _, p := range selected {
			rc, exists := byPaper[p.ID]
			cell := PaperCompareCell{
				PaperID: p.ID,
				Text:    strings.TrimSpace(rc.Text),
				PageNo:  rc.PageNo,
			}
			if !exists || cell.Text == "" {
				cell.Text = "证据不足（待核对原文）"
				cell.PageNo = nil
				cell.Verified = false
			} else if isExplicitNotMentionedText(cell.Text) {
				cell.PageNo = nil
				cell.Verified = true
			} else if cell.PageNo != nil && *cell.PageNo > 0 {
				ok, _, verifyErr := s.Evidence.VerifyPaperExcerpt(ctx, projectID, p.ID, *cell.PageNo, rc.Excerpt)
				if verifyErr != nil {
					return PaperCompareResponse{}, verifyErr
				}
				cell.Verified = ok
				cell.Excerpt = strings.TrimSpace(rc.Excerpt)
			} else {
				cell.PageNo = nil
				cell.Verified = false
			}
			verifiedCells = append(verifiedCells, cell)
		}
		rows = append(rows, PaperCompareDimension{
			Dimension: strings.TrimSpace(rr.Dimension),
			Cells:     verifiedCells,
			Insight:   strings.TrimSpace(rr.Insight),
		})
	}

	if suggestedTopic == "" {
		suggestedTopic = deriveSuggestedTopic(proj, selected)
	}

	return PaperCompareResponse{
		Papers:         columns,
		Rows:           rows,
		SuggestedTopic: suggestedTopic,
	}, nil
}

func (s *ReadingSvc) resolveComparePapers(ctx context.Context, projectID string, paperIDs []string) ([]model.Paper, error) {
	cleaned := make([]string, 0, len(paperIDs))
	seen := map[string]bool{}
	for _, id := range paperIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			cleaned = append(cleaned, trimmed)
		}
	}

	if len(cleaned) == 0 {
		var papers []model.Paper
		if err := s.DB.WithContext(ctx).
			Scopes(model.ScopeByProject(projectID)).
			Where("parse_status = 'ready'").
			Order("code ASC, id ASC").
			Limit(4).
			Find(&papers).Error; err != nil {
			return nil, err
		}
		if len(papers) < 2 {
			return nil, BadRequest("多篇对比至少需要 2 篇已解析就绪的文献")
		}
		return papers, nil
	}

	if len(cleaned) < 2 {
		return nil, BadRequest("多篇对比至少需要选择 2 篇已解析就绪的文献")
	}

	var found []model.Paper
	if err := s.DB.WithContext(ctx).
		Scopes(model.ScopeByProject(projectID)).
		Where("id IN ? AND parse_status NOT IN ('deleting','deleted')", cleaned).
		Find(&found).Error; err != nil {
		return nil, err
	}
	if len(found) != len(cleaned) {
		return nil, ForbiddenScope("勾选文献不属于当前课题或已移除")
	}

	byID := make(map[string]model.Paper, len(found))
	for _, p := range found {
		if p.ParseStatus != "ready" {
			return nil, BadRequest(fmt.Sprintf("文献 %s 尚未解析就绪，无法参与多篇对比", p.Code))
		}
		byID[p.ID] = p
	}
	ordered := make([]model.Paper, 0, len(cleaned))
	for _, id := range cleaned {
		ordered = append(ordered, byID[id])
	}
	return ordered, nil
}

// --- 确定性 Mock 提取器（完全基于本课题真实 SQL 数据与页文本） ---

func buildDeterministicKeypoints(paper model.Paper, pages []model.PaperPage) []rawKeypoint {
	focusPage, focusExcerpt := matchBestPage(pages, []string{paper.Focus, "提出", "框架", "方法", "准确率", "对齐", "切片", "拆解"})
	datasetPage, datasetExcerpt := matchBestPage(pages, []string{paper.DatasetInfo, "语料", "数据集", "评测", "子集", "样本", "CT", "MRI"})
	computePage, computeExcerpt := matchBestPage(pages, []string{paper.ComputeInfo, "4090", "3090", "算力", "显卡", "耗时", "ms", "开销", "GPU"})
	limitPage, limitExcerpt := matchBestPage(pages, []string{paper.Limitation, "局限", "耗时", "下降", "难以", "开销", "未结合", "偏低", "较高"})

	focusVal := strings.TrimSpace(paper.Focus)
	if focusVal == "" && focusExcerpt != "" {
		focusVal = focusExcerpt
	}
	if focusVal == "" {
		focusVal = paper.Title
	}
	datasetVal := strings.TrimSpace(paper.DatasetInfo)
	if datasetVal == "" {
		datasetVal = "原文未提及"
		datasetPage = nil
	}
	computeVal := strings.TrimSpace(paper.ComputeInfo)
	if computeVal == "" {
		computeVal = "原文未提及"
		computePage = nil
	}
	limitVal := strings.TrimSpace(paper.Limitation)
	if limitVal == "" {
		limitVal = "原文未提及"
		limitPage = nil
	}

	// 检查原文是否真实给出了具体温度数值，若未提及或明确写“未报告”则标为 原文未提及
	hyperVal := "原文未提及，需在复现实验中自行验证。"
	var hyperPage *int
	hyperExcerpt := ""
	hyperNotMentioned := true
	for _, pg := range pages {
		if strings.Contains(pg.Content, "温度=") || strings.Contains(pg.Content, "temperature=") {
			pno := pg.PageNo
			hyperPage = &pno
			hyperVal = clipRunes(pg.Content, 60)
			hyperExcerpt = extractShortSnippet(pg.Content, 24)
			hyperNotMentioned = false
			break
		}
	}

	return []rawKeypoint{
		{
			Key:            "focus",
			Label:          "研究重点",
			Value:          focusVal,
			PageNo:         focusPage,
			Excerpt:        focusExcerpt,
			IsNotMentioned: focusPage == nil && focusVal == "原文未提及",
		},
		{
			Key:            "dataset",
			Label:          "数据集与评测条件",
			Value:          datasetVal,
			PageNo:         datasetPage,
			Excerpt:        datasetExcerpt,
			IsNotMentioned: datasetPage == nil && strings.Contains(datasetVal, "原文未提及"),
		},
		{
			Key:            "compute",
			Label:          "算力与运行条件",
			Value:          computeVal,
			PageNo:         computePage,
			Excerpt:        computeExcerpt,
			IsNotMentioned: computePage == nil && strings.Contains(computeVal, "原文未提及"),
		},
		{
			Key:            "limitation",
			Label:          "主要局限",
			Value:          limitVal,
			PageNo:         limitPage,
			Excerpt:        limitExcerpt,
			IsNotMentioned: limitPage == nil && strings.Contains(limitVal, "原文未提及"),
		},
		{
			Key:            "hyperparams",
			Label:          "负采样温度参数",
			Value:          hyperVal,
			PageNo:         hyperPage,
			Excerpt:        hyperExcerpt,
			IsNotMentioned: hyperNotMentioned,
		},
	}
}

func buildDeterministicCompare(proj model.Project, papers []model.Paper, pagesByPaper map[string][]model.PaperPage) ([]rawCompareDimension, string) {
	buildRow := func(dimension, insight string, extractor func(p model.Paper, pages []model.PaperPage) (string, *int, string)) rawCompareDimension {
		cells := make([]rawCompareCell, 0, len(papers))
		for _, p := range papers {
			text, pageNo, excerpt := extractor(p, pagesByPaper[p.ID])
			cells = append(cells, rawCompareCell{
				PaperID: p.ID,
				Text:    text,
				PageNo:  pageNo,
				Excerpt: excerpt,
			})
		}
		return rawCompareDimension{Dimension: dimension, Cells: cells, Insight: insight}
	}

	gpuHint := strings.TrimSpace(proj.GPUSpec)
	if gpuHint == "" {
		gpuHint = "本课题现有算力环境"
	}

	rows := []rawCompareDimension{
		buildRow("研究重点", "对齐各文献的核心优化目标与适用场景，定位可组合或互补的方法切入点。", func(p model.Paper, pages []model.PaperPage) (string, *int, string) {
			pg, ex := matchBestPage(pages, []string{p.Focus, "提出", "框架", "方法", "准确率", "对齐", "切片"})
			val := strings.TrimSpace(p.Focus)
			if val == "" {
				val = p.Title
			}
			return val, pg, ex
		}),
		buildRow("数据集与条件", "不同文献的数据规模与评测划分存在差异，复现比较前须先固定统一评测集版本。", func(p model.Paper, pages []model.PaperPage) (string, *int, string) {
			pg, ex := matchBestPage(pages, []string{p.DatasetInfo, "语料", "数据集", "评测", "子集", "CT", "MRI"})
			val := strings.TrimSpace(p.DatasetInfo)
			if val == "" {
				val = "原文未提及"
				pg = nil
			}
			return val, pg, ex
		}),
		buildRow("算力条件", fmt.Sprintf("结合 %s 的显存与耗时约束，优先筛选可复现且单次推理延迟可控的方案。", gpuHint), func(p model.Paper, pages []model.PaperPage) (string, *int, string) {
			pg, ex := matchBestPage(pages, []string{p.ComputeInfo, "4090", "3090", "算力", "显卡", "耗时", "ms", "开销"})
			val := strings.TrimSpace(p.ComputeInfo)
			if val == "" {
				val = "原文未提及"
				pg = nil
			}
			return val, pg, ex
		}),
		buildRow("主要局限", "各方法在精度与资源消耗间存在明显权衡，可针对高频痛点设计单变量消融实验。", func(p model.Paper, pages []model.PaperPage) (string, *int, string) {
			pg, ex := matchBestPage(pages, []string{p.Limitation, "局限", "耗时", "下降", "难以", "开销", "未结合", "偏低", "较高"})
			val := strings.TrimSpace(p.Limitation)
			if val == "" {
				val = "原文未提及"
				pg = nil
			}
			return val, pg, ex
		}),
	}

	return rows, deriveSuggestedTopic(proj, papers)
}

func deriveSuggestedTopic(proj model.Project, papers []model.Paper) string {
	if q := strings.TrimSpace(proj.ResearchQuestion); q != "" {
		return q
	}
	codes := make([]string, 0, len(papers))
	for _, p := range papers {
		codes = append(codes, p.Code)
	}
	gpu := strings.TrimSpace(proj.GPUSpec)
	if gpu == "" {
		gpu = "受限算力"
	}
	return fmt.Sprintf("在 %s 条件下，结合 %s 的核心方法优势设计可复现的轻量化对照改进方案", gpu, strings.Join(codes, "与"))
}

// matchBestPage 从论文已解析页文本中寻找关键词重合度最高的页，并返回真实页码与该页短摘录。
func matchBestPage(pages []model.PaperPage, keywords []string) (*int, string) {
	if len(pages) == 0 {
		return nil, ""
	}
	bestIdx := 0
	bestScore := -1
	for i, pg := range pages {
		norm := normalizeSpace(pg.Content)
		score := 0
		for _, kw := range keywords {
			kwNorm := normalizeSpace(kw)
			if kwNorm == "" {
				continue
			}
			if strings.Contains(norm, kwNorm) {
				score += 5
				continue
			}
			// 对中文/复合短语按 2~4 字片段做温和匹配
			runes := []rune(kwNorm)
			if len(runes) >= 4 {
				for pos := 0; pos+2 <= len(runes) && pos < 16; pos += 2 {
					sub := string(runes[pos : pos+2])
					if strings.TrimSpace(sub) != "" && strings.Contains(norm, sub) {
						score++
					}
				}
			}
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	pno := pages[bestIdx].PageNo
	excerpt := extractShortSnippet(pages[bestIdx].Content, 24)
	return &pno, excerpt
}

func isExplicitNotMentionedText(s string) bool {
	trimmed := strings.TrimSpace(s)
	return strings.HasPrefix(trimmed, "原文未提及") || trimmed == "未提及"
}

func extractShortSnippet(content string, maxRunes int) string {
	clean := strings.TrimSpace(content)
	if clean == "" {
		return ""
	}
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	return string(runes[:maxRunes])
}

// --- Live 模式通用 Prompt 构造、主备调用、JSON 提取与 model_call_logs 记账 ---

func buildKeypointsPrompt(paper model.Paper, pages []model.PaperPage) string {
	var b strings.Builder
	b.WriteString("你是严谨的学术文献要点提取助手。仅依据下方提供的论文元信息与分页原文输出严格 JSON，绝不编造原文未出现的数值或页码。\n")
	b.WriteString("仅当原文确实未涉及某维度时，才输出 value=\"原文未提及\"、page_no=null、is_not_mentioned=true；若能归纳结论但不确定页码或找不到连续原文摘录，保持 is_not_mentioned=false 并将 page_no 置 null，严禁把缺少定位证据写成原文未提及。\n")
	b.WriteString("返回格式（仅返回 JSON，不要附加解释）：\n")
	b.WriteString(`{"items":[{"key":"focus|dataset|compute|limitation|hyperparams","label":"中文维度名","value":"提炼结论","page_no":4,"excerpt":"来自该页的连续原文片段","is_not_mentioned":false}]}` + "\n\n")
	fmt.Fprintf(&b, "论文：%s《%s》（%s %s）\n", paper.Code, paper.Title, paper.Venue, paper.Year)
	for _, pg := range pages {
		fmt.Fprintf(&b, "[Page %d] %s\n", pg.PageNo, pg.Content)
	}
	return b.String()
}

func buildComparePrompt(proj model.Project, papers []model.Paper, pagesByPaper map[string][]model.PaperPage) string {
	var b strings.Builder
	b.WriteString("你是严谨的多篇学术文献条件对比助手。仅依据下方本课题授权论文与分页原文输出严格 JSON，绝不编造页码。\n")
	b.WriteString("请围绕四个维度（研究重点、数据集与条件、算力条件、主要局限）逐篇填写 cells，并给出每行 insight 与综合 suggested_topic。\n")
	b.WriteString("返回格式（仅返回 JSON）：\n")
	b.WriteString(`{"rows":[{"dimension":"研究重点","cells":[{"paper_id":"pA","text":"摘要","page_no":2,"excerpt":"原文片段"}],"insight":"差异分析"}],"suggested_topic":"候选研究问题"}` + "\n\n")
	fmt.Fprintf(&b, "课题条件：算力=%s，研究问题=%s\n", proj.GPUSpec, proj.ResearchQuestion)
	for _, p := range papers {
		fmt.Fprintf(&b, "\n=== 论文 %s (paper_id=%s): %s ===\n", p.Code, p.ID, p.Title)
		fmt.Fprintf(&b, "摘要元信息：focus=%s | dataset=%s | compute=%s | limitation=%s\n", p.Focus, p.DatasetInfo, p.ComputeInfo, p.Limitation)
		for _, pg := range pagesByPaper[p.ID] {
			fmt.Fprintf(&b, "[Page %d] %s\n", pg.PageNo, pg.Content)
		}
	}
	return b.String()
}

func invokeLongContext(
	ctx context.Context,
	db *gorm.DB,
	cfg config.Config,
	mr ModelRouter,
	isTemp func(error) bool,
	projectID, traceID, scene, prompt string,
) (string, error) {
	if mr == nil {
		return "", UpstreamUnavailable("模型路由服务未初始化")
	}
	callID := model.ID()
	if strings.TrimSpace(traceID) == "" {
		traceID = callID
	}
	tier := "long_context"
	pair := cfg.Router.Tiers[tier]

	for i, side := range []string{"primary", "backup"} {
		ep := pair.Primary
		if i == 1 {
			ep = pair.Backup
		}
		at := time.Now()
		var buf strings.Builder
		usage, err := mr.Stream(ctx, tier, side, prompt, func(chunk string) error {
			buf.WriteString(chunk)
			return nil
		})
		latency := int(time.Since(at).Milliseconds())

		status := "ok"
		if err != nil {
			status = "failed"
		}
		logRow := model.ModelCallLog{
			ID:           "mcl-" + model.ID(),
			ProjectID:    projectID,
			CallID:       callID,
			AttemptNo:    i + 1,
			TraceID:      traceID,
			MessageID:    nil,
			Scene:        scene,
			ModelTier:    tier,
			ProviderUsed: ep.Provider,
			ModelName:    ep.Model,
			IsFallback:   i == 1,
			IsMock:       false,
			Status:       status,
			UsageSource:  "unknown",
			PriceVersion: cfg.Router.Prices,
			LatencyMS:    latency,
		}
		if usage != nil {
			inTok := usage.In
			outTok := usage.Out
			cost := (float64(inTok)*ep.InputPrice + float64(outTok)*ep.OutputPrice) / 1e6
			logRow.UsageSource = "provider"
			logRow.TokensIn = &inTok
			logRow.TokensOut = &outTok
			logRow.CostCNY = &cost
		}
		_ = db.WithContext(ctx).Create(&logRow).Error

		if err == nil {
			return buf.String(), nil
		}
		tempErr := isTemporaryErr(err, isTemp)
		if i == 0 && buf.Len() == 0 && tempErr && ctx.Err() == nil {
			continue
		}
		return "", UpstreamUnavailable("模型分析通道暂不可用，请稍后重试")
	}
	return "", UpstreamUnavailable("模型分析主备通道均不可用，请稍后重试")
}

func recordMockCallLog(ctx context.Context, db *gorm.DB, cfg config.Config, projectID, traceID, scene string, latencyMS int64) error {
	callID := model.ID()
	if strings.TrimSpace(traceID) == "" {
		traceID = callID
	}
	row := model.ModelCallLog{
		ID:           "mcl-" + model.ID(),
		ProjectID:    projectID,
		CallID:       callID,
		AttemptNo:    1,
		TraceID:      traceID,
		MessageID:    nil,
		Scene:        scene,
		ModelTier:    "long_context",
		ProviderUsed: "mock",
		ModelName:    "mock-deterministic",
		IsFallback:   false,
		IsMock:       true,
		Status:       "ok",
		UsageSource:  "mock",
		PriceVersion: cfg.Router.Prices,
		LatencyMS:    int(latencyMS),
	}
	return db.WithContext(ctx).Create(&row).Error
}

func isTemporaryErr(err error, fn func(error) bool) bool {
	if err == nil {
		return false
	}
	if fn != nil && fn(err) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "temporary model failure")
}

func extractJSONPayload(raw string) ([]byte, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, false
	}
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start == -1 || end == -1 || end <= start {
		return nil, false
	}
	return []byte(s[start : end+1]), true
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
