"""Build topic groups for the papers in a collection (or the whole library).

Each paper's text (title, abstract and body, without the references) is split into chunks.
Noun phrases that share a chunk are linked, and hierarchical Leiden finds the communities
(see build.py). A community's chunks lead back to its papers. Groups keep their ids across
rebuilds when their phrases mostly stay the same (match.py).
"""
from __future__ import annotations

import hashlib
import math
import json
import re
import threading
import time
from collections import Counter
from dataclasses import dataclass, field
from pathlib import Path

from ..library.store import Library, Paper
from cyberpunk_shared.phrases.build import cluster, noun_graph, prune
from cyberpunk_shared.phrases.extract import NounPhrases
from cyberpunk_shared.phrases.match import match, new_id
from . import naming

CHUNK_TOKENS = 1200
KEY_IDEAS = 8
#: A paper joins a group when at least this share of its chunks are in the group, or it is the
#: group's main paper for at least 2 chunks. Keeps groups from listing every paper that mentions a phrase once.
MIN_SHARE = 0.25

#: Too general to name a group. From the Zettelkasten, plus words every paper in this field uses.
GENERIC = {'model', 'method', 'approach', 'system', 'data', 'task', 'result', 'paper', 'work', 'example',
           'tool', 'material', 'concept', 'process', 'technique', 'way', 'thing', 'step', 'part'}

#: Academic boilerplate: found in most papers, never what a group is about. Kept out of labels only.
BOILERPLATE = {
    'future research', 'future work', 'previous studies', 'previous work', 'prior work', 'recent works', 'recent work',
    'recent years', 'wide range', 'novel framework', 'practical applications', 'experimental setup',
    'experimental results', 'total number', 'abstract level', 'reliable results', 'various domains',
    'different domains', 'diverse scenarios', 'different scenarios', 'specific scenarios', 'real world',
    'real-world', 'data points', 'key findings', 'main contributions', 'case study', 'results show',
    'study introduces', 'new paradigm', 'certain aspects', 'crucial role', 'significant impact',
    'promising results', 'large number', 'empirical results', 'first time', 'remainder', 'related works',
}

SCHEMA = """
CREATE TABLE IF NOT EXISTS phrase_cache (key TEXT PRIMARY KEY, phrases TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS groups (
  scope TEXT NOT NULL, id TEXT NOT NULL, level INTEGER NOT NULL, parent TEXT,
  label TEXT NOT NULL, phrases TEXT NOT NULL, members TEXT NOT NULL,
  PRIMARY KEY (scope, id));
CREATE TABLE IF NOT EXISTS group_papers (
  scope TEXT NOT NULL, gid TEXT NOT NULL, key TEXT NOT NULL, chunks INTEGER NOT NULL, share REAL NOT NULL,
  PRIMARY KEY (scope, gid, key));
CREATE TABLE IF NOT EXISTS group_state (scope TEXT PRIMARY KEY, built REAL, seconds REAL, papers INTEGER,
  chunks INTEGER, phrases INTEGER, fingerprint TEXT);
"""

REFS = re.compile(r'^\s*(?:\d+\.?\s*)?(references|bibliography|works cited)\s*$', re.I | re.M)
PAGE = re.compile(r'^<!-- page \d+ -->$', re.M)


def estimate_tokens(text: str) -> int:
    return len(text) // 4 + 1


def split(text: str, max_tokens: int = CHUNK_TOKENS) -> list[str]:
    """Paragraphs packed into parts of about max_tokens. A huge paragraph is cut by length."""
    parts, cur, size = [], [], 0
    for para in re.split(r'\n\s*\n', text):
        para = para.strip()
        if not para:
            continue
        n = estimate_tokens(para)
        if n > max_tokens:
            step = max_tokens * 4
            pieces = [para[i:i + step] for i in range(0, len(para), step)]
        else:
            pieces = [para]
        for piece in pieces:
            n = estimate_tokens(piece)
            if cur and size + n > max_tokens:
                parts.append('\n\n'.join(cur))
                cur, size = [], 0
            cur.append(piece)
            size += n
    if cur:
        parts.append('\n\n'.join(cur))
    return parts


def body(text: str) -> str:
    """The paper's body: page markers out, and everything from the last References heading in
    the second half on (references, then usually appendices)."""
    text = PAGE.sub('', text)
    cut = [m.start() for m in REFS.finditer(text) if m.start() > len(text) * 0.4]
    return text[:cut[-1]] if cut else text


def paper_text(lib: Library, p: Paper) -> str:
    parts = [p.title, p.abstract]
    content = lib.folder(p.key) / 'content.md'
    if p.has_pdf and content.exists():
        parts.append(body(content.read_text(errors='replace')))
    return '\n\n'.join(x for x in parts if x)


