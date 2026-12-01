#!/usr/bin/env bash
# 部署：构建前端 -> 备份 -> 重建容器 -> 健康门禁；失败时给出可执行的回滚命令。
#
# 用法：
#   scripts/deploy.sh                 # 标准部署（备份 + 类型检查 + 构建 + 重建 + 健康检查）
#   scripts/deploy.sh --fast          # 跳过类型检查，只构建
#   scripts/deploy.sh --skip-frontend # 只更新后端与 RAG 镜像
#   scripts/deploy.sh --skip-backup   # 不备份（不建议：部署前是数据最脆弱的时刻）
#   scripts/deploy.sh --rollback      # 回滚到上一次部署前的镜像
#
# 退出码：0 成功；1 前置检查失败；2 构建失败；3 健康检查失败（已打印回滚命令）。

set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
HTTP_PORT=${HTTP_PORT:-8080}
PYTHON=${PYTHON:-python3}
HEALTH_URL=${HEALTH_URL:-http://127.0.0.1:$HTTP_PORT/health}
HEALTH_TIMEOUT=${HEALTH_TIMEOUT:-180}
GO_IMAGE=${GO_IMAGE:-researchai-ztoya-go:m0}
RAG_IMAGE=${RAG_IMAGE:-researchai-ztoya-rag:m0}
STATE="$ROOT/.runtime/deploy-state"
DO_FRONTEND=1
DO_BACKUP=1
FAST=0
ROLLBACK=0

die() { printf '[FAIL] %s\n' "$*" >&2; exit "${2:-1}"; }
info() { printf '[ .. ] %s\n' "$*"; }
ok() { printf '[ OK ] %s\n' "$*"; }
warn() { printf '[WARN] %s\n' "$*"; }

while [ $# -gt 0 ]; do
	case "$1" in
	--fast) FAST=1 ;;
	--skip-frontend) DO_FRONTEND=0 ;;
	--skip-backup) DO_BACKUP=0 ;;
	--rollback) ROLLBACK=1 ;;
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
	info "回滚 go 镜像：$PREV_GO -> $GO_IMAGE"
	docker tag "$PREV_GO" "$GO_IMAGE" || die "回滚失败：镜像 $PREV_GO 已不存在" 2
	if [ -n "$PREV_RAG" ]; then
		docker tag "$PREV_RAG" "$RAG_IMAGE" || warn "rag 镜像回滚失败，保持当前版本"
	fi
	compose up -d --no-build || die "容器重启失败" 2
	wait_healthy || exit 3
	ok "已回滚到上一次部署前的镜像"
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
	"$ROOT/scripts/backup.sh" || die "备份失败，已中止部署（确认可丢弃备份后加 --skip-backup）" 2
else
	warn "已跳过部署前备份"
fi

# ---------- 前端 ----------
if [ "$DO_FRONTEND" = "1" ]; then
	command -v npm >/dev/null 2>&1 || die "找不到 npm"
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
