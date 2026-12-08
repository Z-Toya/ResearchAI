package service

import (
	"context"
	"sort"
	"strings"

	"researchai/internal/model"
)

const planningPaperLimit = 8
const planningPagesPerPaper = 4

type rankedPlanningPage struct {
	page  model.PaperPage
	score int
}

func planningKeywordScore(text string, terms []string) int {
	text = strings.ToLower(text)
	score := 0
	for _, term := range terms {
		if strings.Contains(text, term) {
			score++
		}
	}
	return score
}

func (p *PlanningManager) loadPlanningEvidence(ctx context.Context, traceID, prompt string, plan *projectPlanningContext) error {
	projectID := plan.Project.ID
	db := p.DB.WithContext(ctx)
	ready := db.Model(&model.Paper{}).Where("project_id = ? AND parse_status = 'ready'", projectID)
	var papers []model.Paper
	if err := ready.Order("is_sample ASC, code ASC, id ASC").Find(&papers).Error; err != nil {
		return err
	}
	if len(papers) == 0 {
		return nil
	}
	query := strings.TrimSpace(strings.Join([]string{prompt, plan.SelectedTitle, plan.Project.ResearchQuestion, plan.Config.Keywords}, " "))
	terms := extractTopicTokens(prompt, plan.SelectedTitle, plan.Project.ResearchQuestion, plan.Config.Keywords)

	versions := make(map[string]int)
	for _, paper := range papers {
		if !paper.IsSample && paper.PageVersion() > 0 {
			versions[paper.ID] = paper.PageVersion()
		}
	}
	// Give verified search hits priority. Use stored page text for both citations and local ranking.
	hitRanks := make(map[string]map[int]int)
	if p.Retrieval != nil && query != "" && len(versions) > 0 {
		hits, err := p.Retrieval.Search(ctx, traceID, projectID, query, versions)
		if err == nil {
			for i, hit := range hits {
				if version, ok := versions[hit.PaperID]; !ok || version != hit.Version || hit.PageNo <= 0 {
					continue
				}
				if hitRanks[hit.PaperID] == nil {
					hitRanks[hit.PaperID] = make(map[int]int)
				}
				if hitRanks[hit.PaperID][hit.PageNo] == 0 {
					hitRanks[hit.PaperID][hit.PageNo] = len(hits) - i
				}
			}
		}
	}

	// Rank all eligible pages, including local PDF text when an index is unavailable.
	rows, err := db.Model(&model.PaperPage{}).
		Where("project_id = ? AND paper_id IN (?)", projectID, ready.Select("id")).
		Order("paper_id, page_no").Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	pagesByPaper := make(map[string][]rankedPlanningPage)
	for rows.Next() {
		var page model.PaperPage
		if err := db.ScanRows(rows, &page); err != nil {
			return err
		}
		if strings.TrimSpace(page.Content) == "" {
			continue
		}
		score := planningKeywordScore(page.Content, terms) + hitRanks[page.PaperID][page.PageNo]*(len(terms)+1)
		kept := append(pagesByPaper[page.PaperID], rankedPlanningPage{page: page, score: score})
		sort.SliceStable(kept, func(i, j int) bool { return kept[i].score > kept[j].score })
		if len(kept) > planningPagesPerPaper {
			kept = kept[:planningPagesPerPaper]
		}
		pagesByPaper[page.PaperID] = kept
	}
	if err := rows.Err(); err != nil {
		return err
	}

	scores := make(map[string]int, len(papers))
	for _, paper := range papers {
		scores[paper.ID] = planningKeywordScore(strings.Join([]string{paper.Title, paper.Focus, paper.Limitation}, " "), terms)
		if pages := pagesByPaper[paper.ID]; len(pages) > 0 {
			scores[paper.ID] += pages[0].score
		}
	}
	sort.SliceStable(papers, func(i, j int) bool {
		if papers[i].IsSample != papers[j].IsSample {
			return !papers[i].IsSample
		}
		return scores[papers[i].ID] > scores[papers[j].ID]
	})
	plan.Papers = papers[:min(len(papers), planningPaperLimit)]
	for _, paper := range plan.Papers {
		for _, ranked := range pagesByPaper[paper.ID] {
			plan.PaperPages[paper.ID] = append(plan.PaperPages[paper.ID], ranked.page)
		}
	}
	return nil
}
