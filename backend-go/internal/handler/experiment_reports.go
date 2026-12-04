package handler

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

func (a *API) records() service.ResearchRecords {
	return service.ResearchRecords{DB: a.DB}
}

func (a *API) listExperiments(c *gin.Context) {
	out, err := a.records().ListExperiments(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) createExperiment(c *gin.Context) {
	var body service.ExternalArchiveMaterial
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	out, err := a.records().CreateExperiment(c.Request.Context(), c.Param("id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Send(c, http.StatusCreated, 0, "ok", out)
}

func (a *API) getExperiment(c *gin.Context) {
	out, err := a.records().GetExperiment(c.Request.Context(), c.Param("id"), c.Param("eid"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) syncExperiment(c *gin.Context) {
	out, err := a.records().SyncExperiment(c.Request.Context(), c.Param("id"), c.Param("eid"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) listReports(c *gin.Context) {
	out, err := a.records().ListReports(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) createReport(c *gin.Context) {
	var body service.ReportFields
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	out, err := a.records().CreateReport(c.Request.Context(), c.Param("id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Send(c, http.StatusCreated, 0, "ok", out)
}

func (a *API) generateReport(c *gin.Context) {
	var body service.GenerateReportInput
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		bad(c)
		return
	}
	out, err := a.records().GenerateReport(c.Request.Context(), c.Param("id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Send(c, http.StatusCreated, 0, "ok", out)
}

func (a *API) updateReport(c *gin.Context) {
	var body service.ReportFields
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	out, err := a.records().UpdateReport(c.Request.Context(), c.Param("id"), c.Param("rid"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) submitReport(c *gin.Context) {
	out, err := a.records().SubmitReport(c.Request.Context(), c.Param("id"), c.Param("rid"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}
