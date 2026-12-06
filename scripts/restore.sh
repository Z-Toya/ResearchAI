#!/usr/bin/env bash
# 恢复：从 backup.sh 生成的归档还原业务库、PDF 原件与检索索引。
#
# 用法：
#   scripts/restore.sh backups/researchai-20261201-210000-1234-99.tar.gz
#   scripts/restore.sh <归档> --target <数据根目录>     # 恢复到指定数据根目录（离线恢复）
#   scripts/restore.sh <归档> --no-safety               # 跳过恢复前的安全备份（不建议）
#   scripts/restore.sh <归档> --no-start                # 线上恢复后不拉起服务（会保持停止）
#   scripts/restore.sh <归档> --health-timeout 60       # 健康门禁超时（秒）
#   scripts/restore.sh <归档> --force-stop              # 强制：离线恢复也停掉当前服务（慎用）
#
# 线上 / 离线：只有恢复到当前生效的 DATA_ROOT（Compose 挂载的那个目录）才算**线上恢复**，
# 只有线上恢复才会停服、起服、跑健康门禁。恢复到别的目录（演练、对照、异地还原）
# 一律按**离线恢复**处理：不碰任何正在运行的服务，也就不可能把生产停掉。
#
# 安全契约（每条都有回归用例，见 tests/ops/test_ops.py）：
#   1. 归档校验和不对 → 直接拒绝，不碰目标目录；
#   2. 归档里的库先在临时目录验完（完整性、projects 表、课题数 > 0），
#      原件与索引也先解开再验，**全部通过后才替换目标**；
#   3. 线上恢复停服失败立即退出，目标库、PDF、索引保持原样；
#   4. 停止服务后若替换中途失败，用挪走的旧目录回滚；
#   5. 线上恢复后健康检查持续失败 → 非零退出，不再打印"恢复完成"。
#
# 退出码：0 成功；1 前置检查失败；2 校验/备份失败；3 替换失败（已回滚）；4 健康检查失败。

set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
PYTHON=${PYTHON:-python3}
ARCHIVE=""
TARGET=""
SAFETY=1
START=1
FORCE_STOP=0
HEALTH_TIMEOUT=${HEALTH_TIMEOUT:-120}
HEALTH_URL_OVERRIDE=${HEALTH_URL:-}

die() { printf '[FAIL] %s\n' "$*" >&2; exit "${2:-1}"; }
info() { printf '[ .. ] %s\n' "$*"; }
ok() { printf '[ OK ] %s\n' "$*"; }
warn() { printf '[WARN] %s\n' "$*"; }

usage() { sed -n '2,23p' "$0" | sed 's/^# \{0,1\}//'; }

while [ $# -gt 0 ]; do
	case "$1" in
	--target) TARGET=${2:?--target 需要目录}; shift ;;
	--no-safety) SAFETY=0 ;;
	--no-start) START=0 ;;
	--force-stop) FORCE_STOP=1 ;;
	--health-timeout) HEALTH_TIMEOUT=${2:?需要秒数}; shift ;;
	--health-url) HEALTH_URL_OVERRIDE=${2:?需要 URL}; shift ;;
	-h | --help) usage; exit 0 ;;
	-*) die "未知参数：$1" ;;
	*) [ -z "$ARCHIVE" ] && ARCHIVE=$1 || die "只能指定一个归档" ;;
	esac
	shift
done

[ -n "$ARCHIVE" ] || { usage; exit 1; }
[ -f "$ARCHIVE" ] || die "归档不存在：$ARCHIVE"
command -v "$PYTHON" >/dev/null 2>&1 || die "找不到 $PYTHON"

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

