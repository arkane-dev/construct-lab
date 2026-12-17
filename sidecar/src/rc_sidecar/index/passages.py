"""Split a paper into passages that keep their page numbers.

content.md holds one "<!-- page N -->" marker per page. References and what follows them are
left out (see without_references). Each page is cut into windows of about WORDS words that overlap by OVERLAP, so a
sentence on a window's edge is whole in one of them. The title and abstract are passage 0
(page 0), so a paper with no PDF can still be found.
"""
from __future__ import annotations

import hashlib
import re
from dataclasses import dataclass

WORDS = 250
OVERLAP = 50
MIN_WORDS = 20

PAGE = re.compile(r'^<!-- page (\d+) -->$', re.M)
REFS = re.compile(r'^\s*(?:\d+\.?\s*)?(references|bibliography|works cited)\s*$', re.I)
#: A line that looks like part of a reference: a year, a venue word, an author name in one of the
#: common styles, a numbered entry, a page range or a link.
CITE = re.compile(r'\b(?:19|20)\d{2}[a-z]?\b|arXiv|Proceedings|Conference|Journal|doi|pp\.|et al\.|\bIn\b'
                  r'|[A-Z]\. ?[A-Z][a-z]+|[A-Z][a-z]+, [A-Z]\.|[A-Z][a-z]+ [A-Z]{1,2}[,.]|^[A-Z][a-z]+ [A-Z][a-z]+,'
                  r'|^\s*\[\d+\]|^\s*\d+\.\s+[A-Z]|\d+\s*[–-]\s*\d+|URL|https?://|[a-z]\.$')
RUN = 12


@dataclass
class Passage:
    key: str
    page: int  # 0 for title and abstract
    n: int  # order in the paper
    text: str


def pages(content: str) -> list[tuple[int, str]]:
    marks = list(PAGE.finditer(content))
    if not marks:
        return [(1, content)] if content.strip() else []
    return [(int(m.group(1)), content[m.end():marks[i + 1].start() if i + 1 < len(marks) else len(content)])
            for i, m in enumerate(marks)]


def without_references(content: str) -> str:
    """Cut each reference list, from its heading to where lines stop looking like citations.

    Papers often put appendices, Methods or supplementary material after the references, so
    the cut stops at the first run of RUN lines with at most 2 citation-like lines. Page
    markers are kept, and page numbers don't count.
    """
    lines = content.split('\n')
    out, i = [], 0
    while i < len(lines):
        if not REFS.match(lines[i]):
            out.append(lines[i])
            i += 1
            continue
        j = i + 1
        while j < len(lines):
            win = [x for x in lines[j:j + 3 * RUN] if len(x.strip()) > 4 and not PAGE.match(x)][:RUN]
            if not win or sum(bool(CITE.search(x)) for x in win) <= 2:
                break
            j += 1
        # The window stops while its last citation lines are still ahead: take those too.
        for _ in range(RUN):
            if j < len(lines) and (CITE.search(lines[j]) or len(lines[j].strip()) <= 4 or PAGE.match(lines[j])):
                j += 1
        out += [x for x in lines[i:j] if PAGE.match(x)]
        i = j
    return '\n'.join(out)


def windows(words: list[str]) -> list[list[str]]:
    if len(words) <= WORDS:
        return [words]
    step = WORDS - OVERLAP
    out = [words[s:s + WORDS] for s in range(0, len(words) - OVERLAP, step)]
    if len(out) > 1 and len(out[-1]) < MIN_WORDS * 2:  # a short tail joins the window before
        out[-2] = words[(len(out) - 2) * step:]
        out.pop()
    return out


def split(key: str, title: str, abstract: str, content: str) -> list[Passage]:
    out = []
    head = '\n\n'.join(x for x in (title, abstract) if x)
    if head:
        out.append(Passage(key, 0, 0, head))
    for page, text in pages(without_references(content)):
        for w in windows(text.split()):
            if len(w) >= MIN_WORDS:
                out.append(Passage(key, page, len(out), ' '.join(w)))
    return out


def fingerprint(title: str, abstract: str, content: str) -> str:
    return hashlib.sha256('\x00'.join((title, abstract, content)).encode()).hexdigest()[:16]
