"""HTTP routes for the library."""
from pathlib import Path

from fastapi import APIRouter, HTTPException, Request
from fastapi.responses import PlainTextResponse
from pydantic import BaseModel

from . import bibtex, metadata, search
from .importer import apply_metadata, attach_pdf, import_bibtex, import_pdf
from .store import EDITABLE, Library

router = APIRouter(prefix='/library')


def lib(request: Request) -> Library:
    return request.app.state.library


def found(f):
    try:
        return f()
    except KeyError as e:
        raise HTTPException(404, f'no paper {e}')
    except FileNotFoundError as e:
        raise HTTPException(400, f'no such file: {e}')
    except ValueError as e:
        raise HTTPException(400, str(e))


@router.get('/info')
def info(request: Request):
    return {'root': str(lib(request).root)}


@router.get('/papers')
def papers(request: Request, collection: str = '', q: str = ''):
    return [p.to_dict() for p in lib(request).list(collection, q)]


@router.get('/papers/{key}')
def paper(request: Request, key: str):
    return found(lambda: lib(request).get(key).to_dict())


class Edit(BaseModel):
    fields: dict


@router.patch('/papers/{key}')
def edit(request: Request, key: str, body: Edit):
    bad = set(body.fields) - set(EDITABLE)
    if bad:
        raise HTTPException(400, f'cannot edit {", ".join(sorted(bad))}')
    return found(lambda: apply_metadata(lib(request), key, {**body.fields, 'source': 'edited'}).to_dict())


@router.delete('/papers/{key}')
def delete(request: Request, key: str):
    lib(request).delete(key)
    return {'ok': True}


class PdfImport(BaseModel):
    path: str
    collection: str = ''
    online: bool = True


@router.post('/import/pdf')
def import_pdf_route(request: Request, body: PdfImport):
    r = found(lambda: import_pdf(lib(request), Path(body.path), body.collection, online=body.online))
    return {'paper': r.paper.to_dict(), 'duplicate': r.duplicate, 'matched': r.matched}


class BibImport(BaseModel):
    text: str = ''
    path: str = ''
    collection: str = ''


@router.post('/import/bibtex')
def import_bibtex_route(request: Request, body: BibImport):
    text = body.text or found(lambda: Path(body.path).read_text(errors='replace'))
    rs = import_bibtex(lib(request), text, body.collection)
    return [{'paper': r.paper.to_dict(), 'duplicate': r.duplicate, 'matched': r.matched} for r in rs]


class Attach(BaseModel):
    path: str


@router.post('/papers/{key}/pdf')
def attach(request: Request, key: str, body: Attach):
    return found(lambda: attach_pdf(lib(request), key, Path(body.path)).to_dict())


@router.get('/export/bibtex', response_class=PlainTextResponse)
def export(request: Request, collection: str = '', keys: str = ''):
    """A collection's entries, or with keys ("a,b") those papers only. Unknown keys are left out."""
    if keys:
        papers = []
        for k in dict.fromkeys(k.strip() for k in keys.split(',') if k.strip()):
            try:
                papers.append(lib(request).get(k))
            except KeyError:
                pass
        return bibtex.export(papers)
    return bibtex.export(lib(request).list(collection))


class Lookup(BaseModel):
    doi: str = ''
    arxiv: str = ''
    query: str = ''


@router.post('/lookup')
def lookup(body: Lookup):
    """Metadata candidates: one exact match for a DOI or arXiv id, a list for a search."""
    with metadata.client() as h:
        if body.doi or body.arxiv:
            m = metadata.lookup(h, doi=body.doi, arxiv_id=body.arxiv)
            return [m] if m else []
        return metadata.search(body.query, h) if body.query.strip() else []


class Keys(BaseModel):
    keys: list[str]


@router.post('/collections/{collection}/add')
def collect(request: Request, collection: str, body: Keys):
    lib(request).collect(collection, body.keys)
    return {'ok': True}


@router.post('/collections/{collection}/remove')
def uncollect(request: Request, collection: str, body: Keys):
    lib(request).uncollect(collection, body.keys)
    return {'ok': True}


@router.get('/papers/{key}/notes')
def notes(request: Request, key: str):
    return lib(request).notes(key)


class NewNote(BaseModel):
    page: int
    quote: str
    prefix: str = ''
    suffix: str = ''
    body: str = ''


@router.post('/papers/{key}/notes')
def add_note(request: Request, key: str, body: NewNote):
    return found(lambda: lib(request).add_note(key, body.page, body.quote, body.prefix, body.suffix, body.body))


class NoteBody(BaseModel):
    body: str


@router.patch('/notes/{note_id}')
def update_note(request: Request, note_id: int, body: NoteBody):
    return found(lambda: lib(request).update_note(note_id, body.body))


@router.delete('/notes/{note_id}')
def delete_note(request: Request, note_id: int):
    lib(request).delete_note(note_id)
    return {'ok': True}


# ---- Groups: topic communities over a collection's papers (or the whole library)


@router.get('/groups')
def groups(request: Request, collection: str = ''):
    return request.app.state.grouper.groups(collection)


class Build(BaseModel):
    collection: str = ''


@router.post('/groups/build')
def build_groups(request: Request, body: Build):
    job = request.app.state.grouper.start(body.collection)
    return {'state': job.state, 'step': job.step}


class Names(BaseModel):
    collection: str = ''
    replies: dict[str, str]
    model: str = ''


@router.get('/groups/naming')
def groups_to_name(request: Request, collection: str = '', force: bool = False):
    from ..groups import naming
    groups = request.app.state.grouper.groups(collection)['groups']
    return {'todo': naming.todo(lib(request), collection, groups, force)}


@router.post('/groups/names')
def save_group_names(request: Request, body: Names):
    from ..groups import naming
    groups = request.app.state.grouper.groups(body.collection)['groups']
    return naming.save(lib(request), body.collection, groups, body.replies, body.model)


# ---- Search online and fetch


class Search(BaseModel):
    query: str
    sources: list[str] = ['openalex', 'arxiv']
    n: int = 25
    year_from: int | None = None
    year_to: int | None = None
    open_access: bool = False


@router.post('/search')
def search_route(request: Request, body: Search):
    if not body.query.strip():
        return {'results': [], 'errors': {}}
    with metadata.client() as h:
        return search.search(lib(request), body.query, h, body.sources, max(1, min(body.n, 50)),
                             body.year_from, body.year_to, body.open_access)


class Fetch(BaseModel):
    candidate: dict
    collection: str = ''


@router.post('/fetch')
def fetch_route(request: Request, body: Fetch):
    r, note = found(lambda: search.fetch(lib(request), body.candidate, body.collection))
    return {'paper': r.paper.to_dict(), 'duplicate': r.duplicate, 'matched': r.matched, 'note': note}
