<!-- Runs: what the project's code logged with mlflow, read straight from runs/mlflow.db.
     Pick an experiment, filter and sort with MLflow's own syntax, tick runs to compare their metrics. -->
<script lang="ts">
	import { SectionHeader, Panel, Button, Input, Select, Tag } from '@cyberpunk-apps/neondeck';
	import { onMount } from 'svelte';
	import MetricChart, { type Series } from '#lib/MetricChart.svelte';
	import LaunchesPanel from '#lib/LaunchesPanel.svelte';
	import { backend, workspace, inWails, type ExperimentSummary, type Run, type ArtifactEntry, type LoggedModel } from '#lib';
	import { fmt, num, duration, started, metricMap, paramMap, userTags, keysOf, orderClause, statusTone, SERIES, FOCUS_LAUNCH } from '#lib/runs.js';

	const project = $derived(workspace.project);
	const root = $derived(project?.path ?? '');

	let experiments = $state<ExperimentSummary[]>([]);
	const ALL = '*'; // every experiment
	let exp = $state('');
	let poke = $state(0);
	let runs = $state<Run[]>([]);
	let filter = $state('');
	let applied = $state('');
	let sort = $state<{ kind: 'metrics' | 'params' | 'attributes'; key: string; desc: boolean }>({ kind: 'attributes', key: 'start_time', desc: true });
	let error = $state('');
	let tracking = $state('');

	// Ticked runs keep their colour slot while others come and go: colour follows the run.
	let picked = $state<{ id: string; slot: number }[]>([]);
	let detail = $state<string | null>(null);

	const metricKeys = $derived(keysOf(runs, metricMap));
	const paramKeys = $derived(keysOf(runs, paramMap));
	const shownParams = $derived(paramKeys.slice(0, 5));
	const shownMetrics = $derived(metricKeys.slice(0, 5));
	const detailRun = $derived(runs.find((r) => r.info.run_id === detail) ?? null);

	async function loadExperiments() {
		if (!root) return;
		experiments = await backend.runExperiments(root);
		// Start on the experiment with the most recent activity that has runs.
		if (exp !== ALL && !experiments.some((e) => e.experiment_id === exp)) {
			const withRuns = experiments.filter((e) => e.runs > 0).sort((a, b) => b.last_update_time - a.last_update_time);
			exp = (withRuns[0] ?? experiments[0])?.experiment_id ?? '';
		}
	}

	async function loadRuns() {
		if (!root || !exp) return;
		try {
			const ids = exp === ALL ? experiments.map((e) => e.experiment_id) : [exp];
			runs = await backend.searchRuns(root, ids, applied, [orderClause(sort.kind, sort.key, sort.desc)]);
			error = '';
		} catch (e) {
			error = String((e as Error)?.message ?? e);
		}
		const ids = new Set(runs.map((r) => r.info.run_id));
		picked = picked.filter((p) => ids.has(p.id));
		if (detail && !ids.has(detail)) detail = null;
	}

	async function refresh() {
		await loadExperiments().catch((e) => (error = String(e?.message ?? e)));
		await loadRuns();
	}

	$effect(() => {
		void root;
		if (!root) return;
		backend.trackingInfo(root).then((t) => (tracking = t.uri)).catch(() => {});
		refresh();
	});
	// Runs in progress keep logging: look again every three seconds while the view is open.
	onMount(() => {
		const timer = setInterval(() => !document.hidden && refresh(), 3000);
		return () => clearInterval(timer);
	});

	function choose(id: string) {
		exp = id;
		picked = [];
		detail = null;
		loadRuns();
	}

	// A launch's runs, wherever they went.
	function showLaunch(id: string) {
		exp = ALL;
		filter = `tags.\`rc.launch\` = '${id}'`;
		picked = [];
		detail = null;
		apply();
	}

	async function rerun(launch: string) {
		try {
			const l = await backend.rerunLaunch(root, launch);
			sessionStorage.setItem(FOCUS_LAUNCH, l.id);
			poke++;
		} catch (e) {
			error = String((e as Error)?.message ?? e);
		}
	}
	const launchOf = (r: Run) => r.data.tags?.find((t) => t.key === 'rc.launch')?.value ?? '';

	function apply(e?: Event) {
		e?.preventDefault();
		applied = filter.trim();
		loadRuns();
	}

	function sortBy(kind: 'metrics' | 'params' | 'attributes', key: string) {
		sort = { kind, key, desc: sort.kind === kind && sort.key === key ? !sort.desc : kind !== 'params' && key !== 'run_name' };
		loadRuns();
	}
	const ariaSort = (kind: string, key: string) => (sort.kind === kind && sort.key === key ? (sort.desc ? 'descending' : 'ascending') : 'none');

	function toggle(id: string) {
		if (picked.some((p) => p.id === id)) {
			picked = picked.filter((p) => p.id !== id);
			return;
		}
		const used = new Set(picked.map((p) => p.slot));
		const slot = [...SERIES.keys()].find((i) => !used.has(i));
		if (slot === undefined) {
			error = 'Up to eight runs at once. Untick one first.';
			return;
		}
		picked = [...picked, { id, slot }];
	}
	const slotOf = (id: string) => picked.find((p) => p.id === id)?.slot;

	// The chart: ticked runs, or the open run when none are ticked.
	const charted = $derived(picked.length ? picked.map((p) => ({ run: runs.find((r) => r.info.run_id === p.id), slot: p.slot })).filter((c) => c.run) : detailRun ? [{ run: detailRun, slot: 0 }] : []);
	// Metrics logged over steps come first: they have a curve to show.
	const chartKeys = $derived.by(() => {
		const rs = charted.map((c) => c.run!);
		const stepped = new Set(rs.flatMap((r) => (r.data.metrics ?? []).filter((m) => Number(m.step) > 0).map((m) => m.key)));
		return keysOf(rs, metricMap).sort((a, b) => Number(stepped.has(b)) - Number(stepped.has(a)));
	});
	let metric = $state('');
	$effect(() => {
		if (!chartKeys.includes(metric)) metric = chartKeys[0] ?? '';
	});
	let series = $state<Series[]>([]);
	$effect(() => {
		const want = charted.map((c) => ({ run: c.run!, slot: c.slot }));
		const key = metric;
		void runs; // refresh with the table
		if (!key || !want.length) {
			series = [];
			return;
		}
		Promise.all(
			want.map(async ({ run, slot }) => ({
				id: run.info.run_id,
				name: run.info.run_name || run.info.run_id.slice(0, 8),
				color: SERIES[slot],
				points: (await backend.metricHistory(root, run.info.run_id, key)).map((m) => ({ step: Number(m.step), value: num(m.value) })).sort((a, b) => a.step - b.step)
			}))
		).then((s) => {
			if (key === metric) series = s;
		});
	});

	// Artifacts of the open run, one folder at a time.
	let artDir = $state('');
	let artifacts = $state<ArtifactEntry[]>([]);
	$effect(() => {
		const id = detail;
		const dir = artDir;
		if (!id) return;
		backend.runArtifacts(root, id, dir).then((a) => (artifacts = a)).catch(() => (artifacts = []));
	});
	// Logged models of the open run.
	let models = $state<LoggedModel[]>([]);
	$effect(() => {
		const id = detail;
		void runs; // follow the refresh
		if (!id) {
			models = [];
			return;
		}
		backend.runModels(root, id).then((m) => (models = m)).catch(() => (models = []));
	});
	const modelStatus = (s: string) => s.replace('LOGGED_MODEL_', '').replace('UPLOAD_', '').toLowerCase();
	function latestMetrics(m: LoggedModel): { key: string; value: number }[] {
		const by = new Map<string, { key: string; value: number; step: number }>();
		for (const x of m.data.metrics ?? []) {
			const prev = by.get(x.key);
			if (!prev || Number(x.step) >= prev.step) by.set(x.key, { key: x.key, value: num(x.value), step: Number(x.step) });
		}
		return [...by.values()];
	}

	function open(id: string) {
		detail = detail === id ? null : id;
		artDir = '';
	}
	// A dataset's source is JSON, such as {"url": ...} or {"path": ...}. Show its one value when it has one.
	function datasetSource(src: string): string {
		try {
			const v = Object.values(JSON.parse(src) as Record<string, unknown>);
			return v.length === 1 && typeof v[0] === 'string' ? v[0] : src;
		} catch {
			return src;
		}
	}
	const isImage = (p: string) => /\.(png|jpe?g|gif|svg|webp)$/i.test(p);
	const artURL = (p: string) => `/run-artifacts/${detail}/${p.split('/').map(encodeURIComponent).join('/')}`;
	const size = (n: number) => (n < 1024 ? `${n} B` : n < 1048576 ? `${(n / 1024).toFixed(1)} KB` : `${(n / 1048576).toFixed(1)} MB`);

	const example = `import mlflow

mlflow.set_experiment("my-experiment")
with mlflow.start_run(run_name="first"):
    mlflow.log_param("lr", 0.01)
    for step in range(10):
        mlflow.log_metric("loss", 1 / (step + 1), step=step)`;
