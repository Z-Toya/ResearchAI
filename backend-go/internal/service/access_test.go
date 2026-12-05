package service

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"
	"researchai/internal/model"
)

// demoDB 返回一个已迁移并写入演示种子的 SQLite 库，用于验证课题关系解析。
func demoDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := model.Open("sqlite", filepath.Join(t.TempDir(), "access.db"), "")
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	if err := model.Migrate(db); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	if err := model.Seed(db, "demo"); err != nil {
		t.Fatalf("写入种子失败: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	return db
}

func userOf(t *testing.T, db *gorm.DB, projectID, column string) User {
	t.Helper()
	var id string
	if err := db.Table("projects").Select(column).Where("id = ?", projectID).Scan(&id).Error; err != nil {
		t.Fatalf("查询 projects.%s 失败: %v", column, err)
	}
	if id == "" {
		t.Fatalf("项目 %s 的 %s 为空", projectID, column)
	}
	var u User
	if err := db.Table("users").Where("id = ?", id).Take(&u).Error; err != nil {
		t.Fatalf("查询用户 %s 失败: %v", id, err)
	}
	return u
}

// strangerUser 找一个与该课题无关的学生。演示种子里课题 A 和课题 B 同属一名学生，
// 所以不能拿"另一个课题的学生"当越权样本，必须显式排除本人与本课题导师。
func strangerUser(t *testing.T, db *gorm.DB, projectID string) User {
	t.Helper()
	owner := userOf(t, db, projectID, "student_id")
	mentor := userOf(t, db, projectID, "mentor_id")
	var u User
	err := db.Table("users").
		Where("role = ? AND id <> ? AND id <> ?", "student", owner.ID, mentor.ID).
		Take(&u).Error
	if err != nil {
		t.Fatalf("找不到与该课题无关的学生: %v", err)
	}
	return u
}

// TestPolicyMatrixComplete 保证矩阵没有漏项、也没有多余项。
// 新增 access 级别或关系时，这个测试会立刻失败，避免默认拒绝悄悄吞掉新接口。
func TestPolicyMatrixComplete(t *testing.T) {
	levels := []AccessLevel{AccessStudent, AccessMentor, AccessMember}
	relations := []Relation{RelationNone, RelationOwner, RelationMentor, RelationAdmin}
	actions := []Action{ActionRead, ActionWrite}

	expected := len(levels) * len(relations) * len(actions)
	if len(policy) != expected {
		t.Fatalf("矩阵应有 %d 条规则，实际 %d 条", expected, len(policy))
	}
	for _, level := range levels {
		for _, rel := range relations {
			for _, action := range actions {
				key := ruleKey{level: level, relation: rel, action: action}
				if _, ok := policy[key]; !ok {
					t.Errorf("矩阵缺少组合: level=%s relation=%s action=%s", level, rel, action)
				}
			}
		}
	}
	for key := range policy {
		known := false
		for _, level := range levels {
			if key.level == level {
				known = true
			}
		}
		if !known {
			t.Errorf("矩阵出现未知级别: %s", key.level)
		}
	}
}

func TestRelationIndependentLevels(t *testing.T) {
	for level, want := range relationIndependent {
		if want != Allow {
			t.Errorf("%s 应放行，实际 %s", level, want)
		}
	}
	if _, ok := relationIndependent[AccessStudent]; ok {
		t.Error("student 级必须走课题关系判定，不能与关系无关")
	}
}

// TestDecideWithoutProject 覆盖无 :id 接口：用登录角色推断默认关系，
// 对应 GET /projects（学生本人列表）与 GET /mentor/overview（导师所指导集合）。
func TestDecideWithoutProject(t *testing.T) {
	policy := AccessPolicy{}
	cases := []struct {
		name   string
		level  AccessLevel
		role   string
		action Action
		want   Decision
	}{
		{"学生查本人课题", AccessStudent, "student", ActionRead, Allow},
		{"学生建课题", AccessStudent, "student", ActionWrite, Allow},
		{"导师走学生接口", AccessStudent, "mentor", ActionRead, DenyPrivate},
		{"管理员走学生接口", AccessStudent, "admin", ActionRead, DenyPrivate},
		{"导师查所指导课题", AccessMentor, "mentor", ActionRead, Allow},
		{"导师下发意见", AccessMentor, "mentor", ActionWrite, Allow},
		{"管理员读导师视图", AccessMentor, "admin", ActionRead, Allow},
		{"管理员写导师视图", AccessMentor, "admin", ActionWrite, DenyPrivate},
		{"学生走导师接口", AccessMentor, "student", ActionRead, DenyPrivate},
		{"共享只读-师生", AccessMember, "student", ActionRead, Allow},
		{"共享只读-导师", AccessMember, "mentor", ActionRead, Allow},
		{"任意登录用户", AccessUser, "student", ActionRead, Allow},
		{"公开接口", AccessPublic, "", ActionRead, Allow},
		{"聚合指标", AccessAggregate, "mentor", ActionRead, Allow},
		{"未知级别默认拒绝", AccessLevel("whatever"), "student", ActionRead, DenyScope},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := policy.Decide("", c.level, c.action, User{ID: "u-1", Role: c.role})
			if err != nil {
				t.Fatalf("不应报错: %v", err)
			}
			if got != c.want {
				t.Fatalf("level=%s role=%s action=%s 期望 %s，实际 %s",
					c.level, c.role, c.action, c.want, got)
			}
		})
	}
}

