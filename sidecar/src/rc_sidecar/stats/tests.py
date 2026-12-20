"""The statistical tests of the Analysis view, run on a cleaned dataset.

A spec names the test and the variables in each role:
  test        one of TESTS
  outcome     the dependent variable (the first measure for paired tests, a rater for kappa)
  predictors  group or factor variables, the second measure, the x variables, or the items
  covariates  for ANCOVA and partial correlation
  subject     the participant id, for repeated measures in long format and for cross-validation folds
  sided       two-sided | greater | less
  alpha       for the decision line
  framework   frequentist | bayesian | both
  prior_scale the Cauchy scale for t-tests (0.707), the beta width for correlations (1)
  options     test-specific: mu, p0, success, levels, posthoc, expected, bound, bound_type,
              test_ratio, n_boot, seed

Every test returns tables already formatted APA-style, assumption checks (shown, never acted on:
switching tests after seeing a check is a choice made after seeing the data), an effect size
with its 95% CI, a Bayes factor where there is one, a one-line summary from a template, and flat
metrics for the run record.

Rows missing any variable a test uses are left out, and the count is reported.
"""
import math
import warnings

import numpy as np
import pandas as pd
import pingouin as pg
from scipy import stats

from . import apa, bayes, ci


class SpecError(ValueError):
    pass


# ---- helpers ----

def _col(df, name, what='variable'):
    if not name:
        raise SpecError(f'pick the {what}')
    if name not in df.columns:
        raise SpecError(f'there is no variable called {name}')
    return df[name]


def _numeric(df, name, what='outcome'):
    s = _col(df, name, what)
    if not pd.api.types.is_numeric_dtype(s) or pd.api.types.is_bool_dtype(s):
        raise SpecError(f'{name} needs to be numbers for this test')
    return s.astype(float)


def _complete(df, cols):
    cols = [c for c in cols if c]
    for c in cols:
        _col(df, c)
    sub = df[cols].dropna()
    return sub, len(df) - len(sub)


def _two_groups(sub, group, levels):
    vals = list(pd.unique(sub[group]))
    if levels:
        missing = [lv for lv in levels if str(lv) not in [str(v) for v in vals]]
        if missing:
            raise SpecError(f'{group} has no value {missing[0]}')
        pick = [next(v for v in vals if str(v) == str(lv)) for lv in levels]
    else:
        if len(vals) != 2:
            raise SpecError(f'{group} has {len(vals)} values. Pick the two groups to compare')
        pick = sorted(vals, key=str)
    return pick


def _desc_row(label, x):
    x = np.asarray(x, dtype=float)
    return [label, str(len(x)), apa.num(np.mean(x)), apa.num(np.std(x, ddof=1)) if len(x) > 1 else '—']


def _desc_table(rows, title='Descriptive statistics'):
    return apa.table(title, ['Group', 'n', 'M', 'SD'], rows)


def _shapiro(label, x):
    x = np.asarray(x, dtype=float)
    if len(x) < 3:
        return {'name': f'Normality, {label}', 'statistic': '—', 'p': None, 'ok': None, 'note': 'too few values'}
    if len(x) > 5000:
        x = x[:5000]
    w, p = stats.shapiro(x)
    return {'name': f'Normality (Shapiro-Wilk), {label}', 'statistic': f'W = {apa.num(w, 3)}', 'p': float(p), 'ok': bool(p >= 0.05),
            'note': '' if p >= 0.05 else 'Departs from normal. With large samples this check flags small departures that rarely matter.'}


def _levene(groups):
    f, p = stats.levene(*groups, center='median')
    return {'name': "Equal variances (Levene, median-centred)", 'statistic': f'F = {apa.num(f)}', 'p': float(p), 'ok': bool(p >= 0.05),
            'note': '' if p >= 0.05 else "Variances differ. Welch's version doesn't assume they're equal."}


def _alt_r(sided):
    return {'two-sided': 'two-sided', 'greater': 'greater', 'less': 'less'}[sided]


def _one_sided_only_two(spec, warn):
    if spec['sided'] != 'two-sided':
        warn.append('This test is two-sided only. The result is two-sided.')


def _sig(p, alpha):
    return 'significant' if p < alpha else 'not significant'


def _bf_text(b):
    return f', BF₁₀ = {apa.bf(b["bf10"])}' if b else ''


def _bf_metrics(m, b):
    if b:
        m['bf10'] = b['bf10']
        m['log_bf10'] = math.log(b['bf10']) if b['bf10'] > 0 else float('-inf')
        if b.get('posterior'):
            m['posterior_median'] = b['posterior']['median']
            m['posterior_ci_low'], m['posterior_ci_high'] = b['posterior']['ci']


def _anova_bayes(spec, sub, o, factors, tables, m, warn, nuisance=None, null='the null'):
    """The Bayes factors of an ANOVA, as anovaBF, with a table of the effects. nuisance blocks
    (name, columns, r) are in every model: the subject in repeated measures, covariates in ANCOVA."""
    from itertools import combinations
    terms = [t for k in range(1, len(factors) + 1) for t in combinations(factors, k)]
    if len(terms) > bayes.ANOVA_MAX_EFFECTS:
        warn.append('The Bayes factors cover designs with up to four factors. This one has more, so there are none.')
        return None
    r = spec['prior_scale'] if spec['prior_scale'] not in (0, 0.707) else 0.5
    codes = {f: pd.factorize(sub[f], sort=True)[0] for f in factors}
    b = bayes.anova(sub[o].to_numpy(dtype=float), codes, terms, r, nuisance)
    shown = [e for e in b['effects'] if not e.get('nuisance')] if len(terms) > 1 or nuisance else []
    shown += [e for e in b['effects'] if e.get('nuisance')]
    if shown:
        err = f' Sampled, with a relative error up to {apa.num(100 * b["error"], 1)}%.' if b['error'] else ''
        tables.append(apa.table(f'Bayes factors of the effects on {o}', ['Effect', 'BF₁₀'], [[e['effect'], apa.bf(e['bf10'])] for e in shown],
                                note=f'Each compares the full model with the full model without that effect. The full model against {null}: BF₁₀ = {apa.bf(b["bf10"])}. Prior scale {r:g}.{err}'))
    for e in b['effects']:
        m[f'bf10.{e["effect"].replace(" × ", ":")}'] = e['bf10']
    if b['error']:
        m['bf10_error'] = b['error']
    return b


def _result(spec, name, n, dropped, tables, assumptions, key, text, metrics, warn, bayes_part=None):
    return {'test': spec['test'], 'name': name, 'n': int(n), 'dropped': int(dropped), 'tables': tables, 'assumptions': assumptions,
            'key': key, 'bayes': bayes_part, 'text': text, 'metrics': {k: float(v) for k, v in metrics.items() if v is not None},
            'warnings': warn}


def _wants_bayes(spec):
    return spec.get('framework', 'frequentist') in ('bayesian', 'both')


def _wants_freq(spec):
    return spec.get('framework', 'frequentist') in ('frequentist', 'both')


# ---- t-tests ----

def ttest_one(df, spec):
    o = spec['outcome']
    sub, dropped = _complete(df, [o])
    x = _numeric(sub, o).to_numpy()
    mu = float(spec['options'].get('mu', 0) or 0)
    alt = _alt_r(spec['sided'])
    n = len(x)
    if n < 2:
        raise SpecError('too few values')
    t, p = stats.ttest_1samp(x, mu, alternative=alt)
    dfree = n - 1
    d = (x.mean() - mu) / x.std(ddof=1)
    lo, hi = ci.d_ci(t, dfree, 1 / math.sqrt(n))
    b = bayes.ttest(t, n, dfree, spec['prior_scale'], alt) if _wants_bayes(spec) else None
    main = apa.table(f'One-sample t-test of {o} against {mu:g}', ['t', 'df', 'p', "Cohen's d", '95% CI'] + (['BF₁₀'] if b else []),
                     [[apa.num(t), apa.df(dfree), apa.p(p), apa.num(d), apa.ci(lo, hi)] + ([apa.bf(b['bf10'])] if b else [])],
                     note=f'{spec["sided"].capitalize()} test.')
    text = f'{o} (M = {apa.num(x.mean())}, SD = {apa.num(x.std(ddof=1))}) against {mu:g}: t({apa.df(dfree)}) = {apa.num(t)}, {apa.p_eq(p)}, d = {apa.num(d)}, 95% CI {apa.ci(lo, hi)}{_bf_text(b)}.'
    m = {'t': t, 'df': dfree, 'p': p, 'cohen_d': d, 'cohen_d_ci_low': lo, 'cohen_d_ci_high': hi, 'n': n, 'mean': x.mean()}
    _bf_metrics(m, b)
    return _result(spec, 'One-sample t-test', n, dropped, [_desc_table([_desc_row(o, x)]), main], [_shapiro(o, x)],
                   {'stat': 't', 'value': t, 'df': dfree, 'p': p, 'effect': "Cohen's d", 'effect_value': d, 'ci': [lo, hi]}, text, m, [], b)


def ttest_paired(df, spec):
    o = spec['outcome']
    o2 = (spec['predictors'] or [''])[0]
    sub, dropped = _complete(df, [o, o2])
    x, y = _numeric(sub, o).to_numpy(), _numeric(sub, o2, 'second measure').to_numpy()
    diff = x - y
    n = len(diff)
    if n < 2:
        raise SpecError('too few pairs')
    alt = _alt_r(spec['sided'])
    t, p = stats.ttest_rel(x, y, alternative=alt)
    dfree = n - 1
    dz = diff.mean() / diff.std(ddof=1)
    lo, hi = ci.d_ci(t, dfree, 1 / math.sqrt(n))
    b = bayes.ttest(t, n, dfree, spec['prior_scale'], alt) if _wants_bayes(spec) else None
    main = apa.table(f'Paired t-test, {o} minus {o2}', ['M diff', 't', 'df', 'p', "Cohen's dz", '95% CI'] + (['BF₁₀'] if b else []),
                     [[apa.num(diff.mean()), apa.num(t), apa.df(dfree), apa.p(p), apa.num(dz), apa.ci(lo, hi)] + ([apa.bf(b['bf10'])] if b else [])],
                     note=f'{spec["sided"].capitalize()} test. dz is the mean difference over the SD of the differences.')
    text = (f'{o} (M = {apa.num(x.mean())}, SD = {apa.num(x.std(ddof=1))}) and {o2} (M = {apa.num(y.mean())}, SD = {apa.num(y.std(ddof=1))}), '
            f'n = {n} pairs: t({apa.df(dfree)}) = {apa.num(t)}, {apa.p_eq(p)}, dz = {apa.num(dz)}, 95% CI {apa.ci(lo, hi)}{_bf_text(b)}.')
    m = {'t': t, 'df': dfree, 'p': p, 'cohen_dz': dz, 'cohen_dz_ci_low': lo, 'cohen_dz_ci_high': hi, 'n': n, 'mean_diff': diff.mean()}
    _bf_metrics(m, b)
    return _result(spec, 'Paired t-test', n, dropped, [_desc_table([_desc_row(o, x), _desc_row(o2, y)]), main],
                   [_shapiro('of the differences', diff)],
                   {'stat': 't', 'value': t, 'df': dfree, 'p': p, 'effect': "Cohen's dz", 'effect_value': dz, 'ci': [lo, hi]}, text, m, [], b)


