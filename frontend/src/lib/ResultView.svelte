<!-- One analysis: the summary line, the APA tables, the assumption checks, the Bayes factor
     with its posterior and prior robustness, and where it came from. -->
<script lang="ts">
	import { Button, Tag, Panel } from '@cyberpunk-apps/neondeck';
	import { goto } from '$app/navigation';
	import type { AnalysisRun } from './backend';
	import { useProject, open as openFile } from '#lib/code.svelte.js';

	let { root, run }: { root: string; run: AnalysisRun } = $props();

	const r = $derived(run.result);
	const rec = $derived(run.record);
	let copied = $state('');

	async function copy(what: string, text: string) {
		await navigator.clipboard.writeText(text);
		copied = what;
		setTimeout(() => (copied = ''), 2000);
	}
	async function showCode() {
		useProject(root);
		await openFile(rec.script);
		// goto, not location.hash: the hash router reloads the page on a bare hash change.
		await goto('#/code');
	}
	const bf = (x: number) => (x >= 0.01 && x < 1000 ? x.toFixed(2) : x.toExponential(2));
	const evidence = (x: number) => {
		const v = x >= 1 ? x : 1 / x;
		const side = x >= 1 ? 'for the hypothesis' : 'for the null';
		const word = v < 3 ? 'Anecdotal' : v < 10 ? 'Moderate' : v < 30 ? 'Strong' : v < 100 ? 'Very strong' : 'Extreme';
		return `${word} evidence ${side}`;
	};
	const when = $derived(new Date(rec.time).toLocaleString());
</script>

