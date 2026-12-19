"""HTTP routes for datasets. The app passes absolute paths inside the project."""
import hashlib
import json
from collections import OrderedDict

import pandas as pd
from fastapi import APIRouter, HTTPException
from pydantic import BaseModel, Field

from . import load, steps as stp

router = APIRouter(prefix='/data')
_done: 'OrderedDict[str, tuple[pd.DataFrame, list[dict]]]' = OrderedDict()


class Table(BaseModel):
    columns: list[str]
    rows: list[list]


class Source(BaseModel):
    path: str = ''
    sheet: str = ''
    table: Table | None = None  # rows given inline, such as MLflow runs


def _raw(src: Source) -> tuple[pd.DataFrame, dict, str]:
    if src.table is not None:
        df = pd.DataFrame(src.table.rows, columns=src.table.columns)
        key = hashlib.sha256(json.dumps([src.table.columns, src.table.rows], default=str).encode()).hexdigest()
        return df, {}, key
    try:
        df, meta = load.read(src.path, src.sheet)
    except FileNotFoundError:
        raise HTTPException(404, 'the data file is gone') from None
    except load.DataError as e:
        raise HTTPException(400, str(e)) from None
    import os
    st = os.stat(src.path)
    return df, meta, f'{src.path}|{st.st_size}|{st.st_mtime_ns}|{src.sheet}'


@router.post('/inspect')
def inspect(src: Source):
    df, meta, _ = _raw(src)
    return {'rows': len(df), 'sheets': load.sheets(src.path) if src.path else [], 'variables': load.guess(df, meta)}


class View(Source):
    variables: list[dict] = Field(default_factory=list)
    steps: list[dict] = Field(default_factory=list)
    offset: int = 0
    limit: int = 100
    raw: bool = False


@router.post('/view')
def view(q: View):
    raw, _, key = _raw(q)
    if q.raw:
        df, results = raw, []
    else:
        k = key + hashlib.sha256(json.dumps([q.variables, q.steps], sort_keys=True).encode()).hexdigest()
        if k in _done:
            _done.move_to_end(k)
            df, results = _done[k]
        else:
            df, results = stp.run(stp.apply_missing(raw, q.variables), q.steps)
            _done[k] = (df, results)
            while len(_done) > 8:
                _done.popitem(last=False)
    levels = {v.get('name'): v.get('level', 'scale') for v in q.variables}
    page = df.iloc[max(q.offset, 0):max(q.offset, 0) + max(1, min(q.limit, 1000))]
    return {
        'columns': list(df.columns),
        'rows': [[load.cell(v) for v in row] for row in page.itertuples(index=False, name=None)],
        'total': len(df),
        'raw_total': len(raw),
        'steps': results,
        'summaries': {c: stp.summary(df[c], levels.get(c, 'scale')) for c in df.columns},
    }
