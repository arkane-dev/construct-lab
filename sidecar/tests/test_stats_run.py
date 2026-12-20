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


def test_one_sided_needs_group_order():
    """One-sided tests on two groups need the order stated. Alphabetical order would silently pick a direction."""
    import pandas as pd
    import pytest
    from rc_sidecar.stats import tests
    df = pd.DataFrame({'y': [1.0, 2, 3, 4, 5, 6, 7, 8], 'g': ['b'] * 4 + ['a'] * 4})
    with pytest.raises(tests.SpecError, match='in order'):
        tests.run(df, {'test': 'ttest_ind', 'outcome': 'y', 'predictors': ['g'], 'sided': 'greater'})
    r = tests.run(df, {'test': 'ttest_ind', 'outcome': 'y', 'predictors': ['g'], 'sided': 'greater', 'framework': 'both',
                       'options': {'levels': ['a', 'b']}})
    assert r['key']['p'] < 0.01 and r['bayes']['bf10'] > 3
    # Data far on the wrong side of a one-sided prior: the posterior still comes out.
    r = tests.run(df, {'test': 'ttest_ind', 'outcome': 'y', 'predictors': ['g'], 'sided': 'less', 'framework': 'both',
                       'options': {'levels': ['a', 'b']}})
    post = r['bayes']['posterior']
    assert post['median'] == post['median'] and post['ci'][0] <= post['median'] <= post['ci'][1]


def test_group_sizes():
    import pandas as pd
    from rc_sidecar.stats import tests
    df = pd.DataFrame({'y': [1.0, 2, 3, 4, 5, None, 7], 'g': ['a', 'a', 'a', 'b', 'b', 'b', 'c']})
    r = tests.run(df, {'test': 'ttest_ind', 'outcome': 'y', 'predictors': ['g'], 'options': {'levels': ['a', 'b']}})
    assert r['group_n'] == {'a': 3, 'b': 2}
    assert 'group_n' not in tests.run(df.dropna(), {'test': 'ttest_one', 'outcome': 'y'})


def test_tex_writes_symbols_as_commands():
    from rc_sidecar.stats.apa import _tex
    out = _tex('BF₁₀ = 3.2, η² = .04, χ²(1) = 5, ω², ε, κ, ρ, τ, d ≥ 0.2, ≤, ±, ×, ∞, −0.3, Mₛ, 95% CI, a_b')
    assert all(ord(c) < 128 for c in out), out
    assert r'BF\textsubscript{10}' in out and r'\ensuremath{\eta}\textsuperscript{2}' in out and r'95\% CI' in out


def test_factor_with_one_level():
    import pandas as pd
    import pytest
    from rc_sidecar.stats import tests as T
    df = pd.DataFrame({'y': [1.0, 2, 3, 4, 5, 6], 'a': list('xxyyxy'), 'b': ['k'] * 6})
    with pytest.raises(T.SpecError, match='b has one value'):
        T.run(df, {'test': 'anova_factorial', 'outcome': 'y', 'predictors': ['a', 'b']})
    df['b'] = df['a']
    with pytest.raises(T.SpecError, match='2 combinations of the factors have no rows'):
        T.run(df, {'test': 'anova_factorial', 'outcome': 'y', 'predictors': ['a', 'b']})
