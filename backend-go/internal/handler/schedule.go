package handler

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"researchai/internal/middleware"
	"researchai/internal/model"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

func (a *API) scheduleSvc() *service.ScheduleManager {
	if a.Schedule != nil {
		if a.Schedule.UploadDir == "" && a.Cfg.Server.Upload != "" {
			cp := *a.Schedule
			cp.UploadDir = a.Cfg.Server.Upload
			return &cp
		}
		return a.Schedule
	}
	return service.NewScheduleManagerWithUpload(a.DB, a.Cfg.Server.Upload)
}

func (a *API) getSchedule(c *gin.Context) {
	onlySynced := middleware.Identity(c).Role == "mentor"
	out, err := a.scheduleSvc().GetScheduleWithScope(c.Request.Context(), c.Param("id"), onlySynced)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) updateSchedule(c *gin.Context) {
	var body service.UpdateScheduleInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	out, err := a.scheduleSvc().UpdateSchedule(c.Request.Context(), c.Param("id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) listScheduleVersions(c *gin.Context) {
	out, err := a.scheduleSvc().ListVersions(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) getMentorSyncStatus(c *gin.Context) {
	out, err := a.scheduleSvc().GetMentorSyncStatus(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) syncProgressToMentor(c *gin.Context) {
	var body service.MentorSyncInput
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		bad(c)
		return
	}
	out, err := a.scheduleSvc().SyncProgressToMentor(c.Request.Context(), c.Param("id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) inspectArchiveMaterials(c *gin.Context) {
	onlySynced := middleware.Identity(c).Role == "mentor"
	out, err := a.scheduleSvc().InspectArchiveMaterialsWithScope(c.Request.Context(), c.Param("id"), onlySynced)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) syncScheduleFromArchives(c *gin.Context) {
	var body service.SyncArchivesInput
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		bad(c)
		return
	}
	out, err := a.scheduleSvc().SyncArchiveMaterials(c.Request.Context(), c.Param("id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) uploadStageDeliverable(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxStageFileRequestBytes)
	fh, err := c.FormFile("file")
	if c.Request.MultipartForm != nil {
		defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			response.Fail(c, http.StatusRequestEntityTooLarge, 40001, "单次导入文件总大小不能超过 100MB")
			return
		}
		response.Fail(c, 400, 40001, "请选择要提交的阶段成果文件")
		return
	}
	if fh.Size > maxStageFileBytes {
		response.Fail(c, http.StatusRequestEntityTooLarge, 40001, "单次导入文件总大小不能超过 100MB")
		return
	}
	src, err := fh.Open()
	if err != nil {
		response.Fail(c, 400, 40001, "读取上传文件失败")
		return
	}
	defer src.Close()
	content, err := io.ReadAll(io.LimitReader(src, maxStageFileBytes+1))
	if err != nil {
		response.Fail(c, 400, 40001, "读取上传文件内容失败")
		return
	}
	if int64(len(content)) > maxStageFileBytes {
		response.Fail(c, http.StatusRequestEntityTooLarge, 40001, "单次导入文件总大小不能超过 100MB")
		return
	}
	note := c.PostForm("note")
	if note == "" {
		note = c.Query("note")
	}
	sourceType := c.PostForm("source_type")
	if sourceType == "" {
		sourceType = c.Query("source_type")
	}
	sourceExpID := c.PostForm("source_exp_id")
	if sourceExpID == "" {
		sourceExpID = c.Query("source_exp_id")
	}
	versionTag := c.PostForm("version_tag")
	if versionTag == "" {
		versionTag = c.Query("version_tag")
	}
	updateStatus := c.PostForm("update_status")
	if updateStatus == "" {
		updateStatus = c.Query("update_status")
	}
	mimeType := fh.Header.Get("Content-Type")
	stageDTO, delivDTO, err := a.scheduleSvc().UploadDeliverableWithMeta(
		c.Request.Context(),
		c.Param("id"),
		c.Param("sid"),
		fh.Filename,
		mimeType,
		note,
		content,
		service.UploadDeliverableMeta{
			SourceType:   sourceType,
			SourceExpID:  sourceExpID,
			VersionTag:   versionTag,
			UpdateStatus: updateStatus,
		},
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Send(c, 201, 0, "ok", gin.H{
		"stage":       stageDTO,
		"deliverable": delivDTO,
	})
}

func (a *API) updateStageDeliverable(c *gin.Context) {
	var body service.UpdateDeliverableInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	stageDTO, delivDTO, err := a.scheduleSvc().UpdateDeliverable(
		c.Request.Context(),
		c.Param("id"),
		c.Param("sid"),
		c.Param("did"),
		body,
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, gin.H{
		"stage":       stageDTO,
		"deliverable": delivDTO,
	})
}

func (a *API) deleteStageDeliverable(c *gin.Context) {
	stageDTO, err := a.scheduleSvc().DeleteDeliverable(
		c.Request.Context(),
		c.Param("id"),
		c.Param("sid"),
		c.Param("did"),
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, gin.H{"stage": stageDTO})
}

func (a *API) downloadStageDeliverable(c *gin.Context) {
	onlySynced := middleware.Identity(c).Role == "mentor"
	diskPath, filename, mimeType, err := a.scheduleSvc().OpenDeliverableWithScope(
		c.Request.Context(),
		c.Param("id"),
		c.Param("sid"),
		c.Param("did"),
		onlySynced,
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	keepType := (strings.HasPrefix(mimeType, "image/") && mimeType != "image/svg+xml") || mimeType == "application/pdf"
	if !keepType {
		mimeType = "application/octet-stream"
	}
	c.Header("Content-Type", mimeType)
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	c.Header("X-Content-Type-Options", "nosniff")
	c.File(diskPath)
}

const (
	maxStageBatchFiles       = 10
	maxStageFileBytes        = 100 << 20
	maxStageFileRequestBytes = maxStageFileBytes + (4 << 20)
)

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
	name = strings.TrimSpace(name)
	if name == "." || name == ".." || name == "" {
		return ""
	}
	return name
}

func buildStageStoredPath(project, stage, id, fileName string) string {
	candidate := id + "-" + fileName
	if len(candidate) <= 240 && !strings.ContainsAny(fileName, `/\:`) {
		return fmt.Sprintf("%s/stage-files/%s/%s", project, stage, candidate)
	}
	ext := strings.ToLower(filepath.Ext(fileName))
	return fmt.Sprintf("%s/stage-files/%s/%s%s", project, stage, id, ext)
}

func (a *API) stageFile(c *gin.Context) (model.StageFile, string, bool) {
	project, stage, file := c.Param("id"), c.Param("sid"), c.Param("fid")
	var row model.StageFile
	if a.DB.Where("project_id = ? AND stage_id = ? AND id = ?", project, stage, file).Take(&row).Error != nil {
		missing(c)
		return row, "", false
	}
	// The stored path is derived, never trusted blindly from the database row.
	legacyStored := fmt.Sprintf("%s/stage-files/%s/%s-%s", project, stage, row.ID, row.FileName)
	compactStored := fmt.Sprintf("%s/stage-files/%s/%s%s", project, stage, row.ID, strings.ToLower(filepath.Ext(row.FileName)))
	actualStored := strings.ReplaceAll(row.StoredPath, "\\", "/")
	if actualStored != legacyStored && actualStored != compactStored {
		missing(c)
		return row, "", false
	}
	root, err := filepath.EvalSymlinks(a.Cfg.Server.Upload)
	if err != nil {
		missing(c)
		return row, "", false
	}
	rel, err := filepath.Localize(actualStored)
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
	q := a.DB.Where("project_id = ? AND stage_id = ?", c.Param("id"), c.Param("sid"))
	if middleware.Identity(c).Role == "mentor" {
		q = q.Where("synced_to_mentor = ?", true)
	}
	if q.Order("created_at").Find(&rows).Error != nil {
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
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxStageFileRequestBytes)
	if err := c.Request.ParseMultipartForm(8 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			response.Fail(c, http.StatusRequestEntityTooLarge, 40001, "单次批量导入总大小不能超过 100MB")
			return
		}
		response.Fail(c, http.StatusBadRequest, 40001, "请选择要导入的成果文件（单次最多 10 个，总大小不超过 100MB）")
		return
	}
	form := c.Request.MultipartForm
	defer func() {
		if form != nil {
			_ = form.RemoveAll()
		}
	}()

	isBatchField := len(form.File["files"]) > 0
	headers := form.File["files"]
	if !isBatchField {
		headers = form.File["file"]
	}
	if len(headers) == 0 {
		response.Fail(c, http.StatusBadRequest, 40001, "请选择要导入的成果文件（单次最多 10 个，总大小不超过 100MB）")
		return
	}
	if len(headers) > maxStageBatchFiles {
		response.Fail(c, http.StatusBadRequest, 40001, fmt.Sprintf("单次最多批量导入 %d 个成果文件", maxStageBatchFiles))
		return
	}

	type preparedStageFile struct {
		name  string
		ctype string
		data  []byte
	}
	prepared := make([]preparedStageFile, 0, len(headers))
	var totalBytes int64

	for _, header := range headers {
		if header.Size > maxStageFileBytes {
			response.Fail(c, http.StatusRequestEntityTooLarge, 40001, "单次批量导入总大小不能超过 100MB")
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
		data, readErr := io.ReadAll(io.LimitReader(src, maxStageFileBytes+1))
		_ = src.Close()
		if readErr != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(readErr, &tooLarge) {
				response.Fail(c, http.StatusRequestEntityTooLarge, 40001, "单次批量导入总大小不能超过 100MB")
				return
			}
			response.Fail(c, http.StatusBadRequest, 40001, "文件为空或读取失败")
			return
		}
		if len(data) == 0 {
			response.Fail(c, http.StatusBadRequest, 40001, "文件为空或读取失败")
			return
		}
		totalBytes += int64(len(data))
		if totalBytes > maxStageFileBytes {
			response.Fail(c, http.StatusRequestEntityTooLarge, 40001, "单次批量导入总大小不能超过 100MB")
			return
		}
		if detected := header.Header.Get("Content-Type"); detected != "" {
			ctype = detected
		}
		prepared = append(prepared, preparedStageFile{name: name, ctype: ctype, data: data})
	}

	note := strings.TrimSpace(c.Request.FormValue("note"))
	uploaderID := middleware.Identity(c).ID
	created := make([]model.StageFile, 0, len(prepared))
	writtenPaths := make([]string, 0, len(prepared))
	cleanupWritten := func() {
		for _, p := range writtenPaths {
			_ = os.Remove(p)
		}
	}

	for _, item := range prepared {
		id := model.ID()
		stored := buildStageStoredPath(project, stage, id, item.name)
		rel, err := filepath.Localize(stored)
		if err != nil {
			cleanupWritten()
			bad(c)
			return
		}
		path := filepath.Join(a.Cfg.Server.Upload, rel)
		if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			cleanupWritten()
			dbError(c)
			return
		}
		tmp, err := os.CreateTemp(filepath.Dir(path), ".part-*")
		if err != nil {
			cleanupWritten()
			dbError(c)
			return
		}
		_, werr := tmp.Write(item.data)
		if cerr := tmp.Close(); werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = os.Rename(tmp.Name(), path)
		}
		if werr != nil {
			_ = os.Remove(tmp.Name())
			cleanupWritten()
			dbError(c)
			return
		}
		writtenPaths = append(writtenPaths, path)
		created = append(created, model.StageFile{
			ID:         id,
			ProjectID:  project,
			StageID:    stage,
			FileName:   item.name,
			SizeBytes:  int64(len(item.data)),
			MimeType:   item.ctype,
			Note:       note,
			StoredPath: stored,
			UploadedBy: uploaderID,
			CreatedAt:  model.Now(),
		})
	}

	if a.DB.Create(&created).Error != nil {
		cleanupWritten()
		dbError(c)
		return
	}

	if isBatchField {
		response.Send(c, http.StatusCreated, 0, "ok", gin.H{
			"uploaded_count": len(created),
			"files":          created,
		})
		return
	}
	response.Send(c, http.StatusCreated, 0, "ok", created[0])
}

func (a *API) downloadStageFile(c *gin.Context) {
	row, path, ok := a.stageFile(c)
	if !ok {
		return
	}
	if middleware.Identity(c).Role == "mentor" && !row.SyncedToMentor {
		missing(c)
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
