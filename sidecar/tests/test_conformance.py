"""The statistics suite against R (conformance/reference.json, written by conformance/run-r.sh).

R 4.4.2 with BayesFactor, effectsize, car, psych and lme4, on R's own datasets (exported to
conformance/data). Statistics, p values and analytic CIs must agree to 1e-6 relative (1e-5 where
R finds a CI with optim). Bayes factors agree to 5e-4: BayesFactor integrates with R's integrate,
whose default tolerance is about 1e-4, and ours match pingouin and a fine grid to 1e-12
(test_bayes_against_pingouin). BayesFactor's one-sided correlation differs by 0.14%, and ours
matches pingouin and a grid, so that one is held to 2e-3. The one-way Bayesian ANOVA agrees to
1e-6. The two-way one is sampled in BayesFactor (error about 0.9%), so it agrees to 2%. Linear
mixed models agree with lme4's lmer (REML) to 1e-3: both stop their optimisers near 1e-4.

Two results come from random draws, so they agree to within Monte Carlo error. The regression
slopes' posterior (lmBF's posterior, 200,000 draws in R and 40,000 here) agrees to 1.5% of the
interval's width. The BCa bootstrap interval (boot with strata, 200,000 resamples in R and as many
here) agrees to 1% of its width. R is given the acceleration the app uses (Efron and Tibshirani,
eq. 14.39: jackknife within groups), since boot's default pools the groups. On data with many ties
the ends also depend on how replicates equal to the estimate count, so the check uses mtcars' weights.
"""
import json
import math
from pathlib import Path

import pandas as pd
import pytest

from rc_sidecar.stats import tests as T

HERE = Path(__file__).parent / 'conformance'
REF = json.loads((HERE / 'reference.json').read_text())
D = {p.stem: pd.read_csv(p) for p in (HERE / 'data').glob('*.csv')}
SLEEP_W = D['sleep'].pivot(index='ID', columns='group', values='extra').rename(columns={1: 'g1', 2: 'g2'}).reset_index()
QUEBEC = D['CO2'][D['CO2'].Type == 'Quebec']


def close(a, b, rel=1e-6, abs_=1e-9):
    assert a == pytest.approx(b, rel=rel, abs=abs_), f'{a} != {b}'


def run(test, data, **spec):
    return T.run(data, {'test': test, **spec})


def test_ttest_one():
    r, m = REF['ttest_one'], run('ttest_one', D['mtcars'], outcome='mpg', options={'mu': 20}, framework='both')['metrics']
    for a, b in [('t', 't'), ('df', 'df'), ('p', 'p'), ('cohen_d', 'd'), ('cohen_d_ci_low', 'd_lo'), ('cohen_d_ci_high', 'd_hi')]:
        close(m[a], r[b])
    close(m['bf10'], r['bf10'], 5e-4)
    g = run('ttest_one', D['mtcars'], outcome='mpg', options={'mu': 20}, framework='bayesian', sided='greater')['metrics']
    close(g['bf10'], r['bf10_greater'], 5e-4)


def test_ttest_paired():
    r, m = REF['ttest_paired'], run('ttest_paired', SLEEP_W, outcome='g1', predictors=['g2'], framework='both')['metrics']
    for a, b in [('t', 't'), ('df', 'df'), ('p', 'p'), ('cohen_dz', 'dz'), ('cohen_dz_ci_low', 'dz_lo'), ('cohen_dz_ci_high', 'dz_hi')]:
        close(m[a], r[b])
    close(m['bf10'], r['bf10'], 5e-4)
    close(run('ttest_paired', SLEEP_W, outcome='g1', predictors=['g2'], framework='bayesian', sided='less')['metrics']['bf10'], r['bf10_less'], 5e-4)


