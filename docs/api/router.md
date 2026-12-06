# 模型调度、溯源问答与相关推荐 后端接口文档

| 字段 | 内容 |
| --- | --- |
| 所属服务 | `backend-go` |
| 文档版本 | v1.1.2 |
| 契约依据 | `contracts/routes.json`、`contracts/http.json`、`contracts/sse.json` |
| 负责人 | 成员 5（模型调度、问答与推荐） |
| 更新日期 | 2026-12-06 |

> **编写与脱敏规范**
> - Base URL 统一使用 `{{BASE_URL}}`，严禁出现真实 IP、内网域名、宿主机目录路径、账号密码、API Key 或真实 JWT。
> - 字段、路由、权限级别与错误码以实际代码与 `contracts/*.json` 为准，不凭空编造字段。
> - 公共鉴权 Header：`Authorization: Bearer <JWT>`；课题级接口建议携带 `X-Project-ID: <project_id>`，可选 `X-Trace-ID: <trace_id>`。
> - 标准 JSON 响应信封：`{ "code": 0, "message": "ok", "trace_id": "<trace_id>", "data": ... }`。
> - 通用错误码直接引用 `contracts/http.json` 与全局错误码约定（如 `401/40101` 未登录、`403/40301` 课题标识冲突或非成员、`403/40302` 角色越权、`404/40401` 资源不存在、`500/50001` 持久化失败），单个接口仅列出高频或本接口特有错误。

---

> 本版对照 PR #13 的实现提交 `e37ce54` 更新；文档中的“已实现”表示功能分支已有实现，不代表真实多模型联调和降本评测已经完成。

## 接口目录

| Method | Path | 权限 (`access`) | 状态 | 简述 |
| --- | --- | --- | --- | --- |
| POST | `/api/v1/projects/:id/qa/stream` | `student` | 已实现 | 课题内五步调度流式溯源问答（SSE） |
| GET | `/api/v1/projects/:id/qa/sessions` | `student` | 已实现 | 查询当前课题未删除的活动或归档会话 |
| GET | `/api/v1/projects/:id/qa/sessions/:sid/messages` | `student` | 已实现 | 查询指定会话的消息历史与溯源引文 |
| POST | `/api/v1/projects/:id/qa/messages/:mid/convert` | `student` | 已实现 | 已完成问答转笔记、任务或科研规划（幂等性按目标区分） |
| GET | `/api/v1/projects/:id/recommendations` | `student` | 已实现 | 获取课题学术分享流与相关推荐（真实链接、跨领域迁移、四路在线召回） |
| POST | `/api/v1/projects/:id/recommendations/:rid/adopt` | `student` | 已实现（兼容保留） | 采纳到下游资源；当前推荐页面改用收藏接口 |
| DELETE | `/api/v1/projects/:id/recommendations/:rid` | `student` | 已实现 | 删除不需要的推荐卡片（不影响已采纳的文献/任务） |
| POST | `/api/v1/router/simulate` | `aggregate` | 已实现 | 调度演练与离线规划（默认 `dry_run: true`，支持 `planning`） |
| GET | `/api/v1/router/metrics` | `aggregate` | 已实现 | 按角色授权范围汇总实测 / 理论估算 / Mock 三口径成本看板 |
| PATCH | `/api/v1/projects/:id/qa/sessions/:sid` | `student` | 已实现 | 归档或恢复会话 |
| DELETE | `/api/v1/projects/:id/qa/sessions/:sid` | `student` | 已实现 | 逻辑删除会话，保留消息 |
| GET | `/api/v1/projects/:id/favorites` | `student` | 已实现 | 查询收藏快照 |
| POST | `/api/v1/projects/:id/recommendations/:rid/favorite` | `student` | 已实现 | 收藏推荐，不创建文献或任务 |
| DELETE | `/api/v1/projects/:id/favorites/:fid` | `student` | 已实现 | 取消收藏 |

---

## 1. 课题溯源流式问答（SSE）

- **接口**：`POST /api/v1/projects/:id/qa/stream`
- **权限**：`student`（须为当前课题归属学生；路径 `:id` 与 `X-Project-ID` 不一致返回 `403/40301`，非学生角色返回 `403/40302`）
- **Content-Type**：请求 `application/json`，正常开流响应 `text/event-stream; charset=utf-8`（开流前错误返回标准 JSON 信封）
- **幂等性**：**是**。按 `(project_id, client_request_id, role)` 唯一键做幂等：
  - 同请求号 + 同规范化输入 + 原消息已 `completed`：直接重放既有 `trace`、`delta`、`citations`、`done`（保留原 `session_id` 与 `message_id`）；
  - 同请求号正在处理中（`running`）、原消息为非完成态、或同请求号携带不同输入 / 不同 `session_id`：返回 `409/40901`。

### 1. 请求参数

**Path 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | `id` | string | 是 | 非空 | 课题 ID |

**Body 参数**

| 字段名 | 类型 | 必填 | 校验规则 / 枚举 | 说明 |
| --- | --- | --- | --- | --- |
| `query` | string | 是 | 去首尾空白非空，长度 `1~16000` | 用户提问正文 |
| `client_request_id` | string | 是 | 非空，长度 `1~128` | 前端生成的幂等请求号（如 UUID） |
| `session_id` | string | 否 | 若填写须属于当前课题 | 续聊会话 ID；省略时首轮自动创建新会话 |
| `model_tier_override` | string \| null | 否 | 枚举：`light` / `long_context` / `reasoning` / `code` | 手动指定模型通道；为空则由分类器自动判档 |
| `scope` | object | 否 | 见下表 | 勾选的课题资料范围 |
| `scope.paper_ids` | string[] | 否 | 须属于本课题且未删除 | 省略时默认检索本课题全部 `ready` 非样例文献；显式 `[]` 表示不检索论文 |
| `scope.note_ids` | string[] | 否 | 须属于本课题 | 勾选纳入上下文的笔记 ID 列表 |
| `scope.experiment_ids` | string[] | 否 | 须属于本课题 | 勾选纳入上下文的实验版本 ID 列表 |
| `scope.include_conditions` | boolean | 否 | 默认 `false` | 是否带入当前课题算力与培养目标条件 |

### 2. 业务规则与副作用

- **开流前安检**：校验 `scope` 中所有勾选资源均归属当前 `project_id`（跨课题资料直接返回 `403/40301` 不开流），并完成 `qa_sessions`（如需新建）与 `qa_messages`（`user` + `assistant(running)`）事务占位。
- **五步调度流水线**：
  1. 范围限定（开流前置）
  2. 任务识别（`trace.step = 1`，规则前缀 + 关键词特征打分）
  3. 缓存与课题检索（`trace.step = 2`，内存 LRU + `chapter_caches` 均校验论文仍处于 `ready` 且 `index_version` 匹配；未命中调用内部 RAG）
  4. 分流调用与主备容错（`trace.step = 3`，每次供应商尝试均写入 `model_call_logs`）
  5. 来源核验（`trace.step = 4`，解析 `[[paper:...]]` / `[[exp:...]]` / `[[note:...]]` 锚点并核对论文页码、摘录、实验版本；缺依据标 `verified: false`）
- **无依据拒答红线**：当本轮可核验依据为 0 条（如未勾选笔记/实验且当前课题尚无已解析的非样例 PDF 论文）时，`trace(step=2)` 如实提示「本轮缺少可核验依据」，系统提示词强制模型拒答「依据不足。」，绝不编造论文或实验数据。
- **先落库再发终态**：仅在 `model_call_logs`、最终复核后的 `citations_json`、`trace_json` 与 `qa_messages` 事务提交成功后，才输出 `citations` 与 `done(status="completed")`。
- **客户端中断与超时回收**：客户端取消连接时立即取消上游模型请求并记录 `status="cancelled"`；服务后台定时将超过整轮预算仍滞留 `running` 的历史消息回收为终止态。

### 3. 响应字段（`data`）

本接口开流后为 SSE 文本流，无外层 JSON 信封，各事件帧结构见下方「SSE 流式接口补充项」及文末「共享模型与枚举」。

### 4. 请求与响应示例

**请求**
```bash
curl -N -X POST "{{BASE_URL}}/api/v1/projects/<project_id>/qa/stream" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "X-Project-ID: <project_id>" \
  -H "Accept: text/event-stream" \
  -H "Content-Type: application/json" \
  -d '{
    "query": "为什么 E02 中复杂多步题召回率下降？",
    "scope": {
      "paper_ids": ["<paper_id>"],
      "note_ids": [],
      "experiment_ids": ["<experiment_id>"],
      "include_conditions": true
    },
    "model_tier_override": null,
    "client_request_id": "<uuid>",
    "session_id": ""
  }'
```

**典型错误（开流前 JSON 响应 / 开流后 `done.code`）**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 400 | `40001` | 问题为空/超长、`client_request_id` 缺失或 `model_tier_override` 非法 |
| 403 | `40301` | `X-Project-ID` 冲突、非本课题成员，或 `scope` 勾选资料不属于当前课题 |
| 404 | `40401` | 传入的 `session_id` 不存在、已归档或已逻辑删除 |
| 409 | `40901` | 同 `client_request_id` 正在处理中，或相同请求号传入了不同参数 |
| SSE `done` | `50201` | 内部检索服务（RAG）调用失败 |
| SSE `done` | `50301` | 模型主备通道不可用、超时或正文输出中途断开 |
| SSE `done` | `50001` | 本轮结果或日志落库失败（不输出 `completed`） |

### SSE 流式接口补充项

- **提前确定会话**：后端在创建消息并开始模型输出前，于首个 `trace` 帧携带 `session_id` 与 `message_id`。前端立即保存会话ID；用户停止首答后，即使未收到done，重新生成仍使用同一会话和新的client_request_id。后续trace也携带相同标识。
- **事件序列**：`trace`（step 1 → 2 → 3 → 4） → `delta`（1..N） → `citations`（仅 `completed` 时发送） → `done`（末尾终态）
- **各事件帧载荷说明**：
  - `event: trace`：`QaTraceEvent` 对象（见文末共享模型）
  - `event: delta`：`{ "text": string }`（增量正文片段）
  - `event: citations`：`{ "citations": CitationRef[] }`（核验后的完整引用数组，仅 `completed` 时发送）
  - `event: done`（流式终态帧字段表）：

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `status` | string | 否 | 终态枚举：`completed` / `failed` / `cancelled` |
| `session_id` | string | 否 | 本轮所属会话 ID |
| `message_id` | string | 否 | 本轮助手消息 ID |
| `model_tier` | string | 否 | 本轮命中通道（`ModelTier`） |
| `latency_ms` | integer | 否 | 整轮端到端总耗时（毫秒） |
| `tokens_in` / `tokens_out` | integer | 是 | 所有尝试的供应商输入/输出Token合计（Mock或任一次缺usage时null；失败但usage完整仍保留用量） |
| `cost_cny` | number | 是 | 本轮实测折算费用（元，缺用量或 Mock 时为 `null`） |
| `cost_complete` | boolean | 否 | `false` 时前端展示“费用不完整” |
| `is_mock` | boolean | 否 | 是否为 Mock 模拟调用 |
| `error_message` | string | 否 | 失败或取消的安全原因说明，正常完成时为空串 |
| `code` | integer | 是 | 仅失败或取消时出现，业务错误码（`50201` / `50301` / `50001`） |

