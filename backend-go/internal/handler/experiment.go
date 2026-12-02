package handler

import (
	"github.com/gin-gonic/gin"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

func (a *API) listExperiments(c *gin.Context) {
	items, err := a.Experiments.ListExperiments(c.Request.Context(), c.Param("id"))
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, items)
}

func (a *API) createExperiment(c *gin.Context) {
	var body service.CreateExperimentInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	item, err := a.Experiments.CreateExperiment(c.Request.Context(), c.Param("id"), body)
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.Send(c, 201, 0, "ok", item)
}

func (a *API) getExperiment(c *gin.Context) {
	item, err := a.Experiments.GetExperiment(c.Request.Context(), c.Param("id"), c.Param("eid"))
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, item)
}

func (a *API) syncExperiment(c *gin.Context) {
	item, err := a.Experiments.SyncToMentor(c.Request.Context(), c.Param("id"), c.Param("eid"))
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, item)
}
