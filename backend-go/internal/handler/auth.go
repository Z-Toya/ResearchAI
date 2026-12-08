package handler

import (
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"researchai/internal/middleware"
	"researchai/internal/model"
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

func resolveMentorUser(db *gorm.DB, raw string) (model.User, bool) {
	key := strings.TrimSpace(raw)
	if key == "" {
		return model.User{}, false
	}
	var mentor model.User
	if err := db.Where("(id = ? OR login_name = ?) AND role = 'mentor'", key, key).Take(&mentor).Error; err != nil {
		return model.User{}, false
	}
	return mentor, true
}

func (a *API) login(c *gin.Context) {
	var b struct {
		LoginName  string `json:"login_name"`
		Password   string `json:"password"`
		PortalRole string `json:"portal_role"`
	}
	if c.ShouldBindJSON(&b) != nil {
		bad(c)
		return
	}
	account := strings.TrimSpace(b.LoginName)
	portal := strings.TrimSpace(b.PortalRole)
	if account == "" || b.Password == "" {
		response.Fail(c, 400, 40001, "请输入登录账号与登录密码")
		return
	}
	var u service.User
	if a.DB.Table("users").Where("login_name = ? OR id = ?", account, account).Take(&u).Error != nil {
		if portal == "mentor" {
			response.Fail(c, 404, 40401, "该导师账号不存在，请检查输入的账号或点击上方「注册导师账号」")
		} else {
			response.Fail(c, 404, 40401, "该学生账号不存在，请检查输入的账号或点击上方「注册学生账号」")
		}
		return
	}
	if portal == "student" && u.Role != "student" {
		response.Fail(c, 403, 40302, "该账号为导师/管理账号，请切换至顶部「导师端入口」登录")
		return
	}
	if portal == "mentor" && u.Role != "mentor" && u.Role != "admin" {
		response.Fail(c, 403, 40302, "该账号为学生账号，请切换至顶部「学生端入口」登录")
		return
	}
	if strings.TrimSpace(u.PasswordHash) == "" {
		response.Fail(c, 401, 40102, "该演示账号尚未设置独立登录密码，请使用下方演示快捷入口或注册新账号")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(b.Password)) != nil {
		response.Fail(c, 401, 40102, "账号与密码不匹配（登录密码不正确），请核对后重新输入")
		return
	}
	a.issue(c, u)
}

func (a *API) register(c *gin.Context) {
	var b struct {
		LoginName   string `json:"login_name"`
		Password    string `json:"password"`
		Name        string `json:"name"`
		Role        string `json:"role"`
		Grade       string `json:"grade"`
		Major       string `json:"major"`
		MentorID    string `json:"mentor_id"`
		ProjectName string `json:"project_name"`
	}
	if c.ShouldBindJSON(&b) != nil {
		bad(c)
		return
	}
	loginName := strings.TrimSpace(b.LoginName)
	name := strings.TrimSpace(b.Name)
	role := strings.TrimSpace(b.Role)
	if role == "" {
		role = "student"
	}
	if role != "student" && role != "mentor" {
		response.Fail(c, 400, 40001, "注册身份仅支持学生端（student）或导师端（mentor）")
		return
	}
	if len(loginName) < 3 || len(loginName) > 48 {
		response.Fail(c, 400, 40001, "登录账号长度需在 3—48 个字符之间")
		return
	}
	if len(b.Password) < 6 {
		response.Fail(c, 400, 40001, "密码长度不能少于 6 位")
		return
	}
	if name == "" {
		name = loginName
	}

	var existing int64
	if err := a.DB.Model(&model.User{}).Where("login_name = ?", loginName).Count(&existing).Error; err != nil {
		dbError(c)
		return
	}
	if existing > 0 {
		response.Fail(c, 409, 40901, "该登录账号已被注册，请直接登录或更换账号名")
		return
	}

	mentorInput := strings.TrimSpace(b.MentorID)
	var advisorPtr *string
	if role == "student" && mentorInput != "" {
		mentorUser, ok := resolveMentorUser(a.DB, mentorInput)
		if !ok {
			response.Fail(c, 404, 40401, "未找到该指导老师账户 ID，请核对导师账户 ID 或登录账号（也可留空暂不绑定）")
			return
		}
		resolvedID := mentorUser.ID
		advisorPtr = &resolvedID
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(b.Password), bcrypt.DefaultCost)
	if err != nil {
		dbError(c)
		return
	}

	uidPrefix := "stu-"
	if role == "mentor" {
		uidPrefix = "mentor-"
	}
	uid := uidPrefix + model.ID()[:10]

	userRow := model.User{
		ID:           uid,
		LoginName:    loginName,
		PasswordHash: string(hash),
		Name:         name,
		Role:         role,
		Grade:        strings.TrimSpace(b.Grade),
		Major:        strings.TrimSpace(b.Major),
		AdvisorID:    advisorPtr,
		Onboarded:    role != "student",
	}

	if err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&userRow).Error; err != nil {
			return err
		}
		if role == "student" {
			pid := "proj-" + model.ID()[:10]
			projName := strings.TrimSpace(b.ProjectName)
			if projName == "" {
				projName = name + "的科研课题空间"
			}
			var mPtr *string
			if advisorPtr != nil && *advisorPtr != "" {
				mPtr = advisorPtr
			}
			defaultHours := 20
			proj := model.Project{
				ID:         pid,
				Code:       "课题 " + pid[5:11],
				StudentID:  uid,
				MentorID:   mPtr,
				Name:       projName,
				Field:      firstNonEmptyAuth(strings.TrimSpace(b.Major), "人工智能与计算机科学"),
				GPUSpec:    "单卡 GPU (24GB)",
				CareerGoal: "算法工程与学术研究",
				MentorMode: "open",
				Status:     "active",
			}
			if err := tx.Create(&proj).Error; err != nil {
				return err
			}
			cfg := model.PlanningConfig{
				ID:           "config-" + pid,
				ProjectID:    pid,
				MentorMode:   "open",
				DegreeReq:    "硕士学位论文与实验复现验证",
				GPUSpec:      proj.GPUSpec,
				WeeklyHours:  &defaultHours,
				DatasetsJSON: "[]",
				CareerGoal:   proj.CareerGoal,
				SkillFocus:   "文献调研、方法实现与实验验证",
			}
			if err := tx.Create(&cfg).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		dbError(c)
		return
	}

	var issued service.User
	if a.DB.Table("users").Where("id = ?", uid).Take(&issued).Error != nil {
		dbError(c)
		return
	}
	token, err := auth.Issue(issued.ID, a.Cfg.Auth.Secret)
	if err != nil {
		dbError(c)
		return
	}
	response.Send(c, 201, 0, "ok", gin.H{"token": token, "user": issued, "demo_quick_switch": a.Cfg.Auth.Quick})
}

