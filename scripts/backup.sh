#!/usr/bin/env bash
# 备份：把业务库、PDF 原件、检索索引和 .env 快照打成一个带校验和的时间戳归档。
#
# 用法：
#   scripts/backup.sh                 # 备份到 <仓库>/backups/
#   scripts/backup.sh --dry-run       # 只打印将要做什么，不落盘
#   scripts/backup.sh --keep 14       # 保留最近 14 个归档（默认 7）
#   BACKUP_DIR=/mnt/nas/ra scripts/backup.sh
#
# 环境变量（优先级：环境变量 > .env > 默认值）：
#   DATA_ROOT   持久化根目录，含 db/ uploads/ indexes/
#   SQLITE_PATH 业务库绝对路径，缺省为 DATA_ROOT/db/$DB_NAME
#   DB_NAME     业务库文件名，缺省 research_ai.db
#   BACKUP_DIR  归档输出目录，缺省 <仓库>/backups
#   PYTHON      Python 解释器，缺省 python3（用它的 sqlite3 模块做在线热备）
#   SKIP_INDEXES=1  跳过索引目录（索引可从原件重建，但重建慢，默认备份）
#
# 退出码：0 成功；1 前置检查失败；2 备份或校验失败。

set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
PYTHON=${PYTHON:-python3}
KEEP=7
DRY_RUN=0
SKIP_INDEXES=${SKIP_INDEXES:-0}
STAMP=$(date +%Y%m%d-%H%M%S)

die() { printf '[FAIL] %s\n' "$*" >&2; exit "${2:-1}"; }
info() { printf '[ .. ] %s\n' "$*"; }
ok() { printf '[ OK ] %s\n' "$*"; }
warn() { printf '[WARN] %s\n' "$*"; }

while [ $# -gt 0 ]; do
	case "$1" in
	--dry-run) DRY_RUN=1 ;;
	--keep) KEEP=${2:?--keep 需要数字}; shift ;;
	--skip-indexes) SKIP_INDEXES=1 ;;
	-h | --help)
		sed -n '2,24p' "$0" | sed 's/^# \{0,1\}//'
		exit 0
		;;
	*) die "未知参数：$1" ;;
	esac
	shift
done

# 读取 .env 里的键；环境变量优先，避免 source 带空格/中文的值时被 shell 拆开。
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

DATA_ROOT=$(env_of DATA_ROOT)
DB_NAME=$(env_of DB_NAME research_ai.db)
SQLITE_PATH=$(env_of SQLITE_PATH)
BACKUP_DIR=$(env_of BACKUP_DIR "$ROOT/backups")

[ -n "$DATA_ROOT" ] || die "DATA_ROOT 未设置：先执行 make init-local，或在环境变量里指定"
[ -d "$DATA_ROOT" ] || die "DATA_ROOT 不存在：$DATA_ROOT"
[ -n "$SQLITE_PATH" ] || SQLITE_PATH="$DATA_ROOT/db/$DB_NAME"
[ -f "$SQLITE_PATH" ] || die "业务库不存在：$SQLITE_PATH"
command -v "$PYTHON" >/dev/null 2>&1 || die "找不到 $PYTHON，请设置 PYTHON=python3"

UPLOADS="$DATA_ROOT/uploads"
INDEXES="$DATA_ROOT/indexes"
ARCHIVE="$BACKUP_DIR/researchai-$STAMP.tar.gz"

info "数据根目录  $DATA_ROOT"
info "业务库      $SQLITE_PATH"
info "归档输出    $ARCHIVE"
[ "$SKIP_INDEXES" = "1" ] && warn "按参数跳过索引目录（恢复后需要重建索引）"

if [ "$DRY_RUN" = "1" ]; then
	info "dry-run：不做任何写入。实际执行会依次：热备 SQLite -> 打包 uploads/indexes/.env -> 生成校验和 -> 清理旧归档"
	exit 0
fi

mkdir -p "$BACKUP_DIR"
STAGE=$(mktemp -d "${TMPDIR:-/tmp}/researchai-backup.XXXXXX")
cleanup() { rm -rf "$STAGE"; }
trap cleanup EXIT

