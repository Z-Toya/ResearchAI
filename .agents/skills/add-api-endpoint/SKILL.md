---
name: add-api-endpoint
description: >-
  Implements a new /api/v1 endpoint or replaces an existing 501 (50101) stub across
  contracts/, backend-go/, and frontend/. Use when adding backend API handlers,
  wiring contract routes, or connecting frontend API clients and MSW handlers.
---

# 新增或接通业务接口

## 执行步骤

1. **核对并更新契约**
   - 检查 `contracts/routes.json` 中是否已定义目标路由与 `Access` 级别（`public`、`user`、`member`、`aggregate` 或指定角色）。
   - 如涉及新错误码、SSE 事件或 Go↔RAG 内部字段，同步更新 `contracts/http.json`、`contracts/sse.json` 或 `contracts/rag.json`。
   - 若修改了 `contracts/`、`backend-go/migrations/`、`backend-go/internal/model/` 或 `backend-go/internal/service/interfaces.go`，将其作为独立提交准备。

2. **检查 Schema 与跨模块接口**
   - 如需新增字段或表，更新 `backend-go/migrations/001_initial.sql` 及对应 model，确保 SQL 同时兼容 SQLite 与 PostgreSQL。
   - 跨模块协作通过 `backend-go/internal/service/interfaces.go` 注入，不直接调用其他业务域内部实现。

3. **实现后端处理器并注册路由**
   - 在 `backend-go/internal/handler/` 实现处理器，并在 `backend-go/internal/handler/routes.go` 的 `methods` 映射中注册，替换默认的 `501`（`50101`）占位。
   - 统一使用 `internal/pkg/response` 返回标准信封。
   - 所有课题级查询与写入均须绑定已鉴权的 `project_id`，不信任未校验的客户端课题参数。

4. **补齐后端测试**
   - 在 `backend-go/internal/handler/routes_test.go` 或对应测试文件中覆盖：正常路径、路径与 `X-Project-ID` 不一致（`403` / `40301`）、角色越权（`403` / `40302`）、资源不存在或冲突边界。

5. **对接前端接口与 Mock（如本次任务含前端）**
   - 在 `frontend/src/types/` 补全请求与响应类型，禁止使用 `any`。
   - 在 `frontend/src/services/api/` 通过 `src/services/http.ts` 封装调用，并维护 `src/services/queryKeys.ts`。
   - 若接口需在本地 `VITE_API_MODE=mock` 下演示，同步更新 `frontend/src/mocks/handlers/`。

## 验证

```sh
cd backend-go && CGO_ENABLED=0 go vet -mod=readonly ./...
make test
```

如改动了前端，额外执行：

```sh
cd frontend && npm run typecheck && npm run lint && npm run test
```
