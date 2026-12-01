package service

import (
	"errors"

	"gorm.io/gorm"
)

// 本文件是课题访问控制的唯一判定入口。
//
// 依据：
//   - 文档 02 §2.2「课题隔离与师生权限」的师生资源矩阵
//   - 文档 03 §2.1「课题隔离与访问控制」的 A01 约定（40301 / 40302 分工）
//   - contracts/routes.json 的 access 字段（route 级权限级别）
//
// 设计要点：所有 handler 与中间件都通过 AccessPolicy 判定，不在别处重复写角色判断；
// 规则以表的形式集中声明，便于逐条对照文档、也便于表驱动测试挖出遗漏组合。

// Relation 是登录者相对目标课题的身份关系，是权限判定唯一的输入。
type Relation int

const (
	// RelationNone 表示与课题无关：其他学生、其他教师、以及不存在的课题。
	RelationNone Relation = iota
	// RelationOwner 表示课题学生本人（projects.student_id）。
	RelationOwner
	// RelationMentor 表示本课题导师（projects.mentor_id）。
	RelationMentor
	// RelationAdmin 表示管理员。管理员不与具体课题绑定，可见范围由聚合接口决定。
	RelationAdmin
)

func (r Relation) String() string {
	switch r {
	case RelationOwner:
		return "owner"
	case RelationMentor:
		return "mentor"
	case RelationAdmin:
		return "admin"
	default:
		return "none"
	}
}

// Decision 是权限判定的唯一结论，直接对应契约里的响应码。
type Decision int

const (
	// Allow 放行。
	Allow Decision = iota
	// DenyScope 不在授权范围：路径与请求头冲突、非课题成员、跨课题访问。映射 403 / 40301。
	DenyScope
	// DenyPrivate 在课题范围内但无权访问该类资源（导师看批注、学生走导师接口等）。映射 403 / 40302。
	DenyPrivate
)

// Status 返回该结论对应的 HTTP 状态码与业务码。
func (d Decision) Status() (int, int) {
	switch d {
	case Allow:
		return 200, 0
	case DenyPrivate:
		return 403, 40302
	default:
		return 403, 40301
	}
}

func (d Decision) String() string {
	switch d {
	case Allow:
		return "allow"
	case DenyPrivate:
		return "deny-private(40302)"
	default:
		return "deny-scope(40301)"
	}
}

// AccessLevel 与 contracts/routes.json 的 access 字段一一对应。
type AccessLevel string

const (
	AccessPublic    AccessLevel = "public"
	AccessUser      AccessLevel = "user"
	AccessStudent   AccessLevel = "student"
	AccessMentor    AccessLevel = "mentor"
	AccessMember    AccessLevel = "member"
	AccessAggregate AccessLevel = "aggregate"
)

// Action 区分读与写。写操作对只读关系一律拒绝，避免"能看就能改"。
type Action int

const (
	ActionRead Action = iota
	ActionWrite
)

func (a Action) String() string {
	if a == ActionWrite {
		return "write"
	}
	return "read"
}

// ruleKey 是权限矩阵的行键。
type ruleKey struct {
	level    AccessLevel
	relation Relation
	action   Action
}

// relationIndependent 是不依赖课题关系的级别：
//   - public：登录前即可访问（登录、探针）
//   - user：任意已登录身份可访问（/me、本人课题列表）
//   - aggregate：按登录身份求授权课题集合，project_id 范围校验由中间件另行执行
var relationIndependent = map[AccessLevel]Decision{
	AccessPublic:    Allow,
	AccessUser:      Allow,
	AccessAggregate: Allow,
}

