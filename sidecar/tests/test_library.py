import json
from pathlib import Path

import httpx
from reportlab.pdfgen import canvas
import pytest
from fastapi.testclient import TestClient

from rc_sidecar.app import create_app
from rc_sidecar.library import bibtex, metadata
from rc_sidecar.library.importer import import_bibtex, import_pdf
from rc_sidecar.library.pdf import read_pdf
from rc_sidecar.library.store import Library, Paper, base_key

TOKEN = 'x' * 40
AUTH = {'Authorization': f'Bearer {TOKEN}'}


def make_pdf(path: Path, title: str, body: str = 'Some text about agents.', meta: dict | None = None, pages: int = 2) -> Path:
    """A small real PDF, made with reportlab (BSD). meta: title, author, subject, keywords."""
    c = canvas.Canvas(str(path))
    for k, v in (meta or {}).items():
        getattr(c, 'set' + k.capitalize())(v)
    for n in range(pages):
        if n == 0:
            c.setFont('Helvetica', 20)
            c.drawString(72, 750, title)
            c.setFont('Helvetica', 10)
            c.drawString(72, 710, 'A. Author, B. Writer')
        c.setFont('Helvetica', 10)
        c.drawString(72, 640, f'{body} Page {n + 1}.')
        c.showPage()
    c.save()
    return path


CROSSREF = {'message': {
    'title': ['Synergizing <i>Reasoning</i> and Acting'], 'author': [{'family': 'Yao', 'given': 'Shunyu'}, {'family': 'Zhao', 'given': 'Jeffrey'}],
    'published-print': {'date-parts': [[2023, 5]]}, 'container-title': ['ICLR'], 'DOI': '10.1234/react.2023',
    'URL': 'https://doi.org/10.1234/react.2023', 'type': 'proceedings-article'}}

ARXIV_XML = """<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom" xmlns:arxiv="http://arxiv.org/schemas/atom">
<entry><id>http://arxiv.org/abs/2402.04559v4</id><published>2024-02-07T00:00:00Z</published>
<title>Can Large Language Model Agents
 Simulate Human Trust Behavior?</title><summary>We study trust.</summary>
<author><name>Chengxing Xie</name></author><author><name>Canyu Chen</name></author></entry></feed>"""

OPENALEX = {'results': [
    {'title': 'Something else entirely', 'publication_year': 2020, 'authorships': []},
    {'title': 'Discrete-Event Simulation of Agent Societies', 'publication_year': 2025, 'doi': 'https://doi.org/10.5555/des.2025',
     'type': 'article', 'authorships': [{'author': {'display_name': 'Ada Lovelace'}}],
     'primary_location': {'source': {'display_name': 'Simulation Journal'}},
     'abstract_inverted_index': {'We': [0], 'simulate': [1], 'agents.': [2]}}]}


def fake_http(calls: list) -> httpx.Client:
    def handler(req: httpx.Request) -> httpx.Response:
        calls.append(str(req.url))
        if 'User-Agent' not in req.headers or '@' in req.headers['User-Agent']:
            return httpx.Response(400)
        if req.url.host == 'api.crossref.org':
            if req.url.path.endswith('10.1234/react.2023'):
                return httpx.Response(200, json=CROSSREF)
            return httpx.Response(404)
        if req.url.host == 'export.arxiv.org':
            return httpx.Response(200, text=ARXIV_XML)
        if req.url.host == 'api.openalex.org':
            return httpx.Response(200, json=OPENALEX)
        return httpx.Response(404)
    return metadata.client(httpx.MockTransport(handler))


@pytest.fixture
def lib(tmp_path):
    return Library(tmp_path / 'library')


def test_keys(lib):
    assert base_key(['Yao, Shunyu'], 2023, 'ReAct: Synergizing Reasoning') == 'yao2023react'
    assert base_key(['Müller, Jörg'], 2021, 'On the Theory of Things') == 'muller2021theory'
    assert base_key([], None, '') == 'anonndpaper'
    a = lib.add(Paper(key='', title='The Theory', authors=['Smith, J'], year=2020))
    b = lib.add(Paper(key='', title='Theory again', authors=['Smith, K'], year=2020))
    assert (a.key, b.key) == ('smith2020theory', 'smith2020theorya')


def test_read_pdf_finds_doi_and_title(tmp_path):
    p = make_pdf(tmp_path / 'paper.pdf', 'Synergizing Reasoning and Acting', 'See doi:10.1234/react.2023. Text.')
    info = read_pdf(p)
    assert info.doi == '10.1234/react.2023'
    assert info.title == 'Synergizing Reasoning and Acting'
    assert info.pages == 2 and '<!-- page 2 -->' in info.text


