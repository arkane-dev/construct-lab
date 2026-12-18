"""The project's own Python, for running code in the Code view.

Kernels use `<project>/.venv`, the environment `uv` makes. If the project has none, the first run
makes one with uv, with ipykernel and pip, so `%pip install` works. An existing environment
without ipykernel is left alone: the error says how to add it. A Python set in the settings
replaces all of this.
"""
import hashlib
import json
import os
import shutil
import subprocess
import sys
import threading
from collections.abc import Callable
from pathlib import Path

SETUP_TIMEOUT = 600


class EnvError(RuntimeError):
    pass


def find_uv() -> str:
    for path in (os.environ.get('RC_UV'), shutil.which('uv'), '~/.local/bin/uv', '~/.cargo/bin/uv'):
        if path and Path(path).expanduser().is_file():
            return str(Path(path).expanduser())
    return ''


def venv_python(venv: Path) -> Path:
    return venv / ('Scripts/python.exe' if os.name == 'nt' else 'bin/python')


class ProjectPython:
    def __init__(self, root: Path, spec_dir: Path, python: str = '', uv: str | None = None):
        self.root = root
        self.venv = root / '.venv'
        self.spec_dir = spec_dir
        self.override = python
        self.uv = find_uv() if uv is None else uv
        # One kernel spec per project, so two projects never share a Python.
        self.kernel = 'rc-' + hashlib.sha1(str(root.resolve()).encode()).hexdigest()[:12]
        self._lock = threading.Lock()
        self._checked = False

    @property
    def python(self) -> Path:
        return Path(self.override) if self.override else venv_python(self.venv)

    def needs_setup(self) -> bool:
        return not self.override and not self.python.exists()

    def ensure(self, step: Callable[[str], None] = lambda s: None) -> None:
        """Make the environment if it's missing, and write its kernel spec."""
        with self._lock:
            if self.needs_setup():
                step('making .venv for this project (uv venv, ipykernel)')
                self._create()
            elif not self._checked:
                self._check()
            self._checked = True
            self._write_spec()

    def _create(self) -> None:
        target = str(self.python)
        if self.uv:
            self._sh([self.uv, 'venv', '--seed', '--quiet', str(self.venv)])
            self._sh([self.uv, 'pip', 'install', '--quiet', '--python', target, 'ipykernel'])
        else:
            self._sh([sys.executable, '-m', 'venv', str(self.venv)])
            self._sh([target, '-m', 'pip', 'install', '--quiet', 'ipykernel'])

    def _check(self) -> None:
        if not self.python.exists():
            raise EnvError(f'Python not found: {self.python}')
        r = subprocess.run([str(self.python), '-c', 'import ipykernel'], capture_output=True, timeout=60,
                           stdin=subprocess.DEVNULL)
        if r.returncode:
            how = f'uv pip install --python {self.python} ipykernel' if self.uv else f'{self.python} -m pip install ipykernel'
            raise EnvError(f'{self.python} has no ipykernel, which running code needs. Add it with: {how}')

    def _write_spec(self) -> None:
        spec = {
            'argv': [str(self.python), '-m', 'ipykernel_launcher', '-f', '{connection_file}'],
            'display_name': f'Python ({self.root.name})',
            'language': 'python',
            'metadata': {'debugger': False},
        }
        folder = self.spec_dir / self.kernel
        folder.mkdir(parents=True, exist_ok=True)
        (folder / 'kernel.json').write_text(json.dumps(spec, indent=1))

    @staticmethod
    def _sh(cmd: list[str]) -> None:
        try:
            # stdin closed: on Windows a child that inherits the service's stdin pipe (through
            # uv run) can hang before it starts. Seen with a venv's python.exe launcher.
            r = subprocess.run(cmd, capture_output=True, text=True, timeout=SETUP_TIMEOUT, stdin=subprocess.DEVNULL)
        except (OSError, subprocess.TimeoutExpired) as e:
            raise EnvError(f'Python setup failed: {e}') from None
        if r.returncode:
            tail = '\n'.join((r.stderr or r.stdout).strip().splitlines()[-8:])
            raise EnvError(f'Python setup failed: {" ".join(cmd[:3])}\n{tail}')
