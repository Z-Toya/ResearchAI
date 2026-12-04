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
	CreateFromQA(context.Context, string, string) (string, error)
	Search(context.Context, string, string) ([]string, error)
}
type ScheduleService interface {
	CreateTaskFromSource(context.Context, string, string) (string, error)
}
type QAPlanningIdeaInput struct {
	MessageID              string   `json:"message_id,omitempty"`
	SessionID              string   `json:"session_id,omitempty"`
	Title                  string   `json:"title,omitempty"`
	IdeaSummary            string   `json:"idea_summary,omitempty"`
	WhatToResearch         string   `json:"what_to_research,omitempty"`
	HowToResearch          string   `json:"how_to_research,omitempty"`
	InnovationPoint        string   `json:"innovation_point,omitempty"`
	FeasibilityRationale   string   `json:"feasibility_rationale,omitempty"`
	Keywords               string   `json:"keywords,omitempty"`
	FocusMode              string   `json:"focus_mode,omitempty"`
	AutoSelect             bool     `json:"auto_select,omitempty"`
	BaselineMethods        []string `json:"baseline_methods,omitempty"`
	PrimaryMetrics         []string `json:"primary_metrics,omitempty"`
	RequiredDatasets       []string `json:"required_datasets,omitempty"`
	QuickCheckPassCriteria string   `json:"quick_check_pass_criteria,omitempty"`
}

type QAPlanningIdeaResult struct {
	Target          string            `json:"target"`
	CreatedID       string            `json:"created_id"`
	Title           string            `json:"title"`
	CandidateKind   string            `json:"candidate_kind"`
	IsSelected      bool              `json:"is_selected"`
	FocusMode       string            `json:"focus_mode"`
	DestinationPath string            `json:"destination_path"`
	Candidate       CandidateTopicDTO `json:"candidate"`
}

type CandidateService interface {
	CreateFromCompare(context.Context, string, string) (string, error)
	ImportIdeaFromQA(context.Context, string, string, QAPlanningIdeaInput) (QAPlanningIdeaResult, error)
}