def _groups_of(df, spec, need_numeric=True):
    o = spec['outcome']
    g = (spec['predictors'] or [''])[0]
    sub, dropped = _complete(df, [o, g])
    if need_numeric:
        _numeric(sub, o)
    a, b = _two_groups(sub, g, spec['options'].get('levels'))
    x = sub.loc[sub[g] == a, o].astype(float).to_numpy()
    y = sub.loc[sub[g] == b, o].astype(float).to_numpy()
    if len(x) < 2 or len(y) < 2:
        raise SpecError('each group needs at least two values')
    if spec['sided'] != 'two-sided' and not spec['options'].get('levels'):
        raise SpecError(f'a one-sided test needs the groups in order. Set "Groups to compare" to the two values of {g}, the one expected to be '
                        f'{"higher" if spec["sided"] == "greater" else "lower"} first')
    return o, g, a, b, x, y, dropped


def ttest_ind(df, spec):
    o, g, a, b_, x, y, dropped = _groups_of(df, spec)
    alt = _alt_r(spec['sided'])
    n1, n2 = len(x), len(y)
    t, p = stats.ttest_ind(x, y, equal_var=False, alternative=alt)
    v1, v2 = x.var(ddof=1) / n1, y.var(ddof=1) / n2
    dfree = (v1 + v2) ** 2 / (v1 ** 2 / (n1 - 1) + v2 ** 2 / (n2 - 1))
    sp = math.sqrt(((n1 - 1) * x.var(ddof=1) + (n2 - 1) * y.var(ddof=1)) / (n1 + n2 - 2))
    d = (x.mean() - y.mean()) / sp
    t_pooled = d / math.sqrt(1 / n1 + 1 / n2)
    lo, hi = ci.d_ci(t_pooled, n1 + n2 - 2, math.sqrt(1 / n1 + 1 / n2))
    b = bayes.ttest(t_pooled, n1 * n2 / (n1 + n2), n1 + n2 - 2, spec['prior_scale'], alt) if _wants_bayes(spec) else None
    main = apa.table(f"Welch's t-test of {o}, {a} minus {b_}", ['M diff', 't', 'df', 'p', "Cohen's d", '95% CI'] + (['BF₁₀'] if b else []),
                     [[apa.num(x.mean() - y.mean()), apa.num(t), apa.df(dfree), apa.p(p), apa.num(d), apa.ci(lo, hi)] + ([apa.bf(b['bf10'])] if b else [])],
                     note=f"{spec['sided'].capitalize()} test. d uses the pooled SD." + (' The Bayes factor uses the pooled t.' if b else ''))
    text = (f'{o} in {a} (M = {apa.num(x.mean())}, SD = {apa.num(x.std(ddof=1))}, n = {n1}) and {b_} (M = {apa.num(y.mean())}, '
            f'SD = {apa.num(y.std(ddof=1))}, n = {n2}): t({apa.df(dfree)}) = {apa.num(t)}, {apa.p_eq(p)}, d = {apa.num(d)}, 95% CI {apa.ci(lo, hi)}{_bf_text(b)}.')
    m = {'t': t, 'df': dfree, 'p': p, 'cohen_d': d, 'cohen_d_ci_low': lo, 'cohen_d_ci_high': hi, 'n': n1 + n2, 'mean_diff': x.mean() - y.mean()}
    _bf_metrics(m, b)
    return _result(spec, "Independent t-test (Welch)", n1 + n2, dropped, [_desc_table([_desc_row(str(a), x), _desc_row(str(b_), y)]), main],
                   [_shapiro(str(a), x), _shapiro(str(b_), y), _levene([x, y])],
                   {'stat': 't', 'value': t, 'df': dfree, 'p': p, 'effect': "Cohen's d", 'effect_value': d, 'ci': [lo, hi]}, text, m, [], b)


# ---- ANOVA family ----

def _omega2(ss_effect, df_effect, ss_error, df_error, ss_total):
    ms_error = ss_error / df_error
    return (ss_effect - df_effect * ms_error) / (ss_total + ms_error)


def anova_oneway(df, spec):
    o = spec['outcome']
    g = (spec['predictors'] or [''])[0]
    warn = []
    _one_sided_only_two(spec, warn)
    sub, dropped = _complete(df, [o, g])
    _numeric(sub, o)
    sub = sub.assign(**{o: sub[o].astype(float), g: sub[g].astype(str)})
    groups = [(lv, s[o].to_numpy()) for lv, s in sub.groupby(g, sort=True)]
    if len(groups) < 2:
        raise SpecError(f'{g} needs at least two groups')
    w = pg.welch_anova(data=sub, dv=o, between=g).iloc[0]
    classic = pg.anova(data=sub, dv=o, between=g, detailed=True)
    ss_b, ss_w = classic['SS'].iloc[0], classic['SS'].iloc[1]
    df_b, df_w = classic['DF'].iloc[0], classic['DF'].iloc[1]
    f_c = classic['F'].iloc[0]
    eta2 = ss_b / (ss_b + ss_w)
    lo, hi = ci.eta2_ci(f_c, df_b, df_w)
    om = _omega2(ss_b, df_b, ss_w, df_w, ss_b + ss_w)
    rows = [["Welch's F", apa.num(w['F']), f'{apa.df(w["ddof1"])}, {apa.df(w["ddof2"])}', apa.p(w['p_unc']), '', ''],
            ['F (equal variances)', apa.num(f_c), f'{apa.df(df_b)}, {apa.df(df_w)}', apa.p(classic['p_unc'].iloc[0]), apa.bounded(eta2), apa.ci(lo, hi, bound=True)]]
    main = apa.table(f'One-way ANOVA of {o} by {g}', ['Test', 'F', 'df', 'p', 'η²', '95% CI'], rows,
                     note=f"Welch's F is the planned test. η² and its CI come from the equal-variance F. ω² = {apa.bounded(om)}.")
    tables = [_desc_table([_desc_row(str(lv), x) for lv, x in groups]), main]
    post = spec['options'].get('posthoc', 'games-howell')
    if post in ('games-howell', 'tukey') and len(groups) > 2:
        ph = (pg.pairwise_gameshowell if post == 'games-howell' else pg.pairwise_tukey)(data=sub, dv=o, between=g, effsize='cohen')
        pcol = 'pval' if 'pval' in ph.columns else 'p_tukey' if 'p_tukey' in ph.columns else [c for c in ph.columns if c.startswith('p')][0]
        tables.append(apa.table(f'Post hoc comparisons ({"Games-Howell" if post == "games-howell" else "Tukey HSD"})', ['A', 'B', 'M diff', 'SE', 'p', "Cohen's d"],
                                [[str(r['A']), str(r['B']), apa.num(r['diff']), apa.num(r['se']), apa.p(r[pcol]), apa.num(r['cohen'])] for _, r in ph.iterrows()],
                                note='p values are adjusted for the comparisons.'))
    m = {'F': w['F'], 'df1': w['ddof1'], 'df2': w['ddof2'], 'p': w['p_unc'], 'eta2': eta2, 'eta2_ci_low': lo, 'eta2_ci_high': hi, 'omega2': om, 'n': len(sub)}
    b = _anova_bayes(spec, sub, o, [g], tables, m, warn) if _wants_bayes(spec) else None
    if b:
        warn.append('The Bayes factor assumes equal variances, like the classic F, not Welch\'s.')
    text = f"{o} by {g} ({len(groups)} groups): Welch's F({apa.df(w['ddof1'])}, {apa.df(w['ddof2'])}) = {apa.num(w['F'])}, {apa.p_eq(w['p_unc'])}, η² = {apa.bounded(eta2)}, 95% CI {apa.ci(lo, hi, bound=True)}{_bf_text(b)}."
    _bf_metrics(m, b)
    return _result(spec, "One-way ANOVA (Welch)", len(sub), dropped, tables, [_shapiro(str(lv), x) for lv, x in groups] + [_levene([x for _, x in groups])],
                   {'stat': 'F', 'value': w['F'], 'df': [w['ddof1'], w['ddof2']], 'p': w['p_unc'], 'effect': 'η²', 'effect_value': eta2, 'ci': [lo, hi]}, text, m, warn, b)


def _anova_rows(tab, effect_col='np2'):
    """Rows of an ANOVA table with partial eta squared and its CI per effect."""
    resid = tab[tab['Source'] == 'Residual']
    df_err = float(resid['DF'].iloc[0]) if len(resid) else None
    rows, metrics = [], {}
    for _, r in tab.iterrows():
        if r['Source'] == 'Residual':
            rows.append(['Residual', apa.num(r['SS']), apa.df(r['DF']), apa.num(r['MS']), '', '', '', ''])
            continue
        f, d1 = float(r['F']), float(r['DF'])
        lo, hi = ci.eta2_ci(f, d1, df_err)
        np2 = float(r[effect_col])
        rows.append([str(r['Source']), apa.num(r['SS']), apa.df(d1), apa.num(r['MS']), apa.num(f), apa.p(r['p_unc']), apa.bounded(np2), apa.ci(lo, hi, bound=True)])
        key = str(r['Source']).replace(' ', '_').replace('*', 'x')
        metrics.update({f'{key}.F': f, f'{key}.p': float(r['p_unc']), f'{key}.np2': np2, f'{key}.np2_ci_low': lo, f'{key}.np2_ci_high': hi})
    return rows, metrics, df_err


def anova_factorial(df, spec):
    o = spec['outcome']
    fs = [f for f in spec['predictors'] if f]
    if len(fs) < 2:
        raise SpecError('pick two or more factors')
    warn = []
    _one_sided_only_two(spec, warn)
    sub, dropped = _complete(df, [o] + fs)
    _numeric(sub, o)
    sub = sub.assign(**{o: sub[o].astype(float)}, **{f: sub[f].astype(str) for f in fs})
    for f in fs:
        if sub[f].nunique() < 2:
            raise SpecError(f'{f} has one value in the rows used ({sub[f].iloc[0] if len(sub) else "none"}), so it can\'t be a factor. Check the steps')
    full = pd.MultiIndex.from_product([sorted(sub[f].unique()) for f in fs])
    seen = set(map(tuple, sub[fs].itertuples(index=False, name=None)))
    empty = [' × '.join(c) for c in full if c not in seen]
    if empty:
        raise SpecError(f'{len(empty)} combinations of the factors have no rows ({", ".join(empty[:4])}{"…" if len(empty) > 4 else ""}), so their interaction can\'t be estimated')
    ss_type = int(spec['options'].get('ss_type', 3))
    tab = pg.anova(data=sub, dv=o, between=fs, ss_type=ss_type, detailed=True)
    rows, metrics, df_err = _anova_rows(tab)
    main = apa.table(f'Factorial ANOVA of {o}', ['Source', 'SS', 'df', 'MS', 'F', 'p', 'partial η²', '95% CI'], rows, note=f'Type {ss_type} sums of squares.')
    cells = [[' × '.join(map(str, k if isinstance(k, tuple) else (k,))), str(len(s)), apa.num(s[o].mean()), apa.num(s[o].std(ddof=1))] for k, s in sub.groupby(fs, sort=True)]
    first = tab.iloc[0]
    lo, hi = ci.eta2_ci(float(first['F']), float(first['DF']), df_err)
    parts = [f"{r['Source']}: F({apa.df(r['DF'])}, {apa.df(df_err)}) = {apa.num(r['F'])}, {apa.p_eq(r['p_unc'])}, partial η² = {apa.bounded(r['np2'])}" for _, r in tab.iterrows() if r['Source'] != 'Residual']
    metrics['n'] = len(sub)
    resid = sub[o] - sub.groupby(fs)[o].transform('mean')
    tables = [apa.table('Cell means', ['Cell', 'n', 'M', 'SD'], cells), main]
    b = _anova_bayes(spec, sub, o, fs, tables, metrics, warn) if _wants_bayes(spec) else None
    _bf_metrics(metrics, b)
    if b:
        parts.append(f'full model against the null, BF₁₀ = {apa.bf(b["bf10"])}')
    return _result(spec, 'Factorial ANOVA', len(sub), dropped, tables,
                   [_shapiro('of the residuals', resid.to_numpy()), _levene([s[o].to_numpy() for _, s in sub.groupby(fs)])],
                   {'stat': 'F', 'value': float(first['F']), 'df': [float(first['DF']), df_err], 'p': float(first['p_unc']), 'effect': 'partial η²', 'effect_value': float(first['np2']), 'ci': [lo, hi]},
                   f'{o}: ' + '; '.join(parts) + '.', metrics, warn, b)


