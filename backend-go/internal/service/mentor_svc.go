package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"researchai/internal/config"
	"researchai/internal/model"
)

type MentorStageSummaryDTO struct {
	ID           string                `json:"id"`
	TaskCode     string                `json:"task_code"`
	Title        string                `json:"title"`
	WeekRange    string                `json:"week_range"`
	Deliverable  string                `json:"deliverable"`
	Status       string                `json:"status"`
	ProgressNote string                `json:"progress_note"`
	Deliverables []StageDeliverableDTO `json:"deliverables"`
}

type MentorSubmissionNotificationDTO struct {
	ID          string `json:"id"`
	ProjectID   string `json:"project_id"`
	ProjectName string `json:"project_name"`
	StudentID   string `json:"student_id"`
	StudentName string `json:"student_name"`
	Kind        string `json:"kind"` // "topic" | "deliverable" | "experiment" | "report"
	Title       string `json:"title"`
	Detail      string `json:"detail,omitempty"`
	TargetPath  string `json:"target_path"`
	CreatedAt   string `json:"created_at"`
	Unreviewed  bool   `json:"unreviewed"`
}

type MentorStudentProjectOptionDTO struct {
	ProjectID          string `json:"project_id"`
	ProjectName        string `json:"project_name"`
	SelectedTopicTitle string `json:"selected_topic_title"`
	CompletionPct      int    `json:"completion_pct"`
	IsPrimary          bool   `json:"is_primary"`
}

type MentorStudentProgressDTO struct {
	StudentID             string                           `json:"student_id"`
	StudentName           string                           `json:"student_name"`
	Grade                 string                           `json:"grade"`
	ProjectID             string                           `json:"project_id"`
	ProjectName           string                           `json:"project_name"`
	MentorMode            string                           `json:"mentor_mode"`
	ResearchQuestion      string                           `json:"research_question"`
	SelectedTopicTitle    string                           `json:"selected_topic_title"`
	MentorTopicDetail     string                           `json:"mentor_topic_detail"`
	StageName             string                           `json:"stage_name"`
	CompletionPct         int                              `json:"completion_pct"`
	LatestUpdate          string                           `json:"latest_update"`
	RiskLevel             string                           `json:"risk_level"`
	StatusNote            string                           `json:"status_note"`
	PendingReview         string                           `json:"pending_review"`
	UnreadFeedbackCount   int                              `json:"unread_feedback_count"`
	DeliverableCount      int                              `json:"deliverable_count"`
	HasUnreadSubmission   bool                             `json:"has_unread_submission"`
	UnreadSubmissionCount int                              `json:"unread_submission_count"`
	LatestSubmission      *MentorSubmissionNotificationDTO `json:"latest_submission,omitempty"`
	StagesSummary         []MentorStageSummaryDTO          `json:"stages_summary"`
	TopicHistory          []TopicChangeItemDTO             `json:"topic_history,omitempty"`
	RelatedProjects       []MentorStudentProjectOptionDTO  `json:"related_projects,omitempty"`
}

type MentorOverviewDTO struct {
	GroupName               string                            `json:"group_name"`
	Term                    string                            `json:"term"`
	TotalStudents           int                               `json:"total_students"`
	NormalCount             int                               `json:"normal_count"`
	AttentionCount          int                               `json:"attention_count"`
	PendingReviewCount      int                               `json:"pending_review_count"`
	UnreadNotificationCount int                               `json:"unread_notification_count"`
	Notifications           []MentorSubmissionNotificationDTO `json:"notifications,omitempty"`
	Students                []MentorStudentProgressDTO        `json:"students"`
}

type MentorInspectDTO struct {
	ProjectID              string                          `json:"project_id"`
	ProjectName            string                          `json:"project_name"`
	StudentID              string                          `json:"student_id,omitempty"`
	StudentName            string                          `json:"student_name"`
	StudentGrade           string                          `json:"student_grade"`
	LastSyncedAt           string                          `json:"last_synced_at"`
	MentorMode             string                          `json:"mentor_mode"`
	MentorTopicDetail      string                          `json:"mentor_topic_detail"`
	Keywords               string                          `json:"keywords"`
	CareerGoal             string                          `json:"career_goal"`
	GPUSpec                string                          `json:"gpu_spec"`
	SelectedQuestion       string                          `json:"selected_question"`
	SelectedCandidateTitle string                          `json:"selected_candidate_title"`
	SelectedCandidate      *CandidateTopicDTO              `json:"selected_candidate,omitempty"`
	LiteratureGuard        *LiteratureGuardReportDTO       `json:"literature_guard,omitempty"`
	FixedAnalysis          *FixedTopicAnalysisDTO          `json:"fixed_analysis,omitempty"`
	TopicHistory           []TopicChangeItemDTO            `json:"topic_history,omitempty"`
	RelatedProjects        []MentorStudentProjectOptionDTO `json:"related_projects,omitempty"`
	CompletionPct          int                             `json:"completion_pct"`
	CurrentVersion         string                          `json:"current_version"`
	Stages                 []PlanStageDTO                  `json:"stages"`
	SharedStageFiles       []StageDeliverableDTO           `json:"shared_stage_files,omitempty"`
	ScheduleVersions       []PlanVersionDTO                `json:"schedule_versions,omitempty"`
	PaperCount             int64                           `json:"paper_count"`
	ProposalDeadline       string                          `json:"proposal_deadline"`
	DaysRemaining          int                             `json:"days_remaining"`
	Experiments            []ExperimentDTO                 `json:"experiments"`
	Reports                []StageReportDTO                `json:"reports"`
}

