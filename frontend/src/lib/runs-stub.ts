// Two runs for the browser preview, where there is no Go backend or tracking server.
import type { tracking, main } from './wailsjs/go/models';

const t0 = Date.UTC(2026, 11, 17, 9, 0);
const loss = (scale: number) => Array.from({ length: 20 }, (_, i) => ({ key: 'loss', value: scale / (i + 1) + 0.05, timestamp: t0 + i * 1000, step: i }));

function run(id: string, name: string, lr: string, scale: number, status = 'FINISHED'): tracking.Run {
	const hist = loss(scale);
	return {
		info: { run_id: id, run_uuid: id, run_name: name, experiment_id: '1', user_id: 'you', status, start_time: t0, end_time: status === 'RUNNING' ? undefined : t0 + 95_000, artifact_uri: `mlflow-artifacts:/1/${id}/artifacts`, lifecycle_stage: 'active' },
		data: {
			metrics: [hist[hist.length - 1], { key: 'accuracy', value: 1 - scale / 4, timestamp: t0, step: 0 }],
			params: [{ key: 'lr', value: lr }, { key: 'model', value: 'llama-3-8b' }],
			tags: [{ key: 'mlflow.runName', value: name }, { key: 'game', value: 'trust' }]
		},
		inputs: name === 'baseline' ? { dataset_inputs: [{ tags: [{ key: 'mlflow.data.context', value: 'training' }], dataset: { name: 'games', digest: 'abc123', source_type: 'http', source: '{"url": "https://example.com/games.csv"}' } }] } : {}
	} as unknown as tracking.Run;
}

export const stubRuns = [run('a'.repeat(32), 'baseline', '0.01', 1), run('b'.repeat(32), 'higher-lr', '0.1', 0.6), run('c'.repeat(32), 'in-progress', '0.05', 0.8, 'RUNNING')];

export const stubExperiments = [
	{ experiment_id: '0', name: 'Default', artifact_location: '', lifecycle_stage: 'active', last_update_time: t0, creation_time: t0, runs: 0 },
	{ experiment_id: '1', name: 'trust-game', artifact_location: '', lifecycle_stage: 'active', last_update_time: t0, creation_time: t0, runs: 3 }
] as main.ExperimentSummary[];

export function stubHistory(runID: string, key: string): tracking.Metric[] {
	const r = stubRuns.find((x) => x.info.run_id === runID);
	const scale = r?.info.run_name === 'baseline' ? 1 : r?.info.run_name === 'higher-lr' ? 0.6 : 0.8;
	return key === 'loss' ? loss(scale) : (r?.data.metrics ?? []).filter((m) => m.key === key);
}
