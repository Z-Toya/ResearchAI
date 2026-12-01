# ResearchAI（智研导航）

## 项目概览

ResearchAI 是面向研究生科研与导师督导的智能协同平台，仓库包含 4 个核心模块：

- `contracts/`：跨端契约单一事实源（`routes.json`、`http.json`、`sse.json`、`rag.json`）。
- `backend-go/`：Go 1.24 + Gin + GORM 核心服务，负责鉴权、课题隔离、模型路由、SSE 问答及托管 `frontend/dist`。
- `rag-python/`：FastAPI + ChromaDB + SQLite BM25 内部检索服务，仅对后端暴露 `/internal/*`。
- `frontend/`：React 19 + TypeScript + Vite + Tailwind v4 + TanStack Query + Zustand。

详细设计与分工见 `docs/01_前端设计方案与开发计划.md`、`docs/02_后端基本框架设计与搭建指南.md`、`docs/03_后端实现细节与六人并行开发计划.md`。文档与实现存在差异时，以代码和 `contracts/` 为准。

## 常用命令

```sh
# 本地初始化（生成 .env 与数据目录）
make init-local

# 后端与 RAG 测试
make test
cd backend-go && CGO_ENABLED=0 go vet -mod=readonly ./...
cd backend-go && CGO_ENABLED=0 go test -mod=readonly ./...
python3 -m pytest -q rag-python/tests

# 前端检查与构建（在 frontend/ 目录执行）
npm run typecheck
npm run lint
npm run test
npm run build
npm run test:e2e

# 本地运行与容器配置校验
make dev-go
make dev-rag
make compose-config
```

## 架构约定

- **契约驱动路由**：`backend-go` 通过 `//go:embed` 读取 `contracts/routes.json` 注册路由与权限级别，未绑定处理器的路由自动返回 `501`（业务码 `50101`）。变更接口路径、权限、错误码、SSE 事件或 Go↔RAG 内部协议时，先更新 `contracts/*.json`，再更新前后端实现。
- **课题与角色隔离**：
  - HTTP 层通过 `backend-go/internal/middleware/middleware.go` 统一鉴权；路径参数 `:id` 与请求头 `X-Project-ID` 同时存在且不一致时返回 `403`（`40301`），非课题成员或角色不匹配时拒绝访问。
  - RAG 层按 `research_proj_<project_id>` 隔离 Chroma 集合，BM25 检索按 `(project, paper, version)` 过滤，不跨课题或跨索引版本召回。
- **SSE 问答语义**：`/api/v1/projects/:id/qa/stream` 按 `client_request_id` 做幂等（同参数重放，异参返回 `409`）。主通道仅在首个 `delta` 输出前失败时切换备通道一次（`fallback`）；正文开始输出后发生故障直接以 `done(status=failed)` 结束。
- **双数据库兼容与纯 Go 构建**：`backend-go` 使用 `CGO_ENABLED=0` 构建，支持 `glebarez/sqlite` 与 `postgres`。`backend-go/migrations/001_initial.sql` 须同时兼容 SQLite 与 PostgreSQL。
- **内部服务鉴权**：`rag-python` 要求 `RAG_SERVICE_TOKEN` 长度不少于 32 字符，所有 `/internal/*` 接口校验 Bearer Token。

## 代码风格

- **Go (`backend-go/`)**：构建与测试使用 `-mod=readonly`。跨模块调用通过 `internal/service/interfaces.go` 定义接口解耦，不让 handler 直接依赖外部具体实现。
- **TypeScript / React (`frontend/`)**：
  - 请求统一经过 `src/services/http.ts`（自动附加 `Authorization`、`X-Project-ID` 及开发态 `X-Demo-Role`）。
  - `.env.development` 默认 `VITE_API_MODE=mock`（MSW），`.env.production` 为 `VITE_API_MODE=real`。
  - 遵循 ESLint 规则：禁止显式 `any`（`@typescript-eslint/no-explicit-any: error`），未使用的占位参数以 `_` 开头。
- **敏感信息**：不提交 `.env`、真实 API Key 或运行期数据目录；不将 `DEMO_QUICK_SWITCH=true` 写入生产默认配置。

## Git 与提交规范

### 分支策略
- 仅允许提交与推送到 `dev` 分支，禁止直接向 `master` / `main` 分支提交或推送。
- 提交前先运行 `git branch --show-current` 确认当前位于 `dev` 分支。
- 涉及 `contracts/`、`backend-go/migrations/`、`backend-go/internal/model/`、`backend-go/internal/service/interfaces.go` 等共享契约与模型文件的改动，单独拆分提交，避免与业务实现混在同一次提交中。

### Commit Message 规范
参照 Conventional Commits（与 `google-gemini/gemini-cli` 等 GitHub 仓库一致）：

```text
<type>(<scope>): <简明摘要>

- <本次提交实现的功能点或变更行为 1>
- <本次提交实现的功能点或变更行为 2>
```

- **type**：`feat`、`fix`、`refactor`、`test`、`docs`、`chore`、`ci`。
- **scope**：`contracts`、`backend`、`rag`、`frontend`、`e2e`、`deploy`，或具体业务域（如 `papers`、`qa`、`planning`、`mentor`、`router`）。
- **正文**：必须用条目列出本次提交实际实现的功能点或行为变化，避免使用“更新代码”“修复 bug”等无信息量描述。

示例：

```text
feat(papers): 实现课题文献 PDF 上传与异步解析入库

- 新增 POST /api/v1/projects/:id/papers 处理器并替换 501 占位实现
- 接入 rag-python /internal/parse_pdf 完成分页文本落库与向量索引构建
- 补充同课题重复上传 409 冲突校验及跨课题访问 403 单测
```

```text
fix(qa): 修复首个 delta 输出后误触发备模型回退的问题

- 在流式写出首段文本后锁定回退开关，故障时直接输出 done(status=failed)
- 补充首包前/首包后故障两类单元测试用例
```

## 提交前验证

按改动范围运行对应的验证命令，确保全部通过后再提交：

- `contracts/` 或 `backend-go/`：`cd backend-go && CGO_ENABLED=0 go vet -mod=readonly ./... && make test`
- `rag-python/`：`python3 -m pytest -q rag-python/tests`
- `frontend/`：`cd frontend && npm run typecheck && npm run lint && npm run test`（涉及路由或构建配置时补充 `npm run build`）
- `docker-compose.yml`：`make compose-config`

多步骤联调、M0 全栈验收与服务器部署流程见 `.agents/skills/`。
