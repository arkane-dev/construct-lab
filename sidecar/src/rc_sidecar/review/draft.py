"""Literature review drafts. Pure functions and storage; the app makes the model calls.

1. outline(): one section per top-level group that has papers, named by the group's model
   name (or its key phrases), largest first. Papers in no group go to "Other work".
2. section(): passages from the section's own papers for its topic, at most PER_PAPER from
   one paper so the section draws on many, and the prompt that writes it.
3. The answer is checked claim by claim, exactly as in Q&A (qa/answer.py).
4. export(): Markdown with Pandoc citations [@key], or LaTeX with \\cite{key}, plus the BibTeX
   of the cited papers. Flagged claims are exported with a comment naming the flag.
"""
from __future__ import annotations

import json
import re
import time

from ..index.service import Index
from ..library import bibtex
from ..library.store import Library
from ..qa.answer import label
from ..stats.apa import tex_symbols

SCHEMA = """
CREATE TABLE IF NOT EXISTS reviews (
  id INTEGER PRIMARY KEY, collection TEXT NOT NULL DEFAULT '', title TEXT NOT NULL, question TEXT NOT NULL DEFAULT '',
  sections TEXT NOT NULL, model TEXT NOT NULL DEFAULT '', created REAL NOT NULL, updated REAL NOT NULL);
CREATE INDEX IF NOT EXISTS reviews_collection ON reviews(collection, updated);
"""

K = 12
PER_PAPER = 3
#: A group with fewer papers than this goes to "Other work": one paper is a summary, not a synthesis.
MIN_PAPERS = 2
OTHER = 'Other work'

SYSTEM = """You write one section of a literature review for a researcher, from numbered excerpts of the papers in that section.
Rules:
- Synthesise across the papers: what they share, where they differ, what each adds, and what is still open.
- Every sentence ends with its sources in brackets, like [2] or [1][4]. That includes opening and summing-up
  sentences: they cite the excerpts they sum up.
- Use only what the excerpts say. No outside knowledge.
- Refer to work by what it did ("one study measured…"), never as "excerpt 3".
- Write 2 to 4 paragraphs of plain sentences. No headings, no lists, no preamble, no conclusion about the review itself."""

FLAGS = {'partial': 'partly supported', 'contradicted': 'sources disagree', 'unsupported': 'not in the cited passage',
         'uncited': 'no source', 'unchecked': 'not checked'}


def setup(lib: Library):
    with lib.tx() as db:
        db.executescript(SCHEMA)


def outline(groups: dict, papers: list) -> list[dict]:
    keys = {p.key for p in papers}
    top = [g for g in groups['groups']
           if g['level'] == 0 and len({x['key'] for x in g['papers']} & keys) >= MIN_PAPERS]
    top.sort(key=lambda g: -len(g['papers']))
    sections, placed = [], set()
    for g in top:
        ks = [x['key'] for x in sorted(g['papers'], key=lambda x: -x['share']) if x['key'] in keys]
        placed |= set(ks)
        sections.append({'title': g.get('name') or g['label'], 'summary': g.get('summary', ''), 'keys': ks, 'group': g['id']})
    rest = [p.key for p in papers if p.key not in placed]
    if rest:
        sections.append({'title': OTHER, 'summary': '', 'keys': rest, 'group': ''})
    return sections


def section(index: Index, lib: Library, title: str, summary: str, keys: list[str], question: str = '', k: int = K) -> dict:
    query = ' '.join(x for x in (title if title != OTHER else '', summary, question) if x) or ' '.join(
        lib.get(key).title for key in keys[:5])
    found = index.search(query, k=k, keys=set(keys), per_paper=PER_PAPER)
    sources = []
    for n, h in enumerate(found['hits'], 1):
        try:
            p = lib.get(h['key'])
        except KeyError:
            p = None
        sources.append({'n': n, 'id': h['id'], 'key': h['key'], 'page': h['page'], 'text': h['text'],
                        'title': p.title if p else h['key'], 'label': label(p, h['key'], h['page'])})
    excerpts = '\n\n'.join(f"[{s['n']}] ({s['label']}) {s['text']}" for s in sources)
    topic = f'Section: {title}' + (f'\nWhat ties these papers together: {summary}' if summary else '')
    if question:
        topic += f'\nThe review serves this research question: {question}'
    return {'sources': sources, 'system': SYSTEM, 'prompt': f'{topic}\n\nExcerpts:\n\n{excerpts}\n\nWrite the section.',
            'note': found['note']}


# ---- storage

