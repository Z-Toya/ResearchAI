package handler

import (
	"errors"
	"io"

	"github.com/gin-gonic/gin"
	"researchai/internal/middleware"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

func (a *API) mentorSvc() *service.MentorManager {
	if a.Mentor != nil {
		return a.Mentor
	}
	return service.NewMentorManager(a.DB, a.scheduleSvc())
}

func (a *API) mentorOverview(c *gin.Context) {
	u := middleware.Identity(c)
	out, err := a.mentorSvc().GetOverview(c.Request.Context(), u.ID)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) mentorExperiments(c *gin.Context) {
	if c.Query("raw") == "1" {
		out, err := a.mentorSvc().GetSyncedExperiments(c.Request.Context(), c.Param("id"))
		if err != nil {
			writeServiceError(c, err)
			return
		}
		response.OK(c, out)
		return
	}
	out, err := a.mentorSvc().GetProjectInspect(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) mentorReports(c *gin.Context) {
	out, err := a.mentorSvc().GetSubmittedReports(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) listFeedbacks(c *gin.Context) {
	out, err := a.mentorSvc().ListFeedbacks(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) createFeedback(c *gin.Context) {
	var body service.CreateFeedbackInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	u := middleware.Identity(c)
	out, err := a.mentorSvc().CreateFeedback(c.Request.Context(), c.Param("id"), u.ID, body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Send(c, 201, 0, "ok", out)
}

func (a *API) confirmFeedback(c *gin.Context) {
	var body service.ConfirmFeedbackInput
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		bad(c)
		return
	}
	out, err := a.mentorSvc().ConfirmFeedback(c.Request.Context(), c.Param("id"), c.Param("fid"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, out)
}

func (a *API) addMentorStudent(c *gin.Context) {
	var body service.AddMentorStudentInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	u := middleware.Identity(c)
	out, err := a.mentorSvc().AddMentorStudent(c.Request.Context(), u.ID, body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.Send(c, 201, 0, "ok", out)
}

func (a *API) removeMentorStudent(c *gin.Context) {
	u := middleware.Identity(c)
	if err := a.mentorSvc().RemoveMentorStudent(c.Request.Context(), u.ID, c.Param("sid")); err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, gin.H{"removed": true})
}
