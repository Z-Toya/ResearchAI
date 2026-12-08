#!/usr/bin/env python3
"""运维脚本的回归测试（对应 PR #4 的审查意见）。

覆盖场景：
  R1 停服失败 -> 退出非零，目标库、PDF、索引保持原样
  R2 --target 时的安全备份覆盖"真正会被覆盖的目录"，且能还原目标原有数据
  R3 归档校验和正确但课题数为 0 -> 退出非零，现场数据完整
  R4 归档被篡改 -> 退出非零，现场数据完整
  R5 健康检查持续 503 -> 退出非零
  R6 健康检查最后一次重试成功 -> 退出 0
  B1 同一秒两次备份都留下独立归档，且两份都能独立恢复
  B2 DB_DRIVER=postgres -> 退出非零，不产出归档
  O1 检索停掉时问答以 SSE 终态 failed/50201 收尾 -> 演练通过
  O2 问答仍返回 completed -> 演练失败
  O3 检索服务没能恢复 -> 演练退出非零
  D1 健康探测使用 .env 里的 HTTP_PORT
  D2 --rollback 同时恢复镜像与前端产物

实现方式：把 scripts/ 复制到沙箱仓库，docker / npm 用桩程序，HTTP 用一个进程内的
假服务端，全部断言走脚本的真实退出码与真实文件内容。

用法：python tests/ops/test_ops.py [-v]
"""

import http.server
import json
import os
import shutil
import socket
import sqlite3
import stat
import subprocess
import sys
import tempfile
import tarfile
from contextlib import closing
import threading
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SCRIPTS = ROOT / "scripts"
VERBOSE = "-v" in sys.argv

passed = 0
failed = 0


def report(name, ok, detail=""):
    global passed, failed
    if ok:
        passed += 1
        print("  PASS  {}".format(name))
    else:
        failed += 1
        print("  FAIL  {}".format(name))
        if detail:
            for line in detail.strip().splitlines()[:40]:
                print("        " + line)


def run(cmd, env=None, cwd=None):
    merged = os.environ.copy()
    merged.update(env or {})
    merged.setdefault("PYTHONIOENCODING", "utf-8")
    # Windows searches System32 before a child-only PATH and can accidentally
    # launch WSL's bash.exe. Resolve the intended executable explicitly.
    cmd = [shutil.which(cmd[0], path=merged.get("PATH")) or cmd[0]] + list(cmd[1:])
    proc = subprocess.run(cmd, env=merged, cwd=cwd, capture_output=True, text=True,
                          encoding="utf-8", errors="replace")
    output = (proc.stdout or "") + (proc.stderr or "")
    if VERBOSE:
        print("    $ {}".format(" ".join(cmd)))
        if output.strip():
            print("      " + output.strip().replace("\n", "\n      "))
    return proc.returncode, output


def new_archive(box, label="准备归档"):
    """跑一次备份并返回最新归档；失败时把真实报错打出来（Windows 上偶发文件占用会重试）。"""
    last = ""
    for _ in range(3):
        rc, out = box.backup()
        last = out
        archives = sorted(box.backups.glob("researchai-*.tar.gz"))
        if rc == 0 and archives:
            return archives[-1]
        time.sleep(0.4)
    report(label + " 失败", False, last)
    return None


# --------------------------------------------------------------------------- 环境搭建

DOCKER_STUB = """#!/usr/bin/env bash
[ -n "${STUB_DOCKER_LOG:-}" ] && echo "$*" >>"$STUB_DOCKER_LOG"
if [ "${1:-}" = "compose" ]; then shift; fi
case "${1:-}" in
  stop)
    [ "${STUB_DOCKER_STOP_RC:-0}" = "0" ] || exit "$STUB_DOCKER_STOP_RC"
    # Simulate the final transaction committed while graceful shutdown drains.
    if [ -n "${STUB_DOCKER_STOP_HOOK:-}" ]; then
      "$PYTHON" "$STUB_DOCKER_STOP_HOOK" || exit 1
    fi
    [ -z "${STUB_DOCKER_STATE:-}" ] || touch "$STUB_DOCKER_STATE"
    echo "stub: compose stop" ;;
  start)
    [ "${STUB_DOCKER_START_RC:-0}" = "0" ] || exit "$STUB_DOCKER_START_RC"
    [ -z "${STUB_DOCKER_STATE:-}" ] || rm -f "$STUB_DOCKER_STATE"
    echo "stub: compose start" ;;
  up)
    if [ -n "${STUB_DOCKER_UP_HOOK:-}" ]; then "$PYTHON" "$STUB_DOCKER_UP_HOOK" || exit 1; fi
    echo "stub: compose up"; exit "${STUB_DOCKER_UP_RC:-0}" ;;
  config) exit 0 ;;
  version) exit 0 ;;
  image)  exit "${STUB_DOCKER_IMAGE_RC:-0}" ;;
  ps)
    if [ ! -f "${STUB_DOCKER_STATE:-/nonexistent}" ]; then
      printf '%s\n' "${STUB_DOCKER_RUNNING-go-server
rag-python}"
    fi ;;
  logs) echo "stub: compose ${1:-}"; exit 0 ;;
  *) exit 0 ;;
esac
"""

NPM_STUB = """#!/usr/bin/env bash
if [ "${1:-}" = "run" ] && [ "${2:-}" = "build" ]; then
  if [ -n "${STUB_NPM_BUILD_HOOK:-}" ]; then "$PYTHON" "$STUB_NPM_BUILD_HOOK" || exit 1; fi
  mkdir -p "$NPM_DIST"
  printf '%s' "${NPM_PAGE_VERSION:-built}" >"$NPM_DIST/index.html"
  echo "stub: npm run build -> ${NPM_PAGE_VERSION:-built}"
  exit 0
fi
exit 0
"""


