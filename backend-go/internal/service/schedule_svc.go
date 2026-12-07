package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"researchai/internal/model"
)

func PlanningNotReady(msg string) error {
	return &AppError{Status: 400, Code: 40010, Message: msg}
}

type StageDeliverableDTO struct {
	ID             string `json:"id"`
	StageID        string `json:"stage_id"`
	Filename       string `json:"filename"`
	MimeType       string `json:"mime_type"`
	SizeBytes      int64  `json:"size_bytes"`
	Note           string `json:"note,omitempty"`
	TextExcerpt    string `json:"text_excerpt,omitempty"`
	SourceType     string `json:"source_type,omitempty"`
	SourceExpID    string `json:"source_exp_id,omitempty"`
	VersionTag     string `json:"version_tag,omitempty"`
	SyncedToMentor bool   `json:"synced_to_mentor"`
	SyncedAt       string `json:"synced_at,omitempty"`
	UploadedAt     string `json:"uploaded_at"`
	FileURL        string `json:"file_url"`
}

type storedDeliverable struct {
	ID             string `json:"id"`
	Filename       string `json:"filename"`
	MimeType       string `json:"mime_type"`
	SizeBytes      int64  `json:"size_bytes"`
	Note           string `json:"note,omitempty"`
	TextExcerpt    string `json:"text_excerpt,omitempty"`
	SourceType     string `json:"source_type,omitempty"`
	SourceExpID    string `json:"source_exp_id,omitempty"`
	VersionTag     string `json:"version_tag,omitempty"`
	SyncedToMentor bool   `json:"synced_to_mentor,omitempty"`
	SyncedAt       string `json:"synced_at,omitempty"`
	StorageName    string `json:"storage_name"`
	UploadedAt     string `json:"uploaded_at"`
}

type LinkedExperimentRefDTO struct {
	ID              string `json:"id"`
	ExpCode         string `json:"exp_code"`
	VersionTag      string `json:"version_tag"`
	Title           string `json:"title"`
	DatasetVerified bool   `json:"dataset_verified"`
	SyncedToMentor  bool   `json:"synced_to_mentor"`
	Summary         string `json:"summary"`
	DesignAlert     string `json:"design_alert,omitempty"`
}

type MentorStageReviewDTO struct {
	FeedbackID  string `json:"feedback_id,omitempty"`
	MentorName  string `json:"mentor_name,omitempty"`
	Verdict     string `json:"verdict"` // "accepted" | "needs_revision" | "pending_review" | "not_reviewed"
	VerdictNote string `json:"verdict_note,omitempty"`
	Status      string `json:"status,omitempty"` // "unread" | "confirmed"
	CreatedAt   string `json:"created_at,omitempty"`
}

type StageVerificationSummaryDTO struct {
	ExpectedDeliverable string                   `json:"expected_deliverable"`
	SubmittedCount      int                      `json:"submitted_count"`
	SubmittedNames      []string                 `json:"submitted_names,omitempty"`
	LinkedExperiments   []LinkedExperimentRefDTO `json:"linked_experiments,omitempty"`
	MentorReview        MentorStageReviewDTO     `json:"mentor_review"`
	OverallStatus       string                   `json:"overall_status"` // "accepted" | "needs_revision" | "awaiting_review" | "in_progress" | "pending_submission"
	NextActions         []string                 `json:"next_actions"`
}

type ScheduleTaskDiffItemDTO struct {
	StageID        string `json:"stage_id,omitempty"`
	ChangeType     string `json:"change_type"` // "added" | "removed" | "delayed" | "rescheduled" | "deliverable_changed" | "status_changed" | "renumbered"
	TaskCode       string `json:"task_code"`
	PrevTaskCode   string `json:"prev_task_code,omitempty"`
	Title          string `json:"title"`
	PrevTitle      string `json:"prev_title,omitempty"`
	OldWeekRange   string `json:"old_week_range,omitempty"`
	NewWeekRange   string `json:"new_week_range,omitempty"`
	DelayWeeks     int    `json:"delay_weeks,omitempty"`
	OldDeliverable string `json:"old_deliverable,omitempty"`
	NewDeliverable string `json:"new_deliverable,omitempty"`
	OldStatus      string `json:"old_status,omitempty"`
	NewStatus      string `json:"new_status,omitempty"`
	Detail         string `json:"detail"`
}

type ScheduleVersionDiffDTO struct {
	FromVersion        string                    `json:"from_version"`
	ToVersion          string                    `json:"to_version"`
	AddedCount         int                       `json:"added_count"`
	RemovedCount       int                       `json:"removed_count"`
	DelayedCount       int                       `json:"delayed_count"`
	DeliverableChanged int                       `json:"deliverable_changed"`
	RenumberedCount    int                       `json:"renumbered_count"`
	StatusChanged      int                       `json:"status_changed"`
	Summary            string                    `json:"summary"`
	Changes            []ScheduleTaskDiffItemDTO `json:"changes"`
}

type PlanStageDTO struct {
	ID                 string                       `json:"id"`
	ProjectID          string                       `json:"project_id"`
	TaskCode           string                       `json:"task_code"`
	Title              string                       `json:"title"`
	WeekRange          string                       `json:"week_range"`
	StartSlot          int                          `json:"start_slot"`
	SpanSlots          int                          `json:"span_slots"`
	Deliverable        string                       `json:"deliverable"`
	Status             string                       `json:"status"`
	ProgressNote       string                       `json:"progress_note"`
	PlanVersion        string                       `json:"plan_version"`
	PlanningBasis      string                       `json:"planning_basis,omitempty"`
	QuickValidation    string                       `json:"quick_validation,omitempty"`
	WorkMilestones     []string                     `json:"work_milestones,omitempty"`
	DetailedWork       string                       `json:"detailed_work,omitempty"`
	AcceptanceCriteria *StageAcceptanceCriteriaDTO  `json:"acceptance_criteria,omitempty"`
	Verification       *StageVerificationSummaryDTO `json:"verification,omitempty"`
	Deliverables       []StageDeliverableDTO        `json:"deliverables"`
}

type SnapshotTaskDTO struct {
	StageID            string                      `json:"stage_id,omitempty"`
	TaskCode           string                      `json:"task_code"`
	Title              string                      `json:"title"`
	Status             string                      `json:"status"`
	WeekRange          *string                     `json:"week_range,omitempty"`
	Deliverable        *string                     `json:"deliverable,omitempty"`
	ProgressNote       *string                     `json:"progress_note,omitempty"`
	QuickValidation    *string                     `json:"quick_validation,omitempty"`
	WorkMilestones     []string                    `json:"work_milestones,omitempty"`
	AcceptanceCriteria *StageAcceptanceCriteriaDTO `json:"acceptance_criteria,omitempty"`
}

type PlanVersionDTO struct {
	ID               string                  `json:"id"`
	VersionTag       string                  `json:"version_tag"`
	ChangeSummary    string                  `json:"change_summary"`
	CreatedAt        string                  `json:"created_at"`
	SnapshotTasks    []SnapshotTaskDTO       `json:"snapshot_tasks"`
	DiffFromPrevious *ScheduleVersionDiffDTO `json:"diff_from_previous,omitempty"`
}

type ScheduleResponseDTO struct {
	ProjectID      string         `json:"project_id"`
	CurrentVersion string         `json:"current_version"`
	Stages         []PlanStageDTO `json:"stages"`
}

type UpdateScheduleInput struct {
	BaseVersion   string         `json:"base_version"`
	ChangeSummary string         `json:"change_summary"`
	ResetLocked   bool           `json:"reset_locked,omitempty"`
	Stages        []PlanStageDTO `json:"stages"`
}

type ScheduleManager struct {
	DB        *gorm.DB
	UploadDir string
}

var _ ScheduleService = (*ScheduleManager)(nil)

func NewScheduleManager(db *gorm.DB) *ScheduleManager {
	return &ScheduleManager{DB: db}
}

func NewScheduleManagerWithUpload(db *gorm.DB, uploadDir string) *ScheduleManager {
	return &ScheduleManager{DB: db, UploadDir: uploadDir}
}

func (s *ScheduleManager) uploadRoot() string {
	if strings.TrimSpace(s.UploadDir) != "" {
		return s.UploadDir
	}
	return filepath.Join(os.TempDir(), "researchai-uploads")
}

var (
	digitsRe  = regexp.MustCompile(`\d+`)
	versionRe = regexp.MustCompile(`^[vV]?(\d+)(?:\.(\d+))?$`)
)

func isValidTaskStatus(status string) bool {
	switch status {
	case "done", "in_progress", "refining", "pending":
		return true
	default:
		return false
	}
}

