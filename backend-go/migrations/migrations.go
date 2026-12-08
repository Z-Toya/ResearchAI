package migrations

import _ "embed"

//go:embed 001_initial.sql
var Initial string

//go:embed 002_stage_files.sql
var StageFiles string

//go:embed 003_report_stage.sql
var ReportStage string

//go:embed 004_planning_ext.sql
var PlanningExt string

//go:embed 005_candidate_review.sql
var CandidateReview string

//go:embed 006_candidate_focus.sql
var CandidateFocus string

//go:embed 007_stage_deliverables.sql
var StageDeliverables string

//go:embed 008_stage_sort_order.sql
var StageSortOrder string

//go:embed 009_planning_guard_and_schedule_detail.sql
var PlanningGuardAndScheduleDetail string

//go:embed 010_sessions_favorites.sql
var SessionsFavorites string

//go:embed 011_paper_jobs.sql
var PaperJobs string

//go:embed 012_paper_tags.sql
var PaperTags string

//go:embed 013_integration_fixes.sql
var IntegrationFixes string

//go:embed 014_paper_source_url.sql
var PaperSourceURL string

//go:embed 015_mentor_schedule_releases.sql
var MentorScheduleReleases string

//go:embed 016_local_index_version.sql
var LocalIndexVersion string
