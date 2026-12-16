import io
from pathlib import Path

import httpx
import pytest
from fastapi.testclient import TestClient
from reportlab.pdfgen import canvas

from rc_sidecar.app import create_app
from rc_sidecar.library import metadata, search
from rc_sidecar.library.store import Library

REAL_CLIENT = metadata.client


def pdf_bytes(title: str) -> bytes:
    buf = io.BytesIO()
    c = canvas.Canvas(buf)
    c.setFont('Helvetica', 20)
    c.drawString(72, 750, title)
    c.setFont('Helvetica', 10)
    c.drawString(72, 700, 'Body text about agents and trust.')
    c.save()
    return buf.getvalue()


WORKS = {'results': [
    {'title': 'Can Large Language Model Agents Simulate Human Trust Behavior?', 'publication_year': 2024,
     'doi': 'https://doi.org/10.5555/trust', 'type': 'article', 'cited_by_count': 120,
     'authorships': [{'author': {'display_name': 'Chengxing Xie'}}],
     'open_access': {'is_oa': True},
     'locations': [{'landing_page_url': 'https://arxiv.org/abs/2402.04559v4'}],
     'best_oa_location': {'pdf_url': 'https://publisher.example/trust.pdf'}},
    {'title': 'Queueing Networks in Practice', 'publication_year': 2019, 'type': 'article', 'cited_by_count': 5,
     'doi': 'https://doi.org/10.5555/queue', 'authorships': [], 'open_access': {'is_oa': True},
     'best_oa_location': {'pdf_url': 'https://publisher.example/landing'}},
    {'title': 'Can large language model agents simulate human trust behaviors?', 'publication_year': 2025,
     'doi': 'https://doi.org/10.5555/trust-neurips', 'type': 'article', 'cited_by_count': 40, 'authorships': [],
     'open_access': {'is_oa': False}},
    {'title': 'Trust game data', 'publication_year': 2025, 'type': 'dataset', 'authorships': []},
    {'title': 'A Closed Paper', 'publication_year': 2021, 'type': 'article', 'authorships': [],
     'doi': 'https://doi.org/10.5555/closed', 'open_access': {'is_oa': False}},
]}

FEED = """<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom" xmlns:arxiv="http://arxiv.org/schemas/atom">
<entry><id>http://arxiv.org/abs/2402.04559v4</id><published>2024-02-07T00:00:00Z</published>
<title>Can Large Language Model Agents Simulate Human Trust Behavior?</title><summary>We study trust.</summary>
<author><name>Chengxing Xie</name></author></entry>
<entry><id>http://arxiv.org/abs/2411.03519v1</id><published>2024-11-05T00:00:00Z</published>
<title>AI Metropolis: Scaling Multi-Agent Simulation</title><summary>Out of order.</summary>
<author><name>Zhiqiang Xie</name></author></entry>
<entry><id>http://arxiv.org/abs/1801.00001v1</id><published>2018-01-01T00:00:00Z</published>
<title>An Old Agent Paper</title><summary>Old.</summary><author><name>A Person</name></author></entry>
</feed>"""


def fake(calls: list, openalex_fails: bool = False, big: bool = False) -> httpx.Client:
    def handler(req: httpx.Request) -> httpx.Response:
        calls.append(str(req.url))
        if '@' in req.headers.get('User-Agent', '@'):
            return httpx.Response(400)
        h, path = req.url.host, req.url.path
        if h == 'api.openalex.org':
            return httpx.Response(503) if openalex_fails else httpx.Response(200, json=WORKS)
        if h == 'export.arxiv.org':
            return httpx.Response(200, text=FEED)
        if h == 'arxiv.org' and path.startswith('/pdf/'):
            body = pdf_bytes('Can Large Language Model Agents Simulate Human Trust Behavior?')
            return httpx.Response(200, content=body + (b'0' * (3 * 1024 * 1024) if big else b''))
        if h == 'publisher.example' and path == '/landing':
            return httpx.Response(200, html='<html><body>Please sign in</body></html>')
        return httpx.Response(404)
    return REAL_CLIENT(httpx.MockTransport(handler))


@pytest.fixture
def lib(tmp_path):
    return Library(tmp_path / 'lib')