- **截断与用量统计**：供应商返回 `finish_reason=length/content_filter` 时，保留部分正文及未完成错误，停止追加正文，但在原有整轮/空闲超时内继续读取独立usage包，直到DONE、EOF或错误。后续stop不能把本轮改为成功；缺usage仍如实标未知，不估算补齐。
- **降级与失败规则**：
  - 仅在向客户端发出**首个正文 `delta` 之前**，主通道遇到超时、连接中断、HTTP `429` 或 `5xx` 临时错误时，可在整轮预算内自动切换同级备用通道一次，并推送 `trace(step=3, status="fallback")`；
  - 一旦已输出任意正文 `delta` 后发生故障，**不再切换备用通道**，直接停止追加并发送 `done(status="failed", code=50301)`；
  - 历史持久化到 `trace_json` 的步骤已按 `step`（`1..4`）去重，若发生过切备则第 3 步持久化状态保持为 `fallback`。
- **帧示例**：
```text
event: trace
data: {"session_id":"<session_id>","message_id":"<message_id>","step":1,"name":"任务识别","status":"done","detail":"命中 reasoning 通道（features: 为什么、原因、下降）","cache_hit":false,"model_tier":"reasoning","latency_ms":1}

event: trace
data: {"step":2,"name":"课题检索","status":"done","detail":"可引用依据 2 条","cache_hit":false,"model_tier":"reasoning","latency_ms":18}

event: trace
data: {"step":3,"name":"模型分析","status":"running","detail":"调用 reasoning 主通道","cache_hit":false,"model_tier":"reasoning","latency_ms":0}

event: delta
data: {"text":"依据 [[paper:<paper_id>:2|论文A p.2]] 与 [[exp:<experiment_id>:v2.1|实验 E02 v2.1]]，"}

event: trace
data: {"step":4,"name":"来源核对","status":"done","detail":"核对 2 条引用","cache_hit":false,"model_tier":"reasoning","latency_ms":4}

event: citations
data: {"citations":[{"kind":"paper","target_id":"<paper_id>","label":"论文A p.2","page_no":2,"excerpt":"查询重写可将复杂题召回率提升至 86.1%","verified":true}]}

event: done
data: {"status":"completed","session_id":"<session_id>","message_id":"<message_id>","model_tier":"reasoning","latency_ms":920,"tokens_in":1200,"tokens_out":300,"cost_cny":0.0096,"cost_complete":true,"is_mock":false}
```

---

## 2. 查询课题问答会话列表

- **接口**：`GET /api/v1/projects/:id/qa/sessions`
- **权限**：`student`（当前课题归属学生）
- **Content-Type**：`application/json`
- **幂等性**：是（只读查询）

### 1. 请求参数

**Path 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | `id` | string | 是 | 非空 | 课题 ID |
| query | `archived` | string | 否 | 仅`true`查询归档，其他值或省略查询活动会话 | 按归档状态过滤；不返回已删除会话 |

### 2. 业务规则与副作用

- 仅查询当前已鉴权课题中 `deleted_at IS NULL` 的会话，按 `updated_at DESC` 返回；query `archived=true` 返回归档会话，其余值或省略返回活动会话。无写副作用。

### 3. 响应字段（`data`）

返回数组，元素结构如下：

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `id` | string | 否 | 会话 ID |
| `project_id` | string | 否 | 所属课题 ID |
| `title` | string | 否 | 会话标题（首条问题前50字符） |
| `archived` | boolean | 否 | 是否归档 |
| `deleted_at` | string | 是 | 此列表只返回未删除会话，值为null |
| `updated_at` | string | 否 | 最近更新 UTC RFC3339Nano 时间戳 |

### 4. 请求与响应示例

**请求**
```bash
curl -X GET "{{BASE_URL}}/api/v1/projects/<project_id>/qa/sessions" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "X-Project-ID: <project_id>"
```

**成功响应（HTTP `200`）**
```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": [
    {
      "id": "<session_id>",
      "project_id": "<project_id>",
      "title": "为什么 E02 中复杂多步题召回率下降？",
      "updated_at": "2026-12-02T08:00:00Z"
    }
  ]
}
```

**典型错误**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 403 | `40301` | 课题标识冲突或非本课题成员 |

---

## 3. 查询会话消息历史

- **接口**：`GET /api/v1/projects/:id/qa/sessions/:sid/messages`
- **权限**：`student`（当前课题归属学生）
- **Content-Type**：`application/json`
- **幂等性**：是（只读查询）

### 1. 请求参数

**Path 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | `id` | string | 是 | 非空 | 课题 ID |
| path | `sid` | string | 是 | 非空 | 会话 ID（须属于当前课题） |

### 2. 业务规则与副作用

- 校验 `sid` 归属当前课题且未逻辑删除，否则返回 `404/40401`；已归档但未删除的会话仍可读取。
- 按 `started_at ASC, role DESC` 返回用户提问与助手回答配对序列。
- **已删来源动态感知**：若历史引用的论文事后进入 `deleting` 或 `deleted` 状态，返回时自动将该引文的 `source_removed` 置为 `true`、`verified` 置为 `false`，并完整保留历史 `label` 与 `excerpt` 供前端显示“来源已移除”。

### 3. 响应字段（`data`）

返回 `QaMessage[]`，字段定义见文末「共享模型与枚举 · `QaMessage`」。

### 4. 请求与响应示例

**请求**
```bash
curl -X GET "{{BASE_URL}}/api/v1/projects/<project_id>/qa/sessions/<session_id>/messages" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "X-Project-ID: <project_id>"
```

**成功响应（HTTP `200`）**
```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": [
    {
      "id": "<user_msg_id>",
      "session_id": "<session_id>",
      "message_id": "<user_msg_id>",
      "client_request_id": "<uuid>",
      "role": "user",
      "status": "completed",
      "content": "为什么 E02 中复杂多步题召回率下降？",
      "citations": [],
      "trace": [],
      "model_tier": "reasoning",
      "latency_ms": 0,
      "tokens_in": null,
      "tokens_out": null,
      "cost_cny": null,
      "cost_complete": false,
      "is_mock": false,
      "created_at": "2026-12-02T08:00:00Z"
    }
  ]
}
```

**典型错误**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 403 | `40301` | 课题标识冲突或非本课题成员 |
| 404 | `40401` | 会话不存在或不属于当前课题 |

---

## 4. 问答结论转为研究笔记、排期任务或科研规划

- **接口**：`POST /api/v1/projects/:id/qa/messages/:mid/convert`
- **权限**：`student`（当前课题归属学生；导师访问返回 `403/40302`）
- **Content-Type**：`application/json`
- **幂等性**：`note/task`复用来源幂等标识，重复转存不重复创建笔记或任务；`planning`走科研规划候选创建流程，不承诺相同的幂等语义。

### 1. 请求参数

**Path 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | `id` | string | 是 | 非空 | 课题 ID |
| path | `mid` | string | 是 | 非空 | 助手消息 ID |

**Body 参数**

| 字段名 | 类型 | 必填 | 校验规则 / 枚举 | 说明 |
| --- | --- | --- | --- | --- |
| `target` | string | 是 | `note` / `task` / `planning` | 转存目标；后者复用 `QAPlanningIdeaInput`（`title`、`idea_summary`、`keywords`、`auto_select`等），路径mid为权威消息ID |

### 2. 业务规则与副作用

- 仅允许 `role = "assistant"` 且 `status = "completed"` 的本课题消息转存；`running`、`failed`、`cancelled` 或用户提问消息均返回 `400/40001`。
- `target = "note"`：通过 `NoteService.CreateFromQA` 在 `notes` 表写入一条默认私有的结构化四段式笔记（保留引文标签）。
- `target = "task"`：通过当前 `ScheduleManager.ConvertQATask` 创建来源为 `qa:<mid>` 的排期任务。
- `target = "planning"`：复用 `CandidateService.ImportIdeaFromQA` 创建规划候选，响应扩展 `candidate_kind`、`is_selected`、`focus_mode`等；该分支按规划模块语义处理。
- 三种目标均拒绝已逻辑删除会话的回答；直接从规划接口导入已删除消息也返回404。

### 3. 响应字段（`data`）

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `target` | string | 否 | 转存目标：`note` / `task` / `planning` |
| `created_id` | string | 否 | 生成（或既有）的笔记 ID 或任务 ID |
| `title` | string | 否 | 操作结果提示标题（如 `已存入研究笔记` / `已转为计划任务`） |

### 4. 请求与响应示例

**请求**
```bash
curl -X POST "{{BASE_URL}}/api/v1/projects/<project_id>/qa/messages/<message_id>/convert" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "X-Project-ID: <project_id>" \
  -H "Content-Type: application/json" \
  -d '{"target":"note"}'
```

**成功响应（HTTP `200`）**
```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": {
    "target": "note",
    "created_id": "note-qa-9f1a2b3c4d5e6f70",
    "title": "已存入研究笔记"
  }
}
```

**典型错误**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 400 | `40001` | `target` 非法，或消息状态非 `completed`（如 `failed` / `running`） |
| 403 | `40301` / `40302` | 课题冲突、非本课题成员，或导师越权操作 |
| 404 | `40401` | 消息不存在或不属于当前课题 |

---

## 5. 获取课题相关推荐列表

- **接口**：`GET /api/v1/projects/:id/recommendations`
- **权限**：`student`（当前课题归属学生）
- **Content-Type**：`application/json`
- **幂等性**：是（新建课题首次读取时按确定性主键从推荐池初始化，重复查询不产生重复条目）

### 1. 请求参数

**Path / Query 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | `id` | string | 是 | 非空 | 课题 ID |
| query | `discover` | string | 否 | `1` / `true`，默认不触发 | 传入 `1` 或 `true` 时，刷新当前全部可见推荐，获取去重后的新批次；收藏快照独立保留 |

### 2. 业务规则与副作用

- 普通读取只返回当前课题 `feed_visible=true` 的推荐；`discover=1/true` 会整体替换可见推荐批次，旧推荐记录及独立收藏快照保留，不是追加卡片；若新课题尚无记录（或显式携带 `discover=1`），则从当前课题实时提取**多信号画像**（研究问题、学科方向、硬件条件、已读论文局限性、进行中任务、实验设计告警 `design_alert` 及已读/已采纳标题），组装真实候选池（默认读取 22 条含真实原文/官方教程链接的受控数据池 `contracts/fixtures/recommendations/catalog.json`；在联网环境开启 `REC_ONLINE_SOURCES=arxiv,s2,openalex,github` 或 `all` 时，还会并发拉取 **arXiv（含主领域与跨领域同技术辅路）**、**Semantic Scholar**、**OpenAlex 全学科论文库（支持倒排摘要重建、DOI/着陆页真实链接及可选 `OPENALEX_API_KEY` / `OPENALEX_MAILTO`）** 与 **GitHub 开源教程仓库搜索（按高星实战教程/绘图/评测仓库召回并归入 `skill` 频道，支持可选 `GITHUB_TOKEN`）** 并按标题去重合并，支持 30 分钟内存缓存与超时/`429`/断网自动无感降级回本地池），随后执行纯 CPU 三阶段轻量混合推荐算法并输出 6 条学术分享流：
  1. **双路召回与 RRF 融合**：Okapi BM25 + 子线性 TF-IDF 余弦相似度，经 RRF（`k=60`）合并内容相关性分；
  2. **多因素学术与跨领域迁移精排**：综合相关性、按类型分档的指数时间衰减、进行中任务与实验告警加权、已读论文局限互补、**跨领域同技术/相似问题迁移打分**，并对已读/已采纳文献施加别名感知去重罚分；
  3. **多栏位引导的 MMR 多样性重排（`lambda=0.72`）**：保障结果均衡覆盖「前沿论文」「跨领域同技术借鉴」「相似研究」与「官方科研绘图/统计/调优教学分享」。
