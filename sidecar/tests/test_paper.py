import pytest

from rc_sidecar.index.service import Index
from rc_sidecar.library.store import Library
from rc_sidecar.paper import draft
from rc_sidecar.qa import answer as qa

from test_index import FakeEmbedder
from test_review import papers

RESULTS = [{'name': 'Welch t-test of trust', 'status': 'confirmatory', 'text': 't(208.25) = 2.78, p = .003, d = 0.38'},
           {'name': 'empty', 'text': '  '}]


def test_prepare_mixes_passages_and_results(tmp_path):
    lib = Library(tmp_path / 'lib')
    papers(lib, 3)
    idx = Index(lib, FakeEmbedder())
    idx.update()
    out = draft.prepare(idx, lib, 'Trust games', 'agents and money', '', RESULTS)
    keyed = [s for s in out['sources'] if s['key']]
    ours = [s for s in out['sources'] if not s['key']]
    assert keyed and len(ours) == 1, 'empty results are left out'
    assert ours[0]['label'] == 'our result, confirmatory: Welch t-test of trust' and ours[0]['n'] == len(out['sources'])
    assert 'Section: Trust games\nWhat it should cover: agents and money' in out['prompt']
    assert f"[{ours[0]['n']}] (our result, confirmatory" in out['prompt']
    with pytest.raises(ValueError):
        draft.prepare(None, lib, ' ', '', '', RESULTS)
    with pytest.raises(ValueError):
        draft.prepare(None, lib, 'Results', '', '', [])
    assert all(not s['key'] for s in draft.prepare(None, lib, 'Results', '', '', RESULTS)['sources'])


def test_latex_cites_library_not_results():
    sources = [{'n': 1, 'key': 'doe2020', 'label': 'Doe 2020, p. 2', 'text': 'Agents sent more money when trusted.'},
               {'n': 2, 'key': '', 'label': 'our result: t-test', 'text': 't(208.25) = 2.78, p = .003, d = 0.38'}]
    answer = ('Earlier work found that agents send more money when they are trusted [1]. '
              'We found that explanations raised trust by a large margin of 50% [2].')
    checks = qa.claims(answer, sources)['checks']
    assert len(checks) == 2
    replies = {checks[0]['claim']: '{"verdict": "supported", "note": ""}',
               checks[1]['claim']: '{"verdict": "contradicted", "note": "The effect was d = 0.38, not 50%."}'}
    result = qa.apply(answer, sources, replies)
    out = draft.latex('Results & discussion', result, sources)
    assert out['text'].startswith('\\section{Results \\& discussion}\\label{sec:results-discussion}\n\n')
    assert 'trusted~\\cite{doe2020}.' in out['text']
    assert 'margin of 50\\%.%\n% CHECK (sources disagree: The effect was d = 0.38, not 50%.)' in out['text']
    assert out['cited'] == ['doe2020'] and out['flags'] == 1


def test_latex_writes_symbols_as_commands():
    sources = [{'n': 1, 'key': '', 'label': 'our result', 'text': 'BF₁₀ = 11.02, η² = .04'}]
    answer = 'We found strong evidence for a difference, with BF₁₀ = 11.02 and η² = .04 [1].'
    result = qa.apply(answer, sources, {0: '{"verdict": "supported", "note": ""}'})
    out = draft.latex('Results', result, sources)['text']
    assert r'BF\textsubscript{10} = 11.02' in out and r'\ensuremath{\eta}\textsuperscript{2}' in out
    assert all(ord(c) < 128 for c in out), out


def test_metric_plot_is_stable(tmp_path):
    from rc_sidecar.paper.plot import metric_pdf
    s = [{'label': 'loss', 'x': list(range(50)), 'y': [1 / (i + 1) for i in range(50)]}]
    a, b = tmp_path / 'a.pdf', tmp_path / 'b.pdf'
    metric_pdf(a, s, 'Step', 'loss')
    metric_pdf(b, s, 'Step', 'loss')
    assert a.read_bytes().startswith(b'%PDF') and a.read_bytes() == b.read_bytes()
    import pytest
    with pytest.raises(ValueError):
        metric_pdf(a, [], 'Step', 'loss')
