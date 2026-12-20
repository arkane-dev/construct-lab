<!-- Figures and tables from runs, for the Paper view. Inserting one copies the run's file into
     paper/figures/ or paper/tables/ and records the run and the copy's hash in paper/sources.json.
     "In the paper" shows each copy and whether its run was redone, its file changed, or the copy
     was edited, and brings copies up to date. -->
<script lang="ts">
	import { Dialog, Tabs, Button, Select, Tag } from '@cyberpunk-apps/neondeck';
	import { backend, inWails } from '#lib';
	import type { SourceStatus, AnalysisRecord, ArtifactEntry } from '#lib/backend.js';

	interface Props {
		root: string;
		open: boolean; // bindable
		sources: SourceStatus[]; // bindable: the page shows how many are out of date
		oninsert: (snippet: string, what: string) => void;
	}
	let { root, open = $bindable(), sources = $bindable(), oninsert }: Props = $props();

	let tab = $state('paper');
	let error = $state('');
	let note = $state('');
	const msg = (e: unknown) => String((e as Error)?.message ?? e);

	export async function refresh() {
		try {
			sources = await backend.paperSources(root);
		} catch (e) {
			error = msg(e);
		}
	}

	// Opening with copies out of date shows them first.
	let wasOpen = false;
	$effect.pre(() => {
		if (open && !wasOpen && sources.some((s) => ['redone', 'changed', 'missing'].includes(s.state))) tab = 'paper';
		wasOpen = open;
	});
	$effect(() => {
		if (!open) return;
		error = '';
		note = '';
		refresh();
		if (tab === 'analyses') loadAnalyses();
		if (tab === 'runs') loadExperiments();
	});

	// --- Inserting ---
	async function add(runId: string, artifact: string, metric = '') {
		error = '';
		try {
			if (metric) note = `Drawing ${metric}…`;
			const s = metric ? await backend.addMetricPlot(root, runId, metric) : await backend.addFromRun(root, runId, artifact);
			note = '';
			await refresh();
			oninsert(s.snippet, s.path);
			open = false;
		} catch (e) {
			error = msg(e);
		}
	}

	// --- Analyses: each has its APA tables as tables.tex ---
	let analyses = $state<AnalysisRecord[] | null>(null);
	async function loadAnalyses() {
		try {
			analyses = (await backend.analyses(root)).filter((a) => !a.dropped && !a.deleted);
		} catch (e) {
			error = msg(e);
		}
	}

	// --- Runs: pick an experiment and a run, then one of its figures or .tex files ---
	let experiments = $state<{ value: string; label: string }[]>([]);
	let experiment = $state('');
	let runs = $state<{ id: string; name: string; time: number; metrics: string[] }[]>([]);
	let run = $state('');
	let files = $state<ArtifactEntry[] | null>(null);
	async function loadExperiments() {
		if (experiments.length) return;
		try {
			const ex = await backend.runExperiments(root);
			experiments = ex.map((e) => ({ value: e.experiment_id, label: e.name }));
			if (!experiment && experiments.length) pickExperiment(experiments[0].value);
		} catch (e) {
			error = msg(e);
		}
	}
	async function pickExperiment(id: string) {
		experiment = id;
		run = '';
		files = null;
		try {
			const rs = await backend.searchRuns(root, [id], '', ['attributes.start_time DESC']);
			runs = rs.slice(0, 100).map((r) => ({
				id: r.info.run_id,
				name: r.info.run_name || r.info.run_id.slice(0, 8),
				time: r.info.start_time,
				metrics: [...new Set((r.data?.metrics ?? []).map((m) => m.key))].sort()
			}));
		} catch (e) {
			error = msg(e);
		}
	}
	const usable = (p: string) => /\.(png|jpe?g|pdf|tex)$/i.test(p);
	const isTex = (p: string) => /\.tex$/i.test(p);
	const isImage = (p: string) => /\.(png|jpe?g)$/i.test(p);
	async function pickRun(id: string) {
		run = id;
		files = null;
		// Walk the run's folders, a few levels down, for files that can go in a paper.
		const out: ArtifactEntry[] = [];
		const walk = async (dir: string, depth: number) => {
			for (const e of await backend.runArtifacts(root, id, dir)) {
				if (out.length >= 200) return;
				if (e.dir && depth < 3) await walk(e.path, depth + 1);
				else if (!e.dir && usable(e.path)) out.push(e);
			}
		};
		try {
			await walk('', 0);
			if (run === id) files = out;
		} catch (e) {
			error = msg(e);
		}
	}
	const metricsOf = $derived(runs.find((r) => r.id === run)?.metrics ?? []);
	const artURL = (id: string, p: string) => `/run-artifacts/${id}/${p.split('/').map(encodeURIComponent).join('/')}`;

	// --- In the paper ---
	let confirm = $state('');
	async function update(s: SourceStatus) {
		error = '';
		const force = s.state === 'edited';
		if (force && confirm !== s.path) {
			confirm = s.path;
			return;
		}
		confirm = '';
		try {
			await backend.updatePaperSource(root, s.path, force);
			note = `Copied ${name(s.path)} again from run ${s.newer ? s.newer.slice(0, 8) : s.runId.slice(0, 8)}.`;
			await refresh();
		} catch (e) {
			error = msg(e);
		}
	}
	async function forget(s: SourceStatus) {
		error = '';
		try {
			await backend.forgetPaperSource(root, s.path);
			note = `${name(s.path)} stays in paper/, no longer linked to its run.`;
			await refresh();
		} catch (e) {
			error = msg(e);
		}
	}

	const name = (p: string) => p.split('/').pop() ?? p;
	const when = (t: string | number) => new Date(t).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
	const stateText: Record<string, string> = {
		ok: 'up to date',
		edited: 'edited in the paper',
		missing: 'copy deleted',
		changed: "run's file changed",
		redone: 'run redone',
		gone: 'run gone'
	};
	const stateTone = (s: string) => (s === 'ok' ? 'success' : s === 'gone' || s === 'edited' ? 'info' : 'warning');
	const explain = (s: SourceStatus) =>
		({
			ok: '',
			edited: 'The copy differs from what was copied. Updating replaces your edits.',
			missing: 'The copy is gone from paper/. Updating copies it again.',
			changed: s.metric ? `The run logged more values of ${s.metric} after it was drawn.` : "The run's file changed after it was copied.",
			redone: `Run ${s.runName} ran again on ${s.newerAt ? when(s.newerAt) : 'a later date'}.`,
			gone: s.metric ? `The run or its ${s.metric} values are gone. The plot in paper/ stays.` : 'The run or its file is gone. The copy in paper/ stays.'
		})[s.state] ?? '';