- **防编造红线**：`title`、`source_venue`、`pub_date`、`source_url` 严格取自真实数据源，**严禁模型生成**；排序阶段为纯CPU运算，不调用模型；当前未重新核验历史耗时数字，在 `live` 模式下仅可选由轻量模型基于真实摘要提炼中文总结与推荐理由并按 `scene="recommendation"` 写入 `model_call_logs`。
- `adopt_target/action_label/adopted`为兼容旧采纳接口保留；当前页面按钮统一使用第13节收藏接口和 `favorited`，收藏后不跳转。

### 3. 响应字段（`data`）

返回 `RecommendationItem[]`，字段定义见文末「共享模型与枚举 · `RecommendationItem`」。

### 4. 请求与响应示例

**请求**
```bash
curl -X GET "{{BASE_URL}}/api/v1/projects/<project_id>/recommendations" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "X-Project-ID: <project_id>"
```

**成功响应（HTTP `200`）**
```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": [
    {
      "id": "rec-c-proj-a-rankzephyr",
      "project_id": "<project_id>",
      "rec_type": "frontier",
      "title": "RankZephyr: Effective and Robust Zero-Shot Listwise Reranking is a Breeze!",
      "source_venue": "arXiv",
      "pub_date": "2023-12",
      "source_url": "https://arxiv.org/abs/2312.02724",
      "summary": "论文摘要：提出轻量级列表重排序蒸馏模型 RankZephyr，在单张消费级 GPU 上即可接近 GPT-4 的列表重排效果并显著降低推理延迟。",
      "domain_label": "自然语言处理 · 信息检索",
      "is_cross_domain": false,
      "tags": ["重排序", "知识蒸馏", "低延迟", "信息检索"],
      "content_kind": "paper",
      "reason": "关联任务 E02 · 命中主题词：重排序、reranking：面向列表级蒸馏重排序的代表工作，可直接对照单卡低延迟重排策略。",
      "target_task": "E02",
      "adopt_target": "literature",
      "action_label": "加入文献库",
      "adopted": false
    }
  ]
}
```

**典型错误**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 403 | `40301` | 课题标识冲突或非本课题成员 |

---

## 6. 采纳推荐条目（兼容保留）

> 当前推荐页面不调用本接口；用户点击“收藏”只保存快照，见第13节。下面说明旧采纳接口实际保留的副作用。

- **接口**：`POST /api/v1/projects/:id/recommendations/:rid/adopt`
- **权限**：`student`（当前课题归属学生）
- **Content-Type**：`application/json`
- **幂等性**：**是**。严格区分「处理中（in-flight）」与「已完成（`adopted=true`）」状态：下游文献/排期创建尚未完成前绝不把数据库改写为 `adopted=true`；并发处理中到达的重复请求返回 `409/40901`，已完成后的重复调用直接幂等返回已采纳对象，**不会重复产生文献占位或排期任务**。

### 1. 请求参数

**Path 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | `id` | string | 是 | 非空 | 课题 ID |
| path | `rid` | string | 是 | 非空 | 推荐条目 ID（须属于当前课题） |

**Body 参数**

| 字段名 | 类型 | 必填 | 校验规则 / 枚举 | 说明 |
| --- | --- | --- | --- | --- |
| `target` | string | 否 | 枚举：`literature` / `compare` / `schedule` | 采纳流转目标；省略时按 `rec_type` 默认映射 |

### 2. 业务规则与副作用

- 仅当当前条目处于未采纳状态且成功抢占进程内「处理中」锁后，才先执行下游流转：
  - `literature`：调用 `PaperPlaceholderCreator.CreatePlaceholder` 在 `papers` 表创建一条 `parse_status="pending"` 的待上传原件占位记录；
  - `schedule`：调用 `ScheduleService.CreateTaskFromSource(ctx, projectID, "rec:"+rid)` 在 `plan_stages` 表新增一条 `pending` 任务；
  - `compare`：标记采纳状态，供多篇对比流程引用。
- 仅在下游创建成功后才落库更新 `adopted=true, adopted_at=now` 并释放处理中状态；若下游失败，数据库保持 `adopted=false` 不变，避免并发请求提前读到假「已采纳」。

### 3. 响应字段（`data`）

返回更新后的 `RecommendationItem`（见文末共享模型）。

### 4. 请求与响应示例

**请求**
```bash
curl -X POST "{{BASE_URL}}/api/v1/projects/<project_id>/recommendations/<rec_id>/adopt" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "X-Project-ID: <project_id>" \
  -H "Content-Type: application/json" \
  -d '{"target":"literature"}'
```

**成功响应（HTTP `200`）**
```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": {
    "id": "<rec_id>",
    "project_id": "<project_id>",
    "rec_type": "frontier",
    "title": "基于列表蒸馏的低耗时重排序新方法",
    "source_venue": "arXiv",
    "pub_date": "2026-10",
    "reason": "关联任务 E02：提供 15 条候选单次重排思路，可进一步缩短响应时间。",
    "target_task": "E02",
    "adopt_target": "literature",
    "action_label": "加入文献库",
    "adopted": true,
    "adopted_at": "2026-12-02T08:05:00Z"
  }
}
```

**典型错误**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 400 | `40001` | `target` 不在允许枚举内 |
| 403 | `40301` | 课题标识冲突或非本课题成员 |
| 404 | `40401` | 推荐条目不存在或不属于当前课题 |
| 409 | `40901` | 该推荐条目正在并发采纳处理中（稍后重试或刷新状态） |

---

## 7. 模型调度演练与离线规划

- **接口**：`POST /api/v1/router/simulate`
- **权限**：`aggregate`（须登录；携带课题标识时仍受统一权限中间件约束）。
- **Content-Type**：`application/json`。
- **幂等性**：`dry_run=true`为无写副作用的重复分析，相同输入在配置不变时得到相同规则结果；`dry_run=false`非幂等，每次可能产生新的模型尝试和费用日志，不支持client_request_id去重。
- **副作用**：`dry_run=true` 不调用模型、不检索资料、不写 `model_call_logs`；`dry_run=false` 会执行模型通道并逐次记账。当前两个页面均使用离线规划，不触发后者。

### 1. 请求参数

| 字段名 | 类型 | 必填 | 默认值 / 校验 | 说明 |
| --- | --- | --- | --- | --- |
| `scenario` | string | 否 | `case-fast` / `case-long` / `case-reasoning` / `case-code`；省略时取 `scene`，两者均空取 `case-reasoning` | 选择示例任务；不锁定自定义输入的通道 |
| `scene` | string | 否 | 兼容 `classify`、`extract`、`reasoning`、`code` 等别名，以 `NormalizeScenario` 为准 | `scenario` 优先 |
| `dry_run` | boolean | 否 | 默认 `true` | 携带 `planning` 时必须为 `true` 或省略 |
| `prompt` | string | 否 | 最多 16000 个 UTF-8 字节；去首尾空白后为空则使用场景样例问题 | 非空时按该文本重新分类，返回的 `active_tier` 可与 `scenario` 对应通道不同 |
| `project_id` | string | 否 | 须在授权范围 | 执行并记账时依次取 body、`X-Project-ID`、首个授权课题；离线规划不据此读取资料 |
| `planning` | object | 否 | 省略则返回原有五步场景演练；传 `{}` 也会执行规则分析 | 不是模型请求参数，不会修改真实模型的生成上限 |
| `planning.context_tokens` | integer | 否 | 默认 `0`；`0..1000000` | 人工规划的资料 Token 数，不是系统已读取的上下文用量 |
| `planning.output_tokens` | integer | 否 | 省略或 `0` 归一为 `512`；有效值 `1..65536` | 预计输出 Token 数 |
| `planning.context_window` | integer | 否 | 省略或 `0` 归一为 `8192`；有效值 `512..1048576` | 规划窗口，不会查询或验证真实模型容量 |

另外要求 `output_tokens + 256 < context_window`；小数、负数、超界或 `planning` 与 `dry_run=false` 同时提交，返回 `400/40001`。`context_tokens` 过大但未超字段上限时，返回超预算建议，不因此拒绝请求。

### 2. 业务规则与副作用

| 请求方式 | 执行内容 | 模型 / 检索 / 记账 | 响应标识 |
| --- | --- | --- | --- |
| `dry_run=true`，不传 `planning` | 生成五步场景说明，使用配置模型名及价格标签 | 全部不发生 | `is_mock=true`；步骤中的缓存命中是示意值 |
| `dry_run=true`，传 `planning` | 执行 `rules-v2` 分类、上下文预算检查和四档主通道费用折算 | 全部不发生 | `dry_run=true`、`is_mock=false`、`analysis.policy_version="rules-v2"`；不返回缓存命中值 |
| `dry_run=false`，不传 `planning` | 执行 `DispatchComplete`；配置为 `live` 时实际请求供应商，配置为 `mock` 时执行 Mock | 逐次尝试写调用日志；不是课题 RAG 问答流程 | `is_mock` 取决于运行配置；成功时可返回输出预览及耗时 |

离线分析的 `is_mock=false` 只表示运行了真实的确定性规则，**不表示调用了真实模型**。普通场景演练的资料读取、缓存与核验描述也不能当作已经执行的证据。

### 3. 响应字段（`data`）

| 字段 | 类型 | 可省略 | 说明 |
| --- | --- | --- | --- |
| `scenario` / `title` / `level_label` | string | 否 | 场景标识、标题与任务类别说明 |
| `active_tier` | `ModelTier` | 否 | 最终推荐通道；联调时以此为准 |
| `price_ratio_label` | string | 否 | 由配置费率计算的相对价格标签，不是实测节省比例 |
| `speed_label` | string | 否 | 离线规划固定为“离线规则分析”；不是耗时实测值 |
| `dry_run` / `is_mock` | boolean | 否 | 含义见上表 |
| `description` | string | 否 | 当前模式与验证边界说明 |
| `steps` | `RouterSimulateStep[]` | 否 | 五步说明；规划时第3步为预算规划、第5步标注核验待集成 |
| `analysis` | `RouteAnalysis` | 是 | 仅传入 `planning` 时返回，字段定义见共享模型 |
| `output_preview` / `latency_ms` | string / integer | 是 | 执行模式的输出预览与毫秒耗时；按 `omitempty` 序列化，无值时省略 |

### 4. 请求与响应示例

