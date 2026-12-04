package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"researchai/internal/model"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RecommendationView matches frontend RecommendationItem (snake_case).
type RecommendationView struct {
	ID          string  `json:"id"`
	ProjectID   string  `json:"project_id"`
	RecType     string  `json:"rec_type"`
	Title       string  `json:"title"`
	SourceVenue string  `json:"source_venue"`
	PubDate     string  `json:"pub_date"`
	Reason      string  `json:"reason"`
	TargetTask  string  `json:"target_task"`
	AdoptTarget string  `json:"adopt_target"`
	ActionLabel string  `json:"action_label"`
	Adopted     bool    `json:"adopted"`
	AdoptedAt   *string `json:"adopted_at,omitempty"`
}

// RecommendationFixture represents a curated, real-source entry in contracts/fixtures/recommendations/*.json.
// Title, SourceVenue, and PubDate are strictly sourced from fixtures and never fabricated by models.
type RecommendationFixture struct {
	Key           string   `json:"key"`
	Domains       []string `json:"domains"`
	Tags          []string `json:"tags"`
	RecType       string   `json:"rec_type"`
	Title         string   `json:"title"`
	SourceVenue   string   `json:"source_venue"`
	PubDate       string   `json:"pub_date"`
	Summary       string   `json:"summary"`
	SolvesGaps    string   `json:"solves_gaps"`
	DefaultReason string   `json:"default_reason"`
	DefaultTask   string   `json:"default_task"`
}

// PaperPlaceholderCreator abstracts Member 3's PaperService.CreatePlaceholder so RecommendationService stays decoupled.
type PaperPlaceholderCreator interface {
	CreatePlaceholder(ctx context.Context, projectID string, rec model.Recommendation) (string, error)
}

// DefaultPaperPlaceholderCreator inserts an idempotent pending paper placeholder into papers.
type DefaultPaperPlaceholderCreator struct {
	DB *gorm.DB
}

func (c DefaultPaperPlaceholderCreator) CreatePlaceholder(ctx context.Context, projectID string, rec model.Recommendation) (string, error) {
	paperID := deterministicID("p-rec", projectID+":"+rec.ID)
	var existing int64
	if err := c.DB.WithContext(ctx).Table("papers").Where("project_id=? AND id=?", projectID, paperID).Count(&existing).Error; err != nil {
		return "", err
	}
	if existing == 1 {
		return paperID, nil
	}
	var count int64
	if err := c.DB.WithContext(ctx).Table("papers").
		Where("project_id=? AND parse_status NOT IN ('deleted','deleting')", projectID).
		Count(&count).Error; err != nil {
		return "", err
	}
	code := fmt.Sprintf("论文%c", 'A'+rune(count%26))
	if count >= 26 {
		code = fmt.Sprintf("论文R%d", count+1)
	}
	year := ""
	if rec.PubDate != nil && len(*rec.PubDate) >= 4 {
		year = (*rec.PubDate)[:4]
	}
	row := map[string]any{
		"id":           paperID,
		"project_id":   projectID,
		"code":         code,
		"title":        rec.Title,
		"authors":      "推荐加入（待上传原件）",
		"year":         year,
		"venue":        rec.SourceVenue,
		"category":     "推荐拓展",
		"dataset_info": "待上传 PDF 原件",
		"compute_info": "待确认",
		"focus":        rec.Reason,
		"limitation":   "待解析",
		"parse_status": "pending",
		"is_sample":    false,
	}
	if err := c.DB.WithContext(ctx).Table("papers").
		Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).
		Create(row).Error; err != nil {
		return "", err
	}
	return paperID, nil
}

// ErrAdoptInProgress is returned when a concurrent Adopt call arrives for a recommendation
// whose downstream literature/schedule creation is still running.
var ErrAdoptInProgress = errors.New("recommendation adoption is already in progress")

// AdoptGate tracks in-flight recommendation adoptions so processing and completed states
// stay strictly separated without writing adopted=TRUE before downstream calls succeed.
type AdoptGate struct {
	mu       sync.Mutex
	inFlight map[string]bool
}

// NewAdoptGate creates an isolated in-flight tracker for RecommendationService.
func NewAdoptGate() *AdoptGate {
	return &AdoptGate{inFlight: make(map[string]bool)}
}

