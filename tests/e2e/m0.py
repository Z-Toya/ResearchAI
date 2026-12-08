"""Run the M0 services against a temporary database, PDF originals and indexes."""
import argparse
from contextlib import closing, ExitStack
import json
import os
from pathlib import Path
import secrets
import socket
import sqlite3
import subprocess
import sys
import tempfile
import time

import httpx
import pymupdf

ROOT = Path(__file__).resolve().parents[2]


def port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def stop(proc):
    if proc.poll() is None:
        proc.terminate()
        try:
            proc.wait(timeout=10)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()


def wait_healthy(url, processes):
    for _ in range(180):
        if any(p.poll() is not None for p in processes):
            raise RuntimeError("service exited before becoming healthy")
        try:
            if httpx.get(url, timeout=2, trust_env=False).is_success:
                return
        except httpx.TransportError:
            pass
        time.sleep(0.5)
    raise RuntimeError("health check timed out")


def verify(server, migrate, embedding_dir):
    with tempfile.TemporaryDirectory(prefix="researchai-m0-") as tmp, ExitStack() as stack:
        work = Path(tmp)
        sql = work / "db" / "acceptance.db"
        uploads = work / "uploads"
        go_port, rag_port = port(), port()
        while go_port == rag_port:
            rag_port = port()
        go_url = f"http://127.0.0.1:{go_port}"
        rag_url = f"http://127.0.0.1:{rag_port}"
        env = {**os.environ, "APP_PROFILE":"demo", "DEMO_QUICK_SWITCH":"true", "SEED_DEMO":"true",
               "JWT_SECRET":secrets.token_hex(32), "RAG_SERVICE_TOKEN":secrets.token_hex(32),
               "CONFIG_PATH":str(ROOT/"backend-go/config.yaml"), "FRONTEND_DIST":str(ROOT/"frontend/dist"),
               "PORT":str(go_port),"BIND_ADDR":"127.0.0.1","RAG_BASE_URL":rag_url,
               "UPLOAD_DIR":str(uploads), "INDEX_DIR":str(work/"indexes"),"SQLITE_PATH":str(sql),
               "EMBEDDING_DIR":str(embedding_dir),"LLM_MODE":"mock","DB_DRIVER":"sqlite",
               "OMP_NUM_THREADS":"2","RAYON_NUM_THREADS":"2","TOKENIZERS_PARALLELISM":"false"}
        subprocess.run([migrate], env=env, cwd=ROOT, check=True)
        def launch(command, cwd):
            p = subprocess.Popen(command, env=env, cwd=cwd)
            stack.callback(stop, p)
            return p
        rag = launch([sys.executable,"-m","uvicorn","app.main:app","--host","127.0.0.1","--port",str(rag_port)], ROOT/"rag-python")
        go = launch([server],ROOT)
        wait_healthy(go_url+"/health",[rag,go])
        api=stack.enter_context(httpx.Client(base_url=go_url+"/api/v1",timeout=30,trust_env=False))
        internal=stack.enter_context(httpx.Client(base_url=rag_url,timeout=45,trust_env=False,
                        headers={"Authorization":"Bearer "+env["RAG_SERVICE_TOKEN"],"X-Trace-ID":"m0"}))
        token=api.post("/auth/demo-switch",json={"preset":"student_lin"}).raise_for_status().json()["data"]["token"]
        api.headers["Authorization"]="Bearer "+token
        for project,phrase in [("proj-a","alpha retrieval evidence"),("proj-b","bravo segmentation evidence")]:
            paper="sample-"+project
            folder=uploads/project
            folder.mkdir(parents=True)
            relative=f"{project}/{paper}.pdf"
            with pymupdf.open() as doc:
                doc.new_page().insert_text((60,90),phrase)
                doc.save(uploads/relative)
            req=dict(project_id=project,paper_id=paper,paper_code=paper,file_path=relative,index_version=1)
            parsed=internal.post("/internal/parse_pdf",json=req).raise_for_status().json()
            assert parsed["chunk_count"]==1 and parsed["index_version"]==1
            # The M0 fixture publishes the authorized ready version. The upload worker is an M1 deliverable.
            with closing(sqlite3.connect(sql)) as db, db:
                db.execute("PRAGMA foreign_keys=ON")
                db.execute("INSERT INTO papers(id,project_id,code,title,file_path,page_count,index_version,parse_status) VALUES(?,?,?,?,?,1,1,'ready')",
                           (paper,project,paper,phrase,relative))
                db.execute("INSERT INTO paper_pages(id,project_id,paper_id,page_no,content) VALUES(?,?,?,1,?)",
                           (paper+"-1",project,paper,parsed["pages"][0]["text"]))
        pdf=api.get("/projects/proj-a/papers/sample-proj-a/file")
        assert pdf.is_success and pdf.content.startswith(b"%PDF")
        assert api.get("/projects/proj-b/papers/sample-proj-a/file").status_code==404
        assert api.get("/projects/proj-a/overview",headers={"X-Project-ID":"proj-b"}).status_code==403
        def ask(key,scope):
            r=api.post("/projects/proj-a/qa/stream",json={"query":"retrieval evidence","scope":scope,"client_request_id":key})
            r.raise_for_status()
            return [(f.splitlines()[0][7:],json.loads(f.splitlines()[1][6:])) for f in r.text.strip().split("\n\n")]
        def last(events,label):return [d for k,d in events if k==label][-1]
        first=ask("one",{})
        assert {e for e,_ in first}=={"trace","delta","citations","done"}
        assert list(dict.fromkeys(d["step"] for k,d in first if k=="trace"))==[1,2,3,4]
        cites=last(first,"citations")["citations"]
        assert len(cites)==1 and cites[0]["target_id"]=="sample-proj-a" and cites[0]["verified"]
        assert "alpha" in cites[0]["excerpt"] and last(first,"done")["is_mock"]
        assert last(ask("one",{}),"done")["message_id"]==last(first,"done")["message_id"]
        second=ask("two",{})
        assert any(k=="trace" and v.get("cache_hit") for k,v in second)
        assert last(ask("empty",{"paper_ids":[]}),"citations")["citations"]==[]
        with closing(sqlite3.connect(sql)) as db, db:
            db.execute("UPDATE papers SET parse_status='deleting' WHERE id='sample-proj-a'")
        assert last(ask("deleted",{}),"citations")["citations"]==[]
        assert internal.delete("/internal/papers/proj-a/sample-proj-a").status_code==204
        assert internal.post("/internal/search",json={"project_id":"proj-b","query":"evidence","paper_versions":{"sample-proj-b":1}}).raise_for_status().json()["hits"][0]["paper_id"]=="sample-proj-b"
        stop(rag)
        assert api.get("/projects").is_success
        health = httpx.get(go_url+"/health", trust_env=False)
        assert health.status_code == 503, health.text
        payload = health.json()
        assert payload["db"] == "ok" and payload["rag_service"] == "unavailable", payload
        print("M0 verified: PDF, ONNX/Chroma and BM25, A/B isolation, cache invalidation, SSE, replay and RAG outage.")


if __name__=="__main__":
    p=argparse.ArgumentParser()
    suffix = ".exe" if os.name == "nt" else ""
    p.add_argument("--server",type=Path,default=ROOT/".runtime"/("server"+suffix))
    p.add_argument("--migrate",type=Path,default=ROOT/".runtime"/("migrate"+suffix))
    p.add_argument("--embedding-dir",type=Path,required=True)
    a=p.parse_args()
    verify(a.server.resolve(),a.migrate.resolve(),a.embedding_dir.resolve())
