package handler

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

func paperError(c *gin.Context, err error) {
	var duplicate *service.DuplicatePaperError
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &duplicate):
		response.Send(c, 409, 40011, duplicate.Error(), duplicate)
	case errors.Is(err, service.ErrPaperTooLarge), errors.As(err, &tooLarge):
		response.Fail(c, 413, 40001, service.ErrPaperTooLarge.Error())
	case errors.Is(err, service.ErrInvalidPDF), errors.Is(err, service.ErrPaperPageRange), errors.Is(err, service.ErrPaperNoFile), errors.Is(err, service.ErrInvalidSearch), errors.Is(err, service.ErrInvalidMaterialOptions):
		response.Fail(c, 400, 40001, err.Error())
	case errors.Is(err, gorm.ErrRecordNotFound):
		missing(c)
	case errors.Is(err, service.ErrPlanningMaterialScope):
		response.Fail(c, 403, 40301, err.Error())
	case errors.Is(err, service.ErrPaperBusy):
		response.Fail(c, 409, 40901, err.Error())
	case errors.Is(err, service.ErrRAGUnavailable):
		response.Fail(c, 502, 50201, service.ErrRAGUnavailable.Error())
	default:
		slog.ErrorContext(c.Request.Context(), "paper operation failed", "trace", c.GetString("trace_id"),
			"project", c.Param("id"), "paper", c.Param("pid"), "error", err)
		response.Fail(c, 500, 50001, "文献操作失败，请稍后重试")
	}
}

func (a *API) planningMaterials(c *gin.Context) {
	options := service.PlanningMaterialOptions{Limit: service.DefaultMaterialLimit, PagesPerPaper: service.DefaultMaterialPages}
	for _, option := range []struct {
		name             string
		target           *int
		minimum, maximum int
	}{
		{"offset", &options.Offset, 0, int(^uint(0) >> 1)},
		{"limit", &options.Limit, 1, service.MaxMaterialLimit},
		{"pages_per_paper", &options.PagesPerPaper, 1, service.MaxMaterialPages},
	} {
		if values, present := c.Request.URL.Query()[option.name]; present {
			if len(values) != 1 {
				paperError(c, service.ErrInvalidMaterialOptions)
				return
			}
			value, err := strconv.Atoi(values[0])
			if err != nil || value < option.minimum || value > option.maximum {
				paperError(c, service.ErrInvalidMaterialOptions)
				return
			}
			*option.target = value
		}
	}
	if values, present := c.Request.URL.Query()["paper_ids"]; present {
		if len(values) != 1 {
			paperError(c, service.ErrInvalidMaterialOptions)
			return
		}
		options.PaperIDs = []string{}
		if values[0] != "" {
			for _, id := range strings.Split(values[0], ",") {
				options.PaperIDs = append(options.PaperIDs, strings.TrimSpace(id))
			}
		}
	}
	result, err := a.PlanningMaterials.GetPlanningMaterials(c.Request.Context(), c.Param("id"), options)
	if err != nil {
		paperError(c, err)
		return
	}
	response.OK(c, result)
}

func (a *API) reparsePaper(c *gin.Context) {
	if c.Query("sync") == "true" {
		a.reparsePaperSync(c)
		return
	}
	item, err := a.Library.Reparse(c.Request.Context(), c.Param("id"), c.Param("pid"))
	if err != nil {
		paperError(c, err)
		return
	}
	response.Send(c, 202, 0, "ok", item)
}

func (a *API) deletePaper(c *gin.Context) {
	status, err := a.Library.MarkDeleting(c.Request.Context(), c.Param("id"), c.Param("pid"))
	if err != nil {
		paperError(c, err)
		return
	}
	response.Send(c, 202, 0, "ok", gin.H{"status": status})
}

func (a *API) searchProject(c *gin.Context) {
	layers := []string{"paper", "annotation", "note"}
	if values, present := c.Request.URL.Query()["layers"]; present {
		raw := ""
		if len(values) > 0 {
			raw = values[0]
		}
		layers = []string{}
		if raw != "" {
			layers = strings.Split(raw, ",")
		}
	}
	result, err := a.Search.SearchProject(c.Request.Context(), c.GetString("trace_id"), c.Param("id"), c.Query("q"), layers)
	if err != nil {
		paperError(c, err)
		return
	}
	response.OK(c, result)
}

func closePaperResource(c *gin.Context, resource io.Closer) {
	if err := resource.Close(); err != nil {
		slog.WarnContext(c.Request.Context(), "unable to close paper resource", "trace", c.GetString("trace_id"), "error", err)
	}
}

