package middleware

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"log/slog"
	"net/http"
	"regexp"
	"researchai/internal/model"
	auth "researchai/internal/pkg/jwt"
	"researchai/internal/pkg/response"
	"researchai/internal/service"
	"strings"
	"time"
)

var validTrace = regexp.MustCompile("^[a-zA-Z0-9_-]{1,80}$")

func Base(origins string) gin.HandlerFunc {
	allowed := map[string]bool{}
	for _, s := range strings.Split(origins, ",") {
		allowed[strings.TrimSpace(s)] = true
	}
	return func(c *gin.Context) {
		trace := c.GetHeader("X-Trace-ID")
		if !validTrace.MatchString(trace) {
			trace = model.ID()
		}
		c.Set("trace_id", trace)
		c.Header("X-Trace-ID", trace)
		origin := c.GetHeader("Origin")
		if origin != "" && allowed[origin] {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Headers", "Authorization,Content-Type,X-Project-ID,X-Trace-ID")
			c.Header("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
		}
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		bodyLimit := int64(32 << 20)
		if c.Request.Method == http.MethodPost {
			switch c.FullPath() {
			case "/api/v1/projects/:id/papers", "/api/v1/projects/:id/papers/:pid/file":
				// Multipart boundaries and metadata do not count toward the 32 MiB PDF limit.
				bodyLimit = service.MaxPaperRequestBytes
			case "/api/v1/projects/:id/papers/batch":
				// Batch import allows up to 10 PDFs and 100 MiB total payload + multipart overhead.
				bodyLimit = (100 << 20) + (4 << 20)
			case "/api/v1/projects/:id/schedule/stages/:sid/files", "/api/v1/projects/:id/stages/:sid/deliverables":
				// Stage file & deliverable imports allow up to 10 files and 100 MiB total payload + multipart overhead.
				bodyLimit = (100 << 20) + (4 << 20)
			}
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bodyLimit)
		start := time.Now()
		c.Next()
		slog.Info("http", "trace", trace, "route", c.FullPath(), "status", c.Writer.Status(), "ms", time.Since(start).Milliseconds())
	}
}

func Identity(c *gin.Context) service.User { return c.MustGet("user").(service.User) }

// Authorize 只负责三件事：验签、核对课题标识一致性、把判定交给 AccessPolicy。
// 角色与资源的规则全部集中在 service/access.go 的矩阵里，这里不再出现针对具体角色的分支，
// 避免同一条权限规则在多个文件里各写一遍、然后慢慢漂移。
func Authorize(db *gorm.DB, secret, access string) gin.HandlerFunc {
	level := service.AccessLevel(access)
	policy := service.AccessPolicy{DB: db}
	return func(c *gin.Context) {
		if level == service.AccessPublic {
			c.Next()
			return
		}
		raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		uid, err := auth.Verify(raw, secret)
		var u service.User
		if !ok || err != nil || uid == "" || db.Table("users").Where("id = ?", uid).Take(&u).Error != nil {
			response.Fail(c, 401, 40101, "请先登录")
			return
		}
		c.Set("user", u)

		// 路径主标识优先：前端附带的课题头必须与路径一致。
		pid := c.Param("id")
		if pid != "" {
			if header := c.GetHeader("X-Project-ID"); header != "" && header != pid {
				response.Fail(c, 403, 40301, "课题标识不一致")
				return
			}
		}

		action := service.ActionRead
		switch c.Request.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			action = service.ActionWrite
		}
		decision, err := policy.Decide(pid, level, action, u)
		if err != nil {
			response.Fail(c, 500, 50001, "课题查询失败")
			return
		}
		switch decision {
		case service.DenyScope:
			response.Fail(c, 403, 40301, "无权访问此课题")
			return
		case service.DenyPrivate:
			response.Fail(c, 403, 40302, "当前身份无权执行此操作")
			return
		}

		// 聚合接口的 project_id 范围仍需单独校验：矩阵只能判定"能不能用这类接口"，
		// 判定不了"这个 query 参数指向的课题是否在授权范围内"。
		if level == service.AccessAggregate {
			sub := c.Query("project_id")
			if header := c.GetHeader("X-Project-ID"); header != "" {
				if sub != "" && header != sub {
					response.Fail(c, 403, 40301, "课题标识不一致")
					return
				}
				sub = header
			}
			if sub != "" && u.Role != "admin" {
				member, err := policy.Member(sub, u)
				if err != nil || !member {
					response.Fail(c, 403, 40301, "课题不在授权范围")
					return
				}
			}
		}
		c.Next()
	}
}
