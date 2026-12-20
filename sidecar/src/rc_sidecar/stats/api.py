"""HTTP routes for statistics."""
from fastapi import APIRouter, HTTPException
from pydantic import BaseModel, Field

from . import power as pw

router = APIRouter(prefix='/stats')


class PowerQuery(BaseModel):
    kind: str
    effect: float
    power: float = 0.8
    alpha: float = 0.05
    sided: str = 'two-sided'
    k: int = 2
    m: int = 2
    corr: float = 0.5
    dof: int = 1
    predictors: int = 1


@router.post('/power')
def power(q: PowerQuery):
    try:
        return pw.sample_size(**q.model_dump())
    except ValueError as e:
        raise HTTPException(400, str(e))


class RunQuery(BaseModel):
    """A dataset recipe (as the /data routes take it) and a test spec."""
    path: str = ''
    sheet: str = ''
    table: dict | None = None
    variables: list[dict] = Field(default_factory=list)
    steps: list[dict] = Field(default_factory=list)
    spec: dict
    blind: dict | None = None  # {variables, seed}: shuffled after the steps, until the plan locks


@router.post('/run')
def run(q: RunQuery):
    from ..data import api as data_api, steps as stp
    from . import tests
    src = data_api.Source(path=q.path, sheet=q.sheet, table=data_api.Table(**q.table) if q.table else None)
    raw, _, _ = data_api._raw(src)
    try:
        df, results = data_api.prepared({'variables': q.variables, 'steps': q.steps}, raw=raw)
    except stp.StepError as e:
        raise HTTPException(400, str(e)) from None
    blinded: list[str] = []
    if q.blind:
        df, blinded = stp.blind(df, q.blind.get('variables') or [], int(q.blind.get('seed') or 0))
    bad = next((i for i, r in enumerate(results) if r['error']), None)
    if bad is not None:
        raise HTTPException(400, f'step {bad + 1} of the dataset fails ({results[bad]["error"]}). Fix it in the Data tab first')
    try:
        out = tests.run(df, q.spec)
    except tests.SpecError as e:
        raise HTTPException(400, str(e)) from None
    except (ValueError, ZeroDivisionError, ArithmeticError) as e:  # from the libraries: say what they said
        raise HTTPException(400, f'the test can\'t run on these rows: {e}') from None
    out['rows'] = {'read': len(raw), 'after_steps': len(df)}
    out['blinded'] = blinded
    return out