// TryAcquire claims exclusive processing rights for key; returns false if already processing.
func (g *AdoptGate) TryAcquire(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.inFlight[key] {
		return false
	}
	g.inFlight[key] = true
	return true
}

// Release clears the processing state for key.
func (g *AdoptGate) Release(key string) {
	g.mu.Lock()
	delete(g.inFlight, key)
	g.mu.Unlock()
}

var defaultAdoptGate = NewAdoptGate()

// ReasonRanker optionally uses an LLM (light tier) to rank and tailor recommendation reasons
// without ever altering Title, SourceVenue, or PubDate.
type ReasonRanker func(ctx context.Context, projectID, projectSummary string, fixtures []RecommendationFixture) map[string]string

type RecommendationService struct {
	DB            *gorm.DB
	Schedule      ScheduleService
	Papers        PaperPlaceholderCreator
	FixtureDir    string
	RankReasons   ReasonRanker
	OnlineFetcher AcademicFetcher
	AdoptGate     *AdoptGate
}

func (s RecommendationService) gate() *AdoptGate {
	if s.AdoptGate != nil {
		return s.AdoptGate
	}
	return defaultAdoptGate
}

// AdoptTargetAndLabel maps rec_type to frontend adopt_target and action_label without altering SQL schema.
func AdoptTargetAndLabel(recType string) (string, string) {
	switch recType {
	case "frontier":
		return "literature", "加入文献库"
	case "similar":
		return "compare", "加入多篇对比"
	case "skill":
		return "schedule", "加入排期任务"
	default:
		return "literature", "加入课题"
	}
}

func toRecommendationView(r model.Recommendation) RecommendationView {
	target, label := AdoptTargetAndLabel(r.RecType)
	pubDate := ""
	if r.PubDate != nil {
		pubDate = *r.PubDate
	}
	return RecommendationView{
		ID:          r.ID,
		ProjectID:   r.ProjectID,
		RecType:     r.RecType,
		Title:       r.Title,
		SourceVenue: r.SourceVenue,
		PubDate:     pubDate,
		Reason:      r.Reason,
		TargetTask:  r.TargetTask,
		AdoptTarget: target,
		ActionLabel: label,
		Adopted:     r.Adopted,
		AdoptedAt:   r.AdoptedAt,
	}
}

// List returns project recommendations, populating from curated real-source fixtures if the project has none yet.
func (s RecommendationService) List(ctx context.Context, projectID string) ([]RecommendationView, error) {
	var rows []model.Recommendation
	if err := s.DB.WithContext(ctx).
		Table("recommendations").
		Where("project_id=?", projectID).
		Order("id").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		populated, err := s.populateFromFixtures(ctx, projectID)
		if err != nil {
			return nil, err
		}
		rows = populated
	}
	out := make([]RecommendationView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRecommendationView(r))
	}
	return out, nil
}

