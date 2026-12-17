"""The passage index: index.db next to library.db.

Every paper is split into passages (passages.py). Passages go into an FTS5 table for keyword
search, and get an embedding when an embedding model answers. Search runs both and fuses the
two rankings (reciprocal rank fusion). With no embedding model, search is keyword only and
says so.

update() brings the index in line with the library: new or changed papers are split again,
deleted ones are dropped, and passages with no vector for the current model are embedded.
It runs as a background job after every change to the library.
"""
from __future__ import annotations

import re
import sqlite3
import threading
import time
from contextlib import contextmanager
from dataclasses import asdict, dataclass, field

import numpy as np

from ..library.store import Library
from .embed import Embedder, EmbedError
from .passages import fingerprint, split

SCHEMA = """
CREATE TABLE IF NOT EXISTS passages (
  id INTEGER PRIMARY KEY, key TEXT NOT NULL, page INTEGER NOT NULL, n INTEGER NOT NULL, text TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS passages_key ON passages(key);
CREATE VIRTUAL TABLE IF NOT EXISTS passages_fts USING fts5(text, content='passages', content_rowid='id',
  tokenize='porter unicode61');
CREATE TABLE IF NOT EXISTS vectors (id INTEGER PRIMARY KEY REFERENCES passages(id) ON DELETE CASCADE,
  model TEXT NOT NULL, vec BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS indexed (key TEXT PRIMARY KEY, fingerprint TEXT NOT NULL, passages INTEGER NOT NULL);
"""

#: Each ranking contributes 1 / (RRF_K + rank). 60 is the usual constant.
RRF_K = 60
#: How deep each ranking goes before fusing.
DEPTH = 50


@dataclass
class Hit:
    id: int
    key: str
    page: int
    text: str
    score: float
    keyword_rank: int | None = None
    vector_rank: int | None = None


@dataclass
class Job:
    state: str = 'idle'  # idle | running | done | error
    step: str = ''
    error: str = ''
    started: float = 0.0
    done: int = 0
    total: int = 0


def fts_query(q: str) -> str:
    """Words OR'd as quoted terms, so user text can't break FTS syntax. Porter stems them."""
    words = [w for w in re.findall(r'\w+', q.lower()) if len(w) > 1]
    return ' OR '.join(f'"{w}"' for w in words)