def ancova(df, spec):
    o = spec['outcome']
    g = (spec['predictors'] or [''])[0]
    cov = [c for c in spec['covariates'] if c]
    if not cov:
        raise SpecError('pick at least one covariate')
    warn = []
    _one_sided_only_two(spec, warn)
    sub, dropped = _complete(df, [o, g] + cov)
    for c in [o] + cov:
        _numeric(sub, c)
    sub = sub.assign(**{g: sub[g].astype(str)}, **{c: sub[c].astype(float) for c in [o] + cov})
    tab = pg.ancova(data=sub, dv=o, between=g, covar=cov if len(cov) > 1 else cov[0])
    tab = tab.rename(columns={'p-unc': 'p_unc'})
    tab['MS'] = tab['SS'] / tab['DF']
    rows, metrics, df_err = _anova_rows(tab)
    main = apa.table(f'ANCOVA of {o} by {g}, adjusting for {", ".join(cov)}', ['Source', 'SS', 'df', 'MS', 'F', 'p', 'partial η²', '95% CI'], rows, note='Type 2 sums of squares.')
    r = tab.iloc[0]
    lo, hi = ci.eta2_ci(float(r['F']), float(r['DF']), df_err)
    # Homogeneity of regression slopes: the group × covariate interaction.
    import statsmodels.formula.api as smf
    q = lambda v: f'Q("{v}")'
    fit = smf.ols(f'{q(o)} ~ C({q(g)}) * ({" + ".join(q(c) for c in cov)})', data=sub).fit()
    base = smf.ols(f'{q(o)} ~ C({q(g)}) + {" + ".join(q(c) for c in cov)}', data=sub).fit()
    from statsmodels.stats.anova import anova_lm
    cmp = anova_lm(base, fit)
    sp = float(cmp['Pr(>F)'].iloc[1])
    slopes = {'name': 'Equal regression slopes (group × covariate)', 'statistic': f'F = {apa.num(cmp["F"].iloc[1])}', 'p': sp, 'ok': bool(sp >= 0.05),
              'note': '' if sp >= 0.05 else 'The covariate relates to the outcome differently in each group. ANCOVA assumes it does not.'}
    metrics['n'] = len(sub)
    text = f'{o} by {g}, adjusting for {", ".join(cov)}: F({apa.df(r["DF"])}, {apa.df(df_err)}) = {apa.num(r["F"])}, {apa.p_eq(r["p_unc"])}, partial η² = {apa.bounded(r["np2"])}, 95% CI {apa.ci(lo, hi, bound=True)}.'
    tables = [_desc_table([_desc_row(str(lv), s[o]) for lv, s in sub.groupby(g)]), main]
    b = None
    if _wants_bayes(spec):
        name = ', '.join(cov)
        covs = (name, bayes.covariate_columns(sub[cov].to_numpy()), bayes.CONT_SCALE)
        b = _anova_bayes(spec, sub, o, [g], tables, metrics, warn, [covs], f'the model with {name} alone')
        metrics['bf10.covariates'] = metrics.pop(f'bf10.{name}')
        b['prior'] = b['prior'].replace(f'. {name} is in every model, the null included, with scale', f'. The covariates share a Zellner-Siow g prior, scale') + ', and are in the null model too'
        text = text[:-1] + _bf_text(b) + '.'
    _bf_metrics(metrics, b)
    return _result(spec, 'ANCOVA', len(sub), dropped, tables,
                   [_shapiro('of the residuals', base.resid.to_numpy()), _levene([s[o].to_numpy() for _, s in sub.groupby(g)]), slopes],
                   {'stat': 'F', 'value': float(r['F']), 'df': [float(r['DF']), df_err], 'p': float(r['p_unc']), 'effect': 'partial η²', 'effect_value': float(r['np2']), 'ci': [lo, hi]}, text, metrics, warn, b)


def _long(df, spec, need_numeric=True):
    o, w, s = spec['outcome'], (spec['predictors'] or [''])[0], spec.get('subject', '')
    if not s:
        raise SpecError('pick the subject id: repeated measures need the data in long format, one row per subject and condition')
    sub, dropped = _complete(df, [o, w, s])
    if need_numeric:
        _numeric(sub, o)
    sub = sub.assign(**{o: sub[o].astype(float), w: sub[w].astype(str), s: sub[s].astype(str)})
    # Only subjects with every condition.
    k = sub[w].nunique()
    full = sub.groupby(s)[w].transform('nunique') == k
    left = int((~full).sum())
    if sub.duplicated([s, w]).any():
        raise SpecError(f'some subjects have more than one row for a value of {w}')
    return o, w, s, sub[full], dropped + left, k


def rm_anova(df, spec):
    o, w, s, sub, dropped, k = _long(df, spec)
    warn = []
    _one_sided_only_two(spec, warn)
    if k < 2:
        raise SpecError(f'{w} needs at least two conditions')
    tab = pg.rm_anova(data=sub, dv=o, within=w, subject=s, correction=True, detailed=True, effsize='np2')
    r = tab.iloc[0]
    err = tab.iloc[1]
    f, d1, d2 = float(r['F']), float(r['DF']), float(err['DF'])
    eps = float(r['eps']) if 'eps' in r and not pd.isna(r['eps']) else 1.0
    p_gg = float(r['p_GG_corr']) if 'p_GG_corr' in r and not pd.isna(r.get('p_GG_corr')) else float(r['p_unc'])
    np2 = float(r['np2'])
    lo, hi = ci.eta2_ci(f, d1, d2)
    rows = [[w, apa.num(r['SS']), apa.df(d1), apa.num(r['MS']), apa.num(f), apa.p(r['p_unc']), apa.p(p_gg), apa.bounded(np2), apa.ci(lo, hi, bound=True)],
            ['Error', apa.num(err['SS']), apa.df(d2), apa.num(err['MS']), '', '', '', '', '']]
    main = apa.table(f'Repeated-measures ANOVA of {o} across {w}', ['Source', 'SS', 'df', 'MS', 'F', 'p', 'p (GG)', 'partial η²', '95% CI'], rows,
                     note=f'Greenhouse-Geisser ε = {apa.num(eps, 3)}. The p (GG) column corrects for sphericity.')
    asm = []
    if k > 2:
        sph = pg.sphericity(data=sub, dv=o, within=w, subject=s)
        sp = float(sph.pval)
        asm.append({'name': "Sphericity (Mauchly)", 'statistic': f'W = {apa.num(sph.W, 3)}', 'p': sp, 'ok': bool(sp >= 0.05),
                    'note': '' if sp >= 0.05 else 'Sphericity is violated. Read the Greenhouse-Geisser p.'})
    wide = sub.pivot(index=s, columns=w, values=o)
    resid = (wide.sub(wide.mean(axis=1), axis=0) - (wide.mean() - wide.values.mean())).to_numpy().ravel()
    asm.insert(0, _shapiro('of the residuals', resid))
    text = f'{o} across {w} ({k} conditions, {len(wide)} subjects): F({apa.df(d1)}, {apa.df(d2)}) = {apa.num(f)}, {apa.p_eq(p_gg if k > 2 else r["p_unc"])}' + \
        (f' (Greenhouse-Geisser, ε = {apa.num(eps, 2)})' if k > 2 else '') + f', partial η² = {apa.bounded(np2)}, 95% CI {apa.ci(lo, hi, bound=True)}.'
    m = {'F': f, 'df1': d1, 'df2': d2, 'p': float(r['p_unc']), 'p_gg': p_gg, 'epsilon_gg': eps, 'np2': np2, 'np2_ci_low': lo, 'np2_ci_high': hi, 'n': len(wide)}
    tables = [_desc_table([_desc_row(str(c), wide[c]) for c in wide.columns], 'Means by condition'), main]
    b = None
    if _wants_bayes(spec):
        subj = ('subject', bayes.random_columns(pd.factorize(sub[s], sort=True)[0]), bayes.RANDOM_SCALE)
        b = _anova_bayes(spec, sub, o, [w], [], m, warn, [subj])
        m.pop('bf10.subject', None)
        b['effects'] = [e for e in b['effects'] if not e.get('nuisance')]
        b['prior'] = b['prior'].replace('subject is in every model', 'Subjects are a random effect in every model')
        warn.append('The Bayes factor assumes sphericity, like the uncorrected F.')
        text = text[:-1] + _bf_text(b) + '.'
    _bf_metrics(m, b)
    return _result(spec, 'Repeated-measures ANOVA', len(wide), dropped, tables, asm,
                   {'stat': 'F', 'value': f, 'df': [d1, d2], 'p': p_gg if k > 2 else float(r['p_unc']), 'effect': 'partial η²', 'effect_value': np2, 'ci': [lo, hi]}, text, m, warn, b)


# ---- non-parametric ----

def _boot_ci(fn, arrays, n_boot=2000, seed=1, paired=False):
    rng = np.random.default_rng(seed)
    vals = []
    for _ in range(n_boot):
        if paired:
            idx = rng.integers(0, len(arrays[0]), len(arrays[0]))
            vals.append(fn(*[a[idx] for a in arrays]))
        else:
            vals.append(fn(*[a[rng.integers(0, len(a), len(a))] for a in arrays]))
    vals = np.asarray(vals, dtype=float)
    vals = vals[np.isfinite(vals)]
    return float(np.quantile(vals, 0.025)), float(np.quantile(vals, 0.975))


def _rbc_ind(x, y):
    u = stats.mannwhitneyu(x, y, alternative='two-sided').statistic
    return 2 * u / (len(x) * len(y)) - 1


