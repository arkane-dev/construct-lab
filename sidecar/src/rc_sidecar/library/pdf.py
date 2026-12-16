"""Read a PDF: its text, page by page, and the clues to what paper it is.

All PDF handling is in this module, so the PDF library can be swapped in one place.
PyMuPDF is AGPL-licensed. pypdfium2 (Apache/BSD) is the alternative if that matters.
"""
import re
from dataclasses import dataclass, field
from pathlib import Path

import pymupdf

DOI = re.compile(r'\b(10\.\d{4,9}/[^\s"<>]+)', re.I)
ARXIV = re.compile(r'\barXiv:\s*(\d{4}\.\d{4,5})(v\d+)?', re.I)
ARXIV_FILE = re.compile(r'^(\d{4}\.\d{4,5})(v\d+)?$')


@dataclass
class PdfInfo:
    pages: int
    text: str  # with "<!-- page N -->" before each page
    doi: str = ''
    arxiv: str = ''
    title: str = ''  # best guess, for a title search
    authors: list[str] = field(default_factory=list)  # from the PDF's own metadata, if set


def clean_doi(d: str) -> str:
    return d.rstrip('.,;)]}').strip()


def biggest_line(page) -> str:
    """The title of a paper is usually the largest text on its first page."""
    best, size = '', 0.0
    for b in page.get_text('dict')['blocks']:
        for line in b.get('lines', []):
            # Skip rotated text, like arXiv's stamp down the left margin.
            if abs(line.get('dir', (1, 0))[1]) > 0.1:
                continue
            text = ''.join(s['text'] for s in line['spans']).strip()
            if ARXIV.match(text):
                continue
            sz = max((s['size'] for s in line['spans']), default=0)
            if len(text) < 6:
                continue
            if sz > size + 0.5:
                best, size = text, sz
            elif abs(sz - size) <= 0.5 and best and len(best) < 200:
                best += ' ' + text  # a title that wraps onto a second line
    return re.sub(r'\s+', ' ', best).strip()


def read_pdf(path: Path) -> PdfInfo:
    doc = pymupdf.open(path)
    parts = []
    for n, page in enumerate(doc, 1):
        parts.append(f'<!-- page {n} -->\n{page.get_text().strip()}\n')
    text = '\n'.join(parts)
    info = PdfInfo(pages=doc.page_count, text=text)

    head = '\n'.join(doc[i].get_text() for i in range(min(2, doc.page_count)))
    meta = doc.metadata or {}
    if m := ARXIV_FILE.match(Path(path).stem):
        info.arxiv = m.group(1)
    elif m := ARXIV.search(head):
        info.arxiv = m.group(1)
    for source in (meta.get('subject', ''), meta.get('keywords', ''), head):
        if m := DOI.search(source or ''):
            info.doi = clean_doi(m.group(1))
            break
    # arXiv's own DOIs say nothing Crossref knows better than arXiv does.
    if info.doi.lower().startswith('10.48550/arxiv.'):
        info.arxiv = info.arxiv or re.split(r'arxiv\.', info.doi, maxsplit=1, flags=re.I)[1]
        info.doi = ''

    title = (meta.get('title') or '').strip()
    # Many PDFs carry junk titles: the file name, "untitled", a Word template's name.
    if len(title) < 12 or title.lower().endswith(('.pdf', '.dvi', '.doc', '.docx')) or 'untitled' in title.lower():
        title = biggest_line(doc[0]) if doc.page_count else ''
    info.title = title
    if a := (meta.get('author') or '').strip():
        info.authors = [x.strip() for x in re.split(r';|\band\b|,(?=\s*[A-Z][a-z]+\s+[A-Z])', a) if x.strip()]
    return info
