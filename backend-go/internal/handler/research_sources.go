package handler

import (
	"github.com/gin-gonic/gin"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

func (a *API) listNotes(c *gin.Context) {
	svc := &service.NoteManager{DB: a.DB}
	notes, err := svc.List(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, notes)
}

func (a *API) getNote(c *gin.Context) {
	svc := &service.NoteManager{DB: a.DB}
	note, err := svc.Get(c.Request.Context(), c.Param("id"), c.Param("nid"))
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, note)
}

func (a *API) updateNote(c *gin.Context) {
	var body service.NoteUpdateInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	svc := &service.NoteManager{DB: a.DB}
	note, err := svc.Update(c.Request.Context(), c.Param("id"), c.Param("nid"), body)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, note)
}

func (a *API) comparePapers(c *gin.Context) {
	var body struct {
		PaperIDs []string `json:"paper_ids"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	comparison, err := service.CompareProjectPapers(c.Request.Context(), a.DB, c.Param("id"), body.PaperIDs)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	response.OK(c, comparison)
}
