<!-- Literature review drafts: an outline from the groups, one cited section per group, each claim checked. -->
<script lang="ts">
	import { onDestroy } from 'svelte';
	import { Button, Checkbox, Input, Panel, Textarea } from '@cyberpunk-apps/neondeck';
	import CitedText from './CitedText.svelte';
	import SourceList from './SourceList.svelte';
	import { backend, checker, complete, library, tallyText, type Paper, type Review, type ReviewListing, type ReviewSection } from '#lib';

	let { collection, papers, where }: { collection: string; papers: Paper[]; where: string } = $props();

	type Planned = ReviewSection & { include: boolean };

	let drafts = $state<ReviewListing[]>([]);
	let mode = $state<'list' | 'plan' | 'view'>('list');
	let review = $state<Review | null>(null);
	let plan = $state<Planned[]>([]);
	let grouped = $state(true);
	let title = $state('');
	let question = $state('');
	let progress = $state('');
	let streaming = $state('');
	let error = $state('');
	let saved = $state('');
	let stopFn: (() => void) | null = null;
	let stopped = false;
	const busy = $derived(progress !== '');
	const byKey = $derived(new Map(papers.map((p) => [p.key, p])));

	async function loadDrafts() {
		try {
			drafts = await library.reviews(collection);
		} catch {
			drafts = [];
		}
	}
	$effect(() => {
		void collection;
		mode = 'list';
		review = null;
		loadDrafts();
	});
	onDestroy(() => stopFn?.());

	async function newDraft() {
		error = '';
		const o = await library.reviewOutline(collection);
		grouped = o.grouped;
		plan = o.sections.map((s) => ({ ...s, include: true }));
		title = '';
		question = '';
		mode = 'plan';
	}

	function move(i: number, by: number) {
		const j = i + by;
		if (j < 0 || j >= plan.length) return;
		const next = [...plan];
		[next[i], next[j]] = [next[j], next[i]];
		plan = next;
	}

	function call(system: string, prompt: string, maxTokens: number, onText?: (t: string) => void, check = false) {
		const ck = check ? checker() : { provider: '', model: '' };
		const c = complete({ model: ck.model, system, messages: [{ role: 'user', text: prompt }], maxTokens }, onText, ck.provider);
		stopFn = c.stop;
		return c.done.finally(() => (stopFn = null));
	}

	/** Write one section: passages, the text (streamed), then a check of each cited claim. */
	async function writeSection(s: ReviewSection, q: string, n: number, of: number): Promise<{ section: ReviewSection; model: string }> {
		progress = `section ${n} of ${of}: finding passages`;
		const prep = await library.reviewSection({ title: s.title, summary: s.summary, keys: s.keys, question: q });
		progress = `section ${n} of ${of}: writing "${s.title}"`;
		streaming = '';
		const answer = await call(prep.system, prep.prompt, 2500, (t) => (streaming += t));
		// Opening and summing-up sentences often cite nothing. They take the sources of the
		// sentences around them and are checked against those like any claim.
		const claims = await library.qaClaims(answer.text, prep.sources, 'inherit');
		const replies: Record<number, string> = {};
		for (const [i, c] of claims.checks.entries()) {
			if (stopped) throw new Error('stopped');
			progress = `section ${n} of ${of}: checking claim ${i + 1} of ${claims.checks.length}`;
			replies[c.claim] = (await call(c.system, c.prompt, 400, undefined, true)).text;
		}
		const result = await library.qaApply({ answer: answer.text, sources: prep.sources, replies, question: '', collection, model: answer.model, fill: 'inherit' });
		return { section: { ...s, answer: answer.text, sources: prep.sources, result }, model: answer.model };
	}

	async function write() {
		const chosen = plan.filter((s) => s.include && s.keys.length).map(({ include: _include, ...s }) => s);
		if (!chosen.length) return;
		stopped = false;
		error = '';
		review = { collection, title: title.trim() || 'Literature review', question: question.trim(), sections: chosen, model: '' };
		mode = 'view';
		await run(chosen.map((_, i) => i));
	}

	/** (Re)write the given sections of the open review, saving after each one. */
	async function run(indexes: number[]) {
		if (!review) return;
		stopped = false;
		error = '';
		try {
			for (const [n, i] of indexes.entries()) {
				if (stopped) break;
				const out = await writeSection(review.sections[i], review.question, n + 1, indexes.length);
				review.sections[i] = out.section;
				review.model = out.model;
				review.id = (await library.reviewSave($state.snapshot(review) as Review)).id;
			}
		} catch (e) {
			const msg = e instanceof Error ? e.message : String(e);
			error = msg === 'stopped' ? 'Stopped. Sections written so far are saved.' : msg;
		} finally {
			progress = '';
			streaming = '';
			await loadDrafts();
		}
	}

	function halt() {
		stopped = true;
		stopFn?.();
	}

	async function open(d: ReviewListing) {
		if (d.id === undefined) return;
		review = await library.review(d.id);
		saved = '';
		error = '';
		mode = 'view';
	}

	async function remove(d: ReviewListing) {
		if (d.id === undefined) return;
		await library.deleteReview(d.id);
		if (review?.id === d.id) review = null;
		await loadDrafts();
	}

	async function exportAs(format: 'markdown' | 'latex') {
		if (!review?.id) return;
		const out = await library.exportReview(review.id, format);
		const base = (review.title || 'review').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'review';
		const path = await backend.saveText('Save the review', `${base}.${format === 'latex' ? 'tex' : 'md'}`, out.text);
		if (!path) {
			saved = '';
			return;
		}
		const bib = await backend.saveText('Save its BibTeX', `${base}.bib`, out.bib);
		const flags = out.flags ? ` ${out.flags} flagged ${out.flags === 1 ? 'claim is' : 'claims are'} marked CHECK in the file.` : '';
		saved = `Saved ${path}${bib ? ` and ${bib}` : ''}, citing ${out.cited} papers.${flags}`;
	}

	const written = (s: ReviewSection) => s.result && !s.result.refused && s.result.blocks.length;
	const when = (t?: number) => (t ? new Date(t * 1000).toLocaleDateString(undefined, { day: 'numeric', month: 'short' }) : '');
	const names = (keys: string[]) => keys.map((k) => byKey.get(k)?.title ?? k).join('\n');
