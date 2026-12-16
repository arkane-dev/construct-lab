"""Find papers online (OpenAlex and arXiv) and bring them into the library.

Search results are candidates: Paper fields plus where a PDF can be had. Fetching a candidate
downloads its open-access PDF, preferring arXiv's copy, and imports it with the candidate's
metadata. With no PDF, or a link that gives a web page instead, the paper comes in with its
metadata only, so a PDF can be attached later.
"""
from __future__ import annotations

import re
import tempfile
import xml.etree.ElementTree as ET
from pathlib import Path

import httpx

from . import metadata
from .importer import Imported, import_pdf
from .store import Library, Paper

MAX_PDF = 100 * 1024 * 1024
#: OpenAlex records that aren't papers to read.
NOT_PAPERS = {'dataset', 'paratext', 'peer-review', 'erratum', 'retraction', 'grant', 'standard',
              'supplementary-materials', 'libguides', 'editorial', 'letter'}
#: A preprint and its published version often differ by a word or a plural.
SAME_TITLE = 0.95
FIELDS = {'title', 'authors', 'year', 'venue', 'doi', 'arxiv', 'url', 'abstract', 'kind'}


def _arxiv_of_work(w: dict) -> str:
    for loc in [w.get('best_oa_location') or {}, w.get('primary_location') or {}, *(w.get('locations') or [])]:
        for u in (loc.get('landing_page_url') or '', loc.get('pdf_url') or ''):
            if m := metadata.ARXIV_ID.search(u):
                return m.group(1)
    return ''


def openalex(query: str, http: httpx.Client, n: int = 25, year_from: int | None = None,
             year_to: int | None = None, open_access: bool = False) -> list[dict]:
    filters = []
    if year_from or year_to:
        filters.append(f'publication_year:{year_from or ""}-{year_to or ""}')
    if open_access:
        filters.append('is_oa:true')
    params = {'search': query, 'per-page': n}
    if filters:
        params['filter'] = ','.join(filters)
    r = http.get('https://api.openalex.org/works', params=params)
    r.raise_for_status()
    out = []
    for w in r.json().get('results', []):
        if w.get('type') in NOT_PAPERS:
            continue
        c = metadata._openalex(w)
        c['arxiv'] = _arxiv_of_work(w)
        oa = w.get('best_oa_location') or {}
        c['pdf_url'] = f'https://arxiv.org/pdf/{c["arxiv"]}' if c['arxiv'] else (oa.get('pdf_url') or '')
        c['open_access'] = bool((w.get('open_access') or {}).get('is_oa'))
        c['cited_by'] = w.get('cited_by_count') or 0
        c['found_in'] = ['openalex']
        if c['title']:
            out.append(c)
    return out


def arxiv(query: str, http: httpx.Client, n: int = 25, year_from: int | None = None,
          year_to: int | None = None) -> list[dict]:
    terms = ' AND '.join(f'all:{t}' for t in re.findall(r'[\w-]+', query))
    if not terms:
        return []
    r = http.get('https://export.arxiv.org/api/query',
                 params={'search_query': terms, 'max_results': n, 'sortBy': 'relevance'})
    r.raise_for_status()
    out = []
    for e in ET.fromstring(r.text).findall('a:entry', metadata.NS):
        if e.find('a:title', metadata.NS) is None:
            continue
        c = metadata.arxiv_entry(e)
        if (year_from and c['year'] < year_from) or (year_to and c['year'] > year_to):
            continue
        c.update(pdf_url=f'https://arxiv.org/pdf/{c["arxiv"]}', open_access=True, cited_by=None, found_in=['arxiv'])
        out.append(c)
    return out


def _norm(title: str) -> str:
    return re.sub(r'[^a-z0-9]', '', title.lower())


