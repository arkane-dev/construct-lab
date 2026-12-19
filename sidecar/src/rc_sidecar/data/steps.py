"""Variables and recorded steps, applied to a dataset in order. The file is never changed.

Missing-value codes from the variable list come first: those values become missing. Then each
step runs. A step that fails stops the rest, since later steps may depend on it.

Steps:
- compute: a new or replaced variable from an expression.
- recode: map values of one variable into a new or the same variable. "lo..hi" is a range,
  "missing" matches missing values. Values with no rule are copied, or made missing.
- filter: keep the rows where an expression is true. Rows where it's missing are dropped.
- drop_missing: drop rows missing any of the listed variables.
"""
import pandas as pd

from .expr import ExprError, evaluate


class StepError(ValueError):
    pass


def _as(code: str, s: pd.Series):
    """A code from the variable list, as the column's type."""
    if pd.api.types.is_numeric_dtype(s):
        try:
            return float(code)
        except ValueError:
            return code
    return code


def apply_missing(df: pd.DataFrame, variables: list[dict]) -> pd.DataFrame:
    df = df.copy()
    for v in variables:
        name, codes = v.get('name'), v.get('missing') or []
        if name in df.columns and codes:
            s = df[name]
            hit = pd.Series(False, index=s.index)
            for c in codes:
                hit |= _match(c, s) if '..' in str(c) else (s == _as(c, s))
            df[name] = s.mask(hit)
    return df


def _match(rule: str, s: pd.Series) -> pd.Series:
    rule = str(rule).strip()
    if rule.lower() == 'missing':
        return s.isna()
    if '..' in rule:
        lo, hi = (x.strip() for x in rule.split('..', 1))
        try:
            lo_v = float(lo) if lo else float('-inf')
            hi_v = float(hi) if hi else float('inf')
        except ValueError:
            raise StepError(f'"{rule}" is not a range of numbers, such as 1..3') from None
        num = pd.to_numeric(s, errors='coerce')
        return (num >= lo_v) & (num <= hi_v)
    return s == _as(rule, s)


def _value(to: str, like: pd.Series):
    to = str(to).strip()
    if to.lower() == 'missing':
        return None
    try:
        return float(to) if to.replace('.', '', 1).lstrip('-').isdigit() else to
    except ValueError:
        return to


def run(df: pd.DataFrame, steps: list[dict]) -> tuple[pd.DataFrame, list[dict]]:
    """Apply steps in order. Returns the data and, per step, rows before and after or an error."""
    results = []
    stopped = False
    for i, st in enumerate(steps):
        before = len(df)
        if stopped:
            results.append({'rows_before': before, 'rows_after': before, 'error': '', 'skipped': True})
            continue
        if st.get('off'):
            results.append({'rows_before': before, 'rows_after': before, 'error': '', 'skipped': True})
            continue
        try:
            df = _one(df, st)
            results.append({'rows_before': before, 'rows_after': len(df), 'error': '', 'skipped': False})
        except (ExprError, StepError) as e:
            results.append({'rows_before': before, 'rows_after': before, 'error': str(e), 'skipped': False})
            stopped = True
    return df, results


def _one(df: pd.DataFrame, st: dict) -> pd.DataFrame:
    k = st.get('kind')
    if k == 'compute':
        target = (st.get('target') or '').strip()
        if not target:
            raise StepError('name the new variable')
        v = evaluate(st.get('expr', ''), df)
        df = df.copy()
        df[target] = v if isinstance(v, pd.Series) else pd.Series([v] * len(df), index=df.index)
        return df
    if k == 'recode':
        src = st.get('source', '')
        if src not in df.columns:
            raise StepError(f'there is no variable called {src}')
        target = (st.get('target') or src).strip()
        s = df[src]
        out = s.copy() if st.get('otherwise', 'copy') == 'copy' else pd.Series([None] * len(s), index=s.index, dtype=object)
        done = pd.Series(False, index=s.index)
        for rule in st.get('rules') or []:
            if len(rule) != 2:
                raise StepError('each recode rule needs a from and a to')
            hit = _match(rule[0], s) & ~done
            out = out.astype(object)
            out[hit] = _value(rule[1], s)
            done |= hit
        df = df.copy()
        converted = pd.to_numeric(out, errors='coerce')
        df[target] = converted if converted.notna().sum() == out.notna().sum() else out
        return df
    if k == 'filter':
        keep = evaluate(st.get('expr', ''), df)
        if not isinstance(keep, pd.Series) or not (pd.api.types.is_bool_dtype(keep) or keep.dropna().isin([True, False]).all()):
            raise StepError('a filter needs a true-or-false expression, such as age >= 18')
        return df[keep.fillna(False).astype(bool)]
    if k == 'drop_missing':
        cols = st.get('variables') or []
        bad = [c for c in cols if c not in df.columns]
        if bad:
            raise StepError('there is no variable called ' + ', '.join(bad))
        return df.dropna(subset=cols or None)
    raise StepError(f'unknown step "{k}"')


def summary(s: pd.Series, level: str) -> dict:
    """Valid and missing counts, and the mean and spread or the most common values."""
    v = s.dropna()
    out: dict = {'valid': int(len(v)), 'missing': int(s.isna().sum())}
    if pd.api.types.is_numeric_dtype(s) and not pd.api.types.is_bool_dtype(s) and level != 'nominal':
        if len(v):
            out.update(mean=float(v.mean()), sd=float(v.std()) if len(v) > 1 else None, min=float(v.min()), max=float(v.max()))
    if level != 'scale' or not pd.api.types.is_numeric_dtype(s):
        from .load import _code
        counts = v.map(_code).value_counts()
        out['distinct'] = int(len(counts))
        out['top'] = [[k, int(n)] for k, n in counts.head(6).items()]
    return out
