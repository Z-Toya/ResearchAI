# 平台与课题空间 · 后端接口文档

| 字段 | 内容 |
| --- | --- |
| 所属服务 | `backend-go`（Go 网关，默认 :8080） |
| 文档版本 | v1.0.0 |
| 契约依据 | `contracts/routes.json`、`contracts/http.json` |
| 负责人 | 成员 1（平台工程与课题空间） |
| 更新日期 | 2026-12-01 |

## 编写与脱敏规范

- Base URL 统一写作 `{{BASE_URL}}`，本文不出现真实 IP、内网域名、宿主机目录、账号密码、API Key 或真实 JWT。
- 字段、路由、权限级别与错误码以代码和 `contracts/*.json` 为准；本文与契约冲突时以契约为准。
- 公共鉴权头：`Authorization: Bearer <JWT_TOKEN>`；课题级接口附带 `X-Project-ID: <project_id>`（可选，若携带必须与路径一致）。
- 标准响应信封：`{"code": 0, "message": "ok", "trace_id": "<trace_id>", "data": ...}`。**探针接口例外**，直接返回裸 JSON。
- 通用错误码见 `contracts/http.json`；本文只列本模块高频错误。

## 接口目录

| Method | Path | 权限 | 状态 | 简述 |
| --- | --- | --- | --- | --- |
| GET | `/livez` | 公开 | 已实现 | 进程存活探针，无 `/api/v1` 前缀 |
| GET | `/readyz` | 公开 | 已实现 | 就绪探针：业务库可用且迁移到位 |
| GET | `/health` | 公开 | 已实现 | 依赖诊断：业务库 + 检索服务 |
| POST | `/api/v1/auth/login` | public | 已实现 | 账号密码登录 |
| POST | `/api/v1/auth/demo-switch` | public | 已实现 | 演示环境换取预置身份令牌 |
| GET | `/api/v1/me` | user | 已实现 | 当前身份与运行模式 |
| GET | `/api/v1/projects` | student | 已实现 | 本人课题列表 |
| POST | `/api/v1/projects` | student | 已实现 | 创建课题（同事务建规划配置） |
| GET | `/api/v1/projects/:id/overview` | student | 已实现 | 课题总览：五阶段、指标、待办、未读意见 |

---

## 1. 探针：`GET /livez`

- **权限**：公开
- **Content-Type**：`application/json`
- **幂等性**：是（只读）
- **说明**：只检查进程是否活着，不碰数据库与检索服务。编排与负载均衡用它判断是否重启容器。

**响应字段（裸 JSON，无信封）**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `status` | string | 固定 `ok` |

**示例**

```bash
curl -s {{BASE_URL}}/livez
```

```json
{"status":"ok"}
```

---

## 2. 探针：`GET /readyz`

- **权限**：公开
- **幂等性**：是
- **说明**：业务库可连、迁移版本到位才返回 200。用于判断"能不能接流量"。

**响应字段（裸 JSON）**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `db` | string | `ok` 或 `unavailable` |

**典型错误**

| HTTP | 业务 code | 触发条件 |
| --- | --- | --- |
| 503 | 无（裸 JSON） | 数据库不可用或迁移未执行 |

```bash
curl -s {{BASE_URL}}/readyz
```

```json
{"db":"ok"}
```

---

## 3. 探针：`GET /health`

- **权限**：公开
- **幂等性**：是
- **说明**：同时诊断业务库与检索服务，是部署脚本的健康门禁依据。**只要有一项不可用就返回 503**，但两段字段分别标注状态，便于前端与运维区分"哪个依赖挂了"。

**响应字段（裸 JSON）**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `db` | string | `ok` / `unavailable` |
| `rag_service` | string | `ok` / `unavailable` |

```bash
curl -s {{BASE_URL}}/health
```

```json
{"db":"ok","rag_service":"ok"}
```

> 检索服务停掉时的降级表现：`{"db":"ok","rag_service":"unavailable"}` + HTTP 503；此时课题浏览仍可用，依赖检索的接口应返回 50201（见 `docs/ops/backup-restore.md` 的断网演练）。