def mwu(df, spec):
    o, g, a, b_, x, y, dropped = _groups_of(df, spec)
    alt = _alt_r(spec['sided'])
    res = stats.mannwhitneyu(x, y, alternative=alt, method='auto')
    rbc = _rbc_ind(x, y)
    lo, hi = _boot_ci(_rbc_ind, [x, y], seed=int(spec['options'].get('seed', 1)))
    main = apa.table(f'Mann-Whitney U test of {o}, {a} against {b_}', ['U', 'p', 'Rank-biserial r', '95% CI'],
                     [[apa.num(res.statistic, 1), apa.p(res.pvalue), apa.bounded(rbc), apa.ci(lo, hi, bound=True)]],
                     note=f'{spec["sided"].capitalize()} test. U is for {a}. The CI is a percentile bootstrap (2000 resamples, seed {spec["options"].get("seed", 1)}).')
    desc = apa.table('Descriptive statistics', ['Group', 'n', 'Median', 'IQR'], [[str(a), str(len(x)), apa.num(np.median(x)), apa.num(stats.iqr(x))], [str(b_), str(len(y)), apa.num(np.median(y)), apa.num(stats.iqr(y))]])
    text = f'{o} in {a} (Mdn = {apa.num(np.median(x))}, n = {len(x)}) and {b_} (Mdn = {apa.num(np.median(y))}, n = {len(y)}): U = {apa.num(res.statistic, 1)}, {apa.p_eq(res.pvalue)}, r = {apa.bounded(rbc)}, 95% CI {apa.ci(lo, hi, bound=True)}.'
    m = {'U': res.statistic, 'p': res.pvalue, 'rank_biserial': rbc, 'rank_biserial_ci_low': lo, 'rank_biserial_ci_high': hi, 'n': len(x) + len(y)}
    return _result(spec, 'Mann-Whitney U', len(x) + len(y), dropped, [desc, main], [],
                   {'stat': 'U', 'value': res.statistic, 'df': None, 'p': res.pvalue, 'effect': 'rank-biserial r', 'effect_value': rbc, 'ci': [lo, hi]}, text, m, [])


def _rbc_paired(x, y):
    d = x - y
    d = d[d != 0]
    if not len(d):
        return 0.0
    r = stats.rankdata(np.abs(d))
    return float((r[d > 0].sum() - r[d < 0].sum()) / r.sum())


def wilcoxon(df, spec):
    o = spec['outcome']
    o2 = (spec['predictors'] or [''])[0]
    sub, dropped = _complete(df, [o, o2])
    x, y = _numeric(sub, o).to_numpy(), _numeric(sub, o2, 'second measure').to_numpy()
    if len(x) < 2:
        raise SpecError('too few pairs')
    alt = _alt_r(spec['sided'])
    d = x - y
    nz = d[d != 0]
    exact = len(nz) < 50 and len(np.unique(np.abs(nz))) == len(nz) and len(nz) == len(d)
    # As R: exact with no ties or zeros, else the normal approximation with continuity correction.
    res = stats.wilcoxon(x, y, alternative=alt, method='exact' if exact else 'approx', correction=not exact, zero_method='wilcox')
    rbc = _rbc_paired(x, y)
    lo, hi = _boot_ci(_rbc_paired, [x, y], seed=int(spec['options'].get('seed', 1)), paired=True)
    main = apa.table(f'Wilcoxon signed-rank test, {o} against {o2}', ['W', 'p', 'Rank-biserial r', '95% CI'],
                     [[apa.num(res.statistic, 1), apa.p(res.pvalue), apa.bounded(rbc), apa.ci(lo, hi, bound=True)]],
                     note=f'{spec["sided"].capitalize()} test. Zero differences are dropped. The CI is a percentile bootstrap.')
    text = f'{o} (Mdn = {apa.num(np.median(x))}) and {o2} (Mdn = {apa.num(np.median(y))}), n = {len(x)} pairs: W = {apa.num(res.statistic, 1)}, {apa.p_eq(res.pvalue)}, r = {apa.bounded(rbc)}, 95% CI {apa.ci(lo, hi, bound=True)}.'
    m = {'W': res.statistic, 'p': res.pvalue, 'rank_biserial': rbc, 'rank_biserial_ci_low': lo, 'rank_biserial_ci_high': hi, 'n': len(x)}
    return _result(spec, 'Wilcoxon signed-rank', len(x), dropped, [main], [],
                   {'stat': 'W', 'value': res.statistic, 'df': None, 'p': res.pvalue, 'effect': 'rank-biserial r', 'effect_value': rbc, 'ci': [lo, hi]}, text, m, [])


def kruskal(df, spec):
    o = spec['outcome']
    g = (spec['predictors'] or [''])[0]
    warn = []
    _one_sided_only_two(spec, warn)
    sub, dropped = _complete(df, [o, g])
    _numeric(sub, o)
    groups = [(str(lv), s[o].astype(float).to_numpy()) for lv, s in sub.groupby(g, sort=True)]
    if len(groups) < 2:
        raise SpecError(f'{g} needs at least two groups')
    h, p = stats.kruskal(*[x for _, x in groups])
    n, k = len(sub), len(groups)
    eps2 = h / (n - 1)  # epsilon squared, as R's rcompanion and effectsize::rank_epsilon_squared
    fn = lambda *gs: stats.kruskal(*gs)[0] / (sum(map(len, gs)) - 1)
    lo, hi = _boot_ci(fn, [x for _, x in groups], seed=int(spec['options'].get('seed', 1)))
    main = apa.table(f'Kruskal-Wallis test of {o} by {g}', ['H', 'df', 'p', 'ε²', '95% CI'], [[apa.num(h), apa.df(k - 1), apa.p(p), apa.bounded(eps2), apa.ci(lo, hi, bound=True)]],
                     note='The CI is a percentile bootstrap.')
    desc = apa.table('Descriptive statistics', ['Group', 'n', 'Median', 'IQR'], [[lv, str(len(x)), apa.num(np.median(x)), apa.num(stats.iqr(x))] for lv, x in groups])
    text = f'{o} by {g} ({k} groups): H({k - 1}) = {apa.num(h)}, {apa.p_eq(p)}, ε² = {apa.bounded(eps2)}, 95% CI {apa.ci(lo, hi, bound=True)}.'
    m = {'H': h, 'df': k - 1, 'p': p, 'epsilon2': eps2, 'epsilon2_ci_low': lo, 'epsilon2_ci_high': hi, 'n': n}
    return _result(spec, 'Kruskal-Wallis', n, dropped, [desc, main], [],
                   {'stat': 'H', 'value': h, 'df': k - 1, 'p': p, 'effect': 'ε²', 'effect_value': eps2, 'ci': [lo, hi]}, text, m, warn)


def friedman(df, spec):
    o, w, s, sub, dropped, k = _long(df, spec)
    warn = []
    _one_sided_only_two(spec, warn)
    wide = sub.pivot(index=s, columns=w, values=o)
    chi, p = stats.friedmanchisquare(*[wide[c].to_numpy() for c in wide.columns])
    n = len(wide)
    kw = chi / (n * (k - 1))
    fn = lambda arr: stats.friedmanchisquare(*arr.T)[0] / (len(arr) * (k - 1))
    rng = np.random.default_rng(int(spec['options'].get('seed', 1)))
    a = wide.to_numpy()
    boots = [fn(a[rng.integers(0, n, n)]) for _ in range(2000)]
    lo, hi = float(np.quantile(boots, 0.025)), float(np.quantile(boots, 0.975))
    main = apa.table(f'Friedman test of {o} across {w}', ['χ²', 'df', 'p', "Kendall's W", '95% CI'], [[apa.num(chi), apa.df(k - 1), apa.p(p), apa.bounded(kw), apa.ci(lo, hi, bound=True)]],
                     note='The CI is a percentile bootstrap over subjects.')
    text = f'{o} across {w} ({k} conditions, {n} subjects): χ²({k - 1}) = {apa.num(chi)}, {apa.p_eq(p)}, W = {apa.bounded(kw)}, 95% CI {apa.ci(lo, hi, bound=True)}.'
    m = {'chi2': chi, 'df': k - 1, 'p': p, 'kendall_w': kw, 'kendall_w_ci_low': lo, 'kendall_w_ci_high': hi, 'n': n}
    desc = apa.table('Medians by condition', ['Condition', 'n', 'Median', 'IQR'], [[str(c), str(n), apa.num(wide[c].median()), apa.num(stats.iqr(wide[c]))] for c in wide.columns])
    return _result(spec, 'Friedman', n, dropped, [desc, main], [], {'stat': 'χ²', 'value': chi, 'df': k - 1, 'p': p, 'effect': "Kendall's W", 'effect_value': kw, 'ci': [lo, hi]}, text, m, warn)


# ---- categorical ----

def _crosstab(df, a, b):
    sub, dropped = _complete(df, [a, b])
    tab = pd.crosstab(sub[a].astype(str), sub[b].astype(str))
    return sub, tab, dropped


def _crosstab_table(tab, a, b):
    return apa.table(f'{a} by {b}', [f'{a} \\ {b}'] + [str(c) for c in tab.columns] + ['Total'],
                     [[str(i)] + [str(int(v)) for v in r] + [str(int(r.sum()))] for i, r in tab.iterrows()] + [['Total'] + [str(int(v)) for v in tab.sum()] + [str(int(tab.values.sum()))]])


def chi2_indep(df, spec):
    a, b = spec['outcome'], (spec['predictors'] or [''])[0]
    warn = []
    _one_sided_only_two(spec, warn)
    sub, tab, dropped = _crosstab(df, a, b)
    if min(tab.shape) < 2:
        raise SpecError('each variable needs at least two values')
    chi, p, dof, exp = stats.chi2_contingency(tab.values, correction=False)
    n = int(tab.values.sum())
    k = min(tab.shape)
    v = math.sqrt(chi / (n * (k - 1)))
    lo, hi = ci.v_ci(chi, dof, n, k)
    small = float((exp < 5).mean())
    asm = [{'name': 'Expected counts of at least 5', 'statistic': f'{(exp < 5).sum()} of {exp.size} cells below 5', 'p': None, 'ok': small <= 0.2,
            'note': '' if small <= 0.2 else "Many expected counts are small. Fisher's exact test (2 × 2) doesn't need them."}]
    b_ = bayes.contingency(tab.values) if _wants_bayes(spec) else None
    main = apa.table(f'Chi-square test of independence, {a} by {b}', ['χ²', 'df', 'p', "Cramér's V", '95% CI'] + (['BF₁₀'] if b_ else []),
                     [[apa.num(chi), apa.df(dof), apa.p(p), apa.bounded(v), apa.ci(lo, hi, bound=True)] + ([apa.bf(b_['bf10'])] if b_ else [])],
                     note='No continuity correction.' + (' The Bayes factor assumes joint multinomial sampling.' if b_ else ''))
    text = f'{a} by {b}: χ²({apa.df(dof)}, N = {n}) = {apa.num(chi)}, {apa.p_eq(p)}, V = {apa.bounded(v)}, 95% CI {apa.ci(lo, hi, bound=True)}{_bf_text(b_)}.'
    m = {'chi2': chi, 'df': dof, 'p': p, 'cramers_v': v, 'cramers_v_ci_low': lo, 'cramers_v_ci_high': hi, 'n': n}
    _bf_metrics(m, b_)
    return _result(spec, 'Chi-square test of independence', n, dropped, [_crosstab_table(tab, a, b), main], asm,
                   {'stat': 'χ²', 'value': chi, 'df': dof, 'p': p, 'effect': "Cramér's V", 'effect_value': v, 'ci': [lo, hi]}, text, m, warn, b_)


