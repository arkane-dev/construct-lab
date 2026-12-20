<!-- The Report tab: each hypothesis with the run that answers it and the planned correction,
     the deviations from the plan, and the ledger of every analysis run. It writes the Results
     draft into paper/. -->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { Panel, Button, Select, Tag, Textarea } from '@cyberpunk-apps/neondeck';
	import { backend, type Report, type Deviation } from './backend';
	import { useProject, open as openFile } from '#lib/code.svelte.js';
	import StatusTag from './StatusTag.svelte';
	import { say } from './plan';

	let { root }: { root: string } = $props();

	let rep = $state<Report | null>(null);
	let error = $state('');
	let busy = $state(false);
	let wrote = $state('');
	let show = $state('all');
	let whyError = $state('');
	let whySaved = $state('');

	// Save a reason when the field loses focus, if it changed.
	async function sayWhy(d: Deviation, why: string) {
		if (why.trim() === (d.said ? d.why : '')) return;
		try {
			await backend.sayWhy(root, $state.snapshot(d) as Deviation, why);
			whyError = '';
			whySaved = `Saved the reason for ${d.where} in analysis/deviations.toml.`;
			await load();
		} catch (e) {
			whyError = say(e);
		}
	}

	async function load() {
		try {
			rep = await backend.analysisReport(root);
			error = '';
		} catch (e) {
			error = say(e);
		}
	}
	$effect(() => {
		void root;
		load();
	});

	async function write() {
		busy = true;
		wrote = '';
		try {
			const path = await backend.writeResultsDraft(root);
			wrote = `Wrote ${path}.`;
			await load();
		} catch (e) {
			error = say(e);
		} finally {
			busy = false;
		}
	}
	async function openDraft() {
		if (!rep) return;
		useProject(root);
		await openFile(rep.draft);
		// goto, not location.hash: the hash router reloads the page on a bare hash change.
		await goto('#/code');
	}

	const p = (x: number | null | undefined) => (x === null || x === undefined ? '—' : x < 0.001 ? '< .001' : x.toFixed(3).replace(/^0\./, '.'));
	const bf = (x: number | null | undefined) => (x === null || x === undefined ? '—' : x >= 0.01 && x < 1000 ? x.toFixed(2) : x.toExponential(2));
	const corrections: Record<string, string> = { holm: 'Holm', bonferroni: 'Bonferroni', fdr_bh: 'Benjamini-Hochberg', none: 'no correction' };
	const filters = [
		{ value: 'all', label: 'All analyses' },
		{ value: 'confirmatory', label: 'Confirmatory' },
		{ value: 'interim', label: 'Interim looks' },
		{ value: 'exploratory', label: 'Exploratory' },
		{ value: 'dropped', label: 'Set aside' },
		{ value: 'deleted', label: 'Deleted' }
	];
	const rows = $derived(
		(rep?.ledger ?? []).filter((r) =>
			show === 'all' ? true : show === 'dropped' ? !!r.dropped : show === 'deleted' ? r.deleted : !r.dropped && !r.deleted && r.status === show
		)
	);
	const verdictTone = (v: string) =>
		v.startsWith('significant') || v.startsWith('evidence for the hypothesis') ? 'success' : v === 'no result yet' || v === 'interim look only' ? 'muted' : 'info';
</script>

