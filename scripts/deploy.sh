#!/usr/bin/env bash
# 部署：构建前端 -> 备份 -> 重建容器 -> 健康门禁；失败时给出可执行的回滚命令。
#
# 用法：
#   scripts/deploy.sh                 # 标准部署（备份 + 类型检查 + 构建 + 重建 + 健康检查）
#   scripts/deploy.sh --fast          # 跳过类型检查，只构建
#   scripts/deploy.sh --skip-frontend # 只更新后端与 RAG 镜像
#   scripts/deploy.sh --skip-backup   # 不备份（不建议：部署前是数据最脆弱的时刻）
#   scripts/deploy.sh --rollback      # 恢复部署前数据库备份、镜像与前端（停服操作）
#   scripts/deploy.sh --rollback --data-backup <归档> # 为旧部署记录显式指定部署前备份
#
# 退出码：0 成功；1 前置检查失败；2 构建失败；3 健康检查失败（已打印回滚命令）。

set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
PYTHON=${PYTHON:-python3}
HEALTH_TIMEOUT=${HEALTH_TIMEOUT:-180}
GO_IMAGE=${GO_IMAGE:-researchai-ztoya-go:m0}
RAG_IMAGE=${RAG_IMAGE:-researchai-ztoya-rag:m0}
STATE="$ROOT/.runtime/deploy-state"
DIST_PREV="$ROOT/.runtime/dist-prev"
DO_FRONTEND=1
DO_BACKUP=1
FAST=0
ROLLBACK=0
DATA_BACKUP=""

die() { printf '[FAIL] %s\n' "$*" >&2; exit "${2:-1}"; }
info() { printf '[ .. ] %s\n' "$*"; }
ok() { printf '[ OK ] %s\n' "$*"; }
warn() { printf '[WARN] %s\n' "$*"; }

# 读取 .env 里的键；环境变量优先。部署脚本必须按"本次真正生效的配置"判断端口，
# 否则 .env 里改了 HTTP_PORT 仍然会去探测默认的 8080。
env_of() {
	local name=$1 fallback=${2:-} value
	value=$(printenv "$name" || true)
	if [ -z "$value" ] && [ -f "$ROOT/.env" ]; then
		value=$(sed -n "s/^${name}=//p" "$ROOT/.env" | tail -n 1 | tr -d '\r')
		value=${value%\"}
		value=${value#\"}
	fi
	printf '%s' "${value:-$fallback}"
}

HTTP_PORT=${HTTP_PORT:-$(env_of HTTP_PORT 8080)}
HTTP_BIND=${HTTP_BIND:-$(env_of HTTP_BIND 127.0.0.1)}
case "$HTTP_BIND" in
"" | 0.0.0.0 | "::") PROBE_HOST=127.0.0.1 ;;
*) PROBE_HOST=$HTTP_BIND ;;
esac
HEALTH_URL=${HEALTH_URL:-http://$PROBE_HOST:$HTTP_PORT/health}

while [ $# -gt 0 ]; do
	case "$1" in
	--fast) FAST=1 ;;
	--skip-frontend) DO_FRONTEND=0 ;;
	--skip-backup) DO_BACKUP=0 ;;
	--rollback) ROLLBACK=1 ;;
	--data-backup) DATA_BACKUP=${2:?需要部署前归档路径}; shift ;;
	--health-timeout) HEALTH_TIMEOUT=${2:?需要秒数}; shift ;;
	-h | --help) sed -n '2,16p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
	*) die "未知参数：$1" ;;
	esac
	shift
done

compose() { ( cd "$ROOT" && docker compose "$@" ); }

wait_healthy() {
	local deadline=$((SECONDS + HEALTH_TIMEOUT)) body
	info "等待健康检查（最多 ${HEALTH_TIMEOUT}s）：$HEALTH_URL"
	while [ $SECONDS -lt $deadline ]; do
		if body=$(curl -fsS --max-time 5 "$HEALTH_URL" 2>/dev/null); then
			case "$body" in
			*'"db":"ok"'*'"rag_service":"ok"'*)
				ok "健康检查通过：$body"
				return 0
				;;
			esac
		fi
		sleep 3
	done
	printf '[FAIL] 健康检查超时，最后响应：%s\n' "${body:-无}" >&2
	return 3
}