func defaultProgressNote(status string) string {
	switch status {
	case "done":
		return "已完成"
	case "in_progress":
		return "进行中"
	case "refining":
		return "细化中"
	default:
		return "待开展"
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// DeriveSlots maps a human-readable week_range to the 6-column timeline (0..5, span 1..6).
// Columns: 0=第1—2周, 1=第3—4周, 2=第5—6周, 3=第7—8周, 4=第9—10周, 5=开题节点.
func DeriveSlots(weekRange string) (int, int) {
	trimmed := strings.TrimSpace(weekRange)
	if trimmed == "" {
		return 0, 1
	}
	hasMilestone := strings.Contains(trimmed, "开题") || strings.Contains(trimmed, "节点")
	matches := digitsRe.FindAllString(trimmed, -1)
	if len(matches) == 0 {
		if hasMilestone {
			return 5, 1
		}
		return 0, 1
	}
	w1, _ := strconv.Atoi(matches[0])
	if hasMilestone {
		start := clampInt((w1-1)/2, 0, 5)
		return start, 5 - start + 1
	}
	if len(matches) >= 2 {
		w2, _ := strconv.Atoi(matches[1])
		if w2 < w1 {
			w2 = w1
		}
		// Keep seeded "第8—10周" aligned with the final two timeline columns (4..5).
		if w1 == 8 && w2 == 10 {
			return 4, 2
		}
		start := clampInt((w1-1)/2, 0, 5)
		end := clampInt((w2-1)/2, start, 5)
		return start, end - start + 1
	}
	start := clampInt((w1-1)/2, 0, 5)
	return start, 1
}

// SlotsToWeekRange synthesizes a canonical week_range string from 0..5 timeline slots.
func SlotsToWeekRange(startSlot, spanSlots int) string {
	start := clampInt(startSlot, 0, 5)
	span := clampInt(spanSlots, 1, 6-start)
	end := start + span - 1
	if start == 5 {
		return "开题节点"
	}
	startWeek := start*2 + 1
	if end == 5 {
		endWeek := 10
		if start == 4 {
			return "第9—10周·开题节点"
		}
		return fmt.Sprintf("第%d—%d周·开题节点", startWeek, endWeek)
	}
	endWeek := (end + 1) * 2
	return fmt.Sprintf("第%d—%d周", startWeek, endWeek)
}

func sortPlanVersionsDesc(versions []model.PlanVersion) {
	sort.SliceStable(versions, func(i, j int) bool {
		mi, ni, oki := parseScheduleVersionTag(versions[i].VersionTag)
		mj, nj, okj := parseScheduleVersionTag(versions[j].VersionTag)
		if oki && okj {
			if mi != mj {
				return mi > mj
			}
			if ni != nj {
				return ni > nj
			}
		}
		if versions[i].CreatedAt != versions[j].CreatedAt {
			return versions[i].CreatedAt > versions[j].CreatedAt
		}
		return versions[i].ID > versions[j].ID
	})
}

func latestVersionTag(versions []model.PlanVersion, stages []model.PlanStage) string {
	if len(versions) > 0 {
		sorted := make([]model.PlanVersion, len(versions))
		copy(sorted, versions)
		sortPlanVersionsDesc(sorted)
		return sorted[0].VersionTag
	}
	bestMajor, bestMinor := -1, -1
	bestTag := ""
	for _, st := range stages {
		if st.PlanVersion == "" {
			continue
		}
		if maj, min, ok := parseScheduleVersionTag(st.PlanVersion); ok {
			if maj > bestMajor || (maj == bestMajor && min > bestMinor) {
				bestMajor, bestMinor, bestTag = maj, min, st.PlanVersion
			}
		} else if bestTag == "" {
			bestTag = st.PlanVersion
		}
	}
	if bestTag != "" {
		return bestTag
	}
	return "v0.0"
}

func nextVersionTag(versions []model.PlanVersion, stages []model.PlanStage) string {
	maxMajor := 0
	for _, v := range versions {
		if maj, _, ok := parseScheduleVersionTag(v.VersionTag); ok && maj > maxMajor {
			maxMajor = maj
		}
	}
	for _, st := range stages {
		if maj, _, ok := parseScheduleVersionTag(st.PlanVersion); ok && maj > maxMajor {
			maxMajor = maj
		}
	}
	return fmt.Sprintf("v%d.0", maxMajor+1)
}

func sortPlanStages(stages []model.PlanStage) {
	sort.SliceStable(stages, func(i, j int) bool {
		if stages[i].SortOrder > 0 && stages[j].SortOrder > 0 && stages[i].SortOrder != stages[j].SortOrder {
			return stages[i].SortOrder < stages[j].SortOrder
		}
		si, _ := DeriveSlots(stages[i].WeekRange)
		sj, _ := DeriveSlots(stages[j].WeekRange)
		if si != sj {
			return si < sj
		}
		if stages[i].TaskCode != stages[j].TaskCode {
			return stages[i].TaskCode < stages[j].TaskCode
		}
		return stages[i].ID < stages[j].ID
	})
}

func parseStoredDeliverables(raw string) []storedDeliverable {
	items := []storedDeliverable{}
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" && trimmed != "[]" {
		_ = json.Unmarshal([]byte(trimmed), &items)
	}
	if items == nil {
		return []storedDeliverable{}
	}
	return items
}

func parseStageDeliverables(projectID, stageID, raw string) []StageDeliverableDTO {
	stored := parseStoredDeliverables(raw)
	out := make([]StageDeliverableDTO, 0, len(stored))
	for _, it := range stored {
		srcType := it.SourceType
		if srcType == "" {
			srcType = "upload"
		}
		out = append(out, StageDeliverableDTO{
			ID:             it.ID,
			StageID:        stageID,
			Filename:       it.Filename,
			MimeType:       it.MimeType,
			SizeBytes:      it.SizeBytes,
			Note:           it.Note,
			TextExcerpt:    it.TextExcerpt,
			SourceType:     srcType,
			SourceExpID:    it.SourceExpID,
			VersionTag:     it.VersionTag,
			SyncedToMentor: it.SyncedToMentor,
			SyncedAt:       it.SyncedAt,
			UploadedAt:     it.UploadedAt,
			FileURL:        fmt.Sprintf("/api/v1/projects/%s/stages/%s/deliverables/%s/file", projectID, stageID, it.ID),
		})
	}
	return out
}

func toPlanStageDTOWithIndex(st model.PlanStage, idx int) PlanStageDTO {
	start, span := DeriveSlots(st.WeekRange)
	detail := parseStageDetailMeta(st.DetailJSON)
	if detail.QuickValidation == "" && len(detail.WorkMilestones) == 0 && detail.DetailedWork == "" {
		detail = buildDefaultStageDetail(st.TaskCode, st.Title, st.WeekRange, st.Deliverable, "", "", "", "", idx)
	}
	return PlanStageDTO{
		ID:                 st.ID,
		ProjectID:          st.ProjectID,
		TaskCode:           st.TaskCode,
		Title:              st.Title,
		WeekRange:          st.WeekRange,
		StartSlot:          start,
		SpanSlots:          span,
		Deliverable:        st.Deliverable,
		Status:             st.Status,
		ProgressNote:       st.ProgressNote,
		PlanVersion:        st.PlanVersion,
		PlanningBasis:      detail.PlanningBasis,
		QuickValidation:    detail.QuickValidation,
		WorkMilestones:     detail.WorkMilestones,
		DetailedWork:       detail.DetailedWork,
		AcceptanceCriteria: detail.AcceptanceCriteria,
		Deliverables:       parseStageDeliverables(st.ProjectID, st.ID, st.DeliverablesJSON),
	}
}

func toPlanStageDTO(st model.PlanStage) PlanStageDTO {
	return toPlanStageDTOWithIndex(st, 0)
}

func toSnapshotTasks(stages []model.PlanStage) []SnapshotTaskDTO {
	out := make([]SnapshotTaskDTO, 0, len(stages))
	for _, st := range stages {
		detail := parseStageDetailMeta(st.DetailJSON)
		var qvPtr *string
		if detail.QuickValidation != "" {
			qv := detail.QuickValidation
			qvPtr = &qv
		}
		out = append(out, SnapshotTaskDTO{
			StageID:            st.ID,
			TaskCode:           st.TaskCode,
			Title:              st.Title,
			Status:             st.Status,
			WeekRange:          &st.WeekRange,
			Deliverable:        &st.Deliverable,
			ProgressNote:       &st.ProgressNote,
			QuickValidation:    qvPtr,
			WorkMilestones:     detail.WorkMilestones,
			AcceptanceCriteria: detail.AcceptanceCriteria,
		})
	}
	return out
}

func scheduleProgressForStatuses(statuses []string) (pct, stageIdx int) {
	if len(statuses) == 0 {
		return 0, 0
	}
	totalScore := 0
	for _, status := range statuses {
		switch status {
		case "done":
			totalScore += 100
		case "in_progress":
			totalScore += 50
		case "refining":
			totalScore += 25
		}
	}
	pct = totalScore / len(statuses)
	switch {
	case pct >= 100:
		stageIdx = 4
	case pct >= 75:
		stageIdx = 3
	case pct >= 40:
		stageIdx = 2
	case pct >= 15:
		stageIdx = 1
	}
	return pct, stageIdx
}

func scheduleProgress(stages []model.PlanStage) (pct, stageIdx int) {
	statuses := make([]string, 0, len(stages))
	for _, stage := range stages {
		statuses = append(statuses, stage.Status)
	}
	return scheduleProgressForStatuses(statuses)
}

func syncProjectProgress(tx *gorm.DB, projectID string, stages []model.PlanStage) error {
	pct, stageIdx := scheduleProgress(stages)
	return tx.Table("projects").Where("id = ?", projectID).Updates(map[string]any{
		"completion_pct":    pct,
		"current_stage_idx": stageIdx,
	}).Error
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate key")
}

type scheduleState struct {
	stages   []model.PlanStage
	versions []model.PlanVersion
}

func lockProject(tx *gorm.DB, projectID string) error {
	// Take the project row lock on PostgreSQL and the write lock on SQLite before reading project-scoped records.
	result := tx.Exec("UPDATE projects SET current_stage_idx = current_stage_idx WHERE id = ?", projectID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return NotFound("课题不存在")
	}
	return nil
}

func readScheduleState(db *gorm.DB, projectID string) (scheduleState, error) {
	var state scheduleState
	// Read versions first so an overlapping commit cannot attach a newer version to older tasks.
	if err := db.Scopes(model.ScopeByProject(projectID)).Find(&state.versions).Error; err != nil {
		return state, err
	}
	err := db.Scopes(model.ScopeByProject(projectID)).Find(&state.stages).Error
	return state, err
}

func (state scheduleState) currentVersion() string {
	return latestVersionTag(state.versions, state.stages)
}

func saveScheduleVersion(tx *gorm.DB, projectID string, previous scheduleState, stages []model.PlanStage, summary string) (string, error) {
	return saveScheduleVersionOpts(tx, projectID, previous, stages, summary, false)
}

func saveScheduleVersionOpts(tx *gorm.DB, projectID string, previous scheduleState, stages []model.PlanStage, summary string, allowDeleteDone bool) (string, error) {
	version := nextVersionTag(previous.versions, previous.stages)
	sortPlanStages(stages)
	snapshot, err := json.Marshal(toSnapshotTasks(stages))
	if err != nil {
		return "", err
	}
	record := model.PlanVersion{
		ID:            "pv-" + model.ID()[:10],
		ProjectID:     projectID,
		VersionTag:    version,
		ChangeSummary: summary,
		SnapshotJSON:  string(snapshot),
		CreatedAt:     model.Now(),
	}
	if err := tx.Create(&record).Error; err != nil {
		if isUniqueViolation(err) {
			return "", Conflict("计划已被更新，请刷新后再改")
		}
		return "", err
	}

	existing := make(map[string]model.PlanStage, len(previous.stages))
	for _, task := range previous.stages {
		existing[task.ID] = task
	}

	for i := range stages {
		task := &stages[i]
		task.PlanVersion = version
		if strings.TrimSpace(task.DeliverablesJSON) == "" {
			task.DeliverablesJSON = "[]"
		}
		old, found := existing[task.ID]
		if !found {
			if err := tx.Create(task).Error; err != nil {
				return "", err
			}
			continue
		}
		if task.DeliverablesJSON == "[]" && strings.TrimSpace(old.DeliverablesJSON) != "" {
			task.DeliverablesJSON = old.DeliverablesJSON
		}
		delete(existing, task.ID)
		query := tx.Model(&model.PlanStage{}).Where("project_id = ? AND id = ?", projectID, task.ID)
		old.PlanVersion = version
		if old == *task {
			if err := query.Update("plan_version", version).Error; err != nil {
				return "", err
			}
			continue
		}
		if err := query.Updates(map[string]any{
			"task_code": task.TaskCode, "title": task.Title, "week_range": task.WeekRange,
			"deliverable": task.Deliverable, "status": task.Status,
			"progress_note": task.ProgressNote, "plan_version": version,
			"deliverables_json": task.DeliverablesJSON, "sort_order": task.SortOrder,
			"detail_json": task.DetailJSON,
		}).Error; err != nil {
			return "", err
		}
	}

	if len(existing) > 0 {
		var removed []string
		for id, old := range existing {
			if old.Status == "done" && !allowDeleteDone {
				return "", BadRequest(fmt.Sprintf("已完成任务 %s 不可删除", old.TaskCode))
			}
			removed = append(removed, id)
		}
		if err := tx.Where("project_id = ? AND id IN ?", projectID, removed).Delete(&model.PlanStage{}).Error; err != nil {
			return "", err
		}
	}
	return version, syncProjectProgress(tx, projectID, stages)
}

func scheduleResponse(projectID, version string, stages []model.PlanStage) ScheduleResponseDTO {
	dtos := make([]PlanStageDTO, 0, len(stages))
	for i, task := range stages {
		dtos = append(dtos, toPlanStageDTOWithIndex(task, i))
	}
	return ScheduleResponseDTO{ProjectID: projectID, CurrentVersion: version, Stages: dtos}
}

func (s *ScheduleManager) GetSchedule(ctx context.Context, projectID string) (ScheduleResponseDTO, error) {
	return s.GetScheduleWithScope(ctx, projectID, false)
}

// Persist explicitly shared details, but never embed live files or permissions
// in a release. Current file visibility is still checked separately.
type mentorReleaseStage struct {
	model.PlanStage
	ReleasedDetail string `json:"detail_json,omitempty"`
}

// decodeSyncedScheduleSnapshot distinguishes a shared empty list from a missing
// or invalid snapshot. A mentor view must never substitute the live schedule.
func decodeSyncedScheduleSnapshot(raw, projectID string) ([]model.PlanStage, bool) {
	var released []mentorReleaseStage
	if err := json.Unmarshal([]byte(raw), &released); err != nil || released == nil {
		return nil, false
	}
	stages := make([]model.PlanStage, 0, len(released))
	for _, releasedStage := range released {
		stage := releasedStage.PlanStage
		if strings.TrimSpace(stage.ID) == "" || (stage.ProjectID != "" && stage.ProjectID != projectID) {
			return nil, false
		}
		stage.DetailJSON = releasedStage.ReleasedDetail
		stages = append(stages, stage)
	}
	return stages, true
}

func overlaySyncedStageDeliverables(stages, liveStages []model.PlanStage) {
	// Only already shared stages are eligible. Each caller still filters
	// individual items through the mentor-visible deliverable policy.
	liveByID := make(map[string]string, len(liveStages))
	for _, stage := range liveStages {
		liveByID[stage.ID] = stage.DeliverablesJSON
	}
	for i := range stages {
		if deliverables, ok := liveByID[stages[i].ID]; ok && strings.TrimSpace(deliverables) != "" {
			stages[i].DeliverablesJSON = deliverables
		}
	}
}

func (s *ScheduleManager) GetScheduleWithScope(ctx context.Context, projectID string, onlySyncedExps bool) (ScheduleResponseDTO, error) {
	db := s.DB.WithContext(ctx)
	if onlySyncedExps {
		var proj model.Project
		if err := db.Where("id = ?", projectID).Take(&proj).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ScheduleResponseDTO{}, NotFound("课题不存在")
			}
			return ScheduleResponseDTO{}, err
		}
		release, stages, valid, err := readLatestMentorScheduleRelease(db, projectID)
		if err != nil {
			return ScheduleResponseDTO{}, err
		}
		if !valid {
			return scheduleResponse(projectID, "", nil), nil
		}
		if len(stages) != 0 {
			var liveStages []model.PlanStage
			if err := db.Select("id", "deliverables_json").Scopes(model.ScopeByProject(projectID)).Find(&liveStages).Error; err != nil {
				return ScheduleResponseDTO{}, err
			}
			overlaySyncedStageDeliverables(stages, liveStages)
			sortPlanStages(stages)
		}
		resp := scheduleResponse(projectID, release.VersionTag, stages)
		s.hydrateScheduleVerification(ctx, projectID, &resp, true)
		return resp, nil
	}
	state, err := readScheduleState(db, projectID)
	if err != nil {
		return ScheduleResponseDTO{}, err
	}
	sortPlanStages(state.stages)
	resp := scheduleResponse(projectID, state.currentVersion(), state.stages)
	s.hydrateScheduleVerification(ctx, projectID, &resp, false)
	return resp, nil
}

