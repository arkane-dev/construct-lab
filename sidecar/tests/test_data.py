"""Datasets: reading files, guessing variables, the expression language and the steps."""
import pandas as pd
import pyreadstat
import pytest
from fastapi.testclient import TestClient

from rc_sidecar.app import create_app
from rc_sidecar.data import load, steps
from rc_sidecar.data.expr import ExprError, evaluate

DF = pd.DataFrame({
    'id': [1, 2, 3, 4, 5, 6],
    'group': ['a', 'b', 'a', 'b', 'a', 'b'],
    'q1': [1, 5, 3, -99, 4, 2],
    'q2': [2, 4, 3, 3, 5, 1],
    'rt': [0.31, 0.52, 0.12, 0.45, 2.9, 0.4],
    'attention passed': [True, True, False, True, True, True],
})


@pytest.mark.parametrize('bad', [
    '__import__("os")', 'q1.__class__', 'q1[0]', 'open("x")', 'lambda: 1', 'nope + 1', '[x for x in q1]', 'q1 is None',
])
def test_expressions_refuse_code(bad):
    with pytest.raises(ExprError):
        evaluate(bad, DF)


def test_expressions():
    assert list(evaluate('(q1 + q2) / 2', DF))[:2] == [1.5, 4.5]
    assert list(evaluate('mean(q1, q2)', DF))[:2] == [1.5, 4.5]
    assert list(evaluate('group in ["a"] and rt < 1', DF)) == [True, False, True, False, False, False]
    assert list(evaluate('`attention passed` == True', DF))[2] is False or not list(evaluate('`attention passed` == True', DF))[2]
    assert evaluate('2 ** 3', DF) == 8


def test_steps_in_order():
    assert steps.apply_missing(DF, [{'name': 'q1', 'missing': ['-100..-90']}])['q1'].isna().sum() == 1
    variables = [{'name': 'q1', 'missing': ['-99']}]
    df = steps.apply_missing(DF, variables)
    assert df['q1'].isna().sum() == 1
    out, res = steps.run(df, [
        {'kind': 'recode', 'source': 'q1', 'target': 'q1r', 'rules': [['1..2', '1'], ['3', '2'], ['4..5', '3']]},
        {'kind': 'compute', 'target': 'score', 'expr': 'mean(q1, q2)'},
        {'kind': 'filter', 'expr': '`attention passed`', 'reason': 'failed the check'},
        {'kind': 'filter', 'expr': 'rt < 2.5'},
        {'kind': 'drop_missing', 'variables': ['q1']},
        {'kind': 'filter', 'expr': 'id > 100', 'off': True},
    ])
    assert [r['rows_after'] for r in res] == [6, 6, 5, 4, 3, 3] and res[5]['skipped']
    assert list(out['id']) == [1, 2, 6]
    assert list(out['q1r']) == [1, 3, 1] and list(out['score']) == [1.5, 4.5, 1.5]


def test_a_failed_step_stops_the_rest():
    _, res = steps.run(DF, [{'kind': 'filter', 'expr': 'nope > 1'}, {'kind': 'compute', 'target': 'x', 'expr': '1'}])
    assert 'no variable called nope' in res[0]['error'] and res[1]['skipped']
    _, res = steps.run(DF, [{'kind': 'filter', 'expr': 'q1 + 1'}])
    assert 'true-or-false' in res[0]['error']


def test_recode_otherwise_missing_and_strings():
    out, _ = steps.run(DF, [{'kind': 'recode', 'source': 'group', 'target': 'g', 'rules': [['a', 'control']], 'otherwise': 'missing'}])
    assert list(out['g']) == ['control', None, 'control', None, 'control', None]


def test_guess_levels():
    v = {x['name']: x for x in load.guess(DF)}
    assert v['q1']['level'] == 'ordinal' and v['rt']['level'] == 'scale' and v['group']['level'] == 'nominal'
    assert v['rt']['type'] == 'numeric' and v['group']['type'] == 'string' and v['q1']['guessed']