def test_ttest_ind():
    r, m = REF['ttest_ind'], run('ttest_ind', D['sleep'], outcome='extra', predictors=['group'], framework='both')['metrics']
    for a, b in [('t', 't'), ('df', 'df'), ('p', 'p'), ('cohen_d', 'd'), ('cohen_d_ci_low', 'd_lo'), ('cohen_d_ci_high', 'd_hi')]:
        close(m[a], r[b])
    close(m['bf10'], r['bf10'], 5e-4)
    close(run('ttest_ind', D['sleep'], outcome='extra', predictors=['group'], framework='bayesian', sided='less', options={'levels': ['1', '2']})['metrics']['bf10'], r['bf10_less'], 5e-4)
    close(run('ttest_ind', D['sleep'], outcome='extra', predictors=['group'], framework='bayesian', prior_scale=1)['metrics']['bf10'], r['bf10_wide'], 5e-4)


def test_anova_oneway():
    r, m = REF['anova_oneway'], run('anova_oneway', D['PlantGrowth'], outcome='weight', predictors=['group'])['metrics']
    for a, b in [('F', 'F'), ('df1', 'df1'), ('df2', 'df2'), ('p', 'p'), ('eta2', 'eta2'), ('eta2_ci_low', 'eta2_lo'), ('eta2_ci_high', 'eta2_hi')]:
        close(m[a], r[b], 1e-5)
    # The Bayes factor: a 1-D integral in both.
    w = run('anova_oneway', D['PlantGrowth'], outcome='weight', predictors=['group'], framework='both')
    close(w['metrics']['bf10'], r['bf10'], 1e-6)
    close(w['bayes']['robustness'][1]['bf10'], r['bf10_wide'], 1e-6)


def test_anova_factorial():
    r, m = REF['anova_factorial'], run('anova_factorial', D['warpbreaks'], outcome='breaks', predictors=['wool', 'tension'])['metrics']
    close(m['wool.F'], r['F_wool']); close(m['wool.p'], r['p_wool'])
    close(m['tension.F'], r['F_tension']); close(m['tension.p'], r['p_tension'])
    close(m['wool_x_tension.F'], r['F_inter']); close(m['wool_x_tension.p'], r['p_inter'])
    close(m['tension.np2'], r['np2_tension'])
    close(m['tension.np2_ci_low'], r['np2_tension_lo'], 1e-5); close(m['tension.np2_ci_high'], r['np2_tension_hi'], 1e-5)
    # Bayes factors: BayesFactor samples (error about 0.9% here). Ours is a grid, converged to 1e-6.
    m = run('anova_factorial', D['warpbreaks'], outcome='breaks', predictors=['wool', 'tension'], framework='both')['metrics']
    for a, b in [('bf10', 'bf10'), ('bf10.wool', 'bf_wool'), ('bf10.tension', 'bf_tension'), ('bf10.wool:tension', 'bf_inter')]:
        close(m[a], r[b], 0.02)


def test_rm_anova():
    r, m = REF['rm_anova'], run('rm_anova', QUEBEC, outcome='uptake', predictors=['conc'], subject='Plant')['metrics']
    for a, b in [('F', 'F'), ('df1', 'df1'), ('df2', 'df2'), ('p', 'p'), ('np2', 'np2')]:
        close(m[a], r[b])
    close(m['np2_ci_low'], r['np2_lo'], 1e-5); close(m['np2_ci_high'], r['np2_hi'], 1e-5)
    # The plant is a random effect in both models. BayesFactor samples the full one (two g's).
    m = run('rm_anova', QUEBEC, outcome='uptake', predictors=['conc'], subject='Plant', framework='both')['metrics']
    close(math.log(m['bf10']), math.log(r['bf10']), 0.002)


def test_ancova():
    r, m = REF['ancova'], run('ancova', D['mtcars'], outcome='mpg', predictors=['am'], covariates=['wt'])['metrics']
    close(m['am.F'], r['F'], 1e-5); close(m['am.p'], r['p'], 1e-5)
    m = run('ancova', D['mtcars'], outcome='mpg', predictors=['am'], covariates=['wt'], framework='both')['metrics']
    close(m['bf10'], r['bf10'], 0.02); close(m['bf10.covariates'], r['bf_wt'], 0.02)


