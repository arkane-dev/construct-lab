"""Sample sizes against G*Power 3.1, and R's pwr package for correlation (both use Fisher's z
there; G*Power's exact bivariate model can come out one lower)."""
import pytest

from rc_sidecar.stats.power import sample_size


@pytest.mark.parametrize('args, n', [
    # t-tests: d = 0.5 two-sided gives 64 per group; d = 0.3 one-sided gives 139.
    (dict(kind='ttest_ind', effect=0.5), 64),
    (dict(kind='ttest_ind', effect=0.3, sided='greater'), 139),
    (dict(kind='ttest_ind', effect=0.3, sided='less'), 139),
    (dict(kind='ttest_paired', effect=0.5), 34),
    (dict(kind='ttest_one', effect=0.5, power=0.95), 54),
    # One-way ANOVA, f = 0.25 (eta² = 0.0588), 3 groups: 159 in all, 53 per group.
    (dict(kind='anova', effect=0.25 ** 2 / (1 + 0.25 ** 2), k=3), 53),
    # Correlation r = 0.3, two-sided: pwr.r.test gives n = 84.07, so 85.
    (dict(kind='corr', effect=0.3), 85),
    # Chi-square w = 0.3, df = 1: 88.
    (dict(kind='chi2', effect=0.3, dof=1), 88),
    # Linear regression, f² = 0.15, 3 predictors: 77.
    (dict(kind='linreg', effect=0.15, predictors=3), 77),
])
def test_matches_gpower(args, n):
    assert sample_size(**args)['n'] == n


def test_rank_tests_need_more():
    t = sample_size('ttest_ind', 0.5)['n']
    u = sample_size('mwu', 0.5)
    assert u['n'] == 67 and u['n'] > t and '0.955' in u['note']
    assert sample_size('spearman', 0.3)['n'] == 93


@pytest.mark.parametrize('args', [
    dict(kind='logreg', effect=0.5), dict(kind='ttest_ind', effect=0), dict(kind='ttest_ind', effect=0.5, alpha=1.5),
    dict(kind='corr', effect=1.2), dict(kind='anova', effect=0.06, k=1),
])
def test_refuses_bad_input(args):
    with pytest.raises(ValueError):
        sample_size(**args)


def test_route(tmp_path):
    from fastapi.testclient import TestClient
    from rc_sidecar.app import create_app
    client = TestClient(create_app('t', str(tmp_path), index_on_start=False), headers={'Authorization': 'Bearer t'})
    r = client.post('/stats/power', json={'kind': 'ttest_ind', 'effect': 0.5})
    assert r.status_code == 200 and r.json()['n'] == 64 and r.json()['counts'] == 'per group'
    assert client.post('/stats/power', json={'kind': 'nope', 'effect': 0.5}).status_code == 400
