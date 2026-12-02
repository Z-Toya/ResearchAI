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
	RecType       string   `json:"rec_type"`
	Title         string   `json:"title"`
	SourceVenue   string   `json:"source_venue"`
	PubDate       string   `json:"pub_date"`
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

// ReasonRanker optionally uses an LLM (light tier) to rank and tailor recommendation reasons
// without ever altering Title, SourceVenue, or PubDate.
type ReasonRanker func(ctx context.Context, projectID, projectSummary string, fixtures []RecommendationFixture) map[string]string

type RecommendationService struct {
	DB          *gorm.DB
	Schedule    ScheduleService
	Papers      PaperPlaceholderCreator
	FixtureDir  string
	RankReasons ReasonRanker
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
	if target == "" {
		target, _ = AdoptTargetAndLabel(rec.RecType)
	}

	now := model.Now()
	// Atomic conditional update claims adoption without holding an outer SQLite transaction across cross-service calls
	// (SQLite uses MaxOpenConns(1), so calling injected services holding *gorm.DB inside db.Transaction deadlocks).
	claim := s.DB.WithContext(ctx).Table("recommendations").
		Where("project_id=? AND id=? AND adopted=FALSE", projectID, recID).
		Updates(map[string]any{"adopted": true, "adopted_at": now})
	if claim.Error != nil {
		return RecommendationView{}, claim.Error
	}
	if claim.RowsAffected == 1 {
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
			// Compensate adoption flag so the user can retry cleanly if downstream failed.
			_ = s.DB.WithContext(ctx).Table("recommendations").
				Where("project_id=? AND id=?", projectID, recID).
				Updates(map[string]any{"adopted": false, "adopted_at": nil}).Error
			return RecommendationView{}, downstreamErr
		}
	}

	if err := s.DB.WithContext(ctx).
		Table("recommendations").
		Where("project_id=? AND id=?", projectID, recID).
		Take(&rec).Error; err != nil {
		return RecommendationView{}, err
	}
	return toRecommendationView(rec), nil
}

func (s RecommendationService) populateFromFixtures(ctx context.Context, projectID string) ([]model.Recommendation, error) {
	fixtures := s.loadFixtures()
	if len(fixtures) == 0 {
		return nil, nil
	}
	var proj struct {
		Name             string
		Field            string
		ResearchQuestion string
	}
	if err := s.DB.WithContext(ctx).Table("projects").
		Select("name, field, research_question").
		Where("id=?", projectID).
		Take(&proj).Error; err != nil {
		return nil, nil
	}

	haystack := strings.ToLower(proj.Field + " " + proj.Name + " " + proj.ResearchQuestion)
	selected := []RecommendationFixture{}
	general := []RecommendationFixture{}
	for _, f := range fixtures {
		matched := false
		isGeneral := false
		for _, d := range f.Domains {
			ld := strings.ToLower(d)
			if ld == "通用" || ld == "general" {
				isGeneral = true
				continue
			}
			if strings.Contains(haystack, ld) {
				matched = true
				break
			}
		}
		if matched {
			selected = append(selected, f)
		} else if isGeneral {
			general = append(general, f)
		}
	}
	// Guarantee up to 3 balanced entries (domain matches + general skill).
	for _, g := range general {
		if len(selected) >= 3 {
			break
		}
		selected = append(selected, g)
	}
	if len(selected) == 0 {
		for i := 0; i < len(fixtures) && i < 3; i++ {
			selected = append(selected, fixtures[i])
		}
	}

	var tailored map[string]string
	if s.RankReasons != nil {
		summary := fmt.Sprintf("课题：%s；方向：%s；研究问题：%s", proj.Name, proj.Field, proj.ResearchQuestion)
		tailored = s.RankReasons(ctx, projectID, summary, selected)
	}

	activeTask := latestActiveTaskCode(s.DB.WithContext(ctx), projectID)
	created := make([]model.Recommendation, 0, len(selected))
	for _, f := range selected {
		id := deterministicID("rec", projectID+":"+f.Key)
		pub := f.PubDate
		reason := f.DefaultReason
		if r := strings.TrimSpace(tailored[f.Key]); r != "" {
			reason = r
		}
		task := f.DefaultTask
		if activeTask != "" {
			task = activeTask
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
			TargetTask:  task,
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
