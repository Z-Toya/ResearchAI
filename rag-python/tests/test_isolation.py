import hashlib
import json
from pathlib import Path

from fastapi.testclient import TestClient
import pymupdf

from app.main import create_app
from app.schemas import ParsePDF, Parsed, Search, Results

TOKEN = "test-internal-token-" * 3
AUTH = {"Authorization": "Bearer " + TOKEN, "X-Trace-ID": "test"}


def test_embedding(docs):
    return [[(n + 1) / 256 for n in hashlib.sha256(text.encode()).digest()[:16]] for text in docs]


test_embedding.__test__ = False


def test_contracts():
    p = Path(__file__).resolve().parents[2] / "contracts/rag.json"
    data = json.loads(p.read_text(encoding="utf-8"))
    for field, cls in [("parse_request", ParsePDF), ("parse_response", Parsed),
                       ("search_request", Search), ("search_response", Results)]:
        cls.model_validate(data[field])


def test_two_projects_versions_and_restart(tmp_path):
    uploads = tmp_path / "uploads"
    def app():
        return create_app(tmp_path / "indexes", uploads, TOKEN, test_embedding)
    def put(client, project, text, version):
        folder = uploads / project
        folder.mkdir(parents=True, exist_ok=True)
        with pymupdf.open() as doc:
            page = doc.new_page()
            page.insert_text((50, 100), text)
            (folder / "shared.pdf").write_bytes(doc.tobytes())
        req = dict(project_id=project, paper_id="shared", paper_code="same", file_path=f"{project}/shared.pdf", index_version=version)
        response = client.post("/internal/parse_pdf", json=req, headers=AUTH)
        assert response.status_code == 200, response.text
        assert response.json()["pages"][0]["page_no"] == 1
        return req
    def search(client, project, version, ids=None):
        b = dict(project_id=project, query="evidence", top_k=5, paper_versions={"shared": version})
        if ids is not None:
            b["paper_ids"] = ids
        r = client.post("/internal/search", json=b, headers=AUTH)
        assert r.status_code == 200, r.text
        return [hit["excerpt"] for hit in r.json()["hits"]]
    with TestClient(app()) as client:
        assert client.get("/health").status_code == 200
        a = put(client, "proj-a", "alpha evidence", 1)
        legacy = {**a, "file_path": r"proj-a\shared.pdf"}
        assert client.post("/internal/parse_pdf", json=legacy, headers=AUTH).status_code == 200
        put(client, "proj-b", "bravo evidence", 1)
        put(client, "proj-a", "updated evidence", 2)
        assert search(client,"proj-a",1) == ["alpha evidence"]
        assert search(client,"proj-a",2) == ["updated evidence"]
        assert search(client,"proj-a",2,[]) == []
        assert search(client,"proj-a",3) == []
        assert client.post("/internal/parse_pdf", json=a).status_code == 401
        assert client.post("/internal/parse_pdf", json={**a,"file_path":"proj-b/shared.pdf"}, headers=AUTH).status_code == 422
    with TestClient(app()) as client:
        assert search(client,"proj-b",1) == ["bravo evidence"]
        for _ in range(2):
            assert client.delete("/internal/papers/proj-a/shared", headers=AUTH).status_code == 204
        assert search(client,"proj-a",1) == []
        assert search(client,"proj-b",1) == ["bravo evidence"]