以下为**离线规划**。示例费率自定义为：轻量输入/输出 `0.15/0.60`、长文 `1/4`、推理 `2/8`、代码 `1/3`，单位均为元/百万 Token；`price_version="docs-example"`。这些数字用于演示公式，不代表当前服务配置或供应商最新报价。

```bash
curl -X POST "{{BASE_URL}}/api/v1/router/simulate" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"scenario":"case-fast","prompt":"分类：整理文献标签","dry_run":true,"planning":{"context_tokens":2000,"output_tokens":512,"context_window":8192}}'
```

**成功响应节选**（省略标题、步骤等其他字段；`warnings` 还可能因部署配置增加）：

```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": {
    "active_tier": "light",
    "dry_run": true,
    "is_mock": false,
    "analysis": {
      "policy_version": "rules-v2",
      "matched_by": "prefix",
      "matched_hits": ["分类："],
      "scores": {"light": 100},
      "ambiguous": false,
      "estimated_input_tokens": 2265,
      "planned_output_tokens": 512,
      "input_budget_tokens": 7424,
      "over_budget": false,
      "context_action": "预计输入在规划预算内；最终以实际模型 tokenizer 和容量为准。",
      "warnings": ["费用为规划 Token × 配置费率的参考折算，不是实际账单；本地硬件与电费未计入。"],
      "price_version": "docs-example",
      "cost_estimates": [
        {"tier":"code","input_price_per_1m":1,"output_price_per_1m":3,"cost_cny":0.003801},
        {"tier":"reasoning","input_price_per_1m":2,"output_price_per_1m":8,"cost_cny":0.008626},
        {"tier":"long_context","input_price_per_1m":1,"output_price_per_1m":4,"cost_cny":0.004313},
        {"tier":"light","input_price_per_1m":0.15,"output_price_per_1m":0.6,"cost_cny":0.00064695}
      ]
    }
  }
}
```

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 400 | `40001` | 非法场景、prompt超长、非法规划预算、规划与执行模式冲突，或执行时没有可记账课题 |
| 401 | `40101` | 未登录 |
| 403 | `40301` | 课题标识冲突或不在授权范围 |
| 503 | `50301` | 执行模式的主备模型不可用；纯离线规划不发模型请求 |

### 5. 模型调度优化的具体策略

当前采用**可解释的规则路由 + 按需检索与章节缓存 + 有边界的主备切换**；没有训练路由模型，也没有根据反馈自动学习或执行多档质量竞赛。离线规划的策略版本为 `rules-v2`。

**通道分工**：

| 通道 | 适合任务 | 典型特征（括号为权重） |
| --- | --- | --- |
| `light` | 分类、标签、改写、检索词 | 分类(3)、检索词(4)、关键词(3)、rewrite(3) |
| `long_context` | 要点提取、多篇实验条件对比 | 要点(4)、实验条件(3)、阶段报告(5)、summarize(4) |
| `reasoning` | 异常归因、可行性、实验设计 | 归因(4)、为什么(3)、可行性(4)、实验设计(4) |
| `code` | 脚本、统计检验、绘图与调试 | 代码(4)、python(4)、统计检验(4)、绘图脚本(5) |

**规则按以下顺序执行**，命中前置规则后不会再用后续规则覆盖：

1. **人工指定**：真实问答 `/qa/stream` 可用 `model_tier_override` 覆盖自动分类；离线 `/router/simulate` 没有该字段，按下列规则分析。
2. **显式前缀**：`[code]` / `代码：` / `脚本：`，`[reasoning]` / `归因：` / `评估：`，`[long]` / `对比：` / `要点：`，`[light]` / `分类：` / `改写：` 等前缀直接选通道，`matched_by="prefix"`，对应分数100。完整前缀表见 `classifier.go`。
3. **排除部分否定意图**：移除“不要生成代码”“不需要代码”“不写代码”“不用写代码”“不要代码”五种固定短语后再匹配特征；不是通用语义否定理解。显式前缀先于这一步，矛盾输入应人工复核。
4. **代码产物优先**：文本同时包含代码产物词（代码、脚本、python、sql、code、script）和生成/修复动作词（生成、编写、修复、调试、帮我写、写一个、write、generate、fix、debug）时直接推荐 `code`，`matched_by="intent"`，防止“写绘图代码并对比实验”被“对比”带到长文通道。
5. **加权特征评分**：每个命中的特征按表中权重累加，每项只加一次，重叠特征可同时命中；英文按词边界匹配，避免 `show` 误命中 `how`，中文按子串匹配。普通评分阶段的问题文本超过500个 Unicode 字符时，`long_context` 加4分；这不是资料 Token 长度判断。
6. **稳定选择与歧义提示**：取最高分；正分并列按 `code > reasoning > long_context > light` 选择。全部无特征则回落 `light`、`matched_by="default"` 且 `ambiguous=true`；最高与次高均为正且差不超过2分时也标记歧义。前缀与明确代码意图分支不会进行该分差判断。

分数表示规则命中程度，不是正确率或置信概率。`ambiguous=true` 只提示复核，当前不会自动改走推理模型、并发调用多个模型或向用户追问。四档实际模型名与主备端点取部署配置；四档映射到同一个端点/模型时会给出警告，不能据此宣称已取得多模型降本收益。

**完整规则表（与当前代码逐项一致）**：

以下列出全部前缀与关键词权重，供队友直接对照实现，不以“典型特征”代替完整策略。修改代码规则时需同步此表。

| 通道 | 全部显式前缀 |
| --- | --- |
| `code` | `[code]`、`代码:`、`代码：`、`脚本:`、`脚本：`、`统计检验:`、`统计检验：` |
| `reasoning` | `[reasoning]`、`归因:`、`归因：`、`评估:`、`评估：`、`推理:`、`推理：` |
| `long_context` | `[long]`、`[long_context]`、`要点:`、`要点：`、`对比:`、`对比：`、`报告:`、`报告：`、`综述:`、`综述：` |
| `light` | `[light]`、`分类:`、`分类：`、`标签:`、`标签：`、`改写:`、`改写：` |

| 通道 | 全部关键词（括号为权重） |
| --- | --- |
| `code` | code(4)、script(4)、traceback(4)、代码(4)、脚本(4)、python(4)、matplotlib(4)、seaborn(4)、统计检验(4)、显著性检验(4)、t检验(4)、p值(3)、卡方(3)、wilcoxon(4)、绘图(3)、画图(3)、debug(4)、报错(3)、sql(3)、bash(3)、正则(3)、数据清洗(3)、绘图脚本(5) |
| `reasoning` | causal(4)、feasibility(4)、hypothesis(3)、归因(4)、推理(4)、为什么(3)、原因(3)、异常(3)、掉点(4)、下降(2)、选题评估(5)、可行性(4)、实验设计(4)、消融(4)、单变量(4)、对照方案(4)、多跳(4)、权衡(3)、瓶颈(3)、如何优化(3)、怎么改进(3)、延迟控制(3)、how(1)、why(3) |
| `long_context` | summarize(4)、compare(3)、extract(3)、review(3)、周报(3)、月报(3)、对比(3)、比较(3)、综述(4)、全文(4)、多篇(4)、要点(4)、阶段报告(5)、汇报要点(4)、总结全文(4)、章节(3)、实验条件(3)、局限性(3)、控制变量(3)、报告草稿(4) |
| `light` | classify(3)、rewrite(3)、translate(3)、keywords(3)、分类(3)、标签(3)、打标(3)、改写(3)、检索词(4)、扩写(3)、翻译(3)、润色(3)、关键词(3)、格式化(3)、标题(2) |

评分计算示例：“分析异常原因并对比实验条件”命中推理的异常(3)+原因(3)=6，长文的对比(3)+实验条件(3)=6；其他通道为0。最高正分并列，选reasoning；次高也是6，差0不超过2，故ambiguous=true。系统不会因此再调用模型打分。

输入预处理为去首尾空白并转小写，前缀只匹配字符串开头。英文词边界将ASCII字母、数字和下划线视为词内字符；中文关键词按子串匹配。一个特征重复出现不重复加分，但“脚本”与“绘图脚本”等重叠特征可各自计分。明确代码产物的intent分支在问题长度加分前返回，不能把后续长度加分再次算入其scores。

**可复核的路由例子**：

| 输入 | 结果 | 原因 |
| --- | --- | --- |
| `编写 Python 代码对比实验条件并分析异常原因` | `code`，`intent` | 明确要求生成代码产物 |
| `只解释为什么失败，不写代码` | `reasoning`，`features` | 去掉固定否定短语后，“为什么”命中推理 |
| `分析异常原因并对比实验条件` | `reasoning`，`ambiguous=true` | 推理与长文均6分，按固定优先级选推理并提示复核 |
| `Show the showcase` | `light`，`default`，`ambiguous=true` | 英文词边界避免误判，无有效特征则默认轻量 |

**真实执行链路中的配套优化**：实际课题问答先校验资料归属，按问题检索相关证据；内存LRU与数据库章节缓存校验论文ready状态、索引版本与TTL。缓存保存的是资料摘要/片段，命中后后续模型请求仍可能包含这些文本，不能直接当成供应商折扣缓存或免Token。流式主通道仅在首个正文delta前遇到临时故障时切备用一次；正文开始后失败保留已生成内容并结束，避免拼接两个模型的答案。主备每次尝试单独记录用量与费用。

离线 `planning` 只检查预计预算，超限给“检索、去重、减少无关内容”的建议；当前不会实际裁剪资料或调用摘要模型。答案质量、真实时延、引用核验结果与实际省费均留待团队整合后验证。

---

## 8. 查询三口径调度成本指标看板

- **接口**：`GET /api/v1/router/metrics`
- **权限**：`aggregate`（按登录身份严格隔离聚合范围）：
  - 指定 `project_id`（或 `X-Project-ID`）：非管理员必须为该课题成员，否则 `403/40301`；
  - 省略 `project_id`：`student` 仅聚合本人课题、`mentor` 仅聚合所指导课题、`admin` 聚合全局。
- **Content-Type**：`application/json`
- **幂等性**：是（只读聚合查询）

### 1. 请求参数

**Query 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| query | `project_id` | string | 否 | 非空时须在授权范围内 | 指定单课题过滤；若同时传 `X-Project-ID` 须一致 |
| query | `range` | string | 否 | 枚举：`7d` / `30d` / `90d` / `all`，默认 `30d` | 统计时间窗口（对关联 `qa_messages` 的调用按 `started_at` 过滤） |

### 2. 业务规则与副作用

- **严格三口径分离，绝不混算**：
  1. **实测（`measured`）**：仅统计 `is_mock = FALSE AND usage_source = 'provider'` 且 `tokens_in / tokens_out / cost_cny` 完整的真实调用，接口与前端看板均保留 4 位小数（`¥0.0000`）以直观反映单次轻量调用费用变化；
  2. **理论估算（`theoretical_baseline`）**：对每一笔具备完整用量的真实调用尝试，使用同一输入/输出Token数，按查询时当前 `reasoning.primary` 配置费率折算参考基线，计算 `theoretical_saving_pct`；没有重新运行推理模型，也没有模拟取消缓存后的输入；
  3. **Mock（`mock_calls`）**：`is_mock = TRUE` 的调用单独计数，**绝不计入 `measured_calls` 与 `measured_cost_cny`**。
