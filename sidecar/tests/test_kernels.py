"""Kernels: real ipykernel processes, using the dev environment's Python."""
import shutil
import sys
import time
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from rc_sidecar.app import create_app
from rc_sidecar.kernels.env import ProjectPython
from cyberpunk_shared.kernels import CUT, MAX_STREAM, Run
from rc_sidecar.kernels.pool import KernelPool

pytest.importorskip('ipykernel')


def make_project(path: Path) -> str:
    (path / 'code').mkdir(parents=True)
    (path / 'research.toml').write_text('id = "t"\nname = "T"\n')
    return str(path.resolve())


@pytest.fixture
def root(tmp_path: Path) -> str:
    return make_project(tmp_path / 'proj')


@pytest.fixture
def pool(tmp_path: Path):
    p = KernelPool(tmp_path / 'specs', python=sys.executable)
    yield p
    p.close()


def done(run: Run, timeout: float = 60) -> dict:
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        state = run.wait(run.version, 1)
        if state['state'] in ('done', 'error', 'interrupted'):
            return state
    raise AssertionError(f'run still {run.state} after {timeout}s')


def text(state: dict) -> str:
    return ''.join(o.get('text', '') for o in state['outputs'])


def test_state_carries_between_runs(pool, root):
    assert done(pool.run(root, 'code/a.py', 'x = 1 + 1'))['state'] == 'done'
    state = done(pool.run(root, 'code/a.py', 'print(x * 21)'))
    assert state['state'] == 'done'
    assert text(state) == '42\n'
    assert state['execution_count'] == 2
    assert state['kernel'].startswith('rc-')


def test_each_file_and_project_has_its_own_kernel(pool, root, tmp_path):
    other = make_project(tmp_path / 'other')
    done(pool.run(root, 'code/a.py', 'x = 1'))
    assert done(pool.run(root, 'code/b.py', 'x'))['outputs'][-1]['ename'] == 'NameError'
    assert done(pool.run(other, 'code/a.py', 'x'))['outputs'][-1]['ename'] == 'NameError'
    assert {s['path'] for s in pool.status(root)} == {'code/a.py', 'code/b.py'}
    assert pool.env(root).kernel != pool.env(other).kernel


def test_results_and_plots_use_nbformat(pool, root):
    state = done(pool.run(root, 'a.py', '6 * 7'))
    assert state['outputs'] == [{'output_type': 'execute_result', 'data': {'text/plain': '42'},
                                 'metadata': {}, 'execution_count': 1}]
    pytest.importorskip('matplotlib')
    plot = 'import matplotlib.pyplot as plt\nplt.plot([1, 2, 3])\nplt.show()'
    state = done(pool.run(root, 'a.py', plot))
    images = [o for o in state['outputs'] if 'image/png' in o.get('data', {})]
    assert len(images) == 1 and images[0]['output_type'] == 'display_data'


def test_code_runs_from_the_file_folder(pool, root):
    state = done(pool.run(root, 'code/a.py', 'import os; print(os.getcwd())'))
    assert text(state).strip() == str(Path(root) / 'code')
    # A path that leaves the project runs from the project folder instead.
    state = done(pool.run(root, '../../x.py', 'import os; print(os.getcwd())'))
    assert text(state).strip() == root


def test_environment_reaches_the_kernel_and_follows_changes(pool, root):
    code = 'import os; print(os.environ.get("MLFLOW_TRACKING_URI"))'
    assert text(done(pool.run(root, 'a.py', code, {'MLFLOW_TRACKING_URI': 'http://127.0.0.1:1'}))) == 'http://127.0.0.1:1\n'
    # The same kernel, the server moved: the next run sees the new value.
    state = done(pool.run(root, 'a.py', code, {'MLFLOW_TRACKING_URI': 'http://127.0.0.1:2'}))
    assert text(state) == 'http://127.0.0.1:2\n'
    assert state['execution_count'] == 2  # the update ran silently, outside the history


def test_interrupt(pool, root):
    run = pool.run(root, 'a.py', 'import time\nprint("start", flush=True)\ntime.sleep(30)')
    end = time.monotonic() + 30
    while 'start' not in text(run.public()) and time.monotonic() < end:
        run.wait(run.version, 1)
    assert pool.interrupt(root, 'a.py') == 1
    assert done(run, 10)['state'] == 'interrupted'


