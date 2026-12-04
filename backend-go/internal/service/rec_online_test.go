package service

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"researchai/internal/model"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func makeHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestBuildAcademicQueryChineseAndEnglish(t *testing.T) {
	profile := ProjectProfile{
		Name:             "基于检索增强与知识图谱的多步推理问答",
		Field:            "自然语言处理 / RAG",
		ResearchQuestion: "如何降低 LLM 在 E02 任务中的幻觉与 RTX 3060 显存占用？",
	}
	q := BuildAcademicQuery(profile, nil)
	if q.SearchQuery == "" {
		t.Fatalf("expected non-empty academic search query")
	}
	lower := strings.ToLower(q.SearchQuery)
	if !strings.Contains(lower, "retrieval augmented generation") {
		t.Fatalf("expected mapped RAG concept in query, got %q", q.SearchQuery)
	}
	if !strings.Contains(lower, "knowledge graph") {
		t.Fatalf("expected mapped knowledge graph concept in query, got %q", q.SearchQuery)
	}
	if strings.Contains(lower, "rtx") || strings.Contains(lower, "e02") {
		t.Fatalf("noise tokens should be excluded from query, got %q", q.SearchQuery)
	}
	if len(q.EnglishTerms) < 4 {
		t.Fatalf("expected expanded English terms for cross-lingual ranking, got %v", q.EnglishTerms)
	}
}

func TestOnlineAcademicConfigFromEnv(t *testing.T) {
	t.Setenv("REC_ONLINE_SOURCES", "")
	if cfg := OnlineAcademicConfigFromEnv(); cfg.Enabled() {
		t.Fatalf("expected online fetching disabled by default when REC_ONLINE_SOURCES is unset")
	}

	t.Setenv("REC_ONLINE_SOURCES", "arxiv,s2")
	t.Setenv("REC_ONLINE_TIMEOUT_SECONDS", "8")
	t.Setenv("REC_ONLINE_MAX_RESULTS", "5")
	t.Setenv("S2_API_KEY", "test-key-123")
	cfg := OnlineAcademicConfigFromEnv()
	if !cfg.EnableArXiv || !cfg.EnableSemanticScholar {
		t.Fatalf("expected both arxiv and s2 enabled, got %+v", cfg)
	}
	if cfg.Timeout != 8*time.Second || cfg.MaxPerSource != 5 || cfg.S2APIKey != "test-key-123" {
		t.Fatalf("unexpected env parsed config: %+v", cfg)
	}

	t.Setenv("REC_ONLINE_SOURCES", "all")
	t.Setenv("OPENALEX_API_KEY", "oa-test-key")
	t.Setenv("GITHUB_TOKEN", "gh-test-token")
	cfgAll := OnlineAcademicConfigFromEnv()
	if !cfgAll.EnableArXiv || !cfgAll.EnableSemanticScholar || !cfgAll.EnableOpenAlex || !cfgAll.EnableGitHub {
		t.Fatalf("expected REC_ONLINE_SOURCES=all to enable all 4 sources, got %+v", cfgAll)
	}
	if cfgAll.OpenAlexAPIKey != "oa-test-key" || cfgAll.GitHubToken != "gh-test-token" {
		t.Fatalf("expected OpenAlexAPIKey and GitHubToken to be parsed, got %+v", cfgAll)
	}

	t.Setenv("REC_ONLINE_SOURCES", "off")
	if cfg := OnlineAcademicConfigFromEnv(); cfg.Enabled() {
		t.Fatalf("expected REC_ONLINE_SOURCES=off to disable fetching")
	}
}

