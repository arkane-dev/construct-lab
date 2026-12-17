"""Run the real mlflow client against a tracking server and print what it saw, normalised.

    MLFLOW_TRACKING_URI=http://127.0.0.1:5000 python conformance.py out.json

Ids, times and generated run names are replaced with stable labels, so the output of our
server and of a real MLflow server can be diffed line by line (see run.sh).
"""
import json
import math
import os
import sys
import tempfile

os.environ.setdefault('MLFLOW_DISABLE_AGENT_HINT', '1')
import mlflow  # noqa: E402
from mlflow import MlflowClient  # noqa: E402
from mlflow.entities import Metric, Param, RunTag, ViewType  # noqa: E402
from mlflow.exceptions import MlflowException  # noqa: E402

client = MlflowClient()
labels: dict[str, str] = {}
out: list = []


def label(value: str, kind: str) -> str:
    if value not in labels:
        labels[value] = f'<{kind}{sum(1 for v in labels.values() if v.startswith("<" + kind))}>'
    return labels[value]


def num(v):
    if isinstance(v, float) and (math.isnan(v) or math.isinf(v)):
        return str(v)
    return v


def run_view(r):
    i, d = r.info, r.data
    tags = {k: v for k, v in d.tags.items() if not k.startswith('mlflow.source') and k != 'mlflow.user'}
    if 'mlflow.runName' in tags and tags['mlflow.runName'] not in ('r1', 'r2', 'r3', 'renamed'):
        tags['mlflow.runName'] = '<generated>'
    return {
        'run_id': label(i.run_id, 'run'), 'name': i.run_name if i.run_name in ('r1', 'r2', 'r3', 'renamed') else '<generated>',
        'experiment': label(i.experiment_id, 'exp'), 'status': i.status, 'lifecycle': i.lifecycle_stage,
        'has_end_time': i.end_time is not None and i.end_time > 0,
        'artifact_uri_tail': i.artifact_uri.split('/', 3)[-1].replace(i.run_id, '<id>').replace(i.experiment_id, '<exp>'),
        'metrics': {k: num(v) for k, v in sorted(d.metrics.items())},
        'params': dict(sorted(d.params.items())), 'tags': dict(sorted(tags.items())),
        'inputs': [{'name': x.dataset.name, 'digest': x.dataset.digest, 'source_type': x.dataset.source_type,
                    'source': x.dataset.source, 'schema': x.dataset.schema, 'profile': x.dataset.profile,
                    'tags': {t.key: t.value for t in x.tags}} for x in (r.inputs.dataset_inputs if r.inputs else [])],
    }


def exp_view(e):
    return {'id': label(e.experiment_id, 'exp'), 'name': e.name, 'lifecycle': e.lifecycle_stage,
            'tags': {k: v for k, v in sorted(e.tags.items()) if not k.startswith('mlflow.')},
            'artifact_location_tail': e.artifact_location.split(':', 1)[-1].rsplit('/', 1)[-1] == e.experiment_id}


def step(name, f):
    try:
        result = f()
    except MlflowException as e:
        result = {'error': e.error_code}
    except Exception as e:  # noqa: BLE001
        result = {'exception': type(e).__name__, 'message': str(e)[:200]}
    out.append({'step': name, 'result': result})
    return result


def names(runs):
    return [run_view(r)['name'] + ':' + run_view(r)['run_id'] for r in runs]


# Experiments
exp_a = mlflow.set_experiment('conf-a').experiment_id
exp_b = client.create_experiment('conf-b', tags={'team': 'agents', 'k': 'v'})
step('create duplicate', lambda: client.create_experiment('conf-b'))
step('get by name', lambda: exp_view(client.get_experiment_by_name('conf-b')))
step('get by missing name', lambda: client.get_experiment_by_name('nope') is None)
step('get missing id', lambda: client.get_experiment('987654'))
step('default exists', lambda: exp_view(client.get_experiment('0')))
client.set_experiment_tag(exp_b, 'stage', 'pilot')
step('search experiments by name', lambda: [e.name for e in client.search_experiments(filter_string="name LIKE 'conf-%'", order_by=['name DESC'])])
step('search experiments by tag', lambda: [e.name for e in client.search_experiments(filter_string="tags.team = 'agents'")])
step('search experiments bad filter', lambda: client.search_experiments(filter_string='name >'))