---

## 4. 登录：`POST /api/v1/auth/login`

- **权限**：public（无需令牌）
- **Content-Type**：`application/json`
- **幂等性**：否。每次调用都签发新令牌，旧令牌在有效期内仍可用。

**Body 参数**

| 字段名 | 类型 | 必填 | 校验规则 | 说明 |
| --- | --- | --- | --- | --- |
| `login_name` | string | 是 | 非空 | 登录名，`users.login_name` 唯一 |
| `password` | string | 是 | 非空 | 明文口令，服务端用 bcrypt 比对 |

**业务规则与副作用**

- 失败一律返回 `401/40101`，不区分"账号不存在"与"密码错误"，避免账号枚举。
- 成功签发 JWT（`iss=researchai`，`sub=<user_id>`），响应同时回传 `demo_quick_switch`，前端据此决定是否显示快捷切换入口。

**响应字段（data）**

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `token` | string | 否 | 访问令牌，放 `Authorization: Bearer` |
| `user` | object | 否 | 用户对象，见「共享模型与枚举」 |
| `demo_quick_switch` | boolean | 否 | 是否允许演示环境快捷切换身份 |

**示例**

```bash
curl -X POST "{{BASE_URL}}/api/v1/auth/login" \
  -H "Content-Type: application/json" \
  -d '{"login_name":"<LOGIN_NAME>","password":"<PASSWORD>"}'
```

```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": {
    "token": "<JWT_TOKEN>",
    "user": {"id": "stu-lin", "login_name": "student_lin", "name": "林同学", "role": "student", "grade": "2025级 专硕", "major": ""},
    "demo_quick_switch": false
  }
}
```

**典型错误**

| HTTP | 业务 code | 触发条件 |
| --- | --- | --- |
| 400 | 40001 | 缺字段或不是合法 JSON |
| 401 | 40101 | 账号不存在或密码错误 |

---

## 5. 演示快捷切换：`POST /api/v1/auth/demo-switch`

- **权限**：public
- **Content-Type**：`application/json`
- **幂等性**：否（每次签发新令牌）
- **启用条件**：`APP_PROFILE=demo` 且 `DEMO_QUICK_SWITCH=true`。生产配置下这两个条件被启动自检强制禁止，接口直接返回 `404/40401`。

**Body 参数**

| 字段名 | 类型 | 必填 | 校验规则 | 说明 |
| --- | --- | --- | --- | --- |
| `preset` | string | 是 | 枚举：`student_lin` / `mentor_zhu` / `admin` | 预置演示身份 |

**业务规则与副作用**

- 只签发预置演示账号的令牌，不接受任意用户名，避免变成后门。
- 响应结构与 `login` 完全一致，前端两条路径可复用同一段处理。

**示例**

```bash
curl -X POST "{{BASE_URL}}/api/v1/auth/demo-switch" \
  -H "Content-Type: application/json" -d '{"preset":"student_lin"}'
```

**典型错误**

| HTTP | 业务 code | 触发条件 |
| --- | --- | --- |
| 404 | 40401 | 当前配置未开启演示切换 |
| 400 | 40001 | `preset` 不在枚举内或不是合法 JSON |

---

## 6. 当前身份：`GET /api/v1/me`

- **权限**：user（任意已登录身份）
- **幂等性**：是
- **说明**：前端启动时用它判断"我是谁、处于什么运行模式、要不要显示视角切换"。

**响应字段（data）**

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `user` | object | 否 | 用户对象 |
| `app_profile` | string | 否 | `local` / `demo` / `production` |
| `demo_quick_switch` | boolean | 否 | 是否允许快捷切换 |

**示例**

```bash
curl -s "{{BASE_URL}}/api/v1/me" -H "Authorization: Bearer <JWT_TOKEN>"
```

**典型错误**

| HTTP | 业务 code | 触发条件 |
| --- | --- | --- |
| 401 | 40101 | 未带令牌、令牌过期或用户已被删除 |

---

## 7. 本人课题列表：`GET /api/v1/projects`

