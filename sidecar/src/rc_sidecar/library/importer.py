"""Bring papers into the library: PDFs, BibTeX, and metadata lookups."""
import shutil
from dataclasses import dataclass
from pathlib import Path

import httpx

from . import bibtex, metadata
from .pdf import read_pdf
from .store import Library, Paper


@dataclass
class Imported:
    paper: Paper
    duplicate: bool  # the library already had it; the existing paper is returned
    matched: bool    # metadata was found online, not only guessed from the PDF


def _store_pdf(lib: Library, key: str, src: Path, text: str):
    folder = lib.folder(key)
    folder.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(src, folder / 'original.pdf')
    (folder / 'content.md').write_text(text)


def import_pdf(lib: Library, path: Path, collection: str = '', http: httpx.Client | None = None, online: bool = True,
               meta: dict | None = None) -> Imported:
    """meta: metadata already known (from a search result), used instead of a lookup."""
    path = Path(path)
    if not path.is_file():
        raise FileNotFoundError(path)
    info = read_pdf(path)
    existing = lib.find(doi=info.doi, arxiv=info.arxiv)
    if meta and not existing:
        existing = lib.find(doi=meta.get('doi', ''), arxiv=meta.get('arxiv', ''))
    if not existing and online and not meta:
        with (http or metadata.client()) as h:
            meta = metadata.lookup(h, doi=info.doi, arxiv_id=info.arxiv, title=info.title)
        if meta:
            existing = lib.find(doi=meta.get('doi', ''), arxiv=meta.get('arxiv', ''))
    if existing:
        p = lib.get(existing)
        if not p.has_pdf:  # a BibTeX entry, now with its PDF
            _store_pdf(lib, p.key, path, info.text)
            p = lib.update(p.key, has_pdf=True, pages=info.pages)
        if collection:
            lib.collect(collection, [p.key])
        return Imported(lib.get(p.key), duplicate=True, matched=True)

    fields = meta or {'title': info.title or path.stem, 'authors': info.authors, 'source': 'pdf'}
    fields.setdefault('doi', info.doi)
    fields.setdefault('arxiv', info.arxiv)
    if info.arxiv and not fields.get('arxiv'):
        fields['arxiv'] = info.arxiv
    p = lib.add(Paper(key='', pages=info.pages, has_pdf=True, **fields))
    _store_pdf(lib, p.key, path, info.text)
    if collection:
        lib.collect(collection, [p.key])
    return Imported(lib.get(p.key), duplicate=False, matched=meta is not None)


def import_bibtex(lib: Library, text: str, collection: str = '') -> list[Imported]:
    out = []
    for p in bibtex.parse(text):
        existing = lib.find(doi=p.doi, arxiv=p.arxiv)
        if not existing and p.key:
            try:
                same = lib.get(p.key)
                if metadata.similar(same.title, p.title) > 0.9:
                    existing = same.key
            except KeyError:
                pass
        if existing:
            if collection:
                lib.collect(collection, [existing])
            out.append(Imported(lib.get(existing), duplicate=True, matched=True))
            continue
        # Keep the user's own key unless the library already uses it for another paper.
        try:
            lib.get(p.key)
            p.key = ''
        except KeyError:
            pass
        added = lib.add(p)
        if collection:
            lib.collect(collection, [added.key])
        out.append(Imported(lib.get(added.key), duplicate=False, matched=True))
    return out


def attach_pdf(lib: Library, key: str, path: Path) -> Paper:
    info = read_pdf(Path(path))
    _store_pdf(lib, key, Path(path), info.text)
    return lib.update(key, has_pdf=True, pages=info.pages)


def apply_metadata(lib: Library, key: str, fields: dict) -> Paper:
    """Replace a paper's metadata with a lookup result (or the user's edits). The key stays."""
    keep = {k: v for k, v in fields.items() if k in ('title', 'authors', 'year', 'venue', 'doi', 'arxiv', 'url', 'abstract', 'kind', 'source')}
    return lib.update(key, **keep)
