package handler

import (
	"errors"
	"io"

	"github.com/gin-gonic/gin"
	"researchai/internal/middleware"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

func writeServiceError(c *gin.Context, err error) {
	if se, ok := service.AsAppError(err); ok {
		response.Fail(c, se.Status, se.Code, se.Message)
		return
	}
	dbError(c)
}

func (a *API) planningSvc() *service.PlanningManager {
	svc := service.NewPlanningManager(a.DB, a.Cfg, a.Model)
	if a.Planning != nil {
		*svc = *a.Planning
	}
	svc.Model = a.Model
	svc.Retrieval = a.Retrieval
	return svc
}

func (a *API) getPlanningConfig(c *gin.Context) {
	out, err := a.planningSvc().GetConfig(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) updatePlanningConfig(c *gin.Context) {
	var body service.UpdatePlanningConfigInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	out, err := a.planningSvc().UpdateConfig(c.Request.Context(), c.Param("id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) listCandidates(c *gin.Context) {
	mode := c.DefaultQuery("mode", "job")
	list := a.planningSvc().ListCandidates
	if c.Query("pending") == "true" {
		list = a.planningSvc().ListPendingCandidates
	}
	out, err := list(c.Request.Context(), c.Param("id"), mode)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) approveCandidate(c *gin.Context) {
	out, err := a.planningSvc().ApproveCandidate(c.Request.Context(), c.Param("id"), c.Param("cid"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) adjustCandidateScore(c *gin.Context) {
	var body service.ScoreAdjustmentInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	out, err := a.planningSvc().AdjustCandidateScore(c.Request.Context(),
		c.Param("id"), c.Param("cid"), middleware.Identity(c).ID, body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) createCandidate(c *gin.Context) {
	var body service.CreateCandidateInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	out, err := a.planningSvc().CreateCandidate(c.Request.Context(), c.Param("id"), c.GetString("trace_id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Send(c, 201, 0, "ok", out)
}

func (a *API) deleteCandidate(c *gin.Context) {
	if err := a.planningSvc().DeleteCandidate(c.Request.Context(), c.Param("id"), c.Param("cid")); err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": true})
}

func (a *API) generateCandidates(c *gin.Context) {
	var body service.GenerateCandidatesInput
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		bad(c)
		return
	}
	out, err := a.planningSvc().GenerateCandidates(c.Request.Context(), c.Param("id"), c.GetString("trace_id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Send(c, 201, 0, "ok", out)
}

func (a *API) selectCandidate(c *gin.Context) {
	var body service.SelectCandidateInput
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		bad(c)
		return
	}
	out, err := a.planningSvc().SelectCandidate(c.Request.Context(), c.Param("id"), c.Param("cid"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) unselectCandidate(c *gin.Context) {
	out, err := a.planningSvc().UnselectCandidate(c.Request.Context(), c.Param("id"), c.Param("cid"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) analyzeFixedTopic(c *gin.Context) {
	var body service.AnalyzeFixedTopicInput
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		bad(c)
		return
	}
	out, err := a.planningSvc().AnalyzeFixedTopic(c.Request.Context(), c.Param("id"), c.GetString("trace_id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) importQaIdeaToPlanning(c *gin.Context) {
	var body service.QAPlanningIdeaInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	var candSvc service.CandidateService = a.planningSvc()
	out, err := candSvc.ImportIdeaFromQA(c.Request.Context(), c.Param("id"), c.GetString("trace_id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) importPlanningPaper(c *gin.Context) {
	var body service.ImportPlanningPaperInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	out, err := service.ImportPlanningPaper(c.Request.Context(), a.DB, a.Library, c.Param("id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	if out.AlreadyExisted {
		response.OK(c, out)
		return
	}
	response.Send(c, 201, 0, "ok", out)
}

func (a *API) generatePlanningStages(c *gin.Context) {
	var body service.GenerateStagesInput
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		bad(c)
		return
	}
	out, err := a.planningSvc().GenerateStageDrafts(c.Request.Context(), c.Param("id"), c.GetString("trace_id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	if len(out) > 0 {
		if out[0].AISource != "" {
			c.Header("X-AI-Source", out[0].AISource)
		}
		if out[0].AIModel != "" {
			c.Header("X-AI-Model", out[0].AIModel)
		}
	}
	response.OK(c, out)
}

func (a *API) confirmPlanningStages(c *gin.Context) {
	var body service.ConfirmStagesInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	out, err := a.planningSvc().ConfirmStages(c.Request.Context(), c.Param("id"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}
