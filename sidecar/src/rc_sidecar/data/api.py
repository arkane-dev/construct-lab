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


def prepared(spec: dict, depth: int = 0, raw: pd.DataFrame | None = None) -> tuple[pd.DataFrame, list[dict]]:
    """A dataset after its steps, from {path, sheet, table, variables, steps}. Merge steps carry
    the dataset they join in the same shape, as "with". raw: the source, if already read."""
    if depth > 8:
        raise stp.StepError('merges go more than 8 datasets deep')
    if raw is None:
        t = spec.get('table')
        raw, _, _ = _raw(Source(path=spec.get('path', ''), sheet=spec.get('sheet', ''), table=Table(**t) if t else None))

    def other(w: dict) -> pd.DataFrame:
        df, results = prepared(w, depth + 1)
        for i, r in enumerate(results):
            if r.get('error'):
                raise stp.StepError(f'step {i + 1} of the merged dataset failed: {r["error"]}')
        return df
    return stp.run(stp.apply_missing(raw, spec.get('variables') or []), spec.get('steps') or [], other)


def _shown(df: pd.DataFrame, sort: str, desc: bool, search: str) -> pd.DataFrame:
    """The rows as the view shows them: searched, then sorted. Missing values sort last."""
    out = df
    text = search.strip().lower()
    if text:
        hit = pd.Series(False, index=df.index)
        for c in df.columns:
            hit |= df[c].map(lambda v: '' if (x := load.cell(v)) is None else str(x)).str.lower().str.contains(text, regex=False)
        out = out[hit]
    if sort in out.columns:
        try:
            out = out.sort_values(sort, ascending=not desc, na_position='last', kind='stable')
        except TypeError:  # numbers and text in one column: sort as text
            out = out.sort_values(sort, ascending=not desc, na_position='last', kind='stable', key=lambda s: s.astype(str))
    return out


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
    # How the view shows the rows. Neither is part of the recipe.
    sort: str = ''  # a column
    desc: bool = False
    search: str = ''  # rows with this text in any column, case ignored
    # Blind analysis: these variables' values are shuffled across rows, after the steps.
    blind: dict | None = None  # {variables, seed}


@router.post('/view')
def view(q: View):
    raw, _, key = _raw(q)
    if q.raw:
        df, results = raw, []
    else:
        k = key + hashlib.sha256(json.dumps([q.variables, q.steps], sort_keys=True).encode()).hexdigest()
        # A merged file can change on disk without changing the recipe, so merges aren't kept.
        if any(st.get('kind') == 'merge' and not st.get('off') for st in q.steps):
            k = ''
        if k in _done:
            _done.move_to_end(k)
            df, results = _done[k]
        else:
            df, results = prepared(q.model_dump(), raw=raw)
            if k:
                _done[k] = (df, results)
            while len(_done) > 8:
                _done.popitem(last=False)
    blinded: list[str] = []
    if q.blind:
        df, blinded = stp.blind(df, q.blind.get('variables') or [], int(q.blind.get('seed') or 0))
    levels = {v.get('name'): v.get('level', 'scale') for v in q.variables}
    shown = _shown(df, q.sort, q.desc, q.search)
    page = shown.iloc[max(q.offset, 0):max(q.offset, 0) + max(1, min(q.limit, 1000))]
    return {
        'columns': list(df.columns),
        'rows': [[load.cell(v) for v in row] for row in page.itertuples(index=False, name=None)],
        'total': len(df),
        'matched': len(shown),
        'raw_total': len(raw),
        'steps': results,
        'blinded': blinded,
        'summaries': {c: stp.summary(df[c], levels.get(c, 'scale')) for c in df.columns},
    }
