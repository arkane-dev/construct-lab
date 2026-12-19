"""A small, safe expression language for compute and filter steps, evaluated on a DataFrame.

Python syntax, but only: column names (in backticks if they have spaces), numbers, strings,
arithmetic, comparisons, and/or/not, `in [...]`, and a few functions. No attribute access, no
indexing, no other calls. So a step can't run arbitrary code, even from a project file someone
else wrote.
"""
import ast
import re

import numpy as np
import pandas as pd

FUNCS = {
    'abs': lambda x: np.abs(x),
    'sqrt': lambda x: np.sqrt(x),
    'log': lambda x: np.log(x),
    'log10': lambda x: np.log10(x),
    'exp': lambda x: np.exp(x),
    'round': lambda x, n=0: np.round(x, int(n)),
    'missing': lambda x: pd.isna(x),
    'mean': lambda *xs: pd.concat([pd.Series(x) for x in xs], axis=1).mean(axis=1),
    'sum': lambda *xs: pd.concat([pd.Series(x) for x in xs], axis=1).sum(axis=1, min_count=1),
    'min': lambda *xs: pd.concat([pd.Series(x) for x in xs], axis=1).min(axis=1),
    'max': lambda *xs: pd.concat([pd.Series(x) for x in xs], axis=1).max(axis=1),
}
HELP = 'Use column names, numbers, + - * / ** %, comparisons, and, or, not, in [..], and ' + ', '.join(FUNCS) + '.'


class ExprError(ValueError):
    pass


_BACKTICK = re.compile(r'`([^`]+)`')


def _prepare(text: str) -> tuple[str, dict[str, str]]:
    names: dict[str, str] = {}

    def sub(m):
        key = f'__col{len(names)}'
        names[key] = m.group(1)
        return key
    return _BACKTICK.sub(sub, text), names


def parse(text: str, columns: list[str]) -> ast.Expression:
    """Parse and check an expression. Raises ExprError with a sentence for the user."""
    src, quoted = _prepare(text.strip())
    if not src:
        raise ExprError('the expression is empty')
    try:
        tree = ast.parse(src, mode='eval')
    except SyntaxError as e:
        raise ExprError(f"that isn't a valid expression ({e.msg})") from None
    cols = set(columns)
    for node in ast.walk(tree):
        if isinstance(node, (ast.Expression, ast.Load, ast.operator, ast.unaryop, ast.cmpop, ast.boolop,
                             ast.BinOp, ast.UnaryOp, ast.BoolOp, ast.Compare, ast.Constant, ast.List, ast.Tuple)):
            continue
        if isinstance(node, ast.Name):
            name = quoted.get(node.id, node.id)
            if name not in cols and node.id not in FUNCS:
                raise ExprError(f'there is no variable called {name}')
            continue
        if isinstance(node, ast.Call):
            if not isinstance(node.func, ast.Name) or node.func.id not in FUNCS or node.keywords:
                raise ExprError('only these functions work here: ' + ', '.join(FUNCS))
            continue
        raise ExprError(f'{type(node).__name__} is not allowed here. {HELP}')
    tree._quoted = quoted  # type: ignore[attr-defined]
    return tree


_BIN = {ast.Add: lambda a, b: a + b, ast.Sub: lambda a, b: a - b, ast.Mult: lambda a, b: a * b,
        ast.Div: lambda a, b: a / b, ast.FloorDiv: lambda a, b: a // b, ast.Mod: lambda a, b: a % b,
        ast.Pow: lambda a, b: a ** b}
_CMP = {ast.Eq: lambda a, b: a == b, ast.NotEq: lambda a, b: a != b, ast.Lt: lambda a, b: a < b,
        ast.LtE: lambda a, b: a <= b, ast.Gt: lambda a, b: a > b, ast.GtE: lambda a, b: a >= b}


def evaluate(text: str, df: pd.DataFrame):
    """The expression's value: a Series as long as df, or a scalar."""
    tree = parse(text, list(df.columns))
    quoted = tree._quoted  # type: ignore[attr-defined]

    def ev(n):
        if isinstance(n, ast.Expression):
            return ev(n.body)
        if isinstance(n, ast.Constant):
            return n.value
        if isinstance(n, (ast.List, ast.Tuple)):
            return [ev(e) for e in n.elts]
        if isinstance(n, ast.Name):
            return df[quoted.get(n.id, n.id)]
        if isinstance(n, ast.BinOp):
            return _BIN[type(n.op)](ev(n.left), ev(n.right))
        if isinstance(n, ast.UnaryOp):
            v = ev(n.operand)
            if isinstance(n.op, ast.Not):
                return ~v if isinstance(v, pd.Series) else not v
            return -v if isinstance(n.op, ast.USub) else v
        if isinstance(n, ast.BoolOp):
            vals = [ev(v) for v in n.values]
            out = vals[0]
            for v in vals[1:]:
                out = (out & v) if isinstance(n.op, ast.And) else (out | v)
            return out
        if isinstance(n, ast.Compare):
            left, out = ev(n.left), None
            for op, right in zip(n.ops, n.comparators):
                r = ev(right)
                if isinstance(op, (ast.In, ast.NotIn)):
                    if not isinstance(r, list):
                        raise ExprError('use "in" with a list, such as group in [1, 2]')
                    res = left.isin(r) if isinstance(left, pd.Series) else left in r
                    res = ~res if isinstance(op, ast.NotIn) else res
                elif type(op) in _CMP:
                    res = _CMP[type(op)](left, r)
                else:
                    raise ExprError('use ==, not "is"')
                out = res if out is None else out & res
                left = r
            return out
        if isinstance(n, ast.Call):
            return FUNCS[n.func.id](*[ev(a) for a in n.args])
        raise ExprError(f'{type(n).__name__} is not allowed')

    try:
        return ev(tree)
    except ExprError:
        raise
    except TypeError as e:
        raise ExprError(f"those values don't go together: {e}") from None
