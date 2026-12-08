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

// RecommendationView matches frontend RecommendationItem (snake_case) with additive sharing-portal metadata.
type RecommendationView struct {
	ID             string   `json:"id"`
	ProjectID      string   `json:"project_id"`
	RecType        string   `json:"rec_type"`
	Title          string   `json:"title"`
	SourceVenue    string   `json:"source_venue"`
	PubDate        string   `json:"pub_date"`
	SourceURL      string   `json:"source_url,omitempty"`
	Summary        string   `json:"summary,omitempty"`
	DomainLabel    string   `json:"domain_label,omitempty"`
	IsCrossDomain  bool     `json:"is_cross_domain,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	ContentKind    string   `json:"content_kind,omitempty"`
	Reason         string   `json:"reason"`
	TargetTask     string   `json:"target_task"`
	AdoptTarget    string   `json:"adopt_target"`
	ActionLabel    string   `json:"action_label"`
	Adopted        bool     `json:"adopted"`
	AdoptedAt      *string  `json:"adopted_at,omitempty"`
	AdoptedPaperID string   `json:"adopted_paper_id,omitempty"`
	Favorited      bool     `json:"favorited"`
}

// RecommendationFixture represents a curated, real-source entry in contracts/fixtures/recommendations/*.json
// or a live entry fetched from arXiv / Semantic Scholar.
// Title, SourceVenue, PubDate, and SourceURL are strictly sourced from real providers and never fabricated by models.
type RecommendationFixture struct {
	Key           string   `json:"key"`
	DomainGroup   string   `json:"domain_group"`
	DomainLabel   string   `json:"domain_label"`
	Domains       []string `json:"domains"`
	Techniques    []string `json:"techniques"`
	Tags          []string `json:"tags"`
	RecType       string   `json:"rec_type"`
	Title         string   `json:"title"`
	SourceVenue   string   `json:"source_venue"`
	PubDate       string   `json:"pub_date"`
	SourceURL     string   `json:"source_url"`
	Summary       string   `json:"summary"`
	SolvesGaps    string   `json:"solves_gaps"`
	DefaultReason string   `json:"default_reason"`
	DefaultTask   string   `json:"default_task"`
	IsCrossDomain bool     `json:"-"`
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
	paperID := recommendationPaperID(rec.ID)
	previousID := deterministicID("p-rec", projectID+":"+rec.ID)
	err := c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		var existing []string
		if err := activeProjectPapers(tx, projectID).Where("id IN ?", []string{paperID, previousID}).Pluck("id", &existing).Error; err != nil {
			return err
		}
		if len(existing) > 0 {
			paperID = existing[0]
			return nil
		}
		rec.ProjectID = projectID
		return createRecommendedPaper(tx, rec)
	})
	return paperID, err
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
	OnlineOnly    bool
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

// ContentKindFor classifies a recommendation card for sharing-portal tabs.
func ContentKindFor(recType string, isCrossDomain bool) string {
	if recType == "skill" {
		return "tutorial"
	}
	if isCrossDomain {
		return "cross_domain_paper"
	}
	return "paper"
}

type recStoredMeta struct {
	SourceURL     string
	Summary       string
	DomainLabel   string
	IsCrossDomain bool
	Tags          []string
}

var (
	recMetaMu        sync.RWMutex
	recMetaCache     = make(map[string]recStoredMeta)
	recDismissedMu   sync.RWMutex
	recDismissedPool = make(map[string]map[string]bool)
)

func recDismissKey(db *gorm.DB, projectID string) string {
	return fmt.Sprintf("%p:%s", db, projectID)
}

func recMarkDismissed(db *gorm.DB, projectID, title string) {
	k := recDismissKey(db, projectID)
	tk := normalizeTitleKey(title)
	recDismissedMu.Lock()
	defer recDismissedMu.Unlock()
	if len(recDismissedPool) >= 256 {
		for old := range recDismissedPool {
			delete(recDismissedPool, old)
			break
		}
	}
	set, ok := recDismissedPool[k]
	if !ok {
		set = make(map[string]bool)
		recDismissedPool[k] = set
	}
	if tk != "" {
		set[tk] = true
	} else {
		set["__dismissed__"] = true
	}
}

func recHasDismissed(db *gorm.DB, projectID string) bool {
	k := recDismissKey(db, projectID)
	recDismissedMu.RLock()
	set, ok := recDismissedPool[k]
	recDismissedMu.RUnlock()
	return ok && len(set) > 0
}

func recCopyDismissedTitles(db *gorm.DB, projectID string) map[string]bool {
	k := recDismissKey(db, projectID)
	recDismissedMu.RLock()
	defer recDismissedMu.RUnlock()
	src := recDismissedPool[k]
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]bool, len(src))
	for tk, v := range src {
		if tk != "__dismissed__" && v {
			out[tk] = true
		}
	}
	return out
}

func recPutMeta(recID string, meta recStoredMeta) {
	if recID == "" {
		return
	}
	recMetaMu.Lock()
	if len(recMetaCache) >= 512 {
		for k := range recMetaCache {
			delete(recMetaCache, k)
			break
		}
	}
	recMetaCache[recID] = meta
	recMetaMu.Unlock()
}

func recGetMeta(recID string) (recStoredMeta, bool) {
	recMetaMu.RLock()
	m, ok := recMetaCache[recID]
	recMetaMu.RUnlock()
	return m, ok
}

func recBuildStableID(projectID, key string) string {
	pHash := strings.TrimPrefix(deterministicID("p", projectID), "p-")
	if len(pHash) > 6 {
		pHash = pHash[:6]
	}
	if strings.HasPrefix(key, "arxiv:") {
		raw := strings.TrimSpace(strings.TrimPrefix(key, "arxiv:"))
		safe := strings.ReplaceAll(raw, "/", "_")
		if safe != "" {
			return "rec-ax-" + pHash + "-" + safe
		}
	}
	if strings.HasPrefix(key, "s2:") {
		raw := strings.TrimSpace(strings.TrimPrefix(key, "s2:"))
		if raw != "" && len(raw) <= 64 {
			return "rec-s2-" + pHash + "-" + raw
		}
	}
	if strings.HasPrefix(key, "openalex:") {
		raw := strings.TrimSpace(strings.TrimPrefix(key, "openalex:"))
		if raw != "" && len(raw) <= 64 {
			return "rec-oa-" + pHash + "-" + raw
		}
	}
	if strings.HasPrefix(key, "gh:") {
		raw := strings.TrimSpace(strings.TrimPrefix(key, "gh:"))
		// '~' is forbidden in GitHub owner/repo names and safe in URL path segments.
		safe := strings.ReplaceAll(raw, "/", "~")
		if safe != "" && len(safe) <= 96 {
			return "rec-gh-" + pHash + "-" + safe
		}
	}
	return deterministicID("rec", projectID+":"+key)
}

func recDecodeSourceURLFromID(recID string) string {
	if strings.HasPrefix(recID, "rec-ax-") {
		rest := strings.TrimPrefix(recID, "rec-ax-")
		if dash := strings.Index(rest, "-"); dash >= 0 && dash+1 < len(rest) {
			arxivID := strings.ReplaceAll(rest[dash+1:], "_", "/")
			return "https://arxiv.org/abs/" + arxivID
		}
	}
	if strings.HasPrefix(recID, "rec-s2-") {
		rest := strings.TrimPrefix(recID, "rec-s2-")
		if dash := strings.Index(rest, "-"); dash >= 0 && dash+1 < len(rest) {
			return "https://www.semanticscholar.org/paper/" + rest[dash+1:]
		}
	}
	if strings.HasPrefix(recID, "rec-oa-") {
		rest := strings.TrimPrefix(recID, "rec-oa-")
		if dash := strings.Index(rest, "-"); dash >= 0 && dash+1 < len(rest) {
			return "https://openalex.org/" + rest[dash+1:]
		}
	}
	if strings.HasPrefix(recID, "rec-gh-") {
		rest := strings.TrimPrefix(recID, "rec-gh-")
		if dash := strings.Index(rest, "-"); dash >= 0 && dash+1 < len(rest) {
			repoPath := strings.ReplaceAll(rest[dash+1:], "~", "/")
			return "https://github.com/" + repoPath
		}
	}
	return ""
}

func toRecommendationView(r model.Recommendation) RecommendationView {
	target, label := AdoptTargetAndLabel(r.RecType)
	pubDate := ""
	if r.PubDate != nil {
		pubDate = *r.PubDate
	}
	isCross := strings.Contains(r.Reason, "跨领域")
	domainLabel := ""
	if r.RecType == "skill" {
		domainLabel = "科研技术教学"
	} else if isCross {
		domainLabel = "跨领域同技术借鉴"
	}
	return RecommendationView{
		ID:            r.ID,
		ProjectID:     r.ProjectID,
		RecType:       r.RecType,
		Title:         r.Title,
		SourceVenue:   r.SourceVenue,
		PubDate:       pubDate,
		SourceURL:     recDecodeSourceURLFromID(r.ID),
		DomainLabel:   domainLabel,
		IsCrossDomain: isCross,
		ContentKind:   ContentKindFor(r.RecType, isCross),
		Reason:        r.Reason,
		TargetTask:    r.TargetTask,
		AdoptTarget:   target,
		ActionLabel:   label,
		Adopted:       r.Adopted,
		AdoptedAt:     r.AdoptedAt,
	}
}

func (s RecommendationService) enrichViews(ctx context.Context, projectID string, rows []model.Recommendation) []RecommendationView {
	fixtures := s.loadFixtures()
	byTitle := make(map[string]RecommendationFixture, len(fixtures))
	for _, f := range fixtures {
		if tk := normalizeTitleKey(f.Title); tk != "" {
			byTitle[tk] = f
		}
	}
	profile, _ := s.loadProjectProfile(ctx, projectID)
	projDomain := recDetectProjectDomain(profile)

	var candidates []string
	for _, r := range rows {
		if r.Adopted {
			candidates = append(candidates, recommendationPaperID(r.ID), deterministicID("p-rec", projectID+":"+r.ID))
		}
	}
	linked := map[string]bool{}
	if len(candidates) > 0 {
		var paperIDs []string
		if err := activeProjectPapers(s.DB.WithContext(ctx), projectID).Where("id IN ?", candidates).Pluck("id", &paperIDs).Error; err == nil {
			for _, id := range paperIDs {
				linked[id] = true
			}
		}
	}

	out := make([]RecommendationView, 0, len(rows))
	for _, r := range rows {
		view := toRecommendationView(r)
		if id := recommendationPaperID(r.ID); linked[id] {
			view.AdoptedPaperID = id
		} else if id := deterministicID("p-rec", projectID+":"+r.ID); linked[id] {
			view.AdoptedPaperID = id
		}
		if meta, ok := recGetMeta(r.ID); ok {
			if meta.SourceURL != "" {
				view.SourceURL = meta.SourceURL
			}
			if meta.Summary != "" {
				view.Summary = meta.Summary
			}
			if meta.DomainLabel != "" {
				view.DomainLabel = meta.DomainLabel
			}
			if meta.IsCrossDomain {
				view.IsCrossDomain = true
			}
			if len(meta.Tags) > 0 {
				view.Tags = append([]string(nil), meta.Tags...)
			}
		}
		if f, ok := byTitle[normalizeTitleKey(r.Title)]; ok {
			if view.SourceURL == "" && f.SourceURL != "" {
				view.SourceURL = f.SourceURL
			}
			if view.Summary == "" && f.Summary != "" {
				view.Summary = f.Summary
			}
			if f.DomainLabel != "" {
				view.DomainLabel = f.DomainLabel
			}
			if len(view.Tags) == 0 && len(f.Tags) > 0 {
				view.Tags = append([]string(nil), f.Tags...)
			}
			if projDomain != "" && f.DomainGroup != "" && f.DomainGroup != "skill" && f.DomainGroup != projDomain {
				view.IsCrossDomain = true
			}
		} else if strings.Contains(strings.ToLower(r.Title), "biomedparse") && view.SourceURL == "" {
			// Exact canonical DOI for seeded BiomedParse demo entry.
			view.SourceURL = "https://doi.org/10.1038/s41592-024-02499-w"
			view.DomainLabel = "医学影像 · 计算机视觉"
			view.Summary = "摘要总结：发表于 Nature Methods，统一覆盖 CT/MRI/病理等 9 种生物医学影像模态的联合分割、检测与识别基础模型。"
		}
		view.ContentKind = ContentKindFor(view.RecType, view.IsCrossDomain)
		out = append(out, view)
	}
	var ids []string
	if s.DB.WithContext(ctx).Table("recommendation_favorites").Where("project_id=?", projectID).Pluck("id", &ids).Error == nil {
		set := make(map[string]bool, len(ids))
		for _, id := range ids {
			set[id] = true
		}
		for i := range out {
			out[i].Favorited = set[out[i].ID]
		}
	}
	return out
}

// List returns project recommendations, populating from real-source fixtures if the project has none yet.
func (s RecommendationService) List(ctx context.Context, projectID string) ([]RecommendationView, error) {
	return s.ListWithOptions(ctx, projectID, false)
}

type RecommendationRefresh struct {
	Items   []RecommendationView       `json:"items"`
	Status  string                     `json:"status"`
	Count   int                        `json:"count"`
	Sources []AcademicSourceDiagnostic `json:"sources,omitempty"`
	Message string                     `json:"message,omitempty"`
}

const (
	recRefreshUpdated = "updated"
	recRefreshEmpty   = "no_results"
	recRefreshFailed  = "search_failed"
)

// ListWithOptions keeps the existing array response for legacy callers.
func (s RecommendationService) ListWithOptions(ctx context.Context, projectID string, discover bool) ([]RecommendationView, error) {
	result, err := s.listRecommendationFeed(ctx, projectID, discover)
	return result.Items, err
}

func (s RecommendationService) Refresh(ctx context.Context, projectID string) (RecommendationRefresh, error) {
	return s.listRecommendationFeed(ctx, projectID, true)
}

// A match must come from a known seed identity or the exact stable ID of a catalog
// fixture. Never classify by title/venue alone: the same real paper can be found online.
func (s RecommendationService) excludeDemoFeedRows(projectID string, rows []model.Recommendation) []model.Recommendation {
	if !s.OnlineOnly || len(rows) == 0 {
		return rows
	}
	demoIDs := make(map[string]bool)
	for _, f := range s.loadFixtures() {
		if f.Key != "" {
			demoIDs[recBuildStableID(projectID, f.Key)] = true
		}
	}
	visible := rows[:0]
	for _, row := range rows {
		if !demoIDs[row.ID] && !model.IsSeededDemoRecommendation(row) {
			visible = append(visible, row)
		}
	}
	return visible
}

func (s RecommendationService) listRecommendationFeed(ctx context.Context, projectID string, discover bool) (RecommendationRefresh, error) {
	var result RecommendationRefresh
	readRows := func() ([]model.Recommendation, error) {
		var rows []model.Recommendation
		err := s.DB.WithContext(ctx).Table("recommendations").
			Where("project_id=? AND feed_visible=TRUE", projectID).
			Order("id").Find(&rows).Error
		return s.excludeDemoFeedRows(projectID, rows), err
	}
	rows, err := readRows()
	if err != nil {
		return result, err
	}
	if discover || (!s.OnlineOnly && len(rows) == 0 && !recHasDismissed(s.DB, projectID)) {
		skipTitles := make(map[string]bool, len(rows))
		for _, r := range rows {
			if tk := normalizeTitleKey(r.Title); tk != "" {
				skipTitles[tk] = true
			}
		}
		for tk := range recCopyDismissedTitles(s.DB, projectID) {
			skipTitles[tk] = true
		}
		populated, err := s.populateFromFixtures(ctx, projectID, skipTitles, discover)
		if diagSource, ok := s.OnlineFetcher.(interface {
			LastDiagnostics() []AcademicSourceDiagnostic
		}); ok {
			result.Sources = diagSource.LastDiagnostics()
		}
		switch {
		case errors.Is(err, errRecommendationSearch):
			result.Status = recRefreshFailed
			result.Message = "外部学术检索源当前不可达或受限，已保留原有推荐与收藏内容。"
		case err != nil:
			return result, err
		case len(populated) == 0:
			result.Status = recRefreshEmpty
		default:
			result.Status = recRefreshUpdated
			result.Count = len(populated)
			rows, err = readRows()
			if err != nil {
				return result, err
			}
		}
	}
	result.Items = s.enrichViews(ctx, projectID, rows)
	return result, nil
}

// Delete removes an unwanted recommendation card from the project without touching already-adopted
// papers or schedule tasks. Guards against concurrent in-flight adoption via AdoptGate.
func (s RecommendationService) Delete(ctx context.Context, projectID, recID string) error {
	var rec model.Recommendation
	if err := s.DB.WithContext(ctx).
		Table("recommendations").
		Where("project_id=? AND id=?", projectID, recID).
		Take(&rec).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}

	gateKey := fmt.Sprintf("%p:%s:%s", s.DB, projectID, recID)
	gate := s.gate()
	if !gate.TryAcquire(gateKey) {
		return ErrAdoptInProgress
	}
	defer gate.Release(gateKey)

	res := s.DB.WithContext(ctx).
		Table("recommendations").
		Where("project_id=? AND id=?", projectID, recID).
		Delete(&model.Recommendation{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	recMarkDismissed(s.DB, projectID, rec.Title)
	return nil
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
		views := s.enrichViews(ctx, projectID, []model.Recommendation{rec})
		return views[0], nil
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
		views := s.enrichViews(ctx, projectID, []model.Recommendation{rec})
		return views[0], nil
	}

	// Run downstream creation BEFORE persisting adopted=TRUE so failures never leave a premature adopted flag.
	var downstreamErr error
	switch target {
	case "literature", "compare":
		papers := s.Papers
		if papers == nil {
			papers = DefaultPaperPlaceholderCreator{DB: s.DB}
		}
		_, downstreamErr = papers.CreatePlaceholder(ctx, projectID, rec)
	case "schedule":
		if schedule, ok := s.Schedule.(*ScheduleManager); ok {
			if _, err := schedule.AdoptRecommendationToSchedule(ctx, projectID, recID); err != nil {
				return RecommendationView{}, err
			}
			return s.adoptedView(ctx, projectID, recID)
		}
		sched := s.Schedule
		if sched == nil {
			sched = DefaultScheduleService{DB: s.DB}
		}
		_, downstreamErr = sched.CreateTaskFromSource(ctx, projectID, "rec:"+rec.ID)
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

	return s.adoptedView(ctx, projectID, recID)
}

func (s RecommendationService) adoptedView(ctx context.Context, projectID, recID string) (RecommendationView, error) {
	var rec model.Recommendation
	if err := s.DB.WithContext(ctx).
		Table("recommendations").
		Where("project_id=? AND id=?", projectID, recID).
		Take(&rec).Error; err != nil {
		return RecommendationView{}, err
	}
	views := s.enrichViews(ctx, projectID, []model.Recommendation{rec})
	return views[0], nil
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

	var cfgRow struct {
		Keywords          string
		MentorTopicDetail string
	}
	if s.DB.WithContext(ctx).Table("planning_configs").
		Select("keywords, mentor_topic_detail").
		Where("project_id=?", projectID).
		Take(&cfgRow).Error == nil {
		if kw := strings.TrimSpace(cfgRow.Keywords); kw != "" {
			profile.ActiveTaskTexts = append(profile.ActiveTaskTexts, kw)
		}
		if md := strings.TrimSpace(cfgRow.MentorTopicDetail); md != "" {
			profile.ActiveTaskTexts = append(profile.ActiveTaskTexts, md)
		}
	}

	var selCand struct {
		Title  string
		Reason string
	}
	if s.DB.WithContext(ctx).Table("candidate_topics").
		Select("title, reason").
		Where("project_id=? AND is_selected=?", projectID, true).
		Take(&selCand).Error == nil {
		if strings.TrimSpace(selCand.Title) != "" {
			if strings.TrimSpace(profile.ResearchQuestion) == "" {
				profile.ResearchQuestion = strings.TrimSpace(selCand.Title)
			} else {
				profile.ActiveTaskTexts = append(profile.ActiveTaskTexts, strings.TrimSpace(selCand.Title+" "+selCand.Reason))
			}
		}
	}

	_ = s.DB.WithContext(ctx).Table("recommendations").
		Where("project_id=? AND adopted=TRUE", projectID).
		Pluck("title", &profile.AdoptedTitles).Error

	return profile, true
}

var errRecommendationSearch = errors.New("academic recommendation search failed")

// The optional detailed search interface preserves compatibility with simple fetchers.
type academicDiscoverer interface {
	Discover(context.Context, ProjectProfile) ([]RecommendationFixture, []string, error)
}

func (s RecommendationService) populateFromFixtures(ctx context.Context, projectID string, skipTitles map[string]bool, replaceFeed bool) ([]model.Recommendation, error) {
	profile, ok := s.loadProjectProfile(ctx, projectID)
	if !ok {
		return nil, nil
	}
	var fixtures []RecommendationFixture
	if !s.OnlineOnly {
		fixtures = s.loadFixtures()
	}
	if s.OnlineFetcher == nil && s.OnlineOnly && replaceFeed {
		return nil, errRecommendationSearch
	}
	var onlineSearchErr error
	if s.OnlineFetcher != nil {
		var onlineFixtures []RecommendationFixture
		var expandedTerms []string
		if fetcher, ok := s.OnlineFetcher.(academicDiscoverer); ok && replaceFeed {
			onlineFixtures, expandedTerms, onlineSearchErr = fetcher.Discover(ctx, profile)
			if onlineSearchErr != nil && s.OnlineOnly {
				return nil, errRecommendationSearch
			}
		} else {
			onlineFixtures, expandedTerms = s.OnlineFetcher.Fetch(ctx, profile)
		}
		if len(expandedTerms) > 0 {
			profile.ExpandedTerms = append(profile.ExpandedTerms, expandedTerms...)
		}
		if len(onlineFixtures) > 0 {
			fixtures = MergeCandidateFixtures(fixtures, onlineFixtures)
		}
	}
	if len(skipTitles) > 0 {
		filtered := make([]RecommendationFixture, 0, len(fixtures))
		for _, f := range fixtures {
			if tk := normalizeTitleKey(f.Title); tk != "" && skipTitles[tk] {
				continue
			}
			filtered = append(filtered, f)
		}
		fixtures = filtered
	}
	if len(fixtures) == 0 {
		if onlineSearchErr != nil && replaceFeed {
			return nil, errRecommendationSearch
		}
		return nil, nil
	}

	// Execute 3-stage pure-Go hybrid recommendation (6-card academic sharing feed:
	// frontier papers + cross-domain same-technique transfer papers + practical tutorials).
	ranked := RankRecommendations(profile, fixtures, 6, time.Now().UTC())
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
	writeRows := make([]map[string]any, 0, len(ranked))
	for _, item := range ranked {
		f := item.Fixture
		id := recBuildStableID(projectID, f.Key)
		pub := f.PubDate
		reason := item.ExplainReason
		if r := strings.TrimSpace(tailored[f.Key]); r != "" {
			if item.IsCrossDomain && !strings.Contains(r, "跨领域") {
				reason = "跨领域同技术借鉴：" + r
			} else {
				reason = r
			}
		}
		// Strictly keep Title, SourceVenue, PubDate, and SourceURL from the verified real source.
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
			"feed_visible": true,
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
		writeRows = append(writeRows, row)
		recPutMeta(id, recStoredMeta{
			SourceURL:     f.SourceURL,
			Summary:       f.Summary,
			DomainLabel:   f.DomainLabel,
			IsCrossDomain: item.IsCrossDomain,
			Tags:          f.Tags,
		})
		created = append(created, rec)
	}
	// Publish a complete replacement atomically; failures leave the old feed visible.
	if err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if replaceFeed {
			if err := tx.Table("recommendations").Where("project_id=?", projectID).Update("feed_visible", false).Error; err != nil {
				return err
			}
		}
		for _, row := range writeRows {
			if err := tx.Table("recommendations").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"reason", "target_task", "feed_visible"})}).Create(row).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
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
