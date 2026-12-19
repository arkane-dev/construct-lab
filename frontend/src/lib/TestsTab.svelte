<!-- The Tests tab: past analyses on the left, newest first; a new analysis or one result on
     the right. -->
<script lang="ts">
	import { Panel, Button, Tag } from '@cyberpunk-apps/neondeck';
	import { backend, type AnalysisRecord, type AnalysisRun } from './backend';
	import AnalysisBuilder from './AnalysisBuilder.svelte';
	import ResultView from './ResultView.svelte';
	import StatusTag from './StatusTag.svelte';
	import { say } from './plan';

	let { root }: { root: string } = $props();

	let list = $state<AnalysisRecord[]>([]);
	let shown = $state<AnalysisRun | null>(null);
	let error = $state('');

	async function load() {
		try {
			list = await backend.analyses(root);
		} catch (e) {
			error = say(e);
		}
	}
	$effect(() => {
		void root;
		load();
	});

	async function open(id: string) {
		try {
			shown = await backend.readAnalysis(root, id);
			error = '';
		} catch (e) {
			error = say(e);
		}
	}
	function ran(r: AnalysisRun) {
		shown = r;
		load();
	}
	const p = (x: number | null | undefined) => (x === null || x === undefined ? '' : x < 0.001 ? 'p < .001' : `p = ${x.toFixed(3).replace(/^0\./, '.')}`);
</script>

<div class="grid">
	<div class="side">
		<Button type="button" block onclick={() => (shown = null)}>New analysis</Button>
		<Panel title="Analyses" index="01" meta={`${list.length}`}>
			{#if list.length}
				<ul class="list">
					{#each list as a (a.runId)}
						<li>
							<button type="button" class:on={shown?.record.runId === a.runId} aria-current={shown?.record.runId === a.runId ? 'true' : undefined} onclick={() => open(a.runId)}>
								<span class="name">{a.name}</span>
								<span class="nd-meta">{new Date(a.time).toLocaleString()} · {a.dataset}</span>
								<span class="nd-meta">{p(a.p)}{a.bf10 !== null && a.bf10 !== undefined ? ` · BF₁₀ ${a.bf10 < 1000 && a.bf10 >= 0.01 ? a.bf10.toFixed(2) : a.bf10.toExponential(1)}` : ''}</span>
								<span class="tags"><StatusTag rec={a} />{#if a.dropped}<Tag tone="muted">set aside</Tag>{/if}</span>
							</button>
						</li>
					{/each}
				</ul>
			{:else}
				<p>None yet. Every analysis you run is listed here, and kept.</p>
			{/if}
		</Panel>
		{#if error}<p class="err" role="alert">{error}</p>{/if}
	</div>
	<div class="main">
		{#if shown}
			{#key shown.record.runId}<ResultView {root} run={shown} onchange={load} />{/key}
		{:else}
			<AnalysisBuilder {root} onrun={ran} />
		{/if}
	</div>
</div>

<style>
	.grid { display: grid; grid-template-columns: minmax(15rem, 19rem) minmax(0, 1fr); gap: var(--nd-space-6); margin-top: var(--nd-space-6); align-items: start; }
	.side { display: grid; gap: var(--nd-space-4); }
	.main { min-width: 0; }
	.list { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--nd-space-1); max-height: 60vh; overflow: auto; }
	.list button { width: 100%; display: grid; gap: 0.15rem; text-align: left; background: none; border: 1px solid transparent; color: var(--nd-text); padding: 0.45rem 0.5rem; font: inherit; cursor: pointer; }
	.list button:hover { border-color: var(--nd-line-strong); }
	/* An edge, not a fill: muted tags keep their contrast on the selected item. */
	.list button.on { border-color: var(--nd-line-strong); box-shadow: inset 3px 0 0 var(--nd-accent); }
	.name { font-size: 0.95rem; }
	.tags { display: flex; gap: var(--nd-space-2); flex-wrap: wrap; }
	.err { color: var(--nd-danger); }
	@media (max-width: 900px) { .grid { grid-template-columns: 1fr; } }
</style>