@dataclass
class Index:
    lib: Library
    embedder: Embedder = field(default_factory=Embedder)
    job: Job = field(default_factory=Job)
    embed_error: str = ''

    def __post_init__(self):
        self._lock = threading.RLock()
        self._again = False
        self._cache: tuple[tuple, np.ndarray, np.ndarray] | None = None  # (stamp, ids, matrix)
        self.db = sqlite3.connect(self.lib.root / 'index.db', check_same_thread=False)
        self.db.execute('PRAGMA foreign_keys = ON')
        self.db.execute('PRAGMA journal_mode = WAL')
        self.db.executescript(SCHEMA)

    @contextmanager
    def tx(self):
        with self._lock, self.db:
            yield self.db

    # ---- keeping it current

    def _reindex(self, key: str, fp: str, passages) -> None:
        with self.tx() as db:
            old = [r[0] for r in db.execute('SELECT id FROM passages WHERE key = ?', (key,))]
            for pid in old:  # external-content FTS needs the old text to delete
                db.execute("INSERT INTO passages_fts(passages_fts, rowid, text) "
                           "SELECT 'delete', id, text FROM passages WHERE id = ?", (pid,))
            db.execute('DELETE FROM passages WHERE key = ?', (key,))
            for p in passages:
                cur = db.execute('INSERT INTO passages(key, page, n, text) VALUES (?, ?, ?, ?)', (p.key, p.page, p.n, p.text))
                db.execute('INSERT INTO passages_fts(rowid, text) VALUES (?, ?)', (cur.lastrowid, p.text))
            if fp:
                db.execute('INSERT OR REPLACE INTO indexed VALUES (?, ?, ?)', (key, fp, len(passages)))
            else:
                db.execute('DELETE FROM indexed WHERE key = ?', (key,))

    def update(self, job: Job | None = None) -> dict:
        job = job or Job()
        papers = self.lib.list()
        with self.tx() as db:
            have = dict(db.execute('SELECT key, fingerprint FROM indexed').fetchall())
        keys = {p.key for p in papers}
        for gone in set(have) - keys:
            self._reindex(gone, '', [])
        changed = 0
        job.total = len(papers)
        for i, p in enumerate(papers):
            job.step, job.done = f'reading paper {i + 1} of {len(papers)}', i
            f = self.lib.folder(p.key) / 'content.md'
            content = f.read_text(errors='replace') if p.has_pdf and f.exists() else ''
            fp = fingerprint(p.title, p.abstract, content)
            if have.get(p.key) != fp:
                self._reindex(p.key, fp, split(p.key, p.title, p.abstract, content))
                changed += 1
        embedded = self.embed_missing(job)
        return {'papers': len(papers), 'changed': changed, 'embedded': embedded, 'embed_error': self.embed_error}

    def embed_missing(self, job: Job) -> int:
        model = self.embedder.name
        with self.tx() as db:
            db.execute('DELETE FROM vectors WHERE model != ?', (model,))
            todo = db.execute('SELECT p.id, p.text FROM passages p LEFT JOIN vectors v ON v.id = p.id '
                              'WHERE v.id IS NULL ORDER BY p.id').fetchall()
        self.embed_error = ''
        job.total, done = len(todo), 0
        for s in range(0, len(todo), 64):
            part = todo[s:s + 64]
            job.step, job.done = f'embedding passage {s + 1} of {len(todo)}', s
            try:
                vecs = self.embedder.documents([t for _, t in part])
            except EmbedError as e:
                self.embed_error = str(e)
                break
            with self.tx() as db:
                db.executemany('INSERT OR REPLACE INTO vectors VALUES (?, ?, ?)',
                               [(pid, model, v.astype(np.float32).tobytes()) for (pid, _), v in zip(part, vecs)])
            done += len(part)
        return done

    def start(self) -> Job:
        """Run update() in the background. A call while one runs queues one more run."""
        with self._lock:
            if self.job.state == 'running':
                self._again = True
                return self.job
            self.job = Job(state='running', started=time.time(), step='reading papers')
        threading.Thread(target=self._run, args=(self.job,), daemon=True).start()
        return self.job

    def _run(self, job: Job):
        while True:
            try:
                self.update(job)
                job.state, job.step = 'done', ''
            except Exception as e:  # noqa: BLE001 - reported through the job
                job.state, job.error = 'error', f'{type(e).__name__}: {e}'
            with self._lock:
                if not self._again:
                    return
                self._again = False
                job.state, job.step, job.error = 'running', 'reading papers', ''

    def status(self) -> dict:
        with self.tx() as db:
            passages = db.execute('SELECT count(*) FROM passages').fetchone()[0]
            papers = db.execute('SELECT count(*) FROM indexed').fetchone()[0]
            vectors = db.execute('SELECT count(*) FROM vectors WHERE model = ?', (self.embedder.name,)).fetchone()[0]
        return {'papers': papers, 'passages': passages, 'embedded': vectors, 'model': self.embedder.model,
                'embed_error': self.embed_error, 'job': asdict(self.job)}

    # ---- search

    def _scope(self, collection: str) -> set[str] | None:
        return {p.key for p in self.lib.list(collection)} if collection else None

    def keyword(self, q: str, keys: set[str] | None, depth: int = DEPTH) -> list[int]:
        fq = fts_query(q)
        if not fq:
            return []
        sql = ('SELECT p.id FROM passages_fts f JOIN passages p ON p.id = f.rowid WHERE passages_fts MATCH ? '
               'ORDER BY bm25(passages_fts) LIMIT ?')
        with self.tx() as db:
            rows = db.execute(sql, (fq, depth * 20 if keys is not None else depth)).fetchall()
            if keys is not None:
                own = {r[0] for r in db.execute(
                    f'SELECT id FROM passages WHERE key IN ({",".join("?" * len(keys))})', list(keys))} if keys else set()
                rows = [r for r in rows if r[0] in own]
        return [r[0] for r in rows[:depth]]

    def _matrix(self) -> tuple[np.ndarray, np.ndarray]:
        model = self.embedder.name
        with self.tx() as db:
            stamp = (model, *db.execute('SELECT count(*), max(id) FROM vectors WHERE model = ?', (model,)).fetchone())
            if self._cache and self._cache[0] == stamp:
                return self._cache[1], self._cache[2]
            rows = db.execute('SELECT id, vec FROM vectors WHERE model = ? ORDER BY id', (model,)).fetchall()
        ids = np.array([r[0] for r in rows], dtype=np.int64)
        mat = np.vstack([np.frombuffer(r[1], dtype=np.float32) for r in rows]) if rows else np.zeros((0, 1), np.float32)
        self._cache = (stamp, ids, mat)
        return ids, mat

    def vector(self, q: str, keys: set[str] | None, depth: int = DEPTH) -> list[int]:
        ids, mat = self._matrix()
        if not len(ids):
            return []
        qv = self.embedder.query(q)
        if qv.shape[0] != mat.shape[1]:
            return []
        scores = mat @ qv
        if keys is not None:
            with self.tx() as db:
                own = np.array([r[0] for r in db.execute(
                    f'SELECT id FROM passages WHERE key IN ({",".join("?" * len(keys))})', list(keys))] if keys else [],
                    dtype=np.int64)
            scores = np.where(np.isin(ids, own), scores, -np.inf)
        top = np.argsort(-scores)[:depth]
        return [int(ids[i]) for i in top if np.isfinite(scores[i])]

    def search(self, q: str, collection: str = '', k: int = 8, mode: str = 'hybrid', keys: set[str] | None = None,
               per_paper: int = 0) -> dict:
        """mode: hybrid, keyword or vector. Hybrid falls back to keyword when embedding fails.
        keys: only these papers (overrides collection). per_paper: at most this many hits from one paper."""
        keys = set(keys) if keys is not None else self._scope(collection)
        kw = self.keyword(q, keys) if mode in ('hybrid', 'keyword') else []
        vec, note = [], ''
        if mode in ('hybrid', 'vector'):
            try:
                vec = self.vector(q, keys)
            except EmbedError as e:
                note = f'Keyword search only: {e}'
        score: dict[int, float] = {}
        for ranking in (kw, vec):
            for r, pid in enumerate(ranking):
                score[pid] = score.get(pid, 0.0) + 1 / (RRF_K + r + 1)
        ranked = sorted(score, key=lambda i: -score[i])
        if not ranked:
            return {'hits': [], 'note': note}
        with self.tx() as db:
            rows = {r[0]: r for r in db.execute(
                f'SELECT id, key, page, text FROM passages WHERE id IN ({",".join("?" * len(ranked))})', ranked)}
        top, seen = [], {}
        for i in ranked:
            key = rows[i][1]
            if per_paper and seen.get(key, 0) >= per_paper:
                continue
            seen[key] = seen.get(key, 0) + 1
            top.append(i)
            if len(top) == k:
                break
        kr, vr = {p: i + 1 for i, p in enumerate(kw)}, {p: i + 1 for i, p in enumerate(vec)}
        hits = [Hit(i, rows[i][1], rows[i][2], rows[i][3], round(score[i], 5), kr.get(i), vr.get(i)) for i in top]
        return {'hits': [asdict(h) for h in hits], 'note': note}
