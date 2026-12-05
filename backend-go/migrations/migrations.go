package migrations

import _ "embed"

//go:embed 001_initial.sql
var Initial string

//go:embed 002_stage_files.sql
var StageFiles string

//go:embed 003_report_stage.sql
var ReportStage string
