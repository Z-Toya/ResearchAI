ROOT := $(CURDIR)
ifeq ($(OS),Windows_NT)
EXE := .exe
VENV_PYTHON := Scripts/python.exe
SYSTEM_PYTHON := python
TOOL_ROOT := .
LOCAL_ENV = "$(PYTHON)" scripts/windows_env.py
else
-include .env
VENV_PYTHON := bin/python
SYSTEM_PYTHON := python3
TOOL_ROOT := $(ROOT)
GOPATH ?= $(ROOT)/.runtime/gopath
endif
export
GO ?= $(if $(wildcard .runtime/tools/go/bin/go$(EXE)),$(TOOL_ROOT)/.runtime/tools/go/bin/go$(EXE),go)
PYTHON ?= $(if $(wildcard .runtime/venv/$(VENV_PYTHON)),$(TOOL_ROOT)/.runtime/venv/$(VENV_PYTHON),$(SYSTEM_PYTHON))
ifneq ($(wildcard .runtime/tools/docker/cli-plugins/docker-compose$(EXE)),)
export DOCKER_CONFIG := $(ROOT)/.runtime/tools/docker
endif
export CGO_ENABLED := 0
.PHONY: init-local migrate seed dev-go dev-rag test compose-config up check-contracts check-docs ci ci-full accept backup restore deploy drill readiness test-ops
BASE_URL ?= http://127.0.0.1:8080
init-local:
	"$(PYTHON)" scripts/init_local.py $(INIT_ARGS)
migrate:
	$(LOCAL_ENV) "$(GO)" -C backend-go run -mod=readonly ./cmd/migrate
seed:
	$(LOCAL_ENV) "$(GO)" -C backend-go run -mod=readonly ./cmd/migrate -seed
ifneq ($(OS),Windows_NT)
dev-go: export BIND_ADDR = $(HTTP_BIND)
dev-go: export PORT = $(HTTP_PORT)
endif
dev-go: migrate
	$(LOCAL_ENV) "$(GO)" -C backend-go run -mod=readonly ./cmd/server
dev-rag:
ifeq ($(OS),Windows_NT)
	$(LOCAL_ENV) "$(PYTHON)" -m uvicorn app.main:app --app-dir rag-python --host 127.0.0.1
else
	cd rag-python && "$(PYTHON)" -m uvicorn app.main:app --host 127.0.0.1 --port $(RAG_PORT)
endif
test:
	$(LOCAL_ENV) "$(GO)" -C backend-go test -mod=readonly ./...
	$(LOCAL_ENV) "$(PYTHON)" -m pytest -q rag-python/tests
compose-config:
	docker compose config -q
up: compose-config
	docker compose up --build -d

# 契约样例校验：routes / http / sse / rag 四份契约的结构与自洽性
check-contracts:
	"$(PYTHON)" scripts/check_contracts.py

# 接口文档脱敏检查：禁止真实 IP、JWT、API Key 与宿主机路径
check-docs:
	"$(PYTHON)" scripts/check_docs_sanitize.py

# 本地门禁：与 CI 的 contracts/docs/backend/rag/compose 五个 job 对齐
ci: check-contracts check-docs test compose-config

# 含前端：提交涉及 frontend/ 的 PR 前跑一遍
ci-full: ci
	cd frontend && npm ci && npm run typecheck && npm run lint && npm run test && npm run build

# A01–A08 验收清单：默认打本地实例；打演示实例用 make accept BASE_URL=http://<host>:8080
accept:
	$(LOCAL_ENV) "$(PYTHON)" tests/e2e/acceptance.py --base-url $(BASE_URL)

# 备份：库 + 原件 + 索引 + .env 快照，带校验和与保留策略（见 docs/ops/backup-restore.md）
backup:
	bash scripts/backup.sh $(BACKUP_ARGS)

# 恢复：make restore ARCHIVE=backups/researchai-<时间戳>.tar.gz
restore:
	@test -n "$(ARCHIVE)" || (echo "用法：make restore ARCHIVE=backups/researchai-<时间戳>.tar.gz" && exit 1)
	bash scripts/restore.sh "$(ARCHIVE)" $(RESTORE_ARGS)

# 部署：备份 -> 构建前端 -> 重建容器 -> 健康门禁；失败时 scripts/deploy.sh --rollback
deploy:
	bash scripts/deploy.sh $(DEPLOY_ARGS)

# 断网演练：停检索服务，验证课题浏览可用、问答接口明确失败
drill:
	bash scripts/offline_drill.sh $(DRILL_ARGS)

# 接口就绪表：站会报数用；--json 产物供前端把未实现模块标成"演示数据"
readiness:
	"$(PYTHON)" scripts/readiness.py $(READINESS_ARGS)

# 运维脚本回归：备份/恢复/演练/部署的失败路径（不需要 docker）
test-ops:
	"$(PYTHON)" tests/ops/test_ops.py
