"""The paper library: one SQLite file and a folder per paper.

    <library>/
      library.db
      papers/<key>/
        original.pdf     the file you imported (if any)
        content.md       extracted text, one "<!-- page N -->" marker per page

The library is global. A project sees its own collection of it, so a paper read for one
project is there for the next. Notes on passages belong to the paper, not the project.
"""
from __future__ import annotations

import json
from contextlib import contextmanager
import re
import sqlite3
import threading
import time
import unicodedata
from dataclasses import asdict, dataclass, field
from pathlib import Path

SCHEMA = """
CREATE TABLE IF NOT EXISTS papers (
  key       TEXT PRIMARY KEY,
  title     TEXT NOT NULL DEFAULT '',
  authors   TEXT NOT NULL DEFAULT '[]',  -- JSON list of "Family, Given"
  year      INTEGER,
  venue     TEXT NOT NULL DEFAULT '',
  doi       TEXT NOT NULL DEFAULT '',
  arxiv     TEXT NOT NULL DEFAULT '',
  url       TEXT NOT NULL DEFAULT '',
  abstract  TEXT NOT NULL DEFAULT '',
  kind      TEXT NOT NULL DEFAULT 'article',  -- the BibTeX entry type
  pages     INTEGER NOT NULL DEFAULT 0,       -- PDF pages; 0 without a PDF
  has_pdf   INTEGER NOT NULL DEFAULT 0,
  source    TEXT NOT NULL DEFAULT '',         -- where the metadata came from: crossref, arxiv, openalex, bibtex, pdf
  extra     TEXT NOT NULL DEFAULT '{}',       -- other BibTeX fields, kept for export
  added     REAL NOT NULL,
  updated   REAL NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS papers_doi ON papers(lower(doi)) WHERE doi != '';
CREATE UNIQUE INDEX IF NOT EXISTS papers_arxiv ON papers(arxiv) WHERE arxiv != '';
CREATE TABLE IF NOT EXISTS collections (
  collection TEXT NOT NULL,   -- a project id
  key        TEXT NOT NULL REFERENCES papers(key) ON DELETE CASCADE,
  added      REAL NOT NULL,
  PRIMARY KEY (collection, key)
);
CREATE TABLE IF NOT EXISTS notes (
  id       INTEGER PRIMARY KEY,
  key      TEXT NOT NULL REFERENCES papers(key) ON DELETE CASCADE,
  page     INTEGER NOT NULL,   -- 1-based
  quote    TEXT NOT NULL,      -- the passage, as selected
  prefix   TEXT NOT NULL DEFAULT '',  -- text just before it, to find it again
  suffix   TEXT NOT NULL DEFAULT '',  -- and just after
  body     TEXT NOT NULL DEFAULT '',  -- the note, Markdown
  created  REAL NOT NULL,
  updated  REAL NOT NULL
);
CREATE INDEX IF NOT EXISTS notes_key ON notes(key, page);
"""


@dataclass
class Paper:
    key: str
    title: str = ''
    authors: list[str] = field(default_factory=list)
    year: int | None = None
    venue: str = ''
    doi: str = ''
    arxiv: str = ''
    url: str = ''
    abstract: str = ''
    kind: str = 'article'
    pages: int = 0
    has_pdf: bool = False
    source: str = ''
    extra: dict = field(default_factory=dict)
    added: float = 0
    updated: float = 0
    collections: list[str] = field(default_factory=list)
    notes: int = 0

    def to_dict(self) -> dict:
        return asdict(self)


EDITABLE = ('title', 'authors', 'year', 'venue', 'doi', 'arxiv', 'url', 'abstract', 'kind')


def ascii_word(s: str) -> str:
    s = unicodedata.normalize('NFKD', s).encode('ascii', 'ignore').decode()
    return re.sub(r'[^a-z0-9]', '', s.lower())


STOP = {'a', 'an', 'the', 'on', 'of', 'in', 'for', 'and', 'to', 'with', 'towards', 'toward', 'via', 'is', 'are', 'can', 'do', 'from', 'by', 'at'}


def base_key(authors: list[str], year: int | None, title: str) -> str:
    """A citation key in the common form: yao2023react."""
    family = authors[0].split(',')[0] if authors else 'anon'
    words = [ascii_word(w) for w in re.split(r'[\s:/-]+', title)]
    first = next((w for w in words if w and w not in STOP), 'paper')
    return f'{ascii_word(family) or "anon"}{year or "nd"}{first}'