def test_read_every_format(tmp_path):
    DF.to_csv(tmp_path / 'd.csv', index=False)
    DF.to_csv(tmp_path / 'd.tsv', index=False, sep='\t')
    DF.to_parquet(tmp_path / 'd.parquet')
    with pd.ExcelWriter(tmp_path / 'd.xlsx') as w:
        DF.to_excel(w, sheet_name='first', index=False)
        DF.head(2).to_excel(w, sheet_name='second', index=False)
    for name in ['d.csv', 'd.tsv', 'd.parquet', 'd.xlsx']:
        df, _ = load.read(str(tmp_path / name))
        assert list(df.columns) == list(DF.columns) and len(df) == 6, name
    assert load.sheets(str(tmp_path / 'd.xlsx')) == ['first', 'second']
    assert len(load.read(str(tmp_path / 'd.xlsx'), 'second')[0]) == 2
    with pytest.raises(load.DataError):
        load.kind('notes.docx')


def test_spss_brings_its_metadata(tmp_path):
    p = str(tmp_path / 'd.sav')
    pyreadstat.write_sav(DF[['id', 'q1', 'rt']], p, column_labels=['Participant', 'Item 1', 'Reaction time (s)'],
                         variable_value_labels={'q1': {1.0: 'Disagree', 5.0: 'Agree'}},
                         variable_measure={'id': 'nominal', 'q1': 'ordinal', 'rt': 'scale'},
                         missing_ranges={'q1': [-99]})
    df, meta = load.read(p)
    v = {x['name']: x for x in load.guess(df, meta)}
    assert v['q1']['label'] == 'Item 1' and v['q1']['values'] == {'1': 'Disagree', '5': 'Agree'}
    assert v['id']['level'] == 'nominal' and not v['id']['guessed']
    assert v['q1']['missing'] == ['-99']


def test_routes(tmp_path):
    DF.to_csv(tmp_path / 'd.csv', index=False)
    c = TestClient(create_app('t', str(tmp_path / 'lib'), index_on_start=False), headers={'Authorization': 'Bearer t'})
    r = c.post('/data/inspect', json={'path': str(tmp_path / 'd.csv')}).json()
    assert r['rows'] == 6 and len(r['variables']) == 6
    q = {'path': str(tmp_path / 'd.csv'), 'variables': [{'name': 'q1', 'missing': ['-99'], 'level': 'ordinal'}],
         'steps': [{'kind': 'filter', 'expr': 'group == "a"'}], 'offset': 1, 'limit': 1}
    r = c.post('/data/view', json=q).json()
    assert r['total'] == 3 and r['raw_total'] == 6 and r['rows'] == [[3, 'a', 3.0, 3, 0.12, False]]
    assert r['summaries']['q1']['valid'] == 3 and r['steps'][0]['rows_after'] == 3
    assert ['3', 1] in r['summaries']['q1']['top']  # whole numbers as codes, so value labels match
    assert c.post('/data/view', json={**q, 'raw': True}).json()['total'] == 6
    r = c.post('/data/view', json={'table': {'columns': ['run', 'loss'], 'rows': [['r1', 0.5], ['r2', None]]}}).json()
    assert r['total'] == 2 and r['rows'][1] == ['r2', None]
    assert c.post('/data/inspect', json={'path': str(tmp_path / 'nope.csv')}).status_code == 404


