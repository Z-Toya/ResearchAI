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
	"time"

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
				lines = append(lines, fmt.Sprintf("- key=%s | type=%s | domain=%s | title=%s | venue=%s | date=%s | summary=%s", f.Key, f.RecType, f.DomainLabel, f.Title, f.SourceVenue, f.PubDate, f.Summary))
			}
			prompt := fmt.Sprintf("课题信息：%s\n候选真实资料（严禁改动标题/出处/日期/链接，仅依据其摘要为每条 key 写一句不超过 60 字的中文摘要总结与推荐理由，输出 JSON 对象 {\"key\":\"reason\"}）：\n%s", projectSummary, strings.Join(lines, "\n"))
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
			cleaned := strings.TrimSpace(res.Text)
			cleaned = strings.TrimPrefix(cleaned, "```json")
			cleaned = strings.TrimPrefix(cleaned, "```")
			cleaned = strings.TrimSuffix(cleaned, "```")
			cleaned = strings.TrimSpace(cleaned)
			if start := strings.Index(cleaned, "{"); start >= 0 {
				if end := strings.LastIndex(cleaned, "}"); end > start {
					cleaned = cleaned[start : end+1]
				}
			}
			var mapped map[string]string
			if json.Unmarshal([]byte(cleaned), &mapped) == nil {
				return mapped
			}
			return nil
		}
	}
	return service.RecommendationService{
		DB:            a.DB,
		Schedule:      a.scheduleSvc(),
		Papers:        a.Papers,
		FixtureDir:    a.RecFixtureDir,
		RankReasons:   ranker,
		OnlineFetcher: a.RecOnline,
		OnlineOnly:    a.Cfg.Profile == "production",
		AdoptGate:     a.RecAdoptGate,
	}
}

func (a *API) translateAcademicQuery(ctx context.Context, profile service.ProjectProfile) []string {
	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	prompt := fmt.Sprintf("将以下中文科研课题浓缩为 3 个最核心的英文学术检索短语，只用逗号分隔输出英文短语，不要解释：\n课题：%s；方向：%s；研究问题：%s；任务与局限：%s",
		profile.Name, profile.Field, profile.ResearchQuestion, strings.Join(profile.ActiveTaskTexts, " | "))
	res := a.engine().DispatchComplete(tctx, router.DispatchRequest{
		ProjectID:    profile.ProjectID,
		CallID:       model.ID(),
		TraceID:      "rec-query",
		Scene:        "recommendation",
		Tier:         router.TierLight,
		SystemPrompt: "You extract concise English academic search phrases for arXiv and Semantic Scholar. Reply with comma-separated English phrases only.",
		UserPrompt:   prompt,
	})
	_ = a.DB.Transaction(func(tx *gorm.DB) error {
		return router.PersistAttemptLogs(tx, res.Attempts)
	})
	if res.Err != nil {
		return nil
	}
	parts := strings.Split(strings.ReplaceAll(res.Text, "\n", ","), ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (a *API) recommendations(c *gin.Context) {
	discover := c.Query("discover") == "1" || strings.EqualFold(c.Query("discover"), "true")
	svc := a.recommendationService()
	if discover && c.Query("refresh_status") == "1" {
		result, err := svc.Refresh(c.Request.Context(), c.Param("id"))
		if err != nil {
			dbError(c)
			return
		}
		response.OK(c, result)
		return
	}
	items, err := svc.ListWithOptions(c.Request.Context(), c.Param("id"), discover)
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
	if errors.Is(err, service.ErrAdoptInProgress) {
		response.Fail(c, 409, 40901, "推荐条目正在采纳处理中，请稍后重试")
		return
	}
	if err != nil {
		dbError(c)
		return
	}
	response.OK(c, item)
}

func (a *API) deleteRecommendation(c *gin.Context) {
	rid := c.Param("rid")
	err := a.recommendationService().Delete(c.Request.Context(), c.Param("id"), rid)
	if errors.Is(err, service.ErrNotFound) {
		missing(c)
		return
	}
	if errors.Is(err, service.ErrAdoptInProgress) {
		response.Fail(c, 409, 40901, "推荐条目正在采纳处理中，请稍后再删除")
		return
	}
	if err != nil {
		dbError(c)
		return
	}
	response.OK(c, gin.H{"id": rid, "deleted": true})
}
