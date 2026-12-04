package service

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	defaultArXivBaseURL = "https://export.arxiv.org/api/query"
	defaultS2BaseURL    = "https://api.semanticscholar.org/graph/v1/paper/search"
	defaultOnlineLimit  = 6
	defaultOnlineTTL    = 30 * time.Minute
	defaultOnlineTime   = 5 * time.Second
	maxOnlineCacheSize  = 64
	academicUserAgent   = "ResearchAI-AcademicRecommender/1.0"
)

// AcademicFetcher retrieves real-source candidate papers from external open academic APIs
// (such as arXiv and Semantic Scholar) and returns expanded bilingual query terms to aid cross-lingual ranking.
type AcademicFetcher interface {
	Fetch(ctx context.Context, profile ProjectProfile) (candidates []RecommendationFixture, expandedTerms []string)
}

// AcademicQueryTranslator optionally translates a Chinese project profile into concise English academic keywords.
type AcademicQueryTranslator func(ctx context.Context, profile ProjectProfile) []string

// OnlineAcademicConfig configures optional arXiv and Semantic Scholar retrieval without touching shared config files.
type OnlineAcademicConfig struct {
	EnableArXiv           bool
	EnableSemanticScholar bool
	EnableCrossDomain     bool
	ArXivBaseURL          string
	S2BaseURL             string
	S2APIKey              string
	ProxyURL              string
	MaxPerSource          int
	Timeout               time.Duration
	CacheTTL              time.Duration
	Now                   func() time.Time
	HTTPClient            *http.Client
	QueryTranslator       AcademicQueryTranslator
}

// OnlineAcademicConfigFromEnv reads optional online recommendation settings from environment variables.
// When REC_ONLINE_SOURCES is unset or "off"/"none", online fetching stays disabled for offline/CI determinism.
func OnlineAcademicConfigFromEnv() OnlineAcademicConfig {
	cfg := OnlineAcademicConfig{
		ArXivBaseURL: defaultArXivBaseURL,
		S2BaseURL:    defaultS2BaseURL,
		S2APIKey:     strings.TrimSpace(os.Getenv("S2_API_KEY")),
		ProxyURL:     strings.TrimSpace(os.Getenv("REC_ONLINE_PROXY")),
		MaxPerSource: defaultOnlineLimit,
		Timeout:      defaultOnlineTime,
		CacheTTL:     defaultOnlineTTL,
	}

	rawSources := strings.ToLower(strings.TrimSpace(os.Getenv("REC_ONLINE_SOURCES")))
	if rawSources != "" && rawSources != "off" && rawSources != "none" && rawSources != "false" && rawSources != "0" {
		for _, part := range strings.Split(rawSources, ",") {
			switch strings.TrimSpace(part) {
			case "arxiv":
				cfg.EnableArXiv = true
				cfg.EnableCrossDomain = true
			case "s2", "semantic_scholar", "semanticscholar":
				cfg.EnableSemanticScholar = true
			case "all", "on", "true", "1":
				cfg.EnableArXiv = true
				cfg.EnableSemanticScholar = true
				cfg.EnableCrossDomain = true
			}
		}
	}

	if v := strings.TrimSpace(os.Getenv("REC_ARXIV_BASE_URL")); v != "" {
		cfg.ArXivBaseURL = v
	}
	if v := strings.TrimSpace(os.Getenv("REC_S2_BASE_URL")); v != "" {
		cfg.S2BaseURL = v
	}
	if v := strings.TrimSpace(os.Getenv("REC_ONLINE_TIMEOUT_SECONDS")); v != "" {
		if sec, err := strconv.Atoi(v); err == nil {
			if sec < 1 {
				sec = 1
			}
			if sec > 15 {
				sec = 15
			}
			cfg.Timeout = time.Duration(sec) * time.Second
		}
	}
	if v := strings.TrimSpace(os.Getenv("REC_ONLINE_MAX_RESULTS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			if n < 1 {
				n = 1
			}
			if n > 15 {
				n = 15
			}
			cfg.MaxPerSource = n
		}
	}
	return cfg
}

// Enabled reports whether at least one external academic source is enabled.
func (c OnlineAcademicConfig) Enabled() bool {
	return c.EnableArXiv || c.EnableSemanticScholar
}

type onlineCacheEntry struct {
	expiresAt time.Time
	items     []RecommendationFixture
	terms     []string
}

