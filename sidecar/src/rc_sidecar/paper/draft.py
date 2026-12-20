"""A paper section drafted from the library's passages and the project's own results.

Pure functions: the app makes the model calls, as in Q&A.

1. prepare(): passages from the project's collection for the section's topic, then the
   recorded results, all numbered. The results carry no key: they're the authors' own work.
2. The draft is checked claim by claim with qa.claims and qa.apply. A claim about a result is
   checked against that result's text, so a wrong number is caught like a wrong citation.
3. latex(): the checked draft as LaTeX. Library sources become \\cite{key}. Flagged claims
   get a "% CHECK" comment, so they're seen before the paper goes out.
"""
from __future__ import annotations

import re

from ..index.service import Index
from ..library.store import Library
from ..qa.answer import label
from ..review.draft import latex_escape, render

K = 10
PER_PAPER = 3
MAX_RESULTS = 15

SYSTEM = """You write one section of a research paper for its authors, from numbered excerpts.
Some excerpts come from papers in their library. Others, labelled "our result", are the authors' own analyses.
Rules:
- Every sentence that states a fact ends with its sources in brackets, like [2] or [1][4].
- Use only what the excerpts say. No outside knowledge, and no number that isn't in an excerpt.
- Report the authors' results as theirs ("we found"), with the numbers as given. Call an exploratory result
  exploratory and an interim one interim.
- Refer to other work by what it did ("one study measured…"), never as "excerpt 3".
- Write 2 to 4 paragraphs of plain sentences. No headings, no lists, no LaTeX, no preamble."""


def prepare(index: Index | None, lib: Library, heading: str, notes: str = '', collection: str = '',
            results: list[dict] | None = None, k: int = K) -> dict:
    """results: [{'name', 'text', 'status'}], the recorded analyses to draw on."""
    heading = heading.strip()
    if not heading:
        raise ValueError('the section needs a heading')
    sources, note = [], ''
    if index is not None and k > 0:
        found = index.search(f'{heading} {notes}'.strip(), collection, k, per_paper=PER_PAPER)
        note = found['note']
        for h in found['hits']:
            try:
                p = lib.get(h['key'])
            except KeyError:
                p = None
            sources.append({'n': len(sources) + 1, 'id': h['id'], 'key': h['key'], 'page': h['page'], 'text': h['text'],
                            'title': p.title if p else h['key'], 'label': label(p, h['key'], h['page'])})
    for r in (results or [])[:MAX_RESULTS]:
        text = ' '.join(str(r.get('text', '')).split())
        if not text:
            continue
        status = str(r.get('status') or '').strip()
        name = str(r.get('name') or 'analysis').strip()
        sources.append({'n': len(sources) + 1, 'id': 0, 'key': '', 'page': 0, 'text': text, 'title': name,
                        'label': f'our result, {status}: {name}' if status else f'our result: {name}'})
    if not sources:
        raise ValueError('nothing to draw on: no passages in the library match, and no results were given')
    excerpts = '\n\n'.join(f"[{s['n']}] ({s['label']}) {s['text']}" for s in sources)
    topic = f'Section: {heading}' + (f'\nWhat it should cover: {notes.strip()}' if notes.strip() else '')
    return {'sources': sources, 'system': SYSTEM, 'prompt': f'{topic}\n\nExcerpts:\n\n{excerpts}\n\nWrite the section.',
            'note': note}


def slug(s: str) -> str:
    return re.sub(r'[^a-z0-9]+', '-', s.lower()).strip('-')[:40] or 'section'


def latex(heading: str, result: dict, sources: list[dict], level: str = 'section') -> dict:
    """{'text': the section as LaTeX, 'cited': library keys in order, 'flags': flagged claims}."""
    cmd = level if level in ('section', 'subsection', 'subsubsection') else 'section'
    cited: list[str] = []
    paras, flags = render(result, sources, True, cited)
    head = f'\\{cmd}{{{latex_escape(heading.strip())}}}\\label{{sec:{slug(heading)}}}'
    return {'text': '\n\n'.join([head, *paras]) + '\n', 'cited': cited, 'flags': flags}