<article class="result" aria-labelledby="res-title">
	<header>
		<h2 id="res-title">{rec.name}</h2>
		<p class="nd-meta">
			{when} · dataset {rec.dataset} · n = {r.n}
			{#if r.rows} · {r.rows.after_steps} of {r.rows.read} rows after the dataset's steps{/if}
		</p>
		<p class="prov">
			{#if rec.plan}
				<Tag tone={rec.planChanged ? 'warning' : 'info'}>{rec.plan}{rec.planChanged ? ', plan edited since' : ''}</Tag>
			{:else}
				<Tag tone="muted">no plan locked</Tag>
			{/if}
			{#if rec.commit}<span class="nd-meta">commit {rec.commit.slice(0, 8)}</span>{/if}
		</p>
	</header>

	<p class="summary">{r.text}</p>
	{#each r.warnings as w (w)}<p class="warn"><Tag tone="warning">note</Tag> {w}</p>{/each}

	<div class="actions">
		<Button type="button" variant="outline" size="sm" onclick={() => copy('summary', r.text)}>Copy the summary</Button>
		<Button type="button" variant="outline" size="sm" onclick={() => copy('Markdown', r.markdown)}>Copy tables as Markdown</Button>
		<Button type="button" variant="outline" size="sm" onclick={() => copy('LaTeX', r.latex)}>Copy tables as LaTeX</Button>
		{#if rec.script}<Button type="button" variant="outline" size="sm" onclick={showCode}>Show code</Button>{/if}
		<span class="nd-meta" role="status">{copied ? `Copied the ${copied}.` : ''}</span>
	</div>

	{#each r.tables as t, i (i)}
		<div class="tablewrap">
			<table>
				<caption>{t.title}</caption>
				<thead><tr>{#each t.columns as c, j (j)}<th scope="col">{c}</th>{/each}</tr></thead>
				<tbody>
					{#each t.rows as row, k (k)}
						<tr>{#each row as cell, j (j)}{#if j === 0}<th scope="row">{cell}</th>{:else}<td>{cell}</td>{/if}{/each}</tr>
					{/each}
				</tbody>
			</table>
			{#if t.note}<p class="note"><em>Note.</em> {t.note}</p>{/if}
		</div>
	{/each}

	{#if r.bayes}
		{@const b = r.bayes}
		<Panel title="Bayes factor" index="B">
			<p class="bf"><strong>BF₁₀ = {bf(b.bf10)}</strong> · {evidence(b.bf10)} (Jeffreys' labels, a rough guide).</p>
			<p class="nd-meta">Prior: {b.prior}.{#if b.posterior && b.posterior.median != null && b.posterior.ci[0] != null && b.posterior.ci[1] != null} Posterior {b.posterior.of}: median {b.posterior.median.toFixed(2)}, 95% credible interval [{b.posterior.ci[0].toFixed(2)}, {b.posterior.ci[1].toFixed(2)}].{/if}</p>
			<table class="small">
				<caption>Robustness: the Bayes factor under other prior widths</caption>
				<thead><tr><th scope="col">Prior</th><th scope="col">BF₁₀</th></tr></thead>
				<tbody>{#each b.robustness as x (x.prior)}<tr><th scope="row">{x.prior}</th><td>{bf(x.bf10)}</td></tr>{/each}</tbody>
			</table>
		</Panel>
	{/if}

	{#if r.assumptions.length}
		<section aria-labelledby="checks-h">
			<h3 id="checks-h">Assumption checks</h3>
			<p class="nd-meta">Shown for the record. They don't change the test: switching tests after a check is a choice made after seeing the data. The plan says ahead of time what happens if a check fails.</p>
			<ul class="checks">
				{#each r.assumptions as a (a.name)}
					<li>
						{#if a.ok === true}<Tag tone="success">met</Tag>{:else if a.ok === false}<Tag tone="warning">not met</Tag>{:else}<Tag tone="muted">info</Tag>{/if}
						<span>{a.name}: {a.statistic}{a.p !== null ? `, p ${a.p < 0.001 ? '< .001' : '= ' + a.p.toFixed(3).replace(/^0\./, '.')}` : ''}.</span>
						{#if a.note}<span class="nd-meta">{a.note}</span>{/if}
					</li>
				{/each}
			</ul>
		</section>
	{/if}
	<p class="nd-meta">Recorded as MLflow run {rec.runId.slice(0, 8)} in the "analysis" experiment{rec.script ? `. Script: ${rec.script}` : ''}.</p>
</article>

<style>
	.result { display: grid; gap: var(--nd-space-4); }
	header h2 { margin: 0; font-size: 1.2rem; }
	header p { margin: 0.25rem 0 0; }
	.prov { display: flex; gap: var(--nd-space-3); align-items: center; }
	.summary { font-size: 1.05rem; line-height: 1.5; margin: 0; padding: var(--nd-space-3) var(--nd-space-4); border-left: 2px solid var(--nd-accent-2); background: var(--nd-surface-1); }
	.warn { margin: 0; }
	.actions { display: flex; gap: var(--nd-space-2); flex-wrap: wrap; align-items: center; }
	.tablewrap { overflow-x: auto; }
	table { border-collapse: collapse; font-size: 0.92rem; min-width: 50%; }
	caption { text-align: left; font-style: italic; padding-bottom: 0.35rem; color: var(--nd-text); }
	thead th { border-top: 2px solid var(--nd-line-strong); border-bottom: 1px solid var(--nd-line-strong); font-weight: normal; color: var(--nd-text-dim); }
	tbody tr:last-child > * { border-bottom: 2px solid var(--nd-line-strong); }
	th, td { padding: 0.3rem 0.8rem; text-align: right; white-space: nowrap; font-family: var(--nd-font-mono); }
	th:first-child { text-align: left; font-family: inherit; }
	tbody th { font-weight: normal; }
	.note { margin: 0.35rem 0 0; font-size: 0.85rem; color: var(--nd-text-dim); max-width: 60rem; }
	.bf { margin: 0 0 0.35rem; }
	.small { margin-top: var(--nd-space-3); }
	h3 { margin: 0 0 0.25rem; font-size: 1rem; }
	.checks { list-style: none; padding: 0; margin: var(--nd-space-3) 0 0; display: grid; gap: var(--nd-space-2); }
	.checks li { display: flex; gap: var(--nd-space-2); flex-wrap: wrap; align-items: baseline; }
</style>