class State(object):
    def __init__(self):
        self.rag = True
        self.qa = "failed"
        self.health_fail_first = 0
        self.health_hits = 0
        self.down_hits = 0
        self.recover_after = None

    def reset_outage(self, rag, recover_after=None):
        self.rag = rag
        self.down_hits = 0
        self.recover_after = recover_after
        self.health_fail_first = 0


def make_server(state):
    class Handler(http.server.BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def _json(self, code, payload):
            body = json.dumps(payload, separators=(",", ":")).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_GET(self):
            if self.path == "/health":
                state.health_hits += 1
                if state.health_fail_first > 0:
                    state.health_fail_first -= 1
                    return self._json(503, {"db": "ok", "rag_service": "unavailable"})
                if not state.rag:
                    state.down_hits += 1
                    if state.recover_after and state.down_hits >= state.recover_after:
                        state.rag = True
                if state.rag:
                    return self._json(200, {"db": "ok", "rag_service": "ok"})
                return self._json(503, {"db": "ok", "rag_service": "unavailable"})
            if self.path == "/livez":
                return self._json(200, {"status": "ok"})
            if self.path == "/api/v1/projects":
                return self._json(200, {"code": 0, "data": [{"id": "proj-a"}]})
            if self.path.startswith("/api/v1/projects/") and self.path.endswith("/papers"):
                return self._json(200, {"code": 0, "data": [{"id": "p1", "parse_status": "ready", "is_sample": False}]})
            return self._json(404, {"code": 40401})

        def do_POST(self):
            length = int(self.headers.get("Content-Length") or 0)
            self.rfile.read(length)
            if self.path == "/api/v1/auth/login":
                return self._json(200, {"code": 0, "data": {"token": "test-token"}})
            if self.path.endswith("/qa/stream"):
                if state.qa == "failed":
                    frames = (
                        'event: trace\ndata: {"step":1,"name":"任务识别","status":"done"}\n\n'
                        'event: trace\ndata: {"step":2,"name":"课题检索","status":"done"}\n\n'
                        'event: done\ndata: {"status":"failed","code":50201,"message_id":"m1"}\n\n'
                    )
                else:
                    frames = (
                        'event: trace\ndata: {"step":1,"name":"任务识别","status":"done"}\n\n'
                        'event: delta\ndata: {"text":"ok"}\n\n'
                        'event: done\ndata: {"status":"completed","code":0,"message_id":"m1"}\n\n'
                    )
                body = frames.encode()
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                return None
            return self._json(404, {"code": 40401})

    return Handler


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def seed_db(path, projects=2, papers=1):
    conn = sqlite3.connect(path)
    conn.executescript(
        """
        CREATE TABLE projects(id TEXT PRIMARY KEY, name TEXT);
        CREATE TABLE papers(id TEXT PRIMARY KEY, project_id TEXT);
        CREATE TABLE paper_pages(id TEXT PRIMARY KEY, project_id TEXT);
        CREATE TABLE experiments(id TEXT PRIMARY KEY, project_id TEXT);
        CREATE TABLE qa_messages(id TEXT PRIMARY KEY, project_id TEXT);
        """
    )
    for i in range(projects):
        conn.execute("INSERT INTO projects(id,name) VALUES(?,?)", ("proj-%d" % i, "P%d" % i))
    for i in range(papers):
        conn.execute("INSERT INTO papers(id,project_id) VALUES(?,?)", ("paper-%d" % i, "proj-0"))
        conn.execute("INSERT INTO paper_pages(id,project_id) VALUES(?,?)", ("page-%d" % i, "proj-0"))
    conn.commit()
    conn.close()


def db_projects(path):
    conn = sqlite3.connect(path)
    try:
        return conn.execute("SELECT COUNT(*) FROM projects").fetchone()[0]
    finally:
        conn.close()


def file_digest(path):
    import hashlib

    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


class Sandbox(object):
    def __init__(self):
        self.dir = Path(tempfile.mkdtemp(prefix="ops-test-"))
        self.repo = self.dir / "repo"
        self.bin = self.dir / "bin"
        self.data = self.dir / "data"
        self.backups = self.dir / "backups"
        self.docker_log = self.dir / "docker-calls.log"
        for path in (self.repo / "scripts", self.repo / "frontend" / "dist", self.bin,
                     self.data / "db", self.data / "uploads" / "proj-0",
                     self.data / "indexes" / "chroma", self.backups):
            path.mkdir(parents=True, exist_ok=True)

        for name in ("backup.sh", "restore.sh", "deploy.sh", "offline_drill.sh", "readiness.py"):
            src = SCRIPTS / name
            if src.exists():
                shutil.copy2(src, self.repo / "scripts" / name)

        (self.repo / ".env").write_text(
            "DATA_ROOT={}\nSQLITE_PATH={}\nDB_NAME=research_ai.db\nBACKUP_DIR={}\nHTTP_PORT={}\nHTTP_BIND=127.0.0.1\n".format(
                self.data, self.data / "db" / "research_ai.db", self.backups, 0
            ),
            encoding="utf-8",
        )

        docker = self.bin / "docker"
        docker.write_bytes(DOCKER_STUB.encode("utf-8"))
        docker.chmod(docker.stat().st_mode | stat.S_IEXEC)
        npm = self.bin / "npm"
        npm.write_bytes(NPM_STUB.encode("utf-8"))
        npm.chmod(npm.stat().st_mode | stat.S_IEXEC)

    def env(self, **extra):
        self.docker_log.write_text("", encoding="utf-8")
        stopped = self.dir / "services-stopped"
        if stopped.exists():
            stopped.unlink()
        base = {
            "PATH": "{}{}{}".format(self.bin, os.pathsep, os.environ.get("PATH", "")),
            "PYTHON": sys.executable,
            "TMPDIR": str(self.dir / "tmp"),
            "STUB_DOCKER_LOG": str(self.docker_log),
            "STUB_DOCKER_STATE": str(stopped),
        }
        (self.dir / "tmp").mkdir(exist_ok=True)
        base.update({k: str(v) for k, v in extra.items()})
        return base

    def docker_calls(self):
        if not self.docker_log.exists():
            return []
        return [line.strip() for line in self.docker_log.read_text(encoding="utf-8").splitlines() if line.strip()]

    def reset(self, projects=2, papers=1):
        shutil.rmtree(self.data, ignore_errors=True)
        for path in (self.data / "db", self.data / "uploads" / "proj-0", self.data / "indexes" / "chroma"):
            path.mkdir(parents=True, exist_ok=True)
        seed_db(self.data / "db" / "research_ai.db", projects, papers)
        (self.data / "uploads" / "proj-0" / "paper-0.pdf").write_bytes(b"%PDF-1.4 seed")
        (self.data / "indexes" / "chroma" / "keep.bin").write_bytes(b"chroma")
        shutil.rmtree(self.backups, ignore_errors=True)
        self.backups.mkdir(parents=True, exist_ok=True)

    def backup(self, **extra):
        return run(["bash", str(self.repo / "scripts" / "backup.sh")], self.env(**extra))

    def restore(self, archive, *args, **extra):
        return run(["bash", str(self.repo / "scripts" / "restore.sh"), str(archive)] + list(args), self.env(**extra))

    def snapshot(self):
        return {
            "db": file_digest(self.data / "db" / "research_ai.db"),
            "pdf": (self.data / "uploads" / "proj-0" / "paper-0.pdf").read_bytes(),
            "index": sorted(p.name for p in (self.data / "indexes" / "chroma").iterdir()),
        }


def rebuild_archive(archive, mutate, tmpdir):
    """解包 -> 改内容 -> 重新打包（保留/更新 SHA256SUMS），用于构造异常归档。"""
    stage = Path(tempfile.mkdtemp(dir=str(tmpdir)))
    subprocess.run(["tar", "-xzf", str(archive), "-C", str(stage)], check=True)
    mutate(stage)
    sums = stage / "SHA256SUMS"
    if sums.exists():
        sums.unlink()
    files = sorted(p for p in stage.rglob("*") if p.is_file())
    lines = []
    for path in files:
        import hashlib

        rel = "./" + path.relative_to(stage).as_posix()
        lines.append("{}  {}".format(hashlib.sha256(path.read_bytes()).hexdigest(), rel))
    (stage / "SHA256SUMS").write_text("\n".join(lines) + "\n", encoding="utf-8")
    out = Path(tempfile.mkdtemp(dir=str(tmpdir))) / "modified.tar.gz"
    subprocess.run(["tar", "-czf", str(out), "-C", str(stage), "."], check=True)
    return out


# --------------------------------------------------------------------------- 用例

def test_backup_quiesces_writers(box):
    box.reset()
    rc, out = box.backup()
    calls = box.docker_calls()
    archive = next(box.backups.glob("researchai-*.tar.gz"), None)
    manifest = ""
    if archive:
        with tarfile.open(archive) as tf:
            manifest = tf.extractfile("./MANIFEST").read().decode("utf-8", errors="replace")
    report("B3 备份前停写并确认停服、快照后恢复原服务",
           rc == 0 and calls == ["compose ps --status running --services",
                                "compose stop --timeout 90 go-server rag-python",
                                "compose ps --status running --services",
                                "compose start go-server rag-python"]
           and "snapshot_mode=stopped-writers" in manifest, out + str(calls))

    box.reset()
    rc, out = box.backup(STUB_DOCKER_STOP_RC="1")
    report("B4 停写失败不发布归档",
           rc != 0 and not list(box.backups.glob("researchai-*.tar.gz")), out)

    box.reset()
    (box.data / "db" / "research_ai.db").write_bytes(b"broken database")
    rc, out = box.backup()
    report("B5 快照失败仍恢复原服务并清理备份锁",
           rc != 0 and "compose start go-server rag-python" in box.docker_calls()
           and not (box.backups / ".backup-lock").exists()
           and not list(box.backups.glob("researchai-*.tar.gz")), out)

    box.reset()
    rc, out = box.backup(STUB_DOCKER_RUNNING="rag-python")
    report("B6 不拉起备份前已经停止的 Go 服务",
           rc == 0 and "compose start rag-python" in box.docker_calls()
           and not any("start go-server" in call for call in box.docker_calls()), out)


def test_backup_unique_and_independent(box):
    box.reset()
    first = new_archive(box, "B1 第一次备份")
    second = new_archive(box, "B1 第二次备份")
    if first is None or second is None:
        return
    archives = sorted(box.backups.glob("researchai-*.tar.gz"))
    report("B1 同一秒两次备份互不覆盖",
           len(archives) == 2 and first != second,
           "archives={}".format([a.name for a in archives]))

    ok_all = True
    for archive in archives:
        target = box.dir / ("restore-" + archive.stem)
        shutil.copytree(box.data, target)
        (target / "db" / "research_ai.db").write_bytes(b"placeholder")
        rc, out = box.restore(archive, "--target", target, "--no-safety", "--no-start")
        if rc != 0 or db_projects(target / "db" / "research_ai.db") != 2:
            ok_all = False
            report("B1-{} 独立恢复".format(archive.name), False, out)
    report("B1 每份归档都能独立恢复", ok_all, "")


def test_deploy_keeps_final_snapshot_write_barrier(box, state):
    box.reset()
    (box.repo / ".env").write_text(
        "DATA_ROOT={}\nSQLITE_PATH={}\nDB_NAME=research_ai.db\nBACKUP_DIR={}\nHTTP_PORT={}\nHTTP_BIND=127.0.0.1\n".format(
            box.data, box.data / "db/research_ai.db", box.backups, state.port), encoding="utf-8")
    hook = box.dir / "assert-maintenance.py"
    hook.write_text(
        "import os\nfrom pathlib import Path\n"
        "assert Path(os.environ['STUB_DOCKER_STATE']).exists(), 'writers resumed after final snapshot'\n"
        "with open(os.environ['MAINTENANCE_PROBES'],'a') as f: f.write('stopped\\n')\n", encoding="utf-8")
    probes = box.dir / "maintenance-probes"
    rc, out = run(["bash", str(box.repo / "scripts/deploy.sh")], box.env(
        NPM_DIST=str(box.repo / "frontend/dist"), NPM_PAGE_VERSION="new", HEALTH_TIMEOUT="10",
        STUB_NPM_BUILD_HOOK=str(hook), STUB_DOCKER_UP_HOOK=str(hook), MAINTENANCE_PROBES=str(probes)))
    calls = box.docker_calls()
    report("D8 最终备份后前端构建及新容器启动前持续停写",
           rc == 0 and probes.exists() and probes.read_text().splitlines() == ["stopped", "stopped"]
           and not any(call.startswith("compose start") for call in calls), out + str(calls))


def test_backup_rejects_postgres(box):
    box.reset()
    rc, out = box.backup(DB_DRIVER="postgres")
    archives = list(box.backups.glob("researchai-*.tar.gz"))
    report("B2 DB_DRIVER=postgres 明确报错且不产出归档",
           rc != 0 and not archives and "postgres" in out.lower(), out)


def test_backup_and_restore_private_api_nodes_config(box):
    """B3：DATA_ROOT/config 与外部 API_NODES_CONFIG 私有文件应纳入备份归档并支持还原。"""
    box.reset()
    config_dir = box.data / "config"
    config_dir.mkdir(parents=True, exist_ok=True)
    nodes_text = "deepseek:\n  base_url: https://private-node.invalid/v1\n  api_key: fixture-secret\n  chat_model: deepseek-chat\n  reasoner_model: deepseek-reasoner\n"
    (config_dir / "api-nodes.yaml").write_text(nodes_text, encoding="utf-8")

    rc, out = box.backup(API_NODES_CONFIG="/run/researchai/config/api-nodes.yaml")
    archives = sorted(box.backups.glob("researchai-*.tar.gz"))
    ok_container = rc == 0 and bool(archives)
    manifest_text = ""
    if ok_container:
        stage = Path(tempfile.mkdtemp(dir=str(box.dir)))
        subprocess.run(["tar", "-xzf", str(archives[-1]), "-C", str(stage)], check=True)
        manifest_text = (stage / "MANIFEST").read_text(encoding="utf-8", errors="replace")
        ok_container = (
            (stage / "config.tar.gz").is_file()
            and "config_included=yes" in manifest_text
            and "api_nodes_included=yes" in manifest_text
        )
    target = box.dir / "restore-config-target"
    (target / "db").mkdir(parents=True, exist_ok=True)
    seed_db(target / "db" / "research_ai.db", 1)
    if ok_container:
        r_rc, r_out = box.restore(archives[-1], "--target", target, "--no-safety", "--no-start")
        restored = target / "config" / "api-nodes.yaml"
        ok_container = r_rc == 0 and restored.is_file() and restored.read_text(encoding="utf-8") == nodes_text
        out = out + "\n" + r_out
    report("B3 DATA_ROOT/config 下 API_NODES_CONFIG 随归档备份并完整还原",
           ok_container, manifest_text + "\n" + out)

    # 外部宿主机路径指向的 API_NODES_CONFIG 也应打入 api-nodes.snapshot 且校验通过
    box.reset()
    external_nodes = box.dir / "external-api-nodes.yaml"
    external_nodes.write_text(nodes_text, encoding="utf-8")
    rc2, out2 = box.backup(API_NODES_CONFIG=str(external_nodes))
    archives2 = sorted(box.backups.glob("researchai-*.tar.gz"))
    ok_external = rc2 == 0 and bool(archives2)
    if ok_external:
        stage2 = Path(tempfile.mkdtemp(dir=str(box.dir)))
        subprocess.run(["tar", "-xzf", str(archives2[-1]), "-C", str(stage2)], check=True)
        snap = stage2 / "api-nodes.snapshot"
        manifest2 = (stage2 / "MANIFEST").read_text(encoding="utf-8", errors="replace")
        ok_external = (
            snap.is_file()
            and snap.read_text(encoding="utf-8") == nodes_text
            and "api_nodes_included=yes" in manifest2
        )
        target2 = box.dir / "restore-external-target"
        (target2 / "db").mkdir(parents=True, exist_ok=True)
        seed_db(target2 / "db" / "research_ai.db", 1)
        r2_rc, r2_out = box.restore(archives2[-1], "--target", target2, "--no-safety", "--no-start")
        ok_external = ok_external and r2_rc == 0
        out2 = out2 + "\n" + r2_out
    report("B3 外部宿主机路径 API_NODES_CONFIG 写入归档快照且通过校验",
           ok_external, out2)


def test_restore_corrupt_archive(box):
    box.reset()
    archive = new_archive(box)
    if archive is None:
        return
    bad = archive.parent / "corrupt.tar.gz"
    data = bytearray(archive.read_bytes())
    data[-200:-190] = b"0123456789"
    bad.write_bytes(bytes(data))
    before = box.snapshot()
    rc, out = box.restore(bad, "--no-safety", "--no-start")
    report("R4 归档被篡改 -> 非零退出且现场数据完整",
           rc != 0 and box.snapshot() == before, "rc={}\n{}".format(rc, out))


def test_restore_empty_db_archive(box, state):
    box.reset()
    archive = new_archive(box)
    if archive is None:
        return

    def mutate(stage):
        db = next((stage / "db").glob("*.db"))
        conn = sqlite3.connect(str(db))
        conn.execute("DELETE FROM projects")
        conn.commit()
        conn.close()

    bad = rebuild_archive(archive, mutate, box.dir)
    before = box.snapshot()
    rc, out = box.restore(bad, "--no-safety", "--no-start")
    report("R3 校验和正确但课题数为 0 -> 非零退出且现场数据完整",
           rc != 0 and box.snapshot() == before, "rc={}\n{}".format(rc, out))


def test_restore_stop_failure(box):
    box.reset()
    archive = new_archive(box)
    if archive is None:
        return
    before = box.snapshot()
    rc, out = box.restore(archive, "--no-safety", "--no-start", STUB_DOCKER_STOP_RC="1")
    report("R1 停服失败 -> 非零退出且目标库/PDF/索引保持原样",
           rc != 0 and box.snapshot() == before, "rc={}\n{}".format(rc, out))


def test_restore_safety_backup_targets_target(box):
    box.reset(projects=2)
    other = box.dir / "other-data"
    (other / "db").mkdir(parents=True, exist_ok=True)
    seed_db(other / "db" / "research_ai.db", 7)
    archive = new_archive(box)
    if archive is None:
        return
    box.backups.mkdir(exist_ok=True)

    rc, out = box.restore(archive, "--target", other, "--no-start")
    safety = sorted(box.backups.glob("researchai-*.tar.gz"))
    ok_flag = rc == 0
    detail = "rc={}\n{}".format(rc, out)
    if ok_flag:
        # 安全备份里应当出现目标目录原有的 7 个课题，而不是默认目录的 2 个
        candidates = [a for a in safety if a != archive]
        found = []
        for candidate in candidates:
            stage = Path(tempfile.mkdtemp(dir=str(box.dir)))
            subprocess.run(["tar", "-xzf", str(candidate), "-C", str(stage)], check=True)
            db = next((stage / "db").glob("*.db"), None)
            if db is not None:
                found.append(db_projects(db))
        ok_flag = 7 in found
        detail += "\n安全备份里的课题数={}".format(found)
    report("R2 --target 时的安全备份覆盖目标目录", ok_flag, detail)
    report("R2 恢复后目标库为归档内容", db_projects(other / "db" / "research_ai.db") == 2,
           "目标课题数={}".format(db_projects(other / "db" / "research_ai.db")))


def test_restore_health_gate(box, state):
    box.reset()
    archive = new_archive(box)
    if archive is None:
        return
    state.reset_outage(False)
    rc, out = box.restore(archive, "--no-safety", "--health-timeout", "4",
                          HEALTH_URL="http://127.0.0.1:{}/health".format(state.port))
    report("R5 健康检查持续 503 -> 非零退出", rc != 0, "rc={}\n{}".format(rc, out))

    state.reset_outage(True)
    state.health_fail_first = 1
    rc, out = box.restore(archive, "--no-safety", "--health-timeout", "20",
                          HEALTH_URL="http://127.0.0.1:{}/health".format(state.port))
    report("R6 最后一次重试恢复成功 -> 退出 0", rc == 0, "rc={}\n{}".format(rc, out))
    state.reset_outage(True)


def test_restore_offline_target_never_touches_services(box, state):
    """R7 离线恢复：--target 到别的目录时，绝不能停掉/启动正在运行的服务。"""
    box.reset()
    archive = new_archive(box)
    if archive is None:
        return
    other = box.dir / "offline-target"
    (other / "db").mkdir(parents=True, exist_ok=True)
    seed_db(other / "db" / "research_ai.db", 3)
    live_before = file_digest(box.data / "db" / "research_ai.db")
    rc, out = box.restore(archive, "--target", other, "--no-safety")
    calls = box.docker_calls()
    report("R7 离线恢复（--target）完全不碰 docker、生产库不变",
           rc == 0 and calls == [] and file_digest(box.data / "db" / "research_ai.db") == live_before
           and db_projects(other / "db" / "research_ai.db") == 2,
           "rc={} calls={} 生产库课题数={} 离线库课题数={}\n{}".format(
               rc, calls, db_projects(box.data / "db" / "research_ai.db"),
               db_projects(other / "db" / "research_ai.db"), out))


def test_restore_exported_data_root_offline(box, state):
    """R10：DATA_ROOT 已在终端/部署脚本里 export 时，--target 仍必须走离线恢复。"""
    box.reset()
    archive = new_archive(box)
    if archive is None:
        return
    other = box.dir / "exported-target"
    (other / "db").mkdir(parents=True, exist_ok=True)
    seed_db(other / "db" / "research_ai.db", 5)
    live_before = file_digest(box.data / "db" / "research_ai.db")
    rc, out = box.restore(archive, "--target", other, "--no-safety",
                          DATA_ROOT=str(box.data))  # 模拟 export DATA_ROOT=/线上目录
    calls = box.docker_calls()
    report("R10 已导出 DATA_ROOT 时，离线恢复仍不调用 docker、生产库不变",
           rc == 0 and calls == [] and file_digest(box.data / "db" / "research_ai.db") == live_before
           and db_projects(other / "db" / "research_ai.db") == 2,
           "rc={} calls={} 生产课题数={} 备用课题数={}\n{}".format(
               rc, calls, db_projects(box.data / "db" / "research_ai.db"),
               db_projects(other / "db" / "research_ai.db"), out))


def test_restore_live_manages_services(box, state):
    """R8 线上恢复：停服 → 恢复 → 起服 → 健康门禁，四件都要发生。"""
    box.reset()
    archive = new_archive(box)
    if archive is None:
        return
    state.reset_outage(True)
    rc, out = box.restore(archive, "--no-safety", "--health-timeout", "15",
                          HEALTH_URL="http://127.0.0.1:{}/health".format(state.port))
    calls = box.docker_calls()
    has_stop = any(c.startswith("compose stop") for c in calls)
    has_up = any(c.startswith("compose up") for c in calls)
    report("R8 线上恢复：停服→恢复→起服→健康检查",
           rc == 0 and has_stop and has_up,
           "rc={} calls={}\n{}".format(rc, calls, out))


def test_restore_live_no_start_keeps_services_down(box, state):
    """R9 线上恢复 + --no-start：停服但不起服，并且必须给出明确警告。"""
    box.reset()
    archive = new_archive(box)
    if archive is None:
        return
    rc, out = box.restore(archive, "--no-safety", "--no-start")
    calls = box.docker_calls()
    has_stop = any(c.startswith("compose stop") for c in calls)
    has_up = any(c.startswith("compose up") for c in calls)
    report("R9 线上 --no-start：停服但不起服并给出警告",
           rc == 0 and has_stop and not has_up and "仍处于停止状态" in out,
           "rc={} calls={}\n{}".format(rc, calls, out))


def test_drill_sse(box, state):
    base = "http://127.0.0.1:{}".format(state.port)
    env = dict(BASE_URL=base, ACCESS_TOKEN="test-token", HEALTH_TIMEOUT="10")

    state.reset_outage(False, recover_after=3)
    state.qa = "failed"
    rc, out = run(["bash", str(box.repo / "scripts" / "offline_drill.sh")], box.env(**env))
    report("O1 检索停掉时 SSE 以 failed/50201 收尾 -> 演练通过", rc == 0, "rc={}\n{}".format(rc, out))

    state.reset_outage(False, recover_after=3)
    state.qa = "completed"
    rc, out = run(["bash", str(box.repo / "scripts" / "offline_drill.sh")], box.env(**env))
    report("O2 问答仍返回 completed -> 演练失败", rc != 0, "rc={}\n{}".format(rc, out))

    state.reset_outage(False)
    state.qa = "failed"
    rc, out = run(["bash", str(box.repo / "scripts" / "offline_drill.sh")],
                  box.env(STUB_DOCKER_START_RC="1", STUB_DOCKER_UP_RC="1", **env))
    report("O3 检索服务没能恢复 -> 演练退出非零", rc != 0, "rc={}\n{}".format(rc, out))
    state.reset_outage(True)


def test_deploy_port_and_dist_rollback(box, state):
    box.reset()
    db_path = box.data / "db" / "research_ai.db"
    db_path.unlink()
    with closing(sqlite3.connect(str(db_path))) as db:
        for migration in sorted((SCRIPTS.parent / "backend-go" / "migrations").glob("*.sql")):
            if int(migration.name.split("_", 1)[0]) <= 9:
                db.executescript(migration.read_text(encoding="utf-8"))
        db.executescript("INSERT INTO users(id,login_name,name,role) VALUES('u1','u1','student','student'); INSERT INTO projects(id,code,student_id,name) VALUES('p1','P1','u1','project')")
        db.executescript("CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY); INSERT INTO schema_migrations VALUES(9)")
    (box.repo / "frontend" / "dist" / "index.html").write_text("v1", encoding="utf-8")
    (box.repo / ".env").write_text(
        "DATA_ROOT={}\nSQLITE_PATH={}\nDB_NAME=research_ai.db\nBACKUP_DIR={}\nHTTP_PORT={}\nHTTP_BIND=127.0.0.1\n".format(
            box.data, box.data / "db" / "research_ai.db", box.backups, state.port
        ),
        encoding="utf-8",
    )
    env = dict(NPM_DIST=str(box.repo / "frontend" / "dist"), NPM_PAGE_VERSION="v2", HEALTH_TIMEOUT="10")
    rc, out = run(["bash", str(box.repo / "scripts" / "deploy.sh")], box.env(**env))
    page = (box.repo / "frontend" / "dist" / "index.html").read_text(encoding="utf-8")
    report("D1 健康探测使用 .env 里的 HTTP_PORT", rc == 0 and state.health_hits > 0,
           "rc={} hits={}\n{}".format(rc, state.health_hits, out))
    report("D1 部署后页面为新版本", page == "v2", "page={}".format(page))

    # Simulate the new release's migration and new writes. Rollback must restore the
    # pre-deployment archive, rather than merely lower the recorded schema version.
    with closing(sqlite3.connect(str(db_path))) as db:
        db.executescript((SCRIPTS.parent / "backend-go" / "migrations" / "010_sessions_favorites.sql").read_text(encoding="utf-8"))
        db.executescript("INSERT INTO schema_migrations VALUES(10); CREATE TABLE v10_only(id TEXT); INSERT INTO v10_only VALUES('new-data')")
    (box.data / "uploads" / "proj-0" / "paper-0.pdf").write_bytes(b"new-version-pdf")

    rc, out = run(["bash", str(box.repo / "scripts" / "deploy.sh"), "--rollback",
                   "--skip-frontend"], box.env(**env))
    page = (box.repo / "frontend" / "dist" / "index.html").read_text(encoding="utf-8")
    report("D2 --rollback 同时恢复前端产物", rc == 0 and page == "v1",
           "rc={} page={}\n{}".format(rc, page, out))
    with closing(sqlite3.connect(str(db_path))) as db:
        version = db.execute("SELECT MAX(version) FROM schema_migrations").fetchone()[0]
        new_table = db.execute("SELECT COUNT(*) FROM sqlite_master WHERE name='v10_only'").fetchone()[0]
    calls = box.docker_calls()
    report("D3 --rollback 真实恢复v9旧库，移除v10新增表与新增数据", rc == 0 and version == 9 and new_table == 0, out)
    report("D4 数据恢复后才启动旧程序", any(x.startswith("compose stop ") for x in calls) and
           calls.index(next(x for x in calls if x.startswith("compose stop "))) < calls.index("compose up -d --no-build"), str(calls))
    report("D5 同时恢复旧版PDF", (box.data / "uploads" / "proj-0" / "paper-0.pdf").read_bytes() == b"%PDF-1.4 seed", out)

    # Safety backups must preserve writes made after migration for later recovery.
    found_v10_backup = False
    for archive in box.backups.glob("researchai-*.tar.gz"):
        with tarfile.open(str(archive)) as tf:
            member = next((m for m in tf.getmembers() if m.name.endswith("/db/research_ai.db")), None)
            if member:
                temp_db = box.dir / "safety-check.db"
                temp_db.write_bytes(tf.extractfile(member).read())
                with closing(sqlite3.connect(str(temp_db))) as db:
                    found_v10_backup |= db.execute("SELECT MAX(version) FROM schema_migrations").fetchone()[0] == 10
    report("D6 恢复前安全备份保留v10新增数据", found_v10_backup)


def test_rollback_requires_database_archive(box):
    box.reset()
    state_file = box.repo / ".runtime" / "deploy-state"
    state_file.parent.mkdir(exist_ok=True)
    state_file.write_text("prev_go_image=old-go\nprev_rag_image=old-rag\n", encoding="utf-8")
    before = box.snapshot()
    rc, out = run(["bash", str(box.repo / "scripts" / "deploy.sh"), "--rollback"], box.env())
    report("D7 缺少旧库备份时拒绝只回滚镜像", rc != 0 and before == box.snapshot() and not box.docker_calls(), out)


def test_final_backup_includes_shutdown_write(box):
    box.reset()
    archive = new_archive(box)
    if archive is None:
        return
    hook = box.dir / "last-writer.py"
    db_path = box.data / "db" / "research_ai.db"
    hook.write_bytes(("import sqlite3\nfrom contextlib import closing\n"
                      "with closing(sqlite3.connect(" + repr(str(db_path)) + ")) as db:\n"
                      " db.execute(\"INSERT INTO projects VALUES('shutdown-write','last committed write')\")\n"
                      " db.commit()\n").encode("utf-8"))
    rc, out = box.restore(archive, "--no-start", STUB_DOCKER_STOP_HOOK=str(hook))
    captured = False
    for candidate in box.backups.glob("researchai-*.tar.gz"):
        if candidate == archive:
            continue
        with tarfile.open(str(candidate)) as tf:
            member = next(m for m in tf.getmembers() if m.name.endswith("/db/research_ai.db"))
            temp_db = box.dir / "last-write-check.db"
            temp_db.write_bytes(tf.extractfile(member).read())
        with closing(sqlite3.connect(str(temp_db))) as db:
            captured |= db.execute("SELECT COUNT(*) FROM projects WHERE id='shutdown-write'").fetchone()[0] == 1
    with closing(sqlite3.connect(str(db_path))) as db:
        rolled_back = db.execute("SELECT COUNT(*) FROM projects WHERE id='shutdown-write'").fetchone()[0] == 0
    report("R11 停服完成前最后提交的写入保留在最终安全备份", rc == 0 and rolled_back and captured,
           "rc={} captured={} rolled_back={}\n{}".format(rc, captured, rolled_back, out))
    report("R12 停止所有受管写入者包括migrate，且no-start不重启", "compose stop go-server rag-python migrate" in box.docker_calls() and
           not any(x.startswith(("compose up", "compose start")) for x in box.docker_calls()), str(box.docker_calls()))


def test_final_backup_failure_keeps_services_stopped(box):
    box.reset()
    archive = new_archive(box)
    if archive is None:
        return
    before = box.snapshot()
    # Fail the backup only after an otherwise successful stop. No replacement or
    # automatic restart may happen once the final data capture failed.
    backup = box.repo / "scripts" / "backup.sh"
    backup.write_bytes(b"#!/usr/bin/env bash\nexit 23\n")
    rc, out = box.restore(archive)
    calls = box.docker_calls()
    report("R13 最终备份失败保持停服、数据原样且退出非零", rc != 0 and box.snapshot() == before and
           "compose stop go-server rag-python migrate" in calls and
           not any(x.startswith(("compose up", "compose start")) for x in calls), out)


def test_stop_failure_prevents_final_backup(box):
    box.reset()
    archive = new_archive(box)
    if archive is None:
        return
    before = box.snapshot()
    marker = box.dir / "backup-should-not-run"
    backup = box.repo / "scripts" / "backup.sh"
    backup.write_bytes(("#!/usr/bin/env bash\nprintf called > '"+marker.as_posix()+"'\nexit 0\n").encode("utf-8"))
    rc, out = box.restore(archive, STUB_DOCKER_STOP_RC="1")
    report("R14 停服失败不执行安全备份也不替换数据", rc != 0 and not marker.exists() and box.snapshot() == before, out)


def test_live_restore_requires_docker(box):
    box.reset()
    archive = new_archive(box)
    if archive is None:
        return
    before = box.snapshot()
    # Do not fall through to a host's real Docker (e.g. /usr/bin/docker on CI).
    # Simulate only its discovery failure in the noninteractive Bash process.
    bash_env = box.dir / "without-docker.sh"
    bash_env.write_bytes(b'command() { if [ "$1" = "-v" ] && [ "${2:-}" = "docker" ]; then return 1; fi; builtin command "$@"; }\n')
    rc, out = box.restore(archive, "--no-safety", BASH_ENV=bash_env.as_posix())
    report("R15 缺少docker不能跳过线上停写前置条件", rc != 0 and before == box.snapshot() and "docker" in out, out)


def test_v12_mentor_upgrade_restore(box):
    """Real v12/v14 schemas, populated adviser/student data, and real restore."""
    box.reset()
    db_path = box.data / "db" / "research_ai.db"
    db_path.unlink()
    migrations = {
        int(path.name.split("_", 1)[0]): path
        for path in (ROOT / "backend-go" / "migrations").glob("*.sql")
    }
    with closing(sqlite3.connect(str(db_path))) as db:
        db.execute("PRAGMA foreign_keys=ON")
        db.execute("CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY)")
        for version in range(1, 13):
            db.executescript(migrations[version].read_text(encoding="utf-8"))
            db.execute("INSERT INTO schema_migrations VALUES(?)", (version,))
        db.executescript((ROOT / "tests" / "fixtures" / "mentor-sharing-v12.sql").read_text(encoding="utf-8"))
        db.commit()

    stage_path = box.data / "uploads" / "legacy-project" / "stage-files" / "legacy-stage" / "legacy-file-legacy.txt"
    stage_path.parent.mkdir(parents=True, exist_ok=True)
    stage_path.write_bytes(b"legacy stage file bytes")
    before = new_archive(box, "v12 停写快照")
    if before is None:
        return

    with closing(sqlite3.connect(str(db_path))) as db:
        for version in (13, 14):
            db.executescript(migrations[version].read_text(encoding="utf-8"))
            db.execute("INSERT INTO schema_migrations VALUES(?)", (version,))
        visibility = db.execute("""
          SELECT schedule_synced_to_mentor, schedule_synced_version
          FROM projects WHERE id='legacy-project'
        """).fetchone()
        file_visibility = db.execute("SELECT synced_to_mentor FROM stage_files").fetchall()
        reports = dict(db.execute("SELECT id,synced_to_mentor FROM stage_reports"))
        report("U1 v12 升到 v14：旧排期和文件私有，已提交和已评审报告保持共享",
               visibility == (0, "") and file_visibility == [(0,)] and reports ==
               {"legacy-submitted": 1, "legacy-reviewed": 1, "legacy-draft": 0},
               repr((visibility, file_visibility, reports)))
        db.execute("UPDATE plan_stages SET title='post-upgrade edit' WHERE id='legacy-stage'")
        db.commit()
    stage_path.write_bytes(b"post-upgrade file bytes")

    rc, out = box.restore(before, "--no-start")
    restore_calls = box.docker_calls()
    with closing(sqlite3.connect(str(db_path))) as db:
        version = db.execute("SELECT MAX(version) FROM schema_migrations").fetchone()[0]
        schema = {row[1] for row in db.execute("PRAGMA table_info(projects)")}
        entry = db.execute("""
          SELECT p.student_id, p.mentor_id, s.title
          FROM projects p JOIN plan_stages s ON s.project_id=p.id WHERE p.id='legacy-project'
        """).fetchone()
        reports = dict(db.execute("SELECT id,review_status FROM stage_reports"))
    report("U2 恢复真实 v12 快照：旧师生、排期、报告、文件齐全，保持停写",
           rc == 0 and version == 12 and "schedule_synced_to_mentor" not in schema and
           entry == ("legacy-student", "legacy-mentor", "Legacy schedule content") and
           reports == {"legacy-submitted": "submitted", "legacy-reviewed": "reviewed", "legacy-draft": "draft"} and
           stage_path.is_file() and stage_path.read_bytes() == b"legacy stage file bytes" and
           "compose stop go-server rag-python migrate" in restore_calls and
           not any(c.startswith(("compose up", "compose start")) for c in restore_calls), out + repr(restore_calls))

    safety = next((archive for archive in box.backups.glob("researchai-*.tar.gz") if archive != before), None)
    if safety is None:
        report("U3 回滚前安全归档保留 v14 新写入", False, "missing safety archive")
        return
    salvage = box.dir / "salvaged-v14"
    rc, out = box.restore(safety, "--target", str(salvage), "--no-safety", "--no-start")
    if rc != 0:
        report("U3 回滚前安全归档保留 v14 新写入", False, out)
        return
    with closing(sqlite3.connect(str(salvage / "db" / "research_ai.db"))) as db:
        version = db.execute("SELECT MAX(version) FROM schema_migrations").fetchone()[0]
        title = db.execute("SELECT title FROM plan_stages WHERE id='legacy-stage'").fetchone()[0]
    salvaged_file = salvage / stage_path.relative_to(box.data)
    report("U3 回滚前安全归档保留 v14 新写入",
           version == 14 and title == "post-upgrade edit" and salvaged_file.is_file() and
           salvaged_file.read_bytes() == b"post-upgrade file bytes" and not box.docker_calls(), out)


def main():
    box = Sandbox()
    state = State()
    state.port = free_port()
    handler = make_server(state)
    server = http.server.ThreadingHTTPServer(("127.0.0.1", state.port), handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()

    print("运维脚本回归测试（沙箱：{}）\n".format(box.dir))
    try:
        test_backup_quiesces_writers(box)
        test_backup_unique_and_independent(box)
        test_backup_rejects_postgres(box)
        test_backup_and_restore_private_api_nodes_config(box)
        test_restore_corrupt_archive(box)
        test_restore_empty_db_archive(box, state)
        test_restore_stop_failure(box)
        test_restore_safety_backup_targets_target(box)
        test_restore_health_gate(box, state)
        test_restore_offline_target_never_touches_services(box, state)
        test_restore_exported_data_root_offline(box, state)
        test_restore_live_manages_services(box, state)
        test_restore_live_no_start_keeps_services_down(box, state)
        test_drill_sse(box, state)
        test_deploy_port_and_dist_rollback(box, state)
        test_v12_mentor_upgrade_restore(box)
        test_deploy_keeps_final_snapshot_write_barrier(box, state)
        test_rollback_requires_database_archive(box)
        for test in (test_final_backup_includes_shutdown_write, test_final_backup_failure_keeps_services_stopped,
                     test_stop_failure_prevents_final_backup, test_live_restore_requires_docker):
            # Each failure-path test can replace sandbox executables; isolate it.
            isolated = Sandbox()
            try:
                test(isolated)
            finally:
                if not VERBOSE:
                    shutil.rmtree(isolated.dir, ignore_errors=True)
    finally:
        server.shutdown()
        if not VERBOSE:
            shutil.rmtree(box.dir, ignore_errors=True)

    print("\n结果：通过 {} 项，失败 {} 项".format(passed, failed))
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
