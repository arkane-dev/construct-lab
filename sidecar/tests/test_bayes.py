"""The ANOVA Bayes factors' integrators, checked against each other. R comparisons are in
test_conformance.py."""
import math
import time

import numpy as np
import pandas as pd

from rc_sidecar.stats import bayes
from rc_sidecar.stats import tests as T


def test_sampled_matches_grid():
    rng = np.random.default_rng(3)
    for n, eff in ((24, 0.0), (90, 1.2)):
        lv = {'a': rng.integers(0, 2, n), 'b': rng.integers(0, 3, n)}
        y = eff * lv['a'] + 0.4 * eff * (lv['b'] == 2) + rng.normal(size=n)
        X = [bayes.anova_columns(lv, t) for t in [('a',), ('b',), ('a', 'b')]]
        m = bayes._Model([(x, 0.5) for x in X], y)
        s, err = bayes._sampled(m)
        assert err < 0.01
        assert abs(s - bayes._grid(m)) < 3 * err + 1e-3


def test_covariate_columns_are_whitened():
    x = np.random.default_rng(1).normal(size=(40, 2)) @ np.array([[1, 0.6], [0, 2]])
    z = bayes.covariate_columns(x)
    assert np.allclose(z.mean(axis=0), 0) and np.allclose(z.T @ z, 40 * np.eye(2))


def _spec(**kw):
    return {'test': 'anova_factorial', 'outcome': 'y', 'predictors': list('abcd'), 'framework': 'both', **kw}


def test_four_factors_and_the_cap():
    rng = np.random.default_rng(2)
    df = pd.DataFrame({f: rng.integers(0, 2, 96).astype(str) for f in 'abcde'})
    df['y'] = (df.a == '1') * 0.8 + rng.normal(size=96)
    t = time.time()
    r = T.run(df, _spec())
    assert time.time() - t < 30
    m = r['metrics']
    assert m['bf10.a'] > 3 and 0 < m['bf10_error'] < 0.05 and math.isfinite(m['bf10'])
    r = T.run(df, _spec(predictors=list('abcde')))
    assert 'bf10' not in r['metrics'] and any('up to four factors' in w for w in r['warnings'])
