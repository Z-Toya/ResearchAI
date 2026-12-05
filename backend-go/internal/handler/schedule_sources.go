package handler

import (
	"errors"

	"github.com/gin-gonic/gin"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

type qaConvertBody struct {
	Target string `json:"target"`
	service.QAPlanningIdeaInput
}

func (a *API) convertQaMessage(c *gin.Context) {
	var count int64
	if err := a.DB.Table("qa_messages m").Joins("JOIN qa_sessions s ON s.id=m.session_id AND s.project_id=m.project_id").Where("m.project_id=? AND m.id=? AND s.deleted_at IS NULL", c.Param("id"), c.Param("mid")).Count(&count).Error; err != nil {
		dbError(c)
		return
	}
	if count == 0 {
		missing(c)
		return
	}
	var body qaConvertBody
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	switch body.Target {
	case "task":
		out, err := a.scheduleSvc().ConvertQATask(c.Request.Context(), c.Param("id"), c.Param("mid"))
		if err != nil {
			writeServiceError(c, err)
			return
		}
		response.OK(c, out)
	case "note":
		svc := service.QAConvertService{
			DB:       a.DB,
			Notes:    a.Notes,
			Schedule: a.Schedule,
		}
		res, err := svc.ConvertMessage(c.Request.Context(), c.Param("id"), c.Param("mid"), "note")
		if errors.Is(err, service.ErrNotFound) {
			missing(c)
			return
		}
		if errors.Is(err, service.ErrMessageNotCompleted) {
			response.Fail(c, 400, 40001, "仅已完成的回答可转存")
			return
		}
		if errors.Is(err, service.ErrInvalidInput) {
			bad(c)
			return
		}
		if err != nil {
			respondServiceError(c, err)
			return
		}
		response.OK(c, res)
	case "planning":
		input := body.QAPlanningIdeaInput
		input.MessageID = c.Param("mid")
		var candSvc service.CandidateService = a.planningSvc()
		out, err := candSvc.ImportIdeaFromQA(c.Request.Context(), c.Param("id"), c.GetString("trace_id"), input)
		if err != nil {
			writeServiceError(c, err)
			return
		}
		response.OK(c, out)
	default:
		bad(c)
	}
}
