"""Cited Q&A over the passage index. Pure functions: the model calls happen in the app.

1. prepare(): the best passages for the question, numbered, and the prompt that asks for an
   answer citing them as [n].
2. claims(): the answer split into paragraphs, bullets and sentences. Each sentence that
   states something is a claim, with the sources it cites. One check prompt per cited claim.
3. apply(): each check's reply read into a verdict. Claims are marked, never dropped, so the
   reader sees what the sources do and don't support.

The check is the Zettelkasten's: one claim against its cited passages, judged only by them.
"""
from __future__ import annotations

import json
import re

from ..index.service import Index
from ..library.store import Library, Paper

K = 8
REFUSAL = 'NOT IN LIBRARY'

SYSTEM = f"""You answer questions about a researcher's paper library, using only the numbered excerpts given.
Rules:
- Every sentence that states a fact ends with its sources in brackets, like [2] or [1][4].
- Use only what the excerpts say. No outside knowledge.
- If the excerpts don't answer the question, reply with exactly: {REFUSAL}
- Be brief: at most six sentences, or a short list when the question asks for several things.
- Write plain sentences. No headings, no preamble."""

CHECK_SYSTEM = """You check one claim from an answer against the excerpts it cites.
Judge only by what the excerpts say.

Reply with one JSON object and nothing else:
{"verdict": "supported" | "partial" | "contradicted" | "unsupported", "note": "..."}

- supported: the excerpts state it, or it follows directly from them. "note" is empty.
- partial: some of it is stated and some isn't. "note" says, in one sentence, what isn't.
- contradicted: the excerpts show it's wrong. "note" says, in one sentence, what they say instead.
- unsupported: the excerpts don't say it either way. "note" is empty."""

VERDICTS = ('supported', 'partial', 'contradicted', 'unsupported')
THINK = re.compile(r'<think>.*?</think>', re.S)
SENTENCE = re.compile(r'(?<=[.!?\]])\s+(?=[A-Z"“(])')
ABBREV = re.compile(r'(?:\b(?:et al|e\.g|i\.e|Fig|Figs|Eq|vs|cf|approx|No|Sec))\.$', re.I)
CITES = re.compile(r'\[(\d+(?:\s*[,;–-]\s*\d+)*)\]')
BULLET = re.compile(r'^(\s*(?:[-*•]|\d+[.)])\s+)(.*)$')


def short_authors(authors: list[str]) -> str:
    fam = [a.split(',')[0].strip() for a in authors]
    if not fam:
        return 'Anon.'
    if len(fam) == 1:
        return fam[0]
    if len(fam) == 2:
        return f'{fam[0]} and {fam[1]}'
    return f'{fam[0]} et al.'


def label(p: Paper | None, key: str, page: int) -> str:
    who = f'{short_authors(p.authors)} {p.year or "n.d."}' if p else key
    return f'{who}, p. {page}' if page else f'{who}, abstract'


def prepare(index: Index, lib: Library, question: str, collection: str = '', k: int = K) -> dict:
    found = index.search(question, collection, k)
    papers = {p.key: p for p in lib.list(collection)} if collection else {p.key: p for p in lib.list()}
    sources = []
    for n, h in enumerate(found['hits'], 1):
        p = papers.get(h['key'])
        sources.append({'n': n, 'id': h['id'], 'key': h['key'], 'page': h['page'], 'text': h['text'],
                        'title': p.title if p else h['key'], 'label': label(p, h['key'], h['page'])})
    excerpts = '\n\n'.join(f"[{s['n']}] ({s['label']}) {s['text']}" for s in sources)
    return {'sources': sources, 'system': SYSTEM, 'prompt': f'Excerpts:\n\n{excerpts}\n\nQuestion: {question}',
            'note': found['note']}


def clean(answer: str) -> str:
    return THINK.sub('', answer).strip()


def refused(answer: str) -> bool:
    a = clean(answer)
    return a.upper().strip(' .*') == REFUSAL or (a.upper().startswith(REFUSAL) and len(a) < 80)


def refs_in(text: str, count: int) -> list[int]:
    out = []
    for group in CITES.findall(text):
        for part in re.split(r'\s*[,;]\s*', group):
            if m := re.fullmatch(r'(\d+)\s*[–-]\s*(\d+)', part):
                nums = range(int(m.group(1)), int(m.group(2)) + 1)
            else:
                nums = [int(part)]
            out += [n for n in nums if 1 <= n <= count and n not in out]
    return out


def sentences(text: str) -> list[str]:
    out: list[str] = []
    for piece in SENTENCE.split(text.strip()):
        if out and ABBREV.search(out[-1]):
            out[-1] += ' ' + piece
        elif piece.strip():
            out.append(piece)
    return out


def is_claim(text: str) -> bool:
    bare = CITES.sub('', text).strip()
    return len(re.findall(r'[A-Za-z]{2,}', bare)) >= 4 and not bare.endswith(':')


#: The most sources a sentence takes from its paragraph, nearest first.
MAX_INHERITED = 6


def nearby_refs(items: list[dict], i: int, cap: int = MAX_INHERITED) -> list[int]:
    """The sources of the cited sentences around item i in its paragraph, nearest first. An
    opening sentence sums up the ones after it, a closing one the ones before."""
    order = sorted((j for j in range(len(items)) if j != i and items[j]['refs'] and not items[j].get('added')),
                   key=lambda j: (abs(j - i), j))
    out: list[int] = []
    for j in order:
        for n in items[j]['refs']:
            if n not in out and len(out) < cap:
                out.append(n)
    return out