# Runs with the fluent API
with tempfile.TemporaryDirectory() as tmp:
    with open(os.path.join(tmp, 'notes.txt'), 'w') as f:
        f.write('hello')
    os.makedirs(os.path.join(tmp, 'sub', 'deeper'))
    with open(os.path.join(tmp, 'sub', 'deeper', 'x.csv'), 'w') as f:
        f.write('a,b\n1,2\n')
    with mlflow.start_run(run_name='r1') as r1:
        mlflow.log_param('lr', '0.01')
        mlflow.log_params({'seed': 1, 'model': 'llama2-13b'})
        for i in range(5):
            mlflow.log_metric('loss', 1.0 / (i + 1), step=i)
        mlflow.log_metrics({'acc': 0.9, 'f1': 0.8})
        mlflow.set_tag('game', 'trust')
        mlflow.set_tags({'agent': 'gpt-4', 'phase': 'pilot'})
        mlflow.log_text('some text', 'out/text.txt')
        mlflow.log_dict({'a': 1}, 'out/d.json')
        mlflow.log_artifact(os.path.join(tmp, 'notes.txt'))
        mlflow.log_artifacts(tmp, 'tree')
        step('same param again', lambda: mlflow.log_param('lr', '0.01'))
        step('changed param', lambda: mlflow.log_param('lr', '0.02'))
        step('bad metric key', lambda: mlflow.log_metric('../x', 1.0))
        step('bad param key', lambda: mlflow.log_param('a\\b', 1))
        mlflow.log_metric('weird', float('nan'))
        mlflow.log_metric('big', float('inf'))
    r1_id = r1.info.run_id

with mlflow.start_run(run_name='r2') as r2:
    mlflow.log_param('lr', '0.1')
    mlflow.log_metric('loss', 0.7, step=0)
    mlflow.set_tag('game', 'ultimatum')
r2_id = r2.info.run_id

with mlflow.start_run() as r3:  # a generated name
    mlflow.log_param('lr', '0.001')
r3_id = r3.info.run_id

fail_run = client.create_run(exp_a, run_name='r3', tags={'x': 'y'})
client.set_terminated(fail_run.info.run_id, 'FAILED')

step('get run r1', lambda: run_view(client.get_run(r1_id)))
step('get run r3 generated name', lambda: run_view(client.get_run(r3_id)))
step('get missing run', lambda: client.get_run('0' * 32))
step('metric history', lambda: [(m.step, m.value) for m in client.get_metric_history(r1_id, 'loss')])
step('metric history missing key', lambda: client.get_metric_history(r1_id, 'nope'))
step('batch', lambda: client.log_batch(r2_id, metrics=[Metric('m', 1.5, 1000, 3)], params=[Param('p', 'v')], tags=[RunTag('t', 'u')]))
step('batch conflict', lambda: client.log_batch(r2_id, params=[Param('lr', 'other')]))
step('r2 after batch', lambda: run_view(client.get_run(r2_id)))

# Datasets (mlflow.log_input). Needs numpy in the client.
from mlflow.data.meta_dataset import MetaDataset  # noqa: E402
from mlflow.data.http_dataset_source import HTTPDatasetSource  # noqa: E402
from mlflow.entities import DatasetInput, InputTag  # noqa: E402

games = MetaDataset(source=HTTPDatasetSource('https://example.com/games.csv'), name='games', digest='abc123')
held = MetaDataset(source=HTTPDatasetSource('https://example.com/eval.csv'), name='eval')


def inp(ds, context, **tags):
    t = [InputTag('mlflow.data.context', context)] + [InputTag(k, v) for k, v in tags.items()]
    return DatasetInput(ds._to_mlflow_entity(), tags=t)


step('log inputs', lambda: client.log_inputs(r1_id, datasets=[inp(games, 'training', split='train'), inp(held, 'eval')]))
step('log inputs again', lambda: client.log_inputs(r1_id, datasets=[inp(games, 'training', split='other')]))
step('log inputs r2', lambda: client.log_inputs(r2_id, datasets=[inp(held, 'eval')]))
step('inputs of r1', lambda: run_view(client.get_run(r1_id))['inputs'])
step('inputs of r2', lambda: run_view(client.get_run(r2_id))['inputs'])
step('log inputs bad', lambda: client.log_inputs(r1_id, datasets=[DatasetInput(MetaDataset(source=HTTPDatasetSource('x'), name='', digest='d')._to_mlflow_entity(), tags=[])]))

# Logged models (MLflow 3): the client API that log_model and load_model use.
from mlflow.entities import LoggedModelOutput, LoggedModelStatus  # noqa: E402


def model_view(m):
    return {'id': label(m.model_id, 'model'), 'name': m.name, 'experiment': label(m.experiment_id, 'exp'),
            'status': str(m.status), 'model_type': m.model_type,
            'source_run': label(m.source_run_id, 'run') if m.source_run_id else None,
            'artifact_uri_tail': m.artifact_location.split('/', 3)[-1].replace(m.model_id, '<id>').replace(m.experiment_id, '<exp>'),
            'params': dict(sorted((m.params or {}).items())),
            'tags': {k: v for k, v in sorted((m.tags or {}).items()) if not k.startswith('mlflow.')},
            'metrics': sorted((x.key, x.value, x.step, x.dataset_name) for x in (m.metrics or []))}


