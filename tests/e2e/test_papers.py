"""Go + FastAPI paper lifecycle integration; deterministic TEST embeddings, real PDF/indexes."""
import hashlib
import os
from pathlib import Path
import secrets
import shutil
import socket
import sqlite3
import subprocess
import sys
import threading
import time

import httpx
import pymupdf
import uvicorn
from starlette.responses import JSONResponse

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "rag-python"))
from app.main import create_app


def test_embedding(texts):
    return [[(n + 1) / 256 for n in hashlib.sha256(text.encode()).digest()[:16]] for text in texts]


test_embedding.__test__ = False


def free_port():
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        return listener.getsockname()[1]


def eventually(check, timeout=30):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        value = check()
        if value:
            return value
        time.sleep(0.1)
    raise AssertionError("paper lifecycle operation did not finish before timeout")


def test_paper_http_lifecycle(tmp_path):
    go = ROOT / ".runtime" / "tools" / "go" / "bin" / ("go.exe" if os.name == "nt" else "go")
    if not go.is_file():
        go = shutil.which("go")
    if not go:
        raise RuntimeError("Go is required for the paper integration test")
    env = {**os.environ, "CGO_ENABLED": "0", "GOTOOLCHAIN": "local"}
    env.setdefault("GOPATH", str(ROOT / "backend-go/.runtime/gopath"))
    env.setdefault("GOCACHE", str(ROOT / "backend-go/.runtime/gocache"))
    suffix = ".exe" if os.name == "nt" else ""
    for name in ("server", "migrate"):
        subprocess.run([str(go), "build", "-mod=readonly", "-o", str(tmp_path / (name + suffix)),
                        f"./cmd/{name}"], cwd=ROOT / "backend-go", env=env, check=True)
    token = secrets.token_hex(32)
    uploads = tmp_path / "uploads"
    app = create_app(tmp_path / "indexes", uploads, token, test_embedding)
    outage = {"enabled": False}

    @app.middleware("http")
    async def temporary_rag_outage(request, call_next):
        if outage["enabled"] and request.url.path.startswith("/internal/"):
            return JSONResponse({"detail": "acceptance test outage"}, status_code=503)
        return await call_next(request)

    rag_port, go_port = free_port(), free_port()
    while go_port == rag_port:
        go_port = free_port()
    rag = uvicorn.Server(uvicorn.Config(app, host="127.0.0.1", port=rag_port, log_level="error"))
    thread = threading.Thread(target=rag.run, daemon=True)
    thread.start()
    process = None
    log = None
    try:
        eventually(lambda: rag.started)
        env.update(APP_PROFILE="demo", SEED_DEMO="true", DEMO_QUICK_SWITCH="true", DB_DRIVER="sqlite",
                   JWT_SECRET=secrets.token_hex(32), RAG_SERVICE_TOKEN=token, LLM_MODE="mock",
                   CONFIG_PATH=str(ROOT / "backend-go/config.yaml"), SQLITE_PATH=str(tmp_path / "demo.db"),
                   UPLOAD_DIR=str(uploads), RAG_BASE_URL=f"http://127.0.0.1:{rag_port}",
                   BIND_ADDR="127.0.0.1", PORT=str(go_port))
        subprocess.run([str(tmp_path / ("migrate" + suffix)), "-seed"], env=env, check=True)
        log = (tmp_path / "server.log").open("w", encoding="utf-8")
        process = subprocess.Popen([str(tmp_path / ("server" + suffix))], env=env, cwd=ROOT,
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
            with pymupdf.open() as pdf:
                page = pdf.new_page()
                page.insert_text((50, 100), "alpha project evidence. We propose a retrieval framework.")
                page.insert_text((50, 125), "Our dataset is MS MARCO benchmark.")
                page.insert_text((50, 150), "Experiments use a single RTX 4090 GPU.")
                pdf.new_page().insert_text((50, 100), "Limitation: high compute overhead affects latency.")
                # Exercise multipart disk spooling as in a roughly 13.30 MiB upload.
                data = pdf.tobytes() + b" " * (13 * 1024 * 1024 + 307 * 1024)

            def upload(project):
                return api.post(f"/api/v1/projects/{project}/papers", files={"file": ("paper.pdf", data, "application/pdf")})

            papers = {}
            for project in ("proj-a", "proj-b"):
                response = upload(project)
                assert response.status_code == 202, response.text
                paper = response.json()["data"]["paper_id"]
                papers[project] = paper

                def parsed():
                    result = api.get(f"/api/v1/projects/{project}/papers/{paper}").raise_for_status().json()["data"]
                    assert result["parse_status"] != "failed", result
                    return result if result["parse_status"] == "ready" else None

                assert eventually(parsed)["index_version"] == 1
            paper = papers["proj-a"]
            prefix = f"/api/v1/projects/proj-a/papers/{paper}"
            duplicate = upload("proj-a")
            assert duplicate.status_code == 409 and duplicate.json()["data"]["paper_id"] == paper
            assert api.get(prefix + "/file").content == data
            pages = api.get(prefix + "/pages").raise_for_status().json()["data"]["pages"]
            assert pages[0]["page_no"] == 1 and "alpha project evidence" in pages[0]["content"]
            hits = api.get("/api/v1/projects/proj-a/search", params={"q": "evidence", "layers": "paper"}).raise_for_status().json()["data"]["hits"]
            assert hits and all(hit["target_id"] == paper and hit["page_no"] in (1, 2) for hit in hits)
            assert any(hit["page_no"] == 1 and "alpha project evidence" in hit["excerpt"] for hit in hits)
            material = api.get("/api/v1/projects/proj-a/papers/planning-materials", params={"paper_ids": paper}).raise_for_status().json()["data"]
            assert material["total"] == 1 and material["materials"][0]["paper"]["id"] == paper
            metadata = material["materials"][0]["paper"]
            assert "propose" in metadata["focus"]
            assert "MS MARCO" in metadata["dataset_info"]
            assert "RTX 4090" in metadata["compute_info"]
            assert "overhead" in metadata["limitation"]
            assert metadata["category"] and metadata["tags_ready"]
            assert material["materials"][0]["pages"][0]["index_version"] == 1
            assert "alpha project evidence" in material["materials"][0]["pages"][0]["excerpt"]
            assert api.get(f"/api/v1/projects/proj-b/papers/{paper}/file").status_code == 404

            # A locally readable PDF is not evidence that a new RAG index exists.
            # Failed synchronous reparse must keep both old index and page text.
            outage["enabled"] = True
            failed = api.post(prefix + "/reparse?sync=true").raise_for_status().json()["data"]
            assert failed["parse_status"] == "failed" and failed["index_version"] == 1
            outage["enabled"] = False
            assert api.get(prefix + "/pages").json()["data"]["pages"] == pages
            with httpx.Client(base_url=f"http://127.0.0.1:{rag_port}",
                              headers={"Authorization": "Bearer " + token}, trust_env=False) as internal:
                # Exercise the cleanup operation using the still-published version.
                internal.delete(f"/internal/papers/proj-a/{paper}", params={"keep_version": 1}).raise_for_status()
            recovered = api.get("/api/v1/projects/proj-a/search",
                                params={"q": "alpha project evidence", "layers": "paper"}).raise_for_status().json()["data"]["hits"]
            hit = next(hit for hit in recovered if hit["target_id"] == paper and "alpha project evidence" in hit["excerpt"])
            jumped = api.get(prefix + "/pages", params={"from": hit["page_no"], "to": hit["page_no"]}).json()["data"]["pages"]
            assert len(jumped) == 1 and "alpha project evidence" in jumped[0]["content"]
            result = api.post(prefix + "/reparse")
            assert result.status_code == 202 and result.json()["data"]["index_version"] == 1

            def new_version():
                item = api.get(prefix).raise_for_status().json()["data"]
                return item["parse_status"] == "ready" and item["index_version"] == 3

            eventually(new_version)
            assert api.delete(prefix).status_code == 202
            assert api.get(prefix + "/file").status_code == 404

            def deleted():
                with sqlite3.connect(tmp_path / "demo.db") as db:
                    return db.execute("SELECT parse_status FROM papers WHERE id=?", (paper,)).fetchone()[0] == "deleted"

            eventually(deleted)
            hits = api.get("/api/v1/projects/proj-a/search", params={"q": "evidence", "layers": "paper"}).raise_for_status().json()["data"]["hits"]
            assert hits == []
            material = api.get("/api/v1/projects/proj-a/papers/planning-materials").raise_for_status().json()["data"]
            assert material["materials"] == []
            with httpx.Client(base_url=f"http://127.0.0.1:{rag_port}", headers={"Authorization": "Bearer " + token}, trust_env=False) as internal:
                late = internal.post("/internal/parse_pdf", json={"project_id": "proj-a", "paper_id": paper,
                                     "paper_code": "late", "file_path": f"proj-a/{paper}.pdf", "index_version": 9})
                assert late.status_code in (404, 422)
            replacement = upload("proj-a")
            assert replacement.status_code == 202 and replacement.json()["data"]["paper_id"] != paper
    finally:
        if process is not None:
            process.terminate()
            process.wait(timeout=10)
        if log is not None:
            log.close()
        rag.should_exit = True
        thread.join(timeout=10)
