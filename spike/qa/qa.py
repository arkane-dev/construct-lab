"""Spike: cited Q&A over a small paper library, with a claim check.

    python qa.py index            extract, chunk and embed papers/*.pdf
    python qa.py questions        write one question per paper from its abstract, plus out-of-scope ones
    python qa.py eval [model]     answer every question, check each cited claim, write results-<model>.json

Answers come from one model. Claims are judged by a different one, so a model doesn't mark its own work.
Local models run through Ollama's OpenAI-compatible API. Models named claude-* use the Anthropic SDK.
"""
import json
import re
import sys
import time
from pathlib import Path

import numpy as np
import pymupdf
from openai import OpenAI

API = OpenAI(base_url='http://localhost:11434/v1', api_key='ollama')
EMBED = 'nomic-embed-text:latest'
ANSWER = 'qwen3-30b-a3b-16k:latest'
JUDGE = 'gemma3-27b-16k:latest'
K = 8
HERE = Path(__file__).parent
META = {m['id']: m for m in json.loads((HERE / 'papers/meta.json').read_text())}
REFS = re.compile(r'^\s*(\d+\.?\s*)?(references|bibliography)\s*$', re.I | re.M)


def label(pid: str) -> str:
    m = META[pid]
    return f"{m['authors'][0].split()[-1]}{' et al.' if len(m['authors']) > 1 else ''} {m['year']}"


def embed(texts: list[str]) -> np.ndarray:
    out = []
    for i in range(0, len(texts), 32):
        r = API.embeddings.create(model=EMBED, input=texts[i:i + 32])
        out += [d.embedding for d in r.data]
    v = np.array(out, dtype=np.float32)
    return v / np.linalg.norm(v, axis=1, keepdims=True)


def chat(model: str, prompt: str, system: str = '') -> str:
    if model.startswith('claude'):  # the Anthropic API, through its own SDK (ANTHROPIC_API_KEY or ant auth login)
        import anthropic
        r = anthropic.Anthropic().messages.create(model=model, max_tokens=4096, system=system or anthropic.NOT_GIVEN,
                                                  messages=[{'role': 'user', 'content': prompt}])
        return ''.join(b.text for b in r.content if b.type == 'text').strip()
    msgs = ([{'role': 'system', 'content': system}] if system else []) + [{'role': 'user', 'content': prompt}]
    return API.chat.completions.create(model=model, messages=msgs, temperature=0).choices[0].message.content.strip()


def index():
    chunks = []
    for pid in META:
        doc = pymupdf.open(HERE / 'papers' / f'{pid}.pdf')
        for pno, page in enumerate(doc, 1):
            text = page.get_text()
            m = REFS.search(text)
            if m and pno > 2:
                text = text[:m.start()]
            words = text.split()
            for s in range(0, len(words), 200):
                w = words[s:s + 250]
                if len(w) > 40:
                    chunks.append({'paper': pid, 'page': pno, 'text': ' '.join(w)})
            if m and pno > 2:
                break
    t = time.time()
    vecs = embed(['search_document: ' + c['text'] for c in chunks])
    np.save(HERE / 'vecs.npy', vecs)
    (HERE / 'chunks.json').write_text(json.dumps(chunks))
    print(f'{len(chunks)} chunks from {len(META)} papers, embedded in {time.time() - t:.0f}s')


def questions():
    qs = []
    for pid, m in META.items():
        q = chat(JUDGE, f"Write one specific question a researcher could answer only by reading this paper. "
                        f"Don't name the paper or its system. One line, no preamble.\n\nTitle: {m['title']}\nAbstract: {m['abstract']}")
        qs.append({'q': q.strip('"'), 'target': pid})
    for q in ['What learning-rate schedule was used to pretrain Llama 3?',
              'How does the Raft consensus algorithm elect a leader?',
              'What is the melting point of tungsten?']:
        qs.append({'q': q, 'target': None})
    (HERE / 'questions.json').write_text(json.dumps(qs, indent=1))
    print('\n'.join(q['q'] for q in qs))


