#!/usr/bin/env bash
# 备份：把业务库、PDF 原件、私有模型配置、检索索引和 .env 快照打成一个带校验和的时间戳归档。
#
# 用法：
#   scripts/backup.sh                 # 备份到 <仓库>/backups/
#   scripts/backup.sh --dry-run       # 只打印将要做什么，不落盘
#   scripts/backup.sh --keep 14       # 保留最近 14 个归档（默认 7）
#   scripts/backup.sh --offline       # 仅用于已停写的离线数据目录；不操作服务
#   scripts/backup.sh --no-start      # 部署维护窗口：快照后继续保持停写
#   BACKUP_DIR=/mnt/nas/ra scripts/backup.sh
#
# 环境变量（优先级：环境变量 > .env > 默认值）：
#   DATA_ROOT        持久化根目录，含 db/ uploads/ config/ indexes/
#   API_NODES_CONFIG 私有模型节点配置文件路径（容器路径 /run/researchai/config/* 或宿主机绝对路径）
#   SQLITE_PATH 业务库绝对路径，缺省为 DATA_ROOT/db/$DB_NAME
#   DB_NAME     业务库文件名，缺省 research_ai.db
#   DB_DRIVER   仅支持 sqlite；配成 postgres 会明确报错退出（避免误以为已备份）
#   BACKUP_DIR  归档输出目录，缺省 <仓库>/backups
#   PYTHON      Python 解释器，缺省 python3（用它的 sqlite3 模块做在线热备）
#   SKIP_INDEXES=1  跳过索引目录（索引可从原件重建，但重建慢，默认备份）
#
# 归档可靠性约定：
#   - 每次备份使用独立文件名（时间戳 + 进程号 + 随机数），同一秒并发也不会互相覆盖；
#   - 先写同目录下的隐藏临时文件（0600），打包与成员校验通过后再原子改名为正式归档；
#   - 校验和清单在归档内，restore.sh 会逐项核对。
#
# 退出码：0 成功；1 前置检查失败；2 备份或校验失败。

set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
PYTHON=${PYTHON:-python3}
KEEP=7
DRY_RUN=0
PATH_FILE=""
SKIP_INDEXES=${SKIP_INDEXES:-0}
OFFLINE=0
WRITERS=()
START_WRITERS=1

die() { printf '[FAIL] %s\n' "$*" >&2; exit "${2:-1}"; }
info() { printf '[ .. ] %s\n' "$*"; }
ok() { printf '[ OK ] %s\n' "$*"; }
warn() { printf '[WARN] %s\n' "$*"; }

while [ $# -gt 0 ]; do
	case "$1" in
	--dry-run) DRY_RUN=1 ;;
	--path-file) PATH_FILE=${2:?--path-file 需要文件路径}; shift ;;
	--keep) KEEP=${2:?--keep 需要数字}; shift ;;
	--skip-indexes) SKIP_INDEXES=1 ;;
	--offline) OFFLINE=1 ;;
	--no-start) START_WRITERS=0 ;;
	-h | --help)
		sed -n '2,26p' "$0" | sed 's/^# \{0,1\}//'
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
DB_DRIVER=$(env_of DB_DRIVER sqlite)
BACKUP_DIR=$(env_of BACKUP_DIR "$ROOT/backups")
API_NODES_CONFIG=$(env_of API_NODES_CONFIG)

# 只支持 SQLite：配了 PostgreSQL 却还留着一份旧 SQLite 文件时，脚本会"成功"备份到旧数据，
# 让人误以为业务库已备份。宁可报错退出。
if [ "$DB_DRIVER" != "sqlite" ]; then
	die "本版备份脚本只支持 SQLite（当前 DB_DRIVER=${DB_DRIVER}）。PostgreSQL 请改用 pg_dump，或先确认业务库位置。" 2
fi

[ -n "$DATA_ROOT" ] || die "DATA_ROOT 未设置：先执行 make init-local，或在环境变量里指定"
[ -d "$DATA_ROOT" ] || die "DATA_ROOT 不存在：$DATA_ROOT"
[ -n "$SQLITE_PATH" ] || SQLITE_PATH="$DATA_ROOT/db/$DB_NAME"
[ -f "$SQLITE_PATH" ] || die "业务库不存在：$SQLITE_PATH"
command -v "$PYTHON" >/dev/null 2>&1 || die "找不到 ${PYTHON}，请设置 PYTHON=python3"

