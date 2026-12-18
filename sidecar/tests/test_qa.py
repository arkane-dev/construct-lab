import json
import time

import pytest
from fastapi.testclient import TestClient

from rc_sidecar.app import create_app
from rc_sidecar.index.service import Index
from rc_sidecar.library.store import Library, Paper
from rc_sidecar.qa import answer as qa

from test_index import FakeEmbedder, add, content, words

SOURCES = [{'n': n, 'label': f'Doe {n}, p. {n}', 'text': f'passage {n} text'} for n in range(1, 5)]


def test_claims_sentences_bullets_and_refs():
    a = """<think>let me see</think>LLM agents show trust in the Trust Game [1]. GPT-4 matches humans best [2][3], e.g. in repeated games [2].
The amounts sent rise with the partner's reputation [1, 3–4]. Out of range [9].

Findings:
- Agents trust humans more than agents [4].
- Gender of the trustee changes the amount sent."""
    out = qa.claims(a, SOURCES)
    assert not out['refused']
    ss = [s for b in out['blocks'] for s in b['sentences']]
    assert [b['kind'] for b in out['blocks']] == ['p', 'p', 'p', 'li', 'li']
    assert ss[0] == {'text': 'LLM agents show trust in the Trust Game.', 'refs': [1], 'claim': 0}
    assert ss[1]['refs'] == [2, 3] and 'e.g. in repeated games' in ss[1]['text'], 'no split after e.g.'
    assert ss[2]['refs'] == [1, 3, 4], 'lists and ranges'
    assert ss[3]['refs'] == [] and ss[3]['claim'] is None, 'too short to be a claim'
    assert ss[4]['claim'] is None, 'a lead-in ending with a colon'
    assert ss[6]['refs'] == [] and ss[6]['claim'] == 4
    assert [c['claim'] for c in out['checks']] == [0, 1, 2, 3], 'uncited claims get no check'
    assert '[2] (Doe 2, p. 2) passage 2 text' in out['checks'][1]['prompt'] and '[1]' not in out['checks'][1]['prompt']


def test_refusal():
    for a in ('NOT IN LIBRARY', '**NOT IN LIBRARY.**', '<think>x</think>\nNOT IN LIBRARY'):
        assert qa.claims(a, SOURCES)['refused'], a
    assert not qa.refused('NOT IN LIBRARY alone, but the excerpts do say a great deal about trust in agents [1] and more.')


@pytest.mark.parametrize('reply,want', [
    ('{"verdict": "supported", "note": ""}', ('supported', '')),
    ('<think>hmm</think>```json\n{"verdict": "Partial", "note": "The 30% figure is not stated."}\n```', ('partial', 'The 30% figure is not stated.')),
    ('{"verdict": "contradicted", "note": "They say 40%."}', ('contradicted', 'They say 40%.')),
    ('UNSUPPORTED', ('unsupported', '')),
    ('I think it is fine', ('unchecked', '')),
    ('{"verdict": "maybe"}', ('unchecked', '')),
    ('', ('unchecked', '')),
])
def test_parse_verdict(reply, want):
    assert qa.parse_verdict(reply) == want


def test_apply_marks_every_claim():
    a = 'Agents trust humans more than agents [1]. They send more to women [2]. Trust rises with reputation scores.'
    out = qa.apply(a, SOURCES, {'0': '{"verdict": "supported"}', '1': '{"verdict": "contradicted", "note": "No gender effect."}'})
    ss = out['blocks'][0]['sentences']
    assert [(s['verdict'], s['note']) for s in ss] == [('supported', ''), ('contradicted', 'No gender effect.'), ('uncited', '')]
    assert out['tally']['supported'] == 1 and out['tally']['uncited'] == 1 and 'checks' not in out
    assert qa.apply(a, SOURCES, {})['tally']['unchecked'] == 2


def test_prepare_numbers_sources(tmp_path):
    lib = Library(tmp_path / 'lib')
    lib.add(Paper(key='xie2024', title='Agents and trust', authors=['Xie, C', 'Chen, C', 'Jia, F'], year=2024, has_pdf=True))
    lib.folder('xie2024').mkdir(parents=True, exist_ok=True)
    (lib.folder('xie2024') / 'content.md').write_text(content(words(30) + ' agents trust humans in the trust game'))
    ix = Index(lib, FakeEmbedder())
    ix.update()
    p = qa.prepare(ix, lib, 'Do agents trust humans?')
    assert [s['n'] for s in p['sources']] == [1, 2]
    assert {s['label'] for s in p['sources']} == {'Xie et al. 2024, p. 1', 'Xie et al. 2024, abstract'}
    assert '[1] (Xie et al. 2024' in p['prompt'] and p['prompt'].endswith('Question: Do agents trust humans?')
    assert 'NOT IN LIBRARY' in p['system']