SYSTEM = """You answer questions about a researcher's paper library, using only the numbered excerpts given.
Rules:
- Every sentence that states a fact ends with its source in brackets, like [2] or [1][4].
- Use only what the excerpts say. No outside knowledge.
- If the excerpts don't answer the question, reply with exactly: NOT IN LIBRARY
- Be brief: at most five sentences."""

CHECK = """Excerpt:
{src}

Claim: {claim}

Does the excerpt support the claim? Answer with one word: SUPPORTED (the excerpt states it), PARTIAL (some of it is stated, some isn't), or UNSUPPORTED (the excerpt doesn't state it or contradicts it)."""


def answer(q: str, model: str, chunks, vecs):
    qv = embed(['search_query: ' + q])[0]
    top = np.argsort(-(vecs @ qv))[:K]
    hits = [chunks[i] for i in top]
    ctx = '\n\n'.join(f"[{n}] ({label(h['paper'])}, p.{h['page']}) {h['text']}" for n, h in enumerate(hits, 1))
    t = time.time()
    a = chat(model, f'Excerpts:\n\n{ctx}\n\nQuestion: {q}', SYSTEM)
    return a, hits, time.time() - t


def claims(a: str):
    for s in re.split(r'(?<=[.!?\]])\s+(?=[A-Z])', a):
        refs = [int(n) for n in re.findall(r'\[(\d+)\]', s)]
        text = re.sub(r'\s*\[\d+\]', '', s).strip()
        if text:
            yield text, refs


def evaluate(model: str):
    chunks = json.loads((HERE / 'chunks.json').read_text())
    vecs = np.load(HERE / 'vecs.npy')
    qs = json.loads((HERE / 'questions.json').read_text())
    rows = []
    for item in qs:
        a, hits, secs = answer(item['q'], model, chunks, vecs)
        refused = 'NOT IN LIBRARY' in a
        verdicts = []
        if not refused:
            for text, refs in claims(a):
                if not refs:
                    verdicts.append({'claim': text, 'refs': [], 'verdict': 'UNCITED'})
                    continue
                src = '\n\n'.join(hits[r - 1]['text'] for r in refs if 0 < r <= len(hits))
                v = chat(JUDGE, CHECK.format(src=src or '(no such excerpt)', claim=text)).split()[0].strip('.*').upper()
                verdicts.append({'claim': text, 'refs': refs, 'verdict': v})
        cited = {hits[r - 1]['paper'] for v in verdicts for r in v['refs'] if 0 < r <= len(hits)}
        rows.append({**item, 'answer': a, 'seconds': round(secs, 1), 'refused': refused,
                     'retrieved_target': item['target'] in {h['paper'] for h in hits} if item['target'] else None,
                     'cited_target': item['target'] in cited if item['target'] else None, 'claims': verdicts})
        print(f"{'OOS ' if not item['target'] else ''}{'refused' if refused else len(verdicts)} {secs:.0f}s  {item['q'][:70]}", file=sys.stderr)
    name = model.split(':')[0]
    (HERE / f'results-{name}.json').write_text(json.dumps(rows, indent=1))
    inscope = [r for r in rows if r['target']]
    oos = [r for r in rows if not r['target']]
    allc = [c for r in rows for c in r['claims']]
    count = lambda v: sum(c['verdict'] == v for c in allc)
    print(json.dumps({
        'model': model, 'judge': JUDGE, 'questions': len(inscope), 'out_of_scope': len(oos),
        'retrieval_hit@8': sum(r['retrieved_target'] for r in inscope) / len(inscope),
        'answered': sum(not r['refused'] for r in inscope),
        'cited_target_paper': sum(r['cited_target'] for r in inscope) / len(inscope),
        'claims': len(allc), 'supported': count('SUPPORTED'), 'partial': count('PARTIAL'),
        'unsupported': count('UNSUPPORTED'), 'uncited': count('UNCITED'),
        'oos_refused': sum(r['refused'] for r in oos),
        'median_answer_seconds': float(np.median([r['seconds'] for r in rows])),
    }, indent=1))


if __name__ == '__main__':
    {'index': index, 'questions': questions}.get(sys.argv[1], lambda: evaluate(sys.argv[2] if len(sys.argv) > 2 else ANSWER))()
