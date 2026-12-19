"""Sample size for a planned test: the n that reaches the target power at the smallest effect
of interest. Built on pingouin, which matches G*Power, with two additions:

- Rank tests (Mann-Whitney, Wilcoxon, Kruskal-Wallis, Spearman) use their parametric
  counterpart's n divided by the asymptotic relative efficiency for normal data, as G*Power's
  "A.R.E." method does: 3/pi for the Wilcoxon family, 9/pi^2 for Spearman.
- Linear regression (the R² F test) is solved from the noncentral F, as G*Power does.
"""
import math

import pingouin as pg
from scipy import stats

ARE_RANK = 3 / math.pi  # about 0.955
ARE_SPEARMAN = 9 / math.pi ** 2  # about 0.912

# kind: (how n is counted, the effect size it takes)
KINDS = {
    'ttest_one': ('total', 'd'), 'ttest_paired': ('pairs', 'd'), 'ttest_ind': ('per group', 'd'),
    'wilcoxon': ('pairs', 'd'), 'mwu': ('per group', 'd'),
    'anova': ('per group', 'eta2'), 'kruskal': ('per group', 'eta2'), 'rm_anova': ('total', 'eta2'),
    'corr': ('total', 'r'), 'spearman': ('total', 'r'), 'chi2': ('total', 'w'), 'linreg': ('total', 'f2'),
}


def _ttest(contrast, d, power, alpha, sided):
    return pg.power_ttest(d=d, power=power, alpha=alpha, contrast=contrast, alternative=sided)


def _linreg_power(n, f2, k, alpha):
    df1, df2 = k, n - k - 1
    if df2 < 1:
        return 0.0
    crit = stats.f.ppf(1 - alpha, df1, df2)
    return float(stats.ncf.sf(crit, df1, df2, f2 * n))


def _linreg_n(f2, k, power, alpha):
    n = k + 2
    while _linreg_power(n, f2, k, alpha) < power:
        n += 1
        if n > 10_000_000:
            raise ValueError('the effect is too small to reach that power')
    return n


def sample_size(kind: str, effect: float, power: float = 0.8, alpha: float = 0.05, sided: str = 'two-sided',
                k: int = 2, m: int = 2, corr: float = 0.5, dof: int = 1, predictors: int = 1) -> dict:
    """The smallest n with at least the given power. Returns n, what it counts, and a note."""
    if kind not in KINDS:
        raise ValueError(f'no power calculation for {kind}')
    if not 0 < alpha < 1 or not 0 < power < 1:
        raise ValueError('alpha and power must be between 0 and 1')
    if effect <= 0:
        raise ValueError('the effect size must be above 0')
    if sided not in ('two-sided', 'greater', 'less'):
        raise ValueError('sided must be two-sided, greater or less')
    # pingouin takes a negative d for "less"; the size is what matters here.
    d_sided = -effect if sided == 'less' else effect
    note = ''
    if kind in ('ttest_one', 'ttest_paired', 'wilcoxon'):
        n = _ttest('paired' if kind != 'ttest_one' else 'one-sample', d_sided, power, alpha, sided)
        if kind == 'wilcoxon':
            n, note = n / ARE_RANK, "The paired t-test's n divided by 0.955, the Wilcoxon test's efficiency for normal data."
    elif kind in ('ttest_ind', 'mwu'):
        n = _ttest('two-samples', d_sided, power, alpha, sided)
        if kind == 'mwu':
            n, note = n / ARE_RANK, "The t-test's n divided by 0.955, the Mann-Whitney test's efficiency for normal data."
    elif kind in ('anova', 'kruskal'):
        if k < 2:
            raise ValueError('an ANOVA needs at least 2 groups')
        n = pg.power_anova(eta_squared=effect, k=k, power=power, alpha=alpha)
        if kind == 'kruskal':
            n, note = n / ARE_RANK, "The ANOVA's n divided by 0.955, the Kruskal-Wallis test's efficiency for normal data."
        if sided != 'two-sided':
            note = (note + ' ').lstrip() + 'F tests have no direction: this is for the usual F test.'
    elif kind == 'rm_anova':
        if m < 2:
            raise ValueError('a repeated-measures ANOVA needs at least 2 measurements')
        n = pg.power_rm_anova(eta_squared=effect, m=m, power=power, alpha=alpha, corr=corr)
        note = f'Assumes a correlation of {corr:g} between measurements, and sphericity.'
    elif kind in ('corr', 'spearman'):
        if effect >= 1:
            raise ValueError('a correlation must be below 1')
        n = pg.power_corr(r=effect, power=power, alpha=alpha, alternative=sided)
        if kind == 'spearman':
            n, note = n / ARE_SPEARMAN, "Pearson's n divided by 0.912, Spearman's efficiency for normal data."
    elif kind == 'chi2':
        n = pg.power_chi2(dof=dof, w=effect, power=power, alpha=alpha)
        note = f'For {dof} degree{"s" if dof != 1 else ""} of freedom.'
    else:  # linreg
        n = _linreg_n(effect, predictors, power, alpha)
        note = f'The F test of R² with {predictors} predictor{"s" if predictors != 1 else ""}.'
    if n is None or not math.isfinite(n):
        raise ValueError("pingouin couldn't solve for n with these numbers")
    counts, measure = KINDS[kind]
    return {'n': math.ceil(n - 1e-9), 'counts': counts, 'effect': measure, 'power': power, 'alpha': alpha, 'note': note}