// OnlineAcademicFetcher concurrently queries arXiv and Semantic Scholar with caching and graceful degradation.
type OnlineAcademicFetcher struct {
	cfg    OnlineAcademicConfig
	client *http.Client

	mu    sync.RWMutex
	cache map[string]onlineCacheEntry
}

// NewOnlineAcademicFetcher constructs an OnlineAcademicFetcher with safe timeouts and optional dedicated proxy.
func NewOnlineAcademicFetcher(cfg OnlineAcademicConfig) *OnlineAcademicFetcher {
	if cfg.ArXivBaseURL == "" {
		cfg.ArXivBaseURL = defaultArXivBaseURL
	}
	if cfg.S2BaseURL == "" {
		cfg.S2BaseURL = defaultS2BaseURL
	}
	if cfg.MaxPerSource <= 0 {
		cfg.MaxPerSource = defaultOnlineLimit
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultOnlineTime
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = defaultOnlineTTL
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}

	client := cfg.HTTPClient
	if client == nil {
		transport := &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			MaxIdleConns:          10,
			IdleConnTimeout:       30 * time.Second,
			TLSHandshakeTimeout:   cfg.Timeout,
			ResponseHeaderTimeout: cfg.Timeout,
		}
		if cfg.ProxyURL != "" {
			if parsed, err := url.Parse(cfg.ProxyURL); err == nil && parsed.Host != "" {
				transport.Proxy = http.ProxyURL(parsed)
			}
		}
		client = &http.Client{
			Transport: transport,
			Timeout:   cfg.Timeout,
		}
	}

	return &OnlineAcademicFetcher{
		cfg:    cfg,
		client: client,
		cache:  make(map[string]onlineCacheEntry),
	}
}

// AcademicQuery holds structured bilingual search terms derived from a project profile.
type AcademicQuery struct {
	SearchQuery  string
	Phrases      []string
	EnglishTerms []string
}

type zhEnMapping struct {
	zh string
	en string
}

// Curated Chinese-to-English academic concept mappings for zero-cost cross-lingual search.
var zhToEnAcademicMap = []zhEnMapping{
	{"检索增强", "retrieval augmented generation"},
	{"知识图谱", "knowledge graph"},
	{"大语言模型", "large language model"},
	{"大模型", "large language model"},
	{"重排序", "reranking"},
	{"重排", "reranking"},
	{"多步推理", "multi-hop reasoning"},
	{"多跳", "multi-hop reasoning"},
	{"幻觉", "hallucination"},
	{"长文本", "long context"},
	{"长上下文", "long context"},
	{"医学影像", "medical image segmentation"},
	{"医学图像", "medical image segmentation"},
	{"病灶分割", "lesion segmentation"},
	{"图像分割", "image segmentation"},
	{"多模态", "multimodal"},
	{"微调", "fine-tuning"},
	{"量化", "quantization"},
	{"蒸馏", "knowledge distillation"},
	{"信道估计", "channel estimation"},
	{"波束成形", "beamforming"},
	{"大规模天线", "massive MIMO"},
	{"无线通信", "wireless communications"},
	{"缺陷检测", "defect detection"},
	{"异常检测", "anomaly detection"},
	{"工业质检", "industrial inspection"},
	{"图神经网络", "graph neural network"},
	{"图推荐", "graph recommendation"},
	{"推荐系统", "recommender systems"},
	{"对比学习", "contrastive learning"},
	{"自监督", "self-supervised learning"},
	{"强化学习", "reinforcement learning"},
	{"扩散模型", "diffusion model"},
	{"联邦学习", "federated learning"},
	{"时间序列", "time series forecasting"},
	{"目标检测", "object detection"},
	{"点云", "point cloud"},
	{"自然语言处理", "natural language processing"},
	{"计算机视觉", "computer vision"},
	{"信息检索", "information retrieval"},
	{"消融", "ablation study"},
	{"显著性检验", "statistical significance"},
}

var academicNoiseWords = map[string]bool{
	"proj": true, "demo": true, "test": true, "task": true, "note": true,
	"paper": true, "gpu": true, "rtx": true, "cpu": true, "ram": true,
	"vram": true, "gb": true, "mb": true, "ms": true, "sec": true,
	"v1": true, "v2": true, "e01": true, "e02": true, "e03": true,
	"pdf": true, "api": true, "http": true, "https": true, "json": true,
}