def chi2_gof(df, spec):
    a = spec['outcome']
    warn = []
    _one_sided_only_two(spec, warn)
    sub, dropped = _complete(df, [a])
    counts = sub[a].astype(str).value_counts().sort_index()
    exp_p = spec['options'].get('expected') or {}
    if exp_p:
        missing = [k for k in counts.index if k not in exp_p]
        if missing:
            raise SpecError(f'give an expected proportion for {missing[0]}')
        probs = np.array([float(exp_p[k]) for k in counts.index])
        probs = probs / probs.sum()
    else:
        probs = np.full(len(counts), 1 / len(counts))
    n = int(counts.sum())
    exp = probs * n
    chi, p = stats.chisquare(counts.values, exp)
    dof = len(counts) - 1
    w = math.sqrt(chi / n)
    lo, hi = ci.w_ci(chi, dof, n)
    main = apa.table(f'Chi-square goodness of fit, {a}', ['χ²', 'df', 'p', "Cohen's w", '95% CI'], [[apa.num(chi), apa.df(dof), apa.p(p), apa.num(w), apa.ci(lo, hi)]],
                     note='Expected: ' + ('the proportions given.' if exp_p else 'equal proportions.'))
    freq = apa.table(f'Counts of {a}', ['Value', 'Observed', 'Expected'], [[k, str(int(v)), apa.num(e, 1)] for (k, v), e in zip(counts.items(), exp)])
    text = f'{a}: χ²({dof}, N = {n}) = {apa.num(chi)}, {apa.p_eq(p)}, w = {apa.num(w)}, 95% CI {apa.ci(lo, hi)}.'
    m = {'chi2': chi, 'df': dof, 'p': p, 'cohen_w': w, 'cohen_w_ci_low': lo, 'cohen_w_ci_high': hi, 'n': n}
    asm = [{'name': 'Expected counts of at least 5', 'statistic': f'smallest {apa.num(exp.min(), 1)}', 'p': None, 'ok': bool(exp.min() >= 5), 'note': ''}]
    return _result(spec, 'Chi-square goodness of fit', n, dropped, [freq, main], asm, {'stat': 'χ²', 'value': chi, 'df': dof, 'p': p, 'effect': "Cohen's w", 'effect_value': w, 'ci': [lo, hi]}, text, m, warn)


def _two_by_two(df, spec):
    a, b = spec['outcome'], (spec['predictors'] or [''])[0]
    sub, tab, dropped = _crosstab(df, a, b)
    if tab.shape != (2, 2):
        raise SpecError(f'this test needs two values in each variable. {a} has {tab.shape[0]}, {b} has {tab.shape[1]}')
    return a, b, tab, dropped


def fisher(df, spec):
    a, b, tab, dropped = _two_by_two(df, spec)
    alt = _alt_r(spec['sided'])
    res = stats.fisher_exact(tab.values, alternative=alt)
    orr = stats.contingency.odds_ratio(tab.values, kind='conditional')
    c = orr.confidence_interval(0.95, alternative='two-sided')
    main = apa.table(f"Fisher's exact test, {a} by {b}", ['p', 'Odds ratio', '95% CI'], [[apa.p(res.pvalue), apa.num(orr.statistic), apa.ci(c.low, c.high)]],
                     note=f'{spec["sided"].capitalize()} test. The conditional maximum likelihood odds ratio, as R reports it.')
    text = f"{a} by {b} (N = {int(tab.values.sum())}): Fisher's exact {apa.p_eq(res.pvalue)}, OR = {apa.num(orr.statistic)}, 95% CI {apa.ci(c.low, c.high)}."
    m = {'p': res.pvalue, 'odds_ratio': orr.statistic, 'odds_ratio_ci_low': c.low, 'odds_ratio_ci_high': c.high, 'n': int(tab.values.sum())}
    return _result(spec, "Fisher's exact test", int(tab.values.sum()), dropped, [_crosstab_table(tab, a, b), main], [],
                   {'stat': 'p', 'value': res.pvalue, 'df': None, 'p': res.pvalue, 'effect': 'odds ratio', 'effect_value': orr.statistic, 'ci': [c.low, c.high]}, text, m, [])


def mcnemar(df, spec):
    a, b, tab, dropped = _two_by_two(df, spec)
    warn = []
    if list(tab.index) != list(tab.columns):
        warn.append(f'{a} and {b} have different values ({", ".join(tab.index)} and {", ".join(tab.columns)}). Rows and columns are paired in order.')
    n01, n10 = int(tab.values[0, 1]), int(tab.values[1, 0])
    m_ = n01 + n10
    if m_ == 0:
        raise SpecError('no pairs disagree, so there is nothing to test')
    chi = (abs(n01 - n10) - 1) ** 2 / m_
    p = float(stats.chi2.sf(chi, 1))
    p_exact = float(stats.binomtest(n01, m_, 0.5).pvalue)
    orr = n01 / n10 if n10 else math.inf
    bc = stats.binomtest(n01, m_, 0.5).proportion_ci(0.95, method='exact')
    lo, hi = bc.low / (1 - bc.low), (bc.high / (1 - bc.high) if bc.high < 1 else math.inf)
    main = apa.table(f'McNemar test, {a} against {b}', ['χ²', 'df', 'p', 'Exact p', 'Odds ratio', '95% CI'],
                     [[apa.num(chi), '1', apa.p(p), apa.p(p_exact), apa.num(orr), apa.ci(lo, hi)]],
                     note=f'With continuity correction, as R. The odds ratio is {n01}/{n10}, the discordant pairs. The exact p and CI are binomial.')
    _one_sided_only_two(spec, warn)
    text = f'{a} against {b} ({int(tab.values.sum())} pairs, {m_} discordant): χ²(1) = {apa.num(chi)}, {apa.p_eq(p)}, OR = {apa.num(orr)}, 95% CI {apa.ci(lo, hi)}.'
    m = {'chi2': chi, 'p': p, 'p_exact': p_exact, 'odds_ratio': orr, 'odds_ratio_ci_low': lo, 'odds_ratio_ci_high': hi, 'n': int(tab.values.sum())}
    return _result(spec, 'McNemar test', int(tab.values.sum()), dropped, [_crosstab_table(tab, a, b), main], [],
                   {'stat': 'χ²', 'value': chi, 'df': 1, 'p': p, 'effect': 'odds ratio', 'effect_value': orr, 'ci': [lo, hi]}, text, m, warn)


def binom(df, spec):
    a = spec['outcome']
    sub, dropped = _complete(df, [a])
    vals = sub[a].astype(str)
    levels = sorted(vals.unique())
    succ = str(spec['options'].get('success') or '')
    if not succ:
        if len(levels) != 2:
            raise SpecError(f'{a} has {len(levels)} values. Say which one counts as a success')
        succ = levels[-1]
    if succ not in levels:
        raise SpecError(f'{a} has no value {succ}')
    k, n = int((vals == succ).sum()), len(vals)
    p0 = float(spec['options'].get('p0', 0.5) or 0.5)
    alt = _alt_r(spec['sided'])
    res = stats.binomtest(k, n, p0, alternative=alt)
    c = res.proportion_ci(0.95, method='exact')
    h = 2 * math.asin(math.sqrt(k / n)) - 2 * math.asin(math.sqrt(p0))
    b = bayes.binom(k, n, p0, alt) if _wants_bayes(spec) else None
    main = apa.table(f'Binomial test of {a} = {succ} against {p0:g}', ['k', 'n', 'Proportion', '95% CI', 'p', "Cohen's h"] + (['BF₁₀'] if b else []),
                     [[str(k), str(n), apa.bounded(k / n), apa.ci(c.low, c.high, bound=True), apa.p(res.pvalue), apa.num(h)] + ([apa.bf(b['bf10'])] if b else [])],
                     note=f'{spec["sided"].capitalize()} test. Clopper-Pearson CI.')
    text = f'{k} of {n} ({apa.bounded(k / n)}, 95% CI {apa.ci(c.low, c.high, bound=True)}) were {succ}, against {p0:g}: {apa.p_eq(res.pvalue)}, h = {apa.num(h)}{_bf_text(b)}.'
    m = {'k': k, 'n': n, 'proportion': k / n, 'proportion_ci_low': c.low, 'proportion_ci_high': c.high, 'p': res.pvalue, 'cohen_h': h}
    _bf_metrics(m, b)
    return _result(spec, 'Binomial test', n, dropped, [main], [], {'stat': 'k', 'value': k, 'df': None, 'p': res.pvalue, 'effect': "Cohen's h", 'effect_value': h, 'ci': [c.low, c.high]}, text, m, [], b)


# ---- correlation ----

def _corr(df, spec, method):
    a, b = spec['outcome'], (spec['predictors'] or [''])[0]
    sub, dropped = _complete(df, [a, b])
    x, y = _numeric(sub, a).to_numpy(), _numeric(sub, b, 'second variable').to_numpy()
    n = len(x)
    if n < 4:
        raise SpecError('too few pairs')
    alt = _alt_r(spec['sided'])
    if method == 'pearson':
        res = stats.pearsonr(x, y, alternative=alt)
        r, p = res.statistic, res.pvalue
        lo, hi = ci.r_ci(r, n)
        label, sym = 'Pearson correlation', 'r'
    elif method == 'spearman':
        res = stats.spearmanr(x, y, alternative=alt)
        r, p = res.statistic, res.pvalue
        lo, hi = ci.r_ci(r, n, se_scale=math.sqrt(1 + r ** 2 / 2))  # Bonett and Wright
        label, sym = 'Spearman correlation', 'rₛ'
    else:
        res = stats.kendalltau(x, y, alternative=alt)
        r, p = res.statistic, res.pvalue
        lo, hi = ci.r_ci(r, n, se_scale=math.sqrt(0.437))  # Fieller, Hartley and Pearson
        label, sym = 'Kendall correlation', 'τ'
    b_ = bayes.corr(r, n, spec['prior_scale'] if spec['prior_scale'] != 0.707 else 1.0, alt) if (method == 'pearson' and _wants_bayes(spec)) else None
    main = apa.table(f'{label}, {a} and {b}', [sym, '95% CI', 'p', 'n'] + (['BF₁₀'] if b_ else []),
                     [[apa.bounded(r), apa.ci(lo, hi, bound=True), apa.p(p), str(n)] + ([apa.bf(b_['bf10'])] if b_ else [])],
                     note=f'{spec["sided"].capitalize()} test. ' + {'pearson': 'CI by Fisher z.', 'spearman': 'CI by Fisher z with the Bonett-Wright SE.', 'kendall': 'CI by Fisher z with the Fieller SE.'}[method])
    text = f'{a} and {b}: {sym}({n - 2}) = {apa.bounded(r)}, 95% CI {apa.ci(lo, hi, bound=True)}, {apa.p_eq(p)}{_bf_text(b_)}.'
    m = {'r': r, 'r_ci_low': lo, 'r_ci_high': hi, 'p': p, 'n': n}
    _bf_metrics(m, b_)
    asm = []
    if method == 'pearson':
        asm = [_shapiro(a, x), _shapiro(b, y)]
    return _result(spec, label, n, dropped, [_desc_table([_desc_row(a, x), _desc_row(b, y)], 'Descriptive statistics'), main], asm,
                   {'stat': sym, 'value': r, 'df': n - 2, 'p': p, 'effect': sym, 'effect_value': r, 'ci': [lo, hi]}, text, m, [], b_)