func (a *API) uploadPaper(c *gin.Context) {
	if c.Query("sync") == "true" {
		a.uploadPaperSync(c)
		return
	}
	// Bound the entire multipart body, while allowing overhead above the PDF's own limit.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.MaxPaperRequestBytes)
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		var storageError *os.PathError
		if errors.As(err, &tooLarge) {
			paperError(c, err)
		} else if errors.As(err, &storageError) {
			slog.ErrorContext(c.Request.Context(), "multipart temporary storage failed",
				"trace", c.GetString("trace_id"), "error", err)
			response.Fail(c, 500, 50001, "服务器上传临时存储不可用，请联系管理员检查临时目录和磁盘空间")
		} else {
			response.Fail(c, 400, 40001, "请使用 multipart/form-data 上传 PDF 文件")
		}
		return
	}
	form := c.Request.MultipartForm
	defer func() {
		if err := form.RemoveAll(); err != nil {
			slog.WarnContext(c.Request.Context(), "unable to clean up multipart upload", "trace", c.GetString("trace_id"), "error", err)
		}
	}()
	if len(form.File) != 1 || len(form.File["file"]) != 1 {
		response.Fail(c, 400, 40001, "每次请在 file 字段上传一个 PDF 文件")
		return
	}
	header := form.File["file"][0]
	if header.Size > service.MaxPaperUploadBytes {
		paperError(c, service.ErrPaperTooLarge)
		return
	}
	file, err := header.Open()
	if err != nil {
		paperError(c, err)
		return
	}
	defer closePaperResource(c, file)
	item, err := a.Library.Upload(c.Request.Context(), c.Param("id"), service.PaperUpload{
		Filename: header.Filename, ContentType: header.Header.Get("Content-Type"), Body: file,
		Title: c.PostForm("title"), Authors: c.PostForm("authors"), Year: c.PostForm("year"),
		Venue: c.PostForm("venue"), Category: c.PostForm("category"),
	})
	if err != nil {
		paperError(c, err)
		return
	}
	response.Send(c, 202, 0, "ok", gin.H{"paper_id": item.ID, "parse_status": item.ParseStatus, "paper": item})
}

const (
	maxBatchPaperFiles      = 10
	maxBatchPaperTotalBytes = 100 << 20
)

func (a *API) uploadPapersBatch(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBatchPaperTotalBytes+(4<<20))
	if err := c.Request.ParseMultipartForm(8 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		var storageError *os.PathError
		if errors.As(err, &tooLarge) {
			response.Fail(c, 413, 40001, "单次批量导入总大小不能超过 100MB，不支持超大文件上传")
		} else if errors.As(err, &storageError) {
			slog.ErrorContext(c.Request.Context(), "batch multipart temporary storage failed",
				"trace", c.GetString("trace_id"), "error", err)
			response.Fail(c, 500, 50001, "服务器上传临时存储不可用，请联系管理员检查临时目录和磁盘空间")
		} else {
			response.Fail(c, 400, 40001, "请使用 multipart/form-data 选择要批量导入的 PDF 文献")
		}
		return
	}
	form := c.Request.MultipartForm
	defer func() {
		if err := form.RemoveAll(); err != nil {
			slog.WarnContext(c.Request.Context(), "unable to clean up batch multipart upload", "trace", c.GetString("trace_id"), "error", err)
		}
	}()
	headers := form.File["files"]
	if len(headers) == 0 {
		headers = form.File["file"]
	}
	if len(headers) == 0 {
		response.Fail(c, 400, 40001, "请至少选择 1 个 PDF 文献文件")
		return
	}
	if len(headers) > maxBatchPaperFiles {
		response.Fail(c, 400, 40001, "单次最多批量导入 10 篇文献")
		return
	}
	var totalBytes int64
	for _, h := range headers {
		if h.Size <= 0 {
			response.Fail(c, 400, 40001, fmt.Sprintf("文件《%s》为空，无法导入", h.Filename))
			return
		}
		if h.Size > service.MaxPaperUploadBytes {
			response.Fail(c, 413, 40001, fmt.Sprintf("文件《%s》超过单文件 32MB 上限，不支持超大文件上传", h.Filename))
			return
		}
		totalBytes += h.Size
		if totalBytes > maxBatchPaperTotalBytes {
			response.Fail(c, 413, 40001, "单次批量导入总大小不能超过 100MB")
			return
		}
	}

	category := c.PostForm("category")
	uploaded := make([]service.PaperItem, 0, len(headers))
	skippedDuplicates := make([]string, 0)
	failedItems := make([]string, 0)

	for _, h := range headers {
		f, err := h.Open()
		if err != nil {
			failedItems = append(failedItems, fmt.Sprintf("%s：无法读取文件", h.Filename))
			continue
		}
		item, upErr := a.Library.Upload(c.Request.Context(), c.Param("id"), service.PaperUpload{
			Filename:    h.Filename,
			ContentType: h.Header.Get("Content-Type"),
			Body:        f,
			Category:    category,
		})
		closePaperResource(c, f)
		if upErr != nil {
			var dupErr *service.DuplicatePaperError
			if errors.As(upErr, &dupErr) {
				skippedDuplicates = append(skippedDuplicates, h.Filename)
				continue
			}
			failedItems = append(failedItems, fmt.Sprintf("%s：%s", h.Filename, upErr.Error()))
			continue
		}
		uploaded = append(uploaded, item)
	}
	if len(uploaded) == 0 && len(skippedDuplicates) > 0 && len(failedItems) == 0 {
		response.Fail(c, 409, 40011, "所选 PDF 文献均已存在于当前课题文献库中")
		return
	}
	if len(uploaded) == 0 && len(failedItems) > 0 {
		response.Fail(c, 400, 40001, strings.Join(failedItems, "；"))
		return
	}
	response.Send(c, 202, 0, "ok", gin.H{
		"uploaded_count":     len(uploaded),
		"papers":             uploaded,
		"skipped_duplicates": skippedDuplicates,
		"errors":             failedItems,
	})
}