type MentorFeedbackDTO struct {
	ID          string `json:"id"`
	ProjectID   string `json:"project_id"`
	MentorID    string `json:"mentor_id"`
	MentorName  string `json:"mentor_name"`
	TargetRef   string `json:"target_ref"`
	Category    string `json:"category"`
	Content     string `json:"content"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
	ConfirmedAt string `json:"confirmed_at,omitempty"`
}

type CreateFeedbackInput struct {
	TargetRef string `json:"target_ref"`
	Category  string `json:"category"`
	Content   string `json:"content"`
}

type ConfirmFeedbackInput struct {
	CreateFollowupTask *bool  `json:"create_followup_task"`
	PlacementMode      string `json:"placement_mode,omitempty"` // "" | "refine_stage" | "insert_at" | "append" | "acknowledge_only"
	TargetStageID      string `json:"target_stage_id,omitempty"`
	InsertPosition     int    `json:"insert_position,omitempty"` // 1-based position when placement_mode == "insert_at"
	CustomTitle        string `json:"custom_title,omitempty"`
	CustomWeekRange    string `json:"custom_week_range,omitempty"`
	CustomDeliverable  string `json:"custom_deliverable,omitempty"`
}

type MentorManager struct {
	DB       *gorm.DB
	Schedule *ScheduleManager
}

func NewMentorManager(db *gorm.DB, sched *ScheduleManager) *MentorManager {
	if sched == nil {
		sched = NewScheduleManager(db)
	}
	return &MentorManager{DB: db, Schedule: sched}
}

func stageIdxName(idx int) string {
	names := []string{"文献调研", "选题规划", "基线与对照", "消融深化", "报告与论文"}
	if idx < 0 {
		return names[0]
	}
	if idx >= len(names) {
		return names[len(names)-1]
	}
	return names[idx]
}

func floatDeref(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

// loadSyncedExperiments reads only experiments the student shared, through #9's experiment service.
func (m *MentorManager) loadSyncedExperiments(ctx context.Context, projectID string) ([]ExperimentDTO, error) {
	out, err := NewExperimentService(m.DB).ListSyncedExperiments(ctx, projectID)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ExpCode != out[j].ExpCode {
			return out[i].ExpCode < out[j].ExpCode
		}
		return out[i].VersionTag < out[j].VersionTag
	})
	return out, nil
}

// loadSubmittedReports reads frozen reports only, through #9's report service.
func (m *MentorManager) loadSubmittedReports(ctx context.Context, projectID string) ([]StageReportDTO, error) {
	return NewReportService(m.DB, config.Config{}, nil, nil, nil, nil).ListSubmittedReports(ctx, projectID)
}

func (m *MentorManager) GetOverview(ctx context.Context, mentorID string) (MentorOverviewDTO, error) {
	type projStudentRow struct {
		ProjectID        string
		ProjectName      string
		MentorMode       string
		CompletionPct    int
		CurrentStageIdx  int
		ResearchQuestion string
		StudentID        string
		StudentName      string
		Grade            string
	}
	var rows []projStudentRow
	if err := m.DB.WithContext(ctx).
		Table("projects AS p").
		Joins("JOIN users u ON u.id = p.student_id").
		Select("p.id AS project_id, p.name AS project_name, p.mentor_mode, p.research_question, u.id AS student_id, u.name AS student_name, u.grade").
		Where("p.mentor_id = ?", mentorID).
		Order("p.id").
		Scan(&rows).Error; err != nil {
		return MentorOverviewDTO{}, err
	}

	type projEvalItem struct {
		dto             MentorStudentProgressDTO
		latestTopicAt   string
		activityWeight  int
		notifications   []MentorSubmissionNotificationDTO
		topicHistory    []TopicChangeItemDTO
		submittedRepCnt int
	}

	byStudent := map[string][]projEvalItem{}
	studentOrder := []string{}
	allNotifications := []MentorSubmissionNotificationDTO{}
	unreadNotificationCount := 0

	for _, r := range rows {
		var cfg model.PlanningConfig
		_ = m.DB.WithContext(ctx).Where("project_id = ?", r.ProjectID).Take(&cfg).Error

		var cands []model.CandidateTopic
		_ = m.DB.WithContext(ctx).Scopes(model.ScopeByProject(r.ProjectID)).Where("pending_scope = ''").Find(&cands).Error
		selectedTopic := ""
		hasDataPending := false
		for _, c := range cands {
			if c.IsSelected {
				selectedTopic = c.Title
			}
			if c.GateStatus == "data_pending" {
				hasDataPending = true
			}
		}
		if selectedTopic == "" && strings.TrimSpace(cfg.MentorTopicDetail) != "" && cfg.MentorMode == "fixed" {
			selectedTopic = cfg.MentorTopicDetail
		}
		if selectedTopic == "" {
			selectedTopic = r.ResearchQuestion
		}

		projTopicHistory := parseTopicHistory(cfg.LiteratureGuardJSON)
		for i := range projTopicHistory {
			if projTopicHistory[i].ProjectID == "" {
				projTopicHistory[i].ProjectID = r.ProjectID
			}
			if projTopicHistory[i].ProjectName == "" {
				projTopicHistory[i].ProjectName = r.ProjectName
			}
		}

		syncedExps, _ := m.loadSyncedExperiments(ctx, r.ProjectID)
		submittedReps, _ := m.loadSubmittedReports(ctx, r.ProjectID)
		syncedExpSet := make(map[string]bool, len(syncedExps))
		for _, exp := range syncedExps {
			syncedExpSet[exp.ID] = true
		}

		_, stages, _, err := readLatestMentorScheduleRelease(m.DB.WithContext(ctx), r.ProjectID)
		if err != nil {
			return MentorOverviewDTO{}, err
		}
		if len(stages) != 0 {
			var liveStages []model.PlanStage
			_ = m.DB.WithContext(ctx).Select("id", "deliverables_json").Scopes(model.ScopeByProject(r.ProjectID)).Find(&liveStages).Error
			overlaySyncedStageDeliverables(stages, liveStages)
		}
		sortPlanStages(stages)
		completionPct, currentStageIdx := scheduleProgress(stages)
		stageFilesByStage := loadProjectStageFiles(m.DB.WithContext(ctx), r.ProjectID)
		releasedStageIDs := make(map[string]bool, len(stages))
		for _, st := range stages {
			releasedStageIDs[st.ID] = true
		}
		standaloneFiles, err := listStandaloneSharedStageFiles(m.DB.WithContext(ctx), r.ProjectID, releasedStageIDs, syncedExpSet, stageFilesByStage)
		if err != nil {
			return MentorOverviewDTO{}, err
		}
		sharedNotes := sharedArchiveProgressNotes(syncedExps)
		stageSummaries := make([]MentorStageSummaryDTO, 0, len(stages))
		activeStageNote := ""
		hasRefining := false
		deliverableCount := len(standaloneFiles)
		for _, st := range stages {
			merged := mergeStageDeliverables(parseStageDeliverables(r.ProjectID, st.ID, st.DeliverablesJSON), stageFilesByStage[st.ID])
			delivs, hidUnsynced := filterDeliverablesForScope(merged, true, syncedExpSet)
			deliverableCount += len(delivs)
			stageNote := mentorProgressNote(st.ProgressNote, st.Status, sharedNotes)
			if hidUnsynced && len(delivs) == 0 {
				stageNote = defaultProgressNote(st.Status)
			}
			stageSummaries = append(stageSummaries, MentorStageSummaryDTO{
				ID:           st.ID,
				TaskCode:     st.TaskCode,
				Title:        st.Title,
				WeekRange:    st.WeekRange,
				Deliverable:  st.Deliverable,
				Status:       st.Status,
				ProgressNote: stageNote,
				Deliverables: delivs,
			})
			if st.Status == "in_progress" && activeStageNote == "" {
				activeStageNote = fmt.Sprintf("%s：%s", st.TaskCode, stageNote)
			}
			if st.Status == "refining" {
				hasRefining = true
			}
		}

		var unreadCount int64
		_ = m.DB.WithContext(ctx).Table("mentor_feedbacks").
			Where("project_id = ? AND status = 'unread'", r.ProjectID).
			Count(&unreadCount).Error

		var latestFb struct{ CreatedAt string }
		_ = m.DB.WithContext(ctx).Table("mentor_feedbacks").
			Select("created_at").
			Where("project_id = ?", r.ProjectID).
			Order("created_at DESC, id DESC").
			Limit(1).
			Scan(&latestFb).Error

		stuNotifications := []MentorSubmissionNotificationDTO{}
		for idx, tc := range projTopicHistory {
			if idx >= 3 {
				break
			}
			unreviewed := latestFb.CreatedAt == "" || (tc.ChangedAt != "" && tc.ChangedAt > latestFb.CreatedAt)
			noticeTitle := fmt.Sprintf("选定了研究课题《%s》", tc.CurrentTitle)
			noticeDetail := strings.TrimSpace(tc.Detail)
			switch tc.Action {
			case "switched", "manual_updated":
				noticeTitle = fmt.Sprintf("修改/切换研究课题为《%s》", tc.CurrentTitle)
				if tc.PreviousTitle != "" {
					noticeDetail = fmt.Sprintf("原课题：%s", tc.PreviousTitle)
				}
			case "unselected":
				noticeTitle = fmt.Sprintf("取消了原课题《%s》（待重新选题）", firstNonEmptyStr(tc.PreviousTitle, r.ProjectName))
			case "project_created":
				noticeTitle = fmt.Sprintf("新增了课题《%s》", firstNonEmptyStr(tc.CurrentTitle, r.ProjectName))
			case "project_deleted":
				noticeTitle = fmt.Sprintf("移除了课题《%s》", firstNonEmptyStr(tc.PreviousTitle, tc.CurrentTitle))
			}
			stuNotifications = append(stuNotifications, MentorSubmissionNotificationDTO{
				ID:          fmt.Sprintf("topic:%s:%s", r.ProjectID, tc.ID),
				ProjectID:   r.ProjectID,
				ProjectName: r.ProjectName,
				StudentID:   r.StudentID,
				StudentName: r.StudentName,
				Kind:        "topic",
				Title:       noticeTitle,
				Detail:      noticeDetail,
				TargetPath:  fmt.Sprintf("/mentor/projects/%s/experiments?tab=progress", r.ProjectID),
				CreatedAt:   tc.ChangedAt,
				Unreviewed:  unreviewed,
			})
		}
		for _, st := range stages {
			merged := mergeStageDeliverables(parseStageDeliverables(r.ProjectID, st.ID, st.DeliverablesJSON), stageFilesByStage[st.ID])
			delivs, _ := filterDeliverablesForScope(merged, true, syncedExpSet)
			for _, d := range delivs {
				unreviewed := latestFb.CreatedAt == "" || (d.UploadedAt != "" && d.UploadedAt > latestFb.CreatedAt)
				stuNotifications = append(stuNotifications, MentorSubmissionNotificationDTO{
					ID:          fmt.Sprintf("deliv:%s:%s:%s", r.ProjectID, st.ID, d.ID),
					ProjectID:   r.ProjectID,
					ProjectName: r.ProjectName,
					StudentID:   r.StudentID,
					StudentName: r.StudentName,
					Kind:        "deliverable",
					Title:       fmt.Sprintf("上传了阶段 %s 成果文件《%s》", st.TaskCode, d.Filename),
					Detail:      strings.TrimSpace(d.Note),
					TargetPath:  fmt.Sprintf("/mentor/projects/%s/experiments?tab=progress&stage=%s", r.ProjectID, st.ID),
					CreatedAt:   d.UploadedAt,
					Unreviewed:  unreviewed,
				})
			}
		}
		for _, file := range standaloneFiles {
			at := firstNonEmptyStr(file.SyncedAt, file.UploadedAt)
			stuNotifications = append(stuNotifications, MentorSubmissionNotificationDTO{
				ID:          fmt.Sprintf("deliv:%s:%s:%s", r.ProjectID, file.StageID, file.ID),
				ProjectID:   r.ProjectID,
				ProjectName: r.ProjectName,
				StudentID:   r.StudentID,
				StudentName: r.StudentName,
				Kind:        "deliverable",
				Title:       fmt.Sprintf("共享了成果文件《%s》", file.Filename),
				TargetPath:  fmt.Sprintf("/mentor/projects/%s/experiments?tab=progress", r.ProjectID),
				CreatedAt:   at,
				Unreviewed:  latestFb.CreatedAt == "" || (at != "" && at > latestFb.CreatedAt),
			})
		}
		for _, exp := range syncedExps {
			unreviewed := latestFb.CreatedAt == "" || (strVal(exp.SyncedAt) != "" && strVal(exp.SyncedAt) > latestFb.CreatedAt)
			stuNotifications = append(stuNotifications, MentorSubmissionNotificationDTO{
				ID:          fmt.Sprintf("exp:%s:%s:%s", r.ProjectID, exp.ID, exp.VersionTag),
				ProjectID:   r.ProjectID,
				ProjectName: r.ProjectName,
				StudentID:   r.StudentID,
				StudentName: r.StudentName,
				Kind:        "experiment",
				Title:       fmt.Sprintf("同步了实验档案 %s (%s)「%s」", exp.ExpCode, exp.VersionTag, exp.Title),
				Detail:      strings.TrimSpace(exp.Summary),
				TargetPath:  fmt.Sprintf("/mentor/projects/%s/experiments/%s", r.ProjectID, exp.ID),
				CreatedAt:   strVal(exp.SyncedAt),
				Unreviewed:  unreviewed,
			})
		}
		for _, rep := range submittedReps {
			unreviewed := rep.ReviewStatus == "submitted" || latestFb.CreatedAt == "" || (strVal(rep.SubmittedAt) != "" && strVal(rep.SubmittedAt) > latestFb.CreatedAt)
			stuNotifications = append(stuNotifications, MentorSubmissionNotificationDTO{
				ID:          fmt.Sprintf("rep:%s:%s", r.ProjectID, rep.ID),
				ProjectID:   r.ProjectID,
				ProjectName: r.ProjectName,
				StudentID:   r.StudentID,
				StudentName: r.StudentName,
				Kind:        "report",
				Title:       fmt.Sprintf("提交了阶段报告《%s》", rep.Title),
				Detail:      strings.TrimSpace(rep.ResultsMd),
				TargetPath:  fmt.Sprintf("/mentor/projects/%s/experiments?tab=reports&report=%s", r.ProjectID, rep.ID),
				CreatedAt:   strVal(rep.SubmittedAt),
				Unreviewed:  unreviewed,
			})
		}
		sort.SliceStable(stuNotifications, func(i, j int) bool {
			if stuNotifications[i].CreatedAt != stuNotifications[j].CreatedAt {
				return stuNotifications[i].CreatedAt > stuNotifications[j].CreatedAt
			}
			return stuNotifications[i].ID > stuNotifications[j].ID
		})
		stuUnreadSubCount := 0
		var latestStuSub *MentorSubmissionNotificationDTO
		for i := range stuNotifications {
			if latestStuSub == nil {
				itemCopy := stuNotifications[i]
				latestStuSub = &itemCopy
			}
			if stuNotifications[i].Unreviewed {
				stuUnreadSubCount++
			}
		}
		unreadNotificationCount += stuUnreadSubCount
		allNotifications = append(allNotifications, stuNotifications...)

		// Evaluate real-time risk level per Doc 03 §2.8
		risk := "normal"
		statusNote := "按阶段计划稳步推进"
		if activeStageNote != "" {
			statusNote = activeStageNote
		}

		daysLeft := 90
		if cfg.ProposalDeadline != nil && strings.TrimSpace(*cfg.ProposalDeadline) != "" {
			if dl, err := time.Parse("2006-01-02", strings.TrimSpace(*cfg.ProposalDeadline)); err == nil {
				daysLeft = int(time.Until(dl).Hours() / 24)
			}
		}

		hasHighLatencyOrAlert := false
		latestExpLabel := ""
		if len(syncedExps) > 0 {
			lastExp := syncedExps[len(syncedExps)-1]
			latestExpLabel = fmt.Sprintf("已同步 %s %s", lastExp.ExpCode, lastExp.VersionTag)
			if strings.TrimSpace(lastExp.DesignAlert) != "" {
				hasHighLatencyOrAlert = true
				statusNote = lastExp.DesignAlert
			}
			for _, met := range lastExp.Metrics {
				if met.LatencyMS > 200 {
					hasHighLatencyOrAlert = true
				}
			}
		}

		switch {
		case (daysLeft < 30 && completionPct < 50) || (completionPct < 38 && len(syncedExps) == 0 && len(stages) == 0):
			risk = "lagging"
			if strings.TrimSpace(r.ResearchQuestion) == "" {
				statusNote = "尚未完成选题方向与阶段排期确认，需督促尽快锁定开题计划"
			} else {
				statusNote = "阶段完成率偏低且暂无同步实验档案，需关注推进节奏"
			}
		case hasHighLatencyOrAlert || hasRefining || (hasDataPending && len(cands) > 0 && selectedTopic == ""):
			risk = "tuning"
			if statusNote == "按阶段计划稳步推进" && hasRefining {
				statusNote = "正在根据导师意见细化单变量对照实验"
			}
		default:
			risk = "normal"
		}

		pendingReview := "选题与排期跟进"
		if len(submittedReps) > 0 {
			pendingReview = fmt.Sprintf("待审报告 %d 份", len(submittedReps))
		} else if deliverableCount > 0 {
			pendingReview = fmt.Sprintf("阶段成果 %d 份", deliverableCount)
		} else if latestExpLabel != "" {
			pendingReview = latestExpLabel
		} else if selectedTopic != "" {
			pendingReview = "核查选题与排期"
		}

		latestUpdate := "阶段排期已更新"
		if len(syncedExps) > 0 && strVal(syncedExps[len(syncedExps)-1].SyncedAt) != "" {
			latestUpdate = "实验同步：" + strVal(syncedExps[len(syncedExps)-1].SyncedAt)
		} else if len(stages) > 0 {
			latestUpdate = fmt.Sprintf("共 %d 项阶段任务（当前 %s）", len(stages), stages[0].PlanVersion)
		} else {
			latestUpdate = "待补充阶段任务计划"
		}

		mode := cfg.MentorMode
		if mode == "" {
			mode = r.MentorMode
		}
		if mode == "" {
			mode = "open"
		}

		latestTopicAt := ""
		if len(projTopicHistory) > 0 {
			latestTopicAt = projTopicHistory[0].ChangedAt
		}
		weight := deliverableCount*100 + len(syncedExps)*40 + len(submittedReps)*50 + len(stages)*10 + completionPct

		if _, seen := byStudent[r.StudentID]; !seen {
			studentOrder = append(studentOrder, r.StudentID)
		}
		byStudent[r.StudentID] = append(byStudent[r.StudentID], projEvalItem{
			dto: MentorStudentProgressDTO{
				StudentID:             r.StudentID,
				StudentName:           r.StudentName,
				Grade:                 r.Grade,
				ProjectID:             r.ProjectID,
				ProjectName:           r.ProjectName,
				MentorMode:            mode,
				ResearchQuestion:      r.ResearchQuestion,
				SelectedTopicTitle:    selectedTopic,
				MentorTopicDetail:     cfg.MentorTopicDetail,
				StageName:             stageIdxName(currentStageIdx),
				CompletionPct:         completionPct,
				LatestUpdate:          latestUpdate,
				RiskLevel:             risk,
				StatusNote:            statusNote,
				PendingReview:         pendingReview,
				UnreadFeedbackCount:   int(unreadCount),
				DeliverableCount:      deliverableCount,
				HasUnreadSubmission:   stuUnreadSubCount > 0,
				UnreadSubmissionCount: stuUnreadSubCount,
				LatestSubmission:      latestStuSub,
				StagesSummary:         stageSummaries,
			},
			latestTopicAt:   latestTopicAt,
			activityWeight:  weight,
			notifications:   stuNotifications,
			topicHistory:    projTopicHistory,
			submittedRepCnt: len(submittedReps),
		})
	}

	students := make([]MentorStudentProgressDTO, 0, len(studentOrder))
	normalCount := 0
	attentionCount := 0
	pendingReviewCount := 0

	for _, stuID := range studentOrder {
		items := byStudent[stuID]
		primaryIdx := 0
		for i := 1; i < len(items); i++ {
			cur := items[primaryIdx]
			cand := items[i]
			if cand.latestTopicAt != "" && cand.latestTopicAt > cur.latestTopicAt {
				primaryIdx = i
			} else if cur.latestTopicAt == "" && cand.activityWeight > cur.activityWeight {
				primaryIdx = i
			}
		}
		merged := items[primaryIdx].dto
		related := make([]MentorStudentProjectOptionDTO, 0, len(items))
		combinedHistory := []TopicChangeItemDTO{}
		combinedNotices := []MentorSubmissionNotificationDTO{}
		totalDeliv := 0
		totalUnreadSub := 0
		totalUnreadFb := 0
		totalReps := 0
		for i, it := range items {
			related = append(related, MentorStudentProjectOptionDTO{
				ProjectID:          it.dto.ProjectID,
				ProjectName:        it.dto.ProjectName,
				SelectedTopicTitle: firstNonEmptyStr(it.dto.SelectedTopicTitle, it.dto.ProjectName),
				CompletionPct:      it.dto.CompletionPct,
				IsPrimary:          i == primaryIdx,
			})
			combinedHistory = append(combinedHistory, it.topicHistory...)
			combinedNotices = append(combinedNotices, it.notifications...)
			totalDeliv += it.dto.DeliverableCount
			totalUnreadSub += it.dto.UnreadSubmissionCount
			totalUnreadFb += it.dto.UnreadFeedbackCount
			totalReps += it.submittedRepCnt
		}
		sort.SliceStable(combinedHistory, func(i, j int) bool {
			return combinedHistory[i].ChangedAt > combinedHistory[j].ChangedAt
		})
		if len(combinedHistory) == 0 && len(items) > 1 {
			for i, it := range items {
				action := "selected"
				detail := "当前主跟进课题"
				if i != primaryIdx {
					action = "switched"
					detail = "该学生名下关联历史/并行课题记录"
				}
				combinedHistory = append(combinedHistory, TopicChangeItemDTO{
					ID:           "seed-proj-" + it.dto.ProjectID,
					ProjectID:    it.dto.ProjectID,
					ProjectName:  it.dto.ProjectName,
					Action:       action,
					CurrentTitle: firstNonEmptyStr(it.dto.SelectedTopicTitle, it.dto.ProjectName),
					Detail:       detail,
					ChangedAt:    it.dto.LatestUpdate,
				})
			}
		}
		sort.SliceStable(combinedNotices, func(i, j int) bool {
			if combinedNotices[i].CreatedAt != combinedNotices[j].CreatedAt {
				return combinedNotices[i].CreatedAt > combinedNotices[j].CreatedAt
			}
			return combinedNotices[i].ID > combinedNotices[j].ID
		})
		merged.DeliverableCount = totalDeliv
		merged.UnreadSubmissionCount = totalUnreadSub
		merged.HasUnreadSubmission = totalUnreadSub > 0
		merged.UnreadFeedbackCount = totalUnreadFb
		merged.TopicHistory = combinedHistory
		merged.RelatedProjects = related
		if len(combinedNotices) > 0 {
			topCopy := combinedNotices[0]
			merged.LatestSubmission = &topCopy
		}
		if merged.RiskLevel == "normal" {
			normalCount++
		} else {
			attentionCount++
		}
		if totalReps > 0 {
			pendingReviewCount += totalReps
		} else if totalDeliv > 0 || merged.PendingReview != "选题与排期跟进" {
			pendingReviewCount++
		}
		students = append(students, merged)
	}

	sort.SliceStable(allNotifications, func(i, j int) bool {
		if allNotifications[i].Unreviewed != allNotifications[j].Unreviewed {
			return allNotifications[i].Unreviewed
		}
		if allNotifications[i].CreatedAt != allNotifications[j].CreatedAt {
			return allNotifications[i].CreatedAt > allNotifications[j].CreatedAt
		}
		return allNotifications[i].ID > allNotifications[j].ID
	})

	return MentorOverviewDTO{
		GroupName:               "课题组",
		TotalStudents:           len(students),
		NormalCount:             normalCount,
		AttentionCount:          attentionCount,
		PendingReviewCount:      pendingReviewCount,
		UnreadNotificationCount: unreadNotificationCount,
		Notifications:           allNotifications,
		Students:                students,
	}, nil
}

func (m *MentorManager) GetProjectInspect(ctx context.Context, projectID string) (MentorInspectDTO, error) {
	var proj model.Project
	if err := m.DB.WithContext(ctx).Where("id = ?", projectID).Take(&proj).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return MentorInspectDTO{}, NotFound("课题不存在")
		}
		return MentorInspectDTO{}, err
	}
	var student model.User
	_ = m.DB.WithContext(ctx).Where("id = ?", proj.StudentID).Take(&student).Error

	var cfgRow model.PlanningConfig
	var cfgDTO PlanningConfigDTO
	if err := m.DB.WithContext(ctx).Where("project_id = ?", projectID).Take(&cfgRow).Error; err == nil {
		cfgDTO = toPlanningConfigDTO(cfgRow)
	} else {
		cfgDTO = PlanningConfigDTO{
			ProjectID:  projectID,
			MentorMode: proj.MentorMode,
			GPUSpec:    proj.GPUSpec,
			CareerGoal: proj.CareerGoal,
		}
	}

	var selectedCand model.CandidateTopic
	selectedCandTitle := ""
	var selectedCandDTO *CandidateTopicDTO
	if err := m.DB.WithContext(ctx).Where("project_id = ? AND is_selected = ?", projectID, true).Take(&selectedCand).Error; err == nil {
		selectedCandTitle = selectedCand.Title
		mode := cfgDTO.CareerGoal
		evalMode := "job"
		if strings.Contains(mode, "学术") || strings.Contains(mode, "深造") {
			evalMode = "academic"
		}
		dto := toCandidateDTO(selectedCand, cfgDTO, evalMode)
		selectedCandDTO = &dto
	}

	sched, err := m.Schedule.GetScheduleWithScope(ctx, projectID, true)
	if err != nil {
		return MentorInspectDTO{}, err
	}
	var paperCount int64
	_ = m.DB.WithContext(ctx).Table("papers").
		Where("project_id = ? AND parse_status NOT IN ('deleted','deleting')", projectID).
		Count(&paperCount).Error

	exps, err := m.loadSyncedExperiments(ctx, projectID)
	if err != nil {
		return MentorInspectDTO{}, err
	}
	versions, err := m.Schedule.listMentorScheduleReleases(ctx, projectID, sharedArchiveProgressNotes(exps))
	if err != nil {
		return MentorInspectDTO{}, err
	}
	releasedStageIDs := make(map[string]bool, len(sched.Stages))
	statuses := make([]string, 0, len(sched.Stages))
	for _, st := range sched.Stages {
		releasedStageIDs[st.ID] = true
		statuses = append(statuses, st.Status)
	}
	completionPct, _ := scheduleProgressForStatuses(statuses)
	syncedExpIDs := make(map[string]bool, len(exps))
	for _, exp := range exps {
		syncedExpIDs[exp.ID] = true
	}
	sharedFiles, err := listStandaloneSharedStageFiles(m.DB.WithContext(ctx), projectID, releasedStageIDs, syncedExpIDs,
		loadProjectStageFiles(m.DB.WithContext(ctx), projectID))
	if err != nil {
		return MentorInspectDTO{}, err
	}
	reps, err := m.loadSubmittedReports(ctx, projectID)
	if err != nil {
		return MentorInspectDTO{}, err
	}

	lastSynced := "暂无同步实验"
	if len(exps) > 0 && strVal(exps[len(exps)-1].SyncedAt) != "" {
		lastSynced = strVal(exps[len(exps)-1].SyncedAt)
	}

	daysRemaining := 90
	if cfgDTO.ProposalDeadline != "" {
		if dl, err := time.Parse("2006-01-02", cfgDTO.ProposalDeadline); err == nil {
			d := int(time.Until(dl).Hours() / 24)
			if d >= 0 {
				daysRemaining = d
			} else {
				daysRemaining = 0
			}
		}
	}

	selectedQ := proj.ResearchQuestion
	if selectedQ == "" && selectedCandTitle != "" {
		selectedQ = selectedCandTitle
	}

	var siblingProjs []model.Project
	_ = m.DB.WithContext(ctx).
		Where("student_id = ? AND mentor_id = ?", proj.StudentID, proj.MentorID).
		Order("id").
		Find(&siblingProjs).Error
	relatedProjects := make([]MentorStudentProjectOptionDTO, 0, len(siblingProjs))
	combinedHistory := []TopicChangeItemDTO{}
	for _, sp := range siblingProjs {
		var spCfg model.PlanningConfig
		_ = m.DB.WithContext(ctx).Where("project_id = ?", sp.ID).Take(&spCfg).Error
		var spCand model.CandidateTopic
		spTopic := ""
		if err := m.DB.WithContext(ctx).Where("project_id = ? AND is_selected = ?", sp.ID, true).Take(&spCand).Error; err == nil {
			spTopic = spCand.Title
		}
		if spTopic == "" {
			spTopic = firstNonEmptyStr(sp.ResearchQuestion, spCfg.MentorTopicDetail, sp.Name)
		}
		sharedPct := completionPct
		if sp.ID != projectID {
			_, sharedStages, _, err := readLatestMentorScheduleRelease(m.DB.WithContext(ctx), sp.ID)
			if err != nil {
				return MentorInspectDTO{}, err
			}
			sharedPct, _ = scheduleProgress(sharedStages)
		}
		relatedProjects = append(relatedProjects, MentorStudentProjectOptionDTO{
			ProjectID:          sp.ID,
			ProjectName:        sp.Name,
			SelectedTopicTitle: spTopic,
			CompletionPct:      sharedPct,
			IsPrimary:          sp.ID == proj.ID,
		})
		spHist := parseTopicHistory(spCfg.LiteratureGuardJSON)
		for i := range spHist {
			if spHist[i].ProjectID == "" {
				spHist[i].ProjectID = sp.ID
			}
			if spHist[i].ProjectName == "" {
				spHist[i].ProjectName = sp.Name
			}
		}
		combinedHistory = append(combinedHistory, spHist...)
	}
	sort.SliceStable(combinedHistory, func(i, j int) bool {
		return combinedHistory[i].ChangedAt > combinedHistory[j].ChangedAt
	})
	if len(combinedHistory) == 0 && len(relatedProjects) > 1 {
		for _, rp := range relatedProjects {
			action := "selected"
			detail := "当前查看课题"
			if !rp.IsPrimary {
				action = "switched"
				detail = "该学生关联历史/备选课题记录"
			}
			combinedHistory = append(combinedHistory, TopicChangeItemDTO{
				ID:           "seed-proj-" + rp.ProjectID,
				ProjectID:    rp.ProjectID,
				ProjectName:  rp.ProjectName,
				Action:       action,
				CurrentTitle: rp.SelectedTopicTitle,
				Detail:       detail,
				ChangedAt:    fmt.Sprintf("进度 %d%%", rp.CompletionPct),
			})
		}
	}

	return MentorInspectDTO{
		ProjectID:              proj.ID,
		ProjectName:            proj.Name,
		StudentID:              proj.StudentID,
		StudentName:            student.Name,
		StudentGrade:           student.Grade,
		LastSyncedAt:           lastSynced,
		MentorMode:             cfgDTO.MentorMode,
		MentorTopicDetail:      cfgDTO.MentorTopicDetail,
		Keywords:               cfgDTO.Keywords,
		CareerGoal:             cfgDTO.CareerGoal,
		GPUSpec:                cfgDTO.GPUSpec,
		SelectedQuestion:       selectedQ,
		SelectedCandidateTitle: selectedCandTitle,
		SelectedCandidate:      selectedCandDTO,
		LiteratureGuard:        nil,
		FixedAnalysis:          cfgDTO.FixedAnalysis,
		TopicHistory:           combinedHistory,
		RelatedProjects:        relatedProjects,
		CompletionPct:          completionPct,
		CurrentVersion:         sched.CurrentVersion,
		Stages:                 sched.Stages,
		ScheduleVersions:       versions,
		SharedStageFiles:       sharedFiles,
		PaperCount:             paperCount,
		ProposalDeadline:       cfgDTO.ProposalDeadline,
		DaysRemaining:          daysRemaining,
		Experiments:            exps,
		Reports:                reps,
	}, nil
}

func (m *MentorManager) GetSyncedExperiments(ctx context.Context, projectID string) ([]ExperimentDTO, error) {
	return m.loadSyncedExperiments(ctx, projectID)
}

func (m *MentorManager) GetSubmittedReports(ctx context.Context, projectID string) ([]StageReportDTO, error) {
	return m.loadSubmittedReports(ctx, projectID)
}

func (m *MentorManager) ListFeedbacks(ctx context.Context, projectID string) ([]MentorFeedbackDTO, error) {
	type row struct {
		ID          string
		ProjectID   string
		MentorID    string
		MentorName  string
		TargetRef   string
		Category    string
		Content     string
		Status      string
		CreatedAt   string
		ConfirmedAt *string
	}
	var rows []row
	if err := m.DB.WithContext(ctx).
		Table("mentor_feedbacks AS f").
		Joins("LEFT JOIN users u ON u.id = f.mentor_id").
		Select("f.id, f.project_id, f.mentor_id, COALESCE(u.name, '导师') AS mentor_name, f.target_ref, f.category, f.content, f.status, f.created_at, f.confirmed_at").
		Where("f.project_id = ?", projectID).
		Order("f.created_at DESC, f.id DESC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]MentorFeedbackDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, MentorFeedbackDTO{
			ID:          r.ID,
			ProjectID:   r.ProjectID,
			MentorID:    r.MentorID,
			MentorName:  r.MentorName,
			TargetRef:   r.TargetRef,
			Category:    r.Category,
			Content:     r.Content,
			Status:      r.Status,
			CreatedAt:   r.CreatedAt,
			ConfirmedAt: strVal(r.ConfirmedAt),
		})
	}
	return out, nil
}

func (m *MentorManager) CreateFeedback(ctx context.Context, projectID, mentorID string, input CreateFeedbackInput) (MentorFeedbackDTO, error) {
	targetRef := strings.TrimSpace(input.TargetRef)
	content := strings.TrimSpace(input.Content)
	if targetRef == "" || content == "" {
		return MentorFeedbackDTO{}, BadRequest("请填写关联对象与具体指导建议")
	}
	if len([]rune(content)) > 2000 {
		return MentorFeedbackDTO{}, BadRequest("指导建议长度不能超过 2000 字")
	}
	category := strings.TrimSpace(input.Category)
	if category == "" {
		category = "选题与进度指导"
	}

	nowStr := time.Now().Format("01-02 15:04")
	rec := model.MentorFeedback{
		ID:        "fb-" + model.ID()[:10],
		ProjectID: projectID,
		MentorID:  mentorID,
		TargetRef: targetRef,
		Category:  category,
		Content:   content,
		Status:    "unread",
		CreatedAt: nowStr,
	}
	if err := m.DB.WithContext(ctx).Create(&rec).Error; err != nil {
		return MentorFeedbackDTO{}, err
	}

	var mentor model.User
	_ = m.DB.WithContext(ctx).Where("id = ?", mentorID).Take(&mentor).Error
	mentorName := mentor.Name
	if mentorName == "" {
		mentorName = "指导教师"
	}

	return MentorFeedbackDTO{
		ID:         rec.ID,
		ProjectID:  rec.ProjectID,
		MentorID:   rec.MentorID,
		MentorName: mentorName,
		TargetRef:  rec.TargetRef,
		Category:   rec.Category,
		Content:    rec.Content,
		Status:     rec.Status,
		CreatedAt:  rec.CreatedAt,
	}, nil
}

var stageCodeTokenRe = regexp.MustCompile(`\b([EFMQST]\d{2})\b`)

func (m *MentorManager) ConfirmFeedback(ctx context.Context, projectID, feedbackID string, input ConfirmFeedbackInput) (MentorFeedbackDTO, error) {
	var fb model.MentorFeedback
	err := m.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProject(tx, projectID); err != nil {
			return err
		}
		if err := tx.Where("project_id = ? AND id = ?", projectID, feedbackID).Take(&fb).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NotFound("指导意见不存在")
			}
			return err
		}
		if fb.Status == "confirmed" {
			return nil
		}

		now := time.Now().Format("01-02 15:04")
		if err := tx.Model(&model.MentorFeedback{}).Where("project_id = ? AND id = ?", projectID, feedbackID).
			Updates(map[string]any{"status": "confirmed", "confirmed_at": now}).Error; err != nil {
			return err
		}
		fb.Status = "confirmed"
		fb.ConfirmedAt = &now

		state, err := readScheduleState(tx, projectID)
		if err != nil {
			return err
		}

		placement := strings.TrimSpace(input.PlacementMode)
		switch placement {
		case "acknowledge_only":
			return nil
		case "refine_stage":
			targetID := strings.TrimSpace(input.TargetStageID)
			for i, stage := range state.stages {
				if (targetID != "" && stage.ID == targetID) || (targetID != "" && strings.EqualFold(stage.TaskCode, targetID)) {
					if stage.Status == "done" {
						return nil
					}
					stages := append([]model.PlanStage(nil), state.stages...)
					stages[i].Status = "refining"
					stages[i].ProgressNote = "已确认导师意见：" + truncateRunes(fb.Content, 36)
					if strings.TrimSpace(input.CustomDeliverable) != "" {
						stages[i].Deliverable = strings.TrimSpace(input.CustomDeliverable)
					}
					_, err := saveScheduleVersion(tx, projectID, state, stages, "确认导师意见并细化任务 "+stage.TaskCode)
					return err
				}
			}
			return nil
		case "insert_at", "append":
			taskID := deterministicSourceTaskID(projectID, "fb:"+fb.ID)
			for _, task := range state.stages {
				if task.ID == taskID {
					return nil
				}
			}
			taskCode := nextSourceTaskCode(state.stages, "fb:"+fb.ID)
			title := firstNonEmptyStr(strings.TrimSpace(input.CustomTitle), "落实导师建议："+truncateRunes(fb.TargetRef, 18))
			if !strings.HasPrefix(strings.ToUpper(title), strings.ToUpper(taskCode)) {
				title = taskCode + " " + title
			}
			weekRange := firstNonEmptyStr(strings.TrimSpace(input.CustomWeekRange), "第5—6周")
			deliverable := firstNonEmptyStr(strings.TrimSpace(input.CustomDeliverable), truncateRunes(fb.Content, 42))
			newStage := model.PlanStage{
				ID:           taskID,
				ProjectID:    projectID,
				TaskCode:     taskCode,
				Title:        title,
				WeekRange:    weekRange,
				Deliverable:  deliverable,
				Status:       "pending",
				ProgressNote: "根据导师指导意见选位加入排期",
			}
			ordered := append([]model.PlanStage(nil), state.stages...)
			sortPlanStages(ordered)
			var nextStages []model.PlanStage
			if placement == "insert_at" && input.InsertPosition >= 1 && input.InsertPosition <= len(ordered) {
				idx := input.InsertPosition - 1
				nextStages = make([]model.PlanStage, 0, len(ordered)+1)
				nextStages = append(nextStages, ordered[:idx]...)
				nextStages = append(nextStages, newStage)
				nextStages = append(nextStages, ordered[idx:]...)
			} else {
				nextStages = append(ordered, newStage)
			}
			for k := range nextStages {
				nextStages[k].SortOrder = k + 1
			}
			_, err := saveScheduleVersion(tx, projectID, state, nextStages, fmt.Sprintf("按导师意见插入排期任务 %s", taskCode))
			return err
		}

		if match := stageCodeTokenRe.FindStringSubmatch(strings.ToUpper(fb.TargetRef + " " + fb.Content)); len(match) > 0 {
			for i, stage := range state.stages {
				if !strings.EqualFold(stage.TaskCode, match[1]) {
					continue
				}
				if stage.Status == "done" {
					return nil
				}
				stages := append([]model.PlanStage(nil), state.stages...)
				stages[i].Status = "refining"
				stages[i].ProgressNote = "已确认导师意见：" + truncateRunes(fb.Content, 24)
				_, err := saveScheduleVersion(tx, projectID, state, stages, "确认导师意见并细化任务 "+stage.TaskCode)
				return err
			}
		}

		if boolDefault(input.CreateFollowupTask, true) {
			_, err := saveSourceTask(tx, projectID, state, sourceTaskPayload{
				SourceRef:    "fb:" + fb.ID,
				Title:        "落实导师建议：" + truncateRunes(fb.TargetRef, 18),
				Deliverable:  truncateRunes(fb.Content, 42),
				ProgressNote: "来自导师指导意见确认",
			})
			return err
		}
		return nil
	})
	if err != nil {
		return MentorFeedbackDTO{}, err
	}

	var mentor model.User
	_ = m.DB.WithContext(ctx).Where("id = ?", fb.MentorID).Take(&mentor).Error
	mentorName := mentor.Name
	if mentorName == "" {
		mentorName = "指导教师"
	}

	return MentorFeedbackDTO{
		ID:          fb.ID,
		ProjectID:   fb.ProjectID,
		MentorID:    fb.MentorID,
		MentorName:  mentorName,
		TargetRef:   fb.TargetRef,
		Category:    fb.Category,
		Content:     fb.Content,
		Status:      fb.Status,
		CreatedAt:   fb.CreatedAt,
		ConfirmedAt: strVal(fb.ConfirmedAt),
	}, nil
}

type AddMentorStudentInput struct {
	LoginName         string `json:"login_name"`
	Name              string `json:"name"`
	Password          string `json:"password,omitempty"`
	Grade             string `json:"grade,omitempty"`
	Major             string `json:"major,omitempty"`
	ProjectName       string `json:"project_name,omitempty"`
	MentorMode        string `json:"mentor_mode,omitempty"`
	MentorTopicDetail string `json:"mentor_topic_detail,omitempty"`
}

type AddMentorStudentResultDTO struct {
	StudentID         string `json:"student_id"`
	LoginName         string `json:"login_name"`
	StudentName       string `json:"student_name"`
	Grade             string `json:"grade,omitempty"`
	Major             string `json:"major,omitempty"`
	ProjectID         string `json:"project_id"`
	ProjectName       string `json:"project_name"`
	CreatedNewAccount bool   `json:"created_new_account"`
}

func (m *MentorManager) AddMentorStudent(ctx context.Context, mentorID string, in AddMentorStudentInput) (AddMentorStudentResultDTO, error) {
	loginName := strings.TrimSpace(in.LoginName)
	name := strings.TrimSpace(in.Name)
	if loginName == "" {
		return AddMentorStudentResultDTO{}, BadRequest("请填写学生登录账号（如学号或拼音账号）")
	}
	if len(loginName) < 3 || len(loginName) > 48 {
		return AddMentorStudentResultDTO{}, BadRequest("学生登录账号长度需在 3—48 个字符之间")
	}
	mode := strings.TrimSpace(in.MentorMode)
	switch mode {
	case "fixed", "scoped", "multiple", "open":
	default:
		mode = "open"
	}
	topicDetail := strings.TrimSpace(in.MentorTopicDetail)

	var out AddMentorStudentResultDTO
	err := m.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var stu model.User
		findErr := tx.Where("login_name = ?", loginName).Take(&stu).Error
		createdNew := false

		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			createdNew = true
			pwd := strings.TrimSpace(in.Password)
			if pwd == "" {
				pwd = "123456"
			}
			if len(pwd) < 6 {
				return BadRequest("初始登录密码长度不能少于 6 位")
			}
			hash, herr := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
			if herr != nil {
				return herr
			}
			if name == "" {
				name = loginName
			}
			stu = model.User{
				ID:           "stu-" + model.ID()[:10],
				LoginName:    loginName,
				PasswordHash: string(hash),
				Name:         name,
				Role:         "student",
				Grade:        strings.TrimSpace(in.Grade),
				Major:        strings.TrimSpace(in.Major),
				AdvisorID:    &mentorID,
				Onboarded:    false,
			}
			if err := tx.Create(&stu).Error; err != nil {
				return err
			}
		} else if findErr != nil {
			return findErr
		} else {
			if stu.Role != "student" {
				return BadRequest("该账号不是学生身份，无法添加为指导学生")
			}
			updates := map[string]any{"advisor_id": mentorID}
			if name != "" && stu.Name == stu.LoginName {
				updates["name"] = name
				stu.Name = name
			}
			if g := strings.TrimSpace(in.Grade); g != "" {
				updates["grade"] = g
				stu.Grade = g
			}
			if mj := strings.TrimSpace(in.Major); mj != "" {
				updates["major"] = mj
				stu.Major = mj
			}
			if err := tx.Model(&model.User{}).Where("id = ?", stu.ID).Updates(updates).Error; err != nil {
				return err
			}
		}

		// Check if student already has a project under this mentor or an unbound project we can bind.
		var existingProj model.Project
		projErr := tx.Where("student_id = ? AND mentor_id = ?", stu.ID, mentorID).Order("id ASC").Take(&existingProj).Error
		if errors.Is(projErr, gorm.ErrRecordNotFound) {
			var unboundProj model.Project
			if uerr := tx.Where("student_id = ? AND (mentor_id IS NULL OR mentor_id = '')", stu.ID).Order("id ASC").Take(&unboundProj).Error; uerr == nil && strings.TrimSpace(in.ProjectName) == "" {
				if err := tx.Model(&model.Project{}).Where("id = ?", unboundProj.ID).Updates(map[string]any{
					"mentor_id":   mentorID,
					"mentor_mode": mode,
				}).Error; err != nil {
					return err
				}
				if topicDetail != "" {
					_ = tx.Model(&model.PlanningConfig{}).Where("project_id = ?", unboundProj.ID).Updates(map[string]any{
						"mentor_mode":         mode,
						"mentor_topic_detail": topicDetail,
					}).Error
				}
				existingProj = unboundProj
			} else {
				pid := "proj-" + model.ID()[:10]
				projName := strings.TrimSpace(in.ProjectName)
				if projName == "" {
					projName = stu.Name + "的科研课题空间"
				}
				rq := ""
				if mode == "fixed" && topicDetail != "" {
					rq = topicDetail
				}
				defaultHours := 20
				existingProj = model.Project{
					ID:               pid,
					Code:             "课题 " + pid[5:11],
					StudentID:        stu.ID,
					MentorID:         &mentorID,
					Name:             projName,
					Field:            firstNonEmptyStr(stu.Major, "人工智能与计算机科学"),
					GPUSpec:          "单卡 GPU (24GB)",
					CareerGoal:       "算法工程与学术研究",
					MentorMode:       mode,
					ResearchQuestion: rq,
					Status:           "active",
				}
				if err := tx.Create(&existingProj).Error; err != nil {
					return err
				}
				cfg := model.PlanningConfig{
					ID:                "config-" + pid,
					ProjectID:         pid,
					MentorMode:        mode,
					MentorTopicDetail: topicDetail,
					DegreeReq:         "硕士学位论文与实验复现验证",
					GPUSpec:           existingProj.GPUSpec,
					WeeklyHours:       &defaultHours,
					DatasetsJSON:      "[]",
					CareerGoal:        existingProj.CareerGoal,
					SkillFocus:        "文献调研、方法实现与实验验证",
				}
				if err := tx.Create(&cfg).Error; err != nil {
					return err
				}
			}
		} else if projErr != nil {
			return projErr
		}

		out = AddMentorStudentResultDTO{
			StudentID:         stu.ID,
			LoginName:         stu.LoginName,
			StudentName:       stu.Name,
			Grade:             stu.Grade,
			Major:             stu.Major,
			ProjectID:         existingProj.ID,
			ProjectName:       existingProj.Name,
			CreatedNewAccount: createdNew,
		}
		return nil
	})
	return out, err
}

func (m *MentorManager) RemoveMentorStudent(ctx context.Context, mentorID, studentID string) error {
	sid := strings.TrimSpace(studentID)
	if sid == "" {
		return BadRequest("缺少学生标识")
	}
	return m.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Project{}).
			Where("student_id = ? AND mentor_id = ?", sid, mentorID).
			Update("mentor_id", nil).Error; err != nil {
			return err
		}
		return tx.Model(&model.User{}).
			Where("id = ? AND advisor_id = ?", sid, mentorID).
			Update("advisor_id", nil).Error
	})
}