@dataclass
class Chunk:
    id: str
    key: str  # the paper
    text: str

    @property
    def sha(self) -> str:
        return hashlib.sha256(self.text.encode()).hexdigest()


def chunks_for(lib: Library, papers: list[Paper]) -> list[Chunk]:
    out = []
    for p in papers:
        for n, t in enumerate(split(paper_text(lib, p), CHUNK_TOKENS)):
            out.append(Chunk(f'{p.key}#{n}', p.key, t))
    return out


def singular(word: str) -> str:
    if len(word) <= 3 or word.endswith('ss'):
        return word
    if word.endswith('es') and word[:-2].endswith(('s', 'x', 'ch', 'sh')):
        return word[:-2]
    return word[:-1] if word.endswith('s') else word


def for_papers(phrases: dict[str, list[str]], chunk_paper: dict[str, str]) -> dict[str, list[str]]:
    """Keep phrases that can link papers.

    The Zettelkasten keeps every phrase, because each note is its own idea. Papers have a lot of
    their own vocabulary, and their citations add surnames, so groups came out one paper each.
    Here a phrase must be found in at least two papers (when there are enough papers), and a lone
    word counts only if it is hyphenated (LLM-based). Lone proper nouns are mostly names and places.
    """
    papers_with: dict[str, set[str]] = {}
    for cid, ps in phrases.items():
        for p in ps:
            papers_with.setdefault(p, set()).add(chunk_paper[cid])
    min_papers = 2 if len(set(chunk_paper.values())) >= 4 else 1
    keep = {p for p, ks in papers_with.items()
            if len(ks) >= min_papers and (' ' in p or '-' in p) and not p.startswith('-') and not p.endswith('-')}
    return {cid: [p for p in ps if p in keep] for cid, ps in phrases.items()}


def key_ideas(members: set[str], score: dict[str, float]) -> list[str]:
    """A group's phrases, most telling first, without plurals of ones already listed."""
    seen, out = set(), []
    for m in sorted(members, key=lambda m: (-score.get(m, 0), m)):
        idea = m.lower()
        stem = ' '.join(singular(w) for w in idea.split())
        if stem in seen or stem in GENERIC or idea in BOILERPLATE:
            continue
        seen.add(stem)
        out.append(idea)
    return out[:KEY_IDEAS]


@dataclass
class Job:
    state: str = 'idle'  # idle | running | done | error
    step: str = ''
    error: str = ''
    started: float = 0.0
    done: int = 0
    total: int = 0


