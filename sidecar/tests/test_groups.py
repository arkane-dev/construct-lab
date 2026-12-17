import json
import random
import time
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from rc_sidecar.app import create_app
from rc_sidecar.groups import service
from rc_sidecar.groups.extract import NounPhrases
from rc_sidecar.groups.service import Grouper, body, split
from rc_sidecar.library.store import Library, Paper

HERE = Path(__file__).parent
ZK = HERE.parents[2] / 'zettelkasten' / 'sidecar' / 'src' / 'zk_sidecar' / 'graph'
VENDORED = HERE.parent / 'src' / 'rc_sidecar' / 'groups'


@pytest.mark.skipif(not ZK.exists(), reason='zettelkasten repo not next to this one')
@pytest.mark.parametrize('name', ['build.py', 'match.py', 'extract.py'])
def test_vendored_files_match_zettelkasten(name):
    assert (VENDORED / name).read_text() == (ZK / name).read_text(), \
        f'{name} differs from the Zettelkasten copy. Copy it over again, or change it there first.'


def test_body_cuts_references_and_markers():
    text = '<!-- page 1 -->\nIntro about agents.\n\n' + 'Method text. ' * 100 + '\n\nReferences\n\n[1] Yao et al. ReAct.\n<!-- page 9 -->\nAppendix A'
    b = body(text)
    assert 'Intro about agents.' in b and 'Yao et al' not in b and 'Appendix' not in b and '<!--' not in b
    # A "References" line early on (say, in a table of contents) is not the cut.
    early = 'References\n\n' + 'Body. ' * 200
    assert body(early) == early


