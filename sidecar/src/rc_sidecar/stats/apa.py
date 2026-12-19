"""APA-style numbers, and tables as Markdown and LaTeX."""
import math


def num(x, d: int = 2) -> str:
    if x is None or (isinstance(x, float) and (math.isnan(x) or math.isinf(x))):
        return '—'
    return f'{x:.{d}f}'.replace('-', '−')


def bounded(x, d: int = 2) -> str:
    """A value that can't exceed 1 (p, r, alpha, eta squared): no leading zero."""
    s = num(x, d)
    return s.replace('0.', '.', 1) if s.lstrip('−').startswith('0.') else s


def p(x) -> str:
    """p as APA writes it: "< .001" below .001, else three decimals without the leading zero."""
    if x is None or (isinstance(x, float) and math.isnan(x)):
        return '—'
    return '< .001' if x < 0.001 else bounded(x, 3)


def p_eq(x) -> str:
    s = p(x)
    return f'p {s}' if s.startswith('<') else f'p = {s}'


def df(x) -> str:
    """Degrees of freedom: whole numbers bare, Welch's to two decimals."""
    return str(int(round(x))) if abs(x - round(x)) < 1e-9 else num(x, 2)


def ci(lo, hi, d: int = 2, bound: bool = False) -> str:
    f = bounded if bound else num
    return f'[{f(lo, d)}, {f(hi, d)}]'


def bf(x) -> str:
    """A Bayes factor: two decimals between 0.01 and 1000, else scientific."""
    if x is None or (isinstance(x, float) and math.isnan(x)):
        return '—'
    if x == math.inf:
        return '∞'
    if 0.01 <= x < 1000:
        return f'{x:.2f}'
    m, e = f'{x:.2e}'.split('e')
    return f'{m} × 10^{int(e)}'


def table(title: str, columns: list[str], rows: list[list], note: str = '') -> dict:
    return {'title': title, 'columns': columns, 'rows': [[str(c) for c in r] for r in rows], 'note': note}


def markdown(t: dict) -> str:
    out = [f'**{t["title"]}**', '', '| ' + ' | '.join(t['columns']) + ' |', '|' + '---|' * len(t['columns'])]
    out += ['| ' + ' | '.join(r) + ' |' for r in t['rows']]
    if t.get('note'):
        out += ['', f'*Note.* {t["note"]}']
    return '\n'.join(out)


def _tex(s: str) -> str:
    for a, b in [('\\', r'\textbackslash{}'), ('&', r'\&'), ('%', r'\%'), ('_', r'\_'), ('#', r'\#'),
                 ('−', '$-$'), ('η²', r'$\eta^2$'), ('ω²', r'$\omega^2$'), ('χ²', r'$\chi^2$'), ('×', r'$\times$'),
                 ('BF₁₀', r'BF$_{10}$'), ('≤', r'$\leq$'), ('≥', r'$\geq$'), ('<', '$<$'), ('>', '$>$')]:
        s = s.replace(a, b)
    return s


def latex(t: dict) -> str:
    cols = 'l' + 'r' * (len(t['columns']) - 1)
    out = [r'\begin{table}[ht]', r'\centering', f'\\caption{{{_tex(t["title"])}}}', f'\\begin{{tabular}}{{{cols}}}', r'\hline',
           ' & '.join(_tex(c) for c in t['columns']) + r' \\', r'\hline']
    out += [' & '.join(_tex(c) for c in r) + r' \\' for r in t['rows']]
    out += [r'\hline', r'\end{tabular}']
    if t.get('note'):
        out.append(f'\\par\\smallskip{{\\footnotesize\\textit{{Note.}} {_tex(t["note"])}}}')
    out.append(r'\end{table}')
    return '\n'.join(out)
