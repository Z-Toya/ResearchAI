from pathlib import Path

import pymupdf

from .schemas import Page, ParsePDF


def read_pages(root: Path, request: ParsePDF) -> list[Page]:
    relative = Path(request.project_id, request.paper_id + ".pdf")
    path = (root / relative).resolve()
    if request.file_path.replace("\\", "/") != relative.as_posix() or path != root.resolve() / relative:
        raise ValueError("file_path must identify this project's original PDF")
    if path.stat().st_size > 32 * 1024 * 1024:
        raise ValueError("PDF exceeds 32 MiB")
    with pymupdf.open(path) as document:
        if document.needs_pass or not (1 <= len(document) <= 300):
            raise ValueError("PDF is encrypted or outside the 1–300 page limit")
        pages = [Page(page_no=i, text=p.get_text(sort=True).strip()) for i, p in enumerate(document, 1)]
    if not any(p.text for p in pages):
        raise ValueError("PDF contains no extractable text")
    return pages


def page_chunks(pages: list[Page]):
    for page in pages:
        for number, start in enumerate(range(0, len(page.text), 420)):
            yield page.page_no, number, page.text[start:start + 500]
            if start + 500 >= len(page.text):
                break