- **权限**：student
- **幂等性**：是
- **说明**：只返回 `projects.student_id` 等于当前登录者的课题，按 `id` 排序。课题切换器与首页卡片都用它。

**响应字段（data 为数组，元素即「课题摘要」）**

字段见「共享模型与枚举 · 课题摘要」。`paper_count` 统计 `parse_status` 不为 `deleted`/`deleting` 的文献；`experiment_count` 按 `exp_code` 去重，不含版本数。

**示例**

```bash
curl -s "{{BASE_URL}}/api/v1/projects" -H "Authorization: Bearer <JWT_TOKEN>"
```

```json
{
  "code": 0, "message": "ok", "trace_id": "<trace_id>",
  "data": [{
    "id": "proj-a", "code": "课题 A", "name": "低资源场景下的检索增强问答研究",
    "field": "自然语言处理 · 信息检索", "mentor_name": "朱芳", "mentor_mode": "multiple",
    "completion_pct": 62, "current_stage_idx": 2, "paper_count": 4, "experiment_count": 2
  }]
}
```

**典型错误**

| HTTP | 业务 code | 触发条件 |
| --- | --- | --- |
| 401 | 40101 | 未登录 |

---

## 8. 创建课题：`POST /api/v1/projects`

- **权限**：student
- **Content-Type**：`application/json`
- **幂等性**：**否**。重复提交会创建多个课题（已知限制，前端需在提交后禁用按钮）。

**Body 参数**

| 字段名 | 类型 | 必填 | 校验规则 | 说明 |
| --- | --- | --- | --- | --- |
| `name` | string | 是 | 去空格后非空 | 课题名称 |
| `field` | string | 否 | — | 研究方向 |
| `gpu_spec` | string | 否 | — | 算力条件 |
| `career_goal` | string | 否 | — | 个人目标 |
| `research_question` | string | 否 | — | 研究问题 |

**业务规则与副作用**

- 同一事务内完成两件事：插入 `projects`、插入唯一的 `planning_configs`。
- `code` 由服务端生成（`课题 <id 前 6 位>`）；`mentor_id` 取当前学生的 `advisor_id`（没有导师时为空）。
- 创建者即课题学生本人；创建后访问该课题的权限立即生效。

**响应字段（data）**

返回新建课题的「课题摘要」，结构同第 7 条。

**示例**

```bash
curl -X POST "{{BASE_URL}}/api/v1/projects" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"name":"低资源检索增强问答","field":"信息检索","gpu_spec":"RTX 4090 x1","career_goal":"算法工程就业","research_question":"查询重写能否提升召回？"}'
```

成功返回 HTTP **201**。

**典型错误**

| HTTP | 业务 code | 触发条件 |
| --- | --- | --- |
| 400 | 40001 | `name` 缺失或为空 |
| 500 | 50001 | 事务失败（课题或规划配置写入失败） |

---

## 9. 课题总览：`GET /api/v1/projects/:id/overview`

- **权限**：student（须为本课题成员；路径 `:id` 与 `X-Project-ID` 不一致返回 403/40301）
- **幂等性**：是
- **说明**：工作台首屏。聚合课题摘要、五项统计、阶段任务与导师意见。

**Path 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | `id` | string | 是 | 非空 | 课题 ID |

**响应字段（data）**

在「课题摘要」基础上追加：

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `stats.paper_count` | integer | 否 | 有效文献数（不含已删除） |
| `stats.experiment_count` | integer | 否 | 实验批次数（按 `exp_code` 去重） |
| `stats.note_count` | integer | 否 | 研究笔记数 |
| `stats.annotation_count` | integer | 否 | 阅读批注数 |
| `stats.unread_feedback_count` | integer | 否 | 未读指导意见数 |
| `recent_tasks` | array | 否 | 阶段任务，按 `task_code` 升序 |
| `recent_tasks[].id` | string | 否 | 任务 ID |
| `recent_tasks[].task_code` | string | 否 | 任务编号，如 `E01` |
| `recent_tasks[].title` | string | 否 | 任务标题 |
| `recent_tasks[].week_range` | string | 否 | 周次范围 |
| `recent_tasks[].status` | string | 否 | `done` / `in_progress` / `refining` / `pending` |
| `recent_tasks[].verdict` | string | 是 | 进度备注（库字段 `progress_note`） |
| `recent_tasks[].deliverable` | string | 是 | 交付物 |
| `feedbacks` | array | 否 | 指导意见，按创建时间倒序 |
| `feedbacks[].id` | string | 否 | 意见 ID |
| `feedbacks[].status` | string | 否 | `unread` / `confirmed` |
| `feedbacks[].mentor_name` | string | 是 | 导师姓名 |
| `feedbacks[].content` | string | 否 | 意见正文 |

