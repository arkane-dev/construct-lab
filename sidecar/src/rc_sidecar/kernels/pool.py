"""Jupyter kernels for the Code view.

One kernel per file, so state carries between runs the way it does in a notebook. Kernels use the
project's own Python. A run starts in the background. The app polls it, and each poll waits up to a
second for new output. Outputs use the nbformat shape.

Run and Session come from cyberpunk_shared, which the Zettelkasten uses too.
"""
import os
import threading
import time
from collections import OrderedDict
from pathlib import Path

from cyberpunk_shared.kernels import MAX_RUNS, KernelError, Run, Session
from jupyter_client.kernelspec import KernelSpecManager, NoSuchKernel
from jupyter_client.manager import KernelManager

from .env import EnvError, ProjectPython


class KernelPool:
    """Kernels for every open project. A session is keyed by project folder and file."""

    def __init__(self, spec_dir: Path, python: str = '', idle_minutes: float = 60):
        self.spec_dir = spec_dir
        self.python_override = python
        self.specs = KernelSpecManager()
        self.specs.kernel_dirs = [str(spec_dir), *self.specs.kernel_dirs]
        self.idle_s = idle_minutes * 60
        self.envs: dict[str, ProjectPython] = {}
        self.sessions: dict[tuple[str, str], Session] = {}
        self.runs: OrderedDict[str, Run] = OrderedDict()
        self._lock = threading.Lock()
        self._starting: dict[tuple[str, str], threading.Lock] = {}
        self._stop = threading.Event()
        threading.Thread(target=self._cull, daemon=True, name='kernel cull').start()

    def env(self, root: str) -> ProjectPython:
        with self._lock:
            if root not in self.envs:
                self.envs[root] = ProjectPython(Path(root), self.spec_dir, python=self.python_override)
            return self.envs[root]

    def run(self, root: str, path: str, code: str, environ: dict[str, str] | None = None) -> Run:
        env = self.env(root)
        run = Run(path=path, kernel=env.kernel, root=root)
        with self._lock:
            self.runs[run.id] = run
            while len(self.runs) > MAX_RUNS:
                self.runs.popitem(last=False)
        threading.Thread(target=self._start, args=(run, code, env, environ or {}), daemon=True,
                         name=f'run {run.id}').start()
        return run

    def get(self, run_id: str) -> Run | None:
        return self.runs.get(run_id)

    def interrupt(self, root: str, path: str = '') -> int:
        found = self._find(root, path)
        for s in found:
            s.km.interrupt_kernel()
        return len(found)

    def restart(self, root: str, path: str = '') -> int:
        found = self._find(root, path)
        for s in found:
            s.restart()
        return len(found)

    def shutdown(self, root: str | None = None, path: str = '') -> int:
        with self._lock:
            found = [s for key, s in self.sessions.items()
                     if root is None or (key[0] == root and path in ('', key[1]))]
            for key in [k for k, s in self.sessions.items() if s in found]:
                del self.sessions[key]
        for s in found:
            s.shutdown()
        return len(found)

    def close(self) -> None:
        self._stop.set()
        self.shutdown()

    def status(self, root: str) -> list[dict]:
        return [{'path': p, 'busy': s.busy} for (r, p), s in list(self.sessions.items()) if r == root]

    def _find(self, root: str, path: str) -> list[Session]:
        return [s for (r, p), s in list(self.sessions.items()) if r == root and path in ('', p)]

    def _start(self, run: Run, code: str, env: ProjectPython, environ: dict[str, str]) -> None:
        try:
            session = self._session(run, env, environ)
            self._update_environ(session, environ)
            session.execute(run, code)
        except (EnvError, KernelError, NoSuchKernel) as e:
            run.finish('error', str(e))
        except Exception as e:  # noqa: BLE001  the app shows the message
            run.finish('error', f'Could not run the code: {e}')

    @staticmethod
    def _update_environ(session: Session, environ: dict[str, str]) -> None:
        """A running kernel whose variables changed (the tracking server moved, say) gets the new ones.

        A silent execute: no output, no history, and the run's own code keeps its line numbers.
        """
        changed = {k: v for k, v in environ.items() if session.environ.get(k) != v}
        if not changed:
            return
        with session.lock:
            session.kc.execute(f'__import__("os").environ.update({changed!r})', silent=True, store_history=False)
            session.environ = {**session.environ, **changed}

    def _session(self, run: Run, env: ProjectPython, environ: dict[str, str] | None = None) -> Session:
        key = (run.root, run.path)
        with self._lock:
            if (s := self.sessions.get(key)) and not s.closed:
                return s
            gate = self._starting.setdefault(key, threading.Lock())
        with gate:  # a second run for the same file waits for the first kernel instead of starting another
            with self._lock:
                if (s := self.sessions.get(key)) and not s.closed:
                    return s
            env.ensure(lambda step: run.update(state='starting', step=step))
            run.update(state='starting', step='starting the kernel')
            km = KernelManager(kernel_name=run.kernel, kernel_spec_manager=self.specs)
            km.start_kernel(cwd=self._cwd(run.root, run.path), env={**os.environ, **(environ or {})})
            try:
                s = Session(run.path, run.kernel, km, self._forget)
            except Exception:
                km.shutdown_kernel(now=True)
                raise
            s.root = run.root
            s.environ = dict(environ or {})
            with self._lock:
                self.sessions[key] = s
            return s

    @staticmethod
    def _cwd(root: str, path: str) -> str:
        """Run code from the file's folder, so relative paths in it work."""
        base = Path(root)
        folder = (base / path).parent
        return str(folder if folder.is_dir() and folder.resolve().is_relative_to(base.resolve()) else base)

    def _forget(self, session: Session) -> None:
        key = (getattr(session, 'root', ''), session.path)
        with self._lock:
            if self.sessions.get(key) is session:
                del self.sessions[key]

    def _cull(self) -> None:
        while not self._stop.wait(60):
            now = time.monotonic()
            with self._lock:
                idle = [k for k, s in self.sessions.items() if not s.busy and now - s.last_used > self.idle_s]
                ended = [self.sessions.pop(k) for k in idle]
            for s in ended:
                s.shutdown()
