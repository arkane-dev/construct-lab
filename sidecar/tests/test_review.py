from fastapi.testclient import TestClient

from rc_sidecar.app import create_app
from rc_sidecar.index.service import Index
from rc_sidecar.library.store import Library, Paper
from rc_sidecar.qa import answer as qa
from rc_sidecar.review import draft

from test_index import FakeEmbedder, content, words

H = {'Authorization': 'Bearer ' + 't' * 40}


def papers(lib, n=5):
    for i in range(n):
        key = f'p{i}'
        lib.add(Paper(key=key, title=f'Paper {i} on trust games', authors=[f'Doe{i}, J'], year=2020 + i, has_pdf=True))
        lib.folder(key).mkdir(parents=True, exist_ok=True)
        pages = [words(40) + f' trust game agents send money round {j} study {i}' for j in range(6)]
        (lib.folder(key) / 'content.md').write_text(content(*pages))


GROUPS = {'built': 1.0, 'stale': False, 'groups': [
    {'id': 'a', 'level': 0, 'label': 'trust game, agents', 'name': 'Trust in agent games', 'summary': 'Agents play trust games.',
     'papers': [{'key': 'p0', 'share': 0.4}, {'key': 'p1', 'share': 0.9}, {'key': 'gone', 'share': 0.9}]},
    {'id': 'b', 'level': 0, 'label': 'queueing, simulation', 'name': '', 'summary': '',
     'papers': [{'key': 'p2', 'share': 0.5}]},
    {'id': 'c', 'level': 1, 'label': 'sub', 'name': 'Sub', 'summary': '', 'papers': [{'key': 'p0', 'share': 1}]},
    {'id': 'd', 'level': 0, 'label': 'empty', 'name': 'Empty', 'summary': '', 'papers': []},
]}


def test_outline(tmp_path):
    lib = Library(tmp_path / 'lib')
    papers(lib, 4)
    s = draft.outline(GROUPS, lib.list())
    assert [x['title'] for x in s] == ['Trust in agent games', 'Other work'], 'one-paper groups fold into Other work'
    assert s[0]['keys'] == ['p1', 'p0'], 'by share, deleted papers left out'
    assert sorted(s[1]['keys']) == ['p2', 'p3']


def test_section_scope_and_cap(tmp_path):
    lib = Library(tmp_path / 'lib')
    papers(lib, 5)
    ix = Index(lib, FakeEmbedder())
    ix.update()
    out = draft.section(ix, lib, 'Trust in agent games', 'Agents play trust games.', ['p0', 'p1', 'p2', 'p3'], 'Do agents trust?')
    keys = [s['key'] for s in out['sources']]
    assert set(keys) <= {'p0', 'p1', 'p2', 'p3'} and len(keys) == 12
    assert max(keys.count(k) for k in set(keys)) <= draft.PER_PAPER
    assert 'Section: Trust in agent games' in out['prompt'] and 'research question: Do agents trust?' in out['prompt']
    assert '[1] (Doe' in out['prompt']


def review_fixture(lib):
    sources = [{'n': 1, 'key': 'p0', 'page': 2, 'text': 'x', 'label': 'Doe0 2020, p. 2'},
               {'n': 2, 'key': 'p1', 'page': 3, 'text': 'y', 'label': 'Doe1 2021, p. 3'}]
    a = ('Agents send money to trust partners in games [1][2]. One study found 50% & more_returns [2].\n\n'
         'Trust grows over rounds of the game.')
    result = qa.apply(a, sources, {'0': '{"verdict":"supported"}', '1': '{"verdict":"partial","note":"No 50% figure."}'})
    return {'title': 'Agent trust: a review', 'question': 'Do agents trust?',
            'sections': [{'title': 'Trust in agent games', 'sources': sources, 'result': result, 'answer': a},
                         {'title': 'Empty one', 'sources': [], 'result': {'refused': True, 'blocks': []}}]}


def test_export_markdown_and_latex(tmp_path):
    lib = Library(tmp_path / 'lib')
    papers(lib, 2)
    r = review_fixture(lib)
    md = draft.export(lib, r, 'markdown')
    assert md['text'].startswith('# Agent trust: a review\n\nResearch question: Do agents trust?\n\n## Trust in agent games')
    assert 'Agents send money to trust partners in games [@p0; @p1].' in md['text']
    assert 'One study found 50% & more_returns [@p1]. <!-- CHECK: partly supported: No 50% figure. -->' in md['text']
    assert 'Trust grows over rounds of the game. <!-- CHECK: no source -->' in md['text']
    assert 'Empty one' not in md['text'] and md['flags'] == 2 and md['cited'] == 2
    assert '@article{p0,' in md['bib'] or '{p0,' in md['bib']
    tex = draft.export(lib, r, 'latex')['text']
    assert tex.startswith('\\section{Agent trust: a review}\n\n% Research question')
    assert 'games~\\cite{p0,p1}.' in tex and '50\\% \\& more\\_returns~\\cite{p1}.' in tex
    assert '% CHECK (partly supported: No 50% figure.)' in tex


def test_api(tmp_path):
    c = TestClient(create_app('t' * 40, str(tmp_path / 'lib'), index_on_start=False))
    lib = c.app.state.library
    c.app.state.index.embedder = FakeEmbedder()
    papers(lib, 3)
    lib.collect('proj', ['p0', 'p1', 'p2'])
    c.app.state.index.update()
    o = c.get('/review/outline', params={'collection': 'proj'}, headers=H).json()
    assert o['grouped'] is False and o['sections'][0]['title'] == 'Other work' and len(o['sections'][0]['keys']) == 3
    s = c.post('/review/section', json={'title': 'Other work', 'keys': ['p0', 'p1']}, headers=H).json()
    assert s['sources'] and {x['key'] for x in s['sources']} <= {'p0', 'p1'}
    assert c.post('/review/section', json={'title': 'x', 'keys': []}, headers=H).status_code == 400
    r = review_fixture(lib)
    rid = c.post('/review/save', json={'collection': 'proj', **r}, headers=H).json()['id']
    assert c.post('/review/save', json={'id': rid, 'collection': 'proj', **r, 'title': 'Renamed'}, headers=H).json()['id'] == rid
    lst = c.get('/review/list', params={'collection': 'proj'}, headers=H).json()
    assert len(lst) == 1 and lst[0]['title'] == 'Renamed' and lst[0]['sections'] == 2
    assert c.get(f'/review/{rid}', headers=H).json()['sections'][0]['title'] == 'Trust in agent games'
    ex = c.get(f'/review/{rid}/export', params={'format': 'latex'}, headers=H).json()
    assert ex['text'].startswith('\\section{Renamed}') and ex['cited'] == 2
    c.delete(f'/review/{rid}', headers=H)
    assert c.get(f'/review/{rid}', headers=H).status_code == 404