</script>

<Dialog bind:open title="Figures and tables" size="lg">
	<Tabs
		label="Where from"
		bind:value={tab}
		items={[
			{ value: 'paper', label: `In the paper (${sources.length})` },
			{ value: 'analyses', label: 'Analyses' },
			{ value: 'runs', label: 'Runs' }
		]}
	>
		{#snippet children(v)}
			<div class="body">
				{#if v === 'paper'}
					{#if !sources.length}
						<p class="nd-meta">Nothing from a run yet. Pick an analysis's table or a run's figure from the other tabs.</p>
					{:else}
						<ul class="list">
							{#each sources as s (s.path)}
								<li>
									<div class="head">
										<code>{s.path.replace(/^paper\//, '')}</code>
										<Tag tone={stateTone(s.state)}>{stateText[s.state] ?? s.state}</Tag>
										{#if !s.inserted}<Tag tone="info">not in the text</Tag>{/if}
									</div>
									<p class="nd-meta">From {s.experiment ? `${s.experiment} / ` : ''}{s.runName || s.runId.slice(0, 8)}, {#if s.metric}a plot of <code>{s.metric}</code>. Drawn{:else}<code>{s.artifact}</code>. Copied{/if} {when(s.copied)}. {explain(s)}</p>
									<div class="row">
										{#if s.state !== 'ok' && s.state !== 'gone'}
											<Button size="sm" variant={s.state === 'edited' ? 'danger' : 'primary'} onclick={() => update(s)} disabled={!inWails}>
												{s.state === 'edited' ? (confirm === s.path ? 'Replace my edits?' : 'Replace with the run’s copy') : s.state === 'redone' ? 'Use the newer run' : s.metric ? 'Draw again' : 'Copy again'}<span class="vh"> for {name(s.path)}</span>
											</Button>
										{/if}
										{#if !s.inserted}
											<Button size="sm" variant="outline" onclick={() => { oninsert(s.snippet, s.path); open = false; }}>Insert<span class="vh"> {name(s.path)}</span></Button>
										{/if}
										<Button size="sm" variant="ghost" onclick={() => forget(s)} disabled={!inWails}>Unlink from the run<span class="vh">: {name(s.path)}</span></Button>
									</div>
								</li>
							{/each}
						</ul>
					{/if}
				{:else if v === 'analyses'}
					{#if analyses === null}
						<p class="nd-meta">Loading…</p>
					{:else if !analyses.length}
						<p class="nd-meta">No analyses yet. Run one in the Analysis view.</p>
					{:else}
						<ul class="list">
							{#each analyses as a (a.runId)}
								<li class="pick">
									<div>
										<div class="head"><strong>{a.name}</strong> <Tag tone={a.status === 'confirmatory' ? 'success' : a.status === 'interim' ? 'warning' : 'info'}>{a.status}</Tag></div>
										<p class="nd-meta">{a.testName}, {when(a.time)}{a.hypothesis ? `, ${a.hypothesis}` : ''}</p>
									</div>
									<Button size="sm" onclick={() => add(a.runId, 'tables.tex')} disabled={!inWails}>Insert its tables<span class="vh"> ({a.name}, {when(a.time)})</span></Button>
								</li>
							{/each}
						</ul>
					{/if}
				{:else}
					{#if !experiments.length}
						<p class="nd-meta">No runs in this project yet.</p>
					{:else}
						<div class="pickers">
							<Select label="Experiment" value={experiment} options={experiments} onchange={(e) => pickExperiment((e.currentTarget as HTMLSelectElement).value)} />
							<Select
								label="Run"
								value={run}
								options={[{ value: '', label: runs.length ? 'Pick a run' : 'No runs' }, ...runs.map((r) => ({ value: r.id, label: `${r.name}, ${when(r.time)}` }))]}
								onchange={(e) => pickRun((e.currentTarget as HTMLSelectElement).value)}
							/>
						</div>
						{#if run && metricsOf.length}
							<h3 class="nd-label sub">Plots of its metrics</h3>
							<ul class="metrics">
								{#each metricsOf as m (m)}
									<li>
										<code>{m}</code>
										<Button size="sm" variant="outline" onclick={() => add(run, '', m)} disabled={!inWails}>Insert plot<span class="vh"> of {m}</span></Button>
									</li>
								{/each}
							</ul>
							<p class="nd-meta">The app draws each as a PDF from the run's history, by step. Later values in the run show it as changed.</p>
							<h3 class="nd-label sub">Its files</h3>
						{/if}
						{#if run && files === null}
							<p class="nd-meta">Looking through its files…</p>
						{:else if files && !files.length}
							<p class="nd-meta">This run has no PNG, JPEG, PDF or .tex files.</p>
						{:else if files}
							<ul class="grid">
								{#each files as f (f.path)}
									<li>
										{#if isImage(f.path)}<img src={artURL(run, f.path)} alt="" loading="lazy" />{:else}<span class="ext">{f.path.split('.').pop()}</span>{/if}
										<code title={f.path}>{f.path}</code>
										<Button size="sm" onclick={() => add(run, f.path)} disabled={!inWails}>Insert {isTex(f.path) ? 'table' : 'figure'}<span class="vh"> {f.path}</span></Button>
									</li>
								{/each}
							</ul>
						{/if}
					{/if}
				{/if}
				<p class="nd-meta msg" role="status" aria-live="polite">{#if error}<span class="err">{error}</span>{:else}{note}{/if}</p>
			</div>
		{/snippet}
	</Tabs>
</Dialog>

<style>
	.body { display: grid; gap: var(--nd-space-3); padding-top: var(--nd-space-3); }
	.list { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--nd-space-3); }
	.list li { border-bottom: 1px solid var(--nd-line); padding-bottom: var(--nd-space-3); display: grid; gap: var(--nd-space-2); }
	.list li.pick { grid-template-columns: 1fr auto; align-items: center; }
	.list p { margin: 0; }
	.head { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); align-items: center; }
	.row { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); }
	.pickers { display: grid; grid-template-columns: 1fr 2fr; gap: var(--nd-space-3); }
	.grid { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(12rem, 1fr)); gap: var(--nd-space-3); }
	.grid li { display: grid; gap: var(--nd-space-2); align-content: start; border: 1px solid var(--nd-line); padding: var(--nd-space-2); }
	.grid img { width: 100%; height: 8rem; object-fit: contain; background: #fff; }
	.ext { display: grid; place-items: center; height: 8rem; font-family: var(--nd-font-mono); text-transform: uppercase; color: var(--nd-text-dim); border: 1px dashed var(--nd-line); }
	.grid code { font-size: var(--nd-text-xs); overflow-wrap: anywhere; }
	code { font-family: var(--nd-font-mono); }
	.msg { min-height: 1.5em; margin: 0; }
	.sub { margin: var(--nd-space-2) 0 0; }
	.metrics { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: var(--nd-space-2) var(--nd-space-4); }
	.metrics li { display: flex; gap: var(--nd-space-2); align-items: center; }
	.err { color: var(--nd-danger); }
	.vh { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
