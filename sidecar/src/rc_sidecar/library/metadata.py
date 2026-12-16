"""Look up a paper's metadata: Crossref for DOIs, arXiv for arXiv ids, OpenAlex for titles.

Each lookup returns a dict with the Paper fields it found, or None. Requests carry a generic
User-Agent and no personal details.
"""
import re
import xml.etree.ElementTree as ET
from difflib import SequenceMatcher

import httpx

UA = {'User-Agent': 'research-companion/0.1 (desktop research app)'}
TIMEOUT = 20.0


def client(transport: httpx.BaseTransport | None = None) -> httpx.Client:
    return httpx.Client(headers=UA, timeout=TIMEOUT, follow_redirects=True, transport=transport)


def _name(family: str, given: str) -> str:
    return f'{family}, {given}'.strip(', ') if family else given


def strip_tags(s: str) -> str:
    return re.sub(r'\s+', ' ', re.sub(r'<[^>]+>', '', s or '')).strip()


CROSSREF_KIND = {'journal-article': 'article', 'proceedings-article': 'inproceedings', 'book-chapter': 'incollection',
                 'book': 'book', 'monograph': 'book', 'posted-content': 'misc', 'report': 'techreport', 'dissertation': 'phdthesis'}


def crossref(doi: str, http: httpx.Client) -> dict | None:
    r = http.get(f'https://api.crossref.org/works/{doi}')
    if r.status_code != 200:
        return None
    m = r.json()['message']
    year = None
    for k in ('published-print', 'published-online', 'issued', 'created'):
        if parts := (m.get(k) or {}).get('date-parts'):
            if parts[0] and parts[0][0]:
                year = int(parts[0][0])
                break
    return {
        'title': strip_tags(' '.join(m.get('title') or [])),
        'authors': [_name(a.get('family', ''), a.get('given', '')) for a in m.get('author', [])],
        'year': year,
        'venue': strip_tags(' '.join(m.get('container-title') or [])),
        'doi': m.get('DOI', doi),
        'url': m.get('URL', f'https://doi.org/{doi}'),
        'abstract': strip_tags(m.get('abstract', '')),
        'kind': CROSSREF_KIND.get(m.get('type', ''), 'misc'),
        'source': 'crossref',
    }


NS = {'a': 'http://www.w3.org/2005/Atom', 'arxiv': 'http://arxiv.org/schemas/atom'}


def arxiv(arxiv_id: str, http: httpx.Client) -> dict | None:
    r = http.get('https://export.arxiv.org/api/query', params={'id_list': arxiv_id})
    if r.status_code != 200:
        return None
    e = ET.fromstring(r.text).find('a:entry', NS)
    if e is None or e.find('a:title', NS) is None:
        return None
    return arxiv_entry(e, arxiv_id)


ARXIV_ID = re.compile(r'arxiv\.org/(?:abs|pdf)/([^/?#]+?)(?:v\d+)?(?:\.pdf)?$', re.I)


def arxiv_entry(e: ET.Element, arxiv_id: str = '') -> dict:
    """One Atom entry from the arXiv API. The id comes from the entry when not given."""
    if not arxiv_id:
        m = ARXIV_ID.search(e.find('a:id', NS).text.strip())
        arxiv_id = m.group(1) if m else ''
    authors = []
    for a in e.findall('a:author', NS):
        parts = a.find('a:name', NS).text.strip().rsplit(' ', 1)
        authors.append(_name(parts[-1], parts[0] if len(parts) > 1 else ''))
    doi = e.find('arxiv:doi', NS)
    journal = e.find('arxiv:journal_ref', NS)
    return {
        'title': ' '.join(e.find('a:title', NS).text.split()),
        'authors': authors,
        'year': int(e.find('a:published', NS).text[:4]),
        'venue': ' '.join(journal.text.split()) if journal is not None else 'arXiv',
        'doi': doi.text.strip() if doi is not None else '',
        'arxiv': arxiv_id,
        'url': f'https://arxiv.org/abs/{arxiv_id}',
        'abstract': ' '.join(e.find('a:summary', NS).text.split()),
        'kind': 'article' if journal is not None else 'misc',
        'source': 'arxiv',
    }


def _openalex_abstract(inv: dict | None) -> str:
    if not inv:
        return ''
    pos = sorted((i, w) for w, idx in inv.items() for i in idx)
    return ' '.join(w for _, w in pos)


def _openalex(w: dict) -> dict:
    authors = []
    for a in w.get('authorships', []):
        name = (a.get('author') or {}).get('display_name', '')
        parts = name.rsplit(' ', 1)
        authors.append(_name(parts[-1], parts[0] if len(parts) > 1 else ''))
    doi = (w.get('doi') or '').removeprefix('https://doi.org/')
    venue = ((w.get('primary_location') or {}).get('source') or {}).get('display_name') or ''
    return {
        'title': w.get('title') or '',
        'authors': authors,
        'year': w.get('publication_year'),
        'venue': venue,
        'doi': doi,
        'url': w.get('doi') or w.get('id', ''),
        'abstract': _openalex_abstract(w.get('abstract_inverted_index')),
        'kind': {'article': 'article', 'book-chapter': 'incollection', 'book': 'book', 'preprint': 'misc'}.get(w.get('type', ''), 'misc'),
        'source': 'openalex',
    }


def similar(a: str, b: str) -> float:
    norm = lambda s: re.sub(r'[^a-z0-9 ]', '', s.lower())
    return SequenceMatcher(None, norm(a), norm(b)).ratio()


def openalex_title(title: str, http: httpx.Client, threshold: float = 0.9) -> dict | None:
    """Search by title. Only a near-exact title match counts: a wrong paper is worse than none."""
    if len(title) < 12:
        return None
    r = http.get('https://api.openalex.org/works', params={'search': title, 'per-page': 5})
    if r.status_code != 200:
        return None
    best = max(r.json().get('results', []), key=lambda w: similar(title, w.get('title') or ''), default=None)
    if best and similar(title, best.get('title') or '') >= threshold:
        return _openalex(best)
    return None


def search(query: str, http: httpx.Client, n: int = 10) -> list[dict]:
    """Candidates for a title or free-text search, best first. For the "find metadata" picker."""
    r = http.get('https://api.openalex.org/works', params={'search': query, 'per-page': n})
    if r.status_code != 200:
        return []
    return [_openalex(w) for w in r.json().get('results', [])]


def lookup(http: httpx.Client, doi: str = '', arxiv_id: str = '', title: str = '') -> dict | None:
    """The best metadata available: by DOI, then arXiv id, then title. None if nothing matched."""
    try:
        if doi and (m := crossref(doi, http)):
            return m
        if arxiv_id and (m := arxiv(arxiv_id, http)):
            return m
        if title and (m := openalex_title(title, http)):
            return m
    except (httpx.HTTPError, ET.ParseError, ValueError, KeyError):
        return None
    return None
