#!/usr/bin/env bash
# 恢复：从 backup.sh 生成的归档还原业务库、PDF 原件与检索索引，并做完整性校验。
#
# 用法：
#   scripts/restore.sh backups/researchai-20261201-210000.tar.gz
#   scripts/restore.sh <归档> --target /data/ztoya/ResearchAI   # 恢复到指定数据根目录
#   scripts/restore.sh <归档> --no-safety                        # 跳过恢复前的安全备份
#
# 恢复前会自动：① 校验归档校验和 ② 停掉 go-server / rag-python
#              ③ 对现有数据做一次安全备份（除非 --no-safety）
# 恢复后会自动：① 检查库完整性 ② 打印关键表行数 ③ 启动服务并等待 /health
#
# 退出码：0 成功；1 前置检查失败；2 校验或恢复失败。

set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
PYTHON=${PYTHON:-python3}
ARCHIVE=""
TARGET=""
SAFETY=1
START=1

die() { printf '[FAIL] %s\n' "$*" >&2; exit "${2:-1}"; }
info() { printf '[ .. ] %s\n' "$*"; }
ok() { printf '[ OK ] %s\n' "$*"; }
warn() { printf '[WARN] %s\n' "$*"; }

usage() { sed -n '2,14p' "$0" | sed 's/^# \{0,1\}//'; }

while [ $# -gt 0 ]; do
	case "$1" in
	--target) TARGET=${2:?--target 需要目录}; shift ;;
	--no-safety) SAFETY=0 ;;
	--no-start) START=0 ;;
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

STAGE=$(mktemp -d "${TMPDIR:-/tmp}/researchai-restore.XXXXXX")
cleanup() { rm -rf "$STAGE"; }
trap cleanup EXIT

info "解包…"
# 同样用相对名，避免 Windows 盘符被 GNU tar 解释成远程主机。
( cd "$(dirname "$ARCHIVE")" && tar -xzf "$(basename "$ARCHIVE")" -C "$STAGE" )

# 1. 校验和：归档损坏时必须在写入任何目标之前就停下（此时还没碰数据目录）。
if [ -f "$STAGE/SHA256SUMS" ]; then
	( cd "$STAGE" && sha256sum -c --quiet SHA256SUMS ) || die "归档校验和不匹配，拒绝恢复" 2
	ok "校验和通过"
else
	warn "归档里没有 SHA256SUMS，跳过校验"
fi

DB_BACKUP=$(find "$STAGE/db" -maxdepth 1 -name '*.db' | head -n 1)
[ -n "$DB_BACKUP" ] || die "归档里没有业务库文件" 2
ok "归档内业务库：$(basename "$DB_BACKUP")"

if [ -n "$TARGET" ]; then
	DATA_ROOT=$TARGET
else
	# 注意：不能先给 DATA_ROOT 赋空值再回读，那会把环境变量本身覆盖成空串。
	DATA_ROOT=$(env_of DATA_ROOT)
fi
[ -n "$DATA_ROOT" ] || die "未指定恢复目标：用 --target，或先 make init-local 生成 .env"

DB_NAME=$(env_of DB_NAME research_ai.db)
SQLITE_PATH="$DATA_ROOT/db/$DB_NAME"

info "归档        $ARCHIVE"
info "恢复目标    $DATA_ROOT"
info "业务库      $SQLITE_PATH"

# 2. 恢复前先给现状留一份，防止"越恢复越糟"。
if [ "$SAFETY" = "1" ] && [ -f "$SQLITE_PATH" ]; then
	info "恢复前安全备份现有数据…"
	"$ROOT/scripts/backup.sh" >/dev/null && ok "安全备份已生成（见 backups/）" ||
		die "安全备份失败，已中止。确认可丢弃现状后加 --no-safety 重试" 2
fi

# 3. 停服务再动文件：SQLite 与索引目录都不允许半写状态。
if [ "$START" = "1" ] && command -v docker >/dev/null 2>&1; then
	info "停止 go-server 与 rag-python…"
	( cd "$ROOT" && docker compose stop go-server rag-python >/dev/null 2>&1 ) || true
	ok "服务已停止"
fi

mkdir -p "$DATA_ROOT/db"
cp "$DB_BACKUP" "$SQLITE_PATH"
ok "业务库已还原"

if [ -f "$STAGE/uploads.tar.gz" ]; then
	rm -rf "$DATA_ROOT/uploads"
	tar -xzf "$STAGE/uploads.tar.gz" -C "$DATA_ROOT"
	ok "PDF 原件已还原（$(find "$DATA_ROOT/uploads" -type f | wc -l | tr -d ' ') 个文件）"
fi

if [ -f "$STAGE/indexes.tar.gz" ]; then
	rm -rf "$DATA_ROOT/indexes"
	tar -xzf "$STAGE/indexes.tar.gz" -C "$DATA_ROOT"
	ok "检索索引已还原"
else
	warn "归档内无索引：启动后需要重建 Chroma 与 BM25"
fi

# 4. 还原后立刻验证：完整性 + 关键表行数。空库或表缺失必须判失败，
#    否则"恢复了但恢复成空库"会被当成成功，现场才发现就晚了。
info "验证业务库…"
if ! "$PYTHON" - "$SQLITE_PATH" <<'PY'
import sqlite3, sys

path = sys.argv[1]
conn = sqlite3.connect(path)
check = conn.execute("PRAGMA integrity_check").fetchone()[0]
if check != "ok":
    raise SystemExit("完整性检查失败: %s" % check)
print("integrity_check = ok")
tables = {row[0] for row in conn.execute("SELECT name FROM sqlite_master WHERE type='table'")}
if "projects" not in tables:
    raise SystemExit("恢复后的库缺少 projects 表，疑似空库或错误归档")
for table in ("projects", "papers", "paper_pages", "experiments", "qa_messages"):
    if table in tables:
        print("  %-14s %d" % (table, conn.execute("SELECT COUNT(*) FROM " + table).fetchone()[0]))
projects = conn.execute("SELECT COUNT(*) FROM projects").fetchone()[0]
conn.close()
if projects == 0:
    raise SystemExit("恢复后的库没有任何课题数据")
PY
then
	die "业务库验证未通过，恢复已中止。原数据仍在安全备份里" 2
fi
ok "业务库验证通过"

if [ "$START" = "1" ] && command -v docker >/dev/null 2>&1; then
	info "启动服务…"
	( cd "$ROOT" && docker compose up -d >/dev/null ) || die "服务启动失败，请查看 docker compose logs" 2
	for _ in $(seq 1 60); do
		if curl -fsS "http://127.0.0.1:${HTTP_PORT:-8080}/health" >/dev/null 2>&1; then
			ok "健康检查通过"
			break
		fi
		sleep 2
	done
fi

printf '\n恢复完成。建议立刻抽查一篇文章的引用页码能否回跳（见 docs/ops/backup-restore.md 的演练清单）。\n'
