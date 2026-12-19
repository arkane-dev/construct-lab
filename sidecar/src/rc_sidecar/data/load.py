"""Reading data files, and guessing their variables.

CSV and TSV, Excel (.xlsx), Parquet, SPSS (.sav, .zsav), Stata (.dta) and SAS (.sas7bdat).
SPSS files bring their own labels, value labels, measurement levels and missing values.
Files are read once and kept while their size and time stay the same.
"""
import math
import os
from collections import OrderedDict
from datetime import date, datetime

import numpy as np
import pandas as pd

KINDS = {'.csv': 'csv', '.tsv': 'tsv', '.tab': 'tsv', '.txt': 'tsv', '.xlsx': 'excel', '.xlsm': 'excel',
         '.parquet': 'parquet', '.pq': 'parquet', '.sav': 'spss', '.zsav': 'spss', '.dta': 'stata',
         '.sas7bdat': 'sas'}
_cache: 'OrderedDict[tuple, tuple[pd.DataFrame, dict]]' = OrderedDict()
CACHE_SIZE = 4


class DataError(ValueError):
    pass


def kind(path: str) -> str:
    k = KINDS.get(os.path.splitext(path)[1].lower())
    if not k:
        raise DataError(f"the app can't read {os.path.basename(path)}: use CSV, TSV, Excel, Parquet, SPSS, Stata or SAS")
    return k


def sheets(path: str) -> list[str]:
    if kind(path) != 'excel':
        return []
    from openpyxl import load_workbook
    wb = load_workbook(path, read_only=True)
    try:
        return wb.sheetnames
    finally:
        wb.close()


def read(path: str, sheet: str = '') -> tuple[pd.DataFrame, dict]:
    """The file as a DataFrame, and metadata from SPSS, Stata or SAS files (labels, levels)."""
    st = os.stat(path)
    key = (path, st.st_size, st.st_mtime_ns, sheet)
    if key in _cache:
        _cache.move_to_end(key)
        return _cache[key]
    k = kind(path)
    meta: dict = {}
    try:
        if k == 'csv':
            df = pd.read_csv(path)
        elif k == 'tsv':
            df = pd.read_csv(path, sep='\t')
        elif k == 'excel':
            df = pd.read_excel(path, sheet_name=sheet or 0, engine='openpyxl')
        elif k == 'parquet':
            import fastparquet  # pandas' engine for it is deprecated; the library is not
            df = fastparquet.ParquetFile(path).to_pandas()
        else:
            import pyreadstat
            reader = {'spss': pyreadstat.read_sav, 'stata': pyreadstat.read_dta, 'sas': pyreadstat.read_sas7bdat}[k]
            kw = {'user_missing': True} if k == 'spss' else {}
            df, m = reader(path, **kw)
            meta = {
                'labels': dict(zip(m.column_names, m.column_labels or [None] * len(m.column_names))),
                'values': {c: m.value_labels.get(s, {}) for c, s in (m.variable_to_label or {}).items()},
                'levels': dict(m.variable_measure or {}),
                'missing': _missing(m),
            }
    except DataError:
        raise
    except Exception as e:  # pandas and the readers raise many kinds
        raise DataError(f"couldn't read {os.path.basename(path)}: {e}") from None
    df.columns = [str(c) for c in df.columns]
    _cache[key] = (df, meta)
    while len(_cache) > CACHE_SIZE:
        _cache.popitem(last=False)
    return df, meta


def _missing(m) -> dict[str, list[str]]:
    """SPSS missing-value codes: single values, and ranges written lo..hi."""
    out: dict[str, list[str]] = {}
    for c, rs in (getattr(m, 'missing_ranges', None) or {}).items():
        for r in rs:
            lo, hi = r.get('lo'), r.get('hi')
            out.setdefault(c, []).append(_code(lo) if lo == hi else f'{_code(lo)}..{_code(hi)}')
    for c, vs in (getattr(m, 'missing_user_values', None) or {}).items():
        out.setdefault(c, []).extend(_code(v) for v in vs)
    return out


def _type(s: pd.Series) -> str:
    if pd.api.types.is_bool_dtype(s):
        return 'bool'
    if pd.api.types.is_numeric_dtype(s):
        return 'numeric'
    if pd.api.types.is_datetime64_any_dtype(s):
        return 'date'
    return 'string'


def guess(df: pd.DataFrame, meta: dict | None = None) -> list[dict]:
    """A variable list for a new dataset: names, types and measurement levels, guessed from the
    data unless the file says. Numbers with 10 or fewer whole values are guessed ordinal, other
    numbers scale, everything else nominal. The guesses are for the researcher to check."""
    meta = meta or {}
    out = []
    for c in df.columns:
        s = df[c]
        t = _type(s)
        level = {'scale': 'scale', 'ordinal': 'ordinal', 'nominal': 'nominal'}.get(meta.get('levels', {}).get(c, ''), '')
        guessed = not level
        if not level:
            if t == 'numeric':
                v = s.dropna()
                whole = len(v) > 0 and bool(np.all(np.mod(v, 1) == 0))
                level = 'ordinal' if whole and v.nunique() <= 10 else 'scale'
            elif t == 'date':
                level = 'scale'
            else:
                level = 'nominal'
        values = {_code(k): str(v) for k, v in (meta.get('values', {}).get(c) or {}).items()}
        missing = [_code(x) for x in meta.get('missing', {}).get(c, [])]
        out.append({'name': c, 'label': (meta.get('labels', {}).get(c) or ''), 'type': t, 'level': level,
                    'guessed': guessed, 'values': values, 'missing': missing})
    return out


def _code(x) -> str:
    """A code as TOML keeps it: a string. 1.0 is written 1."""
    if isinstance(x, float) and x.is_integer():
        return str(int(x))
    return str(x)


def cell(v):
    """A value as JSON: NaN and NaT are None, numpy numbers are plain, dates are ISO strings."""
    if v is None:
        return None
    if isinstance(v, (np.floating, float)):
        f = float(v)
        return None if math.isnan(f) or math.isinf(f) else f
    if isinstance(v, np.integer):
        return int(v)
    if isinstance(v, np.bool_):
        return bool(v)
    if isinstance(v, (pd.Timestamp, datetime, date)):
        return None if pd.isna(v) else v.isoformat()
    if v is pd.NaT or (isinstance(v, float) and math.isnan(v)):
        return None
    try:
        if pd.isna(v):
            return None
    except (TypeError, ValueError):
        pass
    return v if isinstance(v, (int, str, bool)) else str(v)