func TestOnlineAcademicFetcherOpenAlexAndGitHub(t *testing.T) {
	const sampleOpenAlexJSON = `{
  "results": [
    {
      "id": "https://openalex.org/W4391234567",
      "doi": "https://doi.org/10.1038/s41591-025-00001-x",
      "title": "Clinical Retrieval-Augmented Generation for Evidence-Based Diagnosis",
      "publication_year": 2025,
      "publication_date": "2025-04-15",
      "cited_by_count": 42,
      "primary_location": {
        "landing_page_url": "https://example.org/clinical-rag",
        "source": { "display_name": "Nature Medicine" }
      },
      "primary_topic": {
        "display_name": "Clinical Decision Support",
        "field": { "display_name": "Medicine" }
      },
      "abstract_inverted_index": {
        "We": [0],
        "evaluate": [1],
        "retrieval": [2],
        "augmented": [3],
        "generation": [4],
        "with": [5],
        "reranking": [6],
        "to": [7],
        "reduce": [8],
        "clinical": [9],
        "hallucination.": [10]
      }
    }
  ]
}`

	const sampleGitHubJSON = `{
  "items": [
    {
      "full_name": "NirDiamant/RAG_Techniques",
      "html_url": "https://github.com/NirDiamant/RAG_Techniques",
      "description": "Hands-on tutorials for retrieval augmented generation, hybrid reranking, and evaluation plotting.",
      "stargazers_count": 12450,
      "language": "Jupyter Notebook",
      "pushed_at": "2026-02-18T12:00:00Z",
      "topics": ["rag", "tutorial", "reranking"]
    }
  ]
}`

	var sawOAToken atomic.Bool
	var sawGHToken atomic.Bool
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case strings.Contains(req.URL.Host, "openalex.mock"):
				if req.Header.Get("Authorization") == "Bearer oa-demo-key" {
					sawOAToken.Store(true)
				}
				return makeHTTPResponse(http.StatusOK, sampleOpenAlexJSON), nil
			case strings.Contains(req.URL.Host, "github.mock"):
				if req.Header.Get("Authorization") == "Bearer gh-demo-token" {
					sawGHToken.Store(true)
				}
				return makeHTTPResponse(http.StatusOK, sampleGitHubJSON), nil
			default:
				return makeHTTPResponse(http.StatusNotFound, ""), nil
			}
		}),
	}

	fetcher := NewOnlineAcademicFetcher(OnlineAcademicConfig{
		EnableOpenAlex:  true,
		EnableGitHub:    true,
		OpenAlexBaseURL: "https://openalex.mock/works",
		GitHubBaseURL:   "https://github.mock/search/repositories",
		OpenAlexAPIKey:  "oa-demo-key",
		GitHubToken:     "gh-demo-token",
		MaxPerSource:    4,
		Timeout:         2 * time.Second,
		Now:             func() time.Time { return time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC) },
		HTTPClient:      client,
	})

	profile := ProjectProfile{
		Name:             "面向检索增强与重排序的低延迟问答系统",
		Field:            "自然语言处理 / RAG",
		ResearchQuestion: "降低幻觉与推理耗时",
	}

	items, expanded := fetcher.Fetch(context.Background(), profile)
	if !sawOAToken.Load() {
		t.Fatalf("expected Authorization Bearer token header for OpenAlex API")
	}
	if !sawGHToken.Load() {
		t.Fatalf("expected Authorization Bearer token header for GitHub API")
	}
	if len(items) != 2 {
		t.Fatalf("expected 1 OpenAlex work + 1 GitHub tutorial repo, got %d: %+v", len(items), items)
	}

	byKey := map[string]RecommendationFixture{}
	for _, it := range items {
		byKey[it.Key] = it
	}
	oa, ok := byKey["openalex:W4391234567"]
	if !ok {
		t.Fatalf("missing OpenAlex entry: %+v", items)
	}
	if oa.SourceURL != "https://doi.org/10.1038/s41591-025-00001-x" || oa.SourceVenue != "Nature Medicine" || oa.DomainGroup != "biomedical_qa" {
		t.Fatalf("unexpected OpenAlex metadata: %+v", oa)
	}
	if !strings.Contains(oa.Summary, "We evaluate retrieval augmented generation with reranking to reduce clinical hallucination.") {
		t.Fatalf("expected reconstructed OpenAlex abstract, got %q", oa.Summary)
	}

	gh, ok := byKey["gh:NirDiamant/RAG_Techniques"]
	if !ok {
		t.Fatalf("missing GitHub tutorial entry: %+v", items)
	}
	if gh.RecType != "skill" || gh.SourceURL != "https://github.com/NirDiamant/RAG_Techniques" || gh.SourceVenue != "GitHub · ★12.5k" {
		t.Fatalf("unexpected GitHub tutorial metadata: %+v", gh)
	}

	// Verify lossless stable ID URL decoding for both OpenAlex and GitHub entries across restarts.
	oaID := recBuildStableID("proj-a", oa.Key)
	if got := recDecodeSourceURLFromID(oaID); got != "https://openalex.org/W4391234567" {
		t.Fatalf("unexpected decoded OpenAlex URL: %q (id=%s)", got, oaID)
	}
	ghID := recBuildStableID("proj-a", gh.Key)
	if got := recDecodeSourceURLFromID(ghID); got != "https://github.com/NirDiamant/RAG_Techniques" {
		t.Fatalf("unexpected decoded GitHub URL: %q (id=%s)", got, ghID)
	}

	// Verify both OpenAlex cross-domain work and GitHub tutorial enter the 6-card sharing feed cleanly.
	profile.ExpandedTerms = expanded
	svc := RecommendationService{FixtureDir: filepath.Join("..", "..", "..", "contracts", "fixtures", "recommendations")}
	merged := MergeCandidateFixtures(svc.loadFixtures(), items)
	ranked := RankRecommendations(profile, merged, 6, time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))
	if len(ranked) != 6 {
		t.Fatalf("expected 6 sharing feed cards, got %d", len(ranked))
	}
	var gotOA, gotGH bool
	for _, r := range ranked {
		if r.Fixture.Key == oa.Key {
			gotOA = true
			if !r.IsCrossDomain {
				t.Fatalf("expected OpenAlex clinical RAG paper to be tagged as cross-domain transfer for NLP project")
			}
		}
		if r.Fixture.Key == gh.Key {
			gotGH = true
		}
	}
	if !gotOA || !gotGH {
		t.Fatalf("expected both OpenAlex paper (got=%v) and GitHub tutorial (got=%v) in top-6 sharing feed: %+v", gotOA, gotGH, ranked)
	}
}

