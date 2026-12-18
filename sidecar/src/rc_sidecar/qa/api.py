"""HTTP routes for cited Q&A. The app makes the model calls between them."""
import json
import time

from fastapi import APIRouter, HTTPException, Request
from pydantic import BaseModel

from . import answer as qa

router = APIRouter(prefix='/qa')

SCHEMA = """
CREATE TABLE IF NOT EXISTS answers (
  id INTEGER PRIMARY KEY, collection TEXT NOT NULL DEFAULT '', question TEXT NOT NULL,
  answer TEXT NOT NULL, result TEXT NOT NULL, sources TEXT NOT NULL, model TEXT NOT NULL DEFAULT '',
  created REAL NOT NULL);
CREATE INDEX IF NOT EXISTS answers_collection ON answers(collection, created);
"""


def setup(lib):
    with lib.tx() as db:
        db.executescript(SCHEMA)


class Prepare(BaseModel):
    question: str
    collection: str = ''
    k: int = qa.K


@router.post('/prepare')
def prepare(request: Request, body: Prepare):
    if not body.question.strip():
        raise HTTPException(400, 'no question')
    return qa.prepare(request.app.state.index, request.app.state.library, body.question.strip(), body.collection,
                      max(1, min(body.k, 20)))


class Claims(BaseModel):
    answer: str
    sources: list[dict]
    #: 'inherit': a claim that cites nothing takes the sources of the cited sentences in its
    #: paragraph, and is checked against them. Reviews use it for opening and summing-up sentences.
    fill: str = ''


@router.post('/claims')
def claims(body: Claims):
    return qa.claims(body.answer, body.sources, 'inherit' if body.fill == 'inherit' else None)


class Apply(Claims):
    replies: dict[str, str] = {}
    question: str = ''
    collection: str = ''
    model: str = ''
    save: bool = True


@router.post('/apply')
def apply(request: Request, body: Apply):
    out = qa.apply(body.answer, body.sources, body.replies, 'inherit' if body.fill == 'inherit' else None)
    if body.save and body.question:
        with request.app.state.library.tx() as db:
            cur = db.execute('INSERT INTO answers (collection, question, answer, result, sources, model, created) '
                             'VALUES (?, ?, ?, ?, ?, ?, ?)',
                             (body.collection, body.question, body.answer, json.dumps(out), json.dumps(body.sources),
                              body.model, time.time()))
        out['id'] = cur.lastrowid
    return out


def _row(r) -> dict:
    return {'id': r['id'], 'collection': r['collection'], 'question': r['question'], 'answer': r['answer'],
            'result': json.loads(r['result']), 'sources': json.loads(r['sources']), 'model': r['model'],
            'created': r['created']}


@router.get('/answers')
def answers(request: Request, collection: str = ''):
    rows = request.app.state.library._all('SELECT * FROM answers WHERE collection = ? ORDER BY created DESC LIMIT 200',
                                          (collection,))
    return [_row(r) for r in rows]


@router.delete('/answers/{answer_id}')
def delete(request: Request, answer_id: int):
    with request.app.state.library.tx() as db:
        db.execute('DELETE FROM answers WHERE id = ?', (answer_id,))
    return {'ok': True}
