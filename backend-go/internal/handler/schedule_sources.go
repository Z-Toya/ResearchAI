package handler

import (
	"github.com/gin-gonic/gin"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

type scheduleSourceTarget struct {
	Target string `json:"target"`
}

type qaConvertBody struct {
	Target string `json:"target"`
	service.QAPlanningIdeaInput
}

func (a *API) convertQaMessage(c *gin.Context) {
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
		svc := &service.NoteManager{DB: a.DB}
		ctx, project := c.Request.Context(), c.Param("id")
		id, err := svc.CreateFromQA(ctx, project, c.Param("mid"))
		if err != nil {
			writeServiceError(c, err)
			return
		}
		note, err := svc.Get(ctx, project, id)
		if err != nil {
			writeServiceError(c, err)
			return
		}
		response.OK(c, gin.H{"target": "note", "created_id": id, "title": note.Title})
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

func (a *API) listRecommendations(c *gin.Context) {
	out, err := a.scheduleSvc().ListRecommendations(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) adoptRecommendation(c *gin.Context) {
	var body scheduleSourceTarget
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	switch body.Target {
	case "schedule":
		out, err := a.scheduleSvc().AdoptRecommendationToSchedule(c.Request.Context(), c.Param("id"), c.Param("rid"))
		if err != nil {
			writeServiceError(c, err)
			return
		}
		response.OK(c, out)
	case "literature", "compare":
		out, err := a.scheduleSvc().AdoptRecommendationToPapers(c.Request.Context(), c.Param("id"), c.Param("rid"))
		if err != nil {
			writeServiceError(c, err)
			return
		}
		response.OK(c, out)
	default:
		bad(c)
	}
}