func TestOnlineAcademicFetcherArXivAndS2MergeAndCache(t *testing.T) {
	const sampleArXivXML = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:arxiv="http://arxiv.org/schemas/atom">
  <entry>
    <id>http://arxiv.org/abs/2602.11111v2</id>
    <published>2026-02-14T10:00:00Z</published>
    <title>Adaptive Multi-Hop Retrieval Augmented
      Generation with Knowledge Graphs</title>
    <summary>We propose an adaptive retrieval augmented generation pipeline guided by knowledge graph paths that improves multi-hop reasoning accuracy while reducing hallucination.</summary>
    <arxiv:primary_category term="cs.CL"/>
  </entry>
  <entry>
    <id>http://arxiv.org/abs/2601.22222v1</id>
    <published>2026-01-08T08:00:00Z</published>
    <title>Fast Listwise Reranking for RAG Pipelines</title>
    <summary>A compact listwise reranking architecture that cuts inference latency on retrieval augmented generation benchmarks.</summary>
    <arxiv:primary_category term="cs.IR"/>
    <arxiv:journal_ref>SIGIR 2026</arxiv:journal_ref>
  </entry>
</feed>`

	const sampleS2JSON = `{
  "total": 2,
  "data": [
    {
      "paperId": "s2-dup-001",
      "title": "Adaptive Multi-Hop Retrieval Augmented Generation with Knowledge Graphs",
      "venue": "ACL",
      "year": 2026,
      "publicationDate": "2026-02-20",
      "abstract": "",
      "citationCount": 68,
      "fieldsOfStudy": ["Computer Science"],
      "externalIds": {"ArXiv": "2602.11111"}
    },
    {
      "paperId": "s2-old-002",
      "title": "Empirical Study of Hallucination Detection in Multi-Hop QA",
      "venue": "EMNLP",
      "year": 2023,
      "publicationDate": "2023-12-01",
      "abstract": "Systematic comparison of hallucination verification metrics across multi-hop question answering datasets.",
      "citationCount": 215,
      "fieldsOfStudy": ["Computer Science", "Linguistics"]
    }
  ]
}`

	var arxivCalls atomic.Int32
	var s2Calls atomic.Int32
	var sawS2APIKey atomic.Bool

	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case strings.Contains(req.URL.Host, "arxiv.mock"):
				arxivCalls.Add(1)
				return makeHTTPResponse(http.StatusOK, sampleArXivXML), nil
			case strings.Contains(req.URL.Host, "s2.mock"):
				s2Calls.Add(1)
				if req.Header.Get("x-api-key") == "demo-s2-key" {
					sawS2APIKey.Store(true)
				}
				return makeHTTPResponse(http.StatusOK, sampleS2JSON), nil
			default:
				return makeHTTPResponse(http.StatusNotFound, ""), nil
			}
		}),
	}

	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	fetcher := NewOnlineAcademicFetcher(OnlineAcademicConfig{
		EnableArXiv:           true,
		EnableSemanticScholar: true,
		ArXivBaseURL:          "https://arxiv.mock/api/query",
		S2BaseURL:             "https://s2.mock/graph/v1/paper/search",
		S2APIKey:              "demo-s2-key",
		MaxPerSource:          5,
		Timeout:               2 * time.Second,
		CacheTTL:              10 * time.Minute,
		Now:                   func() time.Time { return now },
		HTTPClient:            client,
	})

	profile := ProjectProfile{
		Name:             "面向检索增强与知识图谱的多步推理",
		Field:            "自然语言处理",
		ResearchQuestion: "降低多跳问答幻觉",
	}

	items, expanded := fetcher.Fetch(context.Background(), profile)
	if !sawS2APIKey.Load() {
		t.Fatalf("expected x-api-key header to be sent to Semantic Scholar")
	}
	if len(expanded) == 0 {
		t.Fatalf("expected expanded bilingual terms")
	}
	// 2 from arXiv + 2 from S2 with 1 duplicate title -> exactly 3 unique real papers.
	if len(items) != 3 {
		t.Fatalf("expected 3 deduplicated online papers, got %d: %+v", len(items), items)
	}

	byTitle := map[string]RecommendationFixture{}
	for _, it := range items {
		byTitle[it.Title] = it
	}
	dup, ok := byTitle["Adaptive Multi-Hop Retrieval Augmented Generation with Knowledge Graphs"]
	if !ok {
		t.Fatalf("expected deduplicated Adaptive Multi-Hop paper with collapsed whitespace title")
	}
	if dup.SourceVenue != "ACL" {
		t.Fatalf("expected S2 peer-reviewed venue ACL to take precedence over arXiv, got %q", dup.SourceVenue)
	}
	if dup.Summary == "" {
		t.Fatalf("expected missing S2 abstract to be backfilled from arXiv duplicate")
	}
	if dup.RecType != "frontier" {
		t.Fatalf("expected 2026 paper to be classified as frontier, got %q", dup.RecType)
	}

	older, ok := byTitle["Empirical Study of Hallucination Detection in Multi-Hop QA"]
	if !ok || older.RecType != "similar" || older.PubDate != "2023-12" {
		t.Fatalf("expected 2023 EMNLP paper to be classified as similar with normalized date, got %+v", older)
	}

	fast, ok := byTitle["Fast Listwise Reranking for RAG Pipelines"]
	if !ok || fast.SourceVenue != "SIGIR 2026" || fast.Key != "arxiv:2601.22222" {
		t.Fatalf("expected arXiv journal_ref and version-stripped key, got %+v", fast)
	}

	// Second call with same profile hits in-memory TTL cache without any external HTTP requests.
	items2, _ := fetcher.Fetch(context.Background(), profile)
	if len(items2) != 3 || arxivCalls.Load() != 1 || s2Calls.Load() != 1 {
		t.Fatalf("expected TTL cache hit (arxiv=%d, s2=%d, items=%d)", arxivCalls.Load(), s2Calls.Load(), len(items2))
	}
}

func TestOnlineAcademicFetcherGracefulFallbackOn429AndTranslator(t *testing.T) {
	const sampleArXivXML = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:arxiv="http://arxiv.org/schemas/atom">
  <entry>
    <id>http://arxiv.org/abs/2605.33333v1</id>
    <published>2026-05-01T00:00:00Z</published>
    <title>Seismic Performance of Traditional Timber Mortise-Tenon Joints</title>
    <summary>Experimental study of mortise-tenon timber frame seismic resistance under cyclic loading.</summary>
    <arxiv:primary_category term="physics.class-ph"/>
  </entry>
</feed>`

	var translatorCalled atomic.Bool
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.Contains(req.URL.Host, "s2.mock") {
				return makeHTTPResponse(http.StatusTooManyRequests, `{"message":"rate limited"}`), nil
			}
			return makeHTTPResponse(http.StatusOK, sampleArXivXML), nil
		}),
	}

	fetcher := NewOnlineAcademicFetcher(OnlineAcademicConfig{
		EnableArXiv:           true,
		EnableSemanticScholar: true,
		ArXivBaseURL:          "https://arxiv.mock/api/query",
		S2BaseURL:             "https://s2.mock/graph/v1/paper/search",
		Timeout:               2 * time.Second,
		Now:                   func() time.Time { return time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC) },
		HTTPClient:            client,
		QueryTranslator: func(ctx context.Context, profile ProjectProfile) []string {
			translatorCalled.Store(true)
			return []string{"timber mortise-tenon", "seismic performance"}
		},
	})

	// Pure niche Chinese topic not in static dictionary should trigger QueryTranslator fallback.
	nicheProfile := ProjectProfile{
		Name:             "古建筑木结构榫卯节点抗震力学特性",
		Field:            "结构工程",
		ResearchQuestion: "往复荷载下木构榫卯退化规律",
	}

	items, expanded := fetcher.Fetch(context.Background(), nicheProfile)
	if !translatorCalled.Load() {
		t.Fatalf("expected QueryTranslator fallback to run for niche Chinese domain")
	}
	if len(items) != 1 || items[0].Key != "arxiv:2605.33333" {
		t.Fatalf("expected arXiv result to survive S2 429 rate-limit, got %+v", items)
	}
	if len(expanded) == 0 {
		t.Fatalf("expected expanded translated phrases")
	}
}

