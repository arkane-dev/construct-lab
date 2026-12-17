import re
import time
import zlib

import numpy as np
import pytest
from fastapi.testclient import TestClient

from rc_sidecar.app import create_app
from rc_sidecar.index import passages
from rc_sidecar.index.embed import Embedder, EmbedError
from rc_sidecar.index.service import Index, fts_query
from rc_sidecar.library.store import Library, Paper


class FakeEmbedder(Embedder):
    """Hashed bag of words: texts that share words point the same way."""
    def __init__(self, model='fake', fail=False):
        super().__init__(base_url='http://fake/v1', model=model)
        self.fail, self.calls = fail, 0

    def _call(self, texts):
        if self.fail:
            raise EmbedError('no answer from http://fake/v1 (ConnectError)')
        self.calls += 1
        v = np.zeros((len(texts), 64), np.float32)
        for i, t in enumerate(texts):
            for w in re.findall(r'[a-z]+', t.lower().split(': ', 1)[-1]):
                v[i, zlib.crc32(w.encode()) % 64] += 1
        return v / np.maximum(np.linalg.norm(v, axis=1, keepdims=True), 1e-12)


REFLIST = '\n'.join(f'[{i}] A. Author and B. Writer. Paper {i}. In Proceedings of ACL, pages {i}-{i + 9}, 2023.'
                    for i in range(1, 40))


def words(n, word='filler'):
    return ' '.join(f'{word}{i % 7}' for i in range(n))


def content(*pages):
    return '\n'.join(f'<!-- page {i} -->\n{t}' for i, t in enumerate(pages, 1))


def add(lib, key, title, text='', abstract='', collection=''):
    lib.add(Paper(key=key, title=title, abstract=abstract, has_pdf=bool(text), authors=['Doe, J'], year=2024))
    if text:
        lib.folder(key).mkdir(parents=True, exist_ok=True)
        (lib.folder(key) / 'content.md').write_text(text)
    if collection:
        lib.collect(collection, [key])


@pytest.fixture
def lib(tmp_path):
    lib = Library(tmp_path / 'lib')
    add(lib, 'trust', 'Agents and trust', content(
        words(60) + ' agents trust games show the trust behaviour of language model agents',
        words(30) + ' more about trust', '\nReferences\n' + REFLIST), collection='p1')
    add(lib, 'queue', 'Queueing networks', content(words(40) + ' queueing networks with discrete event simulation'),
        collection='p2')
    add(lib, 'meta', 'Reinforcement learning for traffic', abstract='Traffic lights controlled by agents.')
    return lib


def test_split_pages_refs_and_windows():
    text = content('intro ' + words(600), words(30) + ' end of body', 'References\n' + REFLIST)
    ps = passages.split('k', 'A title', 'An abstract', text)
    assert ps[0].page == 0 and ps[0].text == 'A title\n\nAn abstract'
    assert {p.page for p in ps} == {0, 1, 2}, 'the reference list is cut'
    one = [p for p in ps if p.page == 1]
    assert len(one) == 3 and all(len(p.text.split()) <= 250 for p in one[:-1])
    w0, w1 = one[0].text.split(), one[1].text.split()
    assert w0[-50:] == w1[:50], 'windows overlap by 50 words'
    assert sum(len(p.text.split()) for p in one) - 50 * (len(one) - 1) == 601, 'every word kept once, plus overlaps'
    assert [p.n for p in ps] == list(range(len(ps)))


def test_split_cuts_references_but_keeps_what_follows():
    """References at page 2 of 4, then an appendix: the appendix stays."""
    text = content('Intro ' + words(100), 'Body ' + words(50) + '\nReferences\n' + REFLIST,
                   'Appendix A Prompts\n' + '\n'.join(words(12, 'prompt') for _ in range(20)), words(30, 'tail'))
    ps = passages.split('k', '', '', text)
    assert not any('Proceedings' in p.text for p in ps)
    assert {p.page for p in ps} == {1, 2, 3, 4}
    assert any(p.text.startswith('Appendix A Prompts') for p in ps if p.page == 3)


def test_fts_query_is_safe():
    assert fts_query('trust "games" OR (NEAR') == '"trust" OR "games" OR "or" OR "near"'
    assert fts_query('" ) *') == ''


