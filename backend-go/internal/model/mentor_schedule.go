package model

// MentorScheduleRelease records one immutable, expressly shared schedule.
type MentorScheduleRelease struct {
	ID         string `gorm:"column:id;primaryKey"`
	ProjectID  string `gorm:"column:project_id"`
	VersionTag string `gorm:"column:version_tag"`
	StagesJSON string `gorm:"column:stages_json"`
	SharedAt   string `gorm:"column:shared_at"`
}

func (MentorScheduleRelease) TableName() string { return "mentor_schedule_releases" }