def test_api_round_trip_and_history(tmp_path):
    c = TestClient(create_app('t' * 40, str(tmp_path / 'lib'), index_on_start=False))
    H = {'Authorization': 'Bearer ' + 't' * 40}
    c.app.state.index.embedder = FakeEmbedder()
    lib = c.app.state.library
    lib.add(Paper(key='x', title='Wind tunnel turbulence', abstract='Turbulence grows with speed in wind tunnels.'))
    lib.collect('p', ['x'])
    c.app.state.index.update()
    p = c.post('/qa/prepare', json={'question': 'What happens to turbulence?', 'collection': 'p'}, headers=H).json()
    assert p['sources'][0]['key'] == 'x'
    a = 'Turbulence grows with speed in wind tunnels [1].'
    cl = c.post('/qa/claims', json={'answer': a, 'sources': p['sources']}, headers=H).json()
    assert len(cl['checks']) == 1
    r = c.post('/qa/apply', json={'answer': a, 'sources': p['sources'], 'replies': {'0': '{"verdict": "supported"}'},
                                  'question': 'What happens to turbulence?', 'collection': 'p', 'model': 'm'}, headers=H).json()
    assert r['tally']['supported'] == 1 and r['id']
    hist = c.get('/qa/answers', params={'collection': 'p'}, headers=H).json()
    assert len(hist) == 1 and hist[0]['result']['tally']['supported'] == 1 and hist[0]['sources'][0]['key'] == 'x'
    assert c.get('/qa/answers', headers=H).json() == []
    c.delete(f"/qa/answers/{r['id']}", headers=H)
    assert c.get('/qa/answers', params={'collection': 'p'}, headers=H).json() == []
    assert c.post('/qa/prepare', json={'question': ' '}, headers=H).status_code == 400


SPIKE = __import__('pathlib').Path(__file__).parents[2] / 'spike' / 'qa'


@pytest.mark.live
@pytest.mark.skipif(not (SPIKE / 'papers').is_dir(), reason='the spike papers are not here')
def test_live_qa_on_spike_papers(tmp_path):
    """The whole pipeline with local models, as the app runs it. Needs Ollama."""
    import statistics
    import httpx
    from rc_sidecar.index.embed import Embedder
    from rc_sidecar.library.importer import import_pdf
    url, answerer, judge = 'http://localhost:11434/v1', 'qwen3-30b-a3b-16k:latest', 'gemma3-27b-16k:latest'

    def chat(model, system, prompt):
        r = httpx.post(f'{url}/chat/completions', timeout=600, json={
            'model': model, 'temperature': 0,
            'messages': [{'role': 'system', 'content': system}, {'role': 'user', 'content': prompt}]})
        return r.json()['choices'][0]['message']['content']

    lib = Library(tmp_path / 'lib')
    key = {pdf.stem: import_pdf(lib, pdf, online=False).paper.key for pdf in sorted((SPIKE / 'papers').glob('*.pdf'))}
    ix = Index(lib, Embedder(base_url=url, model='nomic-embed-text'))
    ix.update()
    rows = []
    for q in json.loads((SPIKE / 'questions.json').read_text()):
        p = qa.prepare(ix, lib, q['q'])
        t = time.time()
        a = chat(answerer, p['system'], p['prompt'])
        secs = time.time() - t
        cl = qa.claims(a, p['sources'])
        replies = {str(c['claim']): chat(judge, c['system'], c['prompt']) for c in cl['checks']}
        out = qa.apply(a, p['sources'], replies)
        cited = {p['sources'][n - 1]['key'] for b in out['blocks'] for s in b['sentences'] for n in s['refs']}
        target = key.get(q['target'])
        rows.append({'q': q['q'], 'target': target, 'refused': out['refused'], 'seconds': secs, 'tally': out['tally'],
                     'retrieved': target in {s['key'] for s in p['sources']} if target else None,
                     'cited_target': target in cited if target else None, 'answer': qa.clean(a), 'result': out})
    (tmp_path.parent / 'qa-results.json').write_text(json.dumps(rows, indent=1))
    ins = [r for r in rows if r['target']]
    oos = [r for r in rows if not r['target']]
    tally = {k: sum(r['tally'][k] for r in rows if not r['refused']) for k in rows[0]['tally']} if any(not r['refused'] for r in rows) else {}
    summary = {'questions': len(ins), 'retrieved@8': sum(r['retrieved'] for r in ins),
               'answered': sum(not r['refused'] for r in ins), 'cited_target_paper': sum(r['cited_target'] for r in ins),
               'out_of_scope_refused': f"{sum(r['refused'] for r in oos)}/{len(oos)}", 'claims': tally,
               'median_answer_seconds': round(statistics.median(r['seconds'] for r in rows), 1),
               'results': str(tmp_path.parent / 'qa-results.json')}
    print('\n' + json.dumps(summary, indent=1))
    assert summary['answered'] >= 16 and sum(r['refused'] for r in oos) == len(oos)


def test_fill_inherit_takes_nearest_paragraph_sources():
    text = ('Studies of agents disagree on how human they look. One study found close matches [1]. '
            'Another found gaps in trust games [2][3].\n\nThis paragraph has nothing cited at all here.')
    out = qa.claims(text, SOURCES, 'inherit')
    first = out['blocks'][0]['sentences'][0]
    assert first['refs'] == [1, 2, 3] and first['added']
    assert not out['blocks'][1]['sentences'][0]['refs']  # no cited neighbour: still uncited
    assert {c['claim'] for c in out['checks']} == {0, 1, 2}
    res = qa.apply(text, SOURCES, {}, 'inherit')
    assert res['tally']['uncited'] == 1 and res['tally']['unchecked'] == 3


def test_fill_from_model_and_parse_cites():
    text = 'Agents can mirror survey answers well in several settings. One study found close matches [1].'
    prompts = qa.uncited(text, SOURCES)
    assert [p['claim'] for p in prompts] == [0] and 'Sentence: Agents can mirror' in prompts[0]['prompt']
    assert qa.parse_cites('<think>x</think>[2][4]', 4) == [2, 4]
    assert qa.parse_cites('NONE', 4) == [] and qa.parse_cites('[9]', 4) == []
    out = qa.claims(text, SOURCES, {'0': [2, 9]})
    s = out['blocks'][0]['sentences'][0]
    assert s['refs'] == [2] and s['added']
