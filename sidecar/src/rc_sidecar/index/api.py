"""HTTP routes for the passage index."""
from fastapi import APIRouter, Request
from pydantic import BaseModel

router = APIRouter(prefix='/index')


@router.get('/status')
def status(request: Request):
    return request.app.state.index.status()


@router.post('/update')
def update(request: Request):
    job = request.app.state.index.start()
    return {'state': job.state, 'step': job.step}


class Query(BaseModel):
    query: str
    collection: str = ''
    k: int = 8
    mode: str = 'hybrid'


@router.post('/search')
def search(request: Request, body: Query):
    if not body.query.strip():
        return {'hits': [], 'note': ''}
    mode = body.mode if body.mode in ('hybrid', 'keyword', 'vector') else 'hybrid'
    return request.app.state.index.search(body.query, body.collection, max(1, min(body.k, 50)), mode)