// TestDecideWithProject 覆盖课题级判定：A01 要求的越权、请求头冲突与私有边界。
func TestDecideWithProject(t *testing.T) {
	db := demoDB(t)
	policy := AccessPolicy{DB: db}

	owner := userOf(t, db, "proj-a", "student_id")
	mentor := userOf(t, db, "proj-a", "mentor_id")
	outsider := strangerUser(t, db, "proj-a")
	admin := User{ID: "adm-1", Role: "admin"}

	cases := []struct {
		name   string
		level  AccessLevel
		who    User
		action Action
		want   Decision
	}{
		{"本人在自己的课题读写", AccessStudent, owner, ActionWrite, Allow},
		{"本人在自己的课题读", AccessStudent, owner, ActionRead, Allow},
		{"导师看学生私有内容", AccessStudent, mentor, ActionRead, DenyPrivate},
		{"导师写学生私有内容", AccessStudent, mentor, ActionWrite, DenyPrivate},
		{"其他课题学生越权", AccessStudent, outsider, ActionRead, DenyScope},
		{"管理员看学生私有内容", AccessStudent, admin, ActionRead, DenyPrivate},
		{"导师读共享排期", AccessMember, mentor, ActionRead, Allow},
		{"本人读共享排期", AccessMember, owner, ActionRead, Allow},
		{"管理员写共享排期", AccessMember, admin, ActionWrite, DenyPrivate},
		{"导师核查接口", AccessMentor, mentor, ActionRead, Allow},
		{"导师下发指导意见", AccessMentor, mentor, ActionWrite, Allow},
		{"学生走导师核查接口", AccessMentor, owner, ActionRead, DenyPrivate},
		{"管理员只读核查", AccessMentor, admin, ActionRead, Allow},
		{"管理员不能下发意见", AccessMentor, admin, ActionWrite, DenyPrivate},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := policy.Decide("proj-a", c.level, c.action, c.who)
			if err != nil {
				t.Fatalf("不应报错: %v", err)
			}
			if got != c.want {
				t.Fatalf("level=%s who=%s/%s action=%s 期望 %s，实际 %s",
					c.level, c.who.ID, c.who.Role, c.action, c.want, got)
			}
		})
	}
}

func TestRelation(t *testing.T) {
	db := demoDB(t)
	policy := AccessPolicy{DB: db}

	owner := userOf(t, db, "proj-a", "student_id")
	mentor := userOf(t, db, "proj-a", "mentor_id")
	outsider := strangerUser(t, db, "proj-a")

	cases := []struct {
		name      string
		projectID string
		who       User
		want      Relation
	}{
		{"课题学生本人", "proj-a", owner, RelationOwner},
		{"本课题导师", "proj-a", mentor, RelationMentor},
		{"其他课题学生", "proj-a", outsider, RelationNone},
		{"管理员与课题无绑定", "proj-a", User{ID: "adm-1", Role: "admin"}, RelationAdmin},
		{"不存在的课题", "proj-missing", owner, RelationNone},
		{"空课题", "", owner, RelationNone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := policy.Relation(c.projectID, c.who)
			if err != nil {
				t.Fatalf("不应报错: %v", err)
			}
			if got != c.want {
				t.Fatalf("期望 %s，实际 %s", c.want, got)
			}
		})
	}
}