- **缺用量透明披露**：非Mock且不满足完整用量条件的尝试（包括 `usage_source != 'provider'` 或任一Token/费用字段为空）计入 `unknown_usage_calls`，由前端展示“部分调用缺少用量，合计费用不完整”告警横幅，**不进行估算补数**。

### 3. 响应字段（`data`）

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `scope_label` | string | 否 | 当前统计口径范围说明（如 `全局统计（全部课题）` / `本人课题统计（2 个课题）`） |
| `measured_cost_cny` | number | 否 | 完整供应商用量对应的历史配置费率折算合计（元，4位小数），不是供应商实际账单 |
| `measured_calls` | integer | 否 | 具备完整供应商用量的非Mock调用尝试数；主备分别计数，不等于用户提问数 |
| `theoretical_baseline_cost_cny` | number | 否 | 同一批历史Token按查询时当前推理主通道费率折算的参考基线（元） |
| `theoretical_saving_pct` | number | 否 | 历史折算合计与上述参考基线的费率折算差异（%）；不是实测降本率 |
| `mock_calls` | integer | 否 | Mock 模拟调用总次数 |
| `unknown_usage_calls` | integer | 否 | 缺少完整用量或费用字段的非Mock调用尝试数 |
| `light_task_share_pct` | integer | 否 | 轻量任务占比（有实测时取实测占比，否则为预估值 `40`） |
| `price_gap_label` | string | 否 | 轻量与推理主通道配置费率差距；不是自动抓取的公开报价 |
| `tiers` | `RouterTierMetric[]` | 否 | 固定按 `light` / `long_context` / `reasoning` / `code` 顺序返回的四档明细 |

### 4. 请求与响应示例

**请求**
```bash
curl -X GET "{{BASE_URL}}/api/v1/router/metrics?range=30d" \
  -H "Authorization: Bearer <JWT_TOKEN>"
```

**成功响应（HTTP `200`）**
```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": {
    "scope_label": "本人课题统计（2 个课题）",
    "measured_cost_cny": 0.0006,
    "measured_calls": 1,
    "theoretical_baseline_cost_cny": 0.012,
    "theoretical_saving_pct": 95,
    "mock_calls": 1,
    "unknown_usage_calls": 1,
    "light_task_share_pct": 100,
    "price_gap_label": "1 : 13~27",
    "tiers": [
      {
        "tier": "light",
        "tier_name": "轻量快速模型",
        "scene_desc": "文献分类、标签提取、检索改写",
        "estimated_share_pct": 100,
        "primary_model": "qwen-turbo",
        "backup_model": "deepseek-chat",
        "price_ratio": "约 1/22（相对推理基准）",
        "saving_strategy": "短文本直接结构化处理",
        "measured_calls": 1,
        "measured_cost_cny": 0.0006
      }
    ]
  }
}
```

**典型错误**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 400 | `40001` | `range` 参数不在 `7d / 30d / 90d / all` 中 |
| 403 | `40301` | `project_id` 与 `X-Project-ID` 冲突，或非管理员查询了未授权课题 |

### 5. 费用如何估算：调用前规划、调用后折算与历史参考基线

三个概念分开使用；页面只提供简略结果，下面的公式供接口联调和技术核对。

| 内容 | 数据从哪里来 | 如何获得 | 是否产生模型调用 |
| --- | --- | --- | --- |
| 调用前的简略估算 | 任务样例、人工规划Token、当前主通道费率 | `POST /router/simulate`，传 `planning`；前端自行乘预计次数 | 否 |
| 历史用量费用 | 供应商usage与该次尝试的配置费率，结果保存为日志 `cost_cny` | `GET /router/metrics` 的 `measured_cost_cny` | 查询本身不调用 |
| 同Token推理参考基线 | 上述完整日志的相同Token数，查询时当前推理主通道费率 | `theoretical_baseline_cost_cny` | 否 |
| Mock与未知用量 | 运行模式标记、usage是否完整 | `mock_calls`、`unknown_usage_calls` | Mock不访问真实供应商；未知用量不能视为零费用 |

#### 5.1 调用前：按预计Token和配置费率粗估

`EstimatePromptTokens` 按Unicode字符统计：汉字计1，其余字符（含英文、标点、空格）每4个向上取整计1。

```text
Q = 汉字数 + ceil(其他字符数 / 4)
预计输入 I = Q + planning.context_tokens + 256
预计输出 O = planning.output_tokens
输入预算 B = planning.context_window - O - 256
over_budget = (I > B)

单次参考费用 C = (I × 输入单价 Pin + O × 输出单价 Pout) / 1,000,000
预计总费用 = C × 预计调用次数 N
```

输入侧的256表示固定提示词开销估计，预算侧的256是另外预留的安全空间。二者均为当前规划常量，不是从实际系统提示词或模型容量测出来的。`I=B` 不算超限，超限也按未裁剪前的 `I` 折算费用；不自动压到预算上限。

费率单位固定为**元/百万Token**，分别读取每档主通道 `input_price_per_1m` 和 `output_price_per_1m`；不按字符直接计费，也不使用输入输出单价的简单平均值。`analysis.price_version` 来自 `llm_router.price_version` / `PRICE_VERSION`，用于标识本次配置口径，不代表系统自动查到了供应商最新价。四档估算使用同一组 `I/O`，只更换主通道单价；没有预测各模型实际会生成多少Token。

第7节例子中，“分类：整理文献标签”含8个汉字和1个标点，所以 `Q=9`，`I=9+2000+256=2265`，`O=512`，`B=8192-512-256=7424`。

```text
轻量单次 = (2265 × 0.15 + 512 × 0.60) / 1,000,000 = 0.00064695 元
100次 = 0.00064695 × 100 = 0.064695 元
页面按4位小数显示：约 ¥0.0647
```

前端“成本测算”页的简略估算固定使用典型资料2000、输出512、窗口8192，只让用户选择**任务类型与调用次数**（1～1000000的整数，默认100）。任务类型对应的样例文本也计入 `Q`，因此输入并非恰好2000。后端返回单次四档费用，前端按 `active_tier` 查找结果再乘 `N`；接口没有 `count` / `total_cost_cny` 字段，不会记录这次预算。不要依赖数组下标选通道。

调用流程页则使用资料0、输出512、窗口8192，只展示推荐通道和理由；费用估算仍位于成本测算页。

#### 5.2 调用后：按供应商用量逐次折算

```text
某次尝试费用 = (实际输入Token × 该主/备端点输入单价
               + 实际输出Token × 该主/备端点输出单价) / 1,000,000
历史费用合计 = sum(完整非Mock尝试日志中已保存的 cost_cny)
```

`model_call_logs` 保存 `call_id`、`attempt_no`、`is_fallback`、`model_tier`、`provider_used`、`model_name`、`price_version`、`usage_source`、Token及费用。主通道失败后切备用可能留下两条日志；有完整供应商用量的失败尝试也会计入，统计次数不是“成功回答数”。问答终态仅在所有尝试均有完整用量且非Mock时返回完整合计；任一次缺用量，`cost_complete=false`，不会用调用前的估算补齐。

`/router/metrics` 中的历史费用按存储结果求和，不会因后来更改费率而重算原记录；Mock单独计数，非Mock缺完整字段计入未知用量。总计和分档金额在聚合后保留4位小数，小额调用显示 `0.0000` 不等于原始日志费用为零。

此处“实测”只表示Token来自供应商；价格仍来自配置。供应商折扣、缓存分档收费、最低计费单位、汇率或套餐规则没有在当前二单价公式中单独建模。本地Ollama等运行的参考费率也不代表API支出，未计算显存、硬件折旧和电费。

#### 5.3 历史同Token参考基线与比例

```text
参考基线 R = sum((同一笔历史输入Token × 当前推理主通道输入单价
                + 同一笔历史输出Token × 当前推理主通道输出单价) / 1,000,000)
折算差异百分比 = (R - 历史费用合计) / R × 100%
```

`R>0` 时按上述公式计算并保留1位小数；`R=0` 时当前接口返回0，不能解读为已验证无节省。负值表示历史折算费用高于该参考基线。公式使用原始聚合值，不用界面已四舍五入金额反推。

这只是“相同Token、换成推理费率”的比较：没有重新跑推理模型，没有去除现有缓存，没有控制答案质量，也没有测出真实的多模型降本率。基线使用查询时当前推理费率，历史费用使用调用时保存值，跨价格版本比较还会混入费率变动；不能据此声称缓存节省了多少Token。

#### 5.4 联调核对与当前边界

- 模型配置需分别核对四档主备的供应商、模型名、费率与 `price_version`；不要把本地参考价当最新公开报价。规划只算主通道，不包含备通道触发概率或两次尝试的费用上界。
- `analysis.cost_estimates` 当前按 `code/reasoning/long_context/light` 返回，历史指标 `tiers` 按 `light/long_context/reasoning/code` 返回；消费方均应按 `tier` 匹配。
- `price_ratio_label` 按推理与当前通道的“输入价+输出价”比值取整；`price_gap_label` 比较输入、输出单价倍率。它们只是展示标签，与某个实际输入/输出比例下的单次费用不同；费率缺失时标签可能回退到默认文案，不是计费依据。
- 时间过滤对关联问答消息按 `started_at` 生效；没有 `message_id` 的调度演练等日志目前不会被该时间条件排除，因此 `range=30d` 不是所有场景统一的严格30天窗口。
- 离线验证覆盖意图优先级、否定短语、英文词边界、歧义、预算边界、费用公式，以及不调用模型/不写账单。见 `internal/router/planner_test.go`、`internal/handler/router_planning_test.go` 和 `frontend/e2e/router-planning.spec.ts`；真实质量、延迟和降本测试在团队整合后进行。

#### 5.5 主备尝试、缺失用量与超预算的完整计算例子

以下费率与用量均为演示值，不是新增的真实模型测试结果；费率单位仍为元/百万Token。

**例一：主通道失败但返回完整usage，备用成功也返回完整usage。** 假设主通道输入/输出1000/0，费率0.15/0.60；备用输入/输出2000/500，费率2/8。主通道即使失败，已报告用量也必须折算：

```text
主通道费用 = (1000 × 0.15 + 0 × 0.60) / 1,000,000 = 0.00015 元
备用费用 = (2000 × 2 + 500 × 8) / 1,000,000 = 0.008 元
本轮费用 = 0.00015 + 0.008 = 0.00815 元
本轮输入Token = 1000 + 2000 = 3000
本轮输出Token = 0 + 500 = 500
```

两次尝试均非Mock且有完整用量时，本轮 `cost_complete=true`，终态返回合计费用0.00815。历史看板 `measured_calls` 增加2，不是1；本轮金额聚合展示到4位小数约为0.0082。不会只按最后成功的备用模型计算整轮费用。

**例二：主通道usage缺失，备用成功有完整usage。** 仍沿用上述备用费用0.008元。历史看板只将备用计入 `measured_calls` 与 `measured_cost_cny`，同时 `unknown_usage_calls` 增加1；问答本轮 `cost_complete=false`，`cost_cny/tokens_in/tokens_out`为null。不能将0.008元表述为完整账单，也不能用规划费用0.00064695元补齐未知的主通道费用。完整历史用量的参考基线也只对已纳入的备用日志折算。

