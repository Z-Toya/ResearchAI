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
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<20)
		start := time.Now()
		c.Next()
		slog.Info("http", "trace", trace, "route", c.FullPath(), "status", c.Writer.Status(), "ms", time.Since(start).Milliseconds())
	}
}
func Identity(c *gin.Context) service.User { return c.MustGet("user").(service.User) }
func Authorize(db *gorm.DB, secret, access string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if access == "public" {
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
		pid := c.Param("id")
		if pid != "" {
			if h := c.GetHeader("X-Project-ID"); h != "" && h != pid {
				response.Fail(c, 403, 40301, "课题标识不一致")
				return
			}
			member, err := (service.AccessPolicy{DB: db}).Member(pid, u)
			if err != nil {
				response.Fail(c, 500, 50001, "课题查询失败")
				return
			}
			if !member {
				response.Fail(c, 403, 40301, "无权访问此课题")
				return
			}
		}
		if access == "aggregate" {
			sub := c.Query("project_id")
			if hdr := c.GetHeader("X-Project-ID"); hdr != "" {
				if sub != "" && hdr != sub {
					response.Fail(c, 403, 40301, "课题标识不一致")
					return
				}
				sub = hdr
			}
			if sub != "" && u.Role != "admin" {
				ok, err := (service.AccessPolicy{DB: db}).Member(sub, u)
				if err != nil || !ok {
					response.Fail(c, 403, 40301, "课题不在授权范围")
					return
				}
			}
		} else if access != "user" && access != "member" && u.Role != access {
			response.Fail(c, 403, 40302, "当前身份无权执行此操作")
			return
		}
		c.Next()
	}
}