# 校验一个 SQLite 业务库：完整性 + projects 表存在 + 课题数 > 0。
verify_db() {
	local db=$1
	"$PYTHON" - "$db" <<'PY'
import sqlite3, sys

path = sys.argv[1]
conn = sqlite3.connect(path)
try:
    check = conn.execute("PRAGMA integrity_check").fetchone()[0]
    if check != "ok":
        raise SystemExit("完整性检查失败: %s" % check)
    tables = {row[0] for row in conn.execute("SELECT name FROM sqlite_master WHERE type='table'")}
    if "projects" not in tables:
        raise SystemExit("缺少 projects 表，疑似空库或错误归档")
    projects = conn.execute("SELECT COUNT(*) FROM projects").fetchone()[0]
    if projects == 0:
        raise SystemExit("库中没有任何课题数据")
    print("integrity_check = ok")
    for table in ("projects", "papers", "paper_pages", "experiments", "qa_messages"):
        if table in tables:
            print("  %-14s %d" % (table, conn.execute("SELECT COUNT(*) FROM " + table).fetchone()[0]))
finally:
    conn.close()
PY
}

STAGE=$(mktemp -d "${TMPDIR:-/tmp}/researchai-restore.XXXXXX")
cleanup() { rm -rf "$STAGE"; }
trap cleanup EXIT

# ---------- 1. 解包与归档自校验（此时还没碰目标目录） ----------
info "解包…"
( cd "$(dirname "$ARCHIVE")" && tar -xzf "$(basename "$ARCHIVE")" -C "$STAGE" )

if [ -f "$STAGE/SHA256SUMS" ]; then
	( cd "$STAGE" && sha256sum -c --quiet SHA256SUMS ) || die "归档校验和不匹配，拒绝恢复（未改动任何数据）" 2
	ok "校验和通过"
else
	warn "归档里没有 SHA256SUMS，跳过校验"
fi

DB_BACKUP=$(find "$STAGE/db" -maxdepth 1 -name '*.db' | head -n 1)
[ -n "$DB_BACKUP" ] || die "归档里没有业务库文件（未改动任何数据）" 2

# ---------- 2. 在临时目录把要恢复的内容全部验一遍 ----------
info "校验归档内业务库…"
verify_db "$DB_BACKUP" || die "归档内业务库未通过校验，拒绝恢复（未改动任何数据）" 2
ok "归档内业务库可恢复"

PAYLOADS=()
for name in uploads indexes config; do
	if [ -f "$STAGE/$name.tar.gz" ]; then
		mkdir -p "$STAGE/$name.payload"
		tar -xzf "$STAGE/$name.tar.gz" -C "$STAGE/$name.payload" ||
			die "归档内 $name 解包失败，拒绝恢复（未改动任何数据）" 2
		[ -d "$STAGE/$name.payload/$name" ] ||
			die "归档内 $name 结构异常，拒绝恢复（未改动任何数据）" 2
		PAYLOADS+=("$name")
		ok "归档内 $name 已解包校验（$(find "$STAGE/$name.payload/$name" -type f | wc -l | tr -d ' ') 个文件）"
	fi
done

# ---------- 3. 解析目标（放在校验之后：坏归档连目标都不问） ----------
# 关键顺序：**先记住当前生效的数据目录，再给 DATA_ROOT 赋值**。
# DATA_ROOT 若已被 export，赋值会同步进进程环境；等后面再回读，
# 读到的就是 --target 的备用目录，于是把"离线恢复"误判成"线上恢复"、反手停掉生产。
LIVE_DATA_ROOT=$(env_of DATA_ROOT)

if [ -n "$TARGET" ]; then
	DATA_ROOT=$TARGET
else
	DATA_ROOT=$LIVE_DATA_ROOT
fi
[ -n "$DATA_ROOT" ] || die "未指定恢复目标：用 --target，或先 make init-local 生成 .env"

DB_NAME=$(env_of DB_NAME research_ai.db)
SQLITE_PATH="$DATA_ROOT/db/$DB_NAME"
BACKUP_DIR=$(env_of BACKUP_DIR "$ROOT/backups")

info "归档        $ARCHIVE"
info "恢复目标    $DATA_ROOT"
info "业务库      $SQLITE_PATH"

