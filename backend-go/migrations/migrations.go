package migrations

import _ "embed"

//go:embed 001_initial.sql
var Initial string

//go:embed 002_planning_ext.sql
var PlanningExt string

//go:embed 003_candidate_review.sql
var CandidateReview string

//go:embed 004_candidate_focus.sql
var CandidateFocus string

//go:embed 005_stage_deliverables.sql
var StageDeliverables string

//go:embed 006_stage_sort_order.sql
var StageSortOrder string

//go:embed 007_planning_guard_and_schedule_detail.sql
var PlanningGuardAndScheduleDetail string