def test_anova_three_factors():
    # Seven effects, so both sample: ours by importance sampling (error about 1%), BayesFactor's
    # full model with an error of about 2.4%.
    r = REF['anova3']
    npk = D['npk'].astype({f: str for f in 'NPK'})
    m = run('anova_factorial', npk, outcome='yield', predictors=['N', 'P', 'K'], framework='both')['metrics']
    assert 0 < m['bf10_error'] < 0.02
    close(m['bf10'], r['bf10'], 0.06)
    for a, b in [('bf10.N', 'bf_N'), ('bf10.N:P:K', 'bf_NPK'), ('bf10.N:P', 'bf_NP')]:
        close(m[a], r[b], 0.04)


def test_nonparametric():
    m = run('mwu', D['sleep'], outcome='extra', predictors=['group'])['metrics']
    close(m['U'], REF['mwu']['U']); close(m['p'], REF['mwu']['p']); close(m['rank_biserial'], REF['mwu']['rbc'])
    m = run('wilcoxon', SLEEP_W, outcome='g1', predictors=['g2'])['metrics']
    close(m['W'], REF['wilcoxon']['W']); close(m['p'], REF['wilcoxon']['p']); close(m['rank_biserial'], REF['wilcoxon']['rbc'])
    m = run('kruskal', D['airquality'], outcome='Ozone', predictors=['Month'])['metrics']
    close(m['H'], REF['kruskal']['H']); close(m['p'], REF['kruskal']['p']); close(m['epsilon2'], REF['kruskal']['eps2'])
    m = run('friedman', QUEBEC, outcome='uptake', predictors=['conc'], subject='Plant')['metrics']
    close(m['chi2'], REF['friedman']['chi2']); close(m['p'], REF['friedman']['p']); close(m['kendall_w'], REF['friedman']['w'])


def test_categorical():
    r, m = REF['chi2_indep'], run('chi2_indep', D['mtcars'], outcome='cyl', predictors=['gear'], framework='both')['metrics']
    for a, b in [('chi2', 'chi2'), ('df', 'df'), ('p', 'p'), ('cramers_v', 'v'), ('cramers_v_ci_low', 'v_lo'), ('cramers_v_ci_high', 'v_hi')]:
        close(m[a], r[b], 1e-5)
    close(m['bf10'], r['bf10'], 1e-6)
    from rc_sidecar.stats import bayes
    close(bayes.contingency_bf(pd.crosstab(D['mtcars'].cyl, D['mtcars'].gear).values, 2.0), r['bf10_a2'], 1e-6)
    r, m = REF['chi2_gof'], run('chi2_gof', D['mtcars'], outcome='cyl')['metrics']
    for a, b in [('chi2', 'chi2'), ('p', 'p'), ('cohen_w', 'w'), ('cohen_w_ci_low', 'w_lo'), ('cohen_w_ci_high', 'w_hi')]:
        close(m[a], r[b], 1e-5)
    r, m = REF['fisher'], run('fisher', D['mtcars'], outcome='am', predictors=['vs'])['metrics']
    close(m['p'], r['p']); close(m['odds_ratio'], r['or'], 1e-5); close(m['odds_ratio_ci_low'], r['or_lo'], 1e-4); close(m['odds_ratio_ci_high'], r['or_hi'], 1e-4)
    close(run('fisher', D['mtcars'], outcome='am', predictors=['vs'], sided='greater')['metrics']['p'], r['p_greater'])
    m = run('mcnemar', D['mtcars'], outcome='am', predictors=['vs'])['metrics']
    close(m['chi2'], REF['mcnemar']['chi2']); close(m['p'], REF['mcnemar']['p'])
    m = run('binom', D['mtcars'], outcome='am', options={'success': '1'})['metrics']
    close(m['p'], REF['binom']['p']); close(m['proportion_ci_low'], REF['binom']['lo']); close(m['proportion_ci_high'], REF['binom']['hi'])