@dataclass
class Grouper:
    lib: Library
    np: NounPhrases
    jobs: dict[str, Job] = field(default_factory=dict)
    lock: threading.Lock = field(default_factory=threading.Lock)

    def __post_init__(self):
        with self.lib.tx() as db:
            db.executescript(SCHEMA)
        naming.setup(self.lib)

    # ---- phrases, cached by chunk text

    def phrases(self, chunks: list[Chunk], job: Job) -> dict[str, list[str]]:
        key = {c.id: f'{self.np.name}:{c.sha}' for c in chunks}
        with self.lib.tx() as db:
            have = {k: json.loads(v) for k, v in db.execute(
                f'SELECT key, phrases FROM phrase_cache WHERE key IN ({",".join("?" * len(set(key.values())))})',
                list(set(key.values()))).fetchall()} if chunks else {}
        todo = list({key[c.id]: c for c in chunks if key[c.id] not in have}.values())
        job.total = len(todo)
        for i, c in enumerate(todo):
            job.step = f'finding phrases in passage {i + 1} of {len(todo)}'
            job.done = i
            have[key[c.id]] = self.np.extract(c.text)
            if (i + 1) % 20 == 0 or i + 1 == len(todo):  # save as it goes, so a crash loses little
                with self.lib.tx() as db:
                    db.executemany('INSERT OR REPLACE INTO phrase_cache VALUES (?, ?)',
                                   [(key[x.id], json.dumps(have[key[x.id]])) for x in todo[max(0, i - 19):i + 1]])
        return {c.id: have[key[c.id]] for c in chunks}

    # ---- build

    def start(self, scope: str) -> Job:
        with self.lock:
            job = self.jobs.get(scope)
            if job and job.state == 'running':
                return job
            job = self.jobs[scope] = Job(state='running', started=time.time(), step='reading papers')
        threading.Thread(target=self._run, args=(scope, job), daemon=True).start()
        return job

    def _run(self, scope: str, job: Job):
        try:
            self.build(scope, job)
            job.state, job.step = 'done', ''
        except Exception as e:  # noqa: BLE001 - reported to the user through the job
            job.state, job.error = 'error', f'{type(e).__name__}: {e}'

    def build(self, scope: str, job: Job | None = None) -> dict:
        job = job or Job(state='running')
        t0 = time.monotonic()
        papers = self.lib.list(scope)
        chunks = chunks_for(self.lib, papers)
        chunk_paper = {c.id: c.key for c in chunks}
        phrases = for_papers(self.phrases(chunks, job), chunk_paper)
        job.step = 'clustering'
        graph = prune(noun_graph(phrases))
        clusters = cluster(graph)
        per_paper = Counter(c.key for c in chunks)
        # For labels: in how many papers each phrase appears, across the scope.
        papers_with: dict[str, set[str]] = {}
        for cid, ps in phrases.items():
            for p in ps:
                papers_with.setdefault(p, set()).add(chunk_paper[cid])
        n_papers = max(1, len(papers))

        with self.lib.tx() as db:
            old = [(gid, level, set(json.loads(m))) for gid, level, m in
                   db.execute('SELECT id, level, members FROM groups WHERE scope = ?', (scope,))]
        ids = match([(c.level, c.members) for c in clusters], old)
        gid = {c.id: (i or new_id()) for c, i in zip(clusters, ids)}

        rows, members = [], []
        for c in clusters:
            count = Counter(chunk_paper[ch] for ch in c.chunks)
            top = count.most_common(1)[0][0] if count else None
            # TF-IDF over papers: common in this group's papers, rare across the scope.
            mine = set(count)
            score = {m: len(papers_with.get(m, set()) & mine) * math.log(1 + n_papers / len(papers_with.get(m, {''}))) ** 2
                     for m in c.members}
            ideas = key_ideas(c.members, score)
            label = ', '.join(ideas[:3]) or f'group {gid[c.id]}'
            rows.append((scope, gid[c.id], c.level, gid.get(c.parent) if c.parent >= 0 else None,
                         label, json.dumps(ideas), json.dumps(sorted(c.members))))
            for key, n in count.items():
                share = n / per_paper[key]
                if share >= MIN_SHARE or (key == top and n >= 2):
                    members.append((scope, gid[c.id], key, n, round(share, 3)))

        fingerprint = hashlib.sha256('\n'.join(sorted(f'{c.id}:{c.sha}' for c in chunks)).encode()).hexdigest()
        stats = {'built': time.time(), 'seconds': round(time.monotonic() - t0, 1), 'papers': len(papers),
                 'chunks': len(chunks), 'phrases': len(graph.nodes), 'fingerprint': fingerprint}
        with self.lib.tx() as db:
            db.execute('DELETE FROM groups WHERE scope = ?', (scope,))
            db.execute('DELETE FROM group_papers WHERE scope = ?', (scope,))
            db.executemany('INSERT INTO groups VALUES (?, ?, ?, ?, ?, ?, ?)', rows)
            db.executemany('INSERT INTO group_papers VALUES (?, ?, ?, ?, ?)', members)
            db.execute('INSERT OR REPLACE INTO group_state VALUES (?, ?, ?, ?, ?, ?, ?)',
                       (scope, stats['built'], stats['seconds'], stats['papers'], stats['chunks'], stats['phrases'],
                        fingerprint))
        return stats

    # ---- read

    def groups(self, scope: str) -> dict:
        with self.lib.tx() as db:
            st = db.execute('SELECT built, seconds, papers, chunks, phrases, fingerprint FROM group_state WHERE scope = ?',
                            (scope,)).fetchone()
            gs = db.execute('SELECT id, level, parent, label, phrases FROM groups WHERE scope = ? ORDER BY level, label',
                            (scope,)).fetchall()
            ps = db.execute('SELECT gid, key, chunks, share FROM group_papers WHERE scope = ? ORDER BY share DESC, key',
                            (scope,)).fetchall()
        papers: dict[str, list[dict]] = {}
        current = self.lib.list(scope)
        present = {p.key for p in current}
        for gid, key, n, share in ps:
            if key not in present:
                continue
            papers.setdefault(gid, []).append({'key': key, 'chunks': n, 'share': share})
        job = self.jobs.get(scope, Job())
        stale = None
        if st:
            stale = len(current) != st[2] or any(p.updated > st[0] for p in current)
        return {
            'built': st[0] if st else None, 'seconds': st[1] if st else None, 'papers': st[2] if st else 0,
            'chunks': st[3] if st else 0, 'phrases': st[4] if st else 0, 'stale': stale,
            'job': {'state': job.state, 'step': job.step, 'error': job.error, 'done': job.done, 'total': job.total},
            'groups': self._named(scope, [{'id': g, 'level': lv, 'parent': par, 'label': lab, 'phrases': json.loads(ph),
                                           'papers': papers.get(g, [])} for g, lv, par, lab, ph in gs]),
        }

    def _named(self, scope: str, groups: list[dict]) -> list[dict]:
        naming.merge(self.lib, scope, groups)
        return groups