// BuildAcademicQuery derives English search phrases and cross-lingual ranking terms from a ProjectProfile.
func BuildAcademicQuery(profile ProjectProfile, extraEnglishTerms []string) AcademicQuery {
	sourceText := strings.Join([]string{
		profile.Name,
		profile.Field,
		profile.ResearchQuestion,
		strings.Join(profile.ActiveTaskTexts, " "),
		strings.Join(profile.PaperLimitations, " "),
	}, " ")
	lowerSource := strings.ToLower(sourceText)

	seenPhrase := make(map[string]bool)
	phrases := make([]string, 0, 6)
	addPhrase := func(p string) {
		p = cleanSpaces(p)
		if p == "" {
			return
		}
		key := strings.ToLower(p)
		if seenPhrase[key] {
			return
		}
		seenPhrase[key] = true
		phrases = append(phrases, p)
	}

	// 1. Optional translator-provided English academic phrases take top priority when present.
	for _, t := range extraEnglishTerms {
		clean := sanitizeASCIIPhrase(t)
		if clean != "" {
			addPhrase(clean)
		}
		if len(phrases) >= 4 {
			break
		}
	}

	// 2. Built-in Chinese-to-English academic concept map.
	for _, m := range zhToEnAcademicMap {
		if strings.Contains(sourceText, m.zh) {
			addPhrase(m.en)
		}
		if len(phrases) >= 5 {
			break
		}
	}

	// 3. Extract existing ASCII technical tokens (e.g. RAG, BM25, LoRA, MIMO, Transformer).
	for _, tok := range extractEnglishAcademicTokens(lowerSource) {
		addPhrase(tok)
		if len(phrases) >= 6 {
			break
		}
	}

	// Keep search query concise (top 3 concepts) so academic APIs achieve high recall without over-constraining.
	searchPhrases := phrases
	if len(searchPhrases) > 3 {
		searchPhrases = searchPhrases[:3]
	}

	termSet := make(map[string]bool)
	var engTerms []string
	for _, p := range phrases {
		for _, tok := range tokenize(p) {
			if !termSet[tok] {
				termSet[tok] = true
				engTerms = append(engTerms, tok)
			}
		}
	}

	return AcademicQuery{
		SearchQuery:  strings.Join(searchPhrases, " "),
		Phrases:      searchPhrases,
		EnglishTerms: engTerms,
	}
}

func extractEnglishAcademicTokens(lower string) []string {
	runes := []rune(lower)
	seen := make(map[string]bool)
	var out []string
	for i := 0; i < len(runes); {
		if isASCIIAlphaNum(runes[i]) {
			j := i
			for j < len(runes) && (isASCIIAlphaNum(runes[j]) || runes[j] == '-') {
				j++
			}
			word := strings.Trim(string(runes[i:j]), "-")
			hasAlpha := false
			for _, r := range word {
				if r >= 'a' && r <= 'z' {
					hasAlpha = true
					break
				}
			}
			if hasAlpha && len(word) >= 3 && !englishStopwords[word] && !academicNoiseWords[word] && !seen[word] {
				seen[word] = true
				out = append(out, word)
			}
			i = j
			continue
		}
		i++
	}
	return out
}

func isASCIIAlphaNum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
}

func sanitizeASCIIPhrase(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ' ' || r == '-' {
			b.WriteRune(r)
		}
	}
	out := cleanSpaces(b.String())
	if len(out) < 2 {
		return ""
	}
	return out
}

