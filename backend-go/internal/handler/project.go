package handler

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"os"
	"path/filepath"
	"researchai/internal/middleware"
	"researchai/internal/model"
	"researchai/internal/pkg/response"
	"strconv"
	"strings"
)

const projectFields = "p.id,p.code,p.name,p.field,COALESCE(u.name,'') AS mentor_name,p.mentor_mode,p.completion_pct,p.gpu_spec,p.career_goal,p.current_stage_idx,p.research_question,(SELECT COUNT(*) FROM papers WHERE project_id=p.id AND parse_status NOT IN ('deleted','deleting')) AS paper_count,(SELECT COUNT(DISTINCT exp_code) FROM experiments WHERE project_id=p.id) AS experiment_count"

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
func (a *API) create(c *gin.Context) {
	var b struct {
		Name, Field string
		GPU         string `json:"gpu_spec"`
		Goal        string `json:"career_goal"`
		Question    string `json:"research_question"`
	}
	if c.ShouldBindJSON(&b) != nil || strings.TrimSpace(b.Name) == "" {
		bad(c)
		return
	}
	id := model.ID()
	u := middleware.Identity(c)
	e := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("INSERT INTO projects(id,code,student_id,mentor_id,name,field,gpu_spec,career_goal,research_question) SELECT ?,?,?,advisor_id,?,?,?,?,? FROM users WHERE id=?", id, "课题 "+id[:6], u.ID, b.Name, b.Field, b.GPU, b.Goal, b.Question, u.ID).Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO planning_configs(id,project_id,gpu_spec,career_goal) VALUES(?,?,?,?)", model.ID(), id, b.GPU, b.Goal).Error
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
	return a.DB.Table("papers").Where("project_id=? AND parse_status NOT IN ('deleted','deleting')", c.Param("id")).Select("id,code,title,authors,year,venue,category,parse_status,page_count,dataset_info,compute_info,focus,limitation,last_error,index_version,is_sample, (file_path IS NOT NULL AND file_path <> '') AS has_file")
}
func (a *API) papers(c *gin.Context) {
	v, e := rows(a.paperQuery(c).Order("code"))
	if e != nil {
		dbError(c)
		return
	}
	response.OK(c, v)
}
func (a *API) paper(c *gin.Context) {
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
func (a *API) pages(c *gin.Context) {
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
func (a *API) original(c *gin.Context) {
	project, paper := c.Param("id"), c.Param("pid")
	var row struct{ FilePath string }
	if a.DB.Table("papers").Where("project_id=? AND id=? AND file_path IS NOT NULL AND parse_status NOT IN ('deleted','deleting')", project, paper).Take(&row).Error != nil {
		missing(c)
		return
	}
	storedPath := project + "/" + paper + ".pdf"
	rel, err := filepath.Localize(storedPath)
	if err != nil || strings.ReplaceAll(row.FilePath, "\\", "/") != storedPath {
		missing(c)
		return
	}
	// macOS temporary directories and configured upload roots can themselves be symlinks.
	root, err := filepath.EvalSymlinks(a.Cfg.Server.Upload)
	if err != nil {
		missing(c)
		return
	}
	path := filepath.Join(root, rel)
	resolved, e := filepath.EvalSymlinks(path)
	if e != nil || resolved != path {
		missing(c)
		return
	}
	if info, e := os.Stat(path); e != nil || !info.Mode().IsRegular() {
		missing(c)
		return
	}
	c.Header("Content-Type", "application/pdf")
	c.File(path)
}