</script>

<Panel title="Review" index="02" meta={`a draft from the ${where}`} padded={false}>
	{#if mode === 'list'}
		<div class="bar">
			<p class="nd-meta">A literature review drafted from this {where}'s papers: one section per group, every claim cited and checked.</p>
			<Button onclick={newDraft} disabled={!papers.length}>New draft</Button>
		</div>
		{#if drafts.length}
			<ul class="drafts">
				{#each drafts as d (d.id)}
					<li>
						<button class="link" onclick={() => open(d)}>{d.title}</button>
						<span class="nd-meta">{d.sections} sections · {when(d.updated)}</span>
						<button class="x" onclick={() => remove(d)} aria-label={`Delete the draft: ${d.title}`}>×</button>
					</li>
				{/each}
			</ul>
		{:else}
			<p class="empty nd-meta">No drafts yet.</p>
		{/if}
	{:else if mode === 'plan'}
		<form class="plan" onsubmit={(e) => { e.preventDefault(); write(); }}>
			<Input label="Title" bind:value={title} placeholder="Literature review" />
			<Textarea label="Research question (optional)" bind:value={question} rows={2} placeholder="How well can LLM agents simulate human behaviour?" />
			{#if !grouped}
				<p class="warn">No groups yet, so one section covers every paper. Build groups in the Groups view for a section per topic.</p>
			{/if}
			<fieldset>
				<legend class="nd-meta">Sections, in order</legend>
				<ol class="outline">
					{#each plan as s, i (s.group || s.title)}
						<li class:off={!s.include}>
							<Checkbox label="Include" bind:checked={s.include} aria-label={`Include ${s.title}`} />
							<div class="sec">
								<Input label={`Section ${i + 1} heading`} bind:value={s.title} />
								<span class="nd-meta" title={names(s.keys)}>{s.include ? '' : 'Left out. '}{s.keys.length} {s.keys.length === 1 ? 'paper' : 'papers'}{s.summary ? `: ${s.summary}` : ''}</span>
							</div>
							<span class="moves">
								<button type="button" class="mv" onclick={() => move(i, -1)} disabled={i === 0} aria-label={`Move ${s.title} up`}>↑</button>
								<button type="button" class="mv" onclick={() => move(i, 1)} disabled={i === plan.length - 1} aria-label={`Move ${s.title} down`}>↓</button>
							</span>
						</li>
					{/each}
				</ol>
			</fieldset>
			<div class="row">
				<Button type="submit" disabled={!plan.some((s) => s.include)}>Write the draft</Button>
				<Button variant="outline" onclick={() => (mode = 'list')}>Cancel</Button>
				<p class="nd-meta">Each section takes a minute or two with a local model.</p>
			</div>
		</form>
	{:else if review}
		<div class="bar">
			<Button size="sm" variant="outline" onclick={() => { mode = 'list'; loadDrafts(); }} disabled={busy}>← Drafts</Button>
			<span class="acts">
				{#if busy}
					<Button size="sm" variant="outline" onclick={halt}>Stop</Button>
				{:else}
					<Button size="sm" variant="outline" onclick={() => exportAs('markdown')} disabled={!review.id}>Export Markdown</Button>
					<Button size="sm" variant="outline" onclick={() => exportAs('latex')} disabled={!review.id}>Export LaTeX</Button>
				{/if}
			</span>
		</div>
		<p class="nd-meta status" role="status" aria-live="polite">{busy ? `> ${progress}…` : saved}</p>
		{#if error}<p class="err" role="alert">{error}</p>{/if}

		<article class="review" aria-label={review.title}>
			<h2 class="rt">{review.title}</h2>
			{#if review.question}<p class="nd-meta">Research question: {review.question}</p>{/if}
			{#each review.sections as s, i (i)}
				<section aria-label={s.title}>
					<div class="sh">
						<h3>{s.title}</h3>
						{#if !busy && written(s)}
							<Button size="sm" variant="outline" onclick={() => run([i])} aria-label={`Rewrite the section ${s.title}`}>Rewrite</Button>
						{/if}
					</div>
					{#if s.result && written(s)}
						<CitedText result={s.result} sources={s.sources ?? []} />
						<p class="nd-meta">{tallyText(s.result)}</p>
						<details>
							<summary class="nd-meta">Sources for this section</summary>
							<SourceList result={s.result} sources={s.sources ?? []} />
						</details>
					{:else if s.result?.refused}
						<p class="nd-meta">The passages found didn't support a section on this topic.</p>
					{:else if busy && streaming && progress.includes(`"${s.title}"`)}
						<p class="draft" aria-busy="true">{streaming}</p>
					{:else}
						<p class="nd-meta">Not written yet.</p>
						{#if !busy}<Button size="sm" variant="outline" onclick={() => run([i])}>Write this section</Button>{/if}
					{/if}
				</section>
			{/each}
		</article>
	{/if}
</Panel>

<style>
	.bar { display: flex; gap: var(--nd-space-4); align-items: center; justify-content: space-between; padding: var(--nd-space-4); border-bottom: 1px solid var(--nd-line); }
	.bar p { margin: 0; }
	.acts { display: flex; gap: var(--nd-space-2); }
	.drafts { list-style: none; margin: 0; padding: var(--nd-space-3) var(--nd-space-4); }
	.drafts li { display: flex; gap: var(--nd-space-3); align-items: center; min-height: 32px; }
	.empty { padding: var(--nd-space-4); margin: 0; }
	.link { background: none; border: 0; padding: 4px 0; color: var(--nd-text); text-align: left; cursor: pointer; flex: 1; font: inherit; min-height: 24px; }
	.link:hover, .link:focus-visible { color: var(--nd-accent); text-decoration: underline; }
	.x { background: none; border: 0; color: var(--nd-text-mute); cursor: pointer; min-width: 24px; min-height: 24px; font-size: 1.1rem; }
	.x:hover, .x:focus-visible { color: var(--nd-danger); }
	.plan { display: grid; gap: var(--nd-space-4); padding: var(--nd-space-4); }
	fieldset { border: 0; margin: 0; padding: 0; }
	legend { margin-bottom: var(--nd-space-2); }
	.outline { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--nd-space-3); }
	.outline li { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: var(--nd-space-3); align-items: start; padding: var(--nd-space-3); border: 1px solid var(--nd-line); }
	.outline li.off { border-style: dashed; }
	.sec { display: grid; gap: var(--nd-space-1); }
	.moves { display: flex; flex-direction: column; gap: 2px; }
	.mv { background: none; border: 1px solid var(--nd-line); color: var(--nd-text); min-width: 28px; min-height: 28px; cursor: pointer; }
	.mv:disabled { opacity: 0.4; cursor: default; }
	.mv:hover:not(:disabled), .mv:focus-visible { border-color: var(--nd-accent); color: var(--nd-accent); }
	.row { display: flex; gap: var(--nd-space-3); align-items: center; }
	.row p { margin: 0; }
	.warn { color: var(--nd-warning); margin: 0; }
	.status { margin: 0; padding: var(--nd-space-2) var(--nd-space-4); min-height: 1.5rem; }
	.err { color: var(--nd-danger); margin: 0; padding: 0 var(--nd-space-4); }
	.review { padding: 0 var(--nd-space-4) var(--nd-space-4); max-height: calc(100vh - 22rem); overflow: auto; }
	.review :global(.block), .review > p { max-width: 75ch; }
	.rt { margin: var(--nd-space-2) 0; font-size: var(--nd-text-lg); }
	section { padding: var(--nd-space-3) 0; border-bottom: 1px solid var(--nd-line); }
	.sh { display: flex; justify-content: space-between; align-items: baseline; gap: var(--nd-space-3); }
	.sh h3 { margin: 0 0 var(--nd-space-2); font-size: var(--nd-text-md); color: var(--nd-accent-2); }
	.draft { color: var(--nd-text-dim); white-space: pre-wrap; }
	details summary { cursor: pointer; }
</style>
