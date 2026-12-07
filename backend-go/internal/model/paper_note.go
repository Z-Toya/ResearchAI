package model

type Paper struct {
	ID           string  `gorm:"column:id;primaryKey" json:"id"`
	ProjectID    string  `gorm:"column:project_id" json:"project_id"`
	Code         string  `gorm:"column:code" json:"code"`
	Title        string  `gorm:"column:title" json:"title"`
	Authors      string  `gorm:"column:authors" json:"authors"`
	Year         string  `gorm:"column:year" json:"year"`
	Venue        string  `gorm:"column:venue" json:"venue"`
	Category     string  `gorm:"column:category" json:"category"`
	TagsJSON     string  `gorm:"column:tags_json;default:[]" json:"-"`
	TagsVersion  int     `gorm:"column:tags_version" json:"-"`
	FileSHA256   *string `gorm:"column:file_sha256" json:"-"`
	FilePath     *string `gorm:"column:file_path" json:"-"`
	PageCount    *int    `gorm:"column:page_count" json:"page_count"`
	DatasetInfo  string  `gorm:"column:dataset_info" json:"dataset_info"`
	ComputeInfo  string  `gorm:"column:compute_info" json:"compute_info"`
	Focus        string  `gorm:"column:focus" json:"focus"`
	Limitation   string  `gorm:"column:limitation" json:"limitation"`
	ParseStatus  string  `gorm:"column:parse_status" json:"parse_status"`
	IndexVersion int     `gorm:"column:index_version" json:"index_version"`
	ParseVersion int     `gorm:"column:parse_version" json:"-"`
	LeaseUntil   *string `gorm:"column:lease_until" json:"lease_until"`
	LastError    string  `gorm:"column:last_error" json:"last_error"`
	IsSample     bool    `gorm:"column:is_sample" json:"is_sample"`
	SourceURL    string  `gorm:"column:source_url" json:"source_url,omitempty"`

	LocalIndexVersion int `gorm:"column:local_index_version;default:0" json:"-"`
}

// PageVersion identifies the text currently available to reading and retrieval.
func (p Paper) PageVersion() int {
	if p.LocalIndexVersion > 0 {
		return p.LocalIndexVersion
	}
	return p.IndexVersion
}

func (Paper) TableName() string { return "papers" }

type PaperPage struct {
	ID            string `gorm:"column:id;primaryKey" json:"id"`
	ProjectID     string `gorm:"column:project_id" json:"project_id"`
	PaperID       string `gorm:"column:paper_id" json:"paper_id"`
	PageNo        int    `gorm:"column:page_no" json:"page_no"`
	Content       string `gorm:"column:content" json:"content"`
	KeyPointsJSON string `gorm:"column:key_points_json" json:"key_points_json"`
}

func (PaperPage) TableName() string { return "paper_pages" }

type Annotation struct {
	ID        string `gorm:"column:id;primaryKey" json:"id"`
	ProjectID string `gorm:"column:project_id" json:"project_id"`
	PaperID   string `gorm:"column:paper_id" json:"paper_id"`
	PageNo    int    `gorm:"column:page_no" json:"page_no"`
	Quote     string `gorm:"column:quote" json:"quote"`
	Comment   string `gorm:"column:comment" json:"comment"`
	TaskRef   string `gorm:"column:task_ref" json:"task_ref"`
	CreatedAt string `gorm:"column:created_at" json:"created_at"`
}

func (Annotation) TableName() string { return "annotations" }

type Note struct {
	ID            string `gorm:"column:id;primaryKey" json:"id"`
	ProjectID     string `gorm:"column:project_id" json:"project_id"`
	NoteType      string `gorm:"column:note_type" json:"note_type"`
	Title         string `gorm:"column:title" json:"title"`
	TaskRef       string `gorm:"column:task_ref" json:"task_ref"`
	PaperRefsJSON string `gorm:"column:paper_refs_json" json:"paper_refs_json"`
	Goal          string `gorm:"column:goal" json:"goal"`
	Setup         string `gorm:"column:setup" json:"setup"`
	Observation   string `gorm:"column:observation" json:"observation"`
	NextStep      string `gorm:"column:next_step" json:"next_step"`
	IsPrivate     bool   `gorm:"column:is_private" json:"is_private"`
	UpdatedAt     string `gorm:"column:updated_at" json:"updated_at"`
}

func (Note) TableName() string { return "notes" }
