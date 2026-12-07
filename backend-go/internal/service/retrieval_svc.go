package service

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"gorm.io/gorm"
	"researchai/internal/model"
)

type RetrievalEngine struct {
	Library *PaperLibrary
	Backend RetrievalService
	Notes   NoteSearcher
}

// Search verifies both the requested versions and the returned excerpts against SQL.
func (s *RetrievalEngine) Search(ctx context.Context, trace, project, query string, requested map[string]int) ([]Hit, error) {
	versions, err := s.Library.PublishedVersions(ctx, project, requested)
	if err != nil {
		return nil, err
	}
	out := []Hit{}
	if len(versions) == 0 {
		return out, nil
	}
	hits, err := s.Backend.Search(ctx, trace, project, query, versions)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRAGUnavailable, err)
	}
	// Recheck after the network call: a paper may have been deleted or republished meanwhile.
	current, err := s.Library.PublishedVersions(ctx, project, versions)
	if err != nil {
		return nil, err
	}
	for _, hit := range hits {
		if current[hit.PaperID] != hit.Version || hit.Version < 1 || hit.PageNo < 1 || hit.Excerpt == "" {
			continue
		}
		var page struct{ Content, Code string }
		err := s.Library.DB.WithContext(ctx).Table("paper_pages pg").
			Joins("JOIN papers p ON p.id=pg.paper_id AND p.project_id=pg.project_id").Select("pg.content,p.code").
			Where("pg.project_id=? AND pg.paper_id=? AND pg.page_no=? AND (CASE WHEN p.local_index_version>0 THEN p.local_index_version ELSE p.index_version END)=? AND p.parse_status NOT IN ('deleted','deleting')", project, hit.PaperID, hit.PageNo, hit.Version).Take(&page).Error
		if err == gorm.ErrRecordNotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		if strings.Contains(page.Content, hit.Excerpt) {
			hit.PaperCode = page.Code
			out = append(out, hit)
		}
	}
	return out, nil
}

type SearchResult struct {
	Query string      `json:"query"`
	Hits  []SearchHit `json:"hits"`
}

func (s *RetrievalEngine) SearchProject(ctx context.Context, trace, project, query string, layers []string) (SearchResult, error) {
	out := SearchResult{Query: query, Hits: []SearchHit{}}
	if strings.TrimSpace(query) == "" || len(query) > 8000 {
		return out, ErrInvalidSearch
	}
	selected := map[string]bool{}
	for _, layer := range layers {
		if layer != "paper" && layer != "annotation" && layer != "note" && layer != "tag" {
			return out, ErrInvalidSearch
		}
		selected[layer] = true
	}
	if selected["tag"] {
		var err error
		out.Hits, err = s.Library.SearchTags(ctx, project, strings.TrimSpace(query))
		if err != nil {
			return out, err
		}
	}
	var paperHits []Hit
	var noteHits []SearchHit
	var paperErr, noteErr error
	var group sync.WaitGroup
	if selected["paper"] {
		group.Add(1)
		go func() { defer group.Done(); paperHits, paperErr = s.Search(ctx, trace, project, query, nil) }()
	}
	if selected["annotation"] || selected["note"] {
		group.Add(1)
		go func() { defer group.Done(); noteHits, noteErr = s.Notes.Search(ctx, project, query) }()
	}
	group.Wait()
	if paperErr != nil {
		return out, paperErr
	}
	if noteErr != nil {
		return out, noteErr
	}
	for _, hit := range paperHits {
		out.Hits = append(out.Hits, SearchHit{ID: fmt.Sprintf("%s:%d:%d", hit.PaperID, hit.Version, hit.PageNo), Layer: "paper", TargetID: hit.PaperID, Label: fmt.Sprintf("%s p.%d", hit.PaperCode, hit.PageNo), PageNo: hit.PageNo, Excerpt: hit.Excerpt})
	}
	for _, layer := range []string{"annotation", "note"} {
		for _, hit := range noteHits {
			if selected[layer] && hit.Layer == layer {
				out.Hits = append(out.Hits, hit)
			}
		}
	}
	if len(out.Hits) > 50 {
		out.Hits = out.Hits[:50]
	}
	return out, nil
}

// PrivateNoteSearch is the SQL read adapter until the reading/notes domain injects NoteService.
// It owns no note mutations and always scopes both parent and child records to the project.
type PrivateNoteSearch struct{ DB *gorm.DB }

func (s PrivateNoteSearch) Search(ctx context.Context, project, query string) ([]SearchHit, error) {
	pattern := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(query)) + "%"
	out := []SearchHit{}
	var annotations []struct {
		ID, PaperID, Code, Quote, Comment string
		PageNo                            int
	}
	err := s.DB.WithContext(ctx).Table("annotations a").Joins("JOIN papers p ON p.id=a.paper_id AND p.project_id=a.project_id").
		Select("a.id,a.paper_id,a.page_no,a.quote,a.comment,p.code").
		Where("a.project_id=? AND p.parse_status NOT IN ('deleted','deleting') AND (LOWER(a.quote) LIKE ? ESCAPE '!' OR LOWER(a.comment) LIKE ? ESCAPE '!')", project, pattern, pattern).
		Order("a.id").Limit(20).Find(&annotations).Error
	if err != nil {
		return nil, err
	}
	for _, a := range annotations {
		out = append(out, SearchHit{ID: "annotation:" + a.ID, Layer: "annotation", TargetID: a.PaperID, Label: fmt.Sprintf("%s p.%d", a.Code, a.PageNo), PageNo: a.PageNo, Excerpt: a.Quote + " " + a.Comment})
	}
	var notes []model.Note
	err = s.DB.WithContext(ctx).Scopes(model.ScopeByProject(project)).Where("LOWER(title) LIKE ? ESCAPE '!' OR LOWER(observation) LIKE ? ESCAPE '!' OR LOWER(goal) LIKE ? ESCAPE '!' OR LOWER(setup) LIKE ? ESCAPE '!' OR LOWER(next_step) LIKE ? ESCAPE '!'", pattern, pattern, pattern, pattern, pattern).
		Order("id").Limit(20).Find(&notes).Error
	if err != nil {
		return nil, err
	}
	for _, note := range notes {
		out = append(out, SearchHit{ID: "note:" + note.ID, Layer: "note", TargetID: note.ID, Label: note.Title, Excerpt: strings.Join([]string{note.Goal, note.Setup, note.Observation, note.NextStep}, " ")})
	}
	return out, nil
}
