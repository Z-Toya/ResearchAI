"""Real v10 -> v12 -> v10 rollback, including index search and salvaged v12 writes.

Run after `git fetch origin dev`; override RESEARCHAI_ROLLBACK_BASE_REF to pin
the reviewed v10 release. Only Compose orchestration is stubbed: both Go builds,
RAG processes, migrations, SQLite/Chroma/BM25, PDF and restore scripts are real.
"""
from contextlib import contextmanager
import io
import json
import os
from pathlib import Path
import secrets
import shutil
import sqlite3
import subprocess
import sys
import tarfile

import httpx
import pymupdf

from test_papers import ROOT, eventually, free_port


def test_v10_v12_v10_rollback_keeps_search_and_new_writes(tmp_path):
    go = ROOT / ".runtime/tools/go/bin" / ("go.exe" if os.name == "nt" else "go")
    if not go.is_file():
        go = shutil.which("go")
    assert go, "Go is required"
    git_bash = Path(os.environ.get("ProgramFiles", "C:/Program Files")) / "Git/bin/bash.exe"
    bash = str(git_bash) if os.name == "nt" and git_bash.is_file() else shutil.which("bash")
    assert bash, "Bash is required"
    base_ref = os.environ.get("RESEARCHAI_ROLLBACK_BASE_REF", "57141595bf9c43d8d60ca733ab8f790c4145030a")
    base_oid = subprocess.check_output(["git", "rev-parse", base_ref], cwd=ROOT, text=True).strip()
    old = tmp_path / "v10-source"
    old.mkdir()
    archive = subprocess.check_output(["git", "archive", base_oid, "backend-go", "contracts", "rag-python"], cwd=ROOT)
    with tarfile.open(fileobj=io.BytesIO(archive)) as tf:
        tf.extractall(old, filter="data")
    assert "const Version = 10" in (old / "backend-go/internal/model/db.go").read_text("utf-8"), "Pin a real v10 base"
    token = secrets.token_hex(32)
    env = {**os.environ, "CGO_ENABLED": "0", "GOTOOLCHAIN": "local", "PYTHONUTF8": "1",
           "APP_PROFILE": "demo", "SEED_DEMO": "true", "DEMO_QUICK_SWITCH": "true", "LLM_MODE": "mock",
           "DB_DRIVER": "sqlite", "JWT_SECRET": secrets.token_hex(32), "RAG_SERVICE_TOKEN": token,
           "BIND_ADDR": "127.0.0.1"}
    env.setdefault("GOPATH", str(ROOT / "backend-go/.runtime/gopath"))
    env.setdefault("GOCACHE", str(ROOT / "backend-go/.runtime/gocache"))
    binaries = {}
    for release, source in (("v10", old), ("v12", ROOT)):
        for name in ("server", "migrate"):
            binary = tmp_path / (release + "-" + name + (".exe" if os.name == "nt" else ""))
            subprocess.run([str(go), "build", "-mod=readonly", "-o", str(binary), "./cmd/" + name],
                           cwd=source / "backend-go", env=env, check=True)
            binaries[release, name] = binary
    launcher = tmp_path / "rag_fixture.py"
    launcher.write_text(
        "import os,sys,hashlib\nfrom pathlib import Path\nimport uvicorn\n"
        "sys.path.insert(0,os.environ['RAG_SOURCE'])\n"
        "from app.main import create_app\n"
        "def embed(texts): return [[(n+1)/256 for n in hashlib.sha256(t.encode()).digest()[:16]] for t in texts]\n"
        "app=create_app(Path(os.environ['INDEX_DIR']),Path(os.environ['UPLOAD_DIR']),os.environ['RAG_SERVICE_TOKEN'],embed)\n"
        "uvicorn.run(app,host='127.0.0.1',port=int(os.environ['RAG_PORT']),log_level='error')\n", encoding="utf-8")
    data = tmp_path / "data"
    (data / "db").mkdir(parents=True)

    def data_env(root, release):
        source = old if release == "v10" else ROOT
        return {**env, "CONFIG_PATH": str(source / "backend-go/config.yaml"), "RAG_SOURCE": str(source / "rag-python"),
                "SQLITE_PATH": str(root / "db/research_ai.db"), "UPLOAD_DIR": str(root / "uploads"),
                "INDEX_DIR": str(root / "indexes")}

    def migrate(root, release, seed=False):
        subprocess.run([str(binaries[release, "migrate"])] + (["-seed"] if seed else []),
                       env=data_env(root, release), check=True)

    @contextmanager
    def instance(root, release):
        rp, gp = free_port(), free_port()
        while rp == gp:
            gp = free_port()
        run_env = {**data_env(root, release), "RAG_PORT": str(rp), "PORT": str(gp),
                   "RAG_BASE_URL": f"http://127.0.0.1:{rp}"}
        processes = []
        with (tmp_path / "rollback-services.log").open("a", encoding="utf-8") as log:
            try:
                processes.append(subprocess.Popen([sys.executable, str(launcher)], env=run_env, stdout=log, stderr=log))
                with httpx.Client(base_url=f"http://127.0.0.1:{rp}", timeout=30, trust_env=False,
                                  headers={"Authorization": "Bearer " + token}) as internal:
                    def ready(client, path):
                        try:
                            return client.get(path).status_code == 200
                        except httpx.TransportError:
                            return False
                    eventually(lambda: ready(internal, "/health"))
                    processes.append(subprocess.Popen([str(binaries[release, "server"])], env=run_env, stdout=log, stderr=log))
                    with httpx.Client(base_url=f"http://127.0.0.1:{gp}", timeout=30, trust_env=False) as api:
                        eventually(lambda: ready(api, "/readyz"))
                        login = api.post("/api/v1/auth/demo-switch", json={"preset": "student_lin"}).raise_for_status().json()
                        api.headers["Authorization"] = "Bearer " + login["data"]["token"]
                        yield api, internal
            finally:
                for process in reversed(processes):
                    process.terminate()
                    process.wait(timeout=15)

    def pdf_bytes(marker):
        with pymupdf.open() as pdf:
            pdf.new_page().insert_text((50, 100), "We propose a retrieval framework on MS MARCO dataset.")
            pdf.new_page().insert_text((50, 100), marker)
            return pdf.tobytes()

    original = pdf_bytes("rollbackOldEvidence")

    def upload(api, blob):
        response = api.post("/api/v1/projects/proj-a/papers", files={"file": ("rollback.pdf", blob, "application/pdf")})
        assert response.status_code == 202, response.text
        paper = response.json()["data"]["paper_id"]
        eventually(lambda: api.get(f"/api/v1/projects/proj-a/papers/{paper}").json()["data"]["parse_status"] == "ready")
        return paper

    def check_paper(api, internal, paper, blob, marker):
        prefix = f"/api/v1/projects/proj-a/papers/{paper}"
        detail = api.get(prefix).raise_for_status().json()["data"]
        version = detail["index_version"]
        hits = internal.post("/internal/search", json={"project_id": "proj-a", "query": marker,
                             "paper_ids": [paper], "paper_versions": {paper: version}}).raise_for_status().json()["hits"]
        hit = next(hit for hit in hits if hit["paper_id"] == paper and marker in hit["excerpt"])
        assert hit["page_no"] == 2 and version == 1
        pages = api.get(prefix + "/pages", params={"from": hit["page_no"], "to": hit["page_no"]}).raise_for_status().json()["data"]["pages"]
        assert len(pages) == 1 and pages[0]["page_no"] == 2 and marker in pages[0]["content"]
        assert api.get(prefix + "/file").content == blob
        return prefix

    migrate(data, "v10", seed=True)
    with instance(data, "v10") as (api, internal):
        paper = upload(api, original)
        check_paper(api, internal, paper, original, "rollbackOldEvidence")

    ops = tmp_path / "ops"
    (ops / "scripts").mkdir(parents=True)
    for script in ("backup.sh", "restore.sh"):
        shutil.copy2(ROOT / "scripts" / script, ops / "scripts" / script)
    (ops / ".env").write_text(f"DATA_ROOT={data.as_posix()}\nDB_DRIVER=sqlite\n", encoding="utf-8")
    backups = tmp_path / "backups"
    # The real native writers are stopped by instance() before the scripts run.
    # This stub supplies Compose orchestration only and records any accidental start.
    (ops / "bin").mkdir()
    docker_log = tmp_path / "docker.log"
    docker = ops / "bin/docker"
    docker.write_text('#!/usr/bin/env bash\nprintf "%s\\n" "$*" >> "$DOCKER_LOG"\nexit 0\n', encoding="utf-8")
    docker.chmod(0o755)
    shell_env = {**env, "PATH": str(ops / "bin") + os.pathsep + env.get("PATH", ""),
                 "DATA_ROOT": data.as_posix(), "SQLITE_PATH": (data / "db/research_ai.db").as_posix(),
                 "BACKUP_DIR": backups.as_posix(), "PYTHON": Path(sys.executable).as_posix(),
                 "DOCKER_LOG": docker_log.as_posix()}

    def shell(script, *args):
        result = subprocess.run([bash, str(ops / "scripts" / script), *map(str, args)], env=shell_env,
                                capture_output=True, text=True, encoding="utf-8", errors="replace")
        assert result.returncode == 0, result.stdout + result.stderr

    shell("backup.sh", "--offline")
    pre_upgrade = next(backups.glob("researchai-*.tar.gz"))
    migrate(data, "v12")
    added_bytes = pdf_bytes("rollbackNewV12Evidence")
    with instance(data, "v12") as (api, internal):
        check_paper(api, internal, paper, original, "rollbackOldEvidence")
        added = upload(api, added_bytes)
        check_paper(api, internal, added, added_bytes, "rollbackNewV12Evidence")

    # Final safety snapshot is taken after shutdown and before replacing any data.
    shell("restore.sh", pre_upgrade.as_posix(), "--no-start")
    assert "compose stop go-server rag-python migrate" in docker_log.read_text()
    assert "compose start" not in docker_log.read_text() and "compose up" not in docker_log.read_text()
    with sqlite3.connect(data / "db/research_ai.db") as db:
        assert db.execute("SELECT MAX(version) FROM schema_migrations").fetchone()[0] == 10
        assert db.execute("SELECT COUNT(*) FROM papers WHERE id=?", (added,)).fetchone()[0] == 0
    with instance(data, "v10") as (api, internal):
        check_paper(api, internal, paper, original, "rollbackOldEvidence")
        # v10 predates the standalone search route; also exercise its real QA entry.
        answer = api.post("/api/v1/projects/proj-a/qa/stream", json={"query": "rollbackOldEvidence",
                          "scope": {"paper_ids": [paper]}, "client_request_id": secrets.token_hex(12)}).raise_for_status()
        assert '"status":"completed"' in answer.text, answer.text

    safety = next(archive for archive in backups.glob("researchai-*.tar.gz") if archive != pre_upgrade)
    salvaged = tmp_path / "salvaged-v12"
    shell("restore.sh", safety.as_posix(), "--target", salvaged.as_posix(), "--no-safety", "--no-start")
    with sqlite3.connect(salvaged / "db/research_ai.db") as db:
        assert db.execute("SELECT MAX(version) FROM schema_migrations").fetchone()[0] == 12
    with instance(salvaged, "v12") as (api, internal):
        check_paper(api, internal, added, added_bytes, "rollbackNewV12Evidence")
    (tmp_path / "rollback-result.json").write_text(json.dumps({"v10_base": base_oid,
        "versions": [10, 12, 10], "old_pdf_search_page": 2, "salvaged_v12_paper": added}), encoding="utf-8")
