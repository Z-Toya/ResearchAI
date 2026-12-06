package handler

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"os"
	"path"
	"path/filepath"
	"researchai/internal/middleware"
	"researchai/internal/model"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
	"strconv"
	"strings"
)

const projectFields = "p.id,p.code,p.name,p.field,COALESCE(p.mentor_id,'') AS mentor_id,COALESCE(u.name,'') AS mentor_name,p.mentor_mode,p.completion_pct,p.gpu_spec,p.career_goal,p.current_stage_idx,p.research_question,(SELECT COUNT(*) FROM papers WHERE project_id=p.id AND parse_status NOT IN ('deleted','deleting')) AS paper_count,(SELECT COUNT(DISTINCT exp_code) FROM experiments WHERE project_id=p.id) AS experiment_count"

func (a *API) summaries() *gorm.DB {
	return a.DB.Table("projects AS p").Joins("LEFT JOIN users u ON u.id=p.mentor_id").Select(projectFields)
}
func (a *API) projects(c *gin.Context) {
	out, e := rows(a.summaries().Where("student_id=?", middleware.Identity(c).ID).Order("p.id"))
	if e != nil {
		dbError(c)
		return
	}
	response.OK(c, out)
}
func (a *API) ideateProjects(c *gin.Context) {
	var body service.IdeateProjectsInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	out, err := a.planningSvc().IdeateProjects(c.Request.Context(), c.GetString("trace_id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) create(c *gin.Context) {
	var b struct {
		Name              string                         `json:"name"`
		Field             string                         `json:"field"`
		GPU               string                         `json:"gpu_spec"`
		Goal              string                         `json:"career_goal"`
		Question          string                         `json:"research_question"`
		MentorMode        string                         `json:"mentor_mode"`
		DegreeReq         string                         `json:"degree_req"`
		SkillFocus        string                         `json:"skill_focus"`
		MentorID          *string                        `json:"mentor_id"`
		Datasets          []service.DatasetItem          `json:"datasets"`
		InitialCandidates []service.CreateCandidateInput `json:"initial_candidates"`
	}
	if c.ShouldBindJSON(&b) != nil || strings.TrimSpace(b.Name) == "" {
		bad(c)
		return
	}
	mode := strings.TrimSpace(b.MentorMode)
	switch mode {
	case "fixed", "multiple", "scoped", "open":
	default:
		mode = "open"
	}
	cleanDatasets := make([]service.DatasetItem, 0, len(b.Datasets))
	for _, ds := range b.Datasets {
		if strings.TrimSpace(ds.Name) == "" {
			continue
		}
		st := ds.Status
		if st != "ready" && st != "pending" {
			st = "ready"
		}
		cleanDatasets = append(cleanDatasets, service.DatasetItem{Name: strings.TrimSpace(ds.Name), Status: st})
	}
	dsBytes, _ := json.Marshal(cleanDatasets)

	id := model.ID()
	u := middleware.Identity(c)
	var explicitMentor any
	hasExplicitMentor := b.MentorID != nil
	if hasExplicitMentor {
		mid := strings.TrimSpace(*b.MentorID)
		if mid != "" {
			mentor, ok := resolveMentorUser(a.DB, mid)
			if !ok {
				response.Fail(c, 404, 40401, "未找到该指导老师账户 ID，请核对导师账户 ID 或登录账号")
				return
			}
			explicitMentor = mentor.ID
		} else {
			explicitMentor = nil
		}
	}
	e := a.DB.Transaction(func(tx *gorm.DB) error {
		if hasExplicitMentor {
			if err := tx.Exec(
				"INSERT INTO projects(id,code,student_id,mentor_id,name,field,gpu_spec,career_goal,mentor_mode,research_question) VALUES(?,?,?,?,?,?,?,?,?,?)",
				id, "课题 "+id[:6], u.ID, explicitMentor, strings.TrimSpace(b.Name), strings.TrimSpace(b.Field), strings.TrimSpace(b.GPU), strings.TrimSpace(b.Goal), mode, strings.TrimSpace(b.Question),
			).Error; err != nil {
				return err
			}
		} else if err := tx.Exec(
			"INSERT INTO projects(id,code,student_id,mentor_id,name,field,gpu_spec,career_goal,mentor_mode,research_question) SELECT ?,?,?,advisor_id,?,?,?,?,?,? FROM users WHERE id=?",
			id, "课题 "+id[:6], u.ID, strings.TrimSpace(b.Name), strings.TrimSpace(b.Field), strings.TrimSpace(b.GPU), strings.TrimSpace(b.Goal), mode, strings.TrimSpace(b.Question), u.ID,
		).Error; err != nil {
			return err
		}
		if err := tx.Exec(
			"INSERT INTO planning_configs(id,project_id,mentor_mode,degree_req,gpu_spec,weekly_hours,datasets_json,career_goal,skill_focus) VALUES(?,?,?,?,?,20,?,?,?)",
			"config-"+id, id, mode, strings.TrimSpace(b.DegreeReq), strings.TrimSpace(b.GPU), string(dsBytes), strings.TrimSpace(b.Goal), strings.TrimSpace(b.SkillFocus),
		).Error; err != nil {
			return err
		}
		cfgDTO := service.PlanningConfigDTO{
			ProjectID:   id,
			MentorMode:  mode,
			DegreeReq:   strings.TrimSpace(b.DegreeReq),
			GPUSpec:     strings.TrimSpace(b.GPU),
			WeeklyHours: 20,
			Datasets:    cleanDatasets,
			CareerGoal:  strings.TrimSpace(b.Goal),
			SkillFocus:  strings.TrimSpace(b.SkillFocus),
		}
		if err := service.SeedInitialCandidates(tx, id, cfgDTO, b.InitialCandidates); err != nil {
			return err
		}
		return service.RecordProjectLifecycleTopicChange(tx, id, service.TopicChangeItemDTO{
			ProjectID:    id,
			ProjectName:  strings.TrimSpace(b.Name),
			Action:       "project_created",
			CurrentTitle: strings.TrimSpace(b.Name),
			Detail:       "学生新建课题空间，已自动同步至导师端",
		})
	})
	if e != nil {
		dbError(c)
		return
	}
	out, e := rows(a.summaries().Where("p.id=?", id))
	if e != nil || len(out) != 1 {
		dbError(c)
		return
	}
	response.Send(c, 201, 0, "ok", out[0])
}

func (a *API) updateProject(c *gin.Context) {
	id := c.Param("id")
	u := middleware.Identity(c)
	var b struct {
		Name     *string `json:"name"`
		Field    *string `json:"field"`
		MentorID *string `json:"mentor_id"`
	}
	if c.ShouldBindJSON(&b) != nil {
		bad(c)
		return
	}
	var proj model.Project
	if err := a.DB.Where("id = ? AND student_id = ?", id, u.ID).Take(&proj).Error; err != nil {
		missing(c)
		return
	}
	updates := map[string]any{}
	if b.Name != nil {
		trimmed := strings.TrimSpace(*b.Name)
		if trimmed == "" {
			response.Fail(c, 400, 40001, "课题名称不能为空")
			return
		}
		updates["name"] = trimmed
	}
	if b.Field != nil {
		updates["field"] = strings.TrimSpace(*b.Field)
	}
	if b.MentorID != nil {
		mid := strings.TrimSpace(*b.MentorID)
		if mid == "" {
			updates["mentor_id"] = nil
		} else {
			mentor, ok := resolveMentorUser(a.DB, mid)
			if !ok {
				response.Fail(c, 404, 40401, "未找到该指导老师账户 ID，请核对导师账户 ID 或登录账号")
				return
			}
			updates["mentor_id"] = mentor.ID
			_ = a.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("advisor_id", mentor.ID).Error
		}
	}
	if len(updates) > 0 {
		if err := a.DB.Model(&model.Project{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			dbError(c)
			return
		}
	}
	out, e := rows(a.summaries().Where("p.id = ?", id))
	if e != nil || len(out) != 1 {
		dbError(c)
		return
	}
	response.OK(c, out[0])
}

func (a *API) deleteProject(c *gin.Context) {
	id := c.Param("id")
	u := middleware.Identity(c)

	var deletedName string
	var remainingIDs []string
	var notFound bool

	err := a.DB.Transaction(func(tx *gorm.DB) error {
		var proj model.Project
		if err := tx.Where("id = ? AND student_id = ?", id, u.ID).Take(&proj).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				notFound = true
				return nil
			}
			return err
		}
		deletedName = proj.Name

		// Delete dependent rows in strict foreign-key order (compatible with both SQLite and PostgreSQL).
		tables := []string{
			"model_call_logs",
			"qa_messages",
			"qa_sessions",
			"chapter_caches",
			"paper_pages",
			"annotations",
			"papers",
			"experiment_metrics",
			"experiments",
			"stage_reports",
			"stage_files",
			"recommendations",
			"recommendation_favorites",
			"mentor_feedbacks",
			"notes",
			"plan_versions",
			"plan_stages",
			"candidate_topics",
			"planning_configs",
		}
		for _, tbl := range tables {
			if err := tx.Exec("DELETE FROM "+tbl+" WHERE project_id = ?", id).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec("DELETE FROM projects WHERE id = ?", id).Error; err != nil {
			return err
		}

		var siblings []model.Project
		if err := tx.Where("student_id = ?", u.ID).Order("id").Find(&siblings).Error; err != nil {
			return err
		}
		remainingIDs = make([]string, 0, len(siblings))
		for _, s := range siblings {
			remainingIDs = append(remainingIDs, s.ID)
		}
		if len(siblings) > 0 {
			_ = service.RecordProjectLifecycleTopicChange(tx, siblings[0].ID, service.TopicChangeItemDTO{
				ProjectID:     siblings[0].ID,
				ProjectName:   siblings[0].Name,
				Action:        "project_deleted",
				PreviousTitle: deletedName,
				CurrentTitle:  "已移除课题《" + deletedName + "》",
				Detail:        "学生删除了课题空间，导师端关联课题列表已同步减少",
			})
		}
		return nil
	})
	if err != nil {
		dbError(c)
		return
	}
	if notFound {
		response.Fail(c, 404, 40401, "课题不存在或已删除")
		return
	}
	if isSafeProjectPathSegment(id) {
		for _, root := range a.uploadRoots() {
			_ = os.RemoveAll(filepath.Join(root, id))
			_ = os.RemoveAll(filepath.Join(root, "deliverables", id))
			_ = os.RemoveAll(filepath.Join(root, "projects", id))
		}
	}
	nextID := ""
	if len(remainingIDs) > 0 {
		nextID = remainingIDs[0]
	}
	response.OK(c, gin.H{
		"deleted_project_id":    id,
		"deleted_project_name":  deletedName,
		"remaining_project_ids": remainingIDs,
		"next_project_id":       nextID,
	})
}

func isSafeProjectPathSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `/\:`) {
		return false
	}
	return filepath.Base(seg) == seg && filepath.IsLocal(seg)
}