func (s *ScheduleManager) ListVersions(ctx context.Context, projectID string) ([]PlanVersionDTO, error) {
	return s.listVersions(ctx, projectID, nil)
}

func (s *ScheduleManager) listVersions(ctx context.Context, projectID string, sharedNotes map[string]bool) ([]PlanVersionDTO, error) {
	var versions []model.PlanVersion
	if err := s.DB.WithContext(ctx).Scopes(model.ScopeByProject(projectID)).Find(&versions).Error; err != nil {
		return nil, err
	}
	sortPlanVersionsDesc(versions)
	out := make([]PlanVersionDTO, 0, len(versions))
	for _, v := range versions {
		tasks := []SnapshotTaskDTO{}
		if strings.TrimSpace(v.SnapshotJSON) != "" {
			_ = json.Unmarshal([]byte(v.SnapshotJSON), &tasks)
		}
		pruneMentorSnapshotNotes(tasks, sharedNotes)
		out = append(out, PlanVersionDTO{
			ID:            v.ID,
			VersionTag:    v.VersionTag,
			ChangeSummary: v.ChangeSummary,
			CreatedAt:     v.CreatedAt,
			SnapshotTasks: tasks,
		})
	}
	return withScheduleVersionDiffs(out), nil
}

func pruneMentorSnapshotNotes(tasks []SnapshotTaskDTO, sharedNotes map[string]bool) {
	if sharedNotes == nil {
		return
	}
	for i := range tasks {
		if note := tasks[i].ProgressNote; note != nil {
			visible := mentorProgressNote(*note, tasks[i].Status, sharedNotes)
			tasks[i].ProgressNote = &visible
		}
	}
}

func withScheduleVersionDiffs(versions []PlanVersionDTO) []PlanVersionDTO {
	for i := 0; i+1 < len(versions); i++ {
		diff := computeScheduleVersionDiff(versions[i+1], versions[i])
		versions[i].DiffFromPrevious = &diff
	}
	return versions
}

// No legacy fields prove an explicit share: older file and archive actions
// could populate the same fields. Require a new explicit release instead.
func readLatestMentorScheduleRelease(db *gorm.DB, projectID string) (model.MentorScheduleRelease, []model.PlanStage, bool, error) {
	var release model.MentorScheduleRelease
	if err := db.Where("project_id = ?", projectID).Order("shared_at DESC, id DESC").Take(&release).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return release, nil, false, nil
		}
		return release, nil, false, err
	}
	stages, valid := decodeSyncedScheduleSnapshot(release.StagesJSON, projectID)
	if !valid || strings.TrimSpace(release.VersionTag) == "" {
		return model.MentorScheduleRelease{}, nil, false, nil
	}
	return release, stages, true, nil
}

func recordMentorScheduleRelease(tx *gorm.DB, projectID string, state scheduleState) error {
	// Fixed-width timestamps sort chronologically even when adjacent writes
	// have a different number of significant fractional digits.
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	released := make([]mentorReleaseStage, 0, len(state.stages))
	for _, stage := range state.stages {
		released = append(released, mentorReleaseStage{PlanStage: stage, ReleasedDetail: stage.DetailJSON})
	}
	encoded, err := json.Marshal(released)
	if err != nil {
		return err
	}
	version := state.currentVersion()
	prior, _, _, err := readLatestMentorScheduleRelease(tx, projectID)
	if err != nil {
		return err
	}
	raw := string(encoded)
	if prior.ID == "" || prior.VersionTag != version || prior.StagesJSON != raw {
		release := model.MentorScheduleRelease{
			ID:         "msr-" + model.ID(),
			ProjectID:  projectID,
			VersionTag: version,
			StagesJSON: raw,
			SharedAt:   now,
		}
		if err := tx.Create(&release).Error; err != nil {
			return err
		}
	}
	return tx.Model(&model.Project{}).Where("id = ?", projectID).Updates(map[string]any{
		"schedule_synced_to_mentor": true,
		"schedule_synced_version":   version,
		"schedule_synced_at":        now,
		"synced_stages_json":        raw,
	}).Error
}

func (s *ScheduleManager) listMentorScheduleReleases(ctx context.Context, projectID string, sharedNotes map[string]bool) ([]PlanVersionDTO, error) {
	var releases []model.MentorScheduleRelease
	if err := s.DB.WithContext(ctx).Where("project_id = ?", projectID).
		Order("shared_at DESC, id DESC").Find(&releases).Error; err != nil {
		return nil, err
	}
	versions := make([]PlanVersionDTO, 0, len(releases))
	for _, release := range releases {
		if strings.TrimSpace(release.VersionTag) == "" {
			continue
		}
		stages, valid := decodeSyncedScheduleSnapshot(release.StagesJSON, projectID)
		if !valid {
			continue
		}
		tasks := toSnapshotTasks(stages)
		pruneMentorSnapshotNotes(tasks, sharedNotes)
		versions = append(versions, PlanVersionDTO{
			ID:            release.ID,
			VersionTag:    release.VersionTag,
			ChangeSummary: "共享排期快照",
			CreatedAt:     release.SharedAt,
			SnapshotTasks: tasks,
		})
	}
	// Diffs are formed only after validation, between actual shared releases.
	return withScheduleVersionDiffs(versions), nil
}

func normalizeTaskTitleKey(code, title string) string {
	trimmed := strings.TrimSpace(title)
	if code != "" && strings.HasPrefix(strings.ToUpper(trimmed), strings.ToUpper(strings.TrimSpace(code))) {
		trimmed = strings.TrimSpace(trimmed[len(strings.TrimSpace(code)):])
	}
	return strings.ToLower(strings.Join(strings.Fields(trimmed), " "))
}

func parseWeekRangeBounds(weekRange string) (int, int, bool) {
	trimmed := strings.TrimSpace(weekRange)
	if trimmed == "" {
		return 0, 0, false
	}
	if strings.Contains(trimmed, "开题") {
		return 11, 11, true
	}
	nums := digitsRe.FindAllString(trimmed, -1)
	if len(nums) == 0 {
		return 0, 0, false
	}
	lo, err := strconv.Atoi(nums[0])
	if err != nil {
		return 0, 0, false
	}
	hi := lo
	if len(nums) >= 2 {
		if n2, err2 := strconv.Atoi(nums[1]); err2 == nil && n2 >= lo {
			hi = n2
		}
	}
	return lo, hi, true
}

