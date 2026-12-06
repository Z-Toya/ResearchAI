package handler

import (
	"errors"
	"github.com/gin-gonic/gin"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
)

func (a *API) favorites(c *gin.Context) {
	v, err := a.recommendationService().Favorites(c.Request.Context(), c.Param("id"))
	if err != nil {
		dbError(c)
		return
	}
	response.OK(c, v)
}

func (a *API) favoriteRecommendation(c *gin.Context) {
	v, err := a.recommendationService().Favorite(c.Request.Context(), c.Param("id"), c.Param("rid"))
	if errors.Is(err, service.ErrNotFound) {
		missing(c)
		return
	}
	if err != nil {
		dbError(c)
		return
	}
	response.OK(c, v)
}

func (a *API) removeFavorite(c *gin.Context) {
	if err := a.recommendationService().RemoveFavorite(c.Request.Context(), c.Param("id"), c.Param("fid")); err != nil {
		dbError(c)
		return
	}
	response.OK(c, gin.H{"id": c.Param("fid"), "removed": true})
}
