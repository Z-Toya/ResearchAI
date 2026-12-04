package handler

import (
	"slices"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"researchai/internal/middleware"
	auth "researchai/internal/pkg/jwt"
	"researchai/internal/pkg/response"
	"researchai/internal/router"
	"researchai/internal/service"
)

func (a *API) issue(c *gin.Context, u service.User) {
	token, err := auth.Issue(u.ID, a.Cfg.Auth.Secret)
	if err != nil {
		dbError(c)
		return
	}
	response.OK(c, gin.H{"token": token, "user": u, "demo_quick_switch": a.Cfg.Auth.Quick})
}
func (a *API) login(c *gin.Context) {
	var b struct {
		LoginName string `json:"login_name"`
		Password  string `json:"password"`
	}
	if c.ShouldBindJSON(&b) != nil || b.LoginName == "" || b.Password == "" {
		bad(c)
		return
	}
	var u service.User
	if a.DB.Table("users").Where("login_name = ?", b.LoginName).Take(&u).Error != nil || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(b.Password)) != nil {
		response.Fail(c, 401, 40101, "账号或密码错误")
		return
	}
	a.issue(c, u)
}
func (a *API) demo(c *gin.Context) {
	if a.Cfg.Profile != "demo" || !a.Cfg.Auth.Quick {
		missing(c)
		return
	}
	var b struct{ Preset string }
	if c.ShouldBindJSON(&b) != nil {
		bad(c)
		return
	}
	id := map[string]string{"student_lin": "stu-lin", "mentor_zhu": "mentor-zhu", "admin": "admin-1"}[b.Preset]
	var u service.User
	if id == "" || a.DB.Table("users").Where("id = ? AND login_name = ?", id, b.Preset).Take(&u).Error != nil {
		bad(c)
		return
	}
	a.issue(c, u)
}
func (a *API) me(c *gin.Context) {
	deepSeekReady := slices.ContainsFunc(router.AvailableModels(a.Cfg), func(m router.ModelInfo) bool {
		return m.Mode == "live" && (m.Provider == "deepseek" || m.ID == "deepseek-chat" || m.ID == "deepseek-reasoner")
	})
	response.OK(c, gin.H{
		"user":              middleware.Identity(c),
		"app_profile":       a.Cfg.Profile,
		"demo_quick_switch": a.Cfg.Auth.Quick,
		"llm_mode":          a.Cfg.Router.Mode,
		"deepseek_ready":    deepSeekReady,
		"chat_model":        a.Cfg.DeepSeek.ChatModel,
		"reasoner_model":    a.Cfg.DeepSeek.ReasonerModel,
	})
}