def test_merge_and_reshape(tmp_path):
    from rc_sidecar.data import api as data_api
    people = tmp_path / 'people.csv'
    people.write_text('id,age,score\n1,30,5\n2,40,6\n3,50,7\n')
    visits = tmp_path / 'visits.csv'
    visits.write_text('id,visit,score\n1,1,10\n1,2,12\n2,1,20\n2,2,22\n3,1,30\n')
    # Long to wide: one row per id, score_1 and score_2.
    wide = {'kind': 'reshape_wide', 'variables': ['id'], 'key': 'visit', 'values': ['score']}
    df, res = data_api.prepared({'path': str(visits), 'steps': [wide]})
    assert not res[0]['error'] and list(df.columns) == ['id', 'score_1', 'score_2'] and len(df) == 3
    assert df.loc[df.id == 3, 'score_2'].isna().all()
    # Merge the wide visits into people: a clashing column gets the dataset's name.
    merge = {'kind': 'merge', 'dataset': 'visits', 'on': ['id'], 'how': 'left', 'with': {'path': str(visits), 'steps': [wide]}}
    df, res = data_api.prepared({'path': str(people), 'steps': [merge]})
    assert not res[0]['error'] and len(df) == 3 and {'score', 'score_1', 'score_2'} <= set(df.columns)
    # Left join on keys that repeat on the right would copy rows: refused.
    bad = {**merge, 'with': {'path': str(visits)}}
    df, res = data_api.prepared({'path': str(people), 'steps': [bad]})
    assert 'share their id' in res[0]['error'] and len(df) == 3
    # An inner join may repeat rows, and says nothing.
    df, res = data_api.prepared({'path': str(people), 'steps': [{**bad, 'how': 'inner'}]})
    assert not res[0]['error'] and len(df) == 5 and 'score_visits' in df.columns
    # A failing step in the merged dataset is named.
    broken = {**merge, 'with': {'path': str(visits), 'steps': [{'kind': 'filter', 'expr': 'nope > 1'}]}}
    _, res = data_api.prepared({'path': str(people), 'steps': [broken]})
    assert 'merged dataset' in res[0]['error']
    # Reshape where an id has the same key twice: refused.
    twice = tmp_path / 'twice.csv'
    twice.write_text('id,visit,score\n1,1,10\n1,1,11\n')
    _, res = data_api.prepared({'path': str(twice), 'steps': [wide]})
    assert 'more than once' in res[0]['error']


def test_view_sort_and_search(tmp_path):
    from fastapi.testclient import TestClient
    from rc_sidecar.app import create_app
    f = tmp_path / 'd.csv'
    f.write_text('name,age\nAda,36\nbob,\nCarol,29\nDan,41\n')
    c = TestClient(create_app('t' * 32, library_root=str(tmp_path / 'lib'), index_on_start=False))
    H = {'Authorization': 'Bearer ' + 't' * 32}
    v = c.post('/data/view', json={'path': str(f), 'sort': 'age', 'desc': True}, headers=H).json()
    assert [r[0] for r in v['rows']] == ['Dan', 'Ada', 'Carol', 'bob'] and v['matched'] == 4
    v = c.post('/data/view', json={'path': str(f), 'search': 'A', 'sort': 'name'}, headers=H).json()
    assert [r[0] for r in v['rows']] == ['Ada', 'Carol', 'Dan'] and v['total'] == 4 and v['matched'] == 3
    v = c.post('/data/view', json={'path': str(f), 'search': 'none'}, headers=H).json()
    assert v['matched'] == 0


def test_blind(tmp_path):
    from fastapi.testclient import TestClient
    from rc_sidecar.app import create_app
    f = tmp_path / 'd.csv'
    f.write_text('id,group,score\n' + ''.join(f'{i},{"ab"[i % 2]},{i}\n' for i in range(40)))
    c = TestClient(create_app('t' * 32, library_root=str(tmp_path / 'lib'), index_on_start=False))
    H = {'Authorization': 'Bearer ' + 't' * 32}
    q = {'path': str(f), 'limit': 100, 'blind': {'variables': ['group', 'nope'], 'seed': 7}}
    a = c.post('/data/view', json=q, headers=H).json()
    b = c.post('/data/view', json=q, headers=H).json()
    assert a['blinded'] == ['group'] and a['rows'] == b['rows']
    assert [r[0] for r in a['rows']] == list(range(40))  # other columns keep their order
    groups = [r[1] for r in a['rows']]
    assert sorted(groups) == sorted('ab'[i % 2] for i in range(40)) and groups != ['ab'[i % 2] for i in range(40)]
    raw = c.post('/data/view', json={**q, 'raw': True}, headers=H).json()
    assert raw['blinded'] == ['group'] and [r[1] for r in raw['rows']] == groups
    r = c.post('/stats/run', json={'path': str(f), 'blind': {'variables': ['group'], 'seed': 7},
                                   'spec': {'test': 'ttest_ind', 'outcome': 'score', 'predictors': ['group']}}, headers=H).json()
    assert r['blinded'] == ['group']
