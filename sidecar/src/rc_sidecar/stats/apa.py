"""APA-style numbers, and tables as Markdown and LaTeX."""
import math
import re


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


_SUB = str.maketrans('₀₁₂₃₄₅₆₇₈₉ₛ²³', '0123456789s23')
_MATH = {'η': r'\eta', 'ω': r'\omega', 'χ': r'\chi', 'ε': r'\varepsilon', 'κ': r'\kappa', 'α': r'\alpha', 'β': r'\beta',
         'δ': r'\delta', 'ρ': r'\rho', 'τ': r'\tau', 'θ': r'\theta', 'μ': r'\mu', 'σ': r'\sigma', '−': '-', '×': r'\times',
         '±': r'\pm', '≤': r'\leq', '≥': r'\geq', '∞': r'\infty', '<': '<', '>': '>'}


def _tex(s: str) -> str:
    """Escapes TeX's special characters, and writes the symbols Latin Modern lacks as commands."""
    for a, b in [('\\', r'\textbackslash{}'), ('&', r'\&'), ('%', r'\%'), ('_', r'\_'), ('#', r'\#'), ('$', r'\$')]:
        s = s.replace(a, b)
    return tex_symbols(s)


def tex_symbols(s: str) -> str:
    """Statistics symbols Latin Modern lacks (Greek, sub- and superscript digits) as LaTeX commands.
    s must already be escaped."""
    s = re.sub('[₀-₉ₛ]+', lambda m: r'\textsubscript{' + m.group().translate(_SUB) + '}', s)
    s = re.sub('[²³]+', lambda m: r'\textsuperscript{' + m.group().translate(_SUB) + '}', s)
    return ''.join(r'\ensuremath{' + _MATH[c] + '}' if c in _MATH else c for c in s)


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
