package handler

import (
	"io"

	"github.com/gin-gonic/gin"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

func (a *API) listReports(c *gin.Context) {
	items, err := a.Reports.ListReports(c.Request.Context(), c.Param("id"))
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, items)
}

func (a *API) createReport(c *gin.Context) {
	var body service.CreateReportInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	item, err := a.Reports.CreateReport(c.Request.Context(), c.Param("id"), body)
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.Send(c, 201, 0, "ok", item)
}

func (a *API) updateReport(c *gin.Context) {
	var body service.UpdateReportInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	item, err := a.Reports.UpdateReport(c.Request.Context(), c.Param("id"), c.Param("rid"), body)
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, item)
}

func (a *API) generateReport(c *gin.Context) {
	var body service.GenerateReportInput
	if err := c.ShouldBindJSON(&body); err != nil && err != io.EOF {
		bad(c)
		return
	}
	item, err := a.Reports.GenerateReport(c.Request.Context(), c.Param("id"), body, c.GetString("trace_id"))
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.Send(c, 201, 0, "ok", item)
}

func (a *API) submitReport(c *gin.Context) {
	var body service.SubmitReportInput
	if err := c.ShouldBindJSON(&body); err != nil && err != io.EOF {
		bad(c)
		return
	}
	item, err := a.Reports.SubmitReport(c.Request.Context(), c.Param("id"), c.Param("rid"), body)
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, item)
}

func (a *API) freezeReport(c *gin.Context) {
	var body service.SubmitReportInput
	if err := c.ShouldBindJSON(&body); err != nil && err != io.EOF {
		bad(c)
		return
	}
	item, err := a.Reports.FreezeReport(c.Request.Context(), c.Param("id"), c.Param("rid"), body)
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, item)
}

func (a *API) unfreezeReport(c *gin.Context) {
	item, err := a.Reports.UnfreezeReport(c.Request.Context(), c.Param("id"), c.Param("rid"))
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, item)
}

func (a *API) syncReport(c *gin.Context) {
	item, err := a.Reports.SyncReportToMentor(c.Request.Context(), c.Param("id"), c.Param("rid"))
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, item)
}
