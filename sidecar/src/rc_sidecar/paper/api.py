"""HTTP routes for help writing the paper. The app makes the model calls between them."""
from fastapi import APIRouter, HTTPException, Request
from pydantic import BaseModel

from . import draft

router = APIRouter(prefix='/paper')


class Prepare(BaseModel):
    heading: str
    notes: str = ''
    collection: str = ''
    results: list[dict] = []
    library: bool = True  # draw on the library's passages


@router.post('/draft')
def prepare(request: Request, body: Prepare):
    try:
        return draft.prepare(request.app.state.index if body.library else None, request.app.state.library, body.heading,
                             body.notes, body.collection, body.results)
    except ValueError as e:
        raise HTTPException(400, str(e))


class Latex(BaseModel):
    heading: str
    result: dict
    sources: list[dict]
    level: str = 'section'


@router.post('/latex')
def latex(body: Latex):
    return draft.latex(body.heading, body.result, body.sources, body.level)
