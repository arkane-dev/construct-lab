"""Confidence intervals for effect sizes, by inverting noncentral distributions.

The same method as R's effectsize package: find the noncentrality parameters whose distributions
put the observed statistic at the 2.5% and 97.5% points, then convert them to the effect size.
"""
import math

from scipy import optimize, stats


def _root(f, lo, hi):
    """A root of f between lo and hi, widening hi until the sign changes."""
    flo = f(lo)
    for _ in range(60):
        if flo * f(hi) <= 0:
            return optimize.brentq(f, lo, hi, xtol=1e-10)
        hi = lo + (hi - lo) * 2 if hi > lo else lo - (lo - hi) * 2
    return float('nan')


def _nct_cdf(t, df, ncp):
    """scipy's noncentral t CDF, with its far tails (where it can return NaN) set to their limits."""
    v = stats.nct.cdf(t, df, ncp)
    if not math.isfinite(v):
        return 1.0 if ncp < t else 0.0
    return v


def ncp_t(t: float, df: float, conf: float = 0.95) -> tuple[float, float]:
    """Interval for the noncentrality parameter of a t statistic."""
    a = (1 - conf) / 2
    lo = _root(lambda n: _nct_cdf(t, df, n) - (1 - a), t, t - 10)
    hi = _root(lambda n: _nct_cdf(t, df, n) - a, t, t + 10)
    return lo, hi


def ncp_f(f: float, df1: float, df2: float, conf: float = 0.95) -> tuple[float, float]:
    """Interval for the noncentrality parameter (lambda) of an F statistic. Bounded below by 0."""
    a = (1 - conf) / 2

    def at(q):
        if stats.f.cdf(f, df1, df2) <= q:  # even lambda = 0 puts f below q
            return 0.0
        return _root(lambda lam: stats.ncf.cdf(f, df1, df2, lam) - q, 0.0, max(10.0, f * df1 * 2))
    return at(1 - a), at(a)


def ncp_chi2(x2: float, df: float, conf: float = 0.95) -> tuple[float, float]:
    """Interval for the noncentrality parameter of a chi-square statistic. Bounded below by 0."""
    a = (1 - conf) / 2

    def at(q):
        if stats.chi2.cdf(x2, df) <= q:
            return 0.0
        return _root(lambda lam: stats.ncx2.cdf(x2, df, lam) - q, 0.0, max(10.0, x2 * 2))
    return at(1 - a), at(a)


def d_ci(t: float, df: float, factor: float, conf: float = 0.95) -> tuple[float, float]:
    """Cohen's d interval: the t ncp interval times factor (sqrt(1/n1 + 1/n2), or 1/sqrt(n))."""
    lo, hi = ncp_t(t, df, conf)
    return lo * factor, hi * factor


def eta2_ci(f: float, df1: float, df2: float, conf: float = 0.95) -> tuple[float, float]:
    """Partial eta squared interval, as effectsize::F_to_eta2 converts lambda: lambda / (lambda + df2)."""
    lo, hi = ncp_f(f, df1, df2, conf)
    return lo / (lo + df2), hi / (hi + df2)


def v_ci(x2: float, df: float, n: int, k: int, conf: float = 0.95) -> tuple[float, float]:
    """Cramér's V interval (k = the smaller of rows and columns), as effectsize converts the ncp."""
    lo, hi = ncp_chi2(x2, df, conf)
    return math.sqrt(lo / (n * (k - 1))), min(1.0, math.sqrt(hi / (n * (k - 1))))


def w_ci(x2: float, df: float, n: int, conf: float = 0.95) -> tuple[float, float]:
    """Cohen's w interval."""
    lo, hi = ncp_chi2(x2, df, conf)
    return math.sqrt(lo / n), math.sqrt(hi / n)


def r_ci(r: float, n: int, conf: float = 0.95, se_scale: float = 1.0) -> tuple[float, float]:
    """Correlation interval through Fisher's z."""
    if n <= 3 or abs(r) >= 1:
        return float('nan'), float('nan')
    z = math.atanh(r)
    se = se_scale / math.sqrt(n - 3)
    q = stats.norm.ppf(1 - (1 - conf) / 2)
    return math.tanh(z - q * se), math.tanh(z + q * se)