func cleanSpaces(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

// Fetch concurrently queries enabled open academic APIs, deduplicates papers, and gracefully falls back on any error.
func (f *OnlineAcademicFetcher) Fetch(ctx context.Context, profile ProjectProfile) ([]RecommendationFixture, []string) {
	if f == nil || !f.cfg.Enabled() {
		return nil, nil
	}

	// Fast zero-cost path: extract English tokens & built-in Chinese->English academic concepts first.
	q := BuildAcademicQuery(profile, nil)
	// Fallback for niche pure-Chinese domains not covered by the static dictionary.
	if q.SearchQuery == "" && f.cfg.QueryTranslator != nil {
		extraTerms := f.cfg.QueryTranslator(ctx, profile)
		if len(extraTerms) > 0 {
			q = BuildAcademicQuery(profile, extraTerms)
		}
	}
	if q.SearchQuery == "" {
		return nil, q.EnglishTerms
	}

	cacheKey := fmt.Sprintf("a=%t|s=%t|q=%s", f.cfg.EnableArXiv, f.cfg.EnableSemanticScholar, strings.ToLower(q.SearchQuery))
	now := f.cfg.Now()

	f.mu.RLock()
	if entry, ok := f.cache[cacheKey]; ok && now.Before(entry.expiresAt) {
		itemsCopy := append([]RecommendationFixture(nil), entry.items...)
		termsCopy := append([]string(nil), entry.terms...)
		f.mu.RUnlock()
		return itemsCopy, termsCopy
	}
	f.mu.RUnlock()

	reqCtx, cancel := context.WithTimeout(ctx, f.cfg.Timeout)
	defer cancel()

	var (
		wg         sync.WaitGroup
		arxiv      []RecommendationFixture
		arxivCross []RecommendationFixture
		s2Items    []RecommendationFixture
	)

	if f.cfg.EnableArXiv {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if res, err := f.fetchArXiv(reqCtx, q, now); err == nil {
				arxiv = res
			}
		}()
		if f.cfg.EnableCrossDomain {
			if crossExpr := recBuildCrossDomainArXivExpr(profile, q); crossExpr != "" {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if res, err := f.queryArXivExpr(reqCtx, crossExpr, q, now); err == nil {
						for i := range res {
							res[i].IsCrossDomain = true
							res[i].RecType = "similar"
						}
						if len(res) > 3 {
							res = res[:3]
						}
						arxivCross = res
					}
				}()
			}
		}
	}
	if f.cfg.EnableSemanticScholar {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if res, err := f.fetchSemanticScholar(reqCtx, q, now); err == nil {
				s2Items = res
			}
		}()
	}
	wg.Wait()

	// Prefer Semantic Scholar metadata (peer-reviewed venue, citation counts) over arXiv when merging duplicates.
	combinedArXiv := append(arxiv, arxivCross...)
	merged := deduplicateOnlineFixtures(s2Items, combinedArXiv)
	expanded := buildUniqueExpandedTerms(q.Phrases, q.EnglishTerms)
	if len(merged) > 0 {
		f.putCache(cacheKey, onlineCacheEntry{
			expiresAt: now.Add(f.cfg.CacheTTL),
			items:     merged,
			terms:     expanded,
		}, now)
	}
	return merged, expanded
}

func buildUniqueExpandedTerms(phrases, extraTokens []string) []string {
	seenPhrase := make(map[string]bool)
	seenTok := make(map[string]bool)
	var out []string
	for _, p := range phrases {
		p = cleanSpaces(p)
		k := strings.ToLower(p)
		if p == "" || seenPhrase[k] {
			continue
		}
		seenPhrase[k] = true
		out = append(out, p)
		for _, tok := range tokenize(p) {
			seenTok[tok] = true
		}
	}
	for _, tok := range extraTokens {
		tok = strings.ToLower(cleanSpaces(tok))
		if tok == "" || seenTok[tok] {
			continue
		}
		seenTok[tok] = true
		out = append(out, tok)
	}
	return out
}

// expandTextToEnglishTerms maps Chinese academic concepts in a text snippet into English tokens
// so online English papers compete fairly on TaskScore and GapScore with Chinese fixtures.
func expandTextToEnglishTerms(text string) string {
	if text == "" {
		return ""
	}
	var out []string
	for _, m := range zhToEnAcademicMap {
		if strings.Contains(text, m.zh) {
			out = append(out, m.en)
		}
	}
	return strings.Join(out, " ")
}

func (f *OnlineAcademicFetcher) putCache(key string, entry onlineCacheEntry, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.cache) >= maxOnlineCacheSize {
		for k, v := range f.cache {
			if !now.Before(v.expiresAt) {
				delete(f.cache, k)
			}
		}
		if len(f.cache) >= maxOnlineCacheSize {
			for k := range f.cache {
				delete(f.cache, k)
				break
			}
		}
	}
	f.cache[key] = entry
}

type arxivFeed struct {
	Entries []arxivEntry `xml:"entry"`
}

type arxivEntry struct {
	ID              string          `xml:"id"`
	Title           string          `xml:"title"`
	Summary         string          `xml:"summary"`
	Published       string          `xml:"published"`
	Updated         string          `xml:"updated"`
	JournalRef      string          `xml:"journal_ref"`
	PrimaryCategory arxivCategory   `xml:"primary_category"`
	Categories      []arxivCategory `xml:"category"`
}

type arxivCategory struct {
	Term string `xml:"term,attr"`
}

