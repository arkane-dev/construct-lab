"""Bayes factors, posteriors and prior robustness, written to match R's BayesFactor and JASP.

- t-tests: the JZS prior, a Cauchy on the standardised effect delta with scale r (0.707 by
  default). The t statistic's likelihood depends only on delta, so BF10 and delta's posterior are
  one-dimensional integrals: noncentral t density times the prior.
- Correlation: a stretched beta prior on rho with width kappa (1 is uniform, JASP's default), and
  the exact likelihood of r.
- Binomial: a beta(a, b) prior on the proportion. Everything is closed form.
- Contingency tables: Gunel and Dickey's Dirichlet priors, joint multinomial sampling.
- Linear regression: Zellner-Siow's g prior, as BayesFactor's linearReg.R2stat.
"""
import math

import numpy as np
from scipy import integrate, special, stats

T_SCALES = [('medium', 0.707), ('wide', 1.0), ('ultrawide', 1.414)]
REG_SCALES = [('medium', math.sqrt(2) / 4), ('wide', 0.5), ('ultrawide', math.sqrt(2) / 2)]
R_KAPPAS = [('narrow', 0.5), ('default', 1.0), ('wide', 2.0)]


def _side(alternative: str):
    return {'two-sided': (-np.inf, np.inf), 'greater': (0.0, np.inf), 'less': (-np.inf, 0.0)}[alternative]


def _summ(grid, dens) -> dict:
    """Posterior median and 95% central credible interval from a density on a grid."""
    dens = np.nan_to_num(np.asarray(dens, dtype=float), nan=0.0, posinf=0.0)
    cdf = integrate.cumulative_trapezoid(dens, grid, initial=0)
    if not cdf[-1] > 0:
        return {'median': float('nan'), 'ci': [float('nan'), float('nan')]}
    cdf /= cdf[-1]
    q = lambda x: float(np.interp(x, cdf, grid))
    return {'median': q(0.5), 'ci': [q(0.025), q(0.975)]}


# ---- t-tests ----

def ttest_bf(t: float, n_eff: float, df: float, r: float = 0.707, alternative: str = 'two-sided') -> float:
    """BF10 for a t statistic: n_eff is n for one-sample or paired, n1 n2 / (n1 + n2) for two groups."""
    lo, hi = _side(alternative)
    mass = 1.0 if alternative == 'two-sided' else 0.5
    s = math.sqrt(n_eff)
    f = lambda d: stats.nct.pdf(t, df, d * s) * stats.cauchy.pdf(d, 0, r) / mass
    centre = t / s
    width = 30 / s
    pts = [x for x in (0.0, centre) if lo <= x <= hi]
    a, b = max(lo, centre - width), min(hi, centre + width)
    main = integrate.quad(f, a, b, points=[p for p in pts if a < p < b] or None, limit=200)[0] if a < b else 0.0
    tails = (integrate.quad(f, lo, a, limit=200)[0] if lo < a else 0) + (integrate.quad(f, b, hi, limit=200)[0] if b < hi else 0)
    return (main + tails) / stats.t.pdf(t, df)


def ttest_posterior(t: float, n_eff: float, df: float, r: float = 0.707, alternative: str = 'two-sided') -> dict:
    lo, hi = _side(alternative)
    s = math.sqrt(n_eff)
    centre, width = t / s, 12 / s + 0.5
    a, b = max(lo, centre - width), min(hi, centre + width)
    if a >= b:  # one-sided, with the data far on the other side: the posterior sits at the bound
        a, b = (lo, lo + 12 / s + 0.5) if np.isfinite(lo) else (hi - 12 / s - 0.5, hi)
    grid = np.linspace(a, b, 4001)
    log_d = stats.nct.logpdf(t, df, grid * s) + stats.cauchy.logpdf(grid, 0, r)
    return _summ(grid, np.exp(log_d - np.max(log_d)))


def ttest(t, n_eff, df, r=0.707, alternative='two-sided') -> dict:
    return {
        'bf10': ttest_bf(t, n_eff, df, r, alternative),
        'prior': f'Cauchy on δ, scale {r:g}',
        'posterior': {'of': 'δ', **ttest_posterior(t, n_eff, df, r, alternative)},
        'robustness': [{'prior': f'{name} ({v:g})', 'bf10': ttest_bf(t, n_eff, df, v, alternative)} for name, v in T_SCALES],
    }


# ---- correlation ----