def test_read_pdf_arxiv_from_filename_and_arxiv_doi(tmp_path):
    assert read_pdf(make_pdf(tmp_path / '2402.04559v4.pdf', 'Agents and trust in LLMs')).arxiv == '2402.04559'
    info = read_pdf(make_pdf(tmp_path / 'x.pdf', 'Agents and trust in LLMs', 'doi 10.48550/arXiv.2402.04559 here'))
    assert info.arxiv == '2402.04559' and info.doi == ''


def test_import_pdf_by_doi(lib, tmp_path):
    calls = []
    r = import_pdf(lib, make_pdf(tmp_path / 'a.pdf', 'Synergizing Reasoning and Acting', 'doi:10.1234/react.2023'), 'proj1', http=fake_http(calls))
    p = r.paper
    assert r.matched and not r.duplicate
    assert p.key == 'yao2023synergizing' and p.title == 'Synergizing Reasoning and Acting'
    assert p.authors == ['Yao, Shunyu', 'Zhao, Jeffrey'] and p.kind == 'inproceedings' and p.venue == 'ICLR'
    assert p.has_pdf and p.pages == 2 and p.collections == ['proj1']
    assert (lib.folder(p.key) / 'original.pdf').exists() and (lib.folder(p.key) / 'content.md').exists()
    # The same paper again: found by DOI before any lookup, added to the second collection.
    calls.clear()
    again = import_pdf(lib, make_pdf(tmp_path / 'b.pdf', 'Synergizing Reasoning and Acting', 'doi:10.1234/react.2023'), 'proj2', http=fake_http(calls))
    assert again.duplicate and again.paper.key == p.key and sorted(again.paper.collections) == ['proj1', 'proj2'] and calls == []


def test_import_pdf_by_arxiv(lib, tmp_path):
    r = import_pdf(lib, make_pdf(tmp_path / '2402.04559v4.pdf', 'Trust'), http=fake_http([]))
    assert r.paper.key == 'xie2024large' and r.paper.arxiv == '2402.04559' and r.paper.authors[0] == 'Xie, Chengxing'
    assert r.paper.title == 'Can Large Language Model Agents Simulate Human Trust Behavior?'


def test_import_pdf_by_title(lib, tmp_path):
    r = import_pdf(lib, make_pdf(tmp_path / 'des.pdf', 'Discrete-Event Simulation of Agent Societies'), http=fake_http([]))
    assert r.matched and r.paper.venue == 'Simulation Journal' and r.paper.doi == '10.5555/des.2025'
    assert r.paper.abstract == 'We simulate agents.'


def test_import_pdf_no_match_keeps_guess(lib, tmp_path):
    r = import_pdf(lib, make_pdf(tmp_path / 'u.pdf', 'A Title Nobody Has Ever Published', meta={'author': 'Grace Hopper'}), http=fake_http([]))
    assert not r.matched and r.paper.title == 'A Title Nobody Has Ever Published' and r.paper.source == 'pdf'
    assert r.paper.authors == ['Grace Hopper']


BIB = r"""
@inproceedings{yao2023react,
  title = {{ReAct}: Synergizing Reasoning and Acting in Language Models},
  author = {Yao, Shunyu and Jeffrey Zhao},
  booktitle = {ICLR},
  year = {2023},
  note = {Oral}
}
@misc{xie2024trust,
  title = {Can Large Language Model Agents Simulate Human Trust Behavior?},
  author = {Xie, Chengxing},
  year = {2024},
  eprint = {2402.04559},
  archivePrefix = {arXiv}
}
"""


def test_bibtex_round_trip(lib):
    rs = import_bibtex(lib, BIB, 'proj')
    assert [r.paper.key for r in rs] == ['yao2023react', 'xie2024trust']
    react = rs[0].paper
    assert react.title == 'ReAct: Synergizing Reasoning and Acting in Language Models'
    assert react.authors == ['Yao, Shunyu', 'Zhao, Jeffrey'] and react.kind == 'inproceedings' and react.extra == {'note': 'Oral'}
    assert not react.has_pdf and rs[1].paper.arxiv == '2402.04559'
    out = bibtex.export(lib.list('proj'))
    again = bibtex.parse(out)
    assert {p.key: (p.title, p.authors, p.year, p.arxiv) for p in again} == \
           {p.key: (p.title, p.authors, p.year, p.arxiv) for p in lib.list('proj')}
    # Importing it twice adds nothing new.
    assert all(r.duplicate for r in import_bibtex(lib, BIB, 'proj'))
    assert len(lib.list()) == 2