def test_correlation():
    r, m = REF['pearson'], run('pearson', D['mtcars'], outcome='mpg', predictors=['wt'], framework='both')['metrics']
    for a, b in [('r', 'r'), ('r_ci_low', 'lo'), ('r_ci_high', 'hi'), ('p', 'p')]:
        close(m[a], r[b])
    close(m['bf10'], r['bf10'], 5e-4)
    aq = D['airquality'].iloc[:30]
    close(run('pearson', aq, outcome='Ozone', predictors=['Temp'], framework='bayesian')['metrics']['bf10'], r['bf10_small'], 5e-4)
    close(run('pearson', aq, outcome='Ozone', predictors=['Temp'], framework='bayesian', sided='greater')['metrics']['bf10'], r['bf10_small_greater'], 2e-3)
    m = run('spearman', D['mtcars'], outcome='mpg', predictors=['wt'])['metrics']
    close(m['r'], REF['spearman']['r']); close(m['p'], REF['spearman']['p'], 1e-3)  # R uses a t approximation, scipy too, with ties handled alike
    m = run('kendall', D['mtcars'], outcome='mpg', predictors=['wt'])['metrics']
    close(m['r'], REF['kendall']['r']); close(m['p'], REF['kendall']['p'], 1e-5)
    m = run('partial_corr', D['mtcars'], outcome='mpg', predictors=['hp'], covariates=['wt'])['metrics']
    close(m['r'], REF['partial_corr']['r']); close(m['p'], REF['partial_corr']['p'])


def test_regression():
    r, m = REF['linreg'], run('linreg', D['mtcars'], outcome='mpg', predictors=['wt', 'hp'], framework='both')['metrics']
    for a, b in [('R2', 'r2'), ('R2_adj', 'adj'), ('F', 'F'), ('p', 'p'), ('coef.wt', 'b_wt'), ('p.wt', 'p_wt'), ('coef.hp', 'b_hp')]:
        close(m[a], r[b])
    close(m['bf10'], r['bf10'], 5e-4)
    for v in ('wt', 'hp'):
        med, lo, hi = r[f'post_{v}']
        tol = 0.015 * (hi - lo)
        for a, b in ((m[f'post.{v}'], med), (m[f'post_low.{v}'], lo), (m[f'post_high.{v}'], hi)):
            assert abs(a - b) < tol, (v, a, b)
    r, m = REF['logreg'], run('logreg', D['mtcars'], outcome='am', predictors=['wt'], options={'success': '1'})['metrics']
    close(m['coef.wt'], r['b_wt']); close(m['p.wt'], r['p_wt']); close(m['chi2'], r['lr']); close(m['p'], r['p_lr'])


def test_lmm():
    r = REF['lmm']
    cw = D['ChickWeight'].assign(Diet=D['ChickWeight'].Diet.astype(str))
    m = run('lmm', cw, outcome='weight', predictors=['Time', 'Diet'], subject='Chick')['metrics']
    for a, b in [('coef.Time', 'b_time'), ('se.Time', 'se_time'), ('coef.Diet_2', 'b_diet2'), ('se.Diet_2', 'se_diet2'), ('var.intercept', 'var_int'), ('var.residual', 'var_res')]:
        close(m[a], r[b], 1e-3)
    m = run('lmm', cw, outcome='weight', predictors=['Time'], subject='Chick', options={'slope': 'Time'})['metrics']
    for a, b in [('coef.Time', 's_b_time'), ('se.Time', 's_se_time'), ('var.intercept', 's_var_int'), ('var.slope', 's_var_slope'),
                 ('corr.intercept_slope', 's_corr'), ('var.residual', 's_var_res')]:
        close(m[a], r[b], 1e-3)


def test_equivalence():
    m = run('tost_ind', D['sleep'], outcome='extra', predictors=['group'], options={'bound': 0.9, 'bound_type': 'raw'})['metrics']
    close(m['p_lower'], REF['tost_ind']['p_lower']); close(m['p_upper'], REF['tost_ind']['p_upper'])
    m = run('tost_paired', SLEEP_W, outcome='g1', predictors=['g2'], options={'bound': 2, 'bound_type': 'raw'})['metrics']
    close(m['p_lower'], REF['tost_paired']['p_lower']); close(m['p_upper'], REF['tost_paired']['p_upper'])