func (a *API) uploadRoots() []string {
	candidates := []string{strings.TrimSpace(a.Cfg.Server.Upload)}
	if a.PaperSvc != nil {
		candidates = append(candidates, strings.TrimSpace(a.PaperSvc.UploadDir))
	}
	if a.Schedule != nil {
		candidates = append(candidates, strings.TrimSpace(a.Schedule.UploadDir))
	}
	seen := map[string]bool{}
	roots := make([]string, 0, len(candidates))
	for _, r := range candidates {
		if r == "" {
			continue
		}
		clean := filepath.Clean(r)
		if !seen[clean] {
			seen[clean] = true
			roots = append(roots, clean)
		}
	}
	if len(roots) == 0 {
		roots = append(roots, filepath.Join(os.TempDir(), "researchai-uploads"))
	}
	return roots
}
func (a *API) overview(c *gin.Context) {
	id := c.Param("id")
	out, e := rows(a.summaries().Where("p.id=?", id))
	if e != nil || len(out) != 1 {
		dbError(c)
		return
	}
	p := out[0]
	stats := map[string]any{"paper_count": p["paper_count"], "experiment_count": p["experiment_count"]}
	for k, t := range map[string]string{"note_count": "notes", "annotation_count": "annotations", "unread_feedback_count": "mentor_feedbacks"} {
		q := a.DB.Table(t).Where("project_id=?", id)
		if t == "mentor_feedbacks" {
			q = q.Where("status='unread'")
		}
		var n int64
		if q.Count(&n).Error != nil {
			dbError(c)
			return
		}
		stats[k] = n
	}
	tasks, e := rows(a.DB.Table("plan_stages").Where("project_id=?", id).Select("id, task_code,title,week_range,status,progress_note AS verdict,deliverable").Order("task_code"))
	if e != nil {
		dbError(c)
		return
	}
	feedback, e := rows(a.DB.Table("mentor_feedbacks AS f").Joins("JOIN users u ON u.id=f.mentor_id").Where("f.project_id=?", id).Select("f.*,u.name AS mentor_name").Order("f.created_at DESC"))
	if e != nil {
		dbError(c)
		return
	}
	p["stats"] = stats
	p["recent_tasks"] = tasks
	p["feedbacks"] = feedback
	response.OK(c, p)
}
func (a *API) paperQuery(c *gin.Context) *gorm.DB {
	return a.DB.Table("papers").Where("project_id=? AND parse_status NOT IN ('deleted','deleting')", c.Param("id")).Select("id,code,title,authors,year,venue,category,parse_status,page_count,dataset_info,compute_info,focus,limitation,last_error,index_version,is_sample,source_url, (file_path IS NOT NULL AND file_path <> '') AS has_file")
}
func (a *API) legacyPapers(c *gin.Context) {
	v, e := rows(a.paperQuery(c).Order("code"))
	if e != nil {
		dbError(c)
		return
	}
	response.OK(c, v)
}
func (a *API) legacyPaper(c *gin.Context) {
	v, e := rows(a.paperQuery(c).Where("id=?", c.Param("pid")))
	if e != nil {
		dbError(c)
		return
	}
	if len(v) == 0 {
		missing(c)
		return
	}
	response.OK(c, v[0])
}
func (a *API) legacyPages(c *gin.Context) {
	v, e := rows(a.paperQuery(c).Where("id=?", c.Param("pid")))
	if e != nil {
		dbError(c)
		return
	}
	if len(v) == 0 {
		missing(c)
		return
	}
	lo, e1 := strconv.Atoi(c.DefaultQuery("from", "1"))
	hi, e2 := strconv.Atoi(c.DefaultQuery("to", "300"))
	if e1 != nil || e2 != nil || lo < 1 || hi < lo || hi-lo > 300 {
		bad(c)
		return
	}
	p, e := rows(a.DB.Table("paper_pages").Select("page_no,content").Where("project_id=? AND paper_id=? AND page_no BETWEEN ? AND ?", c.Param("id"), c.Param("pid"), lo, hi).Order("page_no"))
	if e != nil {
		dbError(c)
		return
	}
	v[0]["paper_id"] = c.Param("pid")
	v[0]["paper_code"] = v[0]["code"]
	v[0]["pages"] = p
	response.OK(c, v[0])
}
func normalizeStoredPaperRelPath(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	norm := strings.ReplaceAll(trimmed, `\`, "/")
	if strings.HasPrefix(norm, "/") || strings.Contains(norm, ":") {
		return "", false
	}
	for _, part := range strings.Split(norm, "/") {
		if part == ".." {
			return "", false
		}
	}
	cleaned := path.Clean(norm)
	cleaned = strings.TrimPrefix(cleaned, "./")
	if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	return cleaned, true
}

func (a *API) legacyOriginal(c *gin.Context) {
	project, paper := c.Param("id"), c.Param("pid")
	if !isSafeProjectPathSegment(project) || !isSafeProjectPathSegment(paper) {
		missing(c)
		return
	}
	var row struct{ FilePath string }
	if a.DB.Table("papers").Where("project_id=? AND id=? AND file_path IS NOT NULL AND parse_status NOT IN ('deleted','deleting')", project, paper).Take(&row).Error != nil {
		missing(c)
		return
	}
	canonicalSlash := project + "/" + paper + ".pdf"
	storedSlash, ok := normalizeStoredPaperRelPath(row.FilePath)
	rel := filepath.Join(project, paper+".pdf")
	if !ok || !filepath.IsLocal(rel) || storedSlash != canonicalSlash {
		missing(c)
		return
	}
	uploadDir := strings.TrimSpace(a.Cfg.Server.Upload)
	if uploadDir == "" && a.PaperSvc != nil {
		uploadDir = strings.TrimSpace(a.PaperSvc.UploadDir)
	}
	if uploadDir == "" {
		uploadDir = filepath.Join(os.TempDir(), "researchai-uploads")
	}
	root, err := filepath.EvalSymlinks(uploadDir)
	if err != nil {
		missing(c)
		return
	}
	filePath := filepath.Join(root, rel)
	resolved, e := filepath.EvalSymlinks(filePath)
	if e != nil || resolved != filePath {
		missing(c)
		return
	}
	if info, e := os.Stat(filePath); e != nil || !info.Mode().IsRegular() {
		missing(c)
		return
	}
	c.Header("Content-Type", "application/pdf")
	c.File(filePath)
}