def merge(*lists: list[dict]) -> list[dict]:
    """One result per paper, matched by DOI, arXiv id or title. Earlier lists come first."""
    out: list[dict] = []
    index: dict[str, dict] = {}
    for results in lists:
        for c in results:
            ids = [f'doi:{c["doi"].lower()}' if c.get('doi') else '', f'arxiv:{c["arxiv"]}' if c.get('arxiv') else '',
                   f't:{_norm(c["title"])}']
            hit = next((index[i] for i in ids if i and i in index), None)
            if hit is None:
                hit = next((o for o in out if metadata.similar(o['title'], c['title']) >= SAME_TITLE), None)
            if hit:
                hit.setdefault('versions', []).append({k: c.get(k) for k in ('title', 'year', 'venue', 'doi')})
                for k in ('doi', 'arxiv', 'abstract', 'pdf_url', 'venue'):
                    if not hit.get(k) and c.get(k):
                        hit[k] = c[k]
                if c.get('arxiv') and 'arxiv.org' not in hit.get('pdf_url', ''):
                    hit['pdf_url'] = f'https://arxiv.org/pdf/{c["arxiv"]}'
                hit['open_access'] = hit.get('open_access') or c.get('open_access')
                hit['cited_by'] = max(hit.get('cited_by') or 0, c.get('cited_by') or 0) or hit.get('cited_by')
                hit['found_in'] = sorted(set(hit['found_in']) | set(c['found_in']))
                c = hit
            else:
                out.append(c)
            for i in ids:
                if i:
                    index[i] = c
    return out


def search(lib: Library, query: str, http: httpx.Client, sources: list[str] | None = None, n: int = 25,
           year_from: int | None = None, year_to: int | None = None, open_access: bool = False) -> dict:
    """Results from every source asked for. A source that fails is reported, not fatal."""
    sources = sources or ['openalex', 'arxiv']
    lists, errors = [], {}
    for s in sources:
        try:
            if s == 'openalex':
                lists.append(openalex(query, http, n, year_from, year_to, open_access))
            elif s == 'arxiv':
                lists.append(arxiv(query, http, n, year_from, year_to))
        except (httpx.HTTPError, ET.ParseError, ValueError, KeyError) as e:
            errors[s] = f'{type(e).__name__}: {e}'
    results = merge(*lists)
    for c in results:
        c['in_library'] = lib.find(doi=c.get('doi', ''), arxiv=c.get('arxiv', '')) or ''
    return {'results': results, 'errors': errors}


class NotPdf(Exception):
    pass


def download_pdf(url: str, http: httpx.Client, dest: Path, limit: int = MAX_PDF) -> Path:
    if not re.match(r'^https?://', url, re.I):
        raise NotPdf(f'not a web link: {url}')
    with http.stream('GET', url) as r:
        if r.status_code != 200:
            raise NotPdf(f'the link answered {r.status_code}')
        size, head = 0, b''
        with open(dest, 'wb') as f:
            for chunk in r.iter_bytes():
                size += len(chunk)
                if size > limit:
                    raise NotPdf(f'larger than {limit // (1024 * 1024)} MB')
                if len(head) < 1024:
                    head += chunk[:1024]
                f.write(chunk)
    if b'%PDF' not in head[:1024]:
        raise NotPdf('the link gave a web page, not a PDF')
    return dest


def fetch(lib: Library, cand: dict, collection: str = '', http: httpx.Client | None = None) -> tuple[Imported, str]:
    """Bring one search result in. Returns the import and a note when the PDF couldn't be had."""
    fields = {k: v for k, v in cand.items() if k in FIELDS and v not in (None, '')}
    fields['source'] = (cand.get('found_in') or ['search'])[0]
    existing = lib.find(doi=fields.get('doi', ''), arxiv=fields.get('arxiv', ''))
    if existing and lib.get(existing).has_pdf:
        if collection:
            lib.collect(collection, [existing])
        return Imported(lib.get(existing), duplicate=True, matched=True), ''

    note = ''
    url = cand.get('pdf_url') or ''
    if url:
        own = http is None
        h = http or metadata.client()
        try:
            with tempfile.TemporaryDirectory() as tmp:
                pdf = download_pdf(url, h, Path(tmp) / 'paper.pdf')
                return import_pdf(lib, pdf, collection, meta=fields), ''
        except (NotPdf, httpx.HTTPError) as e:
            note = f'No PDF: {e}. Attach it by hand.'
        except Exception as e:  # noqa: BLE001 - a PDF that won't open still leaves the metadata
            note = f'The PDF could not be read ({type(e).__name__}). Attach it by hand.'
        finally:
            if own:
                h.close()
    else:
        note = 'No open-access PDF. Attach it by hand.'

    if existing:
        if collection:
            lib.collect(collection, [existing])
        return Imported(lib.get(existing), duplicate=True, matched=True), note
    p = lib.add(Paper(key='', **fields))
    if collection:
        lib.collect(collection, [p.key])
    return Imported(lib.get(p.key), duplicate=False, matched=True), note
