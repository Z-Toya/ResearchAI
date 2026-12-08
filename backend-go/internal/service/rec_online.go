package service

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

const (
	defaultArXivBaseURL    = "https://export.arxiv.org/api/query"
	defaultS2BaseURL       = "https://api.semanticscholar.org/graph/v1/paper/search"
	defaultOpenAlexBaseURL = "https://api.openalex.org/works"
	defaultGitHubBaseURL   = "https://api.github.com/search/repositories"
	defaultOnlineLimit     = 6
	defaultOnlineTTL       = 30 * time.Minute
	defaultOnlineTime      = 12 * time.Second
	maxOnlineCacheSize     = 64
	academicUserAgent      = "ResearchAI-AcademicRecommender/1.0"
)

// AcademicFetcher retrieves real-source candidate papers and open tutorials from external APIs
// (arXiv, Semantic Scholar, OpenAlex, and GitHub) and returns expanded bilingual query terms to aid cross-lingual ranking.
type AcademicFetcher interface {
	Fetch(ctx context.Context, profile ProjectProfile) (candidates []RecommendationFixture, expandedTerms []string)
}

// AcademicQueryTranslator optionally translates a Chinese project profile into concise English academic keywords.
type AcademicQueryTranslator func(ctx context.Context, profile ProjectProfile) []string

// OnlineAcademicConfig configures optional arXiv, Semantic Scholar, OpenAlex, and GitHub retrieval
// without touching shared config files.
type OnlineAcademicConfig struct {
	EnableArXiv           bool
	EnableSemanticScholar bool
	EnableOpenAlex        bool
	EnableGitHub          bool
	EnableCrossDomain     bool
	ArXivBaseURL          string
	S2BaseURL             string
	OpenAlexBaseURL       string
	GitHubBaseURL         string
	S2APIKey              string
	GitHubToken           string
	OpenAlexAPIKey        string
	OpenAlexMailto        string
	ProxyURL              string
	MaxPerSource          int
	Timeout               time.Duration
	CacheTTL              time.Duration
	Now                   func() time.Time
	HTTPClient            *http.Client
	QueryTranslator       AcademicQueryTranslator
}

