package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"researchai/internal/model"
	"researchai/internal/pkg/response"
	"researchai/internal/router"
	"researchai/internal/service"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (a *API) recommendationService() service.RecommendationService {
	var ranker service.ReasonRanker
	// Only invoke live LLM to tailor recommendation reasons when running in live mode;
	// Title, SourceVenue, and PubDate are ALWAYS locked to curated fixtures.
	if a.Cfg.Router.Mode == "live" {
		ranker = func(ctx context.Context, projectID, projectSummary string, fixtures []service.RecommendationFixture) map[string]string {
			lines := make([]string, 0, len(fixtures))
			for _, f := range fixtures {
				lines = append(lines, fmt.Sprintf("- key=%s | type=%s | title=%s | venue=%s | date=%s", f.Key, f.RecType, f.Title, f.SourceVenue, f.PubDate))
			}
			prompt := fmt.Sprintf("课题信息：%s\n候选资料（严禁改动标题/出处/日期，仅针对每条 key 写一句不超过 45 字的中文推荐理由，输出 JSON 对象 {\"key\":\"reason\"}）：\n%s", projectSummary, strings.Join(lines, "\n"))
			res := a.engine().DispatchComplete(ctx, router.DispatchRequest{
				ProjectID:    projectID,
				CallID:       model.ID(),
				TraceID:      "rec-rank",
				Scene:        "recommendation",
				Tier:         router.TierLight,
				SystemPrompt: "你是科研推荐助手。只输出 JSON 对象，键为提供的 key，值为简短推荐理由，不得编造论文标题或日期。",
				UserPrompt:   prompt,
			})
			_ = a.DB.Transaction(func(tx *gorm.DB) error {
				return router.PersistAttemptLogs(tx, res.Attempts)
			})
			if res.Err != nil {
				return nil
			}
			var mapped map[string]string
			if json.Unmarshal([]byte(strings.TrimSpace(res.Text)), &mapped) == nil {
				return mapped
			}
			return nil
		}
	}
	return service.RecommendationService{
		DB:          a.DB,
		Schedule:    a.Schedule,
		Papers:      a.Papers,
		FixtureDir:  a.RecFixtureDir,
		RankReasons: ranker,
	}
}

func (a *API) recommendations(c *gin.Context) {
	items, err := a.recommendationService().List(c.Request.Context(), c.Param("id"))
	if err != nil {
		dbError(c)
		return
	}
	response.OK(c, items)
}

func (a *API) adoptRecommendation(c *gin.Context) {
	var body struct {
		Target string `json:"target"`
	}
	// Body is optional; empty target falls back to rec_type default adopt_target.
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&body); err != nil {
			bad(c)
			return
		}
	}
	item, err := a.recommendationService().Adopt(c.Request.Context(), c.Param("id"), c.Param("rid"), body.Target)
	if errors.Is(err, service.ErrNotFound) {
		missing(c)
		return
	}
	if errors.Is(err, service.ErrInvalidInput) {
		bad(c)
		return
	}
	if err != nil {
		dbError(c)
		return
	}
	response.OK(c, item)
}
