package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"researchai/internal/middleware"
	"researchai/internal/model"
	"researchai/internal/pkg/response"
)

// scheduleStage is a plan stage plus the 2-week timeline columns the schedule page renders.
type scheduleStage struct {
	model.PlanStage
	StartSlot int `json:"start_slot"`
	SpanSlots int `json:"span_slots"`
}

type schedulePayload struct {
	ProjectID      string          `json:"project_id"`
	CurrentVersion string          `json:"current_version"`
	Stages         []scheduleStage `json:"stages"`
}

type snapshotTask struct {
	TaskCode string `json:"task_code"`
	Title    string `json:"title"`
	Status   string `json:"status"`
}

type scheduleVersion struct {
	ID            string         `json:"id"`
	VersionTag    string         `json:"version_tag"`
	ChangeSummary string         `json:"change_summary"`
	CreatedAt     string         `json:"created_at"`
	SnapshotTasks []snapshotTask `json:"snapshot_tasks"`
}

var digits = regexp.MustCompile(`\d+`)

func versionRank(tag string) int {
	parts := digits.FindAllString(tag, 2)
	rank := 0
	for _, p := range parts {
		n, _ := strconv.Atoi(p)
		rank = rank*1000 + n
	}
	return rank
}

// weekSlots maps "第5—7周" onto the two-week columns used by the schedule page.
func weekSlots(weekRange string) (start, span int) {
	parts := digits.FindAllString(weekRange, 2)
	if len(parts) == 0 {
		return 0, 1
	}
	first, _ := strconv.Atoi(parts[0])
	last := first
	if len(parts) > 1 {
		last, _ = strconv.Atoi(parts[1])
	}
	if last < first {
		last = first
	}
	return (first - 1) / 2, max(1, (last-first)/2+1)
}

// currentPlanVersion is the newest plan version of a project, falling back to the
// version carried by its stages when no version record has been written yet.
func (a *API) currentPlanVersion(project string) (string, error) {
	var versions []model.PlanVersion
	if err := a.DB.Where("project_id = ?", project).Order("created_at DESC").Find(&versions).Error; err != nil {
		return "", err
	}
	current := ""
	for _, v := range versions {
		if current == "" || versionRank(v.VersionTag) >= versionRank(current) {
			current = v.VersionTag
		}
	}
	if current != "" {
		return current, nil
	}
	var stages []model.PlanStage
	if err := a.DB.Where("project_id = ?", project).Find(&stages).Error; err != nil {
		return "", err
	}
	for _, s := range stages {
		if current == "" || versionRank(s.PlanVersion) > versionRank(current) {
			current = s.PlanVersion
		}
	}
	return current, nil
}

func (a *API) buildSchedule(project string) (*schedulePayload, error) {
	version, err := a.currentPlanVersion(project)
	if err != nil {
		return nil, err
	}
	var rows []model.PlanStage
	if version != "" {
		if err = a.DB.Where("project_id = ? AND plan_version = ?", project, version).Order("task_code").Find(&rows).Error; err != nil {
			return nil, err
		}
	}
	if len(rows) == 0 {
		if err = a.DB.Where("project_id = ?", project).Order("task_code").Find(&rows).Error; err != nil {
			return nil, err
		}
	}
	out := make([]scheduleStage, 0, len(rows))
	for _, r := range rows {
		start, span := weekSlots(r.WeekRange)
		out = append(out, scheduleStage{PlanStage: r, StartSlot: start, SpanSlots: span})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartSlot < out[j].StartSlot })
	return &schedulePayload{ProjectID: project, CurrentVersion: version, Stages: out}, nil
}

func (a *API) schedule(c *gin.Context) {
	payload, err := a.buildSchedule(c.Param("id"))
	if err != nil {
		dbError(c)
		return
	}
	response.OK(c, payload)
}

func (a *API) scheduleVersions(c *gin.Context) {
	var rows []model.PlanVersion
	if a.DB.Where("project_id = ?", c.Param("id")).Order("created_at DESC").Find(&rows).Error != nil {
		dbError(c)
		return
	}
	out := make([]scheduleVersion, 0, len(rows))
	for _, r := range rows {
		item := scheduleVersion{ID: r.ID, VersionTag: r.VersionTag, ChangeSummary: r.ChangeSummary, CreatedAt: r.CreatedAt, SnapshotTasks: []snapshotTask{}}
		var tasks []snapshotTask
		if json.Unmarshal([]byte(r.SnapshotJSON), &tasks) == nil && tasks != nil {
			item.SnapshotTasks = tasks
		}
		out = append(out, item)
	}
	response.OK(c, out)
}