// Adopt idempotently marks a recommendation as adopted and triggers its downstream action at most once.
// Processing (in-flight) and completed (adopted=TRUE) states are strictly separated:
//   - DB adopted remains FALSE until downstream creation succeeds, so no concurrent caller can ever
//     observe adopted=TRUE prematurely and then have the state rolled back on downstream failure.
//   - Concurrent callers arriving while downstream is still running receive ErrAdoptInProgress (HTTP 409).
//   - Callers arriving after completion receive the idempotent adopted=TRUE record without re-running downstream.
func (s RecommendationService) Adopt(ctx context.Context, projectID, recID, target string) (RecommendationView, error) {
	if target != "" && target != "literature" && target != "compare" && target != "schedule" {
		return RecommendationView{}, ErrInvalidInput
	}
	var rec model.Recommendation
	if err := s.DB.WithContext(ctx).
		Table("recommendations").
		Where("project_id=? AND id=?", projectID, recID).
		Take(&rec).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return RecommendationView{}, ErrNotFound
		}
		return RecommendationView{}, err
	}
	if rec.Adopted {
		return toRecommendationView(rec), nil
	}
	if target == "" {
		target, _ = AdoptTargetAndLabel(rec.RecType)
	}

	// Claim exclusive in-flight processing state outside any SQLite transaction (SQLite uses MaxOpenConns(1)).
	gateKey := fmt.Sprintf("%p:%s:%s", s.DB, projectID, recID)
	gate := s.gate()
	if !gate.TryAcquire(gateKey) {
		return RecommendationView{}, ErrAdoptInProgress
	}
	defer gate.Release(gateKey)

	// Re-check persisted state after acquiring the gate in case a prior call just completed.
	if err := s.DB.WithContext(ctx).
		Table("recommendations").
		Where("project_id=? AND id=?", projectID, recID).
		Take(&rec).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return RecommendationView{}, ErrNotFound
		}
		return RecommendationView{}, err
	}
	if rec.Adopted {
		return toRecommendationView(rec), nil
	}

	// Run downstream creation BEFORE persisting adopted=TRUE so failures never leave a premature adopted flag.
	var downstreamErr error
	switch target {
	case "literature":
		papers := s.Papers
		if papers == nil {
			papers = DefaultPaperPlaceholderCreator{DB: s.DB}
		}
		_, downstreamErr = papers.CreatePlaceholder(ctx, projectID, rec)
	case "schedule":
		sched := s.Schedule
		if sched == nil {
			sched = DefaultScheduleService{DB: s.DB}
		}
		_, downstreamErr = sched.CreateTaskFromSource(ctx, projectID, "rec:"+rec.ID)
	case "compare":
		// Adoption marks the item ready for comparison without duplicating papers.
	}
	if downstreamErr != nil {
		return RecommendationView{}, downstreamErr
	}

	now := model.Now()
	if err := s.DB.WithContext(ctx).Table("recommendations").
		Where("project_id=? AND id=? AND adopted=FALSE", projectID, recID).
		Updates(map[string]any{"adopted": true, "adopted_at": now}).Error; err != nil {
		return RecommendationView{}, err
	}

	if err := s.DB.WithContext(ctx).
		Table("recommendations").
		Where("project_id=? AND id=?", projectID, recID).
		Take(&rec).Error; err != nil {
		return RecommendationView{}, err
	}
	return toRecommendationView(rec), nil
}

func (s RecommendationService) loadProjectProfile(ctx context.Context, projectID string) (ProjectProfile, bool) {
	var proj struct {
		Name             string
		Field            string
		ResearchQuestion string
		GPUSpec          string
		CareerGoal       string
	}
	if err := s.DB.WithContext(ctx).Table("projects").
		Select("name, field, research_question, gpu_spec, career_goal").
		Where("id=?", projectID).
		Take(&proj).Error; err != nil {
		return ProjectProfile{}, false
	}

	profile := ProjectProfile{
		ProjectID:        projectID,
		Name:             proj.Name,
		Field:            proj.Field,
		ResearchQuestion: proj.ResearchQuestion,
		GPUSpec:          proj.GPUSpec,
		CareerGoal:       proj.CareerGoal,
	}

	var papers []struct {
		Title      string
		Focus      string
		Limitation string
	}
	_ = s.DB.WithContext(ctx).Table("papers").
		Select("title, focus, limitation").
		Where("project_id=? AND parse_status NOT IN ('deleted','deleting')", projectID).
		Find(&papers).Error
	for _, p := range papers {
		if p.Title != "" {
			profile.PaperTitles = append(profile.PaperTitles, p.Title)
		}
		if p.Limitation != "" || p.Focus != "" {
			profile.PaperLimitations = append(profile.PaperLimitations, strings.TrimSpace(p.Focus+" "+p.Limitation))
		}
	}

	var stages []struct {
		TaskCode     string
		Title        string
		Deliverable  string
		ProgressNote string
	}
	_ = s.DB.WithContext(ctx).Table("plan_stages").
		Select("task_code, title, deliverable, progress_note").
		Where("project_id=? AND status IN ('in_progress','refining','pending')", projectID).
		Order("task_code").
		Find(&stages).Error
	for _, st := range stages {
		if st.TaskCode != "" {
			profile.ActiveTaskCodes = append(profile.ActiveTaskCodes, st.TaskCode)
		}
		profile.ActiveTaskTexts = append(profile.ActiveTaskTexts, strings.TrimSpace(st.Title+" "+st.Deliverable+" "+st.ProgressNote))
	}

	var exps []struct {
		Summary     string
		DesignAlert string
	}
	_ = s.DB.WithContext(ctx).Table("experiments").
		Select("summary, design_alert").
		Where("project_id=?", projectID).
		Find(&exps).Error
	for _, x := range exps {
		if x.DesignAlert != "" || x.Summary != "" {
			profile.ExperimentAlerts = append(profile.ExperimentAlerts, strings.TrimSpace(x.DesignAlert+" "+x.Summary))
		}
	}

	_ = s.DB.WithContext(ctx).Table("recommendations").
		Where("project_id=? AND adopted=TRUE", projectID).
		Pluck("title", &profile.AdoptedTitles).Error

	return profile, true
}