func (f *OnlineAcademicFetcher) fetchArXiv(ctx context.Context, q AcademicQuery, now time.Time) ([]RecommendationFixture, error) {
	searchExpr := buildArXivSearchQuery(q.Phrases)
	if searchExpr == "" {
		return nil, nil
	}
	items, err := f.queryArXivExpr(ctx, searchExpr, q, now)
	if err != nil {
		return nil, err
	}
	// If strict AND query returned zero hits on a niche multi-concept combination, broaden to primary phrase once.
	if len(items) == 0 && len(q.Phrases) > 1 {
		broadExpr := buildArXivSearchQuery(q.Phrases[:1])
		if broadExpr != "" && broadExpr != searchExpr {
			if fallbackItems, ferr := f.queryArXivExpr(ctx, broadExpr, q, now); ferr == nil {
				return fallbackItems, nil
			}
		}
	}
	return items, nil
}

func (f *OnlineAcademicFetcher) queryArXivExpr(ctx context.Context, searchExpr string, q AcademicQuery, now time.Time) ([]RecommendationFixture, error) {
	u, err := url.Parse(f.cfg.ArXivBaseURL)
	if err != nil {
		return nil, err
	}
	params := u.Query()
	params.Set("search_query", searchExpr)
	params.Set("start", "0")
	params.Set("max_results", strconv.Itoa(f.cfg.MaxPerSource))
	params.Set("sortBy", "relevance")
	params.Set("sortOrder", "descending")
	u.RawQuery = params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", academicUserAgent)
	req.Header.Set("Accept", "application/atom+xml, application/xml")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("arxiv status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	var feed arxivFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, err
	}

	out := make([]RecommendationFixture, 0, len(feed.Entries))
	for _, entry := range feed.Entries {
		title := cleanSpaces(entry.Title)
		if title == "" {
			continue
		}
		arxivID := extractArXivID(entry.ID)
		if arxivID == "" {
			continue
		}
		pubDate := normalizePubDate(entry.Published)
		if pubDate == "" {
			pubDate = normalizePubDate(entry.Updated)
		}
		cat := strings.TrimSpace(entry.PrimaryCategory.Term)
		if cat == "" && len(entry.Categories) > 0 {
			cat = strings.TrimSpace(entry.Categories[0].Term)
		}
		venue := "arXiv"
		if jref := cleanSpaces(entry.JournalRef); jref != "" {
			venue = clipOnlineRunes(jref, 48)
		} else if cat != "" {
			venue = "arXiv (" + cat + ")"
		}
		rawAbstract := clipOnlineRunes(cleanSpaces(entry.Summary), 360)
		summary := ""
		if rawAbstract != "" {
			summary = "论文摘要：" + rawAbstract
		}
		recType := classifyOnlineRecType(pubDate, true, now)
		sourceURL := "https://arxiv.org/abs/" + arxivID
		domainLabel := recArXivCategoryLabel(cat)
		domainGroup := recArXivDomainGroup(cat)

		matched := matchedPaperPhrases(title, rawAbstract, q.Phrases)
		tags := make([]string, 0, 5)
		if cat != "" {
			tags = append(tags, cat)
		}
		for _, p := range matched {
			if len(tags) < 5 {
				tags = append(tags, p)
			}
		}

		reason := fmt.Sprintf("来自 arXiv 真实文献库（%s）：%s", venue, abstractLeadSentence(rawAbstract, 90))
		if rawAbstract == "" {
			reason = fmt.Sprintf("来自 arXiv 真实文献库（%s），与当前课题核心主题高度相关。", venue)
		}

		out = append(out, RecommendationFixture{
			Key:           "arxiv:" + arxivID,
			DomainGroup:   domainGroup,
			DomainLabel:   domainLabel,
			Domains:       matched,
			Tags:          tags,
			RecType:       recType,
			Title:         title,
			SourceVenue:   venue,
			PubDate:       pubDate,
			SourceURL:     sourceURL,
			Summary:       summary,
			SolvesGaps:    rawAbstract,
			DefaultReason: reason,
			DefaultTask:   "文献拓展",
		})
	}
	return out, nil
}

func buildArXivSearchQuery(phrases []string) string {
	parts := make([]string, 0, len(phrases))
	for _, p := range phrases {
		p = cleanSpaces(p)
		if p == "" {
			continue
		}
		if strings.Contains(p, " ") {
			parts = append(parts, `all:"`+p+`"`)
		} else {
			parts = append(parts, "all:"+p)
		}
	}
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	case 2:
		return parts[0] + " AND " + parts[1]
	default:
		return parts[0] + " AND (" + strings.Join(parts[1:], " OR ") + ")"
	}
}