var stageStatuses = map[string]bool{"done": true, "in_progress": true, "refining": true, "pending": true}

func (a *API) updateSchedule(c *gin.Context) {
	project := c.Param("id")
	var b struct {
		BaseVersion   string          `json:"base_version"`
		ChangeSummary string          `json:"change_summary"`
		Stages        []scheduleStage `json:"stages"`
	}
	if c.ShouldBindJSON(&b) != nil || len(b.Stages) == 0 {
		bad(c)
		return
	}
	for _, s := range b.Stages {
		if strings.TrimSpace(s.TaskCode) == "" || strings.TrimSpace(s.Title) == "" || strings.TrimSpace(s.WeekRange) == "" || !stageStatuses[s.Status] {
			bad(c)
			return
		}
	}
	current, err := a.currentPlanVersion(project)
	if err != nil {
		dbError(c)
		return
	}
	if b.BaseVersion != current {
		response.Fail(c, 409, 40901, "计划已被更新，请刷新后再改")
		return
	}
	parts := digits.FindAllString(current, 2)
	major := 1
	if len(parts) > 0 {
		if major, err = strconv.Atoi(parts[0]); err != nil {
			dbError(c)
			return
		}
	}
	next := fmt.Sprintf("v%d.0", major+1)
	summary := strings.TrimSpace(b.ChangeSummary)
	if summary == "" {
		summary = "调整阶段任务排期"
	}

	snapshot := make([]snapshotTask, 0, len(b.Stages))
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		seen := map[string]bool{}
		for _, s := range b.Stages {
			row := s.PlanStage
			if row.ID == "" {
				row.ID = model.ID()
			}
			var existing model.PlanStage
			found := tx.Where("project_id = ? AND id = ?", project, row.ID).Take(&existing).Error
			if found != nil && !errors.Is(found, gorm.ErrRecordNotFound) {
				return found
			}
			// Completed stages are an immutable record: keep their fields, only move the version.
			if found == nil && existing.Status == "done" {
				row = existing
			}
			row.ProjectID, row.PlanVersion = project, next
			if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
				return err
			}
			seen[row.ID] = true
			snapshot = append(snapshot, snapshotTask{TaskCode: row.TaskCode, Title: row.Title, Status: row.Status})
		}
		// Stages dropped from the plan are removed unless they are completed or already hold archived files.
		var stale []model.PlanStage
		if err := tx.Where("project_id = ? AND status <> 'done'", project).Find(&stale).Error; err != nil {
			return err
		}
		for _, s := range stale {
			if seen[s.ID] {
				continue
			}
			var files int64
			if err := tx.Model(&model.StageFile{}).Where("project_id = ? AND stage_id = ?", project, s.ID).Count(&files).Error; err != nil {
				return err
			}
			if files == 0 {
				if err := tx.Delete(&model.PlanStage{}, "id = ?", s.ID).Error; err != nil {
					return err
				}
			}
		}
		if err := tx.Model(&model.PlanStage{}).Where("project_id = ?", project).Update("plan_version", next).Error; err != nil {
			return err
		}
		raw, _ := json.Marshal(snapshot)
		return tx.Create(&model.PlanVersion{ID: model.ID(), ProjectID: project, VersionTag: next, ChangeSummary: summary, SnapshotJSON: string(raw), CreatedAt: model.Now()}).Error
	})
	if err != nil {
		dbError(c)
		return
	}
	payload, err := a.buildSchedule(project)
	if err != nil {
		dbError(c)
		return
	}
	response.OK(c, payload)
}

const maxStageFileBytes = 32 << 20

var stageFileExts = map[string]string{
	".doc": "application/msword", ".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".pdf": "application/pdf", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp",
	".svg": "image/svg+xml", ".xls": "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", ".csv": "text/csv",
}

func safeFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "." || name == ".." || name == "" {
		return ""
	}
	if runes := []rune(name); len(runes) > 120 {
		name = string(runes[:120])
	}
	return name
}

