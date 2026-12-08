package model

type User struct {
	ID           string  `gorm:"column:id;primaryKey" json:"id"`
	LoginName    string  `gorm:"column:login_name" json:"login_name"`
	Name         string  `gorm:"column:name" json:"name"`
	Role         string  `gorm:"column:role" json:"role"`
	Grade        string  `gorm:"column:grade" json:"grade"`
	Major        string  `gorm:"column:major" json:"major"`
	AdvisorID    *string `gorm:"column:advisor_id" json:"advisor_id"`
	Onboarded    bool    `gorm:"column:onboarded;default:false" json:"onboarded"`
	PasswordHash string  `gorm:"column:password_hash" json:"-"`
}

func (User) TableName() string { return "users" }

type Project struct {
	ID                     string  `gorm:"column:id;primaryKey" json:"id"`
	Code                   string  `gorm:"column:code" json:"code"`
	StudentID              string  `gorm:"column:student_id" json:"student_id"`
	MentorID               *string `gorm:"column:mentor_id" json:"mentor_id"`
	Name                   string  `gorm:"column:name" json:"name"`
	Field                  string  `gorm:"column:field" json:"field"`
	GPUSpec                string  `gorm:"column:gpu_spec" json:"gpu_spec"`
	CareerGoal             string  `gorm:"column:career_goal" json:"career_goal"`
	MentorMode             string  `gorm:"column:mentor_mode" json:"mentor_mode"`
	CurrentStageIdx        int     `gorm:"column:current_stage_idx" json:"current_stage_idx"`
	CompletionPct          int     `gorm:"column:completion_pct" json:"completion_pct"`
	ResearchQuestion       string  `gorm:"column:research_question" json:"research_question"`
	Status                 string  `gorm:"column:status" json:"status"`
	ScheduleSyncedToMentor bool    `gorm:"column:schedule_synced_to_mentor;default:false" json:"schedule_synced_to_mentor"`
	ScheduleSyncedVersion  string  `gorm:"column:schedule_synced_version;default:''" json:"schedule_synced_version"`
	ScheduleSyncedAt       *string `gorm:"column:schedule_synced_at" json:"schedule_synced_at,omitempty"`
	SyncedStagesJSON       string  `gorm:"column:synced_stages_json;default:'[]'" json:"-"`
}

func (Project) TableName() string { return "projects" }
