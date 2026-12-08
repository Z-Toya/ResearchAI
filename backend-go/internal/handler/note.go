package handler

import (
	"github.com/gin-gonic/gin"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

func respondServiceError(c *gin.Context, err error) {
	if appErr, ok := service.AsAppError(err); ok {
		response.Fail(c, appErr.Status, appErr.Code, appErr.Message)
		return
	}
	dbError(c)
}

func (a *API) listAnnotations(c *gin.Context) {
	items, err := a.Notes.ListAnnotations(c.Request.Context(), c.Param("id"), c.Query("paper_id"))
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, items)
}

func (a *API) createAnnotation(c *gin.Context) {
	var body service.CreateAnnotationInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	item, err := a.Notes.CreateAnnotation(c.Request.Context(), c.Param("id"), body)
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.Send(c, 201, 0, "ok", item)
}

func (a *API) updateAnnotation(c *gin.Context) {
	var body service.UpdateAnnotationInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	item, err := a.Notes.UpdateAnnotation(c.Request.Context(), c.Param("id"), c.Param("aid"), body)
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, item)
}

func (a *API) deleteAnnotation(c *gin.Context) {
	if err := a.Notes.DeleteAnnotation(c.Request.Context(), c.Param("id"), c.Param("aid")); err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, nil)
}

func (a *API) listNotes(c *gin.Context) {
	items, err := a.Notes.ListNotes(c.Request.Context(), c.Param("id"))
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, items)
}

func (a *API) createNote(c *gin.Context) {
	var body service.CreateNoteInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	item, err := a.Notes.CreateNote(c.Request.Context(), c.Param("id"), body)
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.Send(c, 201, 0, "ok", item)
}

func (a *API) getNote(c *gin.Context) {
	item, err := a.Notes.GetNote(c.Request.Context(), c.Param("id"), c.Param("nid"))
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, item)
}

func (a *API) updateNote(c *gin.Context) {
	var body service.UpdateNoteInput
	if err := c.ShouldBindJSON(&body); err != nil {
		bad(c)
		return
	}
	item, err := a.Notes.UpdateNote(c.Request.Context(), c.Param("id"), c.Param("nid"), body)
	if err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, item)
}

func (a *API) deleteNote(c *gin.Context) {
	if err := a.Notes.DeleteNote(c.Request.Context(), c.Param("id"), c.Param("nid")); err != nil {
		respondServiceError(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": true})
}