def test_split_packs_paragraphs():
    parts = split('\n\n'.join(['word ' * 100] * 30), 300)  # each paragraph ~126 tokens
    assert len(parts) == 15 and all(len(p) // 4 <= 300 for p in parts)
    assert len(split('x' * 10_000, 300)) == 9  # one huge paragraph is cut by length


TOPICS = {
    'rl': ['policy gradient', 'reward shaping', 'value function', 'Markov decision process', 'replay buffer',
           'actor critic', 'discount factor', 'exploration bonus', 'Q-learning agent', 'temporal difference'],
    'des': ['discrete event simulation', 'queueing network', 'arrival rate', 'service time', 'event list',
            'warm-up period', 'confidence interval', 'random number stream', 'Little law', 'server utilisation'],
}


def corpus(lib: Library, n: int = 4, seed: int = 1):
    rnd = random.Random(seed)
    for topic, phrases in TOPICS.items():
        for i in range(n):
            p = lib.add(Paper(key=f'{topic}{i}', title=f'A study of {phrases[i]}', authors=['Doe, J'], year=2020 + i, has_pdf=True))
            paras = []
            for _ in range(12):
                picks = rnd.sample(phrases, 5)
                paras.append('The ' + ', the '.join(picks) + ' matter here. We study the ' + picks[0] + ' and the ' + picks[1] + '.')
            (lib.folder(p.key) / 'content.md').write_text('<!-- page 1 -->\n' + '\n\n'.join(paras))


@pytest.fixture
def grouper(tmp_path, monkeypatch):
    monkeypatch.setattr(service, 'CHUNK_TOKENS', 120)  # several chunks per small paper
    lib = Library(tmp_path / 'lib')
    return Grouper(lib, NounPhrases(tmp_path / 'nltk'))


def test_two_topics_make_two_groups(grouper):
    corpus(grouper.lib)
    stats = grouper.build('')
    assert stats['papers'] == 8 and stats['chunks'] > 8
    g = grouper.groups('')
    top = [x for x in g['groups'] if x['level'] == 0]
    assert len(top) >= 2
    seen = {}
    for x in top:
        keys = {p['key'][:-1] for p in x['papers']}
        assert len(keys) == 1, f'a top group mixes topics: {x["label"]} {x["papers"]}'
        seen.setdefault(keys.pop(), []).append(x['label'])
    assert set(seen) == {'rl', 'des'}
    assert g['stale'] is False and g['job']['state'] == 'idle'


def test_ids_survive_a_rebuild_and_cache_is_used(grouper):
    corpus(grouper.lib)
    grouper.build('')
    before = {x['label']: x['id'] for x in grouper.groups('')['groups']}
    calls = []
    real = grouper.np.extract
    grouper.np.extract = lambda t: calls.append(t) or real(t)
    # One more paper on an existing topic.
    p = grouper.lib.add(Paper(key='rl9', title='Policy gradient again', authors=['Roe, K'], year=2025, has_pdf=True))
    (grouper.lib.folder(p.key) / 'content.md').write_text('The policy gradient and the reward shaping and the value function.')
    assert grouper.groups('')['stale'] is True
    grouper.build('')
    after = {x['label']: x['id'] for x in grouper.groups('')['groups']}
    assert 1 <= len(calls) <= 2, 'only the new paper is read again'
    kept = set(before.values()) & set(after.values())
    assert len(kept) >= len([x for x in before]) // 2


def test_sentence_case_keeps_names():
    from rc_sidecar.groups.naming import sentence_case
    ctx = 'agent personas in a trust game. Claude Opus and GPT-4 agents. LLM-generated text. quantum simulation'
    assert sentence_case('LLM-Generated Agent Personas', ctx) == 'LLM-generated agent personas'
    assert sentence_case('In-Context Learning with Claude Opus', ctx) == 'In-context Learning with Claude Opus'
    assert sentence_case('Trust Game Agents', ctx) == 'Trust game agents'
    assert sentence_case('Quantum Simulation with GPT-4', ctx) == 'Quantum simulation with GPT-4'
    assert sentence_case('Agent Configuration in Risk-Based Simulation', 'configuration of agents, risk, simulation') == \
        'Agent configuration in risk-based simulation'
    assert sentence_case('LLM-Powered Agent Simulations', 'agents') == 'LLM-powered agent Simulations'


def test_scope_and_api(tmp_path, monkeypatch):
    monkeypatch.setattr(service, 'CHUNK_TOKENS', 120)
    monkeypatch.setenv('RC_DATA', str(tmp_path / 'data'))
    c = TestClient(create_app('t' * 40, str(tmp_path / 'lib')))
    H = {'Authorization': 'Bearer ' + 't' * 40}
    lib = c.app.state.library
    corpus(lib)
    lib.collect('proj', ['des0', 'des1', 'des2', 'des3'])
    assert c.get('/library/groups', params={'collection': 'proj'}, headers=H).json()['built'] is None
    r = c.post('/library/groups/build', json={'collection': 'proj'}, headers=H).json()
    assert r['state'] == 'running'
    for _ in range(300):
        g = c.get('/library/groups', params={'collection': 'proj'}, headers=H).json()
        if g['job']['state'] != 'running':
            break
        time.sleep(0.1)
    assert g['job']['state'] == 'done', g['job']
    assert g['papers'] == 4
    assert all(p['key'].startswith('des') for x in g['groups'] for p in x['papers'])
    assert c.get('/library/groups', headers=H).json()['built'] is None  # the whole library is its own scope

    # Naming: a prompt per group with papers, replies stored, kept until the group changes.
    todo = c.get('/library/groups/naming', params={'collection': 'proj'}, headers=H).json()['todo']
    with_papers = [x for x in g['groups'] if x['papers']]
    assert len(todo) == len(with_papers) and 'Paper 1:' in todo[0]['prompt'] and 'Key phrases:' in todo[0]['prompt']
    replies = {t['id']: json.dumps({'name': f'topic {i}', 'summary': 'These papers study queues in simulation.'})
               for i, t in enumerate(todo)}
    replies[todo[0]['id']] = 'not json'
    r = c.post('/library/groups/names', json={'collection': 'proj', 'replies': replies, 'model': 'm'}, headers=H).json()
    assert r['named'] == len(todo) - 1 and r['failed'] == [todo[0]['id']]
    g = c.get('/library/groups', params={'collection': 'proj'}, headers=H).json()
    named = {x['id']: x for x in g['groups']}
    assert named[todo[1]['id']]['name'] == 'Topic 1' and named[todo[1]['id']]['summary'] == 'Queues in simulation.'
    assert named[todo[0]['id']]['name'] == ''
    left = c.get('/library/groups/naming', params={'collection': 'proj'}, headers=H).json()['todo']
    assert [t['id'] for t in left] == [todo[0]['id']], 'named groups are not asked again'
    assert len(c.get('/library/groups/naming', params={'collection': 'proj', 'force': True}, headers=H).json()['todo']) == len(todo)

    lib.delete('des0')
    g = c.get('/library/groups', params={'collection': 'proj'}, headers=H).json()
    assert g['stale'] and all(p['key'] != 'des0' for x in g['groups'] for p in x['papers'])
    assert not any(x['name'] for x in g['groups'] if any(True for _ in x['papers']) and x['id'] in replies
                   and len(x['papers']) != len(named[x['id']]['papers'])), 'a changed group loses its name'


SPIKE = HERE.parents[1] / 'spike' / 'qa' / 'papers'


@pytest.mark.live
@pytest.mark.skipif(not list(SPIKE.glob('*.pdf')), reason='spike papers not downloaded')
def test_live_group_spike_papers(tmp_path):
    from rc_sidecar.library.importer import import_pdf
    lib = Library(tmp_path / 'lib')
    for pdf in sorted(SPIKE.glob('*.pdf')):
        import_pdf(lib, pdf, online=False)
    g = Grouper(lib, NounPhrases(tmp_path / 'nltk'))
    t = time.monotonic()
    print('\nfirst build', g.build(''), f'{time.monotonic() - t:.1f}s')
    t = time.monotonic()
    g.build('')
    print(f'rebuild from cache {time.monotonic() - t:.1f}s')
    out = g.groups('')
    for x in out['groups']:
        if x['level'] <= 1:
            print(f"L{x['level']} {x['label'][:60]:60} {[p['key'] for p in x['papers']]}")
    grouped = {p['key'] for x in out['groups'] if x['level'] == 0 for p in x['papers']}
    print(f'{len(grouped)} of 20 papers in a top-level group')
    multi = [x for x in out['groups'] if x['level'] == 0 and len(x['papers']) >= 2]
    assert len(grouped) >= 14 and len(multi) >= 6, 'groups should link papers, not hold one each'