def test_update_is_incremental(lib):
    ix = Index(lib, FakeEmbedder())
    r = ix.update()
    assert r['papers'] == 3 and r['changed'] == 3 and r['embedded'] == ix.status()['passages'] > 0
    calls = ix.embedder.calls
    assert ix.update() == {'papers': 3, 'changed': 0, 'embedded': 0, 'embed_error': ''} and ix.embedder.calls == calls
    lib.update('queue', title='Queueing networks in practice')
    r = ix.update()
    assert r['changed'] == 1 and r['embedded'] == 2
    lib.delete('meta')
    ix.update()
    assert ix.status()['papers'] == 2
    assert not ix.search('traffic lights', mode='keyword')['hits']


def test_new_model_reembeds(lib):
    ix = Index(lib, FakeEmbedder('a'))
    ix.update()
    n = ix.status()['passages']
    ix.embedder = FakeEmbedder('b')
    assert ix.update()['embedded'] == n


def test_search_modes_and_scope(lib):
    ix = Index(lib, FakeEmbedder())
    ix.update()
    for mode in ('keyword', 'vector', 'hybrid'):
        hits = ix.search('trust of language model agents', mode=mode)['hits']
        assert hits[0]['key'] == 'trust' and (mode != 'keyword' or hits[0]['page'] == 1), mode
    h = ix.search('trust', mode='hybrid')['hits'][0]
    assert h['keyword_rank'] and h['vector_rank']
    assert all(h['key'] == 'queue' for h in ix.search('trust agents queueing', 'p2')['hits'])
    assert ix.search('trust', 'nobody')['hits'] == []
    assert ix.search('traffic lights')['hits'][0] | {} and ix.search('traffic lights')['hits'][0]['page'] == 0
    assert not ix.search('Proceedings ACL', mode='keyword')['hits']


def test_no_embedding_model_falls_back_to_keywords(lib):
    ix = Index(lib, FakeEmbedder(fail=True))
    r = ix.update()
    assert r['embedded'] == 0 and 'no answer' in r['embed_error']
    out = ix.search('queueing simulation')
    assert out['hits'][0]['key'] == 'queue' and out['hits'][0]['vector_rank'] is None


def test_api_and_auto_update(tmp_path):
    c = TestClient(create_app('t' * 40, str(tmp_path / 'lib')))
    H = {'Authorization': 'Bearer ' + 't' * 40}
    c.app.state.index.embedder = FakeEmbedder()
    lib = c.app.state.library
    lib.add(Paper(key='x', title='Wind tunnel turbulence', abstract='Turbulence in wind tunnels.'))
    assert c.patch('/library/papers/x', json={'fields': {'venue': 'J. Fluids'}}, headers=H).status_code == 200
    for _ in range(100):
        s = c.get('/index/status', headers=H).json()
        if s['job']['state'] == 'done' and s['papers'] == 1:
            break
        time.sleep(0.05)
    assert s['papers'] == 1 and s['embedded'] == 1, s
    r = c.post('/index/search', json={'query': 'turbulence'}, headers=H).json()
    assert r['hits'][0]['key'] == 'x' and r['note'] == ''
    assert c.post('/index/search', json={'query': ' '}, headers=H).json()['hits'] == []


SPIKE = __import__('pathlib').Path(__file__).parents[2] / 'spike' / 'qa'


@pytest.mark.live
@pytest.mark.skipif(not (SPIKE / 'papers').is_dir(), reason='the spike papers are not here')
def test_live_retrieval_on_spike_papers(tmp_path):
    """Is the right paper in the top 1 and top 8, per mode? Needs Ollama with nomic-embed-text."""
    import json
    from rc_sidecar.library.importer import import_pdf
    lib = Library(tmp_path / 'lib')
    key = {}
    for pdf in sorted((SPIKE / 'papers').glob('*.pdf')):
        key[pdf.stem] = import_pdf(lib, pdf, online=False).paper.key
    ix = Index(lib, Embedder(base_url='http://localhost:11434/v1', model='nomic-embed-text'))
    t = time.time()
    r = ix.update()
    print(f"\n{r['papers']} papers, {ix.status()['passages']} passages, indexed in {time.time() - t:.0f}s {r['embed_error']}")
    qs = [q for q in json.loads((SPIKE / 'questions.json').read_text()) if q['target']]
    for mode in ('keyword', 'vector', 'hybrid'):
        top1 = top8 = 0
        t = time.time()
        for q in qs:
            keys = [h['key'] for h in ix.search(q['q'], k=8, mode=mode)['hits']]
            top1 += bool(keys) and keys[0] == key[q['target']]
            top8 += key[q['target']] in keys
        print(f'{mode:8} top-1 {top1}/{len(qs)}  top-8 {top8}/{len(qs)}  {1000 * (time.time() - t) / len(qs):.0f} ms a question')
        assert top8 >= len(qs) - 2
