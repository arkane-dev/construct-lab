"""Spike runner: run a command in a project and record everything needed to run it again.

    python runner.py run <project> -- <command...>
    python runner.py rerun <project> <run_id>

Records: git commit (refuses a dirty tree), DVC data hashes, the command, the Python
environment (a hash of `uv pip freeze` and the full list), Python version, GPU, host.
The user's code logs params and metrics with the normal mlflow API: the runner starts the
run and passes MLFLOW_RUN_ID, so their `mlflow.start_run()` attaches to it.
"""
import hashlib
import json
import os
import platform
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

import mlflow
import yaml


def sh(*cmd, cwd=None, check=True):
    return subprocess.run(cmd, cwd=cwd, check=check, capture_output=True, text=True).stdout.strip()


def tracking(project: Path):
    mlflow.set_tracking_uri(f'sqlite:///{project / "runs" / "mlflow.db"}')
    return f'sqlite:///{project / "runs" / "mlflow.db"}'


def data_hashes(project: Path) -> dict:
    out = {}
    for f in sorted(project.rglob('*.dvc')):
        if not f.is_file() or '.dvc' in f.relative_to(project).parts[:-1]:
            continue
        for o in yaml.safe_load(f.read_text()).get('outs', []):
            out[str(f.relative_to(project).with_suffix(''))] = o['md5']
    return out


def env_record() -> dict:
    freeze = sh('uv', 'pip', 'freeze', '--python', sys.executable)
    gpu = shutil.which('nvidia-smi') and sh('nvidia-smi', '--query-gpu=name', '--format=csv,noheader', check=False)
    return {'env_hash': hashlib.sha256(freeze.encode()).hexdigest()[:16], 'freeze': freeze,
            'python': platform.python_version(), 'gpu': gpu or '', 'host': platform.node()}


def run(project: Path, cmd: list[str], rerun_of: str | None = None, workdir: Path | None = None) -> str:
    project = project.resolve()
    work = workdir or project
    if sh('git', 'status', '--porcelain', '--', 'code', '*.dvc', cwd=work):
        sys.exit('code or data pointers have uncommitted changes: commit them first')
    if sh('dvc', 'status', '-q', cwd=work, check=False):
        sys.exit('data does not match its .dvc files: run dvc add or dvc checkout')
    uri = tracking(project)
    env = env_record()
    mlflow.set_experiment('default')
    tags = {'rc.commit': sh('git', 'rev-parse', 'HEAD', cwd=work), 'rc.command': json.dumps(cmd),
            'rc.data': json.dumps(data_hashes(work)), 'rc.env_hash': env['env_hash'],
            'rc.python': env['python'], 'rc.gpu': env['gpu'], 'rc.host': env['host'], 'rc.backend': 'local'}
    if rerun_of:
        tags['rc.rerun_of'] = rerun_of
    with mlflow.start_run(tags=tags) as r:
        mlflow.log_text(env['freeze'], 'env/requirements.txt')
        t = time.time()
        p = subprocess.run(cmd, cwd=work, capture_output=True, text=True,
                           env={**os.environ, 'MLFLOW_TRACKING_URI': uri, 'MLFLOW_RUN_ID': r.info.run_id})
        mlflow.log_text(p.stdout + p.stderr, 'logs/output.txt')
        mlflow.log_metric('rc.seconds', time.time() - t)
        if (work / 'outputs').exists():
            mlflow.log_artifacts(str(work / 'outputs'), 'outputs')
        mlflow.set_tag('rc.exit', str(p.returncode))
        return r.info.run_id


def rerun(project: Path, run_id: str) -> str:
    """Run again from the record: a clean worktree at the commit, data checked out by DVC."""
    project = project.resolve()
    tracking(project)
    tags = mlflow.get_run(run_id).data.tags
    tmp = Path(tempfile.mkdtemp(prefix='rc-rerun-'))
    sh('git', 'worktree', 'add', '--detach', str(tmp), tags['rc.commit'], cwd=project)
    try:
        # Share the project's DVC cache, so the data comes from there with no copy.
        sh('dvc', 'config', '--local', 'cache.dir', str(project / '.dvc' / 'cache'), cwd=tmp)
        sh('dvc', 'checkout', cwd=tmp)
        got = data_hashes(tmp)
        want = json.loads(tags['rc.data'])
        assert got == want, f'data mismatch {got} != {want}'
        if env_record()['env_hash'] != tags['rc.env_hash']:
            print('warning: the Python environment differs from the original run')
        return run(project, json.loads(tags['rc.command']), rerun_of=run_id, workdir=tmp)
    finally:
        sh('git', 'worktree', 'remove', '--force', str(tmp), cwd=project)


if __name__ == '__main__':
    if sys.argv[1] == 'run':
        print(run(Path(sys.argv[2]), sys.argv[sys.argv.index('--') + 1:]))
    else:
        print(rerun(Path(sys.argv[2]), sys.argv[3]))