type AcademicSourceDiagnostic struct {
	Source    string `json:"source"`
	Status    string `json:"status"` // ok | rate_limited | timeout | error
	Count     int    `json:"count"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// OnlineAcademicConfigFromEnv reads optional online recommendation settings from environment variables.
// When REC_ONLINE_SOURCES is unset or "off"/"none", online fetching stays disabled for offline/CI determinism.
func OnlineAcademicConfigFromEnv() OnlineAcademicConfig {
	return OnlineAcademicConfigFromEnvWithLiveDefault(false)
}

// OnlineAcademicConfigFromEnvWithLiveDefault enables default academic sources when liveDefault is true
// and REC_ONLINE_SOURCES is not explicitly set to off/none/false/0.
func OnlineAcademicConfigFromEnvWithLiveDefault(liveDefault bool) OnlineAcademicConfig {
	cfg := OnlineAcademicConfig{
		ArXivBaseURL:    defaultArXivBaseURL,
		S2BaseURL:       defaultS2BaseURL,
		OpenAlexBaseURL: defaultOpenAlexBaseURL,
		GitHubBaseURL:   defaultGitHubBaseURL,
		S2APIKey:        strings.TrimSpace(os.Getenv("S2_API_KEY")),
		GitHubToken:     strings.TrimSpace(os.Getenv("GITHUB_TOKEN")),
		OpenAlexAPIKey:  strings.TrimSpace(os.Getenv("OPENALEX_API_KEY")),
		OpenAlexMailto:  strings.TrimSpace(os.Getenv("OPENALEX_MAILTO")),
		ProxyURL:        strings.TrimSpace(os.Getenv("REC_ONLINE_PROXY")),
		MaxPerSource:    defaultOnlineLimit,
		Timeout:         defaultOnlineTime,
		CacheTTL:        defaultOnlineTTL,
	}

	rawSources := strings.ToLower(strings.TrimSpace(os.Getenv("REC_ONLINE_SOURCES")))
	if rawSources == "" && liveDefault {
		rawSources = "arxiv,openalex,s2,github"
	}
	if rawSources != "" && rawSources != "off" && rawSources != "none" && rawSources != "false" && rawSources != "0" {
		for _, part := range strings.Split(rawSources, ",") {
			switch strings.TrimSpace(part) {
			case "arxiv":
				cfg.EnableArXiv = true
				cfg.EnableCrossDomain = true
			case "s2", "semantic_scholar", "semanticscholar":
				cfg.EnableSemanticScholar = true
			case "openalex", "oa":
				cfg.EnableOpenAlex = true
			case "github", "gh":
				cfg.EnableGitHub = true
			case "all", "on", "true", "1":
				cfg.EnableArXiv = true
				cfg.EnableSemanticScholar = true
				cfg.EnableOpenAlex = true
				cfg.EnableGitHub = true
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
	if v := strings.TrimSpace(os.Getenv("REC_OPENALEX_BASE_URL")); v != "" {
		cfg.OpenAlexBaseURL = v
	}
	if v := strings.TrimSpace(os.Getenv("REC_GITHUB_BASE_URL")); v != "" {
		cfg.GitHubBaseURL = v
	}
	if v := strings.TrimSpace(os.Getenv("REC_ONLINE_TIMEOUT_SECONDS")); v != "" {
		if sec, err := strconv.Atoi(v); err == nil {
			if sec < 1 {
				sec = 1
			}
			if sec > 30 {
				sec = 30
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
	return c.EnableArXiv || c.EnableSemanticScholar || c.EnableOpenAlex || c.EnableGitHub
}

type onlineCacheEntry struct {
	expiresAt time.Time
	items     []RecommendationFixture
	terms     []string
}

// OnlineAcademicFetcher concurrently queries arXiv, Semantic Scholar, OpenAlex, and GitHub with caching and graceful degradation.
type OnlineAcademicFetcher struct {
	cfg    OnlineAcademicConfig
	client *http.Client

	mu        sync.RWMutex
	cache     map[string]onlineCacheEntry
	lastDiags []AcademicSourceDiagnostic
}

func (f *OnlineAcademicFetcher) LastDiagnostics() []AcademicSourceDiagnostic {
	if f == nil {
		return nil
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return append([]AcademicSourceDiagnostic(nil), f.lastDiags...)
}

// NewOnlineAcademicFetcher constructs an OnlineAcademicFetcher with safe timeouts and optional dedicated proxy.
func NewOnlineAcademicFetcher(cfg OnlineAcademicConfig) *OnlineAcademicFetcher {
	if cfg.ArXivBaseURL == "" {
		cfg.ArXivBaseURL = defaultArXivBaseURL
	}
	if cfg.S2BaseURL == "" {
		cfg.S2BaseURL = defaultS2BaseURL
	}
	if cfg.OpenAlexBaseURL == "" {
		cfg.OpenAlexBaseURL = defaultOpenAlexBaseURL
	}
	if cfg.GitHubBaseURL == "" {
		cfg.GitHubBaseURL = defaultGitHubBaseURL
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
	"fp16": true, "fp32": true, "bf16": true, "int8": true, "int4": true,
	"p50": true, "p90": true, "p95": true, "p99": true, "qps": true, "tps": true,
	"v1": true, "v2": true, "v3": true, "v4": true,
	"e01": true, "e02": true, "e03": true, "e04": true, "e05": true, "e06": true,
	"m01": true, "m02": true, "s01": true, "s02": true, "t01": true, "t02": true, "f01": true,
	"pdf": true, "api": true, "http": true, "https": true, "json": true, "csv": true, "xlsx": true,
}

func isMetricOrCodeNoiseToken(word string) bool {
	if word == "" {
		return true
	}
	// Reject numeric-unit tokens like 80ms, 385ms, 24gb, 16gb, 100k, top10, top-30.
	if word[0] >= '0' && word[0] <= '9' {
		for _, suf := range []string{"ms", "gb", "mb", "kb", "tb", "hz", "fps", "bit"} {
			if strings.HasSuffix(word, suf) {
				return true
			}
		}
	}
	if len(word) == 3 && (word[0] == 'e' || word[0] == 'm' || word[0] == 's' || word[0] == 't' || word[0] == 'f' || word[0] == 'q') &&
		word[1] >= '0' && word[1] <= '9' && word[2] >= '0' && word[2] <= '9' {
		return true
	}
	if strings.HasPrefix(word, "top-") || strings.HasPrefix(word, "top") && len(word) <= 6 {
		rest := strings.TrimPrefix(strings.TrimPrefix(word, "top-"), "top")
		if rest != "" && rest[0] >= '0' && rest[0] <= '9' {
			return true
		}
	}
	return false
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
			if hasAlpha && len(word) >= 3 && !englishStopwords[word] && !academicNoiseWords[word] && !isMetricOrCodeNoiseToken(word) && !seen[word] {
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

// Fetch concurrently queries enabled academic APIs, falling back gracefully for offline callers.
func (f *OnlineAcademicFetcher) Fetch(ctx context.Context, profile ProjectProfile) ([]RecommendationFixture, []string) {
	items, terms, _ := f.fetch(ctx, profile, false)
	return items, terms
}

// Discover performs a fresh search and distinguishes unavailable providers from a valid empty search.
func (f *OnlineAcademicFetcher) Discover(ctx context.Context, profile ProjectProfile) ([]RecommendationFixture, []string, error) {
	return f.fetch(ctx, profile, true)
}

func (f *OnlineAcademicFetcher) fetch(ctx context.Context, profile ProjectProfile, fresh bool) ([]RecommendationFixture, []string, error) {
	if f == nil || !f.cfg.Enabled() {
		return nil, nil, fmt.Errorf("no academic search providers enabled")
	}

	// Fast zero-cost path: extract English tokens & built-in Chinese->English academic concepts first.
	q := BuildAcademicQuery(profile, nil)
	// Fallback for niche pure-Chinese domains not covered by the static dictionary.
	translatorTried := false
	if q.SearchQuery == "" && f.cfg.QueryTranslator != nil {
		translatorTried = true
		extraTerms := f.cfg.QueryTranslator(ctx, profile)
		if len(extraTerms) > 0 {
			q = BuildAcademicQuery(profile, extraTerms)
		}
	}
	if q.SearchQuery == "" {
		if translatorTried {
			f.mu.Lock()
			f.lastDiags = []AcademicSourceDiagnostic{{
				Source: "query_translator",
				Status: "error",
				Error:  "检索词翻译未返回有效英文学术短语",
			}}
			f.mu.Unlock()
			return nil, q.EnglishTerms, fmt.Errorf("academic query translation failed")
		}
		return nil, q.EnglishTerms, nil
	}

	cacheKey := fmt.Sprintf("a=%t|s=%t|oa=%t|gh=%t|cd=%t|q=%s",
		f.cfg.EnableArXiv, f.cfg.EnableSemanticScholar, f.cfg.EnableOpenAlex, f.cfg.EnableGitHub, f.cfg.EnableCrossDomain,
		strings.ToLower(q.SearchQuery))
	now := f.cfg.Now()

	f.mu.RLock()
	if entry, ok := f.cache[cacheKey]; !fresh && ok && now.Before(entry.expiresAt) {
		itemsCopy := append([]RecommendationFixture(nil), entry.items...)
		termsCopy := append([]string(nil), entry.terms...)
		f.mu.RUnlock()
		return itemsCopy, termsCopy, nil
	}
	f.mu.RUnlock()

	reqCtx, cancel := context.WithTimeout(ctx, f.cfg.Timeout)
	defer cancel()

	var (
		wg          sync.WaitGroup
		diagMu      sync.Mutex
		diags       []AcademicSourceDiagnostic
		arxiv       []RecommendationFixture
		arxivCross  []RecommendationFixture
		s2Items     []RecommendationFixture
		openAlexRes []RecommendationFixture
		githubRes   []RecommendationFixture
		succeeded   atomic.Bool
	)
	recordDiag := func(source string, started time.Time, count int, err error) {
		status := "ok"
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
			lower := strings.ToLower(errMsg)
			switch {
			case strings.Contains(lower, "429") || strings.Contains(lower, "rate") || strings.Contains(lower, "403"):
				status = "rate_limited"
			case errors.Is(err, context.DeadlineExceeded) || strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline"):
				status = "timeout"
			default:
				status = "error"
			}
		}
		diagMu.Lock()
		diags = append(diags, AcademicSourceDiagnostic{
			Source:    source,
			Status:    status,
			Count:     count,
			LatencyMS: time.Since(started).Milliseconds(),
			Error:     errMsg,
		})
		diagMu.Unlock()
	}

	if f.cfg.EnableArXiv {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := time.Now()
			res, err := f.fetchArXiv(reqCtx, q, now)
			recordDiag("arxiv", st, len(res), err)
			if err == nil {
				arxiv = res
				succeeded.Store(true)
			}
		}()
		if f.cfg.EnableCrossDomain {
			if crossExpr := recBuildCrossDomainArXivExpr(profile, q); crossExpr != "" {
				wg.Add(1)
				go func() {
					defer wg.Done()
					st := time.Now()
					res, err := f.queryArXivExpr(reqCtx, crossExpr, q, now)
					if err == nil {
						for i := range res {
							res[i].IsCrossDomain = true
							res[i].RecType = "similar"
						}
						if len(res) > 3 {
							res = res[:3]
						}
						arxivCross = res
						succeeded.Store(true)
					}
					recordDiag("arxiv_cross_domain", st, len(res), err)
				}()
			}
		}
	}
	if f.cfg.EnableSemanticScholar {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := time.Now()
			res, err := f.fetchSemanticScholar(reqCtx, q, now)
			recordDiag("semantic_scholar", st, len(res), err)
			if err == nil {
				s2Items = res
				succeeded.Store(true)
			}
		}()
	}
	if f.cfg.EnableOpenAlex {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := time.Now()
			res, err := f.fetchOpenAlex(reqCtx, q, now)
			recordDiag("openalex", st, len(res), err)
			if err == nil {
				openAlexRes = res
				succeeded.Store(true)
			}
		}()
	}
	if f.cfg.EnableGitHub {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := time.Now()
			res, err := f.fetchGitHubTutorials(reqCtx, q, now)
			recordDiag("github", st, len(res), err)
			if err == nil {
				githubRes = res
				succeeded.Store(true)
			}
		}()
	}
	wg.Wait()

	f.mu.Lock()
	f.lastDiags = append([]AcademicSourceDiagnostic(nil), diags...)
	f.mu.Unlock()

	// Prefer peer-reviewed metadata (Semantic Scholar, OpenAlex) over preprints (arXiv), then append GitHub tutorials.
	primaryPeers := append(append([]RecommendationFixture(nil), s2Items...), openAlexRes...)
	secondaryAll := append(append(append([]RecommendationFixture(nil), arxiv...), arxivCross...), githubRes...)
	merged := deduplicateOnlineFixtures(primaryPeers, secondaryAll)
	expanded := buildUniqueExpandedTerms(q.Phrases, q.EnglishTerms)
	if !succeeded.Load() {
		return nil, expanded, fmt.Errorf("all academic search providers failed")
	}
	if len(merged) > 0 {
		f.putCache(cacheKey, onlineCacheEntry{
			expiresAt: now.Add(f.cfg.CacheTTL),
			items:     merged,
			terms:     expanded,
		}, now)
	}
	return merged, expanded, nil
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

type openAlexSearchResponse struct {
	Results []openAlexWork `json:"results"`
}

type openAlexWork struct {
	ID                    string           `json:"id"`
	DOI                   string           `json:"doi"`
	Title                 string           `json:"title"`
	PublicationYear       int              `json:"publication_year"`
	PublicationDate       string           `json:"publication_date"`
	CitedByCount          int              `json:"cited_by_count"`
	PrimaryLocation       *openAlexLoc     `json:"primary_location"`
	PrimaryTopic          *openAlexTopic   `json:"primary_topic"`
	AbstractInvertedIndex map[string][]int `json:"abstract_inverted_index"`
}

type openAlexLoc struct {
	LandingPageURL string          `json:"landing_page_url"`
	Source         *openAlexSource `json:"source"`
}

type openAlexSource struct {
	DisplayName string `json:"display_name"`
}

type openAlexTopic struct {
	DisplayName string         `json:"display_name"`
	Field       *openAlexField `json:"field"`
}

type openAlexField struct {
	DisplayName string `json:"display_name"`
}

func (f *OnlineAcademicFetcher) fetchOpenAlex(ctx context.Context, q AcademicQuery, now time.Time) ([]RecommendationFixture, error) {
	if q.SearchQuery == "" {
		return nil, nil
	}
	u, err := url.Parse(f.cfg.OpenAlexBaseURL)
	if err != nil {
		return nil, err
	}
	params := u.Query()
	params.Set("search", q.SearchQuery)
	params.Set("per-page", strconv.Itoa(f.cfg.MaxPerSource))
	params.Set("sort", "relevance_score:desc")
	params.Set("select", "id,doi,title,publication_year,publication_date,cited_by_count,primary_location,primary_topic,abstract_inverted_index")
	if f.cfg.OpenAlexMailto != "" {
		params.Set("mailto", f.cfg.OpenAlexMailto)
	}
	u.RawQuery = params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", academicUserAgent)
	req.Header.Set("Accept", "application/json")
	if f.cfg.OpenAlexAPIKey != "" {
		req.Header.Set("Authorization", "Bearer "+f.cfg.OpenAlexAPIKey)
	}

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("openalex status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	var parsed openAlexSearchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}

	out := make([]RecommendationFixture, 0, len(parsed.Results))
	for _, w := range parsed.Results {
		title := cleanSpaces(w.Title)
		if title == "" {
			continue
		}
		shortID := recExtractOpenAlexID(w.ID)
		if shortID == "" {
			shortID = normalizeTitleKey(title)
		}
		pubDate := normalizePubDate(w.PublicationDate)
		if pubDate == "" && w.PublicationYear > 1900 {
			pubDate = strconv.Itoa(w.PublicationYear)
		}

		venue := "OpenAlex"
		isPreprint := false
		if w.PrimaryLocation != nil && w.PrimaryLocation.Source != nil {
			if name := cleanSpaces(w.PrimaryLocation.Source.DisplayName); name != "" {
				venue = clipOnlineRunes(name, 48)
				if strings.Contains(strings.ToLower(venue), "arxiv") || strings.Contains(strings.ToLower(venue), "preprint") {
					isPreprint = true
				}
			}
		}

		sourceURL := recResolveOpenAlexURL(w)
		rawAbstract := clipOnlineRunes(recReconstructOpenAlexAbstract(w.AbstractInvertedIndex, 120), 360)
		summary := ""
		if rawAbstract != "" {
			summary = "论文摘要：" + rawAbstract
		}
		recType := classifyOnlineRecType(pubDate, isPreprint, now)

		fieldName := ""
		topicName := ""
		if w.PrimaryTopic != nil {
			topicName = cleanSpaces(w.PrimaryTopic.DisplayName)
			if w.PrimaryTopic.Field != nil {
				fieldName = cleanSpaces(w.PrimaryTopic.Field.DisplayName)
			}
		}
		domainLabel := fieldName
		if domainLabel == "" {
			domainLabel = topicName
		}
		if domainLabel == "" {
			domainLabel = "OpenAlex 学术文献"
		}
		domainGroup := recOpenAlexDomainGroup(fieldName, topicName)

		matched := matchedPaperPhrases(title, rawAbstract, q.Phrases)
		tags := make([]string, 0, 5)
		if topicName != "" {
			tags = append(tags, topicName)
		}
		if fieldName != "" && fieldName != topicName && len(tags) < 3 {
			tags = append(tags, fieldName)
		}
		for _, p := range matched {
			if len(tags) < 5 {
				tags = append(tags, p)
			}
		}

		citeNote := ""
		if w.CitedByCount > 0 {
			citeNote = fmt.Sprintf("，引用 %d 次", w.CitedByCount)
		}
		reason := fmt.Sprintf("来自 OpenAlex 全学科实库（%s%s）：%s", venue, citeNote, abstractLeadSentence(rawAbstract, 90))
		if rawAbstract == "" {
			reason = fmt.Sprintf("来自 OpenAlex 全学科实库（%s%s），适合作为当前课题前沿或跨领域对照文献。", venue, citeNote)
		}

		out = append(out, RecommendationFixture{
			Key:           "openalex:" + shortID,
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

func recExtractOpenAlexID(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.LastIndex(s, "/"); idx >= 0 && idx+1 < len(s) {
		return s[idx+1:]
	}
	return s
}

func recResolveOpenAlexURL(w openAlexWork) string {
	if doi := strings.TrimSpace(w.DOI); strings.HasPrefix(doi, "https://") || strings.HasPrefix(doi, "http://") {
		return doi
	}
	if w.PrimaryLocation != nil {
		if lp := strings.TrimSpace(w.PrimaryLocation.LandingPageURL); strings.HasPrefix(lp, "https://") || strings.HasPrefix(lp, "http://") {
			return lp
		}
	}
	if id := strings.TrimSpace(w.ID); strings.HasPrefix(id, "https://") || strings.HasPrefix(id, "http://") {
		return id
	}
	return ""
}

func recReconstructOpenAlexAbstract(inv map[string][]int, maxWords int) string {
	if len(inv) == 0 || maxWords <= 0 {
		return ""
	}
	maxPos := -1
	for _, positions := range inv {
		for _, pos := range positions {
			if pos >= 0 && pos < maxWords && pos > maxPos {
				maxPos = pos
			}
		}
	}
	if maxPos < 0 {
		return ""
	}
	words := make([]string, maxPos+1)
	for word, positions := range inv {
		for _, pos := range positions {
			if pos >= 0 && pos <= maxPos && words[pos] == "" {
				words[pos] = word
			}
		}
	}
	var b strings.Builder
	for _, w := range words {
		if w == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(w)
	}
	return cleanSpaces(b.String())
}

func recOpenAlexDomainGroup(fieldName, topicName string) string {
	text := strings.ToLower(fieldName + " " + topicName)
	switch {
	case strings.Contains(text, "medicine") || strings.Contains(text, "biochemistry") || strings.Contains(text, "biology") || strings.Contains(text, "health"):
		return "biomedical_qa"
	case strings.Contains(text, "wireless") || strings.Contains(text, "telecommunication") || strings.Contains(text, "signal"):
		return "wireless_comm"
	case strings.Contains(text, "computer vision") || strings.Contains(text, "image"):
		return "vision"
	case strings.Contains(text, "natural language") || strings.Contains(text, "information retrieval"):
		return "nlp"
	case strings.Contains(text, "software") || strings.Contains(text, "programming"):
		return "software_eng"
	case strings.Contains(text, "materials") || strings.Contains(text, "physics") || strings.Contains(text, "engineering") || strings.Contains(text, "economics"):
		return "oa_" + strings.ReplaceAll(strings.ToLower(strings.Fields(text)[0]), ",", "")
	default:
		return ""
	}
}

type githubSearchResponse struct {
	Items []githubRepoItem `json:"items"`
}

type githubRepoItem struct {
	FullName        string   `json:"full_name"`
	HTMLURL         string   `json:"html_url"`
	Description     string   `json:"description"`
	StargazersCount int      `json:"stargazers_count"`
	Language        string   `json:"language"`
	PushedAt        string   `json:"pushed_at"`
	Topics          []string `json:"topics"`
}

func (f *OnlineAcademicFetcher) fetchGitHubTutorials(ctx context.Context, q AcademicQuery, _ time.Time) ([]RecommendationFixture, error) {
	if len(q.Phrases) == 0 {
		return nil, nil
	}
	primary := cleanSpaces(q.Phrases[0])
	if primary == "" {
		return nil, nil
	}
	strictExpr := fmt.Sprintf(`"%s" (tutorial OR guide OR course OR awesome OR plotting OR benchmark) stars:>50 archived:false`, primary)
	items, err := f.queryGitHubExpr(ctx, strictExpr, q)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		broadExpr := fmt.Sprintf(`"%s" stars:>20 archived:false`, primary)
		if fb, ferr := f.queryGitHubExpr(ctx, broadExpr, q); ferr == nil {
			return fb, nil
		}
	}
	return items, nil
}

func (f *OnlineAcademicFetcher) queryGitHubExpr(ctx context.Context, expr string, q AcademicQuery) ([]RecommendationFixture, error) {
	u, err := url.Parse(f.cfg.GitHubBaseURL)
	if err != nil {
		return nil, err
	}
	limit := f.cfg.MaxPerSource
	if limit > 4 {
		limit = 4
	}
	params := u.Query()
	params.Set("q", expr)
	params.Set("sort", "stars")
	params.Set("order", "desc")
	params.Set("per_page", strconv.Itoa(limit))
	u.RawQuery = params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", academicUserAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	if f.cfg.GitHubToken != "" {
		req.Header.Set("Authorization", "Bearer "+f.cfg.GitHubToken)
	}

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github search status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	var parsed githubSearchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}

	out := make([]RecommendationFixture, 0, len(parsed.Items))
	for _, repo := range parsed.Items {
		name := cleanSpaces(repo.FullName)
		htmlURL := strings.TrimSpace(repo.HTMLURL)
		if name == "" || (!strings.HasPrefix(htmlURL, "https://") && !strings.HasPrefix(htmlURL, "http://")) {
			continue
		}
		desc := clipOnlineRunes(cleanSpaces(repo.Description), 300)
		starStr := recFormatStarCount(repo.StargazersCount)
		venue := "GitHub"
		if starStr != "" {
			venue = "GitHub · ★" + starStr
		}
		pubDate := normalizePubDate(repo.PushedAt)
		domainLabel := "GitHub 开源教程与代码"
		if lang := cleanSpaces(repo.Language); lang != "" {
			domainLabel = "GitHub · " + lang + " 教程"
		}

		summary := "开源教程概要：" + desc
		if desc == "" {
			summary = "开源教程概要：GitHub 高星实战教程与可运行代码仓库，适合参考工程实现与实验复现。"
		}

		tags := make([]string, 0, 5)
		if lang := cleanSpaces(repo.Language); lang != "" {
			tags = append(tags, lang)
		}
		for _, tp := range repo.Topics {
			tp = cleanSpaces(tp)
			if tp != "" && len(tags) < 5 {
				tags = append(tags, tp)
			}
		}
		if len(tags) == 0 {
			tags = append(tags, "GitHub", "开源教程")
		}

		metaParts := make([]string, 0, 2)
		if starStr != "" {
			metaParts = append(metaParts, "★"+starStr)
		}
		if lang := cleanSpaces(repo.Language); lang != "" {
			metaParts = append(metaParts, lang)
		}
		metaNote := strings.Join(metaParts, "，")
		if metaNote != "" {
			metaNote = "（" + metaNote + "）"
		}
		reason := fmt.Sprintf("来自 GitHub 真实开源教程仓库%s：%s", metaNote, abstractLeadSentence(desc, 90))
		if desc == "" {
			reason = fmt.Sprintf("来自 GitHub 真实开源教程仓库%s，包含可复现实现与实操示例。", metaNote)
		}

		out = append(out, RecommendationFixture{
			Key:           "gh:" + name,
			DomainGroup:   "skill",
			DomainLabel:   domainLabel,
			Domains:       append([]string{"通用"}, q.Phrases...),
			Tags:          tags,
			RecType:       "skill",
			Title:         name,
			SourceVenue:   venue,
			PubDate:       pubDate,
			SourceURL:     htmlURL,
			Summary:       summary,
			SolvesGaps:    desc,
			DefaultReason: reason,
			DefaultTask:   "技术学习",
		})
	}
	return out, nil
}

func recFormatStarCount(stars int) string {
	if stars <= 0 {
		return ""
	}
	if stars >= 1000 {
		tenths := (stars + 50) / 100
		return fmt.Sprintf("%d.%dk", tenths/10, tenths%10)
	}
	return strconv.Itoa(stars)
}