// TestMember 守住旧接口语义：管理员不算课题成员，跨课题一律 false。
func TestMember(t *testing.T) {
	db := demoDB(t)
	policy := AccessPolicy{DB: db}

	owner := userOf(t, db, "proj-a", "student_id")
	mentor := userOf(t, db, "proj-a", "mentor_id")
	outsider := strangerUser(t, db, "proj-a")

	cases := []struct {
		name      string
		projectID string
		who       User
		want      bool
	}{
		{"课题学生本人是成员", "proj-a", owner, true},
		{"本课题导师是成员", "proj-a", mentor, true},
		{"其他课题学生不是成员", "proj-a", outsider, false},
		{"管理员不算课题成员", "proj-a", User{ID: "adm-1", Role: "admin"}, false},
		{"不存在的课题不是成员", "proj-missing", owner, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := policy.Member(c.projectID, c.who)
			if err != nil {
				t.Fatalf("不应报错: %v", err)
			}
			if got != c.want {
				t.Fatalf("期望 %v，实际 %v", c.want, got)
			}
		})
	}
}

// TestDocumentPolicy 把文档 02 §2.2 的师生资源矩阵逐格钉死。
func TestDocumentPolicy(t *testing.T) {
	kinds := []DocumentKind{
		KindAnnotation, KindNote, KindDraftReport, KindSyncedExperiment,
		KindSubmittedReport, KindFeedback, KindPaperText, KindProgress,
	}
	relations := []Relation{RelationNone, RelationOwner, RelationMentor, RelationAdmin}

	for _, kind := range kinds {
		if _, ok := documentPolicy[kind]; !ok {
			t.Fatalf("资源 %s 缺少矩阵", kind)
		}
		if len(documentPolicy[kind]) != len(relations) {
			t.Fatalf("资源 %s 的矩阵应有 %d 种关系", kind, len(relations))
		}
	}

	// 学生私有：导师与管理员都不可见
	for _, kind := range []DocumentKind{KindAnnotation, KindNote, KindDraftReport, KindPaperText} {
		if got := CanSee(RelationMentor, kind); got != DenyPrivate {
			t.Errorf("%s 对导师应 40302，实际 %s", kind, got)
		}
		if got := CanSee(RelationAdmin, kind); got != DenyPrivate {
			t.Errorf("%s 对管理员应 40302，实际 %s", kind, got)
		}
	}

	// 共享只读：导师可见
	for _, kind := range []DocumentKind{KindSyncedExperiment, KindSubmittedReport, KindFeedback, KindProgress} {
		if got := CanSee(RelationMentor, kind); got != Allow {
			t.Errorf("%s 对导师应可见，实际 %s", kind, got)
		}
		if got := CanSee(RelationOwner, kind); got != Allow {
			t.Errorf("%s 对学生应可见，实际 %s", kind, got)
		}
	}

	// 学生本人对自己的一切都有写权限
	for _, kind := range kinds {
		if got := CanEdit(RelationOwner, kind); got != Allow {
			t.Errorf("%s 学生本人应可写，实际 %s", kind, got)
		}
	}

	// 已同步实验、已提交报告、课题进度：导师只读
	for _, kind := range []DocumentKind{KindSyncedExperiment, KindSubmittedReport, KindProgress} {
		if got := CanEdit(RelationMentor, kind); got != DenyPrivate {
			t.Errorf("%s 导师应只读，实际 %s", kind, got)
		}
	}

	// 管理员全程只读，且看不到私有一切
	for _, kind := range kinds {
		if got := CanEdit(RelationAdmin, kind); got != DenyPrivate {
			t.Errorf("%s 管理员不应可写，实际 %s", kind, got)
		}
	}

	// 非成员一律 40301
	for _, kind := range kinds {
		if got := CanSee(RelationNone, kind); got != DenyScope {
			t.Errorf("%s 对非成员应 40301，实际 %s", kind, got)
		}
	}
}

// TestDecisionStatus 固定 40301 / 40302 的映射，前端错误处理依赖它。
func TestDecisionStatus(t *testing.T) {
	cases := []struct {
		decision Decision
		status   int
		code     int
	}{
		{Allow, 200, 0},
		{DenyScope, 403, 40301},
		{DenyPrivate, 403, 40302},
	}
	for _, c := range cases {
		status, code := c.decision.Status()
		if status != c.status || code != c.code {
			t.Fatalf("%s 期望 %d/%d，实际 %d/%d", c.decision, c.status, c.code, status, code)
		}
	}
}

// TestRoleRelation 守住默认关系映射：漏一个角色就会让该角色的无 :id 接口全部 403。
func TestRoleRelation(t *testing.T) {
	cases := map[string]Relation{
		"student": RelationOwner,
		"mentor":  RelationMentor,
		"admin":   RelationAdmin,
		"":        RelationNone,
		"guest":   RelationNone,
	}
	for role, want := range cases {
		if got := RoleRelation(User{ID: "u", Role: role}); got != want {
			t.Errorf("角色 %q 期望 %s，实际 %s", role, want, got)
		}
	}
}