def pearson(df, spec):
    return _corr(df, spec, 'pearson')


def spearman(df, spec):
    return _corr(df, spec, 'spearman')


def kendall(df, spec):
    return _corr(df, spec, 'kendall')


def partial_corr(df, spec):
    a, b = spec['outcome'], (spec['predictors'] or [''])[0]
    cov = [c for c in spec['covariates'] if c]
    if not cov:
        raise SpecError('pick at least one variable to control for')
    sub, dropped = _complete(df, [a, b] + cov)
    for c in [a, b] + cov:
        _numeric(sub, c)
    sub = sub.astype({c: float for c in [a, b] + cov})
    res = pg.partial_corr(data=sub, x=a, y=b, covar=cov, alternative=_alt_r(spec['sided']))
    r, p, n = float(res['r'].iloc[0]), float(res['p_val'].iloc[0] if 'p_val' in res else res['p-val'].iloc[0]), len(sub)
    lo, hi = ci.r_ci(r, n - len(cov))
    main = apa.table(f'Partial correlation of {a} and {b}, controlling for {", ".join(cov)}', ['r', '95% CI', 'p', 'n'], [[apa.bounded(r), apa.ci(lo, hi, bound=True), apa.p(p), str(n)]],
                     note=f'{spec["sided"].capitalize()} test. CI by Fisher z with n − {len(cov)}.')
    text = f'{a} and {b}, controlling for {", ".join(cov)}: r({n - 2 - len(cov)}) = {apa.bounded(r)}, 95% CI {apa.ci(lo, hi, bound=True)}, {apa.p_eq(p)}.'
    m = {'r': r, 'r_ci_low': lo, 'r_ci_high': hi, 'p': p, 'n': n}
    return _result(spec, 'Partial correlation', n, dropped, [main], [], {'stat': 'r', 'value': r, 'df': n - 2 - len(cov), 'p': p, 'effect': 'partial r', 'effect_value': r, 'ci': [lo, hi]}, text, m, [])


# ---- regression ----

def _design(sub, preds):
    X = pd.get_dummies(sub[preds], drop_first=True, dtype=float)
    return X


def linreg(df, spec):
    import statsmodels.api as sm
    o = spec['outcome']
    preds = [p for p in spec['predictors'] if p]
    if not preds:
        raise SpecError('pick at least one predictor')
    warn = []
    sub, dropped = _complete(df, [o] + preds)
    y = _numeric(sub, o).to_numpy()
    X = _design(sub, preds)
    fit = sm.OLS(y, sm.add_constant(X)).fit()
    n, k = len(y), X.shape[1]
    ci_ = fit.conf_int(0.05)
    sd_y = y.std(ddof=1)
    rows = []
    for name in fit.params.index:
        beta = '' if name == 'const' else apa.num(fit.params[name] * X[name].std(ddof=1) / sd_y)
        rows.append([('(Intercept)' if name == 'const' else name), apa.num(fit.params[name]), apa.num(fit.bse[name]), beta, apa.num(fit.tvalues[name]), apa.p(fit.pvalues[name]),
                     apa.ci(ci_.loc[name, 0], ci_.loc[name, 1])])
    r2 = fit.rsquared
    f2 = r2 / (1 - r2) if r2 < 1 else math.inf
    lo, hi = ci.eta2_ci(fit.fvalue, k, n - k - 1)  # R² CI by inverting the noncentral F
    coef = apa.table(f'Linear regression of {o}', ['Predictor', 'B', 'SE', 'β', 't', 'p', '95% CI (B)'], rows,
                     note=f'R² = {apa.bounded(r2)}, 95% CI {apa.ci(lo, hi, bound=True)}, adjusted R² = {apa.bounded(fit.rsquared_adj)}. F({k}, {n - k - 1}) = {apa.num(fit.fvalue)}, {apa.p_eq(fit.f_pvalue)}.')
    if spec['sided'] != 'two-sided':
        warn.append('Coefficient p values are two-sided.')
    b = bayes.regression(n, k, r2) if _wants_bayes(spec) else None
    tables = [coef]
    post = None
    if b:
        post = bayes.regression_posterior(X.to_numpy(dtype=float), y.astype(float))
        rows = [[c, apa.num(md), apa.ci(lo_, hi_)] for c, md, (lo_, hi_) in zip(X.columns, post['median'], post['ci'])]
        tables.append(apa.table(f'Posterior of the slopes of {o}', ['Predictor', 'Median', '95% credible interval'], rows,
                                note=f'Zellner-Siow prior, scale {math.sqrt(2) / 4:.3f}, as BayesFactor\'s lmBF. The slopes shrink toward 0 by g/(1 + g), median {apa.num(post["shrink"])}. 40,000 draws, seed 1.'))
    # Diagnostics.
    from statsmodels.stats.diagnostic import het_breuschpagan
    from statsmodels.stats.outliers_influence import variance_inflation_factor
    bp = het_breuschpagan(fit.resid, sm.add_constant(X))
    asm = [_shapiro('of the residuals', fit.resid),
           {'name': 'Equal residual variance (Breusch-Pagan)', 'statistic': f'LM = {apa.num(bp[0])}', 'p': float(bp[1]), 'ok': bool(bp[1] >= 0.05),
            'note': '' if bp[1] >= 0.05 else 'Residual spread changes with the predictors. Robust standard errors would help.'}]
    if k > 1:
        Xc = sm.add_constant(X).to_numpy()
        vifs = [variance_inflation_factor(Xc, i + 1) for i in range(k)]
        worst = max(vifs)
        asm.append({'name': 'Collinearity (largest VIF)', 'statistic': f'VIF = {apa.num(worst)}', 'p': None, 'ok': bool(worst < 5),
                    'note': '' if worst < 5 else 'Predictors overlap strongly. Their separate coefficients are unstable.'})
    cooks = fit.get_influence().cooks_distance[0]
    big = int((cooks > 4 / n).sum())
    asm.append({'name': "Influential points (Cook's D > 4/n)", 'statistic': f'{big} of {n}', 'p': None, 'ok': big <= max(1, 0.05 * n), 'note': ''})
    text = f'{o} on {", ".join(preds)}: R² = {apa.bounded(r2)}, F({k}, {n - k - 1}) = {apa.num(fit.fvalue)}, {apa.p_eq(fit.f_pvalue)}{_bf_text(b)}.'
    m = {'R2': r2, 'R2_adj': fit.rsquared_adj, 'R2_ci_low': lo, 'R2_ci_high': hi, 'F': fit.fvalue, 'df1': k, 'df2': n - k - 1, 'p': fit.f_pvalue, 'f2': f2, 'n': n}
    for name in fit.params.index:
        key = 'intercept' if name == 'const' else name
        m[f'coef.{key}'] = fit.params[name]
        m[f'p.{key}'] = fit.pvalues[name]
    _bf_metrics(m, b)
    if post:
        for c, md, (lo_, hi_) in zip(X.columns, post['median'], post['ci']):
            m[f'post.{c}'], m[f'post_low.{c}'], m[f'post_high.{c}'] = md, lo_, hi_
    return _result(spec, 'Linear regression', n, dropped, tables, asm,
                   {'stat': 'F', 'value': fit.fvalue, 'df': [k, n - k - 1], 'p': fit.f_pvalue, 'effect': 'R²', 'effect_value': r2, 'ci': [lo, hi]}, text, m, warn, b)


def lmm(df, spec):
    """A linear mixed model: fixed predictors, a random intercept per group, and optionally a
    random slope for one predictor. REML, as lme4's lmer. Wald z tests, as statsmodels."""
    import warnings
    import statsmodels.api as sm
    from statsmodels.regression.mixed_linear_model import MixedLM
    o, g = spec['outcome'], spec.get('subject') or ''
    preds = [p for p in spec['predictors'] if p]
    if not preds:
        raise SpecError('pick at least one fixed predictor')
    if not g:
        raise SpecError('pick the grouping variable, such as the subject id')
    slope = str(spec['options'].get('slope') or '').strip()
    if slope and slope not in preds:
        raise SpecError(f'the random slope ({slope}) must be one of the fixed predictors')
    warn = []
    sub, dropped = _complete(df, [o, g] + preds)
    y = _numeric(sub, o).astype(float).to_numpy()
    X = _design(sub, preds)
    if slope and slope not in X.columns:
        raise SpecError(f'a random slope needs a numeric predictor, and {slope} is categorical')
    Xc = sm.add_constant(X, has_constant='add')
    groups = sub[g].astype(str).to_numpy()
    k = len(set(groups))
    if k < 3:
        raise SpecError(f'{g} has {k} groups. A random effect needs several, and five or more to estimate its variance well')
    Z = np.column_stack([np.ones(len(y))] + ([X[slope].to_numpy(dtype=float)] if slope else []))
    model = MixedLM(y, Xc.to_numpy(dtype=float), groups, exog_re=Z)
    fit, caught = None, []
    # BFGS, statsmodels' default, then the others if it fails or doesn't converge.
    for method in ('bfgs', 'lbfgs', 'nm'):
        with warnings.catch_warnings(record=True) as got:
            warnings.simplefilter('always')
            try:
                f = model.fit(reml=True, method=method)
            except (np.linalg.LinAlgError, ValueError):
                continue
        if fit is None or (f.converged and not fit.converged):
            fit, caught = f, got
        if f.converged:
            break
    if fit is None:
        raise SpecError('the model could not be fitted. Check that the predictors vary within and between groups')
    converged = bool(getattr(fit, 'converged', True)) and not any('converge' in str(w.message).lower() for w in caught)
    if any('boundary' in str(w.message).lower() or 'singular' in str(w.message).lower() for w in caught):
        warn.append('A random-effect variance is at or near zero (a singular fit). The model is simpler than it looks: consider dropping that term.')
    names = ['(Intercept)'] + list(X.columns)
    fe = fit.fe_params
    se = fit.bse_fe
    zs = fe / se
    ps = 2 * stats.norm.sf(np.abs(zs))
    rows = []
    m = {}
    for i, name in enumerate(names):
        lo, hi = fe[i] - 1.959963984540054 * se[i], fe[i] + 1.959963984540054 * se[i]
        rows.append([name, apa.num(fe[i]), apa.num(se[i]), apa.num(zs[i]), apa.p(ps[i]), apa.ci(lo, hi)])
        key = 'intercept' if i == 0 else name
        m[f'coef.{key}'], m[f'se.{key}'], m[f'p.{key}'] = fe[i], se[i], ps[i]
    cov = np.asarray(fit.cov_re)
    resid_var = float(fit.scale)
    re_rows = [[f'{g}: intercept', apa.num(cov[0, 0]), apa.num(math.sqrt(max(cov[0, 0], 0)))]]
    m['var.intercept'], m['var.residual'] = float(cov[0, 0]), resid_var
    if slope:
        corr = cov[0, 1] / math.sqrt(cov[0, 0] * cov[1, 1]) if cov[0, 0] > 0 and cov[1, 1] > 0 else float('nan')
        re_rows.append([f'{g}: slope of {slope}', apa.num(cov[1, 1]), apa.num(math.sqrt(max(cov[1, 1], 0)))])
        m['var.slope'], m['corr.intercept_slope'] = float(cov[1, 1]), corr
    re_rows.append(['Residual', apa.num(resid_var), apa.num(math.sqrt(resid_var))])
    icc = cov[0, 0] / (cov[0, 0] + resid_var)
    m.update({'icc': icc, 'n': len(y), 'groups': k, 'loglik_reml': float(fit.llf)})
    form = f'{o} ~ {" + ".join(preds)} + (1{" + " + slope if slope else ""} | {g})'
    fixed = apa.table(f'Fixed effects: {form}', ['Term', 'B', 'SE', 'z', 'p', '95% CI'], rows,
                      note=f'REML, as lme4\'s lmer. Wald z tests and CIs, as statsmodels. Satterthwaite df (lmerTest) give slightly larger p values with few groups. {len(y)} observations in {k} groups.')
    rand = apa.table('Random effects', ['Term', 'Variance', 'SD'], re_rows,
                     note=(f'Correlation of intercept and slope: {apa.num(m["corr.intercept_slope"])}. ' if slope else '') + f'Intraclass correlation (intercept variance over intercept plus residual): {apa.bounded(icc)}.')
    if spec['sided'] != 'two-sided':
        warn.append('The p values are two-sided.')
    try:
        resid = y - fit.fittedvalues
    except ValueError:  # a singular random-effects covariance: use the fixed part
        resid = y - Xc.to_numpy(dtype=float) @ np.asarray(fe)
    asm = [{'name': 'The model converged', 'statistic': 'yes' if converged else 'no', 'p': None, 'ok': converged,
            'note': '' if converged else 'Estimates may be wrong. Rescale the predictors or simplify the random effects.'},
           _shapiro('of the residuals', np.asarray(resid))]
    first = names[1]
    lo, hi = fe[1] - 1.959963984540054 * se[1], fe[1] + 1.959963984540054 * se[1]
    text = f'{form}: B({first}) = {apa.num(fe[1])}, SE = {apa.num(se[1])}, z = {apa.num(zs[1])}, {apa.p_eq(ps[1])}, 95% CI {apa.ci(lo, hi)}. ICC = {apa.bounded(icc)}.'
    return _result(spec, 'Linear mixed model', len(y), dropped, [fixed, rand], asm,
                   {'stat': 'z', 'value': float(zs[1]), 'df': None, 'p': float(ps[1]), 'effect': 'B', 'effect_value': float(fe[1]), 'ci': [float(lo), float(hi)]}, text, m, warn)


