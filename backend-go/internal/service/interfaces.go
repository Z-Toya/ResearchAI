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
type Usage struct{ In, Out int }
type ModelRouter interface {
	Stream(context.Context, string, string, string, func(string) error) (*Usage, error)
}
type EvidenceService interface {
	VerifyPage(context.Context, string, Hit) (bool, error)
}
type NoteService interface {
	Search(context.Context, string, string) ([]string, error)
	CreateFromQA(context.Context, string, string) (string, error)
}
type ScheduleService interface {
	CreateTaskFromSource(context.Context, string, string) (string, error)
}
type CandidateService interface {
	CreateFromCompare(context.Context, string, string) (string, error)
}
