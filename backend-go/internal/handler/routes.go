package handler

import (
	"context"
	"errors"
	"io"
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
	Library           *service.PaperLibrary
	PlanningMaterials service.PlanningMaterialService
	Search            *service.RetrievalEngine
	DB                *gorm.DB
	Cfg               config.Config
	RAG               *ragclient.Client
	Retrieval         service.RetrievalService
	Model             service.ModelRouter
	Cache             *router.ChapterCache
	Planning          *service.PlanningManager
	Schedule          *service.ScheduleManager
	Mentor            *service.MentorManager
	PaperSvc          *service.PaperManager
	Evidence          service.EvidenceService
	EvidenceForTx     func(tx *gorm.DB) service.EvidenceService
	Notes             *service.NoteSvc
	Reading           *service.ReadingSvc
	Experiments       *service.ExperimentSvc
	Reports           *service.ReportSvc
	RecFixtureDir     string
	RecOnline         service.AcademicFetcher
	RecAdoptGate      *service.AdoptGate
	Papers            service.PaperPlaceholderCreator
}

func New(db *gorm.DB, c config.Config) *API {
	client := ragclient.New(c.RAG.URL, c.RAG.Token, c.RAG.Timeout)
	modelCh := router.Channel{Config: c, HTTP: http.DefaultClient}
	sched := service.NewScheduleManagerWithUpload(db, c.Server.Upload)
	cache := router.NewChapterCache(256)
	isTemp := func(err error) bool { return errors.Is(err, router.ErrTemporary) }
	ev := service.NewEvidenceService(db)
	notes := service.NewNoteService(db, ev)
	exps := service.NewExperimentService(db)
	reading := service.NewReadingService(db, c, modelCh, ev, cache, isTemp)
	reports := service.NewReportService(db, c, modelCh, ev, exps, isTemp)
	api := &API{
		DB:           db,
		Cfg:          c,
		RAG:          client,
		Retrieval:    client,
		Model:        modelCh,
		Cache:        cache,
		Planning:     service.NewPlanningManager(db, c, modelCh),
		Schedule:     sched,
		Mentor:       service.NewMentorManager(db, sched),
		PaperSvc:     service.NewPaperManager(db, c.Server.Upload, client),
		Evidence:     ev,
		Notes:        notes,
		Reading:      reading,
		Experiments:  exps,
		Reports:      reports,
		Papers:       service.DefaultPaperPlaceholderCreator{DB: db},
		RecAdoptGate: service.NewAdoptGate(),
	}
	if onlineCfg := service.OnlineAcademicConfigFromEnvWithLiveDefault(c.Router.Mode == "live"); onlineCfg.Enabled() {
		if c.Router.Mode == "live" {
			onlineCfg.QueryTranslator = api.translateAcademicQuery
		}
		api.RecOnline = service.NewOnlineAcademicFetcher(onlineCfg)
	}
	library := &service.PaperLibrary{DB: db, UploadDir: c.Server.Upload}
	search := &service.RetrievalEngine{Library: library, Backend: client, Notes: service.PrivateNoteSearch{DB: db}}
	api.Library, api.PlanningMaterials, api.Search, api.Retrieval = library, library, search, search
	return api
}

func (a *API) engine() *router.Engine {
	return router.NewEngine(a.Cfg, a.Model, a.Cache)
}

func (a *API) evidenceService() service.EvidenceService {
	if a.Evidence != nil {
		return a.Evidence
	}
	return service.NewEvidenceService(a.DB)
}

func (a *API) evidenceServiceForTx(tx *gorm.DB) service.EvidenceService {
	if a.EvidenceForTx != nil {
		return a.EvidenceForTx(tx)
	}
	return service.NewEvidenceService(tx)
}

