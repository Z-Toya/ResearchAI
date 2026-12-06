"""Restore an actual PDF + SQLite + BM25/Chroma snapshot after v1 was pruned."""
from contextlib import contextmanager
import os
from pathlib import Path
import secrets
import shutil
import sqlite3
import subprocess
import sys
import threading

import httpx
import pymupdf
import uvicorn

from test_papers import ROOT, create_app, eventually, free_port, test_embedding


def test_paper_restore_keeps_search_and_page_navigation(tmp_path):
    go = ROOT / ".runtime/tools/go/bin" / ("go.exe" if os.name == "nt" else "go")
    if not go.is_file():
        go = shutil.which("go")
    assert go, "Go is required for the restore acceptance test"
    git_bash = Path(os.environ.get("ProgramFiles", "C:/Program Files")) / "Git/bin/bash.exe"
    bash = str(git_bash) if os.name == "nt" and git_bash.is_file() else shutil.which("bash")
    assert bash, "Bash is required to test the actual backup and restore scripts"
    token = secrets.token_hex(32)
    env = {**os.environ, "CGO_ENABLED": "0", "GOTOOLCHAIN": "local",
           "APP_PROFILE": "demo", "SEED_DEMO": "true", "DEMO_QUICK_SWITCH": "true",
           "DB_DRIVER": "sqlite", "JWT_SECRET": secrets.token_hex(32), "LLM_MODE": "mock",
           "RAG_SERVICE_TOKEN": token, "CONFIG_PATH": str(ROOT / "backend-go/config.yaml"),
           "BIND_ADDR": "127.0.0.1"}
    env.setdefault("GOPATH", str(ROOT / "backend-go/.runtime/gopath"))
    env.setdefault("GOCACHE", str(ROOT / "backend-go/.runtime/gocache"))
    binaries = {}
    for name in ("server", "migrate"):
        binaries[name] = tmp_path / (name + (".exe" if os.name == "nt" else ""))
        subprocess.run([str(go), "build", "-mod=readonly", "-o", str(binaries[name]), "./cmd/" + name],
                       cwd=ROOT / "backend-go", env=env, check=True)

    data = tmp_path / "data"
    (data / "db").mkdir(parents=True)

    def data_env(root):
        return {**env, "SQLITE_PATH": str(root / "db/research_ai.db"), "UPLOAD_DIR": str(root / "uploads")}

    subprocess.run([str(binaries["migrate"]), "-seed"], env=data_env(data), check=True)

    @contextmanager
    def instance(root):
        rag_port, go_port = free_port(), free_port()
        while go_port == rag_port:
            go_port = free_port()
        app = create_app(root / "indexes", root / "uploads", token, test_embedding)
        rag = uvicorn.Server(uvicorn.Config(app, host="127.0.0.1", port=rag_port, log_level="error"))
        thread = threading.Thread(target=rag.run, daemon=True)
        thread.start()
        process = None
        with (tmp_path / "restore-server.log").open("a", encoding="utf-8") as log:
            try:
                eventually(lambda: rag.started)
                process = subprocess.Popen([str(binaries["server"])],
                                           env={**data_env(root), "PORT": str(go_port),
                                                "RAG_BASE_URL": f"http://127.0.0.1:{rag_port}"},
                                           stdout=log, stderr=subprocess.STDOUT)
                with httpx.Client(base_url=f"http://127.0.0.1:{go_port}", timeout=30, trust_env=False) as api:
                    def ready():
                        try:
                            return api.get("/readyz").status_code == 200
                        except httpx.TransportError:
                            return False
                    eventually(ready)
                    login = api.post("/api/v1/auth/demo-switch", json={"preset": "student_lin"}).raise_for_status().json()
                    api.headers["Authorization"] = "Bearer " + login["data"]["token"]
                    yield api
            finally:
                if process:
                    process.terminate()
                    process.wait(timeout=15)
                rag.should_exit = True
                thread.join(timeout=15)
                assert not thread.is_alive(), "RAG must stop before taking a snapshot"

    def pdf_bytes(marker):
        with pymupdf.open() as pdf:
            pdf.new_page().insert_text((50, 100), "We propose an information retrieval framework.")
            pdf.new_page().insert_text((50, 100), marker)
            return pdf.tobytes()

    before = pdf_bytes("snapshotVersionOneEvidence")
    with instance(data) as api:
        uploaded = api.post("/api/v1/projects/proj-a/papers", files={"file": ("snapshot.pdf", before, "application/pdf")})
        assert uploaded.status_code == 202, uploaded.text
        paper = uploaded.json()["data"]["paper_id"]
        prefix = f"/api/v1/projects/proj-a/papers/{paper}"
        eventually(lambda: api.get(prefix).json()["data"]["parse_status"] == "ready")

    # Copy scripts to an isolated repo so the test never snapshots the user's .env.
    ops = tmp_path / "ops"
    (ops / "scripts").mkdir(parents=True)
    for script in ("backup.sh", "restore.sh"):
        shutil.copy2(ROOT / "scripts" / script, ops / "scripts" / script)
    (ops / ".env").write_text(f"DATA_ROOT={data.as_posix()}\nDB_DRIVER=sqlite\n", encoding="utf-8")
    backups = tmp_path / "backups"
    shell_env = {**env, "DATA_ROOT": data.as_posix(), "SQLITE_PATH": (data / "db/research_ai.db").as_posix(),
                 "BACKUP_DIR": backups.as_posix(), "PYTHON": Path(sys.executable).as_posix()}

    def shell(script, *args):
        result = subprocess.run([bash, str(ops / "scripts" / script), *map(str, args)], env=shell_env,
                                capture_output=True, text=True, encoding="utf-8", errors="replace")
        assert result.returncode == 0, result.stdout + result.stderr

    # Both real services are stopped here, as required for native/offline backups.
    shell("backup.sh", "--offline")
    archive = next(backups.glob("researchai-*.tar.gz"))
    with instance(data) as api:
        (data / "uploads" / "proj-a" / (paper + ".pdf")).write_bytes(pdf_bytes("snapshotVersionTwoEvidence"))
        assert api.post(prefix + "/reparse").status_code == 202
        eventually(lambda: api.get(prefix).json()["data"]["index_version"] == 2)

        def old_index_pruned():
            with sqlite3.connect(data / "indexes/bm25.sqlite3") as db:
                return db.execute("SELECT COUNT(*) FROM chunks WHERE project=? AND paper=? AND version=1",
                                  ("proj-a", paper)).fetchone()[0] == 0
        eventually(old_index_pruned)

    restored = tmp_path / "restored"
    shell("restore.sh", archive.as_posix(), "--target", restored.as_posix(), "--no-safety", "--no-start")
    with instance(restored) as api:
        detail = api.get(prefix).raise_for_status().json()["data"]
        assert detail["index_version"] == 1 and detail["parse_status"] == "ready"
        assert api.get(prefix + "/file").content == before
        hits = api.get("/api/v1/projects/proj-a/search",
                       params={"q": "snapshotVersionOneEvidence", "layers": "paper"}).raise_for_status().json()["data"]["hits"]
        hit = next(hit for hit in hits if hit["target_id"] == paper and "snapshotVersionOneEvidence" in hit["excerpt"])
        assert hit["page_no"] == 2
        # Follow the returned page anchor through the same endpoint used by the reader.
        pages = api.get(prefix + "/pages", params={"from": hit["page_no"], "to": hit["page_no"]}).raise_for_status().json()["data"]["pages"]
        assert len(pages) == 1 and pages[0]["page_no"] == 2 and "snapshotVersionOneEvidence" in pages[0]["content"]