func computeScheduleVersionDiff(prev, cur PlanVersionDTO) ScheduleVersionDiffDTO {
	diff := ScheduleVersionDiffDTO{
		FromVersion: prev.VersionTag,
		ToVersion:   cur.VersionTag,
		Changes:     []ScheduleTaskDiffItemDTO{},
	}

	prevByID := make(map[string]int, len(prev.SnapshotTasks))
	prevByTitle := make(map[string]int, len(prev.SnapshotTasks))
	prevByCode := make(map[string]int, len(prev.SnapshotTasks))
	for idx, t := range prev.SnapshotTasks {
		if sid := strings.TrimSpace(t.StageID); sid != "" {
			prevByID[sid] = idx
		}
		if tk := normalizeTaskTitleKey(t.TaskCode, t.Title); tk != "" {
			if _, exists := prevByTitle[tk]; !exists {
				prevByTitle[tk] = idx
			}
		}
		if ck := strings.ToUpper(strings.TrimSpace(t.TaskCode)); ck != "" {
			if _, exists := prevByCode[ck]; !exists {
				prevByCode[ck] = idx
			}
		}
	}

	matchedPrev := make(map[int]bool, len(prev.SnapshotTasks))
	delayWeeksTotal := 0

	matchPrevTask := func(curTask SnapshotTaskDTO) (int, bool) {
		if sid := strings.TrimSpace(curTask.StageID); sid != "" {
			if idx, ok := prevByID[sid]; ok && !matchedPrev[idx] {
				return idx, true
			}
		}
		if tk := normalizeTaskTitleKey(curTask.TaskCode, curTask.Title); tk != "" {
			if idx, ok := prevByTitle[tk]; ok && !matchedPrev[idx] {
				return idx, true
			}
		}
		if ck := strings.ToUpper(strings.TrimSpace(curTask.TaskCode)); ck != "" {
			if idx, ok := prevByCode[ck]; ok && !matchedPrev[idx] {
				return idx, true
			}
		}
		return -1, false
	}

	for _, curTask := range cur.SnapshotTasks {
		prevIdx, ok := matchPrevTask(curTask)
		if !ok {
			diff.AddedCount++
			diff.Changes = append(diff.Changes, ScheduleTaskDiffItemDTO{
				StageID:        curTask.StageID,
				ChangeType:     "added",
				TaskCode:       curTask.TaskCode,
				Title:          curTask.Title,
				NewWeekRange:   strVal(curTask.WeekRange),
				NewDeliverable: strVal(curTask.Deliverable),
				NewStatus:      curTask.Status,
				Detail:         fmt.Sprintf("新增任务「%s」(%s)", curTask.Title, firstNonEmptyStr(strVal(curTask.WeekRange), "待定周期")),
			})
			continue
		}
		matchedPrev[prevIdx] = true
		oldTask := prev.SnapshotTasks[prevIdx]

		if strings.TrimSpace(oldTask.TaskCode) != "" && strings.TrimSpace(curTask.TaskCode) != "" &&
			!strings.EqualFold(strings.TrimSpace(oldTask.TaskCode), strings.TrimSpace(curTask.TaskCode)) {
			diff.RenumberedCount++
			diff.Changes = append(diff.Changes, ScheduleTaskDiffItemDTO{
				StageID:      firstNonEmptyStr(curTask.StageID, oldTask.StageID),
				ChangeType:   "renumbered",
				TaskCode:     curTask.TaskCode,
				PrevTaskCode: oldTask.TaskCode,
				Title:        curTask.Title,
				PrevTitle:    oldTask.Title,
				Detail:       fmt.Sprintf("同任务重新编号：%s → %s（%s）", oldTask.TaskCode, curTask.TaskCode, curTask.Title),
			})
		}

		oldWR := strings.TrimSpace(strVal(oldTask.WeekRange))
		newWR := strings.TrimSpace(strVal(curTask.WeekRange))
		if oldWR != "" && newWR != "" && oldWR != newWR {
			oldStart, oldEnd, ok1 := parseWeekRangeBounds(oldWR)
			newStart, newEnd, ok2 := parseWeekRangeBounds(newWR)
			if ok1 && ok2 && (newEnd > oldEnd || (newStart > oldStart && newEnd >= oldEnd)) {
				delayBy := newEnd - oldEnd
				if delayBy <= 0 {
					delayBy = newStart - oldStart
				}
				delayWeeksTotal += delayBy
				diff.DelayedCount++
				diff.Changes = append(diff.Changes, ScheduleTaskDiffItemDTO{
					StageID:      firstNonEmptyStr(curTask.StageID, oldTask.StageID),
					ChangeType:   "delayed",
					TaskCode:     curTask.TaskCode,
					PrevTaskCode: oldTask.TaskCode,
					Title:        curTask.Title,
					OldWeekRange: oldWR,
					NewWeekRange: newWR,
					DelayWeeks:   delayBy,
					Detail:       fmt.Sprintf("%s 周期延期 +%d 周：%s → %s", curTask.TaskCode, delayBy, oldWR, newWR),
				})
			} else {
				diff.Changes = append(diff.Changes, ScheduleTaskDiffItemDTO{
					StageID:      firstNonEmptyStr(curTask.StageID, oldTask.StageID),
					ChangeType:   "rescheduled",
					TaskCode:     curTask.TaskCode,
					PrevTaskCode: oldTask.TaskCode,
					Title:        curTask.Title,
					OldWeekRange: oldWR,
					NewWeekRange: newWR,
					Detail:       fmt.Sprintf("%s 周期调整：%s → %s", curTask.TaskCode, oldWR, newWR),
				})
			}
		}

		oldDel := strings.TrimSpace(strVal(oldTask.Deliverable))
		newDel := strings.TrimSpace(strVal(curTask.Deliverable))
		if oldTask.Deliverable != nil && curTask.Deliverable != nil && oldDel != newDel {
			diff.DeliverableChanged++
			diff.Changes = append(diff.Changes, ScheduleTaskDiffItemDTO{
				StageID:        firstNonEmptyStr(curTask.StageID, oldTask.StageID),
				ChangeType:     "deliverable_changed",
				TaskCode:       curTask.TaskCode,
				Title:          curTask.Title,
				OldDeliverable: oldDel,
				NewDeliverable: newDel,
				Detail:         fmt.Sprintf("%s 交付物变更：「%s」→「%s」", curTask.TaskCode, firstNonEmptyStr(oldDel, "无"), firstNonEmptyStr(newDel, "无")),
			})
		}

		if oldTask.Status != curTask.Status {
			diff.StatusChanged++
			diff.Changes = append(diff.Changes, ScheduleTaskDiffItemDTO{
				StageID:   firstNonEmptyStr(curTask.StageID, oldTask.StageID),
				ChangeType: "status_changed",
				TaskCode:  curTask.TaskCode,
				Title:     curTask.Title,
				OldStatus: oldTask.Status,
				NewStatus: curTask.Status,
				Detail:    fmt.Sprintf("%s 状态更新：%s → %s", curTask.TaskCode, defaultProgressNote(oldTask.Status), defaultProgressNote(curTask.Status)),
			})
		}
	}

	for idx, oldTask := range prev.SnapshotTasks {
		if matchedPrev[idx] {
			continue
		}
		diff.RemovedCount++
		diff.Changes = append(diff.Changes, ScheduleTaskDiffItemDTO{
			StageID:        oldTask.StageID,
			ChangeType:     "removed",
			TaskCode:       oldTask.TaskCode,
			Title:          oldTask.Title,
			OldWeekRange:   strVal(oldTask.WeekRange),
			OldDeliverable: strVal(oldTask.Deliverable),
			OldStatus:      oldTask.Status,
			Detail:         fmt.Sprintf("移除任务「%s」(%s)", oldTask.Title, firstNonEmptyStr(strVal(oldTask.WeekRange), oldTask.TaskCode)),
		})
	}

	var sumParts []string
	if diff.AddedCount > 0 {
		sumParts = append(sumParts, fmt.Sprintf("新增 %d 项", diff.AddedCount))
	}
	if diff.RemovedCount > 0 {
		sumParts = append(sumParts, fmt.Sprintf("删除 %d 项", diff.RemovedCount))
	}
	if diff.DelayedCount > 0 {
		sumParts = append(sumParts, fmt.Sprintf("延期 %d 项（+%d 周）", diff.DelayedCount, delayWeeksTotal))
	}
	if diff.DeliverableChanged > 0 {
		sumParts = append(sumParts, fmt.Sprintf("交付物变更 %d 项", diff.DeliverableChanged))
	}
	if diff.RenumberedCount > 0 {
		sumParts = append(sumParts, fmt.Sprintf("重编号 %d 项", diff.RenumberedCount))
	}
	if diff.StatusChanged > 0 {
		sumParts = append(sumParts, fmt.Sprintf("状态更新 %d 项", diff.StatusChanged))
	}
	if len(sumParts) == 0 {
		diff.Summary = "相对上一版无任务结构、周期或交付物变更"
	} else {
		diff.Summary = strings.Join(sumParts, " · ")
	}
	return diff
}

