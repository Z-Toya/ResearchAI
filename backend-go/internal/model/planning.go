package model

type PlanningConfig struct {
	ID                string  `gorm:"column:id;primaryKey" json:"id"`
	ProjectID         string  `gorm:"column:project_id" json:"project_id"`
	MentorMode        string  `gorm:"column:mentor_mode" json:"mentor_mode"`
	ProposalDeadline  *string `gorm:"column:proposal_deadline" json:"proposal_deadline"`
	MidtermDeadline   *string `gorm:"column:midterm_deadline" json:"midterm_deadline"`
	ThesisDeadline    *string `gorm:"column:thesis_deadline" json:"thesis_deadline"`
	DegreeReq         string  `gorm:"column:degree_req" json:"degree_req"`
	GPUSpec           string  `gorm:"column:gpu_spec" json:"gpu_spec"`
	WeeklyHours       *int    `gorm:"column:weekly_hours" json:"weekly_hours"`
	DatasetsJSON      string  `gorm:"column:datasets_json" json:"datasets_json"`
	CareerGoal        string  `gorm:"column:career_goal" json:"career_goal"`
	SkillFocus        string  `gorm:"column:skill_focus" json:"skill_focus"`
	MentorTopicDetail   string  `gorm:"column:mentor_topic_detail" json:"mentor_topic_detail"`
	Keywords            string  `gorm:"column:keywords" json:"keywords"`
	FixedAnalysisJSON   string  `gorm:"column:fixed_analysis_json" json:"fixed_analysis_json"`
	LiteratureGuardJSON string  `gorm:"column:literature_guard_json;default:''" json:"literature_guard_json,omitempty"`
}

func (PlanningConfig) TableName() string { return "planning_configs" }

type CandidateTopic struct {
	ID                   string   `gorm:"column:id;primaryKey" json:"id"`
	ProjectID            string   `gorm:"column:project_id" json:"project_id"`
	Code                 string   `gorm:"column:code" json:"code"`
	Title                string   `gorm:"column:title" json:"title"`
	SourceTag            string   `gorm:"column:source_tag" json:"source_tag"`
	Reason               string   `gorm:"column:reason" json:"reason"`
	GateStatus           string   `gorm:"column:gate_status" json:"gate_status"`
	ScoreMeaning         *float64 `gorm:"column:score_meaning" json:"score_meaning"`
	ScoreInnovation      *float64 `gorm:"column:score_innovation" json:"score_innovation"`
	ScoreFeasibility     *float64 `gorm:"column:score_feasibility" json:"score_feasibility"`
	IsSelected           bool     `gorm:"column:is_selected" json:"is_selected"`
	PendingScope         string   `gorm:"column:pending_scope" json:"-"`
	ScopeBasis           string   `gorm:"column:scope_basis" json:"scope_basis,omitempty"`
	ScoreAdjustmentsJSON string   `gorm:"column:score_adjustments_json;default:'[]'" json:"-"`
	FocusMode            string   `gorm:"column:focus_mode;default:''" json:"focus_mode,omitempty"`
	PlanMetaJSON         string   `gorm:"column:plan_meta_json;default:''" json:"-"`
}

func (CandidateTopic) TableName() string { return "candidate_topics" }

type PlanStage struct {
	ID               string `gorm:"column:id;primaryKey" json:"id"`
	ProjectID        string `gorm:"column:project_id" json:"project_id"`
	TaskCode         string `gorm:"column:task_code" json:"task_code"`
	Title            string `gorm:"column:title" json:"title"`
	WeekRange        string `gorm:"column:week_range" json:"week_range"`
	Deliverable      string `gorm:"column:deliverable" json:"deliverable"`
	Status           string `gorm:"column:status" json:"status"`
	ProgressNote     string `gorm:"column:progress_note" json:"progress_note"`
	PlanVersion      string `gorm:"column:plan_version" json:"plan_version"`
	DeliverablesJSON string `gorm:"column:deliverables_json;default:'[]'" json:"-"`
	SortOrder        int    `gorm:"column:sort_order;default:0" json:"sort_order,omitempty"`
	DetailJSON       string `gorm:"column:detail_json;default:''" json:"-"`
}

func (PlanStage) TableName() string { return "plan_stages" }

type PlanVersion struct {
	ID            string `gorm:"column:id;primaryKey" json:"id"`
	ProjectID     string `gorm:"column:project_id" json:"project_id"`
	VersionTag    string `gorm:"column:version_tag" json:"version_tag"`
	ChangeSummary string `gorm:"column:change_summary" json:"change_summary"`
	SnapshotJSON  string `gorm:"column:snapshot_json" json:"snapshot_json"`
	CreatedAt     string `gorm:"column:created_at" json:"created_at"`
}

func (PlanVersion) TableName() string { return "plan_versions" }

// StageFile is one result file a student archived under a schedule stage.
type StageFile struct {
	ID             string  `gorm:"column:id;primaryKey" json:"id"`
	ProjectID      string  `gorm:"column:project_id" json:"project_id"`
	StageID        string  `gorm:"column:stage_id" json:"stage_id"`
	FileName       string  `gorm:"column:file_name" json:"file_name"`
	StoredPath     string  `gorm:"column:stored_path" json:"-"`
	SizeBytes      int64   `gorm:"column:size_bytes" json:"size_bytes"`
	MimeType       string  `gorm:"column:mime_type" json:"mime_type"`
	Note           string  `gorm:"column:note" json:"note"`
	UploadedBy     string  `gorm:"column:uploaded_by" json:"uploaded_by"`
	CreatedAt      string  `gorm:"column:created_at" json:"created_at"`
	SyncedToMentor bool    `gorm:"column:synced_to_mentor;default:false" json:"synced_to_mentor"`
	SyncedAt       *string `gorm:"column:synced_at" json:"synced_at,omitempty"`
}

func (StageFile) TableName() string { return "stage_files" }
