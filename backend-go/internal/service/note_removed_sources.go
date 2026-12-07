package service

import (
	"context"
	"strings"

	"researchai/internal/model"
)

type removedNotePaperSet struct {
	ids   map[string]bool
	codes map[string]bool
}

func (s *NoteSvc) removedNotePapers(ctx context.Context, projectID string) (removedNotePaperSet, error) {
	var papers []model.Paper
	err := s.DB.WithContext(ctx).Scopes(model.ScopeByProject(projectID)).
		Select("id", "code", "parse_status").Find(&papers).Error
	if err != nil {
		return removedNotePaperSet{}, err
	}
	removed := removedNotePaperSet{ids: map[string]bool{}, codes: map[string]bool{}}
	liveCodes := map[string]bool{}
	for _, paper := range papers {
		if paper.ParseStatus == "deleting" || paper.ParseStatus == "deleted" {
			removed.ids[paper.ID] = true
			if paper.Code != "" {
				removed.codes[paper.Code] = true
			}
		} else {
			liveCodes[paper.Code] = true
		}
	}
	// An old code can be shared by a replacement. Only exact IDs are
	// authoritative in this case; don't mark a code with a live match removed.
	for code := range liveCodes {
		delete(removed.codes, code)
	}
	return removed, nil
}

func (s *NoteSvc) noteWithRemovedSources(ctx context.Context, note model.Note) (NoteDTO, error) {
	removed, err := s.removedNotePapers(ctx, note.ProjectID)
	if err != nil {
		return NoteDTO{}, err
	}
	return toNoteDTO(note, removed), nil
}

func (r removedNotePaperSet) forNote(n model.Note, refs []string) []string {
	if len(r.ids) == 0 {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(ref string) {
		if !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	for _, raw := range refs {
		ref := strings.TrimSpace(raw)
		if r.ids[ref] || r.codes[ref] {
			add(raw)
			continue
		}
		anchors := ParseAnchors(ref)
		if len(anchors) > 0 {
			for _, anchor := range anchors {
				if anchor.kind == "paper" && r.ids[anchor.targetID] {
					add(raw)
					break
				}
			}
			continue
		}
		if m := reBarePaperRef.FindStringSubmatch(ref); len(m) == 3 {
			if r.ids[m[1]] {
				add(raw)
			}
			continue
		}
		if m := rePaperCodePage.FindStringSubmatch(ref); len(m) == 3 {
			if r.codes[strings.TrimSpace(m[1])] {
				add(raw)
			}
			continue
		}
		if strings.HasPrefix(ref, "论文") {
			for _, code := range expandPaperCodeShorthand(ref) {
				if r.codes[code] {
					add(raw)
					break
				}
			}
		}
	}
	// Inline structured anchors count as references, but a paper code or ID
	// merely appearing in the author's prose is not evidence of a reference.
	for _, anchor := range ParseAnchors(n.Title, n.Goal, n.Setup, n.Observation, n.NextStep) {
		if anchor.kind == "paper" && r.ids[anchor.targetID] {
			add(anchor.label)
		}
	}
	return out
}