func (s *ScheduleManager) hydrateScheduleVerification(ctx context.Context, projectID string, resp *ScheduleResponseDTO, onlySyncedExps bool) {
	if s == nil || s.DB == nil || resp == nil || len(resp.Stages) == 0 {
		return
	}
	exps, err := loadProjectExperiments(ctx, s.DB, projectID, onlySyncedExps)
	if err != nil {
		exps = nil
	}
	type fbRow struct {
		ID         string
		MentorName string
		TargetRef  string
		Category   string
		Content    string
		Status     string
		CreatedAt  string
	}
	var feedbacks []fbRow
	_ = s.DB.WithContext(ctx).
		Table("mentor_feedbacks AS f").
		Joins("LEFT JOIN users u ON u.id = f.mentor_id").
		Select("f.id, COALESCE(u.name, '指导教师') AS mentor_name, f.target_ref, f.category, f.content, f.status, f.created_at").
		Where("f.project_id = ?", projectID).
		Order("f.created_at DESC, f.id DESC").
		Scan(&feedbacks).Error

	expByID := make(map[string]ExperimentDTO, len(exps))
	syncedExpIDs := make(map[string]bool, len(exps))
	for _, e := range exps {
		expByID[e.ID] = e
		if e.SyncedToMentor {
			syncedExpIDs[e.ID] = true
		}
	}
	stageFilesByStage := loadProjectStageFiles(s.DB.WithContext(ctx), projectID)
	sharedNotes := sharedArchiveProgressNotes(exps)

	for i := range resp.Stages {
		st := &resp.Stages[i]
		st.Deliverables = mergeStageDeliverables(st.Deliverables, stageFilesByStage[st.ID])
		if onlySyncedExps {
			filtered, hidUnsynced := filterDeliverablesForScope(st.Deliverables, true, syncedExpIDs)
			st.Deliverables = filtered
			st.ProgressNote = mentorProgressNote(st.ProgressNote, st.Status, sharedNotes)
			if hidUnsynced && len(st.Deliverables) == 0 {
				st.ProgressNote = defaultProgressNote(st.Status)
			}
		}
		upperCode := strings.ToUpper(strings.TrimSpace(st.TaskCode))

		submittedNames := make([]string, 0, len(st.Deliverables))
		linkedSeen := make(map[string]bool)
		var linkedExps []LinkedExperimentRefDTO

		for _, deliv := range st.Deliverables {
			label := deliv.Filename
			if deliv.VersionTag != "" {
				label = fmt.Sprintf("%s (%s)", deliv.Filename, deliv.VersionTag)
			}
			submittedNames = append(submittedNames, label)
			if deliv.SourceExpID != "" {
				if exp, ok := expByID[deliv.SourceExpID]; ok && !linkedSeen[exp.ID] {
					linkedSeen[exp.ID] = true
					linkedExps = append(linkedExps, LinkedExperimentRefDTO{
						ID: exp.ID, ExpCode: exp.ExpCode, VersionTag: exp.VersionTag,
						Title: exp.Title, DatasetVerified: exp.DatasetVerified,
						SyncedToMentor: exp.SyncedToMentor, Summary: exp.Summary, DesignAlert: exp.DesignAlert,
					})
				}
			}
		}
		for _, exp := range exps {
			if linkedSeen[exp.ID] {
				continue
			}
			if upperCode != "" && strings.EqualFold(strings.TrimSpace(exp.ExpCode), upperCode) {
				linkedSeen[exp.ID] = true
				linkedExps = append(linkedExps, LinkedExperimentRefDTO{
					ID: exp.ID, ExpCode: exp.ExpCode, VersionTag: exp.VersionTag,
					Title: exp.Title, DatasetVerified: exp.DatasetVerified,
					SyncedToMentor: exp.SyncedToMentor, Summary: exp.Summary, DesignAlert: exp.DesignAlert,
				})
			}
		}

		review := MentorStageReviewDTO{Verdict: "not_reviewed"}
		for _, fb := range feedbacks {
			hay := strings.ToUpper(fb.TargetRef + " " + fb.Content)
			matched := (upperCode != "" && strings.Contains(hay, upperCode)) || (st.ID != "" && strings.Contains(fb.TargetRef, st.ID))
			if !matched {
				continue
			}
			verdict := "pending_review"
			combined := fb.Category + " " + fb.Content
			switch {
			case strings.Contains(combined, "退回") || strings.Contains(combined, "重测") || strings.Contains(combined, "补充") ||
				strings.Contains(combined, "修改") || strings.Contains(combined, "未通过") || strings.Contains(combined, "偏差") || strings.Contains(combined, "待整改"):
				verdict = "needs_revision"
			case strings.Contains(combined, "通过") || strings.Contains(combined, "验收合格") || strings.Contains(combined, "准予") || strings.Contains(combined, "符合要求"):
				verdict = "accepted"
			}
			review = MentorStageReviewDTO{
				FeedbackID:  fb.ID,
				MentorName:  fb.MentorName,
				Verdict:     verdict,
				VerdictNote: fb.Content,
				Status:      fb.Status,
				CreatedAt:   fb.CreatedAt,
			}
			break
		}
		if st.Status == "done" && review.Verdict == "not_reviewed" {
			review.Verdict = "accepted"
			review.VerdictNote = "阶段状态已确认完成并归档"
		}

		submittedTotal := len(submittedNames) + len(linkedExps)
		overall := "pending_submission"
		var nextActions []string
		switch {
		case st.Status == "done" && review.Verdict != "needs_revision":
			overall = "accepted"
			if submittedTotal == 0 {
				nextActions = append(nextActions, "补充保存阶段对应实验或归档说明以完善答辩证据链")
			} else {
				nextActions = append(nextActions, "本阶段成果已达标归档，可推进后续阶段验证或纳入阶段报告")
			}
		case st.Status == "refining" || review.Verdict == "needs_revision":
			overall = "needs_revision"
			if review.VerdictNote != "" {
				nextActions = append(nextActions, "优先响应导师整改要求："+truncateRunes(review.VerdictNote, 48))
			} else {
				nextActions = append(nextActions, "根据导师意见与误差记录开展补充实验并重跑验证")
			}
			nextActions = append(nextActions, "重新上传更新后的阶段成果附件或同步新版本实验记录")
		case submittedTotal > 0:
			overall = "awaiting_review"
			if st.AcceptanceCriteria != nil && st.AcceptanceCriteria.PassThreshold != "" {
				nextActions = append(nextActions, "对照验收阈值复核指标："+truncateRunes(st.AcceptanceCriteria.PassThreshold, 48))
			}
			if !onlySyncedExps && len(linkedExps) > 0 && !linkedExps[0].SyncedToMentor {
				nextActions = append(nextActions, "将已验证实验版本同步至导师端以便审阅验收")
			}
			nextActions = append(nextActions, "通知导师审阅已提交成果并确认阶段验收结论")
		case st.Status == "in_progress":
			overall = "in_progress"
			if st.QuickValidation != "" {
				nextActions = append(nextActions, "先执行 1~3 天快速验证："+truncateRunes(st.QuickValidation, 48))
			}
			nextActions = append(nextActions, "完成阶段实验后上传交付物或从实验归档自动同步指标")
		default:
			overall = "pending_submission"
			if st.QuickValidation != "" {
				nextActions = append(nextActions, "启动阶段前先用小样本完成可行性快检："+truncateRunes(st.QuickValidation, 44))
			}
			nextActions = append(nextActions, fmt.Sprintf("按周期 %s 推进实现并提交《%s》", st.WeekRange, firstNonEmptyStr(st.Deliverable, st.Title)))
		}

		st.Verification = &StageVerificationSummaryDTO{
			ExpectedDeliverable: st.Deliverable,
			SubmittedCount:      submittedTotal,
			SubmittedNames:      submittedNames,
			LinkedExperiments:   linkedExps,
			MentorReview:        review,
			OverallStatus:       overall,
			NextActions:         nextActions,
		}
	}
}

func (s *ScheduleManager) UpdateSchedule(ctx context.Context, projectID string, input UpdateScheduleInput) (ScheduleResponseDTO, error) {
	baseVersion := strings.TrimSpace(input.BaseVersion)
	if baseVersion == "" {
		return ScheduleResponseDTO{}, BadRequest("缺少基准版本号 base_version")
	}
	if len(input.Stages) == 0 {
		return ScheduleResponseDTO{}, BadRequest("排期任务列表不能为空")
	}

	var result ScheduleResponseDTO
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		state, err := readScheduleState(tx, projectID)
		if err != nil {
			return err
		}
		if baseVersion != state.currentVersion() {
			return Conflict("计划已被更新，请刷新后再改")
		}
		existing := state.stages

		existingByID := make(map[string]model.PlanStage, len(existing))
		for _, st := range existing {
			existingByID[st.ID] = st
		}

		seenIDs := make(map[string]bool, len(input.Stages))
		incomingByID := make(map[string]PlanStageDTO, len(input.Stages))
		for _, st := range input.Stages {
			if strings.TrimSpace(st.TaskCode) == "" || strings.TrimSpace(st.Title) == "" {
				return BadRequest("任务编号与标题不能为空")
			}
			if !isValidTaskStatus(st.Status) {
				return BadRequest("存在无效的任务状态")
			}
			if st.ID != "" {
				if seenIDs[st.ID] {
					return BadRequest("提交的排期中存在重复任务 ID")
				}
				seenIDs[st.ID] = true
				incomingByID[st.ID] = st
			}
		}

		// Verify completed ("done") tasks are neither deleted nor altered unless explicitly unlocked.
		if !input.ResetLocked {
			for _, old := range existing {
				if old.Status != "done" {
					continue
				}
				inc, ok := incomingByID[old.ID]
				if !ok {
					return BadRequest(fmt.Sprintf("已完成任务 %s 不可删除", old.TaskCode))
				}
				if strings.TrimSpace(inc.TaskCode) != old.TaskCode ||
					strings.TrimSpace(inc.Title) != old.Title ||
					strings.TrimSpace(inc.WeekRange) != old.WeekRange ||
					strings.TrimSpace(inc.Deliverable) != old.Deliverable ||
					inc.Status != old.Status ||
					strings.TrimSpace(inc.ProgressNote) != old.ProgressNote {
					return BadRequest(fmt.Sprintf("已完成任务 %s 的原始记录不可改写", old.TaskCode))
				}
			}
		}

		finalStages := make([]model.PlanStage, 0, len(input.Stages))
		for idx, inc := range input.Stages {
			if old, ok := existingByID[inc.ID]; ok && old.Status == "done" && !input.ResetLocked {
				old.SortOrder = idx + 1
				finalStages = append(finalStages, old)
				continue
			}

			weekRange := strings.TrimSpace(inc.WeekRange)
			if weekRange == "" {
				weekRange = SlotsToWeekRange(inc.StartSlot, inc.SpanSlots)
			}
			progressNote := strings.TrimSpace(inc.ProgressNote)
			if progressNote == "" {
				progressNote = defaultProgressNote(inc.Status)
			}

			stageID := strings.TrimSpace(inc.ID)
			deliverablesJSON := "[]"
			var prevDetail StageDetailMeta
			if old, owned := existingByID[stageID]; !owned {
				stageID = "st-" + model.ID()[:10]
			} else {
				if strings.TrimSpace(old.DeliverablesJSON) != "" {
					deliverablesJSON = old.DeliverablesJSON
				}
				prevDetail = parseStageDetailMeta(old.DetailJSON)
			}
			criteria := inc.AcceptanceCriteria
			if criteria == nil {
				criteria = prevDetail.AcceptanceCriteria
			}
			detailJSON := encodeStageDetailMeta(StageDetailMeta{
				PlanningBasis:      firstNonEmptyStr(inc.PlanningBasis, prevDetail.PlanningBasis),
				QuickValidation:    firstNonEmptyStr(inc.QuickValidation, prevDetail.QuickValidation),
				WorkMilestones:     inc.WorkMilestones,
				DetailedWork:       firstNonEmptyStr(inc.DetailedWork, prevDetail.DetailedWork),
				AcceptanceCriteria: criteria,
			})
			if len(inc.WorkMilestones) == 0 && len(prevDetail.WorkMilestones) > 0 {
				detailJSON = encodeStageDetailMeta(StageDetailMeta{
					PlanningBasis:      firstNonEmptyStr(inc.PlanningBasis, prevDetail.PlanningBasis),
					QuickValidation:    firstNonEmptyStr(inc.QuickValidation, prevDetail.QuickValidation),
					WorkMilestones:     prevDetail.WorkMilestones,
					DetailedWork:       firstNonEmptyStr(inc.DetailedWork, prevDetail.DetailedWork),
					AcceptanceCriteria: criteria,
				})
			}
			rec := model.PlanStage{
				ID:               stageID,
				ProjectID:        projectID,
				TaskCode:         strings.TrimSpace(inc.TaskCode),
				Title:            strings.TrimSpace(inc.Title),
				WeekRange:        weekRange,
				Deliverable:      strings.TrimSpace(inc.Deliverable),
				Status:           inc.Status,
				ProgressNote:     progressNote,
				DeliverablesJSON: deliverablesJSON,
				SortOrder:        idx + 1,
				DetailJSON:       detailJSON,
			}
			finalStages = append(finalStages, rec)
		}

		summary := strings.TrimSpace(input.ChangeSummary)
		if summary == "" {
			summary = "调整阶段任务排期"
		}
		version, err := saveScheduleVersionOpts(tx, projectID, state, finalStages, summary, input.ResetLocked)
		if err != nil {
			return err
		}
		result = scheduleResponse(projectID, version, finalStages)
		return nil
	})
	if err == nil {
		s.hydrateScheduleVerification(ctx, projectID, &result, false)
	}
	return result, err
}

