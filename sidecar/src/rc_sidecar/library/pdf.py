"""Read a PDF: its text, page by page, and the clues to what paper it is.

All PDF handling is in this module. It uses pypdfium2 (Google's PDFium, Apache/BSD).
PyMuPDF (AGPL) was used first. On the 20 spike papers PDFium gets the same words to within 0.3%,
and it rejoins words split across lines.
"""
import math
import re
from dataclasses import dataclass, field
from pathlib import Path

import pypdfium2 as pdfium
import pypdfium2.raw as raw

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


# PDFium marks a word split across a line break with U+FFFE. Rejoin it ("Fig-ure" → "Figure"),
# but keep a real hyphen when either side isn't a lowercase letter ("LLM-based", "Jean-Baptiste").
SPLIT = re.compile(r'(?<=[a-z])\ufffe\s*(?=[a-z])')


def clean(text: str) -> str:
    text = SPLIT.sub('', text.replace('\r\n', '\n').replace('\r', '\n'))
    return re.sub(r'\ufffe\s*', '-', text).replace('\x00', '')


def page_text(page) -> str:
    tp = page.get_textpage()
    try:
        return clean(tp.get_text_range())
    finally:
        tp.close()


def lines_with_size(page) -> list[tuple[str, float]]:
    """Each line of a page's text with its largest font size. Rotated characters are left out."""
    tp = page.get_textpage()
    try:
        out, chars, size = [], [], 0.0
        m = raw.FS_MATRIX()
        for i in range(raw.FPDFText_CountChars(tp.raw)):
            ch = chr(raw.FPDFText_GetUnicode(tp.raw, i))
            if ch == '\n':
                out.append((''.join(chars), size))
                chars, size = [], 0.0
                continue
            # Skip rotated text, like arXiv's stamp down the left margin.
            if abs(math.sin(raw.FPDFText_GetCharAngle(tp.raw, i))) > 0.1:
                continue
            chars.append(ch)
            # The font size before the text's own transform. Figures often draw big text, then shrink it.
            raw.FPDFText_GetMatrix(tp.raw, i, m)
            size = max(size, raw.FPDFText_GetFontSize(tp.raw, i) * math.sqrt(abs(m.a * m.d - m.b * m.c)))
        if chars:
            out.append((''.join(chars), size))
        return [(clean(t).strip(), sz) for t, sz in out]
    finally:
        tp.close()


def biggest_line(page) -> str:
    """The title of a paper is usually the largest text on its first page."""
    best, size = '', 0.0
    for text, sz in lines_with_size(page):
        if len(text) < 6 or ARXIV.match(text):
            continue
        if sz > size + 0.5:
            best, size = text, sz
        elif abs(sz - size) <= 0.5 and best and len(best) < 200:
            best += ' ' + text  # a title that wraps onto a second line
    return re.sub(r'\s+', ' ', best).strip()


def read_pdf(path: Path) -> PdfInfo:
    doc = pdfium.PdfDocument(path)
    try:
        return _read(doc, Path(path))
    finally:
        doc.close()


def _read(doc, path: Path) -> PdfInfo:
    texts = [page_text(doc[i]) for i in range(len(doc))]
    text = '\n'.join(f'<!-- page {n} -->\n{t.strip()}\n' for n, t in enumerate(texts, 1))
    info = PdfInfo(pages=len(doc), text=text)

    head = '\n'.join(texts[:2])
    meta = {k.lower(): v for k, v in (doc.get_metadata_dict() or {}).items()}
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
        title = biggest_line(doc[0]) if len(doc) else ''
    info.title = title
    if a := (meta.get('author') or '').strip():
        info.authors = [x.strip() for x in re.split(r';|\band\b|,(?=\s*[A-Z][a-z]+\s+[A-Z])', a) if x.strip()]
    return info
