"""Figures for the paper from a run's metric history: a vector PDF that sits well in LaTeX.

One axis, thin lines, a light grid, serif text close to Computer Modern. A legend only when
there's more than one series. The PDF carries no creation date, so the same data gives the
same file, and its hash says when the data changed.
"""
import logging
from pathlib import Path

import matplotlib

matplotlib.use('Agg')
import matplotlib.pyplot as plt  # noqa: E402

# fontTools warns about cmr10's old timestamps each time it subsets the font.
logging.getLogger('fontTools').setLevel(logging.ERROR)

# A colourblind-safe order (Okabe and Ito), used in turn and never cycled past its end.
COLOURS = ['#0072B2', '#D55E00', '#009E73', '#CC79A7', '#E69F00', '#56B4E9']
MAX_SERIES = len(COLOURS)


def metric_pdf(path: Path, series: list[dict], xlabel: str, ylabel: str) -> None:
    """series: [{label, x: [...], y: [...]}]. Writes a PDF to path."""
    if not series or not any(s.get('x') for s in series):
        raise ValueError('nothing to plot')
    if len(series) > MAX_SERIES:
        raise ValueError(f'at most {MAX_SERIES} series in one figure')
    rc = {
        # cmr10 is Computer Modern, which matplotlib ships. It has no minus sign of its own, so
        # tick labels go through mathtext.
        'font.family': 'serif', 'font.serif': ['cmr10', 'DejaVu Serif'], 'axes.formatter.use_mathtext': True,
        'mathtext.fontset': 'cm', 'axes.unicode_minus': False, 'font.size': 9, 'axes.titlesize': 9, 'axes.labelsize': 9,
        'xtick.labelsize': 8, 'ytick.labelsize': 8, 'legend.fontsize': 8, 'axes.linewidth': 0.6,
        'pdf.fonttype': 42,
    }
    with plt.rc_context(rc):
        fig, ax = plt.subplots(figsize=(5.0, 2.8))
        for i, s in enumerate(series):
            x, y = s['x'], s['y']
            ax.plot(x, y, color=COLOURS[i], linewidth=1.4, label=s.get('label', ''),
                    marker='o' if len(x) <= 12 else None, markersize=3)
        ax.set_xlabel(xlabel)
        ax.set_ylabel(ylabel)
        ax.grid(True, color='#d0d0d0', linewidth=0.5)
        ax.set_axisbelow(True)
        for side in ('top', 'right'):
            ax.spines[side].set_visible(False)
        if len(series) > 1:
            ax.legend(frameon=False)
        fig.tight_layout()
        path.parent.mkdir(parents=True, exist_ok=True)
        tmp = path.with_name(path.name + '.tmp')
        fig.savefig(tmp, format='pdf', metadata={'CreationDate': None, 'ModDate': None, 'Producer': None, 'Creator': None})
        plt.close(fig)
        tmp.replace(path)