def test_merge_and_filters(lib):
    out = search.search(lib, 'llm agents trust', fake([]), year_from=2019)
    rs = out['results']
    titles = [r['title'] for r in rs]
    assert out['errors'] == {}
    assert titles.count('Can Large Language Model Agents Simulate Human Trust Behavior?') == 1
    trust = rs[0]
    assert trust['found_in'] == ['arxiv', 'openalex'] and trust['arxiv'] == '2402.04559' and trust['doi'] == '10.5555/trust'
    assert trust['pdf_url'] == 'https://arxiv.org/pdf/2402.04559', 'arXiv copy preferred over the publisher link'
    assert trust['cited_by'] == 120 and trust['abstract'] == 'We study trust.'
    assert [v['doi'] for v in trust['versions']] == ['10.5555/trust-neurips', ''], 'the published version is merged in'
    assert 'Trust game data' not in titles
    assert 'AI Metropolis: Scaling Multi-Agent Simulation' in titles
    assert 'An Old Agent Paper' not in titles, 'year filter applies to arXiv too'
    closed = next(r for r in rs if r['title'] == 'A Closed Paper')
    assert closed['pdf_url'] == '' and closed['open_access'] is False


def test_one_source_failing_is_reported(lib):
    out = search.search(lib, 'agents', fake([], openalex_fails=True))
    assert 'openalex' in out['errors'] and len(out['results']) == 3


def test_fetch_arxiv_pdf_then_duplicate(lib):
    c = search.search(lib, 'trust', fake([]))['results'][0]
    r, note = search.fetch(lib, c, 'p1', http=fake([]))
    assert note == '' and r.paper.has_pdf and r.paper.arxiv == '2402.04559' and r.paper.doi == '10.5555/trust'
    assert r.paper.title.startswith('Can Large') and r.paper.collections == ['p1'] and r.paper.source == 'arxiv'
    assert (lib.folder(r.paper.key) / 'content.md').read_text().count('Body text') == 1
    again = search.search(lib, 'trust', fake([]))['results'][0]
    assert again['in_library'] == r.paper.key
    calls = []
    r2, _ = search.fetch(lib, again, 'p2', http=fake(calls))
    assert r2.duplicate and calls == [] and sorted(r2.paper.collections) == ['p1', 'p2']


def test_web_page_instead_of_pdf_keeps_metadata(lib):
    c = next(r for r in search.search(lib, 'queue', fake([]))['results'] if r['title'] == 'Queueing Networks in Practice')
    r, note = search.fetch(lib, c, http=fake([]))
    assert not r.paper.has_pdf and r.paper.doi == '10.5555/queue' and 'web page' in note
    closed = next(r for r in search.search(lib, 'x', fake([]))['results'] if r['title'] == 'A Closed Paper')
    r, note = search.fetch(lib, closed, http=fake([]))
    assert not r.paper.has_pdf and 'No open-access PDF' in note


def test_size_cap_and_bad_links(lib, tmp_path, monkeypatch):
    with pytest.raises(search.NotPdf, match='larger than'):
        search.download_pdf('https://arxiv.org/pdf/1', fake([], big=True), tmp_path / 'x.pdf', limit=1024 * 1024)
    for bad in ('file:///etc/passwd', 'javascript:alert(1)', '/relative.pdf'):
        with pytest.raises(search.NotPdf):
            search.download_pdf(bad, fake([]), tmp_path / 'y.pdf')


def test_api(tmp_path, monkeypatch):
    monkeypatch.setattr(metadata, 'client', lambda transport=None: fake([]))
    c = TestClient(create_app('t' * 40, str(tmp_path / 'lib')))
    H = {'Authorization': 'Bearer ' + 't' * 40}
    rs = c.post('/library/search', json={'query': 'trust', 'year_from': 2020}, headers=H).json()
    assert rs['errors'] == {} and len(rs['results']) == 4
    assert c.post('/library/search', json={'query': '  '}, headers=H).json()['results'] == []
    f = c.post('/library/fetch', json={'candidate': rs['results'][0], 'collection': 'p'}, headers=H).json()
    assert f['paper']['has_pdf'] and f['note'] == ''


ONLINE = pytest.mark.live


@ONLINE
def test_live_search_and_fetch(lib):
    with metadata.client() as h:
        out = search.search(lib, 'large language model agents trust game', h, n=10, year_from=2023)
        print('\n', out['errors'], len(out['results']))
        for r in out['results'][:8]:
            print(f"{','.join(r['found_in']):15} {r['year']} pdf={'y' if r['pdf_url'] else '-'} {r['title'][:70]}")
        assert out['results'] and not out['errors']
        arx = next(r for r in out['results'] if r.get('arxiv'))
        imp, note = search.fetch(lib, arx, http=h)
        print('fetched', imp.paper.key, imp.paper.pages, 'pages', note)
        assert imp.paper.has_pdf and imp.paper.pages > 1