func TestRecommendationServiceWithOnlineFetcherEndToEnd(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rec_online.db")
	db, err := model.Open("sqlite", dbPath, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, e := db.DB(); e == nil {
			_ = sqlDB.Close()
		}
	})
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := model.Seed(db, "demo"); err != nil {
		t.Fatal(err)
	}

	// Create a brand-new Chinese quantum-computing project outside local catalog domains.
	var seedProj model.Project
	if err := db.Where("id=?", "proj-a").Take(&seedProj).Error; err != nil {
		t.Fatal(err)
	}
	const projID = "proj-online-test"
	if err := db.Create(&model.Project{
		ID:               projID,
		Name:             "面向检索增强与知识图谱的多步问答优化",
		Field:            "自然语言处理 / RAG",
		ResearchQuestion: "如何利用知识图谱降低多步推理中的幻觉并加速重排序？",
		GPUSpec:          "RTX 3060 6GB",
		CareerGoal:       "发表学术论文",
		StudentID:        seedProj.StudentID,
		MentorID:         seedProj.MentorID,
	}).Error; err != nil {
		t.Fatal(err)
	}

	const sampleArXivXML = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:arxiv="http://arxiv.org/schemas/atom">
  <entry>
    <id>http://arxiv.org/abs/2611.99999v1</id>
    <published>2026-11-10T00:00:00Z</published>
    <title>Graph-Guided Multi-Hop Retrieval Augmented Generation with Zero Hallucination</title>
    <summary>We combine knowledge graph traversal with retrieval augmented generation and fast reranking to dramatically reduce hallucination in multi-hop reasoning tasks.</summary>
    <arxiv:primary_category term="cs.CL"/>
  </entry>
