package model

type Experiment struct {
	ID              string  `gorm:"column:id;primaryKey" json:"id"`
	ProjectID       string  `gorm:"column:project_id" json:"project_id"`
	ExpCode         string  `gorm:"column:exp_code" json:"exp_code"`
	VersionTag      string  `gorm:"column:version_tag" json:"version_tag"`
	Title           string  `gorm:"column:title" json:"title"`
	EnvParams       string  `gorm:"column:env_params" json:"env_params"`
	DatasetVersion  string  `gorm:"column:dataset_version" json:"dataset_version"`
	DatasetVerified bool    `gorm:"column:dataset_verified" json:"dataset_verified"`
	Summary         string  `gorm:"column:summary" json:"summary"`
	DesignAlert     string  `gorm:"column:design_alert" json:"design_alert"`
	SyncedToMentor  bool    `gorm:"column:synced_to_mentor" json:"synced_to_mentor"`
	SyncedAt        *string `gorm:"column:synced_at" json:"synced_at"`
}

func (Experiment) TableName() string { return "experiments" }

type ExperimentMetric struct {
	ID           string   `gorm:"column:id;primaryKey" json:"id"`
	ProjectID    string   `gorm:"column:project_id" json:"project_id"`
	ExperimentID string   `gorm:"column:experiment_id" json:"experiment_id"`
	GroupName    string   `gorm:"column:group_name" json:"group_name"`
	RecallAt10   *float64 `gorm:"column:recall_at_10" json:"recall_at_10"`
	RankAcc      *float64 `gorm:"column:rank_acc" json:"rank_acc"`
	LatencyMS    *float64 `gorm:"column:latency_ms" json:"latency_ms"`
	RemarkTag    string   `gorm:"column:remark_tag" json:"remark_tag"`
	IsOurs       bool     `gorm:"column:is_ours" json:"is_ours"`
}

func (ExperimentMetric) TableName() string { return "experiment_metrics" }

type StageReport struct {
	ID                   string  `gorm:"column:id;primaryKey" json:"id"`
	ProjectID            string  `gorm:"column:project_id" json:"project_id"`
	StageID              string  `gorm:"column:stage_id" json:"stage_id"` // 所属排期阶段，空字符串表示未绑定
	Title                string  `gorm:"column:title" json:"title"`
	BackgroundMd         string  `gorm:"column:background_md" json:"background_md"`
	ResultsMd            string  `gorm:"column:results_md" json:"results_md"`
	NextPlanMd           string  `gorm:"column:next_plan_md" json:"next_plan_md"`
	BoundPaperIDsJSON    string  `gorm:"column:bound_paper_ids_json" json:"bound_paper_ids_json"`
	BoundExpVersionsJSON string  `gorm:"column:bound_exp_versions_json" json:"bound_exp_versions_json"`
	ReviewStatus         string  `gorm:"column:review_status" json:"review_status"`
	SubmittedAt          *string `gorm:"column:submitted_at" json:"submitted_at"`
	SyncedToMentor       bool    `gorm:"column:synced_to_mentor;default:false" json:"synced_to_mentor"`
	SyncedAt             *string `gorm:"column:synced_at" json:"synced_at,omitempty"`
	ModelUsed            string  `gorm:"column:model_used;default:''" json:"model_used,omitempty"`
}

func (StageReport) TableName() string { return "stage_reports" }
