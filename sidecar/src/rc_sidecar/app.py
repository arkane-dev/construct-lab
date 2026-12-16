"""The HTTP API. Every request needs the session token the app passes in RC_TOKEN."""
import hmac
import os
import platform
import sys
from pathlib import Path

from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse

from . import __version__
from .library.api import router as library_router
from .library.store import Library
from .groups.extract import NounPhrases
from .groups.service import Grouper


def create_app(token: str, library_root: str | None = None) -> FastAPI:
    app = FastAPI(title='rc-sidecar', version=__version__, docs_url=None, redoc_url=None, openapi_url=None)
    expected = f'Bearer {token}'.encode()
    root = library_root or os.environ.get('RC_LIBRARY') or str(Path.home() / 'Research' / 'library')
    app.state.library = Library(Path(root))
    # NLTK's corpora for phrase finding: in the app's data folder, or next to the library.
    data = Path(os.environ['RC_DATA']) if os.environ.get('RC_DATA') else Path(root) / '.cache'
    app.state.grouper = Grouper(app.state.library, NounPhrases(data / 'nltk'))
    app.include_router(library_router)

    @app.middleware('http')
    async def require_token(request: Request, call_next):
        got = request.headers.get('authorization', '').encode()
        if not hmac.compare_digest(got, expected):
            return JSONResponse({'error': 'unauthorised'}, status_code=401)
        return await call_next(request)

    @app.get('/health')
    def health():
        return {'ok': True, 'version': __version__, 'python': platform.python_version(),
                'executable': sys.executable, 'pid': os.getpid()}

    return app