</script>

<div class="content">
	<SectionHeader index="01" zh="实验" title="Runs" meta={project?.meta.name ?? 'no project open'} />

	{#if !project}
		<Panel title="No project" index="02"><p>Open a project to see its runs.</p></Panel>
	{:else}
		<div class="layout">
			<nav class="exps" aria-label="Experiments">
				<span class="nd-label">Experiments</span>
				<ul>
					<li>
						<button type="button" class:on={exp === ALL} aria-current={exp === ALL ? 'true' : undefined} onclick={() => choose(ALL)}>
							<span>All experiments</span><span class="nd-meta">{experiments.reduce((n, e) => n + e.runs, 0)}</span>
						</button>
					</li>
					{#each experiments as e (e.experiment_id)}
						<li>
							<button type="button" class:on={e.experiment_id === exp} aria-current={e.experiment_id === exp ? 'true' : undefined} onclick={() => choose(e.experiment_id)}>
								<span>{e.name}</span><span class="nd-meta">{e.runs}</span>
							</button>
						</li>
					{/each}
				</ul>
				{#if tracking}<p class="nd-meta small">Server for this session: <code>{tracking}</code>. Terminals and kernels already point mlflow at it.</p>{/if}
			</nav>

			<div class="main">
				<LaunchesPanel {root} {poke} onruns={showLaunch} />
				<form class="filter" onsubmit={apply}>
					<Input label="Filter" bind:value={filter} hint={"MLflow syntax, such as metrics.loss < 0.5 and params.lr = '0.01'"} error={error && applied ? error : ''} />
					<Button type="submit" variant="outline">Apply</Button>
					{#if applied}<Button variant="ghost" onclick={() => { filter = ''; apply(); }}>Clear</Button>{/if}
				</form>
				{#if error && !applied}<p class="err" role="alert">{error}</p>{/if}

				{#if !runs.length}
					<Panel title={applied ? 'No runs match' : 'No runs yet'} index="02">
						{#if applied}
							<p>Nothing in this experiment matches the filter.</p>
						{:else}
							<p>Log runs with the normal mlflow API, from a terminal or a kernel in this project:</p>
							<pre class="snippet">{example}</pre>
							<p class="nd-meta">Install it in the project first: <code>%pip install mlflow-skinny</code> in a kernel, or <code>uv pip install mlflow-skinny</code> in a terminal.</p>
							<p class="nd-meta">Use Launch in the Code view to record the command, a copy of the code and the packages with each run, so you can run it again later.</p>
						{/if}
					</Panel>
				{:else}
					<div class="tablewrap">
						<table>
							<caption class="sr-only">Runs in the experiment. Tick runs to compare them in the chart.</caption>
							<thead>
								<tr>
									<th scope="col"><span class="sr-only">Compare</span></th>
									<th scope="col" aria-sort={ariaSort('attributes', 'run_name')}><button type="button" onclick={() => sortBy('attributes', 'run_name')}>Run</button></th>
									<th scope="col" aria-sort={ariaSort('attributes', 'status')}><button type="button" onclick={() => sortBy('attributes', 'status')}>Status</button></th>
									<th scope="col" aria-sort={ariaSort('attributes', 'start_time')}><button type="button" onclick={() => sortBy('attributes', 'start_time')}>Started</button></th>
									<th scope="col">Took</th>
									{#each shownParams as k (k)}<th scope="col" class="p" aria-sort={ariaSort('params', k)}><button type="button" onclick={() => sortBy('params', k)}>{k}</button></th>{/each}
									{#each shownMetrics as k (k)}<th scope="col" class="m" aria-sort={ariaSort('metrics', k)}><button type="button" onclick={() => sortBy('metrics', k)}>{k}</button></th>{/each}
								</tr>
							</thead>
							<tbody>
								{#each runs as r (r.info.run_id)}
									{@const slot = slotOf(r.info.run_id)}
									{@const ms = metricMap(r)}
									{@const ps = paramMap(r)}
									<tr class:open={detail === r.info.run_id}>
										<td class="pick">
											<input type="checkbox" checked={slot !== undefined} onchange={() => toggle(r.info.run_id)} aria-label={`Compare ${r.info.run_name}`} />
											{#if slot !== undefined}<span class="key" style:background={SERIES[slot]} aria-hidden="true"></span>{/if}
										</td>
										<th scope="row"><button type="button" class="name" aria-expanded={detail === r.info.run_id} onclick={() => open(r.info.run_id)}>{r.info.run_name || r.info.run_id.slice(0, 8)}</button></th>
										<td><Tag tone={statusTone(r.info.status)}>{r.info.status.toLowerCase()}</Tag></td>
										<td class="nd-meta">{started(r.info.start_time)}</td>
										<td class="nd-meta">{duration(r)}</td>
										{#each shownParams as k (k)}<td class="p">{ps[k] ?? '—'}</td>{/each}
										{#each shownMetrics as k (k)}<td class="m">{k in ms ? fmt(ms[k]) : '—'}</td>{/each}
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
					{#if paramKeys.length > shownParams.length || metricKeys.length > shownMetrics.length}
						<p class="nd-meta small">The table shows the five most common params and metrics. Open a run for all of them.</p>
					{/if}

					{#if charted.length}
						<Panel title={picked.length ? `Comparing ${picked.length} ${picked.length === 1 ? 'run' : 'runs'}` : 'Metrics'} index="02">
							{#if chartKeys.length > 1}
								<div class="metricpick"><Select label="Metric" bind:value={metric} options={chartKeys.map((k) => ({ value: k, label: k }))} /></div>
							{/if}
							{#if metric && series.length}<MetricChart {metric} {series} />{:else if !chartKeys.length}<p class="nd-meta">These runs logged no metrics.</p>{/if}
						</Panel>
					{/if}

					{#if detailRun}
						{@const r = detailRun}
						<Panel title={r.info.run_name || r.info.run_id} index="03" meta={r.info.run_id}>
							{#if launchOf(r)}
								<p class="from">From launch <code>{launchOf(r)}</code>: <code>{r.data.tags?.find((t) => t.key === 'mlflow.source.name')?.value}</code>
									<Button size="sm" variant="outline" onclick={() => rerun(launchOf(r))}>Run again</Button></p>
							{/if}
							<div class="detail">
								<section aria-label="Parameters">
									<span class="nd-label">Params</span>
									<dl>{#each r.data.params ?? [] as p (p.key)}<dt>{p.key}</dt><dd>{p.value}</dd>{:else}<dd class="nd-meta">None.</dd>{/each}</dl>
								</section>
								<section aria-label="Latest metric values">
									<span class="nd-label">Metrics, latest</span>
									<dl>{#each r.data.metrics ?? [] as m (m.key)}<dt>{m.key}</dt><dd>{fmt(num(m.value))} <span class="nd-meta">step {m.step}</span></dd>{:else}<dd class="nd-meta">None.</dd>{/each}</dl>
								</section>
								<section aria-label="Tags">
									<span class="nd-label">Tags</span>
									<dl>{#each userTags(r) as t (t.key)}<dt>{t.key}</dt><dd>{t.value}</dd>{:else}<dd class="nd-meta">None.</dd>{/each}</dl>
								</section>
							</div>
							{#if models.length}
								<section class="inputs" aria-label="Logged models">
									<span class="nd-label">Models</span>
									<ul>
										{#each models as m (m.info.model_id)}
											<li>
												<code>{m.info.name}</code>
												<Tag tone={m.info.status === 'LOGGED_MODEL_READY' ? 'success' : m.info.status === 'LOGGED_MODEL_PENDING' ? 'info' : 'danger'}>{modelStatus(m.info.status)}</Tag>
												{#if m.info.model_type}<span class="nd-meta">{m.info.model_type}</span>{/if}
												{#each latestMetrics(m) as x (x.key)}<span class="nd-meta">{x.key} <b>{fmt(x.value)}</b></span>{/each}
												<span class="src" title="Load it with mlflow.pyfunc.load_model, or the flavor's own load_model">models:/{m.info.model_id}</span>
											</li>
										{/each}
									</ul>
								</section>
							{/if}
							{#if r.inputs?.dataset_inputs?.length}
								<section class="inputs" aria-label="Datasets">
									<span class="nd-label">Datasets</span>
									<ul>
										{#each r.inputs.dataset_inputs as d (d.dataset.name + d.dataset.digest)}
											{@const ctx = d.tags?.find((t) => t.key === 'mlflow.data.context')?.value}
											<li>
												<code>{d.dataset.name || '(no name)'}</code>
												{#if ctx}<Tag tone="info">{ctx}</Tag>{/if}
												<span class="nd-meta">digest {d.dataset.digest} · {d.dataset.source_type}</span>
												{#if datasetSource(d.dataset.source)}<span class="src">{datasetSource(d.dataset.source)}</span>{/if}
											</li>
										{/each}
									</ul>
								</section>
							{/if}
							<section class="arts" aria-label="Artifacts">
								<span class="nd-label">Artifacts{artDir ? ` / ${artDir}` : ''}</span>
								{#if artDir}<Button size="sm" variant="ghost" onclick={() => (artDir = artDir.split('/').slice(0, -1).join('/'))}>Up</Button>{/if}
								{#if !artifacts.length}<p class="nd-meta">{inWails ? 'None.' : 'Artifacts show in the app.'}</p>{/if}
								<ul>
									{#each artifacts as a (a.path)}
										<li>
											{#if a.dir}
												<button type="button" class="link" onclick={() => (artDir = a.path)}>{a.path.split('/').pop()}/</button>
											{:else}
												<span>{a.path.split('/').pop()}</span> <span class="nd-meta">{size(a.size)}</span>
												{#if isImage(a.path)}<img src={artURL(a.path)} alt={`Artifact ${a.path} from run ${r.info.run_name}`} loading="lazy" />{/if}
											{/if}
										</li>
									{/each}
								</ul>
							</section>
						</Panel>
					{/if}
				{/if}
			</div>
		</div>
	{/if}
</div>

<style>
	.content { padding: var(--nd-space-10) var(--nd-gutter); }
	.layout { display: grid; grid-template-columns: 14rem minmax(0, 1fr); gap: var(--nd-space-8); margin-top: var(--nd-space-6); }
	.exps ul { list-style: none; margin: var(--nd-space-2) 0; padding: 0; display: grid; gap: 2px; }
	.exps button { width: 100%; display: flex; justify-content: space-between; gap: 0.5rem; background: none; border: 1px solid transparent; color: var(--nd-text); padding: 0.35rem 0.5rem; text-align: left; font: inherit; cursor: pointer; }
	.exps button:hover { border-color: var(--nd-line-strong); }
	.exps button.on { border-color: var(--nd-line-strong); background: var(--nd-surface-2); }
	.small { font-size: 0.8rem; }
	.main { display: grid; gap: var(--nd-space-6); align-content: start; min-width: 0; }
	.filter { display: flex; gap: var(--nd-space-3); align-items: start; }
	.filter :global(.nd-field), .filter > :global(:first-child) { flex: 1; }
	.filter :global(button) { margin-top: 1.4rem; }
	.err { color: var(--nd-text); border-left: 3px solid var(--nd-series-8); padding-left: 0.6rem; margin: 0; }
	.snippet { background: var(--nd-surface-1); padding: var(--nd-space-3); overflow: auto; font-size: 0.85rem; }
	.tablewrap { overflow: auto; max-height: 26rem; border: 1px solid var(--nd-line); }
	table { border-collapse: collapse; width: 100%; font-size: 0.9rem; }
	thead th { position: sticky; top: 0; background: var(--nd-surface-1); z-index: 1; }
	th, td { padding: 0.35rem 0.6rem; text-align: left; border-bottom: 1px solid var(--nd-line); white-space: nowrap; }
	thead th, thead button { color: var(--nd-text-dim); font-size: 0.8rem; font-weight: normal; text-transform: uppercase; letter-spacing: 0.04em; }
	thead button { background: none; border: 0; font-family: inherit; cursor: pointer; padding: 0; }
	th[aria-sort='ascending'] button::after { content: ' ▲'; }
	th[aria-sort='descending'] button::after { content: ' ▼'; }
	th[aria-sort='ascending'] button, th[aria-sort='descending'] button { color: var(--nd-text); }
	td.m, th.m { text-align: right; font-family: var(--nd-font-mono); }
	td.p { font-family: var(--nd-font-mono); }
	tbody th { font-weight: normal; }
	tr.open { background: var(--nd-surface-2); }
	.pick { width: 2.6rem; }
	.pick input { width: 1.1rem; height: 1.1rem; vertical-align: middle; accent-color: var(--nd-series-2); }
	.key { display: inline-block; width: 0.7rem; height: 0.25rem; border-radius: 2px; margin-left: 0.3rem; vertical-align: middle; }
	.name, .link { background: none; border: 0; color: var(--nd-text); font: inherit; text-decoration: underline; text-underline-offset: 3px; cursor: pointer; padding: 0; }
	.from { display: flex; align-items: center; gap: var(--nd-space-3); flex-wrap: wrap; margin: 0 0 var(--nd-space-4); }
	.metricpick { max-width: 18rem; margin-bottom: var(--nd-space-3); }
	.detail { display: grid; grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr)); gap: var(--nd-space-6); }
	dl { display: grid; grid-template-columns: auto 1fr; gap: 0.2rem 0.8rem; margin: var(--nd-space-2) 0 0; font-size: 0.9rem; }
	dt { color: var(--nd-text-dim); font-family: var(--nd-font-mono); }
	dd { margin: 0; font-family: var(--nd-font-mono); overflow-wrap: anywhere; }
	.arts { margin-top: var(--nd-space-6); }
	.inputs { margin-top: var(--nd-space-6); }
	.inputs ul { list-style: none; padding: 0; margin: var(--nd-space-2) 0 0; display: grid; gap: var(--nd-space-2); }
	.inputs li { display: flex; flex-wrap: wrap; gap: var(--nd-space-3); align-items: center; }
	.inputs .src { font-family: var(--nd-font-mono); font-size: 0.8rem; overflow-wrap: anywhere; }
	.arts ul { list-style: none; padding: 0; margin: var(--nd-space-2) 0 0; display: grid; gap: var(--nd-space-2); }
	.arts img { display: block; max-width: min(100%, 40rem); margin-top: 0.4rem; background: #fff; }
	.sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
	@media (max-width: 900px) { .layout { grid-template-columns: 1fr; } }
</style>
