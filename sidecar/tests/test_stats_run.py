"""The /stats/run route: a dataset recipe and a spec in, formatted results out."""
from pathlib import Path

from fastapi.testclient import TestClient

from rc_sidecar.app import create_app

SLEEP = str(Path(__file__).parent / 'conformance' / 'data' / 'sleep.csv')


def client(tmp_path):
    return TestClient(create_app('t', str(tmp_path / 'lib'), index_on_start=False), headers={'Authorization': 'Bearer t'})


def test_run_route(tmp_path):
    c = client(tmp_path)
    q = {'path': SLEEP, 'variables': [], 'steps': [{'kind': 'filter', 'expr': 'ID != 10'}],
         'spec': {'test': 'ttest_ind', 'outcome': 'extra', 'predictors': ['group'], 'framework': 'both'}}
    r = c.post('/stats/run', json=q).json()
    assert r['rows'] == {'read': 20, 'after_steps': 18} and r['n'] == 18
    assert r['key']['effect'] == "Cohen's d" and r['bayes']['bf10'] > 0 and r['bayes']['robustness']
    assert 't(' in r['text'] and '| M diff |' in r['markdown'] and r'\begin{tabular}' in r['latex']
    assert {'t', 'p', 'cohen_d', 'bf10'} <= set(r['metrics'])
    assert [a['name'] for a in r['assumptions']][-1].startswith('Equal variances')


def test_run_refuses(tmp_path):
    c = client(tmp_path)
    base = {'path': SLEEP}
    r = c.post('/stats/run', json={**base, 'spec': {'test': 'ttest_ind', 'outcome': 'extra', 'predictors': ['nope']}})
    assert r.status_code == 400 and 'no variable called nope' in r.json()['detail']
    r = c.post('/stats/run', json={**base, 'spec': {'test': 'magic'}})
    assert r.status_code == 400 and 'unknown test' in r.json()['detail']
    r = c.post('/stats/run', json={**base, 'steps': [{'kind': 'filter', 'expr': 'nope > 1'}], 'spec': {'test': 'ttest_one', 'outcome': 'extra'}})
    assert r.status_code == 400 and 'step 1' in r.json()['detail']
    r = c.post('/stats/run', json={**base, 'spec': {'test': 'anova_oneway', 'outcome': 'group', 'predictors': ['ID']}})
    assert r.status_code == 200  # group is numeric, so it runs; a string outcome would be refused
    r = c.post('/stats/run', json={**base, 'spec': {'test': 'ttest_ind', 'outcome': 'extra', 'predictors': ['ID']}})
    assert r.status_code == 400 and 'Pick the two groups' in r.json()['detail']
