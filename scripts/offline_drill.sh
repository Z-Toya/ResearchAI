#!/usr/bin/env bash
# 断网演练：停掉检索服务，验证「课题浏览仍可用、依赖检索的请求明确失败」，再自动拉起。
#
# 答辩或展区断网时，最怕的不是功能少，而是整站转圈。这个脚本把降级行为变成可重复的检查。
#
# 用法：
#   scripts/offline_drill.sh                      # 用 .env 里的 DEMO 学生账号登录
#   ACCESS_TOKEN=<jwt> scripts/offline_drill.sh   # 直接用现成令牌
#   BASE_URL=http://<host>:8080 scripts/offline_drill.sh
#
# 判定口径（与后端实现对齐）：
#   /health         -> 503，且 rag_service 为 unavailable
#   /api/v1/projects-> 200，课题浏览不受影响
#   /qa/stream      -> HTTP 可能是 200，但 SSE 末尾的 done 必须是
#                      status=failed 且 code=50201（检索不可用）。挂在半路、超时、
#                      或返回 completed 都算不合格。
#
# 退出码：0 全部符合且检索服务已恢复；1 有不符合项或服务未恢复。

set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
BASE_URL=${BASE_URL:-http://127.0.0.1:8080}
PYTHON=${PYTHON:-python3}
HEALTH_TIMEOUT=${HEALTH_TIMEOUT:-120}
PASS=0
FAIL=0
RESTORED=0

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

# 登录拿令牌：优先 ACCESS_TOKEN，其次用 .env 里的演示学生密码。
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

# 选一个有已索引文献的课题：Q&A 的范围校验需要真实可读的论文，
# 否则接口会先因「勾选资料不属于此课题」失败，演练就测不到检索降级。
pick_target() {
	local projects papers
	projects=$(curl -s --max-time 10 "${AUTH[@]}" "$BASE_URL/api/v1/projects" || true)
	[ -n "$projects" ] || return 1
	local project
	project=$("$PYTHON" -c '
import json, sys
try:
    data = json.load(sys.stdin).get("data") or []
except Exception:
    sys.exit(0)
print(data[0]["id"] if data else "")
' <<<"$projects")
	[ -n "$project" ] || return 1
	papers=$(curl -s --max-time 10 "${AUTH[@]}" "$BASE_URL/api/v1/projects/$project/papers" || true)
	local paper
	paper=$("$PYTHON" -c '
import json, sys
try:
    rows = json.load(sys.stdin).get("data") or []
except Exception:
    rows = []
ready = [r for r in rows if r.get("parse_status") == "ready"]
prefer = [r for r in ready if not r.get("is_sample")]
pick = (prefer or ready or [None])[0]
print(pick["id"] if pick else "")
' <<<"$papers")
	[ -n "$paper" ] || return 1
	TARGET_PROJECT=$project
	TARGET_PAPER=$paper
	return 0
}

restore_rag() {
	info "恢复检索服务…"
	compose start rag-python >/dev/null 2>&1 || compose up -d rag-python >/dev/null 2>&1 || true
	local deadline=$((SECONDS + HEALTH_TIMEOUT))
	while [ $SECONDS -lt $deadline ]; do
		if curl -fsS --max-time 5 "$BASE_URL/health" 2>/dev/null | grep -q '"rag_service":"ok"'; then
			return 0
		fi
		sleep 2
	done
	return 1
}

# 兜底：脚本中途异常退出也要把检索服务拉起来。
cleanup() {
	if [ "$RESTORED" != "1" ]; then
		restore_rag >/dev/null 2>&1 || true
	fi
}
trap cleanup EXIT

TARGET_PROJECT=""
TARGET_PAPER=""
if [ ${#AUTH[@]} -gt 0 ] && pick_target; then
	info "演练课题 $TARGET_PROJECT，文献 $TARGET_PAPER"
else
	warn "找不到可用的课题与已索引文献：问答降级项将跳过"
fi

info "停止 rag-python 模拟断网…"
if ! stop_output=$(compose stop rag-python 2>&1); then
	printf '%s\n' "$stop_output" >&2
	echo "停止容器失败，演练中止" >&2
	exit 1
fi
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
fi

if [ -n "$TARGET_PAPER" ]; then
	# 每次用独立请求号：固定请求号会被幂等逻辑拦成 409，测不到真正的降级路径。
	REQ_ID="drill-$(date +%s)-$$-$RANDOM"
	info "触发问答降级（请求号 $REQ_ID）…"
	STREAM=$(mktemp "${TMPDIR:-/tmp}/drill-sse.XXXXXX")
	CODE=$(curl -sS -o "$STREAM" -w '%{http_code}' --max-time 30 \
		-H "Authorization: Bearer $TOKEN" -H 'Accept: text/event-stream' \
		-H 'Content-Type: application/json' \
		-d "{\"query\":\"断网演练：请给出可核验的结论\",\"scope\":{\"paper_ids\":[\"$TARGET_PAPER\"]},\"client_request_id\":\"$REQ_ID\"}" \
		-X POST "$BASE_URL/api/v1/projects/$TARGET_PROJECT/qa/stream" || echo 000)

	VERDICT=$("$PYTHON" - "$STREAM" <<'PY'
import json, sys

events = []
for block in open(sys.argv[1], encoding="utf-8", errors="replace").read().strip().split("\n\n"):
    name, payload = None, []
    for line in block.splitlines():
        if line.startswith("event:"):
            name = line[6:].strip()
        elif line.startswith("data:"):
            payload.append(line[5:].strip())
    if name:
        try:
            events.append((name, json.loads("\n".join(payload) or "{}")))
        except ValueError:
            events.append((name, {}))
done = [p for e, p in events if e == "done"]
if not done:
    print("missing-done %d" % len(events))
else:
    print("%s %s" % (done[-1].get("status"), done[-1].get("code")))
PY
)
	rm -f "$STREAM"

	STATE=${VERDICT%% *}
	DCODE=${VERDICT#* }
	case "$STATE:$DCODE" in
	failed:50201 | failed:50301)
		ok "问答按 SSE 终态明确失败（done status=failed code=$DCODE，HTTP $CODE）"
		;;
	missing-done:*)
		bad "问答流没有 done 帧（HTTP $CODE），最危险的降级形态"
		;;
	completed:*)
		bad "检索已停但问答仍返回 completed（HTTP $CODE），降级判断可能有误"
		;;
	*)
		bad "问答终态不符合预期（HTTP $CODE，done status=$STATE code=$DCODE）"
		;;
	esac
fi

# 恢复结果必须参与最终退出码：恢复失败也是演练失败。
if restore_rag; then
	RESTORED=1
	ok "检索服务已恢复"
else
	RESTORED=0
	bad "检索服务未能在 ${HEALTH_TIMEOUT}s 内恢复，请检查 docker compose logs rag-python"
fi

printf '\n演练结果：通过 %d 项，不符合 %d 项\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ] || exit 1
printf '把这份结果和你填的演练日期记进 docs/ops/backup-restore.md 的演练表。\n'