type sourceTaskPayload struct {
	SourceRef    string `json:"source_ref"`
	Title        string `json:"title"`
	WeekRange    string `json:"week_range"`
	Deliverable  string `json:"deliverable"`
	ProgressNote string `json:"progress_note"`
}

func deterministicSourceTaskID(projectID, sourceRef string) string {
	sum := sha256.Sum256([]byte(projectID + "\x00" + sourceRef))
	return "st-src-" + hex.EncodeToString(sum[:8])
}

func nextSourceTaskCode(existing []model.PlanStage, sourceKey string) string {
	prefix := "T"
	lower := strings.ToLower(sourceKey)
	switch {
	case strings.HasPrefix(lower, "rec:"):
		prefix = "S"
	case strings.HasPrefix(lower, "qa:"):
		prefix = "Q"
	case strings.HasPrefix(lower, "fb:"):
		prefix = "F"
	}
	used := make(map[string]bool, len(existing))
	for _, st := range existing {
		used[strings.ToUpper(st.TaskCode)] = true
	}
	for n := 1; n <= 999; n++ {
		code := fmt.Sprintf("%s%02d", prefix, n)
		if !used[code] {
			return code
		}
	}
	return fmt.Sprintf("%s%s", prefix, model.ID()[:4])
}

// CreateTaskFromSource idempotently creates a scheduled task for a given source reference.
// sourceRef may be either a plain unique key (e.g. "qa:msg-1") or a JSON object with source_ref/title/deliverable/week_range.
func (s *ScheduleManager) CreateTaskFromSource(ctx context.Context, projectID, sourceRef string) (string, error) {
	raw := strings.TrimSpace(sourceRef)
	if strings.TrimSpace(projectID) == "" || raw == "" {
		return "", BadRequest("缺少课题标识或来源引用")
	}

	payload := sourceTaskPayload{SourceRef: raw}
	if strings.HasPrefix(raw, "{") {
		var parsed sourceTaskPayload
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil && strings.TrimSpace(parsed.SourceRef) != "" {
			payload = parsed
			payload.SourceRef = strings.TrimSpace(parsed.SourceRef)
		}
	}

	return s.createSourceTask(ctx, projectID, payload)
}

func (s *ScheduleManager) createSourceTask(ctx context.Context, projectID string, payload sourceTaskPayload) (string, error) {
	var taskID string
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		state, err := readScheduleState(tx, projectID)
		if err != nil {
			return err
		}
		taskID, err = saveSourceTask(tx, projectID, state, payload)
		return err
	})
	if err != nil {
		return "", err
	}
	return taskID, nil
}

func saveSourceTask(tx *gorm.DB, projectID string, state scheduleState, payload sourceTaskPayload) (string, error) {
	taskID := deterministicSourceTaskID(projectID, payload.SourceRef)
	for _, task := range state.stages {
		if task.ID == taskID {
			return taskID, nil
		}
	}
	taskCode := nextSourceTaskCode(state.stages, payload.SourceRef)
	title := strings.TrimSpace(payload.Title)
	if title == "" {
		title = fmt.Sprintf("%s 关联跟进任务（%s）", taskCode, payload.SourceRef)
	}
	weekRange := strings.TrimSpace(payload.WeekRange)
	if weekRange == "" {
		weekRange = "第7—8周"
	}
	deliverable := strings.TrimSpace(payload.Deliverable)
	if deliverable == "" {
		deliverable = "阶段验证记录与实验对照结果"
	}
	progressNote := strings.TrimSpace(payload.ProgressNote)
	if progressNote == "" {
		progressNote = "来自外部来源同步新增"
	}

	stages := append(append([]model.PlanStage(nil), state.stages...), model.PlanStage{
		ID:           taskID,
		ProjectID:    projectID,
		TaskCode:     taskCode,
		Title:        title,
		WeekRange:    weekRange,
		Deliverable:  deliverable,
		Status:       "pending",
		ProgressNote: progressNote,
	})
	_, err := saveScheduleVersion(tx, projectID, state, stages, fmt.Sprintf("新增来源关联任务 %s", taskCode))
	if err != nil {
		return "", err
	}
	return taskID, nil
}

const maxDeliverableBytes = 100 * 1024 * 1024

var allowedDeliverableExts = map[string]bool{
	".pdf": true, ".md": true, ".txt": true, ".csv": true, ".tsv": true, ".json": true,
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".bmp": true, ".svg": true, ".tif": true, ".tiff": true,
	".zip": true, ".py": true, ".ipynb": true, ".tex": true,
	".doc": true, ".docx": true, ".wps": true, ".rtf": true,
	".ppt": true, ".pptx": true,
	".xls": true, ".xlsx": true, ".et": true, ".ods": true,
	".log": true, ".yaml": true, ".yml": true, ".html": true,
}

type UploadDeliverableMeta struct {
	SourceType   string
	SourceExpID  string
	VersionTag   string
	UpdateStatus string
}

func resolveStageByIDOrCode(db *gorm.DB, projectID, stageRef string) (model.PlanStage, error) {
	ref := strings.TrimSpace(stageRef)
	var st model.PlanStage
	if ref == "" {
		return st, NotFound("阶段任务不存在")
	}
	if err := db.Where("project_id = ? AND id = ?", projectID, ref).Take(&st).Error; err == nil {
		return st, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return st, err
	}
	if err := db.Where("project_id = ? AND UPPER(task_code) = ?", projectID, strings.ToUpper(ref)).Order("sort_order ASC, id ASC").Take(&st).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return st, NotFound("阶段任务不存在")
		}
		return st, err
	}
	return st, nil
}

var textExcerptExts = map[string]bool{
	".md": true, ".txt": true, ".csv": true, ".json": true, ".py": true,
	".tex": true, ".log": true, ".yaml": true, ".yml": true,
}

func sanitizeDeliverableFilename(name string) (string, string, error) {
	base := strings.TrimSpace(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	if base == "" || base == "." || base == ".." {
		return "", "", BadRequest("成果文件名无效")
	}
	var cleaned strings.Builder
	for _, r := range base {
		if r >= 32 && r != 127 {
			cleaned.WriteRune(r)
		}
	}
	safe := strings.TrimSpace(cleaned.String())
	if safe == "" || safe == "." || safe == ".." {
		return "", "", BadRequest("成果文件名无效")
	}
	ext := strings.ToLower(filepath.Ext(safe))
	if !allowedDeliverableExts[ext] {
		return "", "", BadRequest("不支持该成果文件格式，请上传 PDF/Markdown/CSV/JSON/图片/Office/代码或压缩包")
	}
	return safe, ext, nil
}

func extractDeliverableExcerpt(ext, mimeType string, content []byte) string {
	if !textExcerptExts[ext] && !strings.HasPrefix(strings.ToLower(mimeType), "text/") {
		return ""
	}
	sample := content
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	for len(sample) > 0 && !utf8.Valid(sample) {
		sample = sample[:len(sample)-1]
	}
	if len(sample) == 0 {
		return ""
	}
	text := strings.TrimSpace(strings.ReplaceAll(string(sample), "\x00", ""))
	runes := []rune(text)
	if len(runes) > 1200 {
		return string(runes[:1200]) + "…"
	}
	return text
}

func (s *ScheduleManager) UploadDeliverable(ctx context.Context, projectID, stageID, filename, mimeType, note string, content []byte) (PlanStageDTO, StageDeliverableDTO, error) {
	return s.UploadDeliverableWithMeta(ctx, projectID, stageID, filename, mimeType, note, content, UploadDeliverableMeta{})
}

func (s *ScheduleManager) UploadDeliverableWithMeta(ctx context.Context, projectID, stageID, filename, mimeType, note string, content []byte, meta UploadDeliverableMeta) (PlanStageDTO, StageDeliverableDTO, error) {
	if len(content) == 0 {
		return PlanStageDTO{}, StageDeliverableDTO{}, BadRequest("上传的成果文件内容为空")
	}
	if len(content) > maxDeliverableBytes {
		return PlanStageDTO{}, StageDeliverableDTO{}, BadRequest("单次导入阶段成果文件不能超过 100MB")
	}
	safeName, ext, err := sanitizeDeliverableFilename(filename)
	if err != nil {
		return PlanStageDTO{}, StageDeliverableDTO{}, err
	}
	note = strings.TrimSpace(note)
	if strings.TrimSpace(mimeType) == "" {
		mimeType = "application/octet-stream"
	}

	delivID := "dlv-" + model.ID()[:10]
	storageName := delivID + ext
	dir := filepath.Join(s.uploadRoot(), "deliverables", filepath.Base(projectID))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return PlanStageDTO{}, StageDeliverableDTO{}, err
	}
	diskPath := filepath.Join(dir, storageName)
	if err := os.WriteFile(diskPath, content, 0600); err != nil {
		return PlanStageDTO{}, StageDeliverableDTO{}, err
	}

	srcType := strings.TrimSpace(meta.SourceType)
	if srcType != "archive" {
		srcType = "upload"
	}
	rec := storedDeliverable{
		ID:          delivID,
		Filename:    safeName,
		MimeType:    mimeType,
		SizeBytes:   int64(len(content)),
		Note:        note,
		TextExcerpt: extractDeliverableExcerpt(ext, mimeType, content),
		SourceType:  srcType,
		SourceExpID: strings.TrimSpace(meta.SourceExpID),
		VersionTag:  strings.TrimSpace(meta.VersionTag),
		StorageName: storageName,
		UploadedAt:  model.Now(),
	}

	var updatedStage model.PlanStage
	txErr := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		resolved, err := resolveStageByIDOrCode(tx, projectID, stageID)
		if err != nil {
			return err
		}
		updatedStage = resolved
		list := parseStoredDeliverables(updatedStage.DeliverablesJSON)
		list = append(list, rec)
		encoded, err := json.Marshal(list)
		if err != nil {
			return err
		}
		updates := map[string]any{"deliverables_json": string(encoded)}
		if strings.TrimSpace(updatedStage.Deliverable) == "" && note != "" {
			updates["deliverable"] = note
			updatedStage.Deliverable = note
		}
		nextStatus := strings.TrimSpace(meta.UpdateStatus)
		if nextStatus != "" && isValidTaskStatus(nextStatus) && updatedStage.Status != "done" {
			updates["status"] = nextStatus
			updatedStage.Status = nextStatus
		}
		updatedStage.DeliverablesJSON = string(encoded)
		return tx.Model(&model.PlanStage{}).Where("project_id = ? AND id = ?", projectID, updatedStage.ID).Updates(updates).Error
	})
	if txErr != nil {
		_ = os.Remove(diskPath)
		return PlanStageDTO{}, StageDeliverableDTO{}, txErr
	}

	stageDTO := toPlanStageDTO(updatedStage)
	var created StageDeliverableDTO
	for _, d := range stageDTO.Deliverables {
		if d.ID == delivID {
			created = d
			break
		}
	}
	return stageDTO, created, nil
}