func (s RecommendationService) populateFromFixtures(ctx context.Context, projectID string) ([]model.Recommendation, error) {
	profile, ok := s.loadProjectProfile(ctx, projectID)
	if !ok {
		return nil, nil
	}
	fixtures := s.loadFixtures()
	if s.OnlineFetcher != nil {
		onlineFixtures, expandedTerms := s.OnlineFetcher.Fetch(ctx, profile)
		if len(expandedTerms) > 0 {
			profile.ExpandedTerms = append(profile.ExpandedTerms, expandedTerms...)
		}
		if len(onlineFixtures) > 0 {
			fixtures = MergeCandidateFixtures(fixtures, onlineFixtures)
		}
	}
	if len(fixtures) == 0 {
		return nil, nil
	}

	// Execute 3-stage pure-Go hybrid recommendation:
	// BM25 + TF-IDF Cosine RRF recall -> Time-Decay + Task/Alert + Gap rerank -> MMR diversity selection.
	ranked := RankRecommendations(profile, fixtures, 3, time.Now().UTC())
	if len(ranked) == 0 {
		return nil, nil
	}

	selectedFixtures := make([]RecommendationFixture, 0, len(ranked))
	for _, r := range ranked {
		selectedFixtures = append(selectedFixtures, r.Fixture)
	}

	var tailored map[string]string
	if s.RankReasons != nil {
		summary := fmt.Sprintf("课题：%s；方向：%s；研究问题：%s；硬件：%s", profile.Name, profile.Field, profile.ResearchQuestion, profile.GPUSpec)
		tailored = s.RankReasons(ctx, projectID, summary, selectedFixtures)
	}

	created := make([]model.Recommendation, 0, len(ranked))
	for _, item := range ranked {
		f := item.Fixture
		id := deterministicID("rec", projectID+":"+f.Key)
		pub := f.PubDate
		reason := item.ExplainReason
		if r := strings.TrimSpace(tailored[f.Key]); r != "" {
			reason = r
		}
		// Strictly keep Title, SourceVenue, and PubDate from the curated fixture.
		rec := model.Recommendation{
			ID:          id,
			ProjectID:   projectID,
			RecType:     f.RecType,
			Title:       f.Title,
			SourceVenue: f.SourceVenue,
			PubDate:     &pub,
			Reason:      reason,
			TargetTask:  item.MatchedTask,
			Adopted:     false,
		}
		row := map[string]any{
			"id":           rec.ID,
			"project_id":   rec.ProjectID,
			"rec_type":     rec.RecType,
			"title":        rec.Title,
			"source_venue": rec.SourceVenue,
			"pub_date":     rec.PubDate,
			"reason":       rec.Reason,
			"target_task":  rec.TargetTask,
			"adopted":      false,
		}
		if err := s.DB.WithContext(ctx).Table("recommendations").
			Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).
			Create(row).Error; err != nil {
			return nil, err
		}
		created = append(created, rec)
	}
	return created, nil
}

func (s RecommendationService) loadFixtures() []RecommendationFixture {
	candidates := []string{}
	if s.FixtureDir != "" {
		candidates = append(candidates, s.FixtureDir)
	}
	candidates = append(candidates,
		filepath.Join("..", "contracts", "fixtures", "recommendations"),
		filepath.Join("contracts", "fixtures", "recommendations"),
		filepath.Join("..", "..", "contracts", "fixtures", "recommendations"),
		filepath.Join("..", "..", "..", "contracts", "fixtures", "recommendations"),
	)
	for _, dir := range candidates {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var out []RecommendationFixture
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				continue
			}
			var items []RecommendationFixture
			if json.Unmarshal(raw, &items) == nil {
				out = append(out, items...)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}