# 1. 在线热备：用 sqlite3 的 backup API，服务运行时也能得到一致快照。
info "热备业务库…"
mkdir -p "$STAGE/db"
"$PYTHON" - "$SQLITE_PATH" "$STAGE/db/$(basename "$SQLITE_PATH")" <<'PY'
import sqlite3, sys

src_path, dst_path = sys.argv[1], sys.argv[2]
src = sqlite3.connect(src_path)
dst = sqlite3.connect(dst_path)
try:
    src.backup(dst)
    dst.execute("PRAGMA journal_mode=DELETE")
    dst.commit()
    check = dst.execute("PRAGMA integrity_check").fetchone()[0]
finally:
    src.close()
    dst.close()
if check != "ok":
    raise SystemExit("备份库完整性检查失败: %s" % check)
print("integrity_check = ok")
PY
ok "业务库已热备"

# 2. 原件与索引：直接打包，只读挂载不影响服务写入。
if [ -d "$UPLOADS" ]; then
	info "打包 uploads…"
	tar -czf "$STAGE/uploads.tar.gz" -C "$DATA_ROOT" uploads
	ok "uploads 已打包"
else
	warn "没有 uploads 目录，跳过"
fi

if [ "$SKIP_INDEXES" != "1" ] && [ -d "$INDEXES" ]; then
	info "打包 indexes（Chroma + BM25 + 离线模型）…"
	tar -czf "$STAGE/indexes.tar.gz" -C "$DATA_ROOT" indexes
	ok "indexes 已打包"
elif [ "$SKIP_INDEXES" = "1" ]; then
	warn "已跳过 indexes"
else
	warn "没有 indexes 目录，跳过"
fi

# 3. 配置快照：恢复时至少知道当时用的路径与账号体系；归档权限收紧到 0600。
if [ -f "$ROOT/.env" ]; then
	cp "$ROOT/.env" "$STAGE/env.snapshot"
	ok ".env 已快照（归档内含密钥，注意保管）"
fi

{
	printf 'created_at=%s\n' "$(date -Iseconds)"
	printf 'host=%s\n' "$(hostname 2>/dev/null || echo unknown)"
	printf 'user=%s\n' "$(id -un 2>/dev/null || echo unknown)"
	if git -C "$ROOT" rev-parse --short HEAD >/dev/null 2>&1; then
		printf 'commit=%s\n' "$(git -C "$ROOT" rev-parse --short HEAD)"
		printf 'branch=%s\n' "$(git -C "$ROOT" rev-parse --abbrev-ref HEAD)"
	fi
	printf 'data_root=%s\n' "$DATA_ROOT"
	printf 'sqlite_path=%s\n' "$SQLITE_PATH"
	printf 'db_bytes=%s\n' "$(wc -c <"$STAGE/db/$(basename "$SQLITE_PATH")")"
	printf 'indexes_included=%s\n' "$([ -f "$STAGE/indexes.tar.gz" ] && echo yes || echo no)"
} >"$STAGE/MANIFEST"

( cd "$STAGE" && find . -type f ! -name SHA256SUMS -print0 | sort -z | xargs -0 sha256sum >SHA256SUMS )

# 归档参数用相对名：Windows 盘符（D:/…）会被 GNU tar 当成"远程主机:路径"而失败。
( cd "$BACKUP_DIR" && tar -czf "$(basename "$ARCHIVE")" -C "$STAGE" . )
chmod 600 "$ARCHIVE"
ok "归档已生成：$ARCHIVE（$(du -h "$ARCHIVE" | cut -f1)）"

# 4. 保留策略：只留最近 KEEP 个，避免磁盘被备份吃满。
if [ "$KEEP" -gt 0 ]; then
	COUNT=$(find "$BACKUP_DIR" -maxdepth 1 -name 'researchai-*.tar.gz' | wc -l | tr -d ' ')
	if [ "$COUNT" -gt "$KEEP" ]; then
		find "$BACKUP_DIR" -maxdepth 1 -name 'researchai-*.tar.gz' -printf '%T@ %p\n' |
			sort -n | head -n $((COUNT - KEEP)) | cut -d' ' -f2- |
			while read -r old; do
				rm -f "$old"
				warn "清理旧归档 $(basename "$old")"
			done
	fi
fi

printf '\n备份完成。恢复命令：\n  scripts/restore.sh %s\n' "$ARCHIVE"