func (s *ScheduleManager) DeleteDeliverable(ctx context.Context, projectID, stageID, deliverableID string) (PlanStageDTO, error) {
	var updatedStage model.PlanStage
	var removedStorage string
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		if err := tx.Where("project_id = ? AND id = ?", projectID, stageID).Take(&updatedStage).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NotFound("阶段任务不存在")
			}
			return err
		}
		list := parseStoredDeliverables(updatedStage.DeliverablesJSON)
		kept := make([]storedDeliverable, 0, len(list))
		found := false
		for _, item := range list {
			if item.ID == deliverableID {
				found = true
				removedStorage = item.StorageName
				continue
			}
			kept = append(kept, item)
		}
		if !found {
			return NotFound("阶段成果文件不存在")
		}
		encoded, err := json.Marshal(kept)
		if err != nil {
			return err
		}
		updatedStage.DeliverablesJSON = string(encoded)
		return tx.Model(&model.PlanStage{}).Where("project_id = ? AND id = ?", projectID, stageID).Update("deliverables_json", string(encoded)).Error
	})
	if err != nil {
		return PlanStageDTO{}, err
	}
	if removedStorage != "" && filepath.Base(removedStorage) == removedStorage {
		_ = os.Remove(filepath.Join(s.uploadRoot(), "deliverables", filepath.Base(projectID), removedStorage))
	}
	return toPlanStageDTO(updatedStage), nil
}

func loadProjectStageFiles(db *gorm.DB, projectID string) map[string][]StageDeliverableDTO {
	out := make(map[string][]StageDeliverableDTO)
	if db == nil || strings.TrimSpace(projectID) == "" {
		return out
	}
	var rows []model.StageFile
	if err := db.Where("project_id = ?", projectID).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return out
	}
	for _, sf := range rows {
		syncedAt := ""
		if sf.SyncedAt != nil {
			syncedAt = *sf.SyncedAt
		}
		out[sf.StageID] = append(out[sf.StageID], StageDeliverableDTO{
			ID:             sf.ID,
			StageID:        sf.StageID,
			Filename:       sf.FileName,
			MimeType:       sf.MimeType,
			SizeBytes:      sf.SizeBytes,
			Note:           sf.Note,
			SourceType:     "upload",
			SyncedToMentor: sf.SyncedToMentor,
			SyncedAt:       syncedAt,
			UploadedAt:     sf.CreatedAt,
			FileURL:        fmt.Sprintf("/api/v1/projects/%s/schedule/stages/%s/files/%s", sf.ProjectID, sf.StageID, sf.ID),
		})
	}
	return out
}

