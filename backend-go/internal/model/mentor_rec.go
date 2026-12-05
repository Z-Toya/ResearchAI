package model

type MentorFeedback struct {
	ID          string  `gorm:"column:id;primaryKey" json:"id"`
	ProjectID   string  `gorm:"column:project_id" json:"project_id"`
	MentorID    string  `gorm:"column:mentor_id" json:"mentor_id"`
	TargetRef   string  `gorm:"column:target_ref" json:"target_ref"`
	Category    string  `gorm:"column:category" json:"category"`
	Content     string  `gorm:"column:content" json:"content"`
	Status      string  `gorm:"column:status" json:"status"`
	CreatedAt   string  `gorm:"column:created_at" json:"created_at"`
	ConfirmedAt *string `gorm:"column:confirmed_at" json:"confirmed_at"`
}

func (MentorFeedback) TableName() string { return "mentor_feedbacks" }

type Recommendation struct {
	FeedVisible bool    `gorm:"column:feed_visible;default:true" json:"-"`
	ID          string  `gorm:"column:id;primaryKey" json:"id"`
	ProjectID   string  `gorm:"column:project_id" json:"project_id"`
	RecType     string  `gorm:"column:rec_type" json:"rec_type"`
	Title       string  `gorm:"column:title" json:"title"`
	SourceVenue string  `gorm:"column:source_venue" json:"source_venue"`
	PubDate     *string `gorm:"column:pub_date" json:"pub_date"`
	Reason      string  `gorm:"column:reason" json:"reason"`
	TargetTask  string  `gorm:"column:target_task" json:"target_task"`
	Adopted     bool    `gorm:"column:adopted" json:"adopted"`
	AdoptedAt   *string `gorm:"column:adopted_at" json:"adopted_at"`
}

func (Recommendation) TableName() string { return "recommendations" }

type RecommendationFavorite struct {
	ID           string `gorm:"column:id;primaryKey"`
	ProjectID    string `gorm:"column:project_id"`
	SnapshotJSON string `gorm:"column:snapshot_json"`
	CreatedAt    string `gorm:"column:created_at"`
}

func (RecommendationFavorite) TableName() string { return "recommendation_favorites" }