def test_pdf_attaches_to_bibtex_entry(lib, tmp_path):
    import_bibtex(lib, BIB)
    r = import_pdf(lib, make_pdf(tmp_path / '2402.04559v4.pdf', 'Trust'), http=fake_http([]))
    assert r.duplicate and r.paper.key == 'xie2024trust' and r.paper.has_pdf


def test_api(tmp_path):
    c = TestClient(create_app(TOKEN, str(tmp_path / 'lib')))
    assert c.get('/library/papers').status_code == 401
    r = c.post('/library/import/bibtex', json={'text': BIB, 'collection': 'p1'}, headers=AUTH)
    assert r.status_code == 200 and len(r.json()) == 2
    assert [p['key'] for p in c.get('/library/papers', params={'q': 'trust'}, headers=AUTH).json()] == ['xie2024trust']
    assert len(c.get('/library/papers', params={'collection': 'p1'}, headers=AUTH).json()) == 2
    assert c.get('/library/papers', params={'collection': 'p2'}, headers=AUTH).json() == []
    r = c.patch('/library/papers/yao2023react', json={'fields': {'year': 2022}}, headers=AUTH)
    assert r.json()['year'] == 2022 and r.json()['source'] == 'edited'
    assert c.patch('/library/papers/yao2023react', json={'fields': {'key': 'x'}}, headers=AUTH).status_code == 400
    n = c.post('/library/papers/yao2023react/notes', json={'page': 3, 'quote': 'reason and act', 'body': 'Key idea.'}, headers=AUTH).json()
    assert c.get('/library/papers/yao2023react', headers=AUTH).json()['notes'] == 1
    assert c.patch(f'/library/notes/{n["id"]}', json={'body': 'Changed.'}, headers=AUTH).json()['body'] == 'Changed.'
    assert '@inproceedings{yao2023react' in c.get('/library/export/bibtex', params={'collection': 'p1'}, headers=AUTH).text
    assert c.get('/library/papers/nope', headers=AUTH).status_code == 404
    assert c.post('/library/import/pdf', json={'path': str(tmp_path / 'missing.pdf')}, headers=AUTH).status_code == 400
    c.delete('/library/papers/yao2023react', headers=AUTH)
    assert c.get('/library/papers/yao2023react/notes', headers=AUTH).json() == []


SPIKE = Path(__file__).parents[2] / 'spike' / 'qa' / 'papers'


@pytest.mark.skipif(not (SPIKE / 'meta.json').exists() or not list(SPIKE.glob('*.pdf')), reason='spike papers not downloaded')
@pytest.mark.live
def test_live_import_spike_papers(lib):
    """Real arXiv PDFs and real lookups. Run with: pytest -m live"""
    meta = {m['id'].split('v')[0]: m for m in json.loads((SPIKE / 'meta.json').read_text())}
    pdfs = sorted(SPIKE.glob('*.pdf'))
    ok = 0
    for pdf in pdfs:
        r = import_pdf(lib, pdf, 'live')
        want = meta[pdf.stem.split('v')[0]]
        good = r.matched and metadata.similar(r.paper.title, want['title']) > 0.9
        ok += good
        print(f"{'ok ' if good else 'BAD'} {r.paper.key:32} {r.paper.source:8} {r.paper.title[:60]}")
    assert ok == len(pdfs)


def test_clean_rejoins_split_words():
    from rc_sidecar.library.pdf import clean
    assert clean('Fig\ufffeure and In\ufffe\r\nnovation') == 'Figure and Innovation'
    assert clean('LLM\ufffebased, Jean\ufffeBaptiste, MovieLens\ufffe32M') == 'LLM-based, Jean-Baptiste, MovieLens-32M'


def test_export_by_keys(tmp_path):
    from fastapi.testclient import TestClient
    from rc_sidecar.app import create_app
    c = TestClient(create_app('t' * 40, str(tmp_path / 'lib')), headers={'Authorization': 'Bearer ' + 't' * 40})
    assert c.post('/library/import/bibtex', json={'text': BIB, 'collection': 'p'}).status_code == 200
    out = c.get('/library/export/bibtex', params={'keys': 'xie2024trust,nope,xie2024trust'}).text
    assert out.count('@') == 1 and 'xie2024trust' in out and 'yao2023react' not in out
    assert c.get('/library/export/bibtex', params={'keys': 'nope'}).text == ''