def test_restart_clears_state(pool, root):
    done(pool.run(root, 'a.py', 'x = 1'))
    assert pool.restart(root, 'a.py') == 1
    assert done(pool.run(root, 'a.py', 'x'))['outputs'][-1]['ename'] == 'NameError'


def test_a_dead_kernel_is_replaced(pool, root):
    state = done(pool.run(root, 'a.py', 'import os; os._exit(1)'))
    assert state['state'] == 'error'
    assert 'kernel stopped' in state['error']
    assert done(pool.run(root, 'a.py', 'print("back")'))['state'] == 'done'


def test_a_venv_without_ipykernel_is_left_alone(tmp_path):
    root = Path(make_project(tmp_path / 'p'))
    venv_py = root / '.venv' / 'bin' / 'python'
    venv_py.parent.mkdir(parents=True)
    venv_py.symlink_to(shutil.which('python3') or '/usr/bin/python3')  # a Python with no ipykernel
    env = ProjectPython(root, tmp_path / 'specs', uv='')
    if not env.needs_setup():
        import subprocess
        if subprocess.run([str(venv_py), '-c', 'import ipykernel'], capture_output=True).returncode == 0:
            pytest.skip('the system Python has ipykernel')
        with pytest.raises(Exception, match='has no ipykernel'):
            env.ensure()


def msg(kind: str, **content) -> dict:
    return {'msg_type': kind, 'content': content}


def test_streams_merge_and_long_output_is_cut():
    run = Run(path='a.py', kernel='k')
    run.handle(msg('stream', name='stdout', text='a'))
    run.handle(msg('stream', name='stdout', text='b'))
    run.handle(msg('stream', name='stderr', text='c'))
    assert [o['text'] for o in run.outputs] == ['ab', 'c']
    run.handle(msg('stream', name='stderr', text='x' * (MAX_STREAM + 10)))
    assert run.outputs[-1]['text'].startswith(CUT)


TOKEN = 'test-token'
AUTH = {'Authorization': f'Bearer {TOKEN}'}


def test_run_routes(tmp_path, root):
    lib = tmp_path / 'lib'
    app = create_app(TOKEN, str(lib), index_on_start=False, kernel_python=sys.executable)
    with TestClient(app) as client:
        assert client.post('/kernels/run', json={'root': root, 'path': 'a.py', 'code': ' '}, headers=AUTH).status_code == 400
        assert client.post('/kernels/run', json={'root': str(tmp_path), 'path': 'a.py', 'code': '1'},
                           headers=AUTH).status_code == 400  # not a project
        assert client.get('/kernels/runs/nope', headers=AUTH).status_code == 404
        r = client.post('/kernels/run', json={'root': root, 'path': 'a.py', 'code': 'print("hi")'}, headers=AUTH)
        assert r.status_code == 202
        run = r.json()
        for _ in range(60):
            run = client.get(f'/kernels/runs/{run["id"]}?since={run["version"]}&wait=1', headers=AUTH).json()
            if run['state'] == 'done':
                break
        assert run['outputs'] == [{'output_type': 'stream', 'name': 'stdout', 'text': 'hi\n'}]
        st = client.get('/kernels/status', params={'root': root}, headers=AUTH).json()
        assert st['running'] == [{'path': 'a.py', 'busy': False}] and st['python'] == sys.executable
        assert client.post('/kernels/shutdown', json={'root': root}, headers=AUTH).json() == {'kernels': 1}
        assert client.get('/kernels/status', params={'root': root}, headers=AUTH).json()['running'] == []


@pytest.mark.live
@pytest.mark.skipif(not shutil.which('uv'), reason='needs uv')
def test_project_venv_is_made_on_first_run(tmp_path):
    root = make_project(tmp_path / 'p')
    p = KernelPool(tmp_path / 'specs')
    try:
        assert p.env(root).needs_setup()
        run = p.run(root, 'a.py', 'import sys; print(sys.prefix)')
        steps = set()
        end = time.monotonic() + 300
        while run.state not in ('done', 'error') and time.monotonic() < end:
            steps.add(run.wait(run.version, 1)['step'])
        assert run.state == 'done', run.error
        assert any('making .venv' in s for s in steps)
        assert text(run.public()).strip() == str(Path(root) / '.venv')
    finally:
        p.close()
