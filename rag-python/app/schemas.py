from typing import Annotated

from pydantic import BaseModel, ConfigDict, Field, StringConstraints

Identifier = Annotated[str, StringConstraints(pattern=r"^[A-Za-z0-9][A-Za-z0-9_-]{0,95}$")]


class Request(BaseModel):
    model_config = ConfigDict(extra="forbid")


class ParsePDF(Request):
    project_id: Identifier
    paper_id: Identifier
    paper_code: str = Field(min_length=1, max_length=100)
    file_path: str
    index_version: int = Field(ge=1)


class Search(Request):
    project_id: Identifier
    query: str = Field(min_length=1, max_length=8000)
    top_k: int = Field(default=5, ge=1, le=50)
    paper_ids: list[Identifier] | None = None
    paper_versions: dict[Identifier, int]


class Page(BaseModel):
    page_no: int
    text: str


class Parsed(BaseModel):
    page_count: int
    pages: list[Page]
    chunk_count: int
    index_version: int


class Hit(BaseModel):
    paper_id: str
    paper_code: str
    page_no: int
    excerpt: str
    score: float
    index_version: int


class Results(BaseModel):
    hits: list[Hit]
