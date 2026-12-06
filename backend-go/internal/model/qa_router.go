package model

type QASession struct {
	Archived  bool    `gorm:"column:archived" json:"archived"`
	DeletedAt *string `gorm:"column:deleted_at" json:"-"`
	ID        string  `gorm:"column:id;primaryKey" json:"id"`
	ProjectID string  `gorm:"column:project_id" json:"project_id"`
	Title     string  `gorm:"column:title" json:"title"`
	UpdatedAt string  `gorm:"column:updated_at" json:"updated_at"`
}

func (QASession) TableName() string { return "qa_sessions" }

type QAMessage struct {
	ErrorMessage    string   `gorm:"column:error_message" json:"error_message"`
	ID              string   `gorm:"column:id;primaryKey" json:"id"`
	ProjectID       string   `gorm:"column:project_id" json:"project_id"`
	SessionID       string   `gorm:"column:session_id" json:"session_id"`
	ClientRequestID string   `gorm:"column:client_request_id" json:"client_request_id"`
	InputHash       string   `gorm:"column:input_hash" json:"input_hash"`
	StartedAt       string   `gorm:"column:started_at" json:"started_at"`
	Role            string   `gorm:"column:role" json:"role"`
	Status          string   `gorm:"column:status" json:"status"`
	Content         string   `gorm:"column:content" json:"content"`
	CitationsJSON   string   `gorm:"column:citations_json" json:"citations_json"`
	TraceJSON       string   `gorm:"column:trace_json" json:"trace_json"`
	ModelTier       string   `gorm:"column:model_tier" json:"model_tier"`
	ModelName       string   `gorm:"column:model_name;default:''" json:"model_name"`
	LatencyMS       int      `gorm:"column:latency_ms" json:"latency_ms"`
	TokensIn        *int     `gorm:"column:tokens_in" json:"tokens_in"`
	TokensOut       *int     `gorm:"column:tokens_out" json:"tokens_out"`
	CostCNY         *float64 `gorm:"column:cost_cny" json:"cost_cny"`
	CostComplete    bool     `gorm:"column:cost_complete" json:"cost_complete"`
	IsMock          bool     `gorm:"column:is_mock" json:"is_mock"`
}

func (QAMessage) TableName() string { return "qa_messages" }

type ChapterCache struct {
	ProjectID    string `gorm:"column:project_id;primaryKey" json:"project_id"`
	CacheKey     string `gorm:"column:cache_key;primaryKey" json:"cache_key"`
	PaperID      string `gorm:"column:paper_id" json:"paper_id"`
	IndexVersion int    `gorm:"column:index_version" json:"index_version"`
	SummaryText  string `gorm:"column:summary_text" json:"summary_text"`
	HitCount     int    `gorm:"column:hit_count" json:"hit_count"`
	ExpiresAt    string `gorm:"column:expires_at" json:"expires_at"`
}

func (ChapterCache) TableName() string { return "chapter_caches" }

type ModelCallLog struct {
	ID           string   `gorm:"column:id;primaryKey" json:"id"`
	ProjectID    string   `gorm:"column:project_id" json:"project_id"`
	CallID       string   `gorm:"column:call_id" json:"call_id"`
	AttemptNo    int      `gorm:"column:attempt_no" json:"attempt_no"`
	TraceID      string   `gorm:"column:trace_id" json:"trace_id"`
	MessageID    *string  `gorm:"column:message_id" json:"message_id"`
	Scene        string   `gorm:"column:scene" json:"scene"`
	ModelTier    string   `gorm:"column:model_tier" json:"model_tier"`
	ProviderUsed string   `gorm:"column:provider_used" json:"provider_used"`
	ModelName    string   `gorm:"column:model_name" json:"model_name"`
	IsFallback   bool     `gorm:"column:is_fallback" json:"is_fallback"`
	IsMock       bool     `gorm:"column:is_mock" json:"is_mock"`
	Status       string   `gorm:"column:status" json:"status"`
	UsageSource  string   `gorm:"column:usage_source" json:"usage_source"`
	PriceVersion string   `gorm:"column:price_version" json:"price_version"`
	TokensIn     *int     `gorm:"column:tokens_in" json:"tokens_in"`
	TokensOut    *int     `gorm:"column:tokens_out" json:"tokens_out"`
	CostCNY      *float64 `gorm:"column:cost_cny" json:"cost_cny"`
	LatencyMS    int      `gorm:"column:latency_ms" json:"latency_ms"`
}

func (ModelCallLog) TableName() string { return "model_call_logs" }