def logreg(df, spec):
    import statsmodels.api as sm
    o = spec['outcome']
    preds = [p for p in spec['predictors'] if p]
    if not preds:
        raise SpecError('pick at least one predictor')
    warn = []
    sub, dropped = _complete(df, [o] + preds)
    vals = sub[o].astype(str)
    levels = sorted(vals.unique())
    succ = str(spec['options'].get('success') or '')
    if not succ:
        if len(levels) != 2:
            raise SpecError(f'{o} needs two values for logistic regression. It has {len(levels)}')
        succ = levels[-1]
    y = (vals == succ).astype(float).to_numpy()
    X = _design(sub, preds)
    try:
        fit = sm.Logit(y, sm.add_constant(X)).fit(disp=0, method='newton', maxiter=200, tol=1e-12)
    except Exception as e:  # perfect separation and singular matrices
        raise SpecError(f"the model can't be fitted: {e}") from None
    ci_ = fit.conf_int(0.05)
    rows = [[('(Intercept)' if nm == 'const' else nm), apa.num(fit.params[nm]), apa.num(fit.bse[nm]), apa.num(fit.tvalues[nm]), apa.p(fit.pvalues[nm]),
             apa.num(math.exp(fit.params[nm])), apa.ci(math.exp(ci_.loc[nm, 0]), math.exp(ci_.loc[nm, 1]))] for nm in fit.params.index]
    lr, lr_p, k = fit.llr, fit.llr_pvalue, X.shape[1]
    n = len(y)
    nag = (1 - math.exp((fit.llnull - fit.llf) * 2 / n)) / (1 - math.exp(fit.llnull * 2 / n))
    coef = apa.table(f'Logistic regression of {o} = {succ}', ['Predictor', 'B', 'SE', 'z', 'p', 'Odds ratio', '95% CI (OR)'], rows,
                     note=f'χ²({k}) = {apa.num(lr)}, {apa.p_eq(lr_p)}, Nagelkerke R² = {apa.bounded(nag)}. Wald CIs.')
    if spec['sided'] != 'two-sided':
        warn.append('Coefficient p values are two-sided.')
    text = f'{o} = {succ} on {", ".join(preds)}: χ²({k}) = {apa.num(lr)}, {apa.p_eq(lr_p)}, Nagelkerke R² = {apa.bounded(nag)}.'
    m = {'chi2': lr, 'df': k, 'p': lr_p, 'nagelkerke_r2': nag, 'n': n}
    for nm in fit.params.index:
        key = 'intercept' if nm == 'const' else nm
        m[f'coef.{key}'] = fit.params[nm]
        m[f'or.{key}'] = math.exp(fit.params[nm])
        m[f'p.{key}'] = fit.pvalues[nm]
    first = [nm for nm in fit.params.index if nm != 'const'][0]
    eff, elo, ehi = math.exp(fit.params[first]), math.exp(ci_.loc[first, 0]), math.exp(ci_.loc[first, 1])
    events = int(min(y.sum(), n - y.sum()))
    asm = [{'name': 'Events per predictor', 'statistic': f'{events / k:.1f}', 'p': None, 'ok': events / k >= 10,
            'note': '' if events / k >= 10 else 'Fewer than 10 of the rarer outcome per predictor. Estimates may be biased.'}]
    return _result(spec, 'Logistic regression', n, dropped, [coef], asm,
                   {'stat': 'χ²', 'value': lr, 'df': k, 'p': lr_p, 'effect': f'odds ratio ({first})', 'effect_value': eff, 'ci': [elo, ehi]}, text, m, warn)


# ---- equivalence ----

def _tost(x, y, low, high, paired):
    """Two one-sided Welch (or paired) t-tests against raw bounds."""
    if paired:
        d = x - y
        n = len(d)
        se, dfree, diff = d.std(ddof=1) / math.sqrt(n), n - 1, d.mean()
    else:
        n1, n2 = len(x), len(y)
        v1, v2 = x.var(ddof=1) / n1, y.var(ddof=1) / n2
        se = math.sqrt(v1 + v2)
        dfree = (v1 + v2) ** 2 / (v1 ** 2 / (n1 - 1) + v2 ** 2 / (n2 - 1))
        diff = x.mean() - y.mean()
    t_lo, t_hi = (diff - low) / se, (diff - high) / se
    p_lo, p_hi = stats.t.sf(t_lo, dfree), stats.t.cdf(t_hi, dfree)
    return diff, se, dfree, t_lo, t_hi, p_lo, p_hi


def _tost_bounds(spec, x, y, paired):
    bound = spec['options'].get('bound')
    if bound in (None, ''):
        raise SpecError('give the equivalence bound: the smallest effect of interest')
    bound = abs(float(bound))
    if spec['options'].get('bound_type', 'd') == 'raw':
        return -bound, bound, f'±{bound:g} raw units'
    if paired:
        sd = (x - y).std(ddof=1)
    else:
        n1, n2 = len(x), len(y)
        sd = math.sqrt(((n1 - 1) * x.var(ddof=1) + (n2 - 1) * y.var(ddof=1)) / (n1 + n2 - 2))
    return -bound * sd, bound * sd, f'd = ±{bound:g} (±{bound * sd:.3g} raw)'


def _tost_result(spec, name, x, y, labels, paired, dropped):
    low, high, btxt = _tost_bounds(spec, x, y, paired)
    diff, se, dfree, t_lo, t_hi, p_lo, p_hi = _tost(x, y, low, high, paired)
    p = max(p_lo, p_hi)
    alpha = spec['alpha']
    q = stats.t.ppf(1 - alpha, dfree)
    c_lo, c_hi = diff - q * se, diff + q * se
    main = apa.table(f'{name}: {labels[0]} minus {labels[1]}', ['M diff', f'{int(round((1 - 2 * alpha) * 100))}% CI', 'Lower test t', 'Upper test t', 'df', 'p (TOST)'],
                     [[apa.num(diff), apa.ci(c_lo, c_hi), apa.num(t_lo), apa.num(t_hi), apa.df(dfree), apa.p(p)]],
                     note=f'Equivalence bounds {btxt}. The difference is equivalent when both one-sided tests are significant, that is, the {int(round((1 - 2 * alpha) * 100))}% CI lies inside the bounds.')
    eq = p < alpha
    t_bind = t_lo if p_lo >= p_hi else t_hi  # the one-sided test with the larger p decides
    text = f'{labels[0]} minus {labels[1]}: M diff = {apa.num(diff)}, {int(round((1 - 2 * alpha) * 100))}% CI {apa.ci(c_lo, c_hi)}, bounds {btxt}: t({apa.df(dfree)}) = {apa.num(t_bind)}, {apa.p_eq(p)}. The difference is {"" if eq else "not shown to be "}within the bounds.'
    m = {'mean_diff': diff, 'ci_low': c_lo, 'ci_high': c_hi, 't_lower': t_lo, 't_upper': t_hi, 'p_lower': p_lo, 'p_upper': p_hi, 'df': dfree, 'p': p, 'bound_low': low, 'bound_high': high, 'n': len(x) + (0 if paired else len(y))}
    return _result(spec, name, m['n'], dropped, [main], [], {'stat': 't', 'value': t_bind, 'df': dfree, 'p': p, 'effect': 'M diff', 'effect_value': diff, 'ci': [c_lo, c_hi]}, text, m, [])


def tost_ind(df, spec):
    o, g, a, b_, x, y, dropped = _groups_of(df, spec)
    r = _tost_result(spec, 'Equivalence test (TOST), Welch', x, y, [str(a), str(b_)], False, dropped)
    r['tables'].insert(0, _desc_table([_desc_row(str(a), x), _desc_row(str(b_), y)]))
    return r


def tost_paired(df, spec):
    o = spec['outcome']
    o2 = (spec['predictors'] or [''])[0]
    sub, dropped = _complete(df, [o, o2])
    x, y = _numeric(sub, o).to_numpy(), _numeric(sub, o2, 'second measure').to_numpy()
    r = _tost_result(spec, 'Equivalence test (TOST), paired', x, y, [o, o2], True, dropped)
    r['tables'].insert(0, _desc_table([_desc_row(o, x), _desc_row(o2, y)]))
    return r


# ---- comparing models ----