func firstNonEmptyAuth(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (a *API) listMentors(c *gin.Context) {
	type mentorOption struct {
		ID        string `json:"id"`
		LoginName string `json:"login_name"`
		Name      string `json:"name"`
	}
	var list []mentorOption
	if err := a.DB.Table("users").
		Select("id, login_name, name").
		Where("role = 'mentor'").
		Order("id ASC").
		Scan(&list).Error; err != nil {
		dbError(c)
		return
	}
	if list == nil {
		list = []mentorOption{}
	}
	response.OK(c, list)
}

func (a *API) updateMyMentor(c *gin.Context) {
	u := middleware.Identity(c)
	var b struct {
		MentorID       string `json:"mentor_id"`
		UpdateProjects *bool  `json:"update_projects"`
	}
	if c.ShouldBindJSON(&b) != nil {
		bad(c)
		return
	}
	mentorInput := strings.TrimSpace(b.MentorID)
	var resolvedMentorID string
	var mentorName string
	var advisorVal any = nil
	if mentorInput != "" {
		mentor, ok := resolveMentorUser(a.DB, mentorInput)
		if !ok {
			response.Fail(c, 404, 40401, "未找到该指导老师账户 ID，请核对导师账户 ID 或登录账号")
			return
		}
		resolvedMentorID = mentor.ID
		mentorName = mentor.Name
		advisorVal = mentor.ID
	}
	syncProjects := b.UpdateProjects == nil || *b.UpdateProjects
	if err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.User{}).Where("id = ?", u.ID).Update("advisor_id", advisorVal).Error; err != nil {
			return err
		}
		if syncProjects {
			if err := tx.Model(&model.Project{}).Where("student_id = ?", u.ID).Update("mentor_id", advisorVal).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		dbError(c)
		return
	}
	response.OK(c, gin.H{
		"mentor_id":   resolvedMentorID,
		"mentor_name": mentorName,
	})
}

func (a *API) completeOnboard(c *gin.Context) {
	u := middleware.Identity(c)
	if err := a.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("onboarded", true).Error; err != nil {
		dbError(c)
		return
	}
	response.OK(c, gin.H{"onboarded": true})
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