UPLOADS="$DATA_ROOT/uploads"
CONFIG_DIR="$DATA_ROOT/config"
INDEXES="$DATA_ROOT/indexes"
# 独立文件名：同一秒内的两次备份不会撞名（时间戳 + 进程号 + 随机数）。
SUFFIX="$(date +%Y%m%d-%H%M%S)-$$-$(od -An -N2 -tu2 /dev/urandom 2>/dev/null | tr -d ' ' || echo "$RANDOM")"
ARCH_NAME="researchai-$SUFFIX.tar.gz"
PART_NAME=".researchai-$SUFFIX.tar.gz.part"
ARCHIVE="$BACKUP_DIR/$ARCH_NAME"

info "数据根目录  $DATA_ROOT"
info "业务库      $SQLITE_PATH"
info "归档输出    $ARCHIVE"
[ "$SKIP_INDEXES" = "1" ] && warn "按参数跳过索引目录（恢复后需要重建索引）"

if [ "$DRY_RUN" = "1" ]; then
	info "dry-run：不做任何写入。实际执行会先停止写入服务，再快照 SQLite/PDF/索引；默认结束后恢复原服务，--no-start 保持停写；--offline 要求调用者已停止写入"
	exit 0
fi

mkdir -p "$BACKUP_DIR"
# Prevent a second backup from restarting the writers while this snapshot is in progress.
LOCK="$BACKUP_DIR/.backup-lock"
mkdir "$LOCK" 2>/dev/null || die "已有备份正在运行（$LOCK），拒绝并发快照" 2
STAGE=""
cleanup() {
	local result=$?
	trap - EXIT
	set +e
	if [ -n "$STAGE" ]; then rm -rf "$STAGE" || result=2; fi
	rm -f "$BACKUP_DIR/$PART_NAME" || result=2
	if [ "${#WRITERS[@]}" -gt 0 ]; then
		if [ "$START_WRITERS" != "1" ]; then
			warn "按 --no-start 要求保持写入服务停止：${WRITERS[*]}"
		elif ! ( cd "$ROOT" && docker compose start "${WRITERS[@]}" ); then
			warn "备份结束后恢复服务失败，请手动 docker compose start ${WRITERS[*]}"
			result=2
		fi
	fi
	rmdir "$LOCK" 2>/dev/null || true
	exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
STAGE=$(mktemp -d "${TMPDIR:-/tmp}/researchai-backup.XXXXXX")

# The SQLite backup API alone does not give a consistent snapshot with Chroma/BM25.
# Stop both Go (HTTP writes, parser/cleanup workers) and RAG before taking any snapshot.
if [ "$OFFLINE" != "1" ]; then
	command -v docker >/dev/null 2>&1 || die "在线备份需要 Docker Compose 停止写入；原生服务请先停服，再显式使用 --offline" 2
	running=$( cd "$ROOT" && docker compose ps --status running --services ) || die "无法检查服务状态，拒绝不一致备份" 2
	while IFS= read -r name; do
		case "$name" in
		migrate) die "数据库迁移正在运行，请等待完成后备份" 2 ;;
		go-server|rag-python) WRITERS+=("$name") ;;
		esac
	done <<<"$running"
	if [ "${#WRITERS[@]}" -gt 0 ]; then
		info "停止文献写入、解析和索引清理：${WRITERS[*]}"
		( cd "$ROOT" && docker compose stop --timeout 90 "${WRITERS[@]}" ) || die "停服失败，拒绝开始快照" 2
	fi
	running=$( cd "$ROOT" && docker compose ps --status running --services ) || die "无法确认停服状态" 2
	if printf '%s\n' "$running" | grep -E '^(go-server|rag-python|migrate)$' >/dev/null; then
		die "写入服务仍在运行，拒绝开始快照" 2
	fi
else
	info "离线快照：调用者已确认目标没有原生服务或其他写入进程"
fi

# 1. Snapshot while all writers are stopped; keep them stopped through index packaging.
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
    tables = {row[0] for row in dst.execute("SELECT name FROM sqlite_master WHERE type='table'")}
finally:
    src.close()
    dst.close()
if check != "ok":
    raise SystemExit("备份库完整性检查失败: %s" % check)
if "projects" not in tables:
    raise SystemExit("备份库缺少 projects 表，源库可能不是业务库")
print("integrity_check = ok")
PY
ok "业务库已热备"

# 2. 原件与索引：与数据库处于同一个停写窗口。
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

# 3. 私有模型配置与环境快照：覆盖 DATA_ROOT/config 及外部 API_NODES_CONFIG；归档权限收紧到 0600。
API_NODES_INCLUDED=no
if [ -d "$CONFIG_DIR" ]; then
	info "打包 config（API_NODES_CONFIG 等私有模型配置）…"
	tar -czf "$STAGE/config.tar.gz" -C "$DATA_ROOT" config
	ok "config 已打包（归档内含模型密钥，注意保管）"