func (a *API) stageFile(c *gin.Context) (model.StageFile, string, bool) {
	project, stage, file := c.Param("id"), c.Param("sid"), c.Param("fid")
	var row model.StageFile
	if a.DB.Where("project_id = ? AND stage_id = ? AND id = ?", project, stage, file).Take(&row).Error != nil {
		missing(c)
		return row, "", false
	}
	// The stored path is derived, never trusted from the database row.
	stored := fmt.Sprintf("%s/stage-files/%s/%s-%s", project, stage, row.ID, row.FileName)
	if strings.ReplaceAll(row.StoredPath, "\\", "/") != stored {
		missing(c)
		return row, "", false
	}
	root, err := filepath.EvalSymlinks(a.Cfg.Server.Upload)
	if err != nil {
		missing(c)
		return row, "", false
	}
	rel, err := filepath.Localize(stored)
	if err != nil {
		missing(c)
		return row, "", false
	}
	path := filepath.Join(root, rel)
	if resolved, e := filepath.EvalSymlinks(path); e != nil || resolved != path {
		missing(c)
		return row, "", false
	}
	if info, e := os.Stat(path); e != nil || !info.Mode().IsRegular() {
		missing(c)
		return row, "", false
	}
	return row, path, true
}

func (a *API) listStageFiles(c *gin.Context) {
	var stage model.PlanStage
	if a.DB.Where("project_id = ? AND id = ?", c.Param("id"), c.Param("sid")).Take(&stage).Error != nil {
		missing(c)
		return
	}
	var rows []model.StageFile
	if a.DB.Where("project_id = ? AND stage_id = ?", c.Param("id"), c.Param("sid")).Order("created_at").Find(&rows).Error != nil {
		dbError(c)
		return
	}
	if rows == nil {
		rows = []model.StageFile{}
	}
	response.OK(c, rows)
}

func (a *API) uploadStageFile(c *gin.Context) {
	project, stage := c.Param("id"), c.Param("sid")
	var owned model.PlanStage
	if a.DB.Where("project_id = ? AND id = ?", project, stage).Take(&owned).Error != nil {
		missing(c)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxStageFileBytes)
	header, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, http.StatusBadRequest, 40001, "请选择不超过 32MB 的成果文件")
		return
	}
	name := safeFileName(header.Filename)
	ctype, allowed := stageFileExts[strings.ToLower(filepath.Ext(name))]
	if name == "" || !allowed {
		response.Fail(c, http.StatusBadRequest, 40001, "仅支持 Word、PDF、图片、Excel、CSV 格式的文件")
		return
	}
	src, err := header.Open()
	if err != nil {
		bad(c)
		return
	}
	defer src.Close()
	data, err := io.ReadAll(src)
	if err != nil || len(data) == 0 {
		response.Fail(c, http.StatusBadRequest, 40001, "文件为空或读取失败")
		return
	}
	if detected := header.Header.Get("Content-Type"); detected != "" {
		ctype = detected
	}
	row := model.StageFile{ID: model.ID(), ProjectID: project, StageID: stage, FileName: name, SizeBytes: int64(len(data)), MimeType: ctype, Note: strings.TrimSpace(c.Request.FormValue("note")), UploadedBy: middleware.Identity(c).ID, CreatedAt: model.Now()}
	row.StoredPath = fmt.Sprintf("%s/stage-files/%s/%s-%s", project, stage, row.ID, name)
	rel, err := filepath.Localize(row.StoredPath)
	if err != nil {
		bad(c)
		return
	}
	path := filepath.Join(a.Cfg.Server.Upload, rel)
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		dbError(c)
		return
	}
	// Write beside the target and rename so an interrupted write never leaves a half file under the final name.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".part-*")
	if err != nil {
		dbError(c)
		return
	}
	_, werr := tmp.Write(data)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		dbError(c)
		return
	}
	if a.DB.Create(&row).Error != nil {
		_ = os.Remove(path)
		dbError(c)
		return
	}
	response.Send(c, http.StatusCreated, 0, "ok", row)
}

func (a *API) downloadStageFile(c *gin.Context) {
	row, path, ok := a.stageFile(c)
	if !ok {
		return
	}
	ctype := row.MimeType
	// Only PDF and raster images keep their content type; everything else (SVG included) is
	// handed over as an opaque attachment so the browser never renders uploaded markup in-origin.
	keepType := (strings.HasPrefix(ctype, "image/") && ctype != "image/svg+xml") || ctype == "application/pdf"
	if !keepType {
		ctype = "application/octet-stream"
	}
	c.Header("Content-Type", ctype)
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": row.FileName}))
	c.Header("X-Content-Type-Options", "nosniff")
	c.File(path)
}

func (a *API) deleteStageFile(c *gin.Context) {
	row, path, ok := a.stageFile(c)
	if !ok {
		return
	}
	if a.DB.Delete(&model.StageFile{}, "id = ?", row.ID).Error != nil {
		dbError(c)
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		dbError(c)
		return
	}
	c.Status(http.StatusNoContent)
}