# ---------- 5. 判断这次恢复是否会动到"正在运行的那套数据" ----------
# 只有恢复到当前生效的 DATA_ROOT 时，才需要停服务：那是 Compose 挂载的目录。
# 恢复到别的目录（--target /tmp/xxx 做演练）属于离线恢复，绝不能顺手把生产停掉。
# LIVE_DATA_ROOT 在第 3 步（赋值之前）就取好了，这里不能重新读环境——那时已经被覆盖。
norm_path() { ( cd "$1" 2>/dev/null && pwd -P ) || printf '%s' "$1"; }
LIVE=0
if [ -z "$TARGET" ]; then
	LIVE=1
elif [ -n "$LIVE_DATA_ROOT" ] && [ "$(norm_path "$TARGET")" = "$(norm_path "$LIVE_DATA_ROOT")" ]; then
	LIVE=1
fi
if [ "${FORCE_STOP:-0}" = "1" ] && [ "$LIVE" = "0" ]; then
	warn "按 --force-stop 要求，即使目标是离线目录也会停掉当前服务"
	LIVE=1
fi

# ---------- 6. 停服：只对"线上目录"生效；失败就退出，一个字节都不动 ----------
STOPPED=0
if [ "$LIVE" = "1" ]; then
	if command -v docker >/dev/null 2>&1; then
		info "停止迁移、go-server 与 rag-python…"
		if ! stop_output=$( cd "$ROOT" && docker compose stop migrate go-server rag-python 2>&1 ); then
			printf '%s\n' "$stop_output" >&2
			die "停止服务失败，已中止恢复；目标库、PDF 与索引均未改动" 2
		fi
		STOPPED=1
		ok "服务已停止"
	else
		die "找不到 docker，无法确认线上服务已停止；原生部署请先停服，使用离线 --target 恢复" 2
	fi
else
	info "目标是离线目录（${DATA_ROOT}），与当前服务挂载的数据目录不同"
	ok "不回停、不启动任何服务，本次恢复不影响正在运行的系统"
fi

# Snapshot the data actually being replaced only after stopping live writers.
# The child backup must not restart services midway through a restore, and an
# offline --target must never stop the production deployment.
if [ "$SAFETY" = "1" ] && [ -d "$DATA_ROOT" ]; then
	info "恢复前安全备份现有数据（目标：${DATA_ROOT}）…"
	if ! DATA_ROOT="$DATA_ROOT" SQLITE_PATH="$SQLITE_PATH" DB_NAME="$DB_NAME" \
		BACKUP_DIR="$BACKUP_DIR" "$ROOT/scripts/backup.sh" --offline >/dev/null; then
		die "安全备份失败，已中止。确认可丢弃现状后加 --no-safety 重试" 2
	fi
	ok "安全备份已生成（${BACKUP_DIR}，含本次将被覆盖的目录）"
fi

# ---------- 7. 替换：先挪走旧数据，失败可回滚 ----------
ASIDE="$DATA_ROOT/.restore-aside-$(date +%Y%m%d-%H%M%S)-$$"
mkdir -p "$ASIDE/db"

rollback_data() {
	warn "正在回滚到恢复前的数据…"
	for name in uploads indexes config; do
		if [ -e "$ASIDE/$name" ]; then
			rm -rf "$DATA_ROOT/$name"
			mv "$ASIDE/$name" "$DATA_ROOT/$name"
			warn "已恢复 $name"
		fi
	done
	if [ -e "$ASIDE/db/$DB_NAME" ]; then
		rm -f "$SQLITE_PATH"
		mkdir -p "$(dirname "$SQLITE_PATH")"
		mv "$ASIDE/db/$DB_NAME" "$SQLITE_PATH"
		warn "已恢复业务库"
	fi
}

info "替换目标文件…"
if [ -f "$SQLITE_PATH" ]; then
	mv "$SQLITE_PATH" "$ASIDE/db/$DB_NAME" || die "无法移走旧业务库，恢复未开始" 3
fi
mkdir -p "$DATA_ROOT/db"
cp "$DB_BACKUP" "$SQLITE_PATH.tmp" && mv "$SQLITE_PATH.tmp" "$SQLITE_PATH" || {
	rm -f "$SQLITE_PATH.tmp"
	rollback_data
	die "写入新业务库失败，已回滚" 3
}
ok "业务库已还原"

