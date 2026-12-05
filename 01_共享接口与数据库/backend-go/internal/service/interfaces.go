package service

import (
	"context"
	"researchai/internal/model"
)

type User = model.User

type Hit struct {
	PaperID   string  `json:"paper_id"`
	PaperCode string  `json:"paper_code"`
	PageNo    int     `json:"page_no"`
	Excerpt   string  `json:"excerpt"`
	Score     float64 `json:"score"`
	Version   int     `json:"index_version"`
}
type RetrievalService interface {
	Search(context.Context, string, string, string, map[string]int) ([]Hit, error)
}
type Page struct {
	No   int    `json:"page_no"`
	Text string `json:"text"`
}
type Parsed struct {
	Count   int    `json:"page_count"`
	Pages   []Page `json:"pages"`
	Chunks  int    `json:"chunk_count"`
	Version int    `json:"index_version"`
}
type PaperService interface {
	Parse(context.Context, string, string, string, string, int) (Parsed, error)
	Delete(context.Context, string, string, string) error
}

// PaperCatalog is the business-facing interface for reading, evidence and recommendations.
// PaperService above is the internal Go-to-RAG transport interface.
type PaperCatalog interface {
	List(context.Context, string) ([]PaperItem, error)
	Get(context.Context, string, string) (PaperItem, error)
	Pages(context.Context, string, string, int, int) (PaperPages, error)
	CreatePlaceholder(context.Context, string, string, string) (PaperItem, error)
	Count(context.Context, string) (int64, error)
}

// PlanningMaterialService supplies source material to member 2's planning service.
// Callers must pass a project already authorized for the current student.
type PlanningMaterialService interface {
	GetPlanningMaterials(context.Context, string, PlanningMaterialOptions) (PlanningMaterialBundle, error)
}
type Usage struct{ In, Out int }
type ModelRouter interface {
	Stream(context.Context, string, string, string, func(string) error) (*Usage, error)
}
type EvidenceService interface {
	VerifyPage(context.Context, string, Hit) (bool, error)
}
type NoteService interface {
	NoteSearcher
	CreateFromQA(context.Context, string, string) (string, error)
}

// NoteSearcher is provided by the reading/notes domain and preserves source locations.
type NoteSearcher interface {
	Search(context.Context, string, string) ([]SearchHit, error)
}

type SearchHit struct {
	ID       string   `json:"id"`
	Layer    string   `json:"layer"`
	TargetID string   `json:"target_id"`
	Label    string   `json:"label"`
	PageNo   int      `json:"page_no,omitempty"`
	Excerpt  string   `json:"excerpt"`
	Tags     []string `json:"tags,omitempty"`
}
type ScheduleService interface {
	CreateTaskFromSource(context.Context, string, string) (string, error)
}
type CandidateService interface {
	CreateFromCompare(context.Context, string, string) (string, error)
}
