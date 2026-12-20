"""The HTTP API. Every request needs the session token the app passes in RC_TOKEN."""
import hmac
import os
import platform
import sys
from contextlib import asynccontextmanager
from pathlib import Path

from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse

from . import __version__
from .library.api import router as library_router
from .library.store import Library
from cyberpunk_shared.phrases.extract import NounPhrases
from .groups.service import Grouper
from .index.api import router as index_router
from .index.service import Index
from .kernels import api as kernels_api
from .kernels.pool import KernelPool
from .qa import api as qa_api
from .review import api as review_api
from .paper import api as paper_api
from .review import draft as review_draft
from .stats import api as stats_api
from .data import api as data_api

#: Requests that change what a paper says. The index updates after each one.
CHANGES_TEXT = ('/library/papers', '/library/import', '/library/fetch')


def create_app(token: str, library_root: str | None = None, index_on_start: bool = True,
               kernel_python: str = '') -> FastAPI:
    @asynccontextmanager
    async def lifespan(app: FastAPI):
        yield
        app.state.kernels.close()

    app = FastAPI(title='rc-sidecar', version=__version__, docs_url=None, redoc_url=None, openapi_url=None,
                  lifespan=lifespan)
    expected = f'Bearer {token}'.encode()
    root = library_root or os.environ.get('RC_LIBRARY') or str(Path.home() / 'Research' / 'library')
    app.state.library = Library(Path(root))
    # NLTK's corpora for phrase finding: in the app's data folder, or next to the library.
    data = Path(os.environ['RC_DATA']) if os.environ.get('RC_DATA') else Path(root) / '.cache'
    app.state.grouper = Grouper(app.state.library, NounPhrases(data / 'nltk'))
    app.state.index = Index(app.state.library)
    app.include_router(library_router)
    app.include_router(index_router)
    qa_api.setup(app.state.library)
    app.include_router(qa_api.router)
    review_draft.setup(app.state.library)
    app.include_router(review_api.router)
    app.include_router(paper_api.router)
    # Kernel specs go in the app's data folder; each project's points at its own Python.
    app.state.kernels = KernelPool(data / 'kernels', python=kernel_python or os.environ.get('RC_KERNEL_PYTHON', ''))
    app.include_router(kernels_api.router)
    app.include_router(stats_api.router)
    app.include_router(data_api.router)
    if index_on_start:
        app.state.index.start()

    @app.middleware('http')
    async def require_token(request: Request, call_next):
        got = request.headers.get('authorization', '').encode()
        if not hmac.compare_digest(got, expected):
            return JSONResponse({'error': 'unauthorised'}, status_code=401)
        response = await call_next(request)
        if (request.method != 'GET' and response.status_code < 400 and request.url.path.startswith(CHANGES_TEXT)
                and '/notes' not in request.url.path):
            request.app.state.index.start()
        return response

    @app.get('/health')
    def health():
        return {'ok': True, 'version': __version__, 'python': platform.python_version(),
                'executable': sys.executable, 'pid': os.getpid()}

    return app
