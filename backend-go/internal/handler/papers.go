package handler

import (
	"io"
	"strings"

	"github.com/gin-gonic/gin"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

func (a *API) paperSvc() *service.PaperManager {
	if a.PaperSvc != nil {
		if a.PaperSvc.UploadDir == "" && a.Cfg.Server.Upload != "" {
			a.PaperSvc.UploadDir = a.Cfg.Server.Upload
		}
		if a.PaperSvc.Papers == nil && a.RAG != nil {
			a.PaperSvc.Papers = a.RAG
		}
		return a.PaperSvc
	}
	return service.NewPaperManager(a.DB, a.Cfg.Server.Upload, a.RAG)
}

func (a *API) uploadPaper(c *gin.Context) {
	fh, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, 400, 40001, "请选择要导入的 PDF 文献文件")
		return
	}
	if fh.Size > 32*1024*1024 {
		response.Fail(c, 400, 40001, "单个 PDF 文件不能超过 32MB")
		return
	}
	src, err := fh.Open()
	if err != nil {
		response.Fail(c, 400, 40001, "读取上传 PDF 失败")
		return
	}
	defer src.Close()

	rawBytes, err := io.ReadAll(io.LimitReader(src, 32*1024*1024+1))
	if err != nil {
		response.Fail(c, 400, 40001, "读取上传 PDF 内容失败")
		return
	}
	if len(rawBytes) > 32*1024*1024 {
		response.Fail(c, 400, 40001, "单个 PDF 文件不能超过 32MB")
		return
	}

	filename := strings.TrimSpace(c.PostForm("filename"))
	if filename == "" {
		filename = fh.Filename
	}
	syncMode := c.Query("sync") == "true" || c.PostForm("sync") == "true"

	out, err := a.paperSvc().Upload(c.Request.Context(), c.Param("id"), c.GetString("trace_id"), service.UploadPaperInput{
		Filename:    filename,
		Title:       c.PostForm("title"),
		Authors:     c.PostForm("authors"),
		Year:        c.PostForm("year"),
		Venue:       c.PostForm("venue"),
		Category:    c.PostForm("category"),
		Focus:       c.PostForm("focus"),
		Limitation:  c.PostForm("limitation"),
		DatasetInfo: c.PostForm("dataset_info"),
		ComputeInfo: c.PostForm("compute_info"),
		RawBytes:    rawBytes,
		Sync:        syncMode,
	})
	if err != nil {
		writeServiceError(c, err)
		return
	}
	if out.Duplicate {
		response.Send(c, 409, 40011, "该文献已在本课题中", gin.H{
			"paper_id":     out.PaperID,
			"parse_status": out.DuplicateStatus,
		})
		return
	}
	response.Send(c, 202, 0, "ok", out)
}

func (a *API) reparsePaper(c *gin.Context) {
	syncMode := c.Query("sync") == "true"
	out, err := a.paperSvc().Reparse(c.Request.Context(), c.Param("id"), c.Param("pid"), c.GetString("trace_id"), syncMode)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) deletePaper(c *gin.Context) {
	if err := a.paperSvc().Delete(c.Request.Context(), c.Param("id"), c.Param("pid"), c.GetString("trace_id")); err != nil {
		writeServiceError(c, err)
		return
	}
	response.Send(c, 202, 0, "ok", gin.H{"status": "deleting"})
}

func (a *API) paperKeypoints(c *gin.Context) {
	out, err := a.paperSvc().Keypoints(c.Request.Context(), c.Param("id"), c.Param("pid"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}