func (a *API) Routes() *gin.Engine {
	if a.Library != nil && a.Cfg.Server.Upload != "" {
		a.Library.UploadDir = a.Cfg.Server.Upload
	}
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
		payload := gin.H{
			"db":                "ok",
			"rag_service":       "ok",
			"demo_quick_switch": a.Cfg.Profile == "demo" && a.Cfg.Auth.Quick,
		}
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
		"GET /projects/:id/papers/planning-materials":                   a.planningMaterials,
		"GET /projects/:id/search":                                      a.searchProject,
		"POST /auth/login":                                              a.login,
		"POST /auth/register":                                           a.register,
		"POST /auth/demo-switch":                                        a.demo,
		"GET /me":                                                       a.me,
		"GET /mentors":                                                  a.listMentors,
		"PUT /me/mentor":                                                a.updateMyMentor,
		"POST /me/onboard":                                              a.completeOnboard,
		"GET /ai/models":                                                a.listAIModels,
		"POST /ai/mock-chat/completions":                                a.mockChatCompletions,
		"GET /projects":                                                 a.projects,
		"POST /projects":                                                a.create,
		"POST /projects/ideate":                                         a.ideateProjects,
		"PATCH /projects/:id":                                           a.updateProject,
		"DELETE /projects/:id":                                          a.deleteProject,
		"GET /projects/:id/overview":                                    a.overview,
		"GET /projects/:id/planning/config":                             a.getPlanningConfig,
		"PUT /projects/:id/planning/config":                             a.updatePlanningConfig,
		"GET /projects/:id/planning/candidates":                         a.listCandidates,
		"POST /projects/:id/planning/candidates":                        a.createCandidate,
		"POST /projects/:id/planning/candidates/generate":               a.generateCandidates,
		"POST /projects/:id/planning/candidates/:cid/select":            a.selectCandidate,
		"POST /projects/:id/planning/candidates/:cid/unselect":          a.unselectCandidate,
		"POST /projects/:id/planning/candidates/:cid/approve":           a.approveCandidate,
		"POST /projects/:id/planning/candidates/:cid/score-adjustments": a.adjustCandidateScore,
		"DELETE /projects/:id/planning/candidates/:cid":                 a.deleteCandidate,
		"POST /projects/:id/planning/fixed-analysis":                    a.analyzeFixedTopic,
		"POST /projects/:id/planning/qa-ideas":                          a.importQaIdeaToPlanning,
		"POST /projects/:id/planning/papers":                            a.importPlanningPaper,
		"POST /projects/:id/planning/stages/generate":                   a.generatePlanningStages,
		"POST /projects/:id/planning/stages/confirm":                    a.confirmPlanningStages,
		"GET /projects/:id/schedule":                                    a.getSchedule,
		"PUT /projects/:id/schedule":                                    a.updateSchedule,
		"GET /projects/:id/schedule/versions":                           a.listScheduleVersions,
		"GET /projects/:id/mentor-sync":                                 a.getMentorSyncStatus,
		"POST /projects/:id/mentor-sync":                                a.syncProgressToMentor,
		"GET /projects/:id/schedule/archive-materials":                  a.inspectArchiveMaterials,
		"POST /projects/:id/schedule/sync-archives":                     a.syncScheduleFromArchives,
		"POST /projects/:id/stages/:sid/deliverables":                   a.uploadStageDeliverable,
		"PUT /projects/:id/stages/:sid/deliverables/:did":               a.updateStageDeliverable,
		"DELETE /projects/:id/stages/:sid/deliverables/:did":            a.deleteStageDeliverable,
		"GET /projects/:id/stages/:sid/deliverables/:did/file":          a.downloadStageDeliverable,
		"GET /mentor/overview":                                          a.mentorOverview,
		"POST /mentor/students":                                         a.addMentorStudent,
		"DELETE /mentor/students/:sid":                                  a.removeMentorStudent,
		"GET /projects/:id/mentor/experiments":                          a.mentorExperiments,
		"GET /projects/:id/mentor/reports":                              a.mentorReports,
		"GET /projects/:id/feedbacks":                                   a.listFeedbacks,
		"POST /projects/:id/feedbacks":                                  a.createFeedback,
		"POST /projects/:id/feedbacks/:fid/confirm":                     a.confirmFeedback,
		"POST /projects/:id/qa/stream":                                  a.qa,
		"GET /projects/:id/qa/sessions":                                 a.sessions,
		"GET /projects/:id/qa/sessions/:sid/messages":                   a.messages,
		"POST /projects/:id/qa/messages/:mid/convert":                   a.convertQaMessage,
		"GET /projects/:id/recommendations":                             a.recommendations,
		"POST /projects/:id/recommendations/:rid/adopt":                 a.adoptRecommendation,
		"GET /projects/:id/papers":                                      a.papers,
		"POST /projects/:id/papers":                                     a.uploadPaper,
		"POST /projects/:id/papers/batch":                               a.uploadPapersBatch,
		"GET /projects/:id/papers/:pid":                                 a.paper,
		"GET /projects/:id/papers/:pid/pages":                           a.pages,
		"GET /projects/:id/papers/:pid/file":                            a.original,
		"POST /projects/:id/papers/:pid/file":                           a.attachPaperFile,
		"POST /projects/:id/papers/:pid/reparse":                        a.reparsePaper,
		"DELETE /projects/:id/papers/:pid":                              a.deletePaper,
		"DELETE /projects/:id/recommendations/:rid":                     a.deleteRecommendation,
		"POST /router/simulate":                                         a.simulateRouter,
		"GET /router/metrics":                                           a.routerMetrics,
		"GET /projects/:id/papers/:pid/keypoints":                       a.paperKeypoints,
		"POST /projects/:id/papers/compare":                             a.comparePapers,
		"GET /projects/:id/annotations":                                 a.listAnnotations,
		"POST /projects/:id/annotations":                                a.createAnnotation,
		"PATCH /projects/:id/annotations/:aid":                          a.updateAnnotation,
		"DELETE /projects/:id/annotations/:aid":                         a.deleteAnnotation,
		"GET /projects/:id/notes":                                       a.listNotes,
		"POST /projects/:id/notes":                                      a.createNote,
		"GET /projects/:id/notes/:nid":                                  a.getNote,
		"PUT /projects/:id/notes/:nid":                                  a.updateNote,
		"DELETE /projects/:id/notes/:nid":                               a.deleteNote,
		"GET /projects/:id/schedule/stages/:sid/files":                  a.listStageFiles,
		"POST /projects/:id/schedule/stages/:sid/files":                 a.uploadStageFile,
		"GET /projects/:id/schedule/stages/:sid/files/:fid":             a.downloadStageFile,
		"DELETE /projects/:id/schedule/stages/:sid/files/:fid":          a.deleteStageFile,
		"GET /projects/:id/experiments":                                 a.listExperiments,
		"POST /projects/:id/experiments":                                a.createExperiment,
		"GET /projects/:id/experiments/:eid":                            a.getExperiment,
		"POST /projects/:id/experiments/:eid/sync":                      a.syncExperiment,
		"GET /projects/:id/reports":                                     a.listReports,
		"POST /projects/:id/reports":                                    a.createReport,
		"PUT /projects/:id/reports/:rid":                                a.updateReport,
		"POST /projects/:id/reports/generate":                           a.generateReport,
		"POST /projects/:id/reports/:rid/submit":                        a.submitReport,
		"POST /projects/:id/reports/:rid/freeze":                        a.freezeReport,
		"POST /projects/:id/reports/:rid/unfreeze":                      a.unfreezeReport,
		"POST /projects/:id/reports/:rid/sync":                          a.syncReport,
		"PATCH /projects/:id/qa/sessions/:sid":                          a.updateSession,
		"DELETE /projects/:id/qa/sessions/:sid":                         a.deleteSession,
		"GET /projects/:id/favorites":                                   a.favorites,
		"POST /projects/:id/recommendations/:rid/favorite":              a.favoriteRecommendation,
		"DELETE /projects/:id/favorites/:fid":                           a.removeFavorite,
	}
	for _, route := range contracts.Routes() {
		f := methods[route.Method+" "+strings.TrimPrefix(route.Path, "/api/v1")]
		if f == nil {
			f = func(c *gin.Context) {
				if c.Request.Body != nil {
					_, _ = io.Copy(io.Discard, c.Request.Body)
				}
				response.Fail(c, 501, 50101, "此业务接口将在后续联调阶段实现")
			}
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
			// c.File relies on mime.TypeByExtension; on Windows ".mjs" is absent from the
			// built-in table and browsers refuse module scripts served as text/plain.
			switch filepath.Ext(path) {
			case ".mjs", ".js":
				c.Header("Content-Type", "text/javascript; charset=utf-8")
			}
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
