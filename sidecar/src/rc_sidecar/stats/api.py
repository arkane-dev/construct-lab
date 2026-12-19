"""HTTP routes for statistics."""
from fastapi import APIRouter, HTTPException
from pydantic import BaseModel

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