m1 = client.create_logged_model(exp_a, name='policy', source_run_id=r1_id, params={'layers': '4'}, tags={'kind': 'agent'}, model_type='agent').model_id
m2 = client.create_logged_model(exp_a, name='baseline').model_id
step('model created', lambda: model_view(client.get_logged_model(m1)))
step('model default status', lambda: str(client.get_logged_model(m2).status))
step('finalize', lambda: str(client.finalize_logged_model(m1, LoggedModelStatus.READY).status))
step('model tags', lambda: (client.set_logged_model_tags(m1, {'stage': 'pilot', 'kind': 'agent2'}), model_view(client.get_logged_model(m1))['tags'])[1])
step('model delete tag', lambda: (client.delete_logged_model_tag(m1, 'stage'), model_view(client.get_logged_model(m1))['tags'])[1])
step('model delete missing tag', lambda: client.delete_logged_model_tag(m1, 'never'))
step('model params', lambda: (client.log_model_params(m1, {'heads': '8'}), model_view(client.get_logged_model(m1))['params'])[1])
step('model metric', lambda: (client.log_metric(r1_id, 'reward', 0.75, step=3, model_id=m1, dataset_name='games', dataset_digest='abc123'),
                              client.log_metric(r1_id, 'reward', 0.8, step=4, model_id=m1),
                              model_view(client.get_logged_model(m1))['metrics'])[2])
step('model metric on run', lambda: run_view(client.get_run(r1_id))['metrics'].get('reward'))
step('run outputs', lambda: (client.log_outputs(r1_id, [LoggedModelOutput(m1, step=4)]),
                             [(label(o.model_id, 'model'), o.step) for o in client.get_run(r1_id).outputs.model_outputs])[1])
M = lambda **kw: [label(m.model_id, 'model') for m in client.search_logged_models([exp_a], **kw)]  # noqa: E731
step('models all', lambda: M())
step('models by name', lambda: M(filter_string="name = 'policy'"))
step('models by metric', lambda: M(filter_string='metrics.reward > 0.5'))
step('models by param', lambda: M(filter_string="params.layers = '4'"))
step('models by status', lambda: M(filter_string="status = 'READY'"))
step('models by source run', lambda: M(filter_string=f"source_run_id = '{r1_id}'"))
step('models order name', lambda: M(order_by=[{'field_name': 'name', 'ascending': True}]))
step('models order name desc', lambda: M(order_by=[{'field_name': 'name', 'ascending': False}]))
step('models by status in', lambda: M(filter_string="status IN ('READY', 'PENDING')"))
step('models bad status', lambda: M(filter_string="status = 'DONE'"))
# A dataset with its digest. Without one, MLflow's server matches nothing over REST, though its
# docs make the digest optional; we follow the docs, so that case isn't compared.
step('models dataset filter', lambda: M(filter_string='metrics.reward > 0.7', datasets=[{'dataset_name': 'games', 'dataset_digest': 'abc123'}]))
step('models dataset filter latest', lambda: M(filter_string='metrics.reward > 0.77'))
# A bad key makes MLflow's server fail with INTERNAL_ERROR; ours says INVALID_PARAMETER_VALUE.
step('models page', lambda: (lambda p: (len(p), bool(p.token)))(client.search_logged_models([exp_a], max_results=1)))
step('model missing', lambda: client.get_logged_model('m-' + '0' * 32))
step('model delete', lambda: (client.delete_logged_model(m2), M())[1])
step('model deleted get', lambda: client.get_logged_model(m2))