// policy 是"课题级接口"的权限矩阵（文档 02 §2.2、文档 03 §2.1）。
//
// 读法：某个接口在 contracts 里声明为 level，访问者是 relation，动作是 action，得到结论。
// 关键取舍：
//   - 导师对 student 级接口一律 40302，而不是 40301——他在课题内，只是不该看学生私有内容，
//     前端据此显示"该内容为学生私有"的空态，而不是"无权访问该课题"。
//   - 学生走 mentor 级接口同样 40302：身份不匹配，但他在自己的课题里。
//   - 管理员对课题级接口只读放行（mentor / member 读），对私有内容与学生接口保持 40302；
//     全文可见的聚合指标只走 aggregate 级别。
var policy = map[ruleKey]Decision{
	// 学生本人读写：批注、笔记、草稿报告、未同步实验、文献、规划、问答
	{AccessStudent, RelationOwner, ActionRead}:   Allow,
	{AccessStudent, RelationOwner, ActionWrite}:  Allow,
	{AccessStudent, RelationMentor, ActionRead}:  DenyPrivate,
	{AccessStudent, RelationMentor, ActionWrite}: DenyPrivate,
	{AccessStudent, RelationAdmin, ActionRead}:   DenyPrivate,
	{AccessStudent, RelationAdmin, ActionWrite}:  DenyPrivate,
	{AccessStudent, RelationNone, ActionRead}:    DenyScope,
	{AccessStudent, RelationNone, ActionWrite}:   DenyScope,

	// 导师接口：导师可创建指导意见；管理员只读；学生 40302
	{AccessMentor, RelationMentor, ActionRead}:  Allow,
	{AccessMentor, RelationMentor, ActionWrite}: Allow,
	{AccessMentor, RelationOwner, ActionRead}:   DenyPrivate,
	{AccessMentor, RelationOwner, ActionWrite}:  DenyPrivate,
	{AccessMentor, RelationAdmin, ActionRead}:   Allow,
	{AccessMentor, RelationAdmin, ActionWrite}:  DenyPrivate,
	{AccessMentor, RelationNone, ActionRead}:    DenyScope,
	{AccessMentor, RelationNone, ActionWrite}:   DenyScope,

	// 师生共享只读：排期、指导意见列表
	{AccessMember, RelationMentor, ActionRead}:  Allow,
	{AccessMember, RelationMentor, ActionWrite}: Allow,
	{AccessMember, RelationOwner, ActionRead}:   Allow,
	{AccessMember, RelationOwner, ActionWrite}:  Allow,
	{AccessMember, RelationAdmin, ActionRead}:   Allow,
	{AccessMember, RelationAdmin, ActionWrite}:  DenyPrivate,
	{AccessMember, RelationNone, ActionRead}:    DenyScope,
	{AccessMember, RelationNone, ActionWrite}:   DenyScope,
}

// DocumentKind 是课题内共享资源的类型，用于判定"导师看得到哪些"。
// 对应文档 02 §2.2 的资源矩阵，供成员 2、成员 4 的 handler 在返回共享数据前调用。
type DocumentKind int

const (
	// KindAnnotation 阅读批注：学生私有。
	KindAnnotation DocumentKind = iota
	// KindNote 研究笔记：学生私有。
	KindNote
	// KindDraftReport 草稿报告：学生私有，提交前导师不可见。
	KindDraftReport
	// KindSyncedExperiment 已同步实验：学生可写，导师只读。
	KindSyncedExperiment
	// KindSubmittedReport 已提交报告：提交后冻结，双方只读。
	KindSubmittedReport
	// KindFeedback 指导意见：导师创建、学生确认。
	KindFeedback
	// KindPaperText 文献原件与页文本：学生私有。
	KindPaperText
	// KindProgress 课题进度与排期：学生可写，导师只读。
	KindProgress
)

var documentNames = map[DocumentKind]string{
	KindAnnotation:       "批注",
	KindNote:             "笔记",
	KindDraftReport:      "草稿报告",
	KindSyncedExperiment: "已同步实验",
	KindSubmittedReport:  "已提交报告",
	KindFeedback:         "指导意见",
	KindPaperText:        "文献原件与页文本",
	KindProgress:         "课题进度与排期",
}

func (k DocumentKind) String() string {
	if name, ok := documentNames[k]; ok {
		return name
	}
	return "未知资源"
}

// documentPolicy 是资源级可见性矩阵（文档 02 §2.2 的师生权限表）。
var documentPolicy = map[DocumentKind]map[Relation]Decision{
	KindAnnotation: {
		RelationOwner:  Allow,
		RelationMentor: DenyPrivate,
		RelationAdmin:  DenyPrivate,
		RelationNone:   DenyScope,
	},
	KindNote: {
		RelationOwner:  Allow,
		RelationMentor: DenyPrivate,
		RelationAdmin:  DenyPrivate,
		RelationNone:   DenyScope,
	},
	KindDraftReport: {
		RelationOwner:  Allow,
		RelationMentor: DenyPrivate,
		RelationAdmin:  DenyPrivate,
		RelationNone:   DenyScope,
	},
	KindPaperText: {
		RelationOwner:  Allow,
		RelationMentor: DenyPrivate,
		RelationAdmin:  DenyPrivate,
		RelationNone:   DenyScope,
	},
	KindSyncedExperiment: {
		RelationOwner:  Allow,
		RelationMentor: Allow,
		RelationAdmin:  Allow,
		RelationNone:   DenyScope,
	},
	KindSubmittedReport: {
		RelationOwner:  Allow,
		RelationMentor: Allow,
		RelationAdmin:  Allow,
		RelationNone:   DenyScope,
	},
	KindFeedback: {
		RelationOwner:  Allow,
		RelationMentor: Allow,
		RelationAdmin:  Allow,
		RelationNone:   DenyScope,
	},
	KindProgress: {
		RelationOwner:  Allow,
		RelationMentor: Allow,
		RelationAdmin:  Allow,
		RelationNone:   DenyScope,
	},
}

