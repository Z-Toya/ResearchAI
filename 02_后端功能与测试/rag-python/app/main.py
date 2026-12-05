from contextlib import asynccontextmanager
import hmac
import os
from pathlib import Path
from threading import BoundedSemaphore

from chromadb.utils.embedding_functions import ONNXMiniLM_L6_V2
from fastapi import Depends, FastAPI, Header, HTTPException, Response, Query

from .pdf_parser import read_pages
from .schemas import Identifier, ParsePDF, Parsed, Results, Search
from .vector_store import Store


def create_app(index_root, upload_root, token, embed=None):
    @asynccontextmanager
    async def lifespan(app):
        if len(token) < 32:
            raise RuntimeError("RAG_SERVICE_TOKEN must be initialized")
        encoder = embed or ONNXMiniLM_L6_V2(preferred_providers=["CPUExecutionProvider"])
        if embed is None and os.getenv("EMBEDDING_DIR"):
            encoder.DOWNLOAD_PATH = Path(os.environ["EMBEDDING_DIR"])
        encoder(["health"])
        app.state.store = Store(Path(index_root), encoder)
        yield

    app = FastAPI(lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)
    slots = BoundedSemaphore(2)

    def authorize(authorization: str = Header(default="")):
        if not hmac.compare_digest(authorization.encode(), ("Bearer " + token).encode()):
            raise HTTPException(401, "invalid internal credential")

    @app.get("/health")
    def health():
        app.state.store.chroma.heartbeat()
        return {"status": "ok", "embedding": "ready"}

    @app.post("/internal/parse_pdf", response_model=Parsed, dependencies=[Depends(authorize)])
    def parse(body: ParsePDF):
        if not slots.acquire(blocking=False):
            raise HTTPException(429, "parser busy")
        try:
            pages = read_pages(Path(upload_root), body)
            count = app.state.store.index(body, pages)
            return Parsed(page_count=len(pages), pages=pages, chunk_count=count, index_version=body.index_version)
        except FileNotFoundError:
            raise HTTPException(404, "PDF not found")
        except (ValueError, RuntimeError) as exc:
            raise HTTPException(422, str(exc)) from exc
        finally:
            slots.release()

    @app.post("/internal/search", response_model=Results, dependencies=[Depends(authorize)])
    def search(body: Search):
        return Results(hits=app.state.store.search(body))

    @app.delete("/internal/papers/{project_id}/{paper_id}", status_code=204, dependencies=[Depends(authorize)])
    def delete(project_id: Identifier, paper_id: Identifier, keep_version: int | None = Query(default=None, ge=1)):
        if keep_version is None:
            app.state.store.delete(project_id, paper_id)
        else:
            app.state.store.prune(project_id, paper_id, keep_version)
        return Response(status_code=204)

    return app


app = create_app(os.getenv("INDEX_DIR", "./data/indexes"), os.getenv("UPLOAD_DIR", "./data/uploads"),
                 os.getenv("RAG_SERVICE_TOKEN", ""))