func (a *API) papers(c *gin.Context) {
	items, err := a.Library.List(c.Request.Context(), c.Param("id"))
	if err != nil {
		paperError(c, err)
		return
	}
	response.OK(c, items)
}

func (a *API) paper(c *gin.Context) {
	item, err := a.Library.Get(c.Request.Context(), c.Param("id"), c.Param("pid"))
	if err != nil {
		paperError(c, err)
		return
	}
	response.OK(c, item)
}

func (a *API) pages(c *gin.Context) {
	from, e1 := strconv.Atoi(c.DefaultQuery("from", "1"))
	to, e2 := strconv.Atoi(c.DefaultQuery("to", strconv.Itoa(service.MaxPaperPageRange)))
	if e1 != nil || e2 != nil {
		bad(c)
		return
	}
	pages, err := a.Library.Pages(c.Request.Context(), c.Param("id"), c.Param("pid"), from, to)
	if err != nil {
		paperError(c, err)
		return
	}
	response.OK(c, pages)
}

func (a *API) original(c *gin.Context) {
	file, err := a.Library.OpenOriginal(c.Request.Context(), c.Param("id"), c.Param("pid"))
	if err != nil {
		paperError(c, err)
		return
	}
	defer closePaperResource(c, file)
	info, err := file.Stat()
	if err != nil {
		paperError(c, err)
		return
	}
	c.Header("Content-Type", "application/pdf")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, c.Param("pid")+".pdf", info.ModTime(), file)
}

func (a *API) attachPaperFile(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.MaxPaperRequestBytes)
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		var storageError *os.PathError
		if errors.As(err, &tooLarge) {
			paperError(c, err)
		} else if errors.As(err, &storageError) {
			slog.ErrorContext(c.Request.Context(), "attach multipart temporary storage failed",
				"trace", c.GetString("trace_id"), "error", err)
			response.Fail(c, 500, 50001, "服务器上传临时存储不可用，请联系管理员检查临时目录和磁盘空间")
		} else {
			response.Fail(c, 400, 40001, "请使用 multipart/form-data 上传该文献的 PDF 原件")
		}
		return
	}
	form := c.Request.MultipartForm
	defer func() {
		_ = form.RemoveAll()
	}()
	headers := form.File["file"]
	if len(headers) != 1 {
		response.Fail(c, 400, 40001, "请选择 1 个对应的 PDF 文件进行上传")
		return
	}
	header := headers[0]
	if header.Size <= 0 {
		response.Fail(c, 400, 40001, "上传的 PDF 文件不能为空")
		return
	}
	if header.Size > service.MaxPaperUploadBytes {
		paperError(c, service.ErrPaperTooLarge)
		return
	}
	file, err := header.Open()
	if err != nil {
		paperError(c, err)
		return
	}
	defer closePaperResource(c, file)
	item, err := a.Library.AttachPDF(c.Request.Context(), c.Param("id"), c.Param("pid"), service.PaperUpload{
		Filename:    header.Filename,
		ContentType: header.Header.Get("Content-Type"),
		Body:        file,
	})
	if err != nil {
		paperError(c, err)
		return
	}
	response.Send(c, 202, 0, "ok", item)
}