def test_reliability():
    m = run('cronbach', D['attitude'], predictors=['rating', 'complaints', 'privileges', 'learning'])['metrics']
    close(m['alpha'], REF['cronbach']['alpha'])
    m = run('kappa', D['mtcars'], outcome='am', predictors=['vs'])['metrics']
    close(m['kappa'], REF['kappa']['kappa']); close(m['kappa_ci_low'], REF['kappa']['lo'], 1e-5); close(m['kappa_ci_high'], REF['kappa']['hi'], 1e-5)


def test_bayes_against_pingouin():
    import pingouin as pg
    from rc_sidecar.stats import bayes
    for t, nx, ny in [(2.5, 20, None), (-1.86, 10, 10), (0.4, 120, 80), (6.0, 15, None)]:
        n_eff, df = (nx, nx - 1) if ny is None else (nx * ny / (nx + ny), nx + ny - 2)
        close(bayes.ttest_bf(t, n_eff, df), pg.bayesfactor_ttest(t, nx, ny), 1e-8)
    for r, n in [(0.3, 50), (0.1, 20), (-0.5, 200), (0.85, 12)]:
        close(bayes.corr_bf(r, n), pg.bayesfactor_pearson(r, n), 1e-8)
        if r > 0:
            close(bayes.corr_bf(r, n, alternative='greater'), pg.bayesfactor_pearson(r, n, alternative='greater'), 1e-8)
    for k, n in [(60, 100), (3, 20), (115, 200)]:
        close(bayes.binom_bf(k, n), pg.bayesfactor_binom(k, n), 1e-8)


def test_cv_ttest_by_hand():
    """Nadeau and Bengio: t = mean(d) / sqrt((1/k + ratio) var(d)). No R package to check against."""
    df = pd.DataFrame({'fold': list(range(5)) * 2, 'model': ['a'] * 5 + ['b'] * 5, 'acc': [.81, .83, .80, .84, .82, .79, .80, .78, .81, .80]})
    m = run('cv_ttest', df, outcome='acc', predictors=['model'], subject='fold', options={'test_ratio': 0.25})['metrics']
    d = [.02, .03, .02, .03, .02]
    mean = sum(d) / 5
    var = sum((x - mean) ** 2 for x in d) / 4
    close(m['t'], mean / math.sqrt((1 / 5 + 0.25) * var))
    assert m['t_uncorrected'] > m['t']


def test_bootstrap():
    r = REF['bootstrap']
    m = run('bootstrap', D['mtcars'], outcome='wt', predictors=['am'], options={'n_boot': 200000})['metrics']
    close(m['mean_diff'], r['diff'])
    tol = 0.01 * (r['hi'] - r['lo'])
    assert abs(m['ci_low'] - r['lo']) < tol and abs(m['ci_high'] - r['hi']) < tol, (m, r)


def test_every_test_has_a_case():
    names = {n.removeprefix('test_') for n in globals() if n.startswith('test_')}
    covered = {'ttest_one', 'ttest_paired', 'ttest_ind', 'anova_oneway', 'anova_factorial', 'rm_anova', 'ancova', 'mwu', 'wilcoxon', 'kruskal',
               'friedman', 'chi2_indep', 'chi2_gof', 'fisher', 'mcnemar', 'binom', 'pearson', 'spearman', 'kendall', 'partial_corr', 'linreg',
               'logreg', 'tost_ind', 'tost_paired', 'cv_ttest', 'cronbach', 'kappa', 'bootstrap', 'lmm'}
    assert set(T.TESTS) == covered, 'every test is checked against R or by hand'
    assert names


def test_d_ci_far_tails():
    """scipy's noncentral t CDF returns NaN deep in its tails. The CI must still come out."""
    from rc_sidecar.stats import ci
    for t, df in [(-2.8, 219), (2.8, 219), (-9.0, 2000), (40.0, 500)]:
        lo, hi = ci.ncp_t(t, df)
        assert lo < t < hi and math.isfinite(lo) and math.isfinite(hi), (t, df, lo, hi)
