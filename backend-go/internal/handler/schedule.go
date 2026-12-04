package handler

import (
	"errors"
	"fmt"
	"io"
	"net/url"

	"github.com/gin-gonic/gin"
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
	out, err := a.scheduleSvc().GetSchedule(c.Request.Context(), c.Param("id"))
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

func (a *API) inspectArchiveMaterials(c *gin.Context) {
	out, err := a.scheduleSvc().InspectArchiveMaterials(c.Request.Context(), c.Param("id"))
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
	fh, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, 400, 40001, "请选择要提交的阶段成果文件")
		return
	}
	if fh.Size > 32*1024*1024 {
		response.Fail(c, 400, 40001, "单个阶段成果文件不能超过 32MB")
		return
	}
	src, err := fh.Open()
	if err != nil {
		response.Fail(c, 400, 40001, "读取上传文件失败")
		return
	}
	defer src.Close()
	content, err := io.ReadAll(io.LimitReader(src, 32*1024*1024+1))
	if err != nil {
		response.Fail(c, 400, 40001, "读取上传文件内容失败")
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
	diskPath, filename, mimeType, err := a.scheduleSvc().OpenDeliverable(
		c.Request.Context(),
		c.Param("id"),
		c.Param("sid"),
		c.Param("did"),
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.Header("Content-Type", mimeType)
	c.Header("Content-Disposition", fmt.Sprintf("inline; filename*=UTF-8''%s", url.PathEscape(filename)))
	c.File(diskPath)
}
