package handler

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"researchai/contracts"
	"researchai/internal/config"
	"researchai/internal/middleware"
	"researchai/internal/model"
	"researchai/internal/pkg/ragclient"
	"researchai/internal/pkg/response"
	"researchai/internal/router"
	"researchai/internal/service"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type API struct {
	DB            *gorm.DB
	Cfg           config.Config
	RAG           *ragclient.Client
	Retrieval     service.RetrievalService
	Model         service.ModelRouter
	Cache         *router.ChapterCache
	Evidence      service.EvidenceService
	EvidenceForTx func(tx *gorm.DB) service.EvidenceService
	Notes         service.NoteService
	Schedule      service.ScheduleService
	Papers        service.PaperPlaceholderCreator
	RecFixtureDir string
	RecOnline     service.AcademicFetcher
	RecAdoptGate  *service.AdoptGate
}

func New(db *gorm.DB, c config.Config) *API {
	client := ragclient.New(c.RAG.URL, c.RAG.Token, c.RAG.Timeout)
	api := &API{
		DB:           db,
		Cfg:          c,
		RAG:          client,
		Retrieval:    client,
		Model:        router.Channel{Config: c, HTTP: http.DefaultClient},
		Cache:        router.NewChapterCache(256),
		Evidence:     service.DefaultEvidenceService{DB: db},
		Notes:        service.DefaultNoteService{DB: db},
		Schedule:     service.DefaultScheduleService{DB: db},
		Papers:       service.DefaultPaperPlaceholderCreator{DB: db},
		RecAdoptGate: service.NewAdoptGate(),
	}
	if onlineCfg := service.OnlineAcademicConfigFromEnv(); onlineCfg.Enabled() {
		if c.Router.Mode == "live" {
			onlineCfg.QueryTranslator = api.translateAcademicQuery
		}
		api.RecOnline = service.NewOnlineAcademicFetcher(onlineCfg)
	}
	return api
}

func (a *API) engine() *router.Engine {
	return router.NewEngine(a.Cfg, a.Model, a.Cache)
}

func (a *API) evidenceService() service.EvidenceService {
	if a.Evidence != nil {
		return a.Evidence
	}
	return service.DefaultEvidenceService{DB: a.DB}
}

func (a *API) evidenceServiceForTx(tx *gorm.DB) service.EvidenceService {
	if a.EvidenceForTx != nil {
		return a.EvidenceForTx(tx)
	}
	return service.DefaultEvidenceService{DB: tx}
}

func (a *API) Routes() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery(), middleware.Base(a.Cfg.Origins))
	r.GET("/livez", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })
	r.GET("/readyz", func(c *gin.Context) {
		if !model.Ready(a.DB) {
			c.JSON(503, gin.H{"db": "unavailable"})
			return
		}
		c.JSON(200, gin.H{"db": "ok"})
	})
	r.GET("/health", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		payload := gin.H{"db": "ok", "rag_service": "ok"}
		status := 200
		if !model.Ready(a.DB) {
			payload["db"] = "unavailable"
			status = 503
		}
		if !a.RAG.Healthy(ctx) {
			payload["rag_service"] = "unavailable"
			status = 503
		}
		c.JSON(status, payload)
	})
	methods := map[string]gin.HandlerFunc{
		"POST /auth/login":                            a.login,
		"POST /auth/demo-switch":                      a.demo,
		"GET /me":                                     a.me,
		"GET /projects":                               a.projects,
		"POST /projects":                              a.create,
		"GET /projects/:id/overview":                  a.overview,
		"POST /projects/:id/qa/stream":                a.qa,
		"GET /projects/:id/qa/sessions":               a.sessions,
		"GET /projects/:id/qa/sessions/:sid/messages": a.messages,
		"POST /projects/:id/qa/messages/:mid/convert": a.convertMessage,
		"GET /projects/:id/recommendations":             a.recommendations,
		"POST /projects/:id/recommendations/:rid/adopt": a.adoptRecommendation,
		"DELETE /projects/:id/recommendations/:rid":     a.deleteRecommendation,
		"POST /router/simulate":                       a.simulateRouter,
		"GET /router/metrics":                         a.routerMetrics,
		"GET /projects/:id/papers":                    a.papers,
		"GET /projects/:id/papers/:pid":               a.paper,
		"GET /projects/:id/papers/:pid/pages":         a.pages,
		"GET /projects/:id/papers/:pid/file":          a.original,
	}
	for _, route := range contracts.Routes() {
		f := methods[route.Method+" "+strings.TrimPrefix(route.Path, "/api/v1")]
		if f == nil {
			f = func(c *gin.Context) { response.Fail(c, 501, 50101, "此业务接口将在后续联调阶段实现") }
		}
		r.Handle(route.Method, route.Path, middleware.Authorize(a.DB, a.Cfg.Auth.Secret, route.Access), f)
	}
	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/internal/") || (c.Request.Method != "GET" && c.Request.Method != "HEAD") {
			response.Fail(c, 404, 40401, "找不到资源")
			return
		}
		root, _ := filepath.Abs(a.Cfg.Server.Static)
		rel := strings.TrimLeft(p, "/")
		if strings.Contains(rel, "..") || strings.HasPrefix(rel, ".") {
			c.Status(404)
			return
		}
		path := filepath.Join(root, rel)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			c.File(path)
			return
		}
		if filepath.Ext(rel) != "" {
			c.Status(404)
			return
		}
		c.File(filepath.Join(root, "index.html"))
	})
	return r
}
func bad(c *gin.Context)     { response.Fail(c, 400, 40001, "请求参数无效") }
func dbError(c *gin.Context) { response.Fail(c, 500, 50001, "数据库操作失败") }
func missing(c *gin.Context) { response.Fail(c, 404, 40401, "找不到已授权的资源") }
func rows(q *gorm.DB) ([]map[string]any, error) {
	out := []map[string]any{}
	err := q.Find(&out).Error
	return out, err
}
