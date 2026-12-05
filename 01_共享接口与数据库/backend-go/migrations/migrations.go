package migrations

import _ "embed"

//go:embed 001_initial.sql
var Initial string

//go:embed 002_paper_jobs.sql
var PaperJobs string

//go:embed 003_paper_tags.sql
var PaperTags string