# ---------- 回滚模式 ----------
if [ "$ROLLBACK" = "1" ]; then
	[ -f "$STATE" ] || die "没有可回滚的部署记录：$STATE 不存在"
	PREV_GO=$(sed -n 's/^prev_go_image=//p' "$STATE")
	PREV_RAG=$(sed -n 's/^prev_rag_image=//p' "$STATE")
	[ -n "$PREV_GO" ] || die "部署记录里没有上一版 go 镜像"
	command -v docker >/dev/null 2>&1 || die "找不到 docker"
	if [ -z "$DATA_BACKUP" ]; then
		DATA_BACKUP=$(sed -n 's/^prev_data_backup=//p' "$STATE")
		[ -z "$DATA_BACKUP" ] || DATA_BACKUP="$ROOT/$DATA_BACKUP"
	fi
	[ -n "$DATA_BACKUP" ] && [ -f "$DATA_BACKUP" ] ||
		die "缺少部署前数据备份，拒绝仅回滚程序；请用 --data-backup 指定旧版归档（v10库不能交给v9程序）"
	docker image inspect "$PREV_GO" >/dev/null 2>&1 || die "旧程序镜像不存在，拒绝恢复数据" 2
	if [ -n "$PREV_RAG" ]; then
		docker image inspect "$PREV_RAG" >/dev/null 2>&1 || die "旧RAG镜像不存在，拒绝恢复数据" 2
	fi
	# Validate the archive, stop writers, back up the final state and restore data.
	# No old application may be started against the newer schema.
	info "恢复部署前数据；升级后的新增数据将保存在恢复前安全备份中"
	"$ROOT/scripts/restore.sh" "$DATA_BACKUP" --no-start ||
		die "数据恢复失败，拒绝启动旧程序；请检查恢复输出与安全备份" 2
	info "回滚 go 镜像：$PREV_GO -> $GO_IMAGE"
	docker tag "$PREV_GO" "$GO_IMAGE" || die "回滚失败：镜像 $PREV_GO 已不存在" 2
	if [ -n "$PREV_RAG" ]; then
		docker tag "$PREV_RAG" "$RAG_IMAGE" || warn "rag 镜像回滚失败，保持当前版本"
	fi
	# 前端产物是宿主目录挂载给 Go 托管的，镜像回滚不会带回页面；
	# 不回滚 dist 就会出现"旧后端 + 新前端"的错配。
	PREV_DIST=$(sed -n 's/^prev_frontend=//p' "$STATE")
	if [ -n "$PREV_DIST" ] && [ -d "$ROOT/$PREV_DIST" ]; then
		info "回滚前端产物：$PREV_DIST -> frontend/dist"
		rm -rf "$ROOT/frontend/dist"
		cp -a "$ROOT/$PREV_DIST" "$ROOT/frontend/dist" || die "前端产物回滚失败" 2
		ok "前端产物已回滚"
	else
		warn "没有可回滚的前端产物：页面仍是当前版本，可能与回滚后的后端不配套"
	fi
	compose up -d --no-build || die "容器重启失败" 2
	wait_healthy || exit 3
	ok "已恢复部署前数据库、镜像与前端产物"
	exit 0
fi

# ---------- 前置检查 ----------
[ -f "$ROOT/.env" ] || die "缺少 .env：先执行 make init-local"
command -v docker >/dev/null 2>&1 || die "找不到 docker"
command -v curl >/dev/null 2>&1 || die "找不到 curl"
docker compose version >/dev/null 2>&1 || die "docker compose v2 不可用"

if [ -d "$ROOT/.git" ]; then
	COMMIT=$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)
	BRANCH=$(git -C "$ROOT" rev-parse --abbrev-ref HEAD 2>/dev/null || echo unknown)
	[ -n "$(git -C "$ROOT" status --porcelain 2>/dev/null)" ] && warn "工作区有未提交改动，部署内容与 $COMMIT 不完全一致"
else
	COMMIT=unknown
	BRANCH=unknown
fi
info "待部署：$BRANCH@$COMMIT"

# ---------- 记录回滚点 ----------
mkdir -p "$(dirname "$STATE")"
PREV_GO_BACKUP=""
PREV_RAG_BACKUP=""
if docker image inspect "$GO_IMAGE" >/dev/null 2>&1; then
	PREV_GO_BACKUP="${GO_IMAGE%%:*}-prev-$(date +%Y%m%d-%H%M%S)"
	docker tag "$GO_IMAGE" "$PREV_GO_BACKUP"
	ok "已保存回滚镜像：$PREV_GO_BACKUP"
