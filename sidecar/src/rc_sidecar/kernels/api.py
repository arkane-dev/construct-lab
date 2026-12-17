"""HTTP routes for running code. Every call names the project folder, which must hold research.toml."""
from pathlib import Path

from fastapi import APIRouter, HTTPException, Query, Request
from pydantic import BaseModel

from .pool import KernelError, KernelPool

router = APIRouter(prefix='/kernels')


def pool(request: Request) -> KernelPool:
    return request.app.state.kernels


def project(root: str) -> str:
    p = Path(root)
    if not root or not (p / 'research.toml').is_file():
        raise HTTPException(400, f'{root or "(none)"} is not a research project.')
    return str(p.resolve())


class RunIn(BaseModel):
    root: str
    path: str  # the file, relative to the project: one kernel per file
    code: str
    env: dict[str, str] = {}  # extra environment, such as MLFLOW_TRACKING_URI


class KernelIn(BaseModel):
    root: str
    path: str = ''  # empty: every kernel in the project


@router.get('/status')
def status(request: Request, root: str):
    k = pool(request)
    env = k.env(project(root))
    return {'python': str(env.python), 'ready': not env.needs_setup(), 'running': k.status(str(env.root))}


@router.post('/run', status_code=202)
def run(request: Request, body: RunIn):
    if not body.code.strip():
        raise HTTPException(400, 'There is no code to run.')
    try:
        return pool(request).run(project(body.root), body.path, body.code, body.env).public()
    except KernelError as e:
        raise HTTPException(400, str(e)) from None


@router.get('/runs/{run_id}')
def get_run(request: Request, run_id: str, since: int = -1, wait: float = Query(0, ge=0, le=10)):
    if not (r := pool(request).get(run_id)):
        raise HTTPException(404, 'no such run')
    return r.wait(since, wait) if wait else r.public()


def action(name: str):
    def route(request: Request, body: KernelIn):
        try:
            return {'kernels': getattr(pool(request), name)(project(body.root), body.path)}
        except KernelError as e:
            raise HTTPException(400, str(e)) from None
    route.__name__ = name
    return route


router.post('/interrupt')(action('interrupt'))
router.post('/restart')(action('restart'))
router.post('/shutdown')(action('shutdown'))