</feed>`

	fetcher := NewOnlineAcademicFetcher(OnlineAcademicConfig{
		EnableArXiv:  true,
		ArXivBaseURL: "https://arxiv.mock/api/query",
		Timeout:      2 * time.Second,
		Now:          func() time.Time { return time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC) },
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				return makeHTTPResponse(http.StatusOK, sampleArXivXML), nil
			}),
		},
	})

	svc := RecommendationService{
		DB:            db,
		FixtureDir:    filepath.Join("..", "..", "..", "contracts", "fixtures", "recommendations"),
		OnlineFetcher: fetcher,
	}

	items, err := svc.List(context.Background(), projID)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(items) != 6 {
		t.Fatalf("expected 6 sharing-portal recommendations, got %d", len(items))
	}

	var onlineItem *RecommendationView
	hasCrossDomain := false
	hasTutorial := false
	for i := range items {
		if !strings.HasPrefix(items[i].SourceURL, "https://") {
			t.Fatalf("expected every real-source item to include verified https URL, got %+v", items[i])
		}
		if items[i].IsCrossDomain {
			hasCrossDomain = true
		}
		if items[i].ContentKind == "tutorial" {
			hasTutorial = true
		}
		if items[i].Title == "Graph-Guided Multi-Hop Retrieval Augmented Generation with Zero Hallucination" {
			onlineItem = &items[i]
		}
	}
	if onlineItem == nil {
		t.Fatalf("expected highly-relevant fresh arXiv paper to be selected into sharing feed, got %+v", items)
	}
	if onlineItem.SourceURL != "https://arxiv.org/abs/2611.99999" || !strings.Contains(onlineItem.Summary, "论文摘要：") {
		t.Fatalf("expected canonical arXiv URL and abstract summary, got %+v", *onlineItem)
	}
	if !hasCrossDomain || !hasTutorial {
		t.Fatalf("expected sharing feed to include both cross-domain transfer paper and official tutorial, got %+v", items)
	}
	if onlineItem.SourceVenue != "arXiv (cs.CL)" || onlineItem.PubDate != "2026-11" {
		t.Fatalf("expected verbatim arXiv venue and date, got %+v", *onlineItem)
	}

	// Verify adopting the online arXiv paper idempotently creates a real paper placeholder.
	adopted1, err := svc.Adopt(context.Background(), projID, onlineItem.ID, "literature")
	if err != nil || !adopted1.Adopted {
		t.Fatalf("Adopt failed: %v, view=%+v", err, adopted1)
	}
	adopted2, err := svc.Adopt(context.Background(), projID, onlineItem.ID, "literature")
	if err != nil || !adopted2.Adopted {
		t.Fatalf("second Adopt failed: %v", err)
	}

	var paperCount int64
	if err := db.Table("papers").Where("project_id=? AND title=?", projID, onlineItem.Title).Count(&paperCount).Error; err != nil {
		t.Fatal(err)
	}
	if paperCount != 1 {
		t.Fatalf("expected exactly 1 paper placeholder created idempotently, got %d", paperCount)
	}
}

func TestLiveOnlineAcademicFetch_Manual(t *testing.T) {
	if os.Getenv("RUN_LIVE_ACADEMIC_TEST") != "1" {
		t.Skip("set RUN_LIVE_ACADEMIC_TEST=1 to run live arXiv / Semantic Scholar probe")
	}
	cfg := OnlineAcademicConfigFromEnv()
	if !cfg.Enabled() {
		cfg.EnableArXiv = true
		cfg.EnableSemanticScholar = true
		cfg.EnableOpenAlex = true
		cfg.EnableGitHub = true
		cfg.EnableCrossDomain = true
	}
	if cfg.Timeout < 10*time.Second {
		cfg.Timeout = 10 * time.Second
	}
	fetcher := NewOnlineAcademicFetcher(cfg)
	profile := ProjectProfile{
		Name:             "面向检索增强与知识图谱的多步推理问答系统",
		Field:            "自然语言处理 / 大模型",
		ResearchQuestion: "如何降低长文本多步推理中的幻觉并优化重排序延迟？",
		ActiveTaskCodes:  []string{"E02"},
		ActiveTaskTexts:  []string{"重排序延迟与多步召回消融实验"},
	}

	online, expanded := fetcher.Fetch(context.Background(), profile)
	t.Logf("expanded terms: %v", expanded)
	t.Logf("fetched %d live unique items from arXiv / Semantic Scholar / OpenAlex / GitHub", len(online))
	for i, it := range online {
		t.Logf("  [online %d] key=%s | type=%s | date=%s | venue=%s | url=%s | title=%s", i+1, it.Key, it.RecType, it.PubDate, it.SourceVenue, it.SourceURL, it.Title)
	}
	if len(online) == 0 {
		t.Fatalf("expected at least 1 real item from live online APIs")
	}

	profile.ExpandedTerms = append(profile.ExpandedTerms, expanded...)
	svc := RecommendationService{FixtureDir: filepath.Join("..", "..", "..", "contracts", "fixtures", "recommendations")}
	combined := MergeCandidateFixtures(svc.loadFixtures(), online)
	ranked := RankRecommendations(profile, combined, 6, time.Now().UTC())
	t.Logf("Top-6 merged sharing feed (pool=%d):", len(combined))
	for i, r := range ranked {
		t.Logf("  [top %d] type=%s | cross=%v | score=%.3f | date=%s | venue=%s | url=%s | title=%s",
			i+1, r.Fixture.RecType, r.IsCrossDomain, r.FinalScore, r.Fixture.PubDate, r.Fixture.SourceVenue, r.Fixture.SourceURL, r.Fixture.Title)
	}

	// Second live check: out-of-catalog Chinese domain (Federated Learning + Diffusion Model).
	niche := ProjectProfile{
		Name:             "面向联邦学习的扩散模型隐私保护生成方法",
		Field:            "联邦学习 / 扩散模型",
		ResearchQuestion: "如何在非独立同分布数据下降低扩散模型联邦训练通信开销？",
	}
	nicheOnline, nicheExpanded := fetcher.Fetch(context.Background(), niche)
	t.Logf("out-of-catalog niche fetched %d live papers", len(nicheOnline))
	if len(nicheOnline) > 0 {
		niche.ExpandedTerms = append(niche.ExpandedTerms, nicheExpanded...)
		nicheCombined := MergeCandidateFixtures(svc.loadFixtures(), nicheOnline)
		nicheRanked := RankRecommendations(niche, nicheCombined, 3, time.Now().UTC())
		for i, r := range nicheRanked {
			t.Logf("  [niche top %d] type=%s | score=%.3f | date=%s | venue=%s | title=%s",
				i+1, r.Fixture.RecType, r.FinalScore, r.Fixture.PubDate, r.Fixture.SourceVenue, r.Fixture.Title)
		}
	}
}