// writableDocument 记录哪些资源在"已冻结"状态下只读：导师对学生提交后的内容只能读。
var mentorReadOnly = map[DocumentKind]bool{
	KindSyncedExperiment: true,
	KindSubmittedReport:  true,
	KindProgress:         true,
}

// AccessPolicy 是课题访问策略的入口。零值不可用，必须注入 DB。
type AccessPolicy struct{ DB *gorm.DB }

// Relation 解析登录者与目标课题的关系。
// 一次查询完成：先看是不是管理员，再看 projects 的 student_id / mentor_id。
func (a AccessPolicy) Relation(projectID string, u User) (Relation, error) {
	if u.Role == "admin" {
		return RelationAdmin, nil
	}
	if projectID == "" {
		return RelationNone, nil
	}
	var row struct {
		StudentID string `gorm:"column:student_id"`
		MentorID  string `gorm:"column:mentor_id"`
	}
	err := a.DB.Table("projects").Select("student_id, mentor_id").Where("id = ?", projectID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return RelationNone, nil
	}
	if err != nil {
		return RelationNone, err
	}
	switch u.ID {
	case row.StudentID:
		return RelationOwner, nil
	case row.MentorID:
		return RelationMentor, nil
	}
	return RelationNone, nil
}

// RoleRelation 在没有 :id 路径参数的接口上，用登录角色推断默认关系。
// 例如 GET /projects（学生查本人课题）、GET /mentor/overview（导师查所指导课题）。
func RoleRelation(u User) Relation {
	switch u.Role {
	case "student":
		return RelationOwner
	case "mentor":
		return RelationMentor
	case "admin":
		return RelationAdmin
	default:
		return RelationNone
	}
}

// Decide 是中间件的唯一入口：给定课题、接口级别、动作与登录者，得出放行或拒绝。
// projectID 为空时（无 :id 的接口）以角色推断默认关系。
func (a AccessPolicy) Decide(projectID string, level AccessLevel, action Action, u User) (Decision, error) {
	if decision, ok := relationIndependent[level]; ok {
		return decision, nil
	}
	var (
		rel Relation
		err error
	)
	if projectID == "" {
		rel = RoleRelation(u)
	} else {
		if rel, err = a.Relation(projectID, u); err != nil {
			return DenyScope, err
		}
	}
	if decision, ok := policy[ruleKey{level, rel, action}]; ok {
		return decision, nil
	}
	// 未覆盖的组合一律按"不在授权范围"拒绝，避免新增级别时静默放行。
	return DenyScope, nil
}

// Member 判断登录者是否为课题成员（学生本人或本课题导师）。
// 管理员不算课题成员：管理员的权限走 aggregate 级别。
func (a AccessPolicy) Member(projectID string, u User) (bool, error) {
	rel, err := a.Relation(projectID, u)
	if err != nil {
		return false, err
	}
	return rel == RelationOwner || rel == RelationMentor, nil
}

// CanSee 判定某类共享资源对给定关系是否可见，供 handler 在返回数据前调用。
func CanSee(rel Relation, kind DocumentKind) Decision {
	if rule, ok := documentPolicy[kind]; ok {
		if decision, ok := rule[rel]; ok {
			return decision
		}
	}
	return DenyScope
}

// CanEdit 判定给定关系能否修改某类共享资源：已同步实验、已提交报告、课题进度对导师只读。
func CanEdit(rel Relation, kind DocumentKind) Decision {
	if decision := CanSee(rel, kind); decision != Allow {
		return decision
	}
	if mentorReadOnly[kind] && rel == RelationMentor {
		return DenyPrivate
	}
	if rel == RelationAdmin {
		return DenyPrivate
	}
	return Allow
}