def claims(answer: str, sources: list[dict], fill: str | dict | None = None) -> dict:
    """The answer as blocks of sentences, each claim numbered, and a check for each cited claim.

    fill gives sources to claims that cite none: 'inherit' takes them from the cited sentences
    in the same paragraph, a dict maps a claim number to the sources to use. Those claims are
    marked 'added', and checked against those sources like any other."""
    text = clean(answer)
    if refused(text):
        return {'refused': True, 'blocks': [], 'checks': []}
    by_n = {s['n']: s for s in sources}
    blocks, checks, cid = [], [], 0
    for line in text.splitlines():
        if not line.strip():
            continue
        m = BULLET.match(line)
        kind, body = ('li', m.group(2)) if m else ('p', line)
        out = []
        for s in sentences(body):
            item = {'text': CITES.sub('', s).replace(' .', '.').strip(), 'refs': refs_in(s, len(sources)), 'claim': None}
            item['text'] = re.sub(r'\s+([.,;:!?])', r'\1', item['text'])
            if is_claim(s):
                item['claim'] = cid
                cid += 1
            out.append(item)
        if out:
            blocks.append({'kind': kind, 'sentences': out})
    # Lists are one block per bullet. A bullet takes from the bullets around it, as a paragraph would.
    if fill:
        groups: list[list[dict]] = []
        for b in blocks:
            if b['kind'] == 'li' and groups and groups[-1][0]['kind'] == 'li':
                groups[-1].append(b)
            else:
                groups.append([b])
        for g in groups:
            items = [x for b in g for x in b['sentences']]
            for i, item in enumerate(items):
                if item['claim'] is None or item['refs']:
                    continue
                refs = nearby_refs(items, i) if fill == 'inherit' else [
                    n for n in fill.get(item['claim'], fill.get(str(item['claim']), [])) if n in by_n]
                if refs:
                    item['refs'], item['added'] = refs, True
    for b in blocks:
        for item in b['sentences']:
            if item['claim'] is not None and item['refs']:
                cited = '\n\n'.join(f"[{n}] ({by_n[n]['label']}) {by_n[n]['text']}" for n in item['refs'])
                checks.append({'claim': item['claim'], 'system': CHECK_SYSTEM, 'prompt': f'Excerpts:\n\n{cited}\n\nClaim: {item["text"]}'})
    return {'refused': False, 'blocks': blocks, 'checks': checks}


CITE_SYSTEM = """You add sources to one sentence of a literature review that has none.
You get the sentence, its paragraph, and numbered excerpts.

Reply with the numbers of the excerpts that support the sentence, like [2][5]. At most four.
If no excerpt supports it, reply with exactly: NONE"""


def uncited(answer: str, sources: list[dict]) -> list[dict]:
    """A prompt for each claim that cites nothing, asking which excerpts support it."""
    out = claims(answer, sources)
    excerpts = '\n\n'.join(f"[{s['n']}] ({s['label']}) {s['text']}" for s in sources)
    prompts = []
    for b in out['blocks']:
        para = ' '.join(x['text'] for x in b['sentences'])
        for x in b['sentences']:
            if x['claim'] is not None and not x['refs']:
                prompts.append({'claim': x['claim'], 'system': CITE_SYSTEM,
                                'prompt': f'Excerpts:\n\n{excerpts}\n\nParagraph: {para}\n\nSentence: {x["text"]}'})
    return prompts


def parse_cites(reply: str, count: int) -> list[int]:
    reply = THINK.sub('', reply or '')
    return [] if 'NONE' in reply.upper() and not CITES.search(reply) else refs_in(reply, count)[:4]


def parse_verdict(reply: str) -> tuple[str, str]:
    """A check reply as (verdict, note). A reply that can't be read is 'unchecked', not passed."""
    reply = THINK.sub('', reply or '')
    m = re.search(r'\{.*\}', reply, re.S)
    try:
        data = json.loads(m.group(0)) if m else {}
    except json.JSONDecodeError:
        data = {}
    v = str(data.get('verdict', '')).strip().lower()
    if v not in VERDICTS:
        word = re.search(r'\b(supported|partial|contradicted|unsupported)\b', reply.lower())
        return (word.group(1), '') if word and not m else ('unchecked', '')
    return v, str(data.get('note') or '').strip()


def apply(answer: str, sources: list[dict], replies: dict, fill: str | dict | None = None) -> dict:
    """claims() plus a verdict on every claim. Uncited claims are 'uncited'."""
    out = claims(answer, sources, fill)
    replies = {int(k): v for k, v in (replies or {}).items()}
    tally = {v: 0 for v in (*VERDICTS, 'uncited', 'unchecked')}
    for b in out['blocks']:
        for s in b['sentences']:
            if s['claim'] is None:
                continue
            if not s['refs']:
                s['verdict'], s['note'] = 'uncited', ''
            elif s['claim'] in replies:
                s['verdict'], s['note'] = parse_verdict(replies[s['claim']])
            else:
                s['verdict'], s['note'] = 'unchecked', ''
            tally[s['verdict']] += 1
    out['tally'] = tally
    out.pop('checks')
    return out