**例三：资料预算超限。** 第7节同一问题的 `Q=9`，若将资料Token从2000改为20000，输出512与窗口8192不变，则：

```text
I = 9 + 20000 + 256 = 20265
B = 8192 - 512 - 256 = 7424
I > B，因此 over_budget=true
轻量参考费用 = (20265 × 0.15 + 512 × 0.60) / 1,000,000 = 0.00334695 元
```

接口仍返回200及超预算建议；不会把输入自动截为7424，不会创建摘要任务，也不会验证该模型实际上能否容纳20265输入Token。这笔预算分析不增加任何真实调用次数或日志费用。

**例四：历史同Token费率比较。** 假设恰有一条完整历史日志，其输入/输出为2265/512，保存的轻量费用0.00064695元；查询时当前推理费率为2/8，则参考基线为0.008626元，折算差异 `(0.008626-0.00064695)/0.008626×100%=92.5%`。该数字仅说明这组Token下两套费率的算术差异，不能写成“经过实测模型调度节省92.5%”，也不代表这两个模型给出了同等质量的答案。

**实现定位**（均为仓库相对路径）：

| 文件 | 核对内容 |
| --- | --- |
| `backend-go/internal/router/classifier.go` | `ClassifyDetailed`：优先级、权重、英文词边界与歧义 |
| `backend-go/internal/router/planner.go` | `PlanInput.Normalize`、`EstimatePromptTokens`、`PlanSimulation`：预算与调用前估算 |
| `backend-go/internal/router/engine.go` | `ComputeCost`、`DispatchStream`、`PersistAttemptLogs`：主备尝试与日志费用 |
| `backend-go/internal/handler/model_router.go` | `simulateRouter`、`routerMetrics`：接口校验、权限范围及历史聚合 |
| `frontend/src/features/model-router/QuickCostEstimate.tsx` | 典型用量、单次费用乘调用次数及四位小数展示 |

---

## 9. 删除不需要的推荐条目

- **接口**：`DELETE /api/v1/projects/:id/recommendations/:rid`
- **权限**：`student`（当前课题归属学生）
- **Content-Type**：响应 `application/json`
- **幂等性**：重复删除已移除条目返回 `404/40401`。

### 1. 请求参数

**Path 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | `id` | string | 是 | 非空 | 课题 ID |
| path | `rid` | string | 是 | 非空 | 推荐条目 ID（须属于当前课题） |

### 2. 业务规则与副作用

- 校验 `rid` 归属当前 `project_id`，否则返回 `404/40401`。
- 复用 `AdoptGate` 防并发竞态：若该条目正在执行并发采纳下游创建，返回 `409/40901`。
- 仅从 `recommendations` 表删除该推荐卡片本身，**不会删除已采纳落地到 `papers` 或 `plan_stages` 中的文献/任务**；同时在进程内记录该课题已删除标题，避免点击「发现更多真实资源」时立刻重复推回刚删掉的条目。

### 3. 响应字段（`data`）

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `id` | string | 否 | 已删除的推荐条目 ID |
| `deleted` | boolean | 否 | 固定返回 `true` |

### 4. 请求与响应示例

**请求**
```bash
curl -X DELETE "{{BASE_URL}}/api/v1/projects/<project_id>/recommendations/<rec_id>" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "X-Project-ID: <project_id>"
```

**成功响应（HTTP `200`）**
```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": {
    "id": "<rec_id>",
    "deleted": true
  }
}
```

**典型错误**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 403 | `40301` | 课题标识冲突或非本课题成员 |
| 404 | `40401` | 推荐条目不存在或不属于当前课题 |
| 409 | `40901` | 该推荐条目正在并发采纳处理中 |

---

## 10. 归档或恢复会话

- **接口**：`PATCH /api/v1/projects/:id/qa/sessions/:sid`
- **权限**：`student`（当前课题归属学生；路径id与 `X-Project-ID` 同时提供时必须一致，公共错误见下表）。
- **Content-Type**：请求 `application/json`；响应 `application/json`。
- **幂等性**：状态操作幂等。重复设置同一archived值不新建会话或消息；每次成功仍会刷新updated_at。无需client_request_id。

### 1. 请求参数

**Path / Query 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | id | string | 是 | 非空；当前已鉴权课题ID | 课题归属与权限范围 |
| path | sid | string | 是 | 非空 | 会话ID；须属于当前课题且未删除 |

本接口没有Query参数。

**Body 参数**

| 字段名 | 类型 | 必填 | 校验规则 / 枚举 | 说明 |
| --- | --- | --- | --- | --- |
| archived | boolean | 是 | true / false；无默认值，不接受null | true归档，false恢复 |

### 2. 业务规则与副作用

更新当前课题未删除会话的 `archived` 与 `updated_at`，保留全部消息。`archived=true` 时从活动列表移到归档列表，可读取历史但不能续聊；`false` 恢复后可继续提问。不存在、跨课题或已逻辑删除的sid均返回404。

### 3. 响应字段（`data`）

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| id | string | 否 | 会话ID |
| archived | boolean | 否 | 操作后的归档状态 |

### 4. 请求与响应示例

**请求**

```bash
curl -X PATCH "{{BASE_URL}}/api/v1/projects/<project_id>/qa/sessions/<session_id>" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "X-Project-ID: <project_id>" \
  -H "Content-Type: application/json" \
  -d '{"archived":true}'
```

**成功响应（HTTP `200`）**

```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": {
    "id": "<session_id>",
    "archived": true
  }
}
```

**典型错误**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 401 | 40101 | 未登录或JWT无效，引用公共鉴权规则 |
| 403 | 40301 / 40302 | 课题标识冲突、无该课题访问权限或角色越权，引用公共鉴权规则 |
| 400 | 40001 | JSON非法、缺少archived、archived为null或非boolean |
| 404 | 40401 | 会话不存在、不属当前课题或已逻辑删除 |
| 500 | 50001 | 更新会话失败 |

---

## 11. 逻辑删除会话

- **接口**：`DELETE /api/v1/projects/:id/qa/sessions/:sid`
- **权限**：`student`（当前课题归属学生；路径id与 `X-Project-ID` 同时提供时必须一致，公共错误见下表）。
- **Content-Type**：响应 `application/json`；本接口无请求体，不要求请求Content-Type。
- **幂等性**：删除结果幂等，响应不保证相同：首次成功200，重复删除同一会话返回404/40401；最终状态始终为已删除。

### 1. 请求参数

**Path / Query 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | id | string | 是 | 非空；当前已鉴权课题ID | 课题归属与权限范围 |
| path | sid | string | 是 | 非空 | 会话ID；须属于当前课题且未删除 |

本接口没有Query参数。

**Body 参数**

无；不提交请求体。

### 2. 业务规则与副作用

仅写 `qa_sessions.deleted_at`，不物理删除会话或 `qa_messages`。删除后不能在活动或归档列表中看到该会话，也不能读取、恢复、续聊、重放或转存其回答。直接从科研规划入口导入已删除会话的消息同样被拒绝。不存在、跨课题或已经删除时返回404。

### 3. 响应字段（`data`）

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| id | string | 否 | 会话ID |
| deleted | boolean | 否 | 本次成功固定为true，表示逻辑删除 |

### 4. 请求与响应示例

**请求**

```bash
curl -X DELETE "{{BASE_URL}}/api/v1/projects/<project_id>/qa/sessions/<session_id>" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "X-Project-ID: <project_id>"
```

**成功响应（HTTP `200`）**

```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": {
    "id": "<session_id>",
    "deleted": true
  }
}
```

**典型错误**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 401 | 40101 | 未登录或JWT无效，引用公共鉴权规则 |
| 403 | 40301 / 40302 | 课题标识冲突、无该课题访问权限或角色越权，引用公共鉴权规则 |
| 404 | 40401 | 会话不存在、不属当前课题或已逻辑删除 |
| 500 | 50001 | 写入逻辑删除标记失败 |

---

## 12. 查询收藏栏

- **接口**：`GET /api/v1/projects/:id/favorites`
- **权限**：`student`（当前课题归属学生；路径id与 `X-Project-ID` 同时提供时必须一致，公共错误见下表）。
- **Content-Type**：响应 `application/json`；本接口无请求体，不要求请求Content-Type。
- **幂等性**：是，只读；重复查询不创建收藏、文献或任务。

### 1. 请求参数

**Path / Query 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | id | string | 是 | 非空；当前已鉴权课题ID | 课题归属与权限范围 |

本接口没有Query参数。

**Body 参数**

无；不提交请求体。

### 2. 业务规则与副作用

读取当前课题的收藏快照，按 `created_at DESC, id` 返回，与推荐可见列表独立。刷新推荐或移除推荐不会丢失既有收藏；无收藏时返回空数组。接口无分页参数；不查询其他课题记录。

### 3. 响应字段（`data`）

`data`为 `RecommendationItem[]`；对象字段统一见文末共享模型，不重复定义。每条 `favorited=true`，`id`沿用原推荐ID。空收藏返回 `[]`。

### 4. 请求与响应示例

**请求**

```bash
curl -X GET "{{BASE_URL}}/api/v1/projects/<project_id>/favorites" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "X-Project-ID: <project_id>"
```

**成功响应（HTTP `200`）**

以下示例为暂无收藏；有收藏时每条结构见 `RecommendationItem`。

```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": []
}
```

**典型错误**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 401 | 40101 | 未登录或JWT无效，引用公共鉴权规则 |
| 403 | 40301 / 40302 | 课题标识冲突、无该课题访问权限或角色越权，引用公共鉴权规则 |
| 500 | 50001 | 读取收藏快照或反序列化失败 |

---

## 13. 收藏推荐

- **接口**：`POST /api/v1/projects/:id/recommendations/:rid/favorite`
- **权限**：`student`（当前课题归属学生；路径id与 `X-Project-ID` 同时提供时必须一致，公共错误见下表）。
- **Content-Type**：响应 `application/json`；本接口无请求体，不要求请求Content-Type。
- **幂等性**：收藏写入幂等。使用推荐ID作为收藏记录ID，冲突时不重复插入；重复操作不新增第二条快照，也不覆盖已保存快照。

### 1. 请求参数

**Path / Query 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | id | string | 是 | 非空；当前已鉴权课题ID | 课题归属与权限范围 |
| path | rid | string | 是 | 非空 | 本课题已有推荐条目ID，不要求当前仍在可见推荐流中 |

本接口没有Query参数。

**Body 参数**

无；不提交请求体。

### 2. 业务规则与副作用

先校验推荐属于当前课题，再将完整内容快照存入 `recommendation_favorites`。不下载论文、不创建文献或排期任务，不修改旧 `adopted` 状态。前端成功后原地更新“已收藏”，保留搜索和频道条件，不自动进入收藏栏；用户通过收藏入口自行查看。推荐不存在或属于其他课题返回404。

### 3. 响应字段（`data`）

`data`为单个 `RecommendationItem`，完整字段见共享模型；响应 `favorited=true`，收藏ID沿用推荐ID。重复收藏返回本次处理时读取的推荐视图，既有收藏快照保持不变，因此视图与最初保存快照可能存在差异。