fi
if docker image inspect "$RAG_IMAGE" >/dev/null 2>&1; then
	PREV_RAG_BACKUP="${RAG_IMAGE%%:*}-prev-$(date +%Y%m%d-%H%M%S)"
	docker tag "$RAG_IMAGE" "$PREV_RAG_BACKUP"
fi
cat >"$STATE" <<EOF
deployed_at=$(date -Iseconds)
commit=$COMMIT
branch=$BRANCH
prev_go_image=$PREV_GO_BACKUP
prev_rag_image=$PREV_RAG_BACKUP
EOF

# ---------- 备份 ----------
if [ "$DO_BACKUP" = "1" ]; then
	info "部署前备份…"
	BACKUP_PATH_FILE="$ROOT/.runtime/deploy-backup-path"
	# Keep the writers stopped from this final snapshot through build/migration/start.
	# Ordinary backups restart the original services; deployments must not do so.
	"$ROOT/scripts/backup.sh" --no-start --path-file "$BACKUP_PATH_FILE" || die "备份失败，已中止部署；若已停服则保持停止" 2
	PRE_DEPLOY_ARCHIVE=$(cat "$BACKUP_PATH_FILE")
	[ -f "$PRE_DEPLOY_ARCHIVE" ] || die "备份结果不存在，已中止部署" 2
	# Pin the rollback archive outside the rotating backup directory.
	PINNED_BACKUP=".runtime/rollback-data/$(basename "$PRE_DEPLOY_ARCHIVE")"
	mkdir -p "$ROOT/.runtime/rollback-data"
	( umask 077; cp "$PRE_DEPLOY_ARCHIVE" "$ROOT/$PINNED_BACKUP" ) || die "固定回滚备份失败" 2
	printf 'prev_data_backup=%s\n' "$PINNED_BACKUP" >>"$STATE"
else
	warn "已跳过部署前备份"
	compose stop go-server rag-python migrate || die "停止写入失败，已中止部署" 2
fi
info "维护窗口已开始：新版本启动前保持 Go、RAG 和后台任务停止"

# ---------- 前端 ----------
if [ "$DO_FRONTEND" = "1" ]; then
	command -v npm >/dev/null 2>&1 || die "找不到 npm"
	# 构建会覆盖 frontend/dist，而它是宿主目录挂载给 Go 的：先把当前产物存一份，
	# 否则 --rollback 只能回滚镜像、回滚不了页面。
	if [ -d "$ROOT/frontend/dist" ]; then
		rm -rf "$DIST_PREV"
		mkdir -p "$(dirname "$DIST_PREV")"
		cp -a "$ROOT/frontend/dist" "$DIST_PREV" || die "保存当前前端产物失败" 2
		printf 'prev_frontend=.runtime/dist-prev\n' >>"$STATE"
		ok "已保存当前前端产物用于回滚：.runtime/dist-prev"
	fi
	# 就绪表随每次部署刷新，前端据此把未实现的模块标成"演示数据"而不是"后端开发中"。
	if [ -f "$ROOT/scripts/readiness.py" ] && command -v "$PYTHON" >/dev/null 2>&1; then
		info "生成接口就绪表…"
		"$PYTHON" "$ROOT/scripts/readiness.py" --json "$ROOT/frontend/public/readiness.json" >/dev/null ||
			warn "就绪表生成失败，前端将缺少降级标记"
	fi
	info "构建前端（real 模式）…"
	cd "$ROOT/frontend"
	[ -d node_modules ] || npm ci --no-audit --no-fund
	if [ "$FAST" = "1" ]; then
		npm run build || die "前端构建失败" 2
	else
		npm run typecheck || die "类型检查失败，已中止" 2
		npm run build || die "前端构建失败" 2
	fi
	ok "前端产物已更新：frontend/dist"
	cd "$ROOT"
fi

# ---------- 重建与健康门禁 ----------
info "校验编排配置…"
compose config -q || die "docker-compose.yml 配置无效" 2
info "重建并启动容器…"
compose up --build -d || die "容器启动失败，查看：docker compose logs --tail=100" 2

if ! wait_healthy; then
	warn "最近 30 行日志："
	compose logs --tail=30 go-server rag-python || true
	warn "回滚命令：scripts/deploy.sh --rollback"
	exit 3
fi

ok "部署完成：$COMMIT（可用 scripts/deploy.sh --rollback 回滚）"
