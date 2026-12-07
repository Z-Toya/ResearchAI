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
	// LocalOnly marks SQL page text without a published Python index.
	LocalOnly bool   `json:"-"`
	Count     int    `json:"page_count"`
	Pages     []Page `json:"pages"`
	Chunks    int    `json:"chunk_count"`
	Version   int    `json:"index_version"`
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

// NoteSearcher is the structured read adapter used by the paper library.
type NoteSearcher interface {
	Search(context.Context, string, string) ([]SearchHit, error)
}

type Usage struct{ In, Out int }
type ModelRouter interface {
	Stream(context.Context, string, string, string, func(string) error) (*Usage, error)
}

// --- 成员 4 导出通用 DTO（与 frontend/src/types/domain.ts 字段精确一致） ---

type CitationRef struct {
	Kind          string `json:"kind"` // paper | experiment | note | stage_file
	TargetID      string `json:"target_id"`
	Label         string `json:"label"`
	PageNo        int    `json:"page_no,omitempty"`
	VersionTag    string `json:"version_tag,omitempty"`
	Excerpt       string `json:"excerpt"`
	Verified      bool   `json:"verified"`
	SourceRemoved bool   `json:"source_removed,omitempty"`
}

type SearchHit struct {
	Tags          []string `json:"tags,omitempty"`
	ID            string   `json:"id"`
	Layer         string   `json:"layer"` // paper | annotation | note
	TargetID      string   `json:"target_id"`
	Label         string   `json:"label"`
	PageNo        int      `json:"page_no,omitempty"`
	HighlightID   string   `json:"highlight_id,omitempty"`
	Excerpt       string   `json:"excerpt"`
	SourceRemoved bool     `json:"source_removed,omitempty"`
}

type ExperimentMetricDTO struct {
	ID         string  `json:"id"`
	GroupName  string  `json:"group_name"`
	RecallAt10 float64 `json:"recall_at_10"`
	RankAcc    float64 `json:"rank_acc"`
	LatencyMS  float64 `json:"latency_ms"`
	RemarkTag  string  `json:"remark_tag"`
	IsOurs     bool    `json:"is_ours"`
}

type ExperimentDTO struct {
	ID              string                `json:"id"`
	ProjectID       string                `json:"project_id"`
	ExpCode         string                `json:"exp_code"`
	VersionTag      string                `json:"version_tag"`
	Title           string                `json:"title"`
	EnvParams       string                `json:"env_params"`
	DatasetVersion  string                `json:"dataset_version"`
	DatasetVerified bool                  `json:"dataset_verified"`
	Summary         string                `json:"summary"`
	DesignAlert     string                `json:"design_alert,omitempty"`
	SyncedToMentor  bool                  `json:"synced_to_mentor"`
	SyncedAt        *string               `json:"synced_at,omitempty"`
	CreatedAt       string                `json:"created_at"`
	Metrics         []ExperimentMetricDTO `json:"metrics"`
}

type StageReportDTO struct {
	ID               string        `json:"id"`
	ProjectID        string        `json:"project_id"`
	StageID          string        `json:"stage_id"` // 所属排期阶段，空字符串表示未绑定
	Title            string        `json:"title"`
	BackgroundMd     string        `json:"background_md"`
	ResultsMd        string        `json:"results_md"`
	NextPlanMd       string        `json:"next_plan_md"`
	BoundPaperIDs    []string      `json:"bound_paper_ids"`
	BoundPaperLabels []string      `json:"bound_paper_labels"`
	BoundExpVersions []string      `json:"bound_exp_versions"`
	PendingExpNote   string        `json:"pending_exp_note,omitempty"`
	ReviewStatus     string        `json:"review_status"`
	SubmittedAt      *string       `json:"submitted_at,omitempty"`
	SyncedToMentor   bool          `json:"synced_to_mentor"`
	SyncedAt         *string       `json:"synced_at,omitempty"`
	Citations        []CitationRef `json:"citations"`
}

// --- 跨成员服务接口 ---

type EvidenceService interface {
	// VerifyPage 核验检索命中页是否存在、已就绪且摘录匹配（向后兼容既有签名）
	VerifyPage(ctx context.Context, projectID string, hit Hit) (bool, error)
	// VerifyPaperExcerpt 核验论文指定页是否存在且 ready，并可选比对摘录是否在页文本内
	VerifyPaperExcerpt(ctx context.Context, projectID, paperID string, pageNo int, excerpt string) (verified bool, sourceRemoved bool, err error)
	// VerifyExperiment 核验实验版本是否存在且属于本课题（支持按 expID 或 expCode+versionTag）
	VerifyExperiment(ctx context.Context, projectID, expID, versionTag string) (verified bool, err error)
	// VerifyNote 核验笔记是否存在且属于本课题
	VerifyNote(ctx context.Context, projectID, noteID string) (verified bool, err error)
	// VerifyAnchors 解析并逐条核验正文中的 [[paper:id:page|label]] / [[exp:id:ver|label]] / [[note:id|label]] 锚点
	VerifyAnchors(ctx context.Context, projectID string, texts ...string) ([]CitationRef, error)
}

type NoteService interface {
	// Search 在本课题批注与笔记中搜索（向后兼容既有签名）
	Search(ctx context.Context, projectID, query string) ([]string, error)
	// CreateFromQA 将本课题已完成的问答消息转存为私有研究笔记（向后兼容既有签名）
	CreateFromQA(ctx context.Context, projectID, qaMessageID string) (string, error)
	// SearchStructured 供三层检索聚合使用（返回 annotation + note 结构化命中）
	SearchStructured(ctx context.Context, projectID, query string, layers []string) ([]SearchHit, error)
}

// ExperimentQueryService 供课题总览与导师只读核查、风险判定调用
type ExperimentQueryService interface {
	ListSyncedExperiments(ctx context.Context, projectID string) ([]ExperimentDTO, error)
	CountExperiments(ctx context.Context, projectID string) (int64, error)
}

// ReportQueryService 供导师端只读核查已提交阶段报告调用
type ReportQueryService interface {
	ListSubmittedReports(ctx context.Context, projectID string) ([]StageReportDTO, error)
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