### 4. 请求与响应示例

**请求**

```bash
curl -X POST "{{BASE_URL}}/api/v1/projects/<project_id>/recommendations/<recommendation_id>/favorite" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "X-Project-ID: <project_id>"
```

**成功响应（HTTP `200`）**

以下字段为结构示例，资源摘要与推荐理由为占位；兼容字段 `action_label` 保留旧采纳文案，当前页面实际按钮为“收藏/已收藏”。

```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": {
    "id": "<recommendation_id>",
    "project_id": "<project_id>",
    "rec_type": "skill",
    "title": "Matplotlib Tutorials",
    "source_venue": "Matplotlib Official Docs",
    "pub_date": "<publication_date>",
    "source_url": "https://matplotlib.org/stable/tutorials/index.html",
    "summary": "<resource_summary>",
    "domain_label": "科研绘图教程",
    "is_cross_domain": false,
    "tags": [
      "Python",
      "科研绘图"
    ],
    "content_kind": "tutorial",
    "reason": "<recommendation_reason>",
    "target_task": "E02",
    "adopt_target": "schedule",
    "action_label": "加入排期任务",
    "adopted": false,
    "favorited": true
  }
}
```

**典型错误**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 401 | 40101 | 未登录或JWT无效，引用公共鉴权规则 |
| 403 | 40301 / 40302 | 课题标识冲突、无该课题访问权限或角色越权，引用公共鉴权规则 |
| 404 | 40401 | 推荐不存在或不属于当前课题 |
| 500 | 50001 | 读取推荐、序列化或写入收藏快照失败 |

---

## 14. 取消收藏

- **接口**：`DELETE /api/v1/projects/:id/favorites/:fid`
- **权限**：`student`（当前课题归属学生；路径id与 `X-Project-ID` 同时提供时必须一致，公共错误见下表）。
- **Content-Type**：响应 `application/json`；本接口无请求体，不要求请求Content-Type。
- **幂等性**：是；重复取消、未收藏或当前课题无该ID都返回200和removed=true，不创建新记录。

### 1. 请求参数

**Path / Query 参数**

| 位置 | 参数名 | 类型 | 必填 | 校验规则 / 默认值 | 说明 |
| --- | --- | --- | --- | --- | --- |
| path | id | string | 是 | 非空；当前已鉴权课题ID | 课题归属与权限范围 |
| path | fid | string | 是 | 非空 | 收藏条目ID，沿用原推荐ID |

本接口没有Query参数。

**Body 参数**

无；不提交请求体。

### 2. 业务规则与副作用

仅按当前 `project_id` 与 `fid` 删除收藏快照，不删除推荐、论文或排期任务，也不影响其他课题的收藏。`removed=true`表示取消操作已处理，不表示数据库本次一定删除了1行。此处删除收藏快照，与会话接口仅做逻辑删除的规则分别适用。

### 3. 响应字段（`data`）

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| id | string | 否 | 本次取消的收藏ID |
| removed | boolean | 否 | 成功处理固定为true，无匹配行也返回true |

### 4. 请求与响应示例

**请求**

```bash
curl -X DELETE "{{BASE_URL}}/api/v1/projects/<project_id>/favorites/<favorite_id>" \
  -H "Authorization: Bearer <JWT_TOKEN>" \
  -H "X-Project-ID: <project_id>"
```

**成功响应（HTTP `200`）**

```json
{
  "code": 0,
  "message": "ok",
  "trace_id": "<trace_id>",
  "data": {
    "id": "<favorite_id>",
    "removed": true
  }
}
```

**典型错误**

| HTTP | 业务 `code` | 触发条件 |
| --- | --- | --- |
| 401 | 40101 | 未登录或JWT无效，引用公共鉴权规则 |
| 403 | 40301 / 40302 | 课题标识冲突、无该课题访问权限或角色越权，引用公共鉴权规则 |
| 500 | 50001 | 删除收藏快照失败 |

注意：当前课题无此收藏是幂等成功，不返回404。

---

## 共享模型与枚举（按需复用）

### 核心枚举

| 枚举名 | 允许值 | 说明 |
| --- | --- | --- |
| `ModelTier` | `light` / `long_context` / `reasoning` / `code` | 四档任务模型通道 |
| `QaDoneStatus` | `completed` / `failed` / `cancelled` | 问答消息终态（流式进行中库内为 `running`） |
| `TraceStepStatus` | `running` / `done` / `fallback` | 问答步骤进度灯状态 |
| `RecommendationType` | `frontier` / `similar` / `skill` | 前沿方法 / 相近研究 / 实验技能 |

### `CitationRef`

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `kind` | string | 否 | 枚举：`paper` / `experiment` / `note` |
| `target_id` | string | 否 | 目标论文、实验版本或笔记 ID |
| `label` | string | 否 | 展示标签（如 `论文A p.4`、`实验 E02 v2.1`） |
| `page_no` | integer | 是 | 论文页码（仅 `paper`） |
| `version_tag` | string | 是 | 实验版本号（仅 `experiment`） |
| `excerpt` | string | 否 | 原文摘录或待核实提示 |
| `verified` | boolean | 否 | `true` 已核验通过；`false` 待核实或来源已移除 |
| `source_removed` | boolean | 是 | 原文献已被删除/删除中时为 `true` |

### `QaTraceEvent`

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `session_id` / `message_id` | string | 是 | 当前实现从首个trace起返回的会话/助手消息标识；客户端兼容旧版本缺失字段 |
| `step` | integer | 否 | 界面四步进度编号（`1..4`） |
| `name` | string | 否 | 步骤名：`任务识别` / `课题检索` / `模型分析` / `来源核对` |
| `status` | string | 否 | `TraceStepStatus` |
| `detail` | string | 否 | 步骤详情说明 |
| `cache_hit` | boolean | 是 | 是否命中章节/摘录缓存 |
| `model_tier` | string | 是 | 本轮通道（`ModelTier`） |
| `latency_ms` | integer | 是 | 本步耗时（毫秒） |

### `QaMessage`

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `id` / `message_id` | string | 否 | 消息唯一 ID |
| `session_id` | string | 否 | 所属会话 ID |
| `client_request_id` | string | 否 | 客户端幂等请求号 |
| `role` | string | 否 | `user` / `assistant` |
| `status` | string | 否 | `running` / `completed` / `failed` / `cancelled` |
| `content` | string | 否 | 提问文本或 Markdown 回答（含内联引用锚点） |
| `citations` | `CitationRef[]` | 否 | 核验后的引用列表 |
| `trace` | `QaTraceEvent[]` | 否 | 去重后的 1..4 步调用轨迹 |
| `model_tier` | string | 否 | 模型通道（`ModelTier`） |
| `latency_ms` | integer | 否 | 整轮总耗时（毫秒） |
| `tokens_in` / `tokens_out` | integer | 是 | 供应商返回输入/输出 Token（Mock 或缺用量时为 `null`） |
| `cost_cny` | number | 是 | 本轮实测折算费用（元，缺用量或 Mock 时为 `null`） |
| `cost_complete` | boolean | 否 | `false` 时前端展示“费用不完整” |
| `is_mock` | boolean | 否 | 是否为 Mock 模拟模式 |
| `error_message` | string | 否 | 安全的中断原因，正常完成为空串 |
| `created_at` | string | 否 | UTC RFC3339Nano 创建时间戳 |

### `RecommendationItem`

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `id` | string | 否 | 推荐条目 ID |
| `project_id` | string | 否 | 所属课题 ID |
| `rec_type` | string | 否 | `RecommendationType` |
| `title` | string | 否 | 资料或教程标题（严格源自真实推荐池或公开学术库） |
| `source_venue` | string | 否 | 真实出处（如 `arXiv`、`ICLR`、`Nature Methods`、`OpenAlex` 期刊名、`GitHub · ★41.0k`、`Seaborn Official Docs`、`PyTorch Official Tutorials`） |
| `pub_date` | string | 否 | 发表/更新日期（如 `2024-11`） |
| `source_url` | string | 是 | 真实原文或官方教程直达链接（严格 `https://` 真实链接，不编造） |
| `summary` | string | 是 | 基于论文摘要或官方文档提炼的核心内容总结 |
| `domain_label` | string | 是 | 所属学科领域或教程主题标签（如 `自然语言处理 · 信息检索`、`生物医学问答`、`科研绘图教程`） |
| `is_cross_domain` | boolean | 是 | `true` 表示来自不同学科但使用了相同技术或研究相似问题的跨领域借鉴论文 |
| `tags` | string[] | 是 | 主题标签列表（供分享流页面点击过滤） |
| `content_kind` | string | 是 | 分享流内容类型：`paper` / `cross_domain_paper` / `tutorial` |
| `reason` | string | 否 | 结合当前课题任务/痛点/跨领域共通技术的推荐理由 |
| `target_task` | string | 否 | 关联任务编号（如 `E02`、`E03`） |
| `adopt_target` | string | 否 | 默认采纳目标：`literature` / `compare` / `schedule` |
| `action_label` | string | 否 | 兼容旧采纳按钮文案；当前页面固定展示收藏/已收藏 |
| `favorited` | boolean | 否 | 是否已收藏；与旧采纳状态独立 |
| `adopted_paper_id` | string | 是 | 旧采纳流程关联的文献ID |
| `adopted` | boolean | 否 | 是否已采纳 |
| `adopted_at` | string | 是 | 采纳时间戳（UTC RFC3339Nano） |

### `RouterSimulateStep`

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `step_no` | integer | 否 | 内部调度步骤序号（`1..5`） |
| `tag` | string | 否 | 步骤标签（如 `1. 范围限定`） |
| `title` | string | 否 | 步骤标题 |
| `detail` | string | 否 | 步骤执行详情（第 4 步动态读取配置主备模型名） |
| `cache_hit` | boolean | 是 | 普通场景演练为缓存命中示意；传planning时省略，不能当真实命中统计 |
| `selected_tier` | string | 是 | 第 4 步选中通道（`ModelTier`） |

### `RouteAnalysis` 与 `CostEstimate`

| 字段名 | 类型 | 说明 |
| --- | --- | --- |
| `policy_version` | string | 当前 `rules-v2` |
| `matched_by` | string | `prefix` / `intent` / `features` / `default` |
| `matched_hits` | string[] | 选中通道的命中特征；未命中返回 `[]` |
| `scores` | object<string, integer> | 稀疏评分表，可能缺少零分通道；前缀分支只返回所选通道100分 |
| `ambiguous` | boolean | 无特征或普通评分前两名接近，建议人工复核 |
| `estimated_input_tokens` | integer | 任务文本粗估 + 人工资料规划 + 256 |
| `planned_output_tokens` | integer | 归一化后的预计输出 |
| `input_budget_tokens` | integer | 规划窗口 - 预计输出 - 256 |
| `over_budget` | boolean | 预计输入严格大于输入预算 |
| `context_action` | string | 预算内提示或超预算建议；没有实际裁剪操作 |
| `warnings` | string[] | 歧义、同模型映射、主备不独立与费用边界说明 |
| `price_version` | string | 当前配置费率版本 |
| `cost_estimates` | `CostEstimate[]` | 四档主通道使用同一组预计输入/输出的费用 |

