"""Names for groups, written by a model. The app makes the calls; this builds prompts and reads replies.

A group's name is kept until its papers or key ideas change: each name is stored with a
signature of both. Groups with no papers aren't named.
"""
from __future__ import annotations

import hashlib
import json
import re
import time

from ..library.store import Library

SCHEMA = """
CREATE TABLE IF NOT EXISTS group_names (
  scope TEXT NOT NULL, gid TEXT NOT NULL, sig TEXT NOT NULL, name TEXT NOT NULL, summary TEXT NOT NULL,
  model TEXT NOT NULL DEFAULT '', named REAL NOT NULL, PRIMARY KEY (scope, gid));
"""

SYSTEM = """You name one group of research papers. The papers were grouped because the same ideas keep appearing in them.
You get the group's key phrases and its papers' titles and abstracts.

Reply with one JSON object and nothing else:
{"name": "...", "summary": "..."}

- name: 2 to 6 words naming the shared topic, in sentence case, like "Trust in LLM agent games". No words like group, papers or cluster.
- summary: one or two plain sentences on what ties these papers together. Start with the topic itself, never with "These papers" or "This group".
- Use only what the titles, abstracts and phrases say."""

THINK = re.compile(r'<think>.*?</think>', re.S)
#: "These papers study …", "This group explores …": the opening the prompt forbids. Cut, keep the rest.
META = re.compile(r'^\s*(?:these|the|this|all|both)\s+(?:papers?|group|cluster|works?|studies)\s+(?:all\s+)?\w+\s+(?:on\s+|with\s+)?',
                  re.I)
MAX_PAPERS = 10
ABSTRACT_CHARS = 700


def setup(lib: Library):
    with lib.tx() as db:
        db.executescript(SCHEMA)


def signature(group: dict) -> str:
    keys = sorted(p['key'] for p in group['papers'])
    return hashlib.sha256(json.dumps([keys, sorted(group['phrases'])]).encode()).hexdigest()[:16]


def prompt(lib: Library, group: dict) -> str:
    papers = sorted(group['papers'], key=lambda p: -p['share'])[:MAX_PAPERS]
    lines = [f"Key phrases: {', '.join(group['phrases'][:10])}", '']
    for i, gp in enumerate(papers, 1):
        try:
            p = lib.get(gp['key'])
        except KeyError:
            continue
        abstract = ' '.join(p.abstract.split())[:ABSTRACT_CHARS]
        lines.append(f'Paper {i}: {p.title}' + (f' ({p.year})' if p.year else ''))
        if abstract:
            lines.append(f'Abstract: {abstract}')
        lines.append('')
    return '\n'.join(lines).strip()


def stored(lib: Library, scope: str) -> dict[str, dict]:
    rows = lib._all('SELECT gid, sig, name, summary, model FROM group_names WHERE scope = ?', (scope,))
    return {r['gid']: dict(r) for r in rows}


def todo(lib: Library, scope: str, groups: list[dict], force: bool = False) -> list[dict]:
    have = stored(lib, scope)
    out = []
    for g in groups:
        if not g['papers']:
            continue
        sig = signature(g)
        if not force and have.get(g['id'], {}).get('sig') == sig:
            continue
        out.append({'id': g['id'], 'sig': sig, 'system': SYSTEM, 'prompt': prompt(lib, g)})
    return out


def parse(reply: str) -> tuple[str, str]:
    reply = THINK.sub('', reply or '').strip()
    m = re.search(r'\{.*\}', reply, re.S)
    if not m:
        raise ValueError('no JSON in the reply')
    raw = m.group(0)
    try:
        data = json.loads(raw)
    except json.JSONDecodeError:
        data = json.loads(re.sub(r',\s*([}\]])', r'\1', raw))
    name = re.sub(r'\s+', ' ', str(data.get('name') or '')).strip().strip('".')
    summary = re.sub(r'\s+', ' ', str(data.get('summary') or '')).strip()
    if not name or len(name.split()) > 10:
        raise ValueError('no usable name')
    if m2 := META.match(summary):
        rest = summary[m2.end():]
        summary = rest[:1].upper() + rest[1:]
    return name[:1].upper() + name[1:], summary


def sentence_case(name: str, context: str) -> str:
    """Models write Title Case even when asked not to. Lowercase a capitalised word after the first
    when the source text has it in lowercase: "Agent Personas" → "agent personas", but "Claude
    Opus" and "LLM" stay, since the text never writes them in lowercase."""
    lower = set(re.findall(r'[a-z]+', context))

    def fix(p: str, after_hyphen: bool) -> str:
        if not re.fullmatch(r'[A-Z][a-z]+', p):
            return p  # LLM, GPT-4, iPhone: leave
        w = p.lower()
        # A compound's tail (-Based, -Powered, -Driven) is never a name. Otherwise only when the
        # papers write the word in lowercase, as is or plural.
        return w if after_hyphen or w in lower or w + 's' in lower or w + 'es' in lower else p

    out = []
    for i, word in enumerate(name.split(' ')):
        parts = word.split('-')
        out.append('-'.join(p if i == 0 and j == 0 else fix(p, j > 0) for j, p in enumerate(parts)))
    return ' '.join(out)


def vocabulary(lib: Library, group: dict, chars: int = 20000) -> str:
    """Text that shows how the group's papers write their words: the prompt, and the start of each paper."""
    parts = [prompt(lib, group)]
    for gp in group['papers'][:MAX_PAPERS]:
        f = lib.folder(gp['key']) / 'content.md'
        if f.exists():
            with open(f, errors='replace') as fh:
                parts.append(fh.read(chars))
    return '\n'.join(parts)


def save(lib: Library, scope: str, groups: list[dict], replies: dict[str, str], model: str = '') -> dict:
    by_id = {g['id']: g for g in groups}
    named, failed = 0, []
    rows = []
    for gid, reply in replies.items():
        g = by_id.get(gid)
        if not g:
            continue
        try:
            name, summary = parse(reply)
        except (ValueError, json.JSONDecodeError):
            failed.append(gid)
            continue
        name = sentence_case(name, vocabulary(lib, g))
        rows.append((scope, gid, signature(g), name, summary, model, time.time()))
        named += 1
    with lib.tx() as db:
        db.executemany('INSERT OR REPLACE INTO group_names VALUES (?, ?, ?, ?, ?, ?, ?)', rows)
    return {'named': named, 'failed': failed}


def merge(lib: Library, scope: str, groups: list[dict]) -> None:
    """Add 'name' and 'summary' to each group whose stored name still matches it."""
    have = stored(lib, scope)
    for g in groups:
        n = have.get(g['id'])
        ok = n and n['sig'] == signature(g)
        g['name'] = n['name'] if ok else ''
        g['summary'] = n['summary'] if ok else ''
