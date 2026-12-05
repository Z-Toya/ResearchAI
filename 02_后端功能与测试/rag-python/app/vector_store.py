from contextlib import closing
from pathlib import Path
import re
import sqlite3
from threading import RLock

import chromadb
from chromadb.config import Settings
from chromadb.errors import NotFoundError
from rank_bm25 import BM25Okapi

from .pdf_parser import page_chunks
from .schemas import Hit, ParsePDF, Search


def tokens(text):
    return re.findall(r"[a-z0-9_]+|[\u3400-\u9fff]", text.lower())


class Store:
    def __init__(self, root: Path, embed):
        root.mkdir(parents=True, exist_ok=True)
        self.chroma = chromadb.PersistentClient(path=str(root / "chroma"), settings=Settings(anonymized_telemetry=False))
        self.corpus = root / "bm25.sqlite3"
        self.embed = embed
        self.lock = RLock()
        with closing(sqlite3.connect(self.corpus)) as db:
            db.execute("""CREATE TABLE IF NOT EXISTS chunks (
                id TEXT PRIMARY KEY, project TEXT, paper TEXT, version INTEGER,
                code TEXT, page INTEGER, body TEXT)""")
            db.execute("CREATE INDEX IF NOT EXISTS scope ON chunks(project,paper,version)")
            db.execute("CREATE TABLE IF NOT EXISTS deleted_papers (project TEXT, paper TEXT, PRIMARY KEY(project,paper))")
            db.commit()

    def collection(self, project, create=False):
        name = "research_proj_" + project
        if create:
            return self.chroma.get_or_create_collection(name, embedding_function=None)
        try:
            return self.chroma.get_collection(name, embedding_function=None)
        except NotFoundError:
            return None

    def index(self, request: ParsePDF, pages):
        project, paper, version = request.project_id, request.paper_id, request.index_version
        rows = [(f"{project}:{paper}:{version}:{page}:{n}", project, paper, version, request.paper_code, page, body)
                for page, n, body in page_chunks(pages)]
        with self.lock, closing(sqlite3.connect(self.corpus)) as db, db:
            if db.execute("SELECT 1 FROM deleted_papers WHERE project=? AND paper=?", (project, paper)).fetchone():
                raise ValueError("Paper was deleted; upload it again with a new paper_id")
            coll = self.collection(project, create=True)
            for start in range(0, len(rows), 64):
                batch = rows[start:start + 64]
                docs = [r[6] for r in batch]
                meta = [dict(paper=r[2], version=r[3], code=r[4], page=r[5]) for r in batch]
                coll.upsert(ids=[r[0] for r in batch], embeddings=self.embed(docs), documents=docs, metadatas=meta)
            db.executemany("INSERT OR REPLACE INTO chunks VALUES(?,?,?,?,?,?,?)", rows)
        return len(rows)

    def search(self, req: Search):
        selected = set(req.paper_ids) if req.paper_ids is not None else set(req.paper_versions)
        allowed = [(p, v) for p, v in req.paper_versions.items() if p in selected]
        if not allowed:
            return []
        with self.lock, closing(sqlite3.connect(self.corpus)) as db:
            coll = self.collection(req.project_id)
            if coll is None:
                return []
            rows = []
            for paper, version in allowed:
                rows.extend(db.execute("SELECT id,paper,version,code,page,body FROM chunks WHERE project=? AND paper=? AND version=? ORDER BY id",
                                       (req.project_id, paper, version)))
            if not rows:
                return []
            lookup = {r[0]: r for r in rows}
            clauses = [{"$and": [{"paper": p}, {"version": v}]} for p, v in allowed]
            where = clauses[0] if len(clauses) == 1 else {"$or": clauses}
            dense = coll.query(query_embeddings=self.embed([req.query]), n_results=min(15,len(rows)),
                               where=where, include=["distances"])["ids"][0]
            corpus = [tokens(r[5]) or ["_"] for r in rows]
            query = tokens(req.query)
            weights = BM25Okapi(corpus).get_scores(query)
            query_set = set(query)
            sparse = [rows[i][0] for i in sorted(range(len(rows)), key=lambda i: (-weights[i], rows[i][0]))
                      if query_set.intersection(corpus[i])][:15]
            scores = {}
            for ranking in (dense, sparse):
                for rank, key in enumerate(ranking, 1):
                    if key in lookup:
                        scores[key] = scores.get(key, 0) + 1 / (60 + rank)
            hits = []
            for key in sorted(scores, key=lambda k: (-scores[k], k))[:req.top_k]:
                _, paper, version, code, page, text = lookup[key]
                hits.append(Hit(paper_id=paper, paper_code=code, page_no=page,
                                excerpt=text, score=scores[key], index_version=version))
            return hits

    def delete(self, project, paper):
        with self.lock, closing(sqlite3.connect(self.corpus)) as db, db:
            db.execute("INSERT OR IGNORE INTO deleted_papers VALUES(?,?)", (project, paper))
            coll = self.collection(project)
            if coll is not None:
                coll.delete(where={"paper": paper})
            db.execute("DELETE FROM chunks WHERE project=? AND paper=?", (project, paper))

    def prune(self, project, paper, keep_version):
        with self.lock, closing(sqlite3.connect(self.corpus)) as db, db:
            coll = self.collection(project)
            if coll is not None:
                coll.delete(where={"$and": [{"paper": paper}, {"version": {"$lt": keep_version}}]})
            db.execute("DELETE FROM chunks WHERE project=? AND paper=? AND version<?", (project, paper, keep_version))