**业务规则与副作用**

- 纯读，无副作用。
- 统计口径来自各业务表；若某张表尚未由对应成员实现，计数为 0 而不是报错。

**示例**

```bash
curl -s "{{BASE_URL}}/api/v1/projects/proj-a/overview" \
  -H "Authorization: Bearer <JWT_TOKEN>" -H "X-Project-ID: proj-a"
```

**典型错误**

| HTTP | 业务 code | 触发条件 |
| --- | --- | --- |
| 401 | 40101 | 未登录 |
| 403 | 40301 | 不是本课题成员，或 `X-Project-ID` 与路径不一致 |
| 403 | 40302 | 身份与本接口不匹配（导师、管理员访问学生接口） |
| 500 | 50001 | 数据库查询失败 |

---

## 共享模型与枚举

### 用户对象（User）

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `id` | string | 否 | 用户 ID |
| `login_name` | string | 否 | 登录名，唯一 |
| `name` | string | 否 | 显示名 |
| `role` | string | 否 | 枚举：`student` / `mentor` / `admin` |
| `grade` | string | 是 | 年级 |
| `major` | string | 是 | 专业 |

> `password_hash` 与 `advisor_id` 不对外输出。

### 课题摘要（ProjectSummary）

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `id` | string | 否 | 课题 ID |
| `code` | string | 否 | 展示编号，如 `课题 A` |
| `name` | string | 否 | 课题名称 |
| `field` | string | 是 | 研究方向 |
| `mentor_name` | string | 是 | 导师姓名（未绑定导师时为空串） |
| `mentor_mode` | string | 否 | 枚举：`fixed` / `multiple` / `scoped` / `open` |
| `completion_pct` | integer | 否 | 完成度 0–100 |
| `current_stage_idx` | integer | 否 | 当前阶段 0–4 |
| `gpu_spec` | string | 是 | 算力条件 |
| `career_goal` | string | 是 | 个人目标 |
| `research_question` | string | 是 | 研究问题 |
| `paper_count` | integer | 否 | 有效文献数 |
| `experiment_count` | integer | 否 | 实验批次数 |

### 权限级别（access）

| 取值 | 含义 |
| --- | --- |
| `public` | 无需登录 |
| `user` | 任意已登录身份 |
| `student` | 课题学生本人（导师、管理员访问返回 40302） |
| `mentor` | 本课题导师（管理员只读） |
| `member` | 课题学生本人或本课题导师（管理员只读） |
| `aggregate` | 聚合指标，`project_id` 参数另行校验范围 |

### 本模块错误码

| HTTP | 业务 code | 触发条件 |
| --- | --- | --- |
| 400 | 40001 | 参数缺失或格式非法 |
| 401 | 40101 | 未登录、令牌失效、账号密码错误 |
| 403 | 40301 | 课题标识不一致 / 不在授权范围 |
| 403 | 40302 | 身份与接口不匹配（如导师访问学生私有接口） |
| 404 | 40401 | 资源不存在；演示切换未开启 |
| 500 | 50001 | 数据库操作失败 |
| 501 | 50101 | 契约已注册、处理器尚未实现（占位） |

## 变更记录

| 版本 | 日期 | 修改人 | 变更摘要 |
| --- | --- | --- | --- |
| v1.0.0 | 2026-12-01 | 成员 1 | 初版：3 个探针 + 6 条业务接口；补充共享模型、权限级别与错误码 |