def _rho_like(rho, r, n):
    """The exact likelihood of r given rho (Ly, Verhagen and Wagenmakers 2016), divided by its
    value at rho = 0. Falls back to Jeffreys' approximation where the hypergeometric series
    overflows (large n)."""
    rho = np.asarray(rho, dtype=float)
    z = (r * rho) ** 2
    with np.errstate(all='ignore'):
        a = special.hyp2f1((n - 1) / 2, (n - 1) / 2, 0.5, z)
        b = special.hyp2f1(n / 2, n / 2, 1.5, z)
        k = math.exp(2 * (special.gammaln(n / 2) - special.gammaln((n - 1) / 2)))
        out = (1 - rho ** 2) ** ((n - 1) / 2) * (a + 2 * r * rho * k * b)
    approx = np.exp((n - 1) / 2 * np.log1p(-rho ** 2) - (n - 1.5) * np.log1p(-rho * r))
    return np.where(np.isfinite(out) & (out >= 0), out, approx)


def _rho_prior(rho, kappa):
    """Stretched beta(1/kappa, 1/kappa) on (-1, 1)."""
    a = 1 / kappa
    return stats.beta.pdf((rho + 1) / 2, a, a) / 2


def corr_bf(r: float, n: int, kappa: float = 1.0, alternative: str = 'two-sided') -> float:
    lo, hi = {'two-sided': (-1, 1), 'greater': (0, 1), 'less': (-1, 0)}[alternative]
    mass = 1.0 if alternative == 'two-sided' else 0.5
    # The likelihood at rho = 0 is 1, so the integral of likelihood times prior is BF10.
    return integrate.quad(lambda x: float(_rho_like(x, r, n)) * _rho_prior(x, kappa) / mass, lo, hi, limit=200, points=[r] if lo < r < hi else None)[0]


def corr(r, n, kappa=1.0, alternative='two-sided') -> dict:
    lo, hi = {'two-sided': (-1, 1), 'greater': (0, 1), 'less': (-1, 0)}[alternative]
    grid = np.linspace(lo + 1e-9, hi - 1e-9, 8001)
    with np.errstate(divide='ignore'):
        log_d = np.log(_rho_like(grid, r, n)) + np.log(_rho_prior(grid, kappa))
    post = _summ(grid, np.exp(log_d - np.max(log_d[np.isfinite(log_d)])))
    return {
        'bf10': corr_bf(r, n, kappa, alternative),
        'prior': f'stretched beta on ρ, width {kappa:g}',
        'posterior': {'of': 'ρ', **post},
        'robustness': [{'prior': f'{name} ({v:g})', 'bf10': corr_bf(r, n, v, alternative)} for name, v in R_KAPPAS],
    }


# ---- binomial ----

def binom_bf(k: int, n: int, p0: float = 0.5, a: float = 1.0, b: float = 1.0, alternative: str = 'two-sided') -> float:
    log_null = k * math.log(p0) + (n - k) * math.log1p(-p0)
    log_marg = special.betaln(k + a, n - k + b) - special.betaln(a, b)
    if alternative == 'two-sided':
        return math.exp(log_marg - log_null)
    # A prior truncated to one side of p0, renormalised.
    post_above = special.betainc(k + a, n - k + b, p0)  # posterior mass below p0
    prior_below = special.betainc(a, b, p0)
    if alternative == 'greater':
        num, den = 1 - post_above, 1 - prior_below
    else:
        num, den = post_above, prior_below
    return math.exp(log_marg - log_null) * num / den


def binom(k, n, p0=0.5, alternative='two-sided') -> dict:
    lo, hi = {'two-sided': (0, 1), 'greater': (p0, 1), 'less': (0, p0)}[alternative]
    grid = np.linspace(lo, hi, 8001)
    return {
        'bf10': binom_bf(k, n, p0, 1, 1, alternative),
        'prior': 'beta(1, 1) on the proportion',
        'posterior': {'of': 'θ', **_summ(grid, stats.beta.pdf(grid, k + 1, n - k + 1))},
        'robustness': [{'prior': f'beta({v:g}, {v:g})', 'bf10': binom_bf(k, n, p0, v, v, alternative)} for v in (0.5, 1.0, 2.0)],
    }


# ---- contingency tables ----

def _lbeta(x) -> float:
    x = np.asarray(x, dtype=float).ravel()
    return float(np.sum(special.gammaln(x)) - special.gammaln(np.sum(x)))


def contingency_bf(y, a: float = 1.0) -> float:
    """Gunel and Dickey's BF10 for association, joint multinomial sampling, prior concentration a."""
    y = np.asarray(y, dtype=float)
    nr, nc = y.shape
    am = np.full(y.shape, a)
    ar, ac = am.sum(axis=1), am.sum(axis=0)
    yr, yc = y.sum(axis=1), y.sum(axis=0)
    log_bf = (_lbeta(am + y) - _lbeta(am)) \
        - (_lbeta(ar + yr - (nc - 1)) - _lbeta(ar - (nc - 1))) \
        - (_lbeta(ac + yc - (nr - 1)) - _lbeta(ac - (nr - 1)))
    return math.exp(log_bf)