每个 `CostEstimate` 含 `tier: ModelTier`、`input_price_per_1m: number`、`output_price_per_1m: number`、`cost_cny: number`；单价为元/百万Token，`cost_cny` 为单次参考元数，接口此处不强制四位小数。

### `RouterTierMetric`

| 字段名 | 类型 | 可空 | 说明 |
| --- | --- | --- | --- |
| `tier` | string | 否 | `ModelTier` |
| `tier_name` | string | 否 | 中文通道名称 |
| `scene_desc` | string | 否 | 适用科研场景说明 |
| `estimated_share_pct` | integer | 否 | 占比百分比（有实测时取实测占比） |
| `primary_model` / `backup_model` | string | 否 | 当前配置的主模型与备用模型名称 |
| `price_ratio` | string | 否 | 相对推理主模型的价格比例 |
| `saving_strategy` | string | 否 | 省费策略说明 |
| `measured_calls` | integer | 否 | 该通道实测调用次数 |
| `measured_cost_cny` | number | 否 | 该通道实测总费用（元） |

---

## 核心技术实现说明（技术报告摘要）

本节汇总成员 5 所负责的「多档模型调度、流式溯源问答、三口径成本核算与真实学术分享推荐」四大核心子系统的工程设计要点，可直接用于项目技术报告与答辩阐述。

### 1. 五步模型调度引擎与流式容错设计

- **四档任务动态分流**：将科研交互划分为 `light`（分类/改写）、`long_context`（长文解析/多篇对比）、`reasoning`（归因分析/可行性评估）与 `code`（统计检验/科研绘图脚本）四档通道。分类器综合显式覆盖、规则前缀、领域关键词权重及问题文本长度自动判档；完整优先级与歧义处理见第7节，避免高频简单任务占用高价推理模型。
- **双级文献章节缓存**：结合进程内 LRU 缓存与数据库 `chapter_caches` 持久化表（按 TTL 失效），缓存命中前强制校验对应论文仍处于 `parse_status="ready"` 且 `index_version` 一致，复用已检索/解析的资料，防止使用已删除或重解析前的陈旧片段；命中并不代表供应商输入Token免费。
- **主备单次切换边界控制**：流式输出阶段严格以「首个 `delta` 字节是否已发出」为切换边界——首包之前主通道超时或失败时自动单次切至备用模型并下发 `trace.status="fallback"`；一旦开始向前端流式吐字后上游中断，则直接收敛为失败终态不再切备，确保输出语义连贯不拼接错乱。
- **供应商解耦适配**：通过标准 OpenAI-Compatible 协议统一封装云端商业模型与本地免费推理服务（支持在配置中指定主备端点与单价版本 `price_version`；当前没有热加载配置接口），每次主/备尝试均以 `(call_id, attempt_no)` 独立记录至 `model_call_logs`。

### 2. 溯源问答的反幻觉核验与事务一致性

- **开流前安检与幂等状态机**：SSE 开流前完成 JWT 身份认证、课题归属校验（越权 `scope` 直接返回 `403/40301`）以及按 `(project_id, client_request_id, role)` 唯一键的幂等占位——同请求号已完成则直接重放历史流，处理中或参数不一致返回 `409/40901`。
- **三类锚点核验与无依据拒答红线**：回答流内联输出 `[[paper:...]]`、`[[exp:...]]`、`[[note:...]]` 锚点，后端按页码边界、实验版本与删除标记逐条核验；同一 `(paper_id, page_no)` 下存在多条检索片段时保留首个通过校验的最高相关度命中，避免低相关片段覆盖高分依据。当本轮可核验依据为 0 条时，通过系统提示词约束与后验核查双端强制拒答「依据不足。」，从机制上抑制编造论文与实验数据。
- **先落库再发终态与资源回收**：所有调用日志、最终复核后的 `citations_json`、`trace_json` 与 `qa_messages` 终态在同一事务提交成功后，才向前端发送 `citations` 与 `done(status="completed")` 帧（并预留 `EvidenceForTx` 事务内最终核验注入点）。客户端断连时立即取消上游模型请求并记 `cancelled`，后台巡检定时回收超过整轮预算仍滞留 `running` 的异常记录。

### 3. 三口径分离的成本核算与权限隔离

- **绝不混算的三口径模型**：
  1. **实测费用**：仅汇总 `is_mock=false` 且供应商返回完整 `usage` 的调用，按模型配置单价 `(tokens_in * input_price + tokens_out * output_price) / 1e6` 按配置费率折算，聚合展示保留4位小数，不等于供应商实际账单；
  2. **同Token费率参考基线**：以同一批完整历史Token按当前 `reasoning.primary` 费率计算参考基线，返回费率折算差异；未模拟移除缓存或控制质量的实测降本，详见第8节；
  3. **Mock 与缺用量披露**：Mock 调用单独计数绝不混入实测；供应商未返回 `usage` 的真实调用记入 `unknown_usage_calls` 并触发前端不完整提示，绝不做黑盒估算补数。
- **多角色聚合边界**：复用统一 `AccessPolicy` 实现学生（仅本人课题）、导师（仅所指导课题）与管理员（全局）的严格聚合隔离。

### 4. 全真实出处混合推荐与多源在线召回

- **零编造信源约束**：所有推荐条目的 `title`、`source_venue`、`pub_date`、`source_url` 均严格源自 22 条人工核验的本地真源池（覆盖多学科前沿论文、跨领域同技术借鉴论文及 Matplotlib/Seaborn/SciPy/PyTorch/Overleaf 官方文档）以及四大免费公开接口，绝不允许大模型生成论文标题或虚构链接。
- **纯CPU三阶段轻量混合排序（排序本身不调用模型，耗时待可复现实测）**：
  1. **双路召回与 RRF 融合**：内置零外部词典依赖的中英混合分词器（ASCII 词元 + 汉字二元切片），并行计算 Okapi BM25（`k1=1.5, b=0.75`）与子线性 TF-IDF 余弦相似度，通过倒数排名融合（`k=60`）合并内容相关分；
  2. **多信号精排与跨领域迁移**：融合时间指数衰减（按前沿/相似/技能分档衰减）、当前进行中任务与实验设计告警加权、已读文献局限互补、跨学科共通技术迁移打分，以及前缀/括号别名感知的已读去重罚分；
  3. **栏位引导 MMR 多样性重排（`lambda=0.72`）**：优先保证每次推荐均衡覆盖「本领域前沿论文」「跨领域同技术借鉴」「科研实战与绘图教程」三类分享内容。
- **四路免费在线召回与并发状态机防护**：内置中英科研概念零成本映射表，在开启 `REC_ONLINE_SOURCES` 时并发拉取 **arXiv（含跨学科 `ANDNOT cat:` 辅路）**、**Semantic Scholar**、**OpenAlex（倒排摘要重建与真实 DOI 解析）** 及 **GitHub 开源教程仓库搜索**，辅以 30 分钟内存缓存、重启后无损链接编码（`rec-ax-`/`rec-s2-`/`rec-oa-`/`rec-gh-`）及超时/`429`/断网优雅降级。采纳与删除接口共享进程内 `AdoptGate`，保证下游文献占位或排期任务未完成前绝不提前写库 `adopted=true`，并发冲突稳定返回 `409/40901`。

---

## 变更记录

| 版本 | 日期 | 修改人 | 变更摘要 |
| --- | --- | --- | --- |
| v1.1.2 | 2026-12-06 | 成员5 | 响应组长审查：首个trace提前返回会话标识、截断后读取独立usage并保留失败状态；补充v10升级后必须恢复旧库备份的回滚说明 |
| v1.1.1 | 2026-12-06 | 成员5 | 按飞书模板统一会话与收藏接口的元信息、参数表、响应字段和典型错误；保留全部调度与测费详解，增加完整规则表及主备/缺用量/超预算算例 |
| v1.1.0 | 2026-12-06 | 成员5 | 补齐rules-v2具体策略、planning请求/响应、预算边界、三类费用公式与可复算例子；修正无缓存基线旧说法；同步会话归档软删除与原地收藏接口，提供仓库内正式文档 |
| v1.0.0 | 2026-12-02 | 成员 5 | 完成成员 5 全部 8 个接口（溯源问答 SSE、会话历史、结论转存、相关推荐与采纳、调度演练、三口径成本看板）的实现与接口文档编写 |
| v1.0.1 | 2026-12-02 | 成员 5 | 对齐 `dev` 最新 `AccessPolicy` 权限矩阵与官方 A08 验收脚本：`POST /router/simulate` 新增 `scene` 语义别名兼容，全量通过 `acceptance.py`（A01/A05/A08）与脱敏扫描 |
| v1.0.2 | 2026-12-02 | 成员 5 | 升级相关推荐内核为纯 Go 轻量三阶段混合算法（BM25+TF-IDF RRF 召回 + 时间衰减/痛点任务精排 + MMR 多样性重排），扩充多领域真实推荐池至 15 条 |
| v1.0.3 | 2026-12-03 | 成员 5 | 调度演练 `dry_run=false` 按命中通道注入场景专属系统提示词，同步完成本地 Ollama 真实模型联调验证 |
| v1.0.4 | 2026-12-03 | 成员 5 | 补齐 SSE `done` 终态帧字段表；扩展相关推荐支持可选并发接入 arXiv / Semantic Scholar 公开学术接口（含中英检索映射、双源去重、缓存及断网/限流自动降级） |
| v1.0.5 | 2026-12-04 | 成员 5 | 响应 PR #8 审查意见：采纳接口严格区分「处理中（409/40901）」与「已完成（200）」避免下游未完成前提前落库 `adopted=true`；问答检索保留同页最高相关度有效命中 |
| v1.0.6 | 2026-12-04 | 成员 5 | 相关推荐升级为全真实出处学术分享流：22 条经核验真实链接（含跨领域同技术迁移论文与 Matplotlib/Seaborn/SciPy/PyTorch/Overleaf 官方教学），新增 `source_url`/`summary`/`domain_label`/`is_cross_domain`/`tags`/`content_kind` 字段与 `?discover=1` 发现模式，同步改造前端学术分享站页面 |
| v1.0.7 | 2026-12-04 | 成员 5 | 新增 `DELETE /api/v1/projects/:id/recommendations/:rid` 删除不需要的推荐卡片接口（复用 `AdoptGate` 防并发竞态、不误删已采纳文献/任务、避免立即重复推回）及前端删除交互 |
| v1.0.8 | 2026-12-04 | 成员 5 | 扩展免费在线学术召回器并发接入 **OpenAlex 全学科论文库**（支持倒排摘要重建、真实 DOI 链接与可选 `OPENALEX_API_KEY`/`OPENALEX_MAILTO`）与 **GitHub 开源教程仓库搜索**（`rec_type=skill` 高星教程/绘图/代码实战召回与可选 `GITHUB_TOKEN`），并实现 `rec-oa-`/`rec-gh-` 重启后无损真实链接还原 |
| v1.0.9 | 2026-12-04 | 成员 5 | 刷新推荐响应样例以对齐分享流完整字段，补充调度演练实测预览与成本看板四位小数精度说明，并新增「核心技术实现说明（技术报告摘要）」章节 |