for name in "${PAYLOADS[@]}"; do
	if [ -e "$DATA_ROOT/$name" ]; then
		mv "$DATA_ROOT/$name" "$ASIDE/$name" || {
			rollback_data
			die "无法移走旧 ${name}，已回滚" 3
		}
	fi
	# 用 cd 而不是 tar -C：Windows 盘符路径（D:/…）会被 GNU tar 解释成"远程主机:路径"。
	( cd "$DATA_ROOT" && tar -xzf "$STAGE/$name.tar.gz" ) || {
		rollback_data
		die "解包新 $name 失败，已回滚" 3
	}
	ok "$name 已还原"
done
if [ -d "$DATA_ROOT/config" ]; then
	chmod 700 "$DATA_ROOT/config" 2>/dev/null || true
fi
if [ -f "$STAGE/api-nodes.snapshot" ]; then
	info "归档内含外部宿主机路径的 API_NODES_CONFIG 快照（api-nodes.snapshot），未自动覆盖数据目录外的文件，请按需人工核对恢复"
fi

# 落盘后立刻用真实路径再验一次；这一步失败同样回滚。
if ! verify_db "$SQLITE_PATH"; then
	rollback_data
	die "恢复后的业务库校验未通过，已回滚" 3
fi
ok "恢复后业务库校验通过"

rm -rf "$ASIDE"

# ---------- 8. 起服务与健康门禁：只对线上目录生效，不通过就非零退出 ----------
if [ "$LIVE" != "1" ]; then
	printf '\n离线恢复完成：文件已还原到 %s，未触碰任何正在运行的服务。\n' "$DATA_ROOT"
	printf '需要验证服务读的是这份数据时，请用独立实例（不同端口/不同 Compose 项目）挂载该目录再核对。\n'
	exit 0
fi

if [ "$START" = "1" ] && command -v docker >/dev/null 2>&1; then
	HTTP_PORT=$(env_of HTTP_PORT 8080)
	HTTP_BIND=$(env_of HTTP_BIND 127.0.0.1)
	case "$HTTP_BIND" in "" | 0.0.0.0 | "::") PROBE_HOST=127.0.0.1 ;; *) PROBE_HOST=$HTTP_BIND ;; esac
	HEALTH_URL=${HEALTH_URL_OVERRIDE:-http://$PROBE_HOST:$HTTP_PORT/health}

	info "启动服务…"
	( cd "$ROOT" && docker compose up -d >/dev/null ) || die "服务启动失败，请查看 docker compose logs" 4

	info "等待健康检查（最多 ${HEALTH_TIMEOUT}s）：$HEALTH_URL"
	healthy=0
	deadline=$((SECONDS + HEALTH_TIMEOUT))
	while [ $SECONDS -lt $deadline ]; do
		resp=$(curl -sS --max-time 5 -w '\n%{http_code}' "$HEALTH_URL" 2>/dev/null || true)
		code=${resp##*$'\n'}
		body=${resp%$'\n'*}
		if [ "$code" = "200" ] && printf '%s' "$body" | grep -q '"db":"ok"' && printf '%s' "$body" | grep -q '"rag_service":"ok"'; then
			healthy=1
			break
		fi
		sleep 3
	done
	if [ "$healthy" != "1" ]; then
		printf '[FAIL] 健康检查未通过（最后一次：HTTP %s %s）\n' "${code:-无}" "${body:-无响应}" >&2
		die "恢复完成但服务未健康，请检查 docker compose logs；数据已恢复，可安全重试" 4
	fi
	ok "健康检查通过"
elif [ "$STOPPED" = "1" ]; then
	warn "服务仍处于停止状态（--no-start）：这不是演练用法，线上会不可用"
	warn "恢复完成后请手动拉起：docker compose start go-server rag-python"
fi

printf '\n恢复完成。建议立刻抽查一篇文章的引用页码能否回跳（见 docs/ops/backup-restore.md 的演练清单）。\n'