class Library:
    def __init__(self, root: Path):
        self.root = Path(root)
        (self.root / 'papers').mkdir(parents=True, exist_ok=True)
        self._lock = threading.RLock()
        self.db = sqlite3.connect(self.root / 'library.db', check_same_thread=False)
        self.db.row_factory = sqlite3.Row
        self.db.execute('PRAGMA foreign_keys = ON')
        self.db.execute('PRAGMA journal_mode = WAL')
        self.db.executescript(SCHEMA)

    def folder(self, key: str) -> Path:
        return self.root / 'papers' / key

    def _all(self, sql: str, args=()) -> list[sqlite3.Row]:
        """A read on the shared connection. Requests run on several threads, so reads lock too."""
        with self._lock:
            return self.db.execute(sql, args).fetchall()

    def _one(self, sql: str, args=()) -> sqlite3.Row | None:
        with self._lock:
            return self.db.execute(sql, args).fetchone()

    @contextmanager
    def tx(self):
        """One transaction on the shared connection, for code outside this class."""
        with self._lock, self.db:
            yield self.db

    # Papers

    def new_key(self, authors: list[str], year: int | None, title: str) -> str:
        base = base_key(authors, year, title)
        key, n = base, 0
        while self._one('SELECT 1 FROM papers WHERE key = ?', (key,)):
            n += 1
            key = base + 'abcdefghijklmnopqrstuvwxyz'[(n - 1) % 26] * ((n - 1) // 26 + 1)
        return key

    def find(self, doi: str = '', arxiv: str = '') -> str | None:
        """The key of a paper with this DOI or arXiv id, if the library has it."""
        if doi:
            r = self._one('SELECT key FROM papers WHERE lower(doi) = lower(?)', (doi,))
            if r:
                return r['key']
        if arxiv:
            r = self._one('SELECT key FROM papers WHERE arxiv = ?', (arxiv,))
            if r:
                return r['key']
        return None

    def add(self, p: Paper) -> Paper:
        now = time.time()
        with self._lock, self.db:
            if not p.key:
                p.key = self.new_key(p.authors, p.year, p.title)
            p.added = p.updated = now
            self.db.execute(
                'INSERT INTO papers (key, title, authors, year, venue, doi, arxiv, url, abstract, kind, pages, has_pdf, source, extra, added, updated)'
                ' VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)',
                (p.key, p.title, json.dumps(p.authors), p.year, p.venue, p.doi, p.arxiv, p.url, p.abstract, p.kind,
                 p.pages, int(p.has_pdf), p.source, json.dumps(p.extra), now, now))
        self.folder(p.key).mkdir(parents=True, exist_ok=True)
        return self.get(p.key)

    def update(self, key: str, **fields) -> Paper:
        sets, vals = [], []
        for k, v in fields.items():
            if k not in EDITABLE + ('pages', 'has_pdf', 'source', 'extra'):
                raise ValueError(f'{k} cannot be changed')
            if k in ('authors', 'extra'):
                v = json.dumps(v)
            if k == 'has_pdf':
                v = int(v)
            sets.append(f'{k} = ?')
            vals.append(v)
        if sets:
            with self._lock, self.db:
                cur = self.db.execute(f'UPDATE papers SET {", ".join(sets)}, updated = ? WHERE key = ?', (*vals, time.time(), key))
                if cur.rowcount == 0:
                    raise KeyError(key)
        return self.get(key)

    def _paper(self, r: sqlite3.Row) -> Paper:
        cols = [c['collection'] for c in self._all('SELECT collection FROM collections WHERE key = ?', (r['key'],))]
        n = self._one('SELECT count(*) FROM notes WHERE key = ?', (r['key'],))[0]
        return Paper(key=r['key'], title=r['title'], authors=json.loads(r['authors']), year=r['year'], venue=r['venue'],
                     doi=r['doi'], arxiv=r['arxiv'], url=r['url'], abstract=r['abstract'], kind=r['kind'],
                     pages=r['pages'], has_pdf=bool(r['has_pdf']), source=r['source'], extra=json.loads(r['extra']),
                     added=r['added'], updated=r['updated'], collections=cols, notes=n)

    def get(self, key: str) -> Paper:
        r = self._one('SELECT * FROM papers WHERE key = ?', (key,))
        if not r:
            raise KeyError(key)
        return self._paper(r)

    def list(self, collection: str = '', q: str = '') -> list[Paper]:
        sql, args = 'SELECT p.* FROM papers p', []
        where = []
        if collection:
            sql += ' JOIN collections c ON c.key = p.key AND c.collection = ?'
            args.append(collection)
        for word in q.split():
            where.append('(p.title LIKE ? OR p.authors LIKE ? OR p.key LIKE ? OR p.venue LIKE ? OR CAST(p.year AS TEXT) = ?)')
            like = f'%{word}%'
            args += [like, like, like, like, word]
        if where:
            sql += ' WHERE ' + ' AND '.join(where)
        sql += ' ORDER BY p.added DESC'
        return [self._paper(r) for r in self._all(sql, args)]

    def delete(self, key: str):
        import shutil
        with self._lock, self.db:
            self.db.execute('DELETE FROM papers WHERE key = ?', (key,))
        shutil.rmtree(self.folder(key), ignore_errors=True)

    # Collections

    def collect(self, collection: str, keys: list[str]):
        with self._lock, self.db:
            self.db.executemany('INSERT OR IGNORE INTO collections (collection, key, added) VALUES (?,?,?)',
                                [(collection, k, time.time()) for k in keys])

    def uncollect(self, collection: str, keys: list[str]):
        with self._lock, self.db:
            self.db.executemany('DELETE FROM collections WHERE collection = ? AND key = ?', [(collection, k) for k in keys])

    # Notes

    def notes(self, key: str) -> list[dict]:
        return [dict(r) for r in self._all('SELECT * FROM notes WHERE key = ? ORDER BY page, id', (key,))]

    def add_note(self, key: str, page: int, quote: str, prefix: str = '', suffix: str = '', body: str = '') -> dict:
        self.get(key)
        now = time.time()
        with self._lock, self.db:
            cur = self.db.execute('INSERT INTO notes (key, page, quote, prefix, suffix, body, created, updated) VALUES (?,?,?,?,?,?,?,?)',
                                  (key, page, quote, prefix, suffix, body, now, now))
        return dict(self._one('SELECT * FROM notes WHERE id = ?', (cur.lastrowid,)))

    def update_note(self, note_id: int, body: str) -> dict:
        with self._lock, self.db:
            cur = self.db.execute('UPDATE notes SET body = ?, updated = ? WHERE id = ?', (body, time.time(), note_id))
            if cur.rowcount == 0:
                raise KeyError(note_id)
        return dict(self._one('SELECT * FROM notes WHERE id = ?', (note_id,)))

    def delete_note(self, note_id: int):
        with self._lock, self.db:
            self.db.execute('DELETE FROM notes WHERE id = ?', (note_id,))