else
	warn "没有 config 目录，跳过"
fi

if [ -n "$API_NODES_CONFIG" ]; then
	case "$API_NODES_CONFIG" in
	/run/researchai/config/*)
		REL_NODES="${API_NODES_CONFIG#/run/researchai/config/}"
		if [ -f "$CONFIG_DIR/$REL_NODES" ]; then
			API_NODES_INCLUDED=yes
		else
			warn "容器路径 API_NODES_CONFIG=$API_NODES_CONFIG 对应的宿主机文件不存在：$CONFIG_DIR/$REL_NODES"
		fi
		;;
	*)
		if [ -f "$API_NODES_CONFIG" ]; then
			cp "$API_NODES_CONFIG" "$STAGE/api-nodes.snapshot"
			chmod 600 "$STAGE/api-nodes.snapshot" 2>/dev/null || true
			API_NODES_INCLUDED=yes
			ok "API_NODES_CONFIG 私有文件已快照（归档内含模型密钥，注意保管）"
		else
			warn "API_NODES_CONFIG 指向的文件不存在，跳过：$API_NODES_CONFIG"
		fi
		;;
	esac
fi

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
	printf 'db_driver=%s\n' "$DB_DRIVER"
	printf 'snapshot_mode=%s\n' "$([ "$OFFLINE" = "1" ] && echo offline || echo stopped-writers)"
	printf 'restart_writers=%s\n' "$START_WRITERS"
	printf 'db_bytes=%s\n' "$(wc -c <"$STAGE/db/$(basename "$SQLITE_PATH")")"
	printf 'indexes_included=%s\n' "$([ -f "$STAGE/indexes.tar.gz" ] && echo yes || echo no)"
	printf 'config_included=%s\n' "$([ -f "$STAGE/config.tar.gz" ] && echo yes || echo no)"
	printf 'api_nodes_included=%s\n' "$API_NODES_INCLUDED"
	if [ -n "$API_NODES_CONFIG" ]; then
		printf 'api_nodes_config=%s\n' "$API_NODES_CONFIG"
	fi
} >"$STAGE/MANIFEST"

( cd "$STAGE" && find . -type f ! -name SHA256SUMS -print0 | sort -z | xargs -0 sha256sum >SHA256SUMS )

# 4. 先写隐藏临时归档，等打包完整性 + 成员校验都通过再原子改名发布。
#    这样并发执行或中途失败都不会留下"看起来像归档但内容不全"的文件。
#    注意：tar 的读写都在 $BACKUP_DIR 内用相对名完成，避免 Windows 盘符路径被
#    GNU tar 当成"远程主机:路径"或被反斜杠转义弄坏。
info "写入临时归档…"
( cd "$BACKUP_DIR" && umask 077 && tar -czf "$PART_NAME" -C "$STAGE" . )
( cd "$BACKUP_DIR" && chmod 600 "$PART_NAME" 2>/dev/null || true )

( cd "$BACKUP_DIR" && tar -tzf "$PART_NAME" >/dev/null 2>&1 ) ||
	die "归档自检失败（gzip/tar 损坏），已保留原数据不动" 2
# 目录在 tar 列表里带尾部斜杠（./db/），文件不带，所以分开匹配。
# Consume the complete listing: grep -q can close the pipe early and cause tar
# to fail with SIGPIPE under pipefail even when the requested member exists.
member() { ( cd "$BACKUP_DIR" && tar -tzf "$PART_NAME" ) | grep -E "$1" >/dev/null; }
member '^\./db/?$' || die "归档缺少 db 目录，拒绝发布" 2
member '^\./SHA256SUMS$' || die "归档缺少校验和清单，拒绝发布" 2
member '^\./MANIFEST$' || die "归档缺少 MANIFEST，拒绝发布" 2

mv "$BACKUP_DIR/$PART_NAME" "$BACKUP_DIR/$ARCH_NAME"
if [ -n "$PATH_FILE" ]; then
	( umask 077; printf '%s\n' "$ARCHIVE" >"$PATH_FILE" )
fi
( cd "$BACKUP_DIR" && chmod 600 "$ARCH_NAME" 2>/dev/null || true )
ok "归档已生成：${ARCHIVE}（$(du -h "$ARCHIVE" | cut -f1)）"

# 5. 保留策略：只留最近 KEEP 个，避免磁盘被备份吃满。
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