def cv_ttest(df, spec):
    """Nadeau and Bengio's corrected resampled t-test: scores of two models on the same folds."""
    o, m_, f = spec['outcome'], (spec['predictors'] or [''])[0], spec.get('subject', '')
    if not f:
        raise SpecError('pick the fold (or seed) variable that pairs the scores')
    ratio = spec['options'].get('test_ratio')
    if ratio in (None, ''):
        raise SpecError('give the test-to-training size ratio, such as 0.25 for 5-fold cross-validation (1/4)')
    ratio = float(ratio)
    sub, dropped = _complete(df, [o, m_, f])
    _numeric(sub, o)
    a, b_ = _two_groups(sub, m_, spec['options'].get('levels'))
    wide = sub[sub[m_].isin([a, b_])].pivot_table(index=f, columns=m_, values=o, aggfunc='mean').dropna()
    d = (wide[a] - wide[b_]).to_numpy(dtype=float)
    k = len(d)
    if k < 2:
        raise SpecError('need at least two folds scored by both models')
    var = d.var(ddof=1)
    se = math.sqrt((1 / k + ratio) * var)
    t = d.mean() / se if se > 0 else math.inf
    alt = _alt_r(spec['sided'])
    p = {'two-sided': 2 * stats.t.sf(abs(t), k - 1), 'greater': stats.t.sf(t, k - 1), 'less': stats.t.cdf(t, k - 1)}[alt]
    q = stats.t.ppf(0.975, k - 1)
    lo, hi = d.mean() - q * se, d.mean() + q * se
    naive_t = d.mean() / math.sqrt(var / k) if var > 0 else math.inf
    main = apa.table(f'Corrected resampled t-test of {o}, {a} minus {b_}', ['M diff', '95% CI', 't', 'df', 'p', 'Uncorrected t'],
                     [[apa.num(d.mean(), 4), apa.ci(lo, hi, 4), apa.num(t), str(k - 1), apa.p(p), apa.num(naive_t)]],
                     note=f'Nadeau and Bengio (2003): the variance is scaled by 1/k + {ratio:g} (test/train size), because folds share training data. The uncorrected t overstates the evidence.')
    text = f'{o}, {a} minus {b_} over {k} folds: M diff = {apa.num(d.mean(), 4)}, 95% CI {apa.ci(lo, hi, 4)}, corrected t({k - 1}) = {apa.num(t)}, {apa.p_eq(p)}.'
    m = {'mean_diff': d.mean(), 'ci_low': lo, 'ci_high': hi, 't': t, 'df': k - 1, 'p': p, 't_uncorrected': naive_t, 'folds': k}
    return _result(spec, 'Corrected resampled t-test', k, dropped, [_desc_table([_desc_row(str(a), wide[a]), _desc_row(str(b_), wide[b_])], 'Scores by model'), main], [],
                   {'stat': 't', 'value': t, 'df': k - 1, 'p': p, 'effect': 'M diff', 'effect_value': d.mean(), 'ci': [lo, hi]}, text, m, [])


def bootstrap(df, spec):
    o, g, a, b_, x, y, dropped = _groups_of(df, spec)
    n_boot = int(spec['options'].get('n_boot', 10000) or 10000)
    seed = int(spec['options'].get('seed', 1) or 1)
    res = stats.bootstrap((x, y), lambda u, v, axis=-1: np.mean(u, axis=axis) - np.mean(v, axis=axis), n_resamples=n_boot, method='BCa',
                          random_state=np.random.default_rng(seed), vectorized=True)
    diff = x.mean() - y.mean()
    lo, hi = res.confidence_interval.low, res.confidence_interval.high
    main = apa.table(f'Bootstrap CI of the difference in mean {o}, {a} minus {b_}', ['M diff', '95% CI (BCa)', 'Bootstrap SE', 'Resamples'],
                     [[apa.num(diff, 4), apa.ci(lo, hi, 4), apa.num(res.standard_error, 4), str(n_boot)]], note=f'Each group resampled on its own. BCa acceleration by the jackknife within groups (Efron and Tibshirani, 1993, eq. 14.39). Seed {seed}. No p value: read the interval.')
    text = f'{o}, {a} minus {b_}: M diff = {apa.num(diff, 4)}, 95% BCa bootstrap CI {apa.ci(lo, hi, 4)} ({n_boot} resamples).'
    m = {'mean_diff': diff, 'ci_low': lo, 'ci_high': hi, 'se': res.standard_error, 'n': len(x) + len(y)}
    return _result(spec, 'Bootstrap CI of a difference', len(x) + len(y), dropped, [_desc_table([_desc_row(str(a), x), _desc_row(str(b_), y)]), main], [],
                   {'stat': None, 'value': None, 'df': None, 'p': None, 'effect': 'M diff', 'effect_value': diff, 'ci': [lo, hi]}, text, m, [])


# ---- reliability ----

def cronbach(df, spec):
    items = [i for i in spec['predictors'] if i]
    if len(items) < 2:
        raise SpecError('pick two or more items')
    sub, dropped = _complete(df, items)
    for i in items:
        _numeric(sub, i, 'item')
    sub = sub.astype(float)
    a, (lo, hi) = pg.cronbach_alpha(data=sub, ci=0.95)
    drop = []
    for i in items:
        rest = [j for j in items if j != i]
        ad = pg.cronbach_alpha(data=sub[rest])[0] if len(rest) > 1 else float('nan')
        r_it = stats.pearsonr(sub[i], sub[rest].sum(axis=1)).statistic
        drop.append([i, apa.num(sub[i].mean()), apa.num(sub[i].std(ddof=1)), apa.bounded(r_it), apa.bounded(ad)])
    main = apa.table("Cronbach's alpha", ['α', '95% CI', 'Items', 'n'], [[apa.bounded(a), apa.ci(lo, hi, bound=True), str(len(items)), str(len(sub))]], note='Listwise: rows missing any item are left out. CI by Feldt\'s method.')
    it = apa.table('Item statistics', ['Item', 'M', 'SD', 'Item-rest r', 'α if dropped'], drop)
    text = f'{len(items)} items, n = {len(sub)}: α = {apa.bounded(a)}, 95% CI {apa.ci(lo, hi, bound=True)}.'
    m = {'alpha': a, 'alpha_ci_low': lo, 'alpha_ci_high': hi, 'items': len(items), 'n': len(sub)}
    return _result(spec, "Cronbach's alpha", len(sub), dropped, [main, it], [], {'stat': None, 'value': None, 'df': None, 'p': None, 'effect': 'α', 'effect_value': a, 'ci': [lo, hi]}, text, m, [])


def kappa(df, spec):
    a, b = spec['outcome'], (spec['predictors'] or [''])[0]
    sub, dropped = _complete(df, [a, b])
    cats = sorted(set(sub[a].astype(str)) | set(sub[b].astype(str)))
    tab = pd.crosstab(pd.Categorical(sub[a].astype(str), categories=cats), pd.Categorical(sub[b].astype(str), categories=cats), dropna=False)
    from statsmodels.stats.inter_rater import cohens_kappa
    res = cohens_kappa(tab.values)
    k_, lo, hi = float(res.kappa), float(res.kappa_low), float(res.kappa_upp)
    z = res.kappa / res.std_kappa0 if res.std_kappa0 else math.inf
    p = float(2 * stats.norm.sf(abs(z)))
    n = int(tab.values.sum())
    agree = float(np.trace(tab.values) / n)
    main = apa.table(f"Cohen's kappa, {a} and {b}", ['κ', '95% CI', 'z', 'p', 'Agreement', 'n'], [[apa.bounded(k_), apa.ci(lo, hi, bound=True), apa.num(z), apa.p(p), apa.bounded(agree), str(n)]],
                     note='Unweighted. The CI uses the asymptotic SE. The p tests against κ = 0.')
    tabt = apa.table(f'{a} by {b}', [f'{a} \\ {b}'] + cats, [[c] + [str(int(v)) for v in row] for c, row in zip(cats, tab.values)])
    text = f'{a} and {b} (n = {n}): κ = {apa.bounded(k_)}, 95% CI {apa.ci(lo, hi, bound=True)}, agreement {apa.bounded(agree)}.'
    m = {'kappa': k_, 'kappa_ci_low': lo, 'kappa_ci_high': hi, 'z': z, 'p': p, 'agreement': agree, 'n': n}
    return _result(spec, "Cohen's kappa", n, dropped, [tabt, main], [], {'stat': 'z', 'value': z, 'df': None, 'p': p, 'effect': 'κ', 'effect_value': k_, 'ci': [lo, hi]}, text, m, [])


TESTS = {
    'ttest_one': ttest_one, 'ttest_paired': ttest_paired, 'ttest_ind': ttest_ind,
    'anova_oneway': anova_oneway, 'anova_factorial': anova_factorial, 'rm_anova': rm_anova, 'ancova': ancova,
    'mwu': mwu, 'wilcoxon': wilcoxon, 'kruskal': kruskal, 'friedman': friedman,
    'chi2_indep': chi2_indep, 'chi2_gof': chi2_gof, 'fisher': fisher, 'mcnemar': mcnemar, 'binom': binom,
    'pearson': pearson, 'spearman': spearman, 'kendall': kendall, 'partial_corr': partial_corr,
    'linreg': linreg, 'lmm': lmm, 'logreg': logreg, 'tost_ind': tost_ind, 'tost_paired': tost_paired,
    'cv_ttest': cv_ttest, 'bootstrap': bootstrap, 'cronbach': cronbach, 'kappa': kappa,
}

# Between-group tests: the first predictor splits the sample into groups.
GROUPED = {'ttest_ind', 'anova_oneway', 'ancova', 'mwu', 'kruskal', 'tost_ind', 'bootstrap'}


def normalise(spec: dict) -> dict:
    s = {'outcome': '', 'predictors': [], 'covariates': [], 'subject': '', 'sided': 'two-sided', 'alpha': 0.05,
         'framework': 'frequentist', 'prior_scale': 0.707, 'options': {}}
    s.update({k: v for k, v in spec.items() if v is not None})
    if s.get('test') not in TESTS:
        raise SpecError(f'unknown test "{s.get("test")}"')
    if s['sided'] not in ('two-sided', 'greater', 'less'):
        raise SpecError('sided must be two-sided, greater or less')
    s['alpha'] = float(s['alpha'] or 0.05)
    s['prior_scale'] = float(s['prior_scale'] or 0.707)
    s['options'] = dict(s['options'] or {})
    return s


def _clean(v):
    """Plain JSON values: numpy scalars as Python numbers, NaN and infinity as None."""
    if isinstance(v, dict):
        return {str(k): _clean(x) for k, x in v.items()}
    if isinstance(v, (list, tuple)):
        return [_clean(x) for x in v]
    if isinstance(v, (np.bool_, bool)):
        return bool(v)
    if isinstance(v, (np.integer,)):
        return int(v)
    if isinstance(v, (np.floating, float)):
        f = float(v)
        return f if math.isfinite(f) else None
    return v


def run(df: pd.DataFrame, spec: dict) -> dict:
    s = normalise(spec)
    with warnings.catch_warnings():
        warnings.simplefilter('ignore')  # scipy and statsmodels warnings become checks or notes
        out = TESTS[s['test']](df, s)
    out['spec'] = s
    if s['test'] in GROUPED and s['predictors']:
        # Group sizes, so a plan that gives n per group can tell an interim look from the full sample.
        cols = [c for c in [s['outcome'], s['predictors'][0], *s['covariates']] if c]
        sub = df[cols].dropna()
        levels = s['options'].get('levels')
        if levels:
            sub = sub[sub[s['predictors'][0]].astype(str).isin([str(x) for x in levels])]
        out['group_n'] = {str(k): int(v) for k, v in sub[s['predictors'][0]].value_counts().sort_index().items()}
    out['markdown'] = '\n\n'.join(apa.markdown(t) for t in out['tables'])
    out['latex'] = '\n\n'.join(apa.latex(t) for t in out['tables'])
    if out['dropped']:
        out['warnings'].append(f'{out["dropped"]} rows were left out for missing values.')
    return _clean(out)