type s2SearchResponse struct {
	Data []s2Paper `json:"data"`
}

type s2Paper struct {
	PaperID         string            `json:"paperId"`
	Title           string            `json:"title"`
	Venue           string            `json:"venue"`
	Year            int               `json:"year"`
	PublicationDate string            `json:"publicationDate"`
	Abstract        string            `json:"abstract"`
	CitationCount   int               `json:"citationCount"`
	FieldsOfStudy   []string          `json:"fieldsOfStudy"`
	ExternalIDs     map[string]string `json:"externalIds"`
	URL             string            `json:"url"`
}

func (f *OnlineAcademicFetcher) fetchSemanticScholar(ctx context.Context, q AcademicQuery, now time.Time) ([]RecommendationFixture, error) {
	if q.SearchQuery == "" {
		return nil, nil
	}
	u, err := url.Parse(f.cfg.S2BaseURL)
	if err != nil {
		return nil, err
	}
	params := u.Query()
	params.Set("query", q.SearchQuery)
	params.Set("limit", strconv.Itoa(f.cfg.MaxPerSource))
	params.Set("fields", "paperId,title,venue,year,publicationDate,abstract,citationCount,fieldsOfStudy,externalIds,url")
	u.RawQuery = params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", academicUserAgent)
	req.Header.Set("Accept", "application/json")
	if f.cfg.S2APIKey != "" {
		req.Header.Set("x-api-key", f.cfg.S2APIKey)
	}

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("semantic scholar status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	var parsed s2SearchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}

	out := make([]RecommendationFixture, 0, len(parsed.Data))
	for _, p := range parsed.Data {
		title := cleanSpaces(p.Title)
		if title == "" {
			continue
		}
		key := "s2:" + strings.TrimSpace(p.PaperID)
		if key == "s2:" {
			key = "s2:" + normalizeTitleKey(title)
		}

		pubDate := normalizePubDate(p.PublicationDate)
		if pubDate == "" && p.Year > 1900 {
			pubDate = strconv.Itoa(p.Year)
		}
		venue := cleanSpaces(p.Venue)
		isPreprint := false
		if venue == "" {
			if arxivID := strings.TrimSpace(p.ExternalIDs["ArXiv"]); arxivID != "" {
				venue = "arXiv"
				isPreprint = true
			} else {
				venue = "Semantic Scholar"
			}
		} else {
			venue = clipOnlineRunes(venue, 48)
			if strings.Contains(strings.ToLower(venue), "arxiv") {
				isPreprint = true
			}
		}

		rawAbstract := clipOnlineRunes(cleanSpaces(p.Abstract), 360)
		summary := ""
		if rawAbstract != "" {
			summary = "论文摘要：" + rawAbstract
		}
		recType := classifyOnlineRecType(pubDate, isPreprint, now)
		sourceURL := recResolveS2URL(p)
		domainLabel := "学术文献"
		if len(p.FieldsOfStudy) > 0 && cleanSpaces(p.FieldsOfStudy[0]) != "" {
			domainLabel = cleanSpaces(p.FieldsOfStudy[0])
		}

		matched := matchedPaperPhrases(title, rawAbstract, q.Phrases)
		tags := make([]string, 0, 5)
		for _, field := range p.FieldsOfStudy {
			field = cleanSpaces(field)
			if field != "" && len(tags) < 3 {
				tags = append(tags, field)
			}
		}
		for _, phrase := range matched {
			if len(tags) < 5 {
				tags = append(tags, phrase)
			}
		}

		citeNote := ""
		if p.CitationCount > 0 {
			citeNote = fmt.Sprintf("，引用 %d 次", p.CitationCount)
		}
		reason := fmt.Sprintf("来自 Semantic Scholar 真实文献库（%s%s）：%s", venue, citeNote, abstractLeadSentence(rawAbstract, 90))
		if rawAbstract == "" {
			reason = fmt.Sprintf("来自 Semantic Scholar 真实文献库（%s%s），适合作为当前课题对照文献。", venue, citeNote)
		}

		out = append(out, RecommendationFixture{
			Key:           key,
			DomainLabel:   domainLabel,
			Domains:       matched,
			Tags:          tags,
			RecType:       recType,
			Title:         title,
			SourceVenue:   venue,
			PubDate:       pubDate,
			SourceURL:     sourceURL,
			Summary:       summary,
			SolvesGaps:    rawAbstract,
			DefaultReason: reason,
			DefaultTask:   "文献对照",
		})
	}
	return out, nil
}

func extractArXivID(rawURL string) string {
	s := strings.TrimSpace(rawURL)
	if idx := strings.LastIndex(s, "/abs/"); idx >= 0 {
		s = s[idx+5:]
	}
	// Strip version suffix like v1/v2 so repeated fetches keep deterministic keys.
	if vIdx := strings.LastIndex(s, "v"); vIdx > 0 {
		suffix := s[vIdx+1:]
		allDigits := len(suffix) > 0
		for _, r := range suffix {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			s = s[:vIdx]
		}
	}
	return strings.TrimSpace(s)
}

func normalizePubDate(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 7 && isDigits(s[:4]) && s[4] == '-' && isDigits(s[5:7]) {
		return s[:7]
	}
	if len(s) >= 4 && isDigits(s[:4]) {
		return s[:4]
	}
	return ""
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func classifyOnlineRecType(pubDate string, isPreprint bool, now time.Time) string {
	year, month := parseYearMonth(pubDate)
	if year == 0 {
		if isPreprint {
			return "frontier"
		}
		return "similar"
	}
	ageYears := (float64(now.Year()) + float64(now.Month()-1)/12.0) - (float64(year) + float64(month-1)/12.0)
	if ageYears <= 2.2 {
		return "frontier"
	}
	return "similar"
}

func normalizeTitleKey(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func deduplicateOnlineFixtures(primary, secondary []RecommendationFixture) []RecommendationFixture {
	seen := make(map[string]int, len(primary)+len(secondary))
	out := make([]RecommendationFixture, 0, len(primary)+len(secondary))

	add := func(item RecommendationFixture) {
		tk := normalizeTitleKey(item.Title)
		if tk == "" {
			return
		}
		if idx, exists := seen[tk]; exists {
			// Fill missing summary, URL, or date from duplicate source without overriding stronger peer-reviewed venue.
			if out[idx].Summary == "" && item.Summary != "" {
				out[idx].Summary = item.Summary
				out[idx].SolvesGaps = item.SolvesGaps
			}
			if out[idx].SourceURL == "" && item.SourceURL != "" {
				out[idx].SourceURL = item.SourceURL
			}
			if out[idx].DomainLabel == "" && item.DomainLabel != "" {
				out[idx].DomainLabel = item.DomainLabel
			}
			if len(out[idx].PubDate) < len(item.PubDate) {
				out[idx].PubDate = item.PubDate
			}
			return
		}
		seen[tk] = len(out)
		out = append(out, item)
	}

	for _, item := range primary {
		add(item)
	}
	for _, item := range secondary {
		add(item)
	}

	// Sort deterministically by Key so downstream ranking & tie-breaks stay reproducible across goroutine completion order.
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	return out
}

// MergeCandidateFixtures combines curated local fixtures with online academic papers while deduplicating by title.
func MergeCandidateFixtures(local, online []RecommendationFixture) []RecommendationFixture {
	if len(online) == 0 {
		return local
	}
	seen := make(map[string]bool, len(local)+len(online))
	out := make([]RecommendationFixture, 0, len(local)+len(online))

	for _, item := range local {
		tk := normalizeTitleKey(item.Title)
		if tk != "" {
			seen[tk] = true
		}
		out = append(out, item)
	}
	for _, item := range online {
		tk := normalizeTitleKey(item.Title)
		if tk != "" && seen[tk] {
			continue
		}
		if tk != "" {
			seen[tk] = true
		}
		out = append(out, item)
	}
	return out
}

func clipOnlineRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return strings.TrimSpace(string(runes[:max])) + "..."
}

func abstractLeadSentence(s string, maxRunes int) string {
	s = cleanSpaces(s)
	if s == "" {
		return ""
	}
	for _, sep := range []string{". ", "。", "; "} {
		if idx := strings.Index(s, sep); idx > 16 {
			s = s[:idx+len(strings.TrimSpace(sep))]
			break
		}
	}
	return clipOnlineRunes(s, maxRunes)
}

func matchedPaperPhrases(title, summary string, phrases []string) []string {
	haystack := strings.ToLower(title + " " + summary)
	if haystack == "" {
		return nil
	}
	hayTokens := termFreq(tokenize(haystack))
	out := make([]string, 0, len(phrases))
	for _, phrase := range phrases {
		lp := strings.ToLower(strings.TrimSpace(phrase))
		if lp == "" {
			continue
		}
		if strings.Contains(haystack, lp) {
			out = append(out, phrase)
			continue
		}
		ptoks := tokenize(lp)
		if len(ptoks) == 0 {
			continue
		}
		hits := 0
		for _, tok := range ptoks {
			if hayTokens[tok] > 0 {
				hits++
			}
		}
		if hits*2 >= len(ptoks) {
			out = append(out, phrase)
		}
	}
	return out
}

func recResolveS2URL(p s2Paper) string {
	if u := strings.TrimSpace(p.URL); strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
		return u
	}
	if arxivID := strings.TrimSpace(p.ExternalIDs["ArXiv"]); arxivID != "" {
		return "https://arxiv.org/abs/" + arxivID
	}
	if pid := strings.TrimSpace(p.PaperID); pid != "" {
		return "https://www.semanticscholar.org/paper/" + pid
	}
	return ""
}

func recArXivCategoryLabel(cat string) string {
	c := strings.TrimSpace(cat)
	if c == "" {
		return "arXiv 学术预印本"
	}
	switch {
	case c == "cs.CL":
		return "自然语言处理 (cs.CL)"
	case c == "cs.IR":
		return "信息检索 (cs.IR)"
	case c == "cs.CV":
		return "计算机视觉 (cs.CV)"
	case c == "cs.LG":
		return "机器学习 (cs.LG)"
	case c == "cs.AI":
		return "人工智能 (cs.AI)"
	case c == "cs.SE":
		return "软件工程 (cs.SE)"
	case c == "cs.CR":
		return "安全与隐私 (cs.CR)"
	case c == "cs.SI":
		return "社会与信息网络 (cs.SI)"
	case strings.HasPrefix(c, "eess.IV"):
		return "图像与视频处理 (" + c + ")"
	case strings.HasPrefix(c, "eess.AS"):
		return "语音与音频 (" + c + ")"
	case strings.HasPrefix(c, "eess.SP"):
		return "信号处理 (" + c + ")"
	case strings.HasPrefix(c, "q-bio"):
		return "生物信息 (" + c + ")"
	case strings.HasPrefix(c, "stat."):
		return "统计学 (" + c + ")"
	default:
		return "arXiv (" + c + ")"
	}
}

func recArXivDomainGroup(cat string) string {
	c := strings.TrimSpace(cat)
	switch {
	case c == "cs.CL" || c == "cs.IR":
		return "nlp"
	case c == "cs.CV" || c == "eess.IV":
		return "vision"
	case c == "cs.SE":
		return "software_eng"
	case c == "eess.AS":
		return "speech_audio"
	case c == "eess.SP":
		return "wireless_comm"
	case strings.HasPrefix(c, "q-bio"):
		return "biomedical_qa"
	case c != "":
		return "arxiv_" + strings.ToLower(strings.ReplaceAll(c, ".", "_"))
	default:
		return ""
	}
}

func recBuildCrossDomainArXivExpr(profile ProjectProfile, q AcademicQuery) string {
	domain := recDetectProjectDomain(profile)
	excludeCat := ""
	switch domain {
	case "nlp":
		excludeCat = "cs.CL"
	case "medical_cv", "industrial_cv":
		excludeCat = "cs.CV"
	case "wireless_comm":
		excludeCat = "eess.SP"
	case "graph_recsys":
		excludeCat = "cs.IR"
	default:
		return ""
	}
	techs := recExtractProfileTechniques(profile.Name + " " + profile.Field + " " + profile.ResearchQuestion + " " + strings.Join(q.Phrases, " "))
	techQueries := []struct {
		key   string
		query string
	}{
		{"distillation", `all:"knowledge distillation"`},
		{"reranking", `all:"reranking"`},
		{"low-latency", `all:"low-latency"`},
		{"few-shot", `all:"few-shot"`},
		{"hallucination", `all:"hallucination"`},
		{"rag", `all:"retrieval-augmented"`},
		{"prompt-tuning", `all:"prompt tuning"`},
	}
	for _, tq := range techQueries {
		if techs[tq.key] {
			return tq.query + " ANDNOT cat:" + excludeCat
		}
	}
	return ""
}