// listStandaloneSharedStageFiles makes already-authorized file metadata
// discoverable without returning the contents of any unreleased schedule row.
func listStandaloneSharedStageFiles(db *gorm.DB, projectID string, releasedStages, syncedExpIDs map[string]bool, stageFiles map[string][]StageDeliverableDTO) ([]StageDeliverableDTO, error) {
	var live []model.PlanStage
	if err := db.Model(&model.PlanStage{}).Select("id", "deliverables_json").
		Where("project_id = ?", projectID).Find(&live).Error; err != nil {
		return nil, err
	}
	byStage := make(map[string][]StageDeliverableDTO, len(stageFiles))
	for stageID, files := range stageFiles {
		if !releasedStages[stageID] {
			byStage[stageID] = files
		}
	}
	for _, st := range live {
		if !releasedStages[st.ID] {
			byStage[st.ID] = mergeStageDeliverables(parseStageDeliverables(projectID, st.ID, st.DeliverablesJSON), byStage[st.ID])
		}
	}
	out := []StageDeliverableDTO{}
	for _, items := range byStage {
		items, _ = filterDeliverablesForScope(items, true, syncedExpIDs)
		for _, item := range items {
			// Only file metadata and its download link belong in the standalone list.
			item.Note, item.TextExcerpt, item.SourceExpID, item.VersionTag = "", "", "", ""
			out = append(out, item)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].UploadedAt != out[j].UploadedAt {
			return out[i].UploadedAt > out[j].UploadedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func mergeStageDeliverables(base, extra []StageDeliverableDTO) []StageDeliverableDTO {
	if len(extra) == 0 {
		if base == nil {
			return []StageDeliverableDTO{}
		}
		return base
	}
	seen := make(map[string]bool, len(base)+len(extra))
	out := make([]StageDeliverableDTO, 0, len(base)+len(extra))
	for _, d := range base {
		seen[d.ID] = true
		out = append(out, d)
	}
	for _, d := range extra {
		if seen[d.ID] {
			continue
		}
		seen[d.ID] = true
		out = append(out, d)
	}
	return out
}

func filterDeliverablesForScope(delivs []StageDeliverableDTO, onlySyncedExps bool, syncedExpIDs map[string]bool) ([]StageDeliverableDTO, bool) {
	if !onlySyncedExps {
		if delivs == nil {
			return []StageDeliverableDTO{}, false
		}
		return delivs, false
	}
	kept := make([]StageDeliverableDTO, 0, len(delivs))
	hidUnsynced := false
	for _, d := range delivs {
		expID := strings.TrimSpace(d.SourceExpID)
		if d.SourceType == "archive" || expID != "" {
			if !d.SyncedToMentor && (expID == "" || !syncedExpIDs[expID]) {
				hidUnsynced = true
				continue
			}
		} else if !d.SyncedToMentor {
			hidUnsynced = true
			continue
		}
		kept = append(kept, d)
	}
	return kept, hidUnsynced
}

func (s *ScheduleManager) OpenDeliverable(ctx context.Context, projectID, stageID, deliverableID string) (string, string, string, error) {
	return s.OpenDeliverableWithScope(ctx, projectID, stageID, deliverableID, false)
}

func (s *ScheduleManager) OpenDeliverableWithScope(ctx context.Context, projectID, stageID, deliverableID string, onlySyncedExps bool) (string, string, string, error) {
	stage, err := resolveStageByIDOrCode(s.DB.WithContext(ctx), projectID, stageID)
	if err != nil {
		return "", "", "", err
	}
	list := parseStoredDeliverables(stage.DeliverablesJSON)
	for _, item := range list {
		if item.ID != deliverableID {
			continue
		}
		if onlySyncedExps {
			expID := strings.TrimSpace(item.SourceExpID)
			if item.SourceType == "archive" || expID != "" {
				if !item.SyncedToMentor {
					if expID == "" {
						return "", "", "", NotFound("阶段成果文件不存在")
					}
					var syncedCount int64
					if err := s.DB.WithContext(ctx).Model(&model.Experiment{}).
						Where("project_id = ? AND id = ? AND synced_to_mentor = ?", projectID, expID, true).
						Count(&syncedCount).Error; err != nil || syncedCount == 0 {
						return "", "", "", NotFound("阶段成果文件不存在")
					}
				}
			} else if !item.SyncedToMentor {
				return "", "", "", NotFound("阶段成果文件尚未上传至导师端")
			}
		}
		if item.StorageName == "" || filepath.Base(item.StorageName) != item.StorageName {
			return "", "", "", NotFound("阶段成果文件路径无效")
		}
		diskPath := filepath.Join(s.uploadRoot(), "deliverables", filepath.Base(projectID), item.StorageName)
		info, err := os.Stat(diskPath)
		if err != nil || !info.Mode().IsRegular() {
			return "", "", "", NotFound("阶段成果文件不存在或已被清理")
		}
		mime := item.MimeType
		if strings.TrimSpace(mime) == "" {
			mime = "application/octet-stream"
		}
		return diskPath, item.Filename, mime, nil
	}
	var sf model.StageFile
	if err := s.DB.WithContext(ctx).Where("project_id = ? AND stage_id = ? AND id = ?", projectID, stage.ID, deliverableID).Take(&sf).Error; err == nil {
		if onlySyncedExps && !sf.SyncedToMentor {
			return "", "", "", NotFound("阶段成果文件尚未上传至导师端")
		}
		expectedStored := fmt.Sprintf("%s/stage-files/%s/%s-%s", projectID, stage.ID, sf.ID, sf.FileName)
		if strings.ReplaceAll(sf.StoredPath, "\\", "/") == expectedStored {
			if rel, lerr := filepath.Localize(expectedStored); lerr == nil {
				diskPath := filepath.Join(s.uploadRoot(), rel)
				if info, serr := os.Stat(diskPath); serr == nil && info.Mode().IsRegular() {
					mime := sf.MimeType
					if strings.TrimSpace(mime) == "" {
						mime = "application/octet-stream"
					}
					return diskPath, sf.FileName, mime, nil
				}
			}
		}
	}
	return "", "", "", NotFound("阶段成果文件不存在")
}
func parseScheduleVersionTag(tag string) (int, int, bool) {
	m := versionRe.FindStringSubmatch(strings.TrimSpace(tag))
	if len(m) < 2 {
		return 0, 0, false
	}
	major, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, 0, false
	}
	minor := 0
	if len(m) >= 3 && m[2] != "" {
		minor, _ = strconv.Atoi(m[2])
	}
	return major, minor, true
}

type MentorSyncScheduleStateDTO struct {
	CurrentVersion string `json:"current_version"`
	StageCount     int    `json:"stage_count"`
	SyncedToMentor bool   `json:"synced_to_mentor"`
	SyncedVersion  string `json:"synced_version"`
	SyncedAt       string `json:"synced_at,omitempty"`
	NeedsSync      bool   `json:"needs_sync"`
}

type MentorSyncFileItemDTO struct {
	ID             string `json:"id"`
	StageID        string `json:"stage_id"`
	TaskCode       string `json:"task_code"`
	Filename       string `json:"filename"`
	SizeBytes      int64  `json:"size_bytes"`
	SourceKind     string `json:"source_kind"` // "stage_file" | "deliverable"
	SyncedToMentor bool   `json:"synced_to_mentor"`
	SyncedAt       string `json:"synced_at,omitempty"`
	UploadedAt     string `json:"uploaded_at"`
}

type MentorSyncExperimentItemDTO struct {
	ID             string `json:"id"`
	ExpCode        string `json:"exp_code"`
	VersionTag     string `json:"version_tag"`
	Title          string `json:"title"`
	SyncedToMentor bool   `json:"synced_to_mentor"`
	SyncedAt       string `json:"synced_at,omitempty"`
}

type MentorSyncReportItemDTO struct {
	ID             string `json:"id"`
	StageID        string `json:"stage_id,omitempty"`
	Title          string `json:"title"`
	ReviewStatus   string `json:"review_status"`
	SyncedToMentor bool   `json:"synced_to_mentor"`
	SyncedAt       string `json:"synced_at,omitempty"`
}

type MentorSyncOverviewDTO struct {
	ProjectID   string                        `json:"project_id"`
	Schedule    MentorSyncScheduleStateDTO    `json:"schedule"`
	StageFiles  []MentorSyncFileItemDTO       `json:"stage_files"`
	Experiments []MentorSyncExperimentItemDTO `json:"experiments"`
	Reports     []MentorSyncReportItemDTO     `json:"reports"`
}

type MentorSyncInput struct {
	SyncSchedule   bool     `json:"sync_schedule"`
	StageFileIDs   []string `json:"stage_file_ids,omitempty"`
	DeliverableIDs []string `json:"deliverable_ids,omitempty"`
	ExperimentIDs  []string `json:"experiment_ids,omitempty"`
	ReportIDs      []string `json:"report_ids,omitempty"`
}

type MentorSyncResultDTO struct {
	SyncedSchedule    bool                  `json:"synced_schedule"`
	SyncedFilesCount  int                   `json:"synced_files_count"`
	SyncedExpsCount   int                   `json:"synced_exps_count"`
	SyncedReportCount int                   `json:"synced_report_count"`
	SyncedAt          string                `json:"synced_at"`
	Status            MentorSyncOverviewDTO `json:"status"`
}

func (s *ScheduleManager) GetMentorSyncStatus(ctx context.Context, projectID string) (MentorSyncOverviewDTO, error) {
	var proj model.Project
	if err := s.DB.WithContext(ctx).Where("id = ?", projectID).Take(&proj).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return MentorSyncOverviewDTO{}, NotFound("课题不存在")
		}
		return MentorSyncOverviewDTO{}, err
	}
	state, err := readScheduleState(s.DB.WithContext(ctx), projectID)
	if err != nil {
		return MentorSyncOverviewDTO{}, err
	}
	curVer := state.currentVersion()
	if len(state.stages) == 0 {
		curVer = ""
	}
	release, sharedStages, alreadyReleased, err := readLatestMentorScheduleRelease(s.DB.WithContext(ctx), projectID)
	if err != nil {
		return MentorSyncOverviewDTO{}, err
	}
	needsSync := (len(state.stages) > 0 || len(sharedStages) > 0) &&
		(!alreadyReleased || release.VersionTag != state.currentVersion())

	stageCodeByID := make(map[string]string, len(state.stages))
	files := []MentorSyncFileItemDTO{}
	sortPlanStages(state.stages)
	for _, st := range state.stages {
		stageCodeByID[st.ID] = st.TaskCode
		for _, dlv := range parseStoredDeliverables(st.DeliverablesJSON) {
			files = append(files, MentorSyncFileItemDTO{
				ID:             dlv.ID,
				StageID:        st.ID,
				TaskCode:       st.TaskCode,
				Filename:       dlv.Filename,
				SizeBytes:      dlv.SizeBytes,
				SourceKind:     "deliverable",
				SyncedToMentor: dlv.SyncedToMentor,
				SyncedAt:       dlv.SyncedAt,
				UploadedAt:     dlv.UploadedAt,
			})
		}
	}
	var sfRows []model.StageFile
	_ = s.DB.WithContext(ctx).Where("project_id = ?", projectID).Order("created_at ASC, id ASC").Find(&sfRows).Error
	for _, sf := range sfRows {
		sa := ""
		if sf.SyncedAt != nil {
			sa = *sf.SyncedAt
		}
		files = append(files, MentorSyncFileItemDTO{
			ID:             sf.ID,
			StageID:        sf.StageID,
			TaskCode:       stageCodeByID[sf.StageID],
			Filename:       sf.FileName,
			SizeBytes:      sf.SizeBytes,
			SourceKind:     "stage_file",
			SyncedToMentor: sf.SyncedToMentor,
			SyncedAt:       sa,
			UploadedAt:     sf.CreatedAt,
		})
	}

	var expRows []model.Experiment
	_ = s.DB.WithContext(ctx).Where("project_id = ?", projectID).Order("created_at ASC, id ASC").Find(&expRows).Error
	exps := make([]MentorSyncExperimentItemDTO, 0, len(expRows))
	for _, e := range expRows {
		sa := ""
		if e.SyncedAt != nil {
			sa = *e.SyncedAt
		}
		exps = append(exps, MentorSyncExperimentItemDTO{
			ID:             e.ID,
			ExpCode:        e.ExpCode,
			VersionTag:     e.VersionTag,
			Title:          e.Title,
			SyncedToMentor: e.SyncedToMentor,
			SyncedAt:       sa,
		})
	}

	var repRows []model.StageReport
	_ = s.DB.WithContext(ctx).Where("project_id = ?", projectID).Order("id ASC").Find(&repRows).Error
	reps := make([]MentorSyncReportItemDTO, 0, len(repRows))
	for _, r := range repRows {
		sa := ""
		if r.SyncedAt != nil {
			sa = *r.SyncedAt
		}
		reps = append(reps, MentorSyncReportItemDTO{
			ID:             r.ID,
			StageID:        r.StageID,
			Title:          r.Title,
			ReviewStatus:   r.ReviewStatus,
			SyncedToMentor: r.SyncedToMentor,
			SyncedAt:       sa,
		})
	}

	return MentorSyncOverviewDTO{
		ProjectID: projectID,
		Schedule: MentorSyncScheduleStateDTO{
			CurrentVersion: curVer,
			StageCount:     len(state.stages),
			SyncedToMentor: alreadyReleased,
			SyncedVersion:  release.VersionTag,
			SyncedAt:       release.SharedAt,
			NeedsSync:      needsSync,
		},
		StageFiles:  files,
		Experiments: exps,
		Reports:     reps,
	}, nil
}

func (s *ScheduleManager) SyncProgressToMentor(ctx context.Context, projectID string, input MentorSyncInput) (MentorSyncResultDTO, error) {
	now := model.Now()
	syncedSchedule := false
	syncedFiles := 0
	syncedExps := 0
	syncedReps := 0

	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		state, err := readScheduleState(tx, projectID)
		if err != nil {
			return err
		}
		sortPlanStages(state.stages)

		if len(input.DeliverableIDs) > 0 {
			want := make(map[string]bool, len(input.DeliverableIDs))
			for _, id := range input.DeliverableIDs {
				if trimmed := strings.TrimSpace(id); trimmed != "" {
					want[trimmed] = true
				}
			}
			for i := range state.stages {
				list := parseStoredDeliverables(state.stages[i].DeliverablesJSON)
				changed := false
				for j := range list {
					if want[list[j].ID] {
						list[j].SyncedToMentor = true
						list[j].SyncedAt = now
						changed = true
						syncedFiles++
					}
				}
				if changed {
					if enc, merr := json.Marshal(list); merr == nil {
						state.stages[i].DeliverablesJSON = string(enc)
						if err := tx.Model(&model.PlanStage{}).
							Where("project_id = ? AND id = ?", projectID, state.stages[i].ID).
							Update("deliverables_json", string(enc)).Error; err != nil {
							return err
						}
					}
				}
			}
		}

		if len(input.StageFileIDs) > 0 {
			res := tx.Model(&model.StageFile{}).
				Where("project_id = ? AND id IN ?", projectID, input.StageFileIDs).
				Updates(map[string]any{"synced_to_mentor": true, "synced_at": now})
			if res.Error != nil {
				return res.Error
			}
			syncedFiles += int(res.RowsAffected)
		}

		if input.SyncSchedule {
			if err := recordMentorScheduleRelease(tx, projectID, state); err != nil {
				return err
			}
			syncedSchedule = true
		}

		if len(input.ExperimentIDs) > 0 {
			res := tx.Model(&model.Experiment{}).
				Where("project_id = ? AND id IN ?", projectID, input.ExperimentIDs).
				Updates(map[string]any{"synced_to_mentor": true, "synced_at": now})
			if res.Error != nil {
				return res.Error
			}
			syncedExps = int(res.RowsAffected)
		}

		if len(input.ReportIDs) > 0 {
			var draftCnt int64
			if err := tx.Model(&model.StageReport{}).
				Where("project_id = ? AND id IN ? AND review_status = 'draft'", projectID, input.ReportIDs).
				Count(&draftCnt).Error; err != nil {
				return err
			}
			if draftCnt > 0 {
				return BadRequest("草稿状态的阶段报告请先点击「内容确认冻结报告」后再上传至导师端")
			}
			res := tx.Model(&model.StageReport{}).
				Where("project_id = ? AND id IN ?", projectID, input.ReportIDs).
				Updates(map[string]any{
					"review_status":    "submitted",
					"synced_to_mentor": true,
					"synced_at":        now,
					"submitted_at":     now,
				})
			if res.Error != nil {
				return res.Error
			}
			syncedReps = int(res.RowsAffected)
		}
		return nil
	})
	if err != nil {
		return MentorSyncResultDTO{}, err
	}
	status, err := s.GetMentorSyncStatus(ctx, projectID)
	if err != nil {
		return MentorSyncResultDTO{}, err
	}
	return MentorSyncResultDTO{
		SyncedSchedule:    syncedSchedule,
		SyncedFilesCount:  syncedFiles,
		SyncedExpsCount:   syncedExps,
		SyncedReportCount: syncedReps,
		SyncedAt:          now,
		Status:            status,
	}, nil
}