{#if error}<p class="err" role="alert">{error}</p>{/if}
{#if rep}
	<div class="report">
		<div class="head">
			<p class="nd-meta">
				{#if rep.plan}
					Judged against <strong>{rep.plan}</strong>{rep.planChanged ? ', and the plan has been edited since' : ''}. Correction: {corrections[rep.correction] ?? rep.correction}.
				{:else}
					No plan is locked.
				{/if}
			</p>
			<div class="actions">
				<Button type="button" onclick={write} disabled={busy}>{busy ? 'Writing…' : rep.draftExists ? 'Write the Results draft again' : 'Write the Results draft'}</Button>
				{#if rep.draftExists}<Button type="button" variant="outline" onclick={openDraft}>Open {rep.draft}</Button>{/if}
				<span class="nd-meta" role="status">{wrote}</span>
			</div>
			{#if rep.draftExists}<p class="nd-meta">Writing again replaces {rep.draft}. Copy what you keep into the paper.</p>{/if}
		</div>
		{#each rep.notes as n (n)}<p class="note"><Tag tone="warning">note</Tag> {n}</p>{/each}

		<Panel title="Hypotheses" index="01" meta={rep.plan || 'no plan'}>
			{#if rep.hypotheses.length}
				<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
				<div class="tablewrap" tabindex="0" role="region" aria-label="Hypotheses table">
					<table>
						<caption>Each hypothesis with its confirmatory result, in plan order</caption>
						<thead><tr><th scope="col">Hypothesis</th><th scope="col">Result</th><th scope="col">p</th><th scope="col">Corrected p</th><th scope="col">BF₁₀</th><th scope="col">Verdict</th></tr></thead>
						<tbody>
							{#each rep.hypotheses as h (h.id)}
								<tr>
									<th scope="row"><span class="id">{h.id}</span> <span class="nd-meta">{h.testName}</span>{#if h.statement}<span class="stmt">{h.statement}</span>{/if}</th>
									<td class="text">
										{h.run ? h.run.text : h.look ? h.look.text : 'Not run as planned yet.'}
										{#each h.notes as n (n)}<span class="nd-meta sub">{n}</span>{/each}
										{#if h.sequential?.length}
											<ol class="looks" aria-label={`Looks at ${h.id} against the alpha spending boundary`}>
												{#each h.sequential as s (s.runId)}
													<li>n = {s.n} ({Math.round(100 * s.t)}% of the plan): p {p(s.p).startsWith('<') ? p(s.p) : `= ${p(s.p)}`}, boundary p ≤ {s.nominalP.toPrecision(3).replace(/^0\./, '.')}{s.crossed ? '. Crossed.' : '.'}</li>
												{/each}
											</ol>
										{/if}
									</td>
									<td class="num">{p(h.p)}</td>
									<td class="num">{p(h.pAdjusted)}</td>
									<td class="num">{bf(h.bf10)}</td>
									<td><Tag tone={verdictTone(h.verdict)}>{h.verdict}</Tag></td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{:else}
				<p>Lock a plan with hypotheses on the Plan tab. Then analyses that match one exactly count as confirmatory.</p>
			{/if}
		</Panel>

		<Panel title="Deviations from the plan" index="02" meta={`${rep.deviations.length}`}>
			{#if rep.deviations.length}
				<p class="nd-meta">Reasons given when the plan was amended are part of the lock. Say why for the others here: they go in analysis/deviations.toml and the Results draft.</p>
				{#if whyError}<p class="err" role="alert">{whyError}</p>{/if}
				<p class="nd-meta" role="status">{whySaved}</p>
				<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
				<div class="tablewrap" tabindex="0" role="region" aria-label="Deviations table">
					<table>
						<caption>Amendments between locks, edits not locked yet, and analyses that differ from a hypothesis</caption>
						<thead><tr><th scope="col">Where</th><th scope="col">What changed</th><th scope="col">Why</th></tr></thead>
						<tbody>
							{#each rep.deviations as d, i (i)}
								<tr>
									<th scope="row">{d.where}</th>
									<td class="text">{d.what}</td>
									<td class="text why">
										{#if d.why && !d.said}{d.why}
										{:else}<Textarea aria-label={`Why: ${d.where}, ${d.what}`} rows={2} value={d.why} placeholder="Not said yet" onchange={(e) => sayWhy(d, e.currentTarget.value)} />{/if}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{:else}
				<p>None recorded.</p>
			{/if}
		</Panel>

		<Panel title="Ledger" index="03" meta={`${rep.counts.all ?? 0} analyses`}>
			<p class="nd-meta">
				Every analysis run, including those set aside: {rep.counts.confirmatory ?? 0} confirmatory, {rep.counts.interim ?? 0} interim looks, {rep.counts.exploratory ?? 0} exploratory, {rep.counts.dropped ?? 0} set aside{rep.counts.deleted ? `, ${rep.counts.deleted} deleted from MLflow` : ''}.
			</p>
			<div class="filter"><Select label="Show" bind:value={show} options={filters} /></div>
			{#if rows.length}
				<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
				<div class="tablewrap" tabindex="0" role="region" aria-label="Ledger table">
					<table>
						<caption>Analyses, newest first</caption>
						<thead><tr><th scope="col">Analysis</th><th scope="col">Status</th><th scope="col">Plan</th><th scope="col">n</th><th scope="col">p</th><th scope="col">BF₁₀</th></tr></thead>
						<tbody>
							{#each rows as r (r.runId)}
								<tr>
									<th scope="row">
										{r.name}
										<span class="nd-meta sub">{new Date(r.time).toLocaleString()} · {r.dataset} · run {r.runId.slice(0, 8)}</span>
										{#if r.dropped}<span class="nd-meta sub">Set aside: {r.dropped}</span>{/if}
										{#if r.status === 'exploratory' && r.notes?.length}<span class="nd-meta sub">{r.notes.join(' ')}</span>{/if}
									</th>
									<td><StatusTag rec={r} /></td>
									<td class="nowrap">{r.plan || '—'}</td>
									<td class="num">{r.n ?? '—'}</td>
									<td class="num">{p(r.p)}</td>
									<td class="num">{bf(r.bf10)}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{:else}
				<p>None.</p>
			{/if}
		</Panel>
	</div>
{/if}

<style>
	.report { display: grid; gap: var(--nd-space-6); margin-top: var(--nd-space-6); }
	.head { display: grid; gap: var(--nd-space-2); }
	.head p { margin: 0; }
	.actions { display: flex; gap: var(--nd-space-3); align-items: center; flex-wrap: wrap; }
	.note { margin: 0; }
	.tablewrap { overflow-x: auto; }
	.tablewrap:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: 2px; }
	table { border-collapse: collapse; width: 100%; font-size: 0.92rem; }
	caption { text-align: left; font-style: italic; padding-bottom: 0.35rem; color: var(--nd-text-dim); }
	thead th { border-bottom: 1px solid var(--nd-line-strong); font-weight: normal; color: var(--nd-text-dim); text-align: left; }
	th, td { padding: 0.45rem 0.7rem; vertical-align: top; text-align: left; }
	tbody tr { border-bottom: 1px solid var(--nd-line); }
	tbody th { font-weight: normal; min-width: 14rem; }
	.id { font-family: var(--nd-font-mono); color: var(--nd-accent-2); }
	.stmt, .sub { display: block; margin-top: 0.2rem; }
	.stmt { color: var(--nd-text-dim); }
	.text { min-width: 18rem; }
	.why { min-width: 22rem; }
	.looks { margin: var(--nd-space-2) 0 0; padding-left: 1.4rem; font-size: 0.85rem; color: var(--nd-text-dim); }
	.nowrap { white-space: nowrap; }
	.num { font-family: var(--nd-font-mono); white-space: nowrap; text-align: right; }
	.filter { max-width: 16rem; margin: var(--nd-space-3) 0; }
	.err { color: var(--nd-danger); }
</style>
