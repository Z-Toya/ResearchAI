from fastapi.testclient import TestClient
import pymupdf

from app.main import create_app
from test_isolation import AUTH, TOKEN, test_embedding


def test_prune_and_persistent_deletion_fence(tmp_path):
    uploads = tmp_path / "uploads"
    folder = uploads / "proj-a"
    folder.mkdir(parents=True)
    with pymupdf.open() as doc:
        doc.new_page().insert_text((50, 100), "versioned evidence")
        doc.save(folder / "paper1.pdf")
    request = dict(project_id="proj-a", paper_id="paper1", paper_code="paper1",
                   file_path="proj-a/paper1.pdf", index_version=1)

    def app():
        return create_app(tmp_path / "indexes", uploads, TOKEN, test_embedding)

    def search(client, version):
        result = client.post("/internal/search", headers=AUTH, json=dict(
            project_id="proj-a", query="evidence", paper_versions={"paper1": version}))
        assert result.status_code == 200, result.text
        return result.json()["hits"]

    with TestClient(app()) as client:
        for version in (1, 2, 3):
            response = client.post("/internal/parse_pdf", headers=AUTH, json={**request, "index_version": version})
            assert response.status_code == 200, response.text
        assert client.delete("/internal/papers/proj-a/paper1?keep_version=2", headers=AUTH).status_code == 204
        assert search(client, 1) == []
        assert search(client, 2) and search(client, 3)
        assert client.delete("/internal/papers/proj-a/paper1", headers=AUTH).status_code == 204
        assert search(client, 2) == []
        assert client.post("/internal/parse_pdf", headers=AUTH, json=request).status_code == 422
    with TestClient(app()) as client:
        # A late parser cannot recreate deleted indexes, including after a restart.
        assert client.post("/internal/parse_pdf", headers=AUTH, json={**request, "index_version": 4}).status_code == 422
        assert search(client, 4) == []
        assert client.delete("/internal/papers/proj-a/paper1", headers=AUTH).status_code == 204
