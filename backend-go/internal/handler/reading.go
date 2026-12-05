package handler

import (
	"io"

	"github.com/gin-gonic/gin"
	"researchai/internal/pkg/response"
)

func (a *API) paperKeypoints(c *gin.Context) {
	res, err := a.Reading.GetPaperKeypoints(c.Request.Context(), c.Param("id"), c.Param("pid"), c.GetString("trace_id"))
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, res)
}

func (a *API) comparePapers(c *gin.Context) {
	var body struct {
		PaperIDs []string `json:"paper_ids"`
	}
	if err := c.ShouldBindJSON(&body); err != nil && err != io.EOF {
		bad(c)
		return
	}
	res, err := a.Reading.ComparePapers(c.Request.Context(), c.Param("id"), body.PaperIDs, c.GetString("trace_id"))
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, res)
}