def contingency(y, seed: int = 1) -> dict:
    """BF10, and the posterior of Cramér's V of the cell probabilities (Dirichlet, by sampling)."""
    y = np.asarray(y, dtype=float)
    rng = np.random.default_rng(seed)
    draws = rng.dirichlet((y + 1).ravel(), size=20000).reshape(-1, *y.shape)
    pr, pc = draws.sum(axis=2, keepdims=True), draws.sum(axis=1, keepdims=True)
    phi2 = ((draws - pr * pc) ** 2 / (pr * pc)).sum(axis=(1, 2))
    v = np.sqrt(phi2 / (min(y.shape) - 1))
    return {
        'bf10': contingency_bf(y, 1.0),
        'prior': 'Dirichlet, concentration 1 (joint multinomial)',
        'posterior': {'of': 'V', 'median': float(np.median(v)), 'ci': [float(np.quantile(v, 0.025)), float(np.quantile(v, 0.975))]},
        'robustness': [{'prior': f'concentration {v:g}', 'bf10': contingency_bf(y, v)} for v in (0.5, 1.0, 2.0)],
    }


# ---- linear regression ----

def regression_bf(n: int, p: int, r2: float, rscale: float = math.sqrt(2) / 4) -> float:
    """BF10 for a regression with p predictors against the intercept-only model, as
    BayesFactor's linearReg.R2stat: g ~ inverse gamma(1/2, rscale² n / 2)."""
    shape, scale = 0.5, rscale ** 2 * n / 2

    def log_f(g):
        a = 0.5 * ((n - p - 1) * math.log1p(g) - (n - 1) * math.log1p(g * (1 - r2)))
        return a + stats.invgamma.logpdf(g, shape, scale=scale)
    # Scale by the integrand's peak so large n doesn't overflow.
    gs = np.exp(np.linspace(-15, 25, 801))
    peak = max(log_f(g) for g in gs)
    val = integrate.quad(lambda g: math.exp(log_f(g) - peak), 0, np.inf, limit=400, points=None)[0]
    return math.exp(math.log(val) + peak) if val > 0 else 0.0


def _reg_log_g(g, n, p, r2, rscale):
    """log of g's marginal posterior, up to a constant (Liang et al. 2008, eq. 9)."""
    shape, scale = 0.5, rscale ** 2 * n / 2
    return 0.5 * ((n - p - 1) * np.log1p(g) - (n - 1) * np.log1p(g * (1 - r2))) + stats.invgamma.logpdf(g, shape, scale=scale)


def regression_posterior(X: np.ndarray, y: np.ndarray, rscale: float = math.sqrt(2) / 4, draws: int = 40000, seed: int = 1) -> dict:
    """The slopes' posterior under the Zellner-Siow prior, as BayesFactor's lmBF has it.

    Given g, the slopes are the least-squares slopes shrunk by g/(1+g), with variance
    g/(1+g) σ² (X'X)⁻¹ on centred X, and σ² is inverse gamma. g is drawn from its marginal
    posterior on a fine log grid. Returns each slope's median and 95% credible interval.
    """
    n, p = X.shape
    Xc = X - X.mean(axis=0)
    yc = y - y.mean()
    xtx = Xc.T @ Xc
    bhat = np.linalg.solve(xtx, Xc.T @ yc)
    sst = float(yc @ yc)
    r2 = 1 - float(((yc - Xc @ bhat) ** 2).sum()) / sst
    rng = np.random.default_rng(seed)
    lg = np.linspace(-20, 30, 20001)
    g = np.exp(lg)
    w = _reg_log_g(g, n, p, r2, rscale) + lg  # + log g: the grid is even in log g
    w = np.exp(w - w.max())
    cdf = np.cumsum(w) / w.sum()
    gs = np.exp(np.interp(rng.random(draws), cdf, lg))
    shrink = gs / (1 + gs)
    sig2 = stats.invgamma.rvs((n - 1) / 2, scale=sst * (1 - shrink * r2) / 2, random_state=rng)
    chol = np.linalg.cholesky(np.linalg.inv(xtx))
    z = rng.standard_normal((draws, p))
    beta = shrink[:, None] * bhat + np.sqrt(shrink * sig2)[:, None] * (z @ chol.T)
    return {
        'median': np.median(beta, axis=0).tolist(),
        'ci': [[float(a), float(b)] for a, b in zip(np.quantile(beta, 0.025, axis=0), np.quantile(beta, 0.975, axis=0))],
        'shrink': float(np.median(shrink)),
    }


def regression(n, p, r2) -> dict:
    return {
        'bf10': regression_bf(n, p, r2),
        'prior': f'Zellner-Siow g prior, scale {math.sqrt(2) / 4:.3f}',
        'posterior': None,
        'robustness': [{'prior': f'{name} ({v:.3f})', 'bf10': regression_bf(n, p, r2, v)} for name, v in REG_SCALES],
    }
