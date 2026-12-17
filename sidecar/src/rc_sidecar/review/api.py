"""HTTP routes for literature review drafts."""
from fastapi import APIRouter, HTTPException, Request
from pydantic import BaseModel

from . import draft

router = APIRouter(prefix='/review')


@router.get('/outline')
def outline(request: Request, collection: str = ''):
    lib = request.app.state.library
    groups = request.app.state.grouper.groups(collection)
    return {'sections': draft.outline(groups, lib.list(collection)), 'grouped': groups['built'] is not None,
            'stale': groups['stale']}


class Section(BaseModel):
    title: str
    summary: str = ''
    keys: list[str]
    question: str = ''


@router.post('/section')
def section(request: Request, body: Section):
    if not body.keys:
        raise HTTPException(400, 'a section needs papers')
    return draft.section(request.app.state.index, request.app.state.library, body.title, body.summary, body.keys,
                         body.question)


class Save(BaseModel):
    id: int | None = None
    collection: str = ''
    title: str
    question: str = ''
    sections: list[dict]
    model: str = ''


@router.post('/save')
def save(request: Request, body: Save):
    rid = draft.save(request.app.state.library, body.collection, body.title, body.question, body.sections, body.model,
                     body.id)
    return {'id': rid}


@router.get('/list')
def listing(request: Request, collection: str = ''):
    return draft.listing(request.app.state.library, collection)


@router.get('/{review_id}')
def get(request: Request, review_id: int):
    try:
        return draft.get(request.app.state.library, review_id)
    except KeyError:
        raise HTTPException(404, 'no such review')


@router.delete('/{review_id}')
def delete(request: Request, review_id: int):
    draft.delete(request.app.state.library, review_id)
    return {'ok': True}


@router.get('/{review_id}/export')
def export(request: Request, review_id: int, format: str = 'markdown'):
    try:
        review = draft.get(request.app.state.library, review_id)
    except KeyError:
        raise HTTPException(404, 'no such review')
    return draft.export(request.app.state.library, review, 'latex' if format == 'latex' else 'markdown')