# Search
S = lambda **kw: names(client.search_runs([exp_a], **kw))  # noqa: E731
NAMED = "params.lr != '0.001'"  # every run but the one with a generated name
step('search all', lambda: S())
step('search metric <', lambda: S(filter_string='metrics.loss < 0.5'))
step('search metric =', lambda: S(filter_string='metrics.loss = 0.7'))
step('search param =', lambda: S(filter_string="params.lr = '0.01'"))
step('search param like', lambda: S(filter_string="params.lr LIKE '0.0%'"))
step('search tag ilike', lambda: S(filter_string="tags.game ILIKE 'TR%'"))
step('search tag backtick', lambda: S(filter_string="tags.`mlflow.runName` = 'r2'"))
step('search status', lambda: S(filter_string="attributes.status = 'FAILED'"))
step('search run_name', lambda: S(filter_string="run_name = 'r1'"))
step('search run_id in', lambda: S(filter_string=f"attributes.run_id IN ('{r1_id}', '{r2_id}')"))
step('search and', lambda: S(filter_string="metrics.loss < 1 and params.lr != '0.1'"))
step('search param is null', lambda: S(filter_string='params.seed IS NULL'))
step('search start_time', lambda: S(filter_string='attributes.start_time > 0'))
step('order metric asc', lambda: S(order_by=['metrics.loss ASC']))
step('order metric desc', lambda: S(order_by=['metrics.loss DESC']))
step('order param', lambda: S(order_by=['params.lr']))
step('order run_name', lambda: S(filter_string=NAMED, order_by=['attributes.run_name DESC']))
step('search nan !=', lambda: S(filter_string='metrics.weird != 0.3'))
step('search nan = 0', lambda: S(filter_string='metrics.weird = 0'))
step('search nan >', lambda: S(filter_string='metrics.weird > -1'))
step('search inf >', lambda: S(filter_string='metrics.big > 1e300'))
step('order nan', lambda: S(filter_string=NAMED, order_by=['metrics.weird DESC']))
step('search dataset name', lambda: S(filter_string="datasets.name = 'games'"))
step('search dataset digest', lambda: S(filter_string="datasets.digest = 'abc123'"))
step('search dataset context', lambda: S(filter_string="datasets.context = 'eval'"))
step('search dataset in', lambda: S(filter_string="datasets.name IN ('games', 'eval')"))
step('search dataset like', lambda: S(filter_string="datasets.name LIKE 'ga%'"))
step('search dataset !=', lambda: S(filter_string="datasets.name != 'games'"))
step('search dataset bad key', lambda: S(filter_string="datasets.size = '1'"))
step('search dataset bad op', lambda: S(filter_string="datasets.name > 'a'"))
step('bad filter op', lambda: S(filter_string="params.lr > '1'"))
step('bad filter key', lambda: S(filter_string="attributes.nope = 'x'"))
step('bad filter or', lambda: S(filter_string="params.lr = '1' or params.lr = '2'"))


def pages():
    seen, token = [], None
    while True:
        p = client.search_runs([exp_a], filter_string=NAMED, max_results=2, page_token=token,
                               order_by=['attributes.run_name'])
        seen.append(names(p))
        token = p.token
        if not token:
            return seen


step('paging', pages)
step('search_runs fluent dataframe-free', lambda: len(mlflow.search_runs([exp_a], output_format='list')))

# Artifacts
step('list artifacts', lambda: [(f.path, f.is_dir) for f in client.list_artifacts(r1_id)])
step('list artifacts sub', lambda: [(f.path, f.is_dir, f.file_size) for f in client.list_artifacts(r1_id, 'tree/sub/deeper')])
step('list artifacts file', lambda: [(f.path, f.is_dir) for f in client.list_artifacts(r1_id, 'notes.txt')])


def download():
    with tempfile.TemporaryDirectory() as d:
        p = client.download_artifacts(r1_id, 'out/d.json', d)
        return open(p).read()


step('download', download)
step('load dict', lambda: mlflow.artifacts.load_dict(f'runs:/{r1_id}/out/d.json'))

# Tags and lifecycle
step('delete tag', lambda: client.delete_tag(r2_id, 't'))
step('delete missing tag', lambda: client.delete_tag(r2_id, 'never'))
client.delete_run(r2_id)
step('deleted run', lambda: run_view(client.get_run(r2_id))['lifecycle'])
step('log to deleted run', lambda: client.log_param(r2_id, 'z', '1'))
step('search active', lambda: S())
step('search deleted', lambda: S(run_view_type=ViewType.DELETED_ONLY))
step('search all view', lambda: len(S(run_view_type=ViewType.ALL)))
client.restore_run(r2_id)
step('restored', lambda: run_view(client.get_run(r2_id))['lifecycle'])
step('rename run', lambda: (client.update_run(r2_id, name='renamed'), run_view(client.get_run(r2_id))['tags']['mlflow.runName'])[1])

# Experiment lifecycle
client.rename_experiment(exp_b, 'conf-b2')
step('renamed', lambda: exp_view(client.get_experiment(exp_b))['name'])
step('rename to taken', lambda: client.rename_experiment(exp_b, 'conf-a'))
client.delete_experiment(exp_b)
step('deleted experiment', lambda: exp_view(client.get_experiment(exp_b))['lifecycle'])
step('run in deleted experiment', lambda: client.create_run(exp_b))
step('search experiments deleted', lambda: [e.name for e in client.search_experiments(view_type=ViewType.DELETED_ONLY)])
step('create with deleted name', lambda: client.create_experiment('conf-b2'))
client.restore_experiment(exp_b)
step('restored experiment', lambda: exp_view(client.get_experiment(exp_b))['lifecycle'])
step('delete default', lambda: client.delete_experiment('0'))
step('default after delete', lambda: exp_view(client.get_experiment('0'))['lifecycle'])

with open(sys.argv[1], 'w') as f:
    json.dump(out, f, indent=1, default=str)
    f.write('\n')
