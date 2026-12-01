#!/usr/bin/env bash
# 断网演练：停掉检索服务，验证「课题浏览仍可用、依赖检索的请求明确失败」，再自动拉起。
#
# 答辩或展区断网时，最怕的不是功能少，而是整站转圈。这个脚本把降级行为变成可重复的检查。
#
# 用法：
#   scripts/offline_drill.sh                      # 用 .env 里的 DEMO 学生账号登录
#   ACCESS_TOKEN=<jwt> scripts/offline_drill.sh   # 直接用现成令牌
#   BASE_URL=http://172.31.152.9:8080 scripts/offline_drill.sh
#
# 预期（文档 02 §4.2「健康与恢复」）：
#   /health         -> 503，且 rag_service 为 unavailable
#   /api/v1/projects-> 200，课题浏览不受影响
#   /qa/stream      -> 502 或 503（依赖检索的接口必须明确报错，不能挂住）
#
# 退出码：0 全部符合；1 有不符合项。

set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
BASE_URL=${BASE_URL:-http://127.0.0.1:8080}
PYTHON=${PYTHON:-python3}
PASS=0
FAIL=0

info() { printf '[ .. ] %s\n' "$*"; }
ok() { printf '[ OK ] %s\n' "$*"; PASS=$((PASS + 1)); }
bad() { printf '[FAIL] %s\n' "$*"; FAIL=$((FAIL + 1)); }
warn() { printf '[WARN] %s\n' "$*"; }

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

http_status() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@" || echo 000; }

TOKEN=${ACCESS_TOKEN:-}
if [ -z "$TOKEN" ]; then
	STUDENT_PASSWORD=$(env_of DEMO_PASSWORD_STUDENT_LIN)
	if [ -n "$STUDENT_PASSWORD" ]; then
		info "登录学生账号…"
		TOKEN=$(curl -s --max-time 10 -X POST "$BASE_URL/api/v1/auth/login" \
			-H 'Content-Type: application/json' \
			-d "{\"login_name\":\"student_lin\",\"password\":\"$STUDENT_PASSWORD\"}" |
			"$PYTHON" -c 'import json,sys; print(json.load(sys.stdin)["data"]["token"])' 2>/dev/null || true)
	fi
fi
if [ -z "$TOKEN" ]; then
	warn "没有可用令牌：只做公开接口检查（设置 ACCESS_TOKEN 或 DEMO_PASSWORD_STUDENT_LIN 可做完整演练）"
fi
AUTH=()
[ -n "$TOKEN" ] && AUTH=(-H "Authorization: Bearer $TOKEN")

command -v docker >/dev/null 2>&1 || { echo "找不到 docker，无法停服务做演练" >&2; exit 1; }
compose() { ( cd "$ROOT" && docker compose "$@" ); }

restore_rag() {
	info "恢复检索服务…"
	compose start rag-python >/dev/null 2>&1 || compose up -d rag-python >/dev/null 2>&1 || true
	for _ in $(seq 1 60); do
		if curl -fsS --max-time 5 "$BASE_URL/health" 2>/dev/null | grep -q '"rag_service":"ok"'; then
			ok "检索服务已恢复"
			return 0
		fi
		sleep 2
	done
	bad "检索服务未能在 120s 内恢复，请手动检查 docker compose logs rag-python"
}
trap restore_rag EXIT

info "停止 rag-python 模拟断网…"
compose stop rag-python >/dev/null || { echo "停止容器失败" >&2; exit 1; }
sleep 3

STATUS=$(http_status "$BASE_URL/health")
BODY=$(curl -s --max-time 5 "$BASE_URL/health" || true)
if [ "$STATUS" = "503" ] && printf '%s' "$BODY" | grep -q '"rag_service":"unavailable"'; then
	ok "健康检查降级为 503 且标明 rag_service 不可用"
else
	bad "健康检查未按预期降级（HTTP $STATUS，响应 $BODY）"
fi

STATUS=$(http_status "$BASE_URL/livez")
[ "$STATUS" = "200" ] && ok "进程存活探针仍为 200" || bad "livez 期望 200，实际 $STATUS"

if [ ${#AUTH[@]} -gt 0 ]; then
	STATUS=$(http_status "${AUTH[@]}" "$BASE_URL/api/v1/projects")
	[ "$STATUS" = "200" ] && ok "课题列表仍可浏览（200）" || bad "课题列表期望 200，实际 $STATUS"

	STATUS=$(http_status "${AUTH[@]}" -X POST "$BASE_URL/api/v1/projects/proj-a/qa/stream" \
		-H 'Content-Type: application/json' -d '{"query":"断网演练","client_request_id":"drill-offline"}')
	case "$STATUS" in
	502 | 503) ok "问答接口明确失败（HTTP $STATUS），未挂住" ;;
	000) bad "问答接口无响应（疑似挂死），这是最危险的降级形态" ;;
	200) bad "检索已停但问答仍返回 200，降级判断可能有误" ;;
	*) warn "问答接口返回 $STATUS（契约期望 502/503）" ;;
	esac
else
	warn "跳过需要登录的两项检查"
fi

printf '\n演练结果：通过 %d 项，不符合 %d 项\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ] || exit 1
printf '把这份结果和你填的演练日期记进 docs/ops/backup-restore.md 的演练表。\n'