def save(lib: Library, collection: str, title: str, question: str, sections: list[dict], model: str = '',
         review_id: int | None = None) -> int:
    now = time.time()
    with lib.tx() as db:
        if review_id:
            cur = db.execute('UPDATE reviews SET title = ?, question = ?, sections = ?, model = ?, updated = ? WHERE id = ?',
                             (title, question, json.dumps(sections), model, now, review_id))
            if cur.rowcount:
                return review_id
        cur = db.execute('INSERT INTO reviews (collection, title, question, sections, model, created, updated) '
                         'VALUES (?, ?, ?, ?, ?, ?, ?)', (collection, title, question, json.dumps(sections), model, now, now))
        return cur.lastrowid


def _row(r) -> dict:
    return {'id': r['id'], 'collection': r['collection'], 'title': r['title'], 'question': r['question'],
            'sections': json.loads(r['sections']), 'model': r['model'], 'created': r['created'], 'updated': r['updated']}


def get(lib: Library, review_id: int) -> dict:
    r = lib._one('SELECT * FROM reviews WHERE id = ?', (review_id,))
    if not r:
        raise KeyError(review_id)
    return _row(r)


def listing(lib: Library, collection: str) -> list[dict]:
    rows = lib._all('SELECT * FROM reviews WHERE collection = ? ORDER BY updated DESC', (collection,))
    return [{k: v for k, v in _row(r).items() if k != 'sections'} | {'sections': len(json.loads(r['sections']))}
            for r in rows]


def delete(lib: Library, review_id: int):
    with lib.tx() as db:
        db.execute('DELETE FROM reviews WHERE id = ?', (review_id,))


# ---- export

def latex_escape(s: str) -> str:
    s = s.replace('\\', r'\textbackslash{}')
    s = re.sub(r'([&%$#_{}])', r'\\\1', s)
    return tex_symbols(s.replace('~', r'\textasciitilde{}').replace('^', r'\textasciicircum{}'))


def render(result: dict, sources: list[dict], tex: bool, cited: list[str]) -> tuple[list[str], int]:
    """One checked answer as paragraphs, Markdown or LaTeX. Sources with a key are cited by it,
    and the keys are added to cited. Sources without one (the authors' own results) aren't
    cited. Flagged claims get a comment naming the flag. Returns the paragraphs and the flags."""
    by_n = {s['n']: s for s in sources}
    out, flags = [], 0
    for block in result.get('blocks', []):
        parts = []
        for s in block['sentences']:
            keys = []
            for n in s['refs']:
                key = by_n.get(n, {}).get('key')
                if key and key not in keys:
                    keys.append(key)
            for key in keys:
                if key not in cited:
                    cited.append(key)
            text = latex_escape(s['text']) if tex else s['text']
            if keys:
                cite = f"\\cite{{{','.join(keys)}}}" if tex else '[' + '; '.join(f'@{k}' for k in keys) + ']'
                text = re.sub(r'([.!?])$', lambda m: f'~{cite}{m.group(1)}' if tex else f' {cite}{m.group(1)}', text) \
                    if re.search(r'[.!?]$', text) else f'{text} {cite}'
            flag = FLAGS.get(s.get('verdict') or '')
            if flag:
                flags += 1
                note = f": {' '.join(s['note'].split())}" if s.get('note') else ''  # one line: it's a comment
                text += f'%\n% CHECK ({flag}{note})\n' if tex else f' <!-- CHECK: {flag}{note} -->'
            parts.append(text)
        para = ' '.join(parts).replace('\n ', '\n')
        out.append(('- ' if block['kind'] == 'li' and not tex else '') + para)
    return out, flags


def export(lib: Library, review: dict, fmt: str = 'markdown') -> dict:
    """{'text': the review, 'bib': BibTeX of the cited papers, 'flags': how many claims are flagged}."""
    tex = fmt == 'latex'
    out, cited, flags = [], [], 0
    if tex:
        out.append(f"\\section{{{latex_escape(review['title'])}}}")
    else:
        out.append(f"# {review['title']}")
    if review.get('question'):
        out.append(('% ' if tex else '') + f"Research question: {review['question']}")
    for sec in review['sections']:
        result = sec.get('result')
        if not result or result.get('refused') or not result.get('blocks'):
            continue
        out.append(f"\\subsection{{{latex_escape(sec['title'])}}}" if tex else f"## {sec['title']}")
        paras, n = render(result, sec.get('sources', []), tex, cited)
        out += paras
        flags += n
    papers = []
    for key in cited:
        try:
            papers.append(lib.get(key))
        except KeyError:
            pass
    return {'text': '\n\n'.join(out) + '\n', 'bib': bibtex.export(papers), 'flags': flags, 'cited': len(cited)}
