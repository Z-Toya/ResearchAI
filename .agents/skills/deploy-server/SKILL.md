---
name: deploy-server
description: >-
  Deploys or updates the ResearchAI Docker Compose stack on the LAN server and
  verifies service health and persistent data mounts. Use when preparing a server
  update, rebuilding containers, or checking production/demo deployment config.
---

# 局域网服务器部署与更新

参考路径与环境约定见 `docs/02_后端基本框架设计与搭建指南.md` 第 7 节。

## 执行步骤

1. **前置配置核查**
   - 确认目标代码基于预期提交，工作区无未跟踪的敏感文件。
   - 检查服务端 `.env` 权限为 `0600`，且外部账号密码模式满足：
     - `DEMO_QUICK_SWITCH=false`
     - `HTTP_BIND` 与 `HTTP_PORT` 指向目标监听地址（如 `172.31.152.9:8080`）
     - `DATA_ROOT`、`JWT_SECRET`、`RAG_SERVICE_TOKEN` 均已初始化且不输出到日志或提交历史。

2. **构建前端生产包（real 模式）**
   - 确认 `frontend/.env.production` 为 `VITE_API_MODE=real` 与 `VITE_DEMO_QUICK_SWITCH=false`。
   - 在 `frontend/` 下安装锁定依赖并构建（Go 容器以只读卷挂载 `./frontend/dist`）：
   ```sh
   cd frontend && npm ci && npm run typecheck && npm test && npm run build
   ```

3. **校验编排并重建启动容器**
   - 在仓库根目录执行（`Makefile` 会自动选用 `.runtime/tools/docker` 下的 Compose v2）：
   ```sh
   make compose-config
   make up
   ```

4. **健康检查与持久化核验**
   - 验证接口健康状态（`db` 与 `rag_service` 均为 `ok`）：
   ```sh
   curl -fsS http://<HTTP_BIND>:<HTTP_PORT>/livez
   curl -fsS http://<HTTP_BIND>:<HTTP_PORT>/readyz
   curl -fsS http://<HTTP_BIND>:<HTTP_PORT>/health
   ```
   - 确认 `rag-python` 未暴露宿主机端口，仅在 Compose 内网监听。
   - 确认宿主机持久化目录完整挂载：`${DATA_ROOT}/db`、`${DATA_ROOT}/uploads`、`${DATA_ROOT}/config`（含 `API_NODES_CONFIG` 私有模型配置文件）、`${DATA_ROOT}/indexes`。
   - 备份与迁移时同步备份 `${DATA_ROOT}/db`、`${DATA_ROOT}/uploads` 以及 `${DATA_ROOT}/config` 下的 `API_NODES_CONFIG` 私有文件（权限保持 `0600`，避免丢失实模配置或泄露密钥）。

5. **异常回退**
   - 若 `/health` 异常，检查 `docker compose ps` 与 `docker compose logs --tail=100 go-server rag-python migrate`，定位后修复或回退至上一个可运行提交并重新执行 `make up`。
