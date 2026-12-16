<!-- Find papers online (OpenAlex and arXiv) and add them, with their PDFs where open access allows. -->
<script lang="ts">
	import { Button, Checkbox, Input, Panel, Tag } from '@cyberpunk-apps/neondeck';
	import { Markdown } from '@cyberpunk-apps/markdown';
	import { backend, library, authorsShort, type Candidate } from '#lib';

	let { collection, where, onadded }: { collection: string; where: string; onadded: (key: string) => void } = $props();

	let query = $state('');
	let yearFrom = $state('');
	let yearTo = $state('');
	let openOnly = $state(false);
	let useOpenAlex = $state(true);
	let useArxiv = $state(true);

	let results = $state<Candidate[]>([]);
	let errors = $state<Record<string, string>>({});
	let chosen = $state<boolean[]>([]); // one per result: bind:checked needs a real boolean
	let searching = $state(false);
	let adding = $state(false);
	let status = $state('');
	let notes = $state<string[]>([]);

	const sourceNames: Record<string, string> = { openalex: 'OpenAlex', arxiv: 'arXiv' };
	const picked = $derived(results.map((_, i) => i).filter((i) => chosen[i] && !results[i].in_library));
	const year = (s: string) => (/^\d{4}$/.test(s.trim()) ? Number(s) : null);

	async function find() {
		const q = query.trim();
		if (!q) return;
		searching = true;
		status = '';
		notes = [];
		chosen = [];
		const sources = [useOpenAlex && 'openalex', useArxiv && 'arxiv'].filter(Boolean) as string[];
		try {
			const r = await library.search({ query: q, sources, n: 25, year_from: year(yearFrom), year_to: year(yearTo), open_access: openOnly });
			results = r.results;
			chosen = results.map(() => false);
			errors = r.errors;
			status = `${results.length} ${results.length === 1 ? 'paper' : 'papers'} found.`;
		} catch (e) {
			status = String(e);
		} finally {
			searching = false;
		}
	}

	async function add(indexes: number[]) {
		adding = true;
		notes = [];
		let ok = 0, noPdf = 0, failed = 0;
		for (const [n, i] of indexes.entries()) {
			const c = results[i];
			status = `Adding ${n + 1} of ${indexes.length}: ${c.title.slice(0, 60)}`;
			try {
				const r = await library.fetch(c, collection);
				results[i] = { ...c, in_library: r.paper.key };
				chosen[i] = false;
				if (r.note) {
					noPdf++;
					notes = [...notes, `${r.paper.key}: ${r.note}`];
				} else ok++;
				onadded(r.paper.key);
			} catch (e) {
				failed++;
				notes = [...notes, `${c.title.slice(0, 60)}: ${e}`];
			}
		}
		status = [ok && `${ok} added with PDF`, noPdf && `${noPdf} added without PDF`, failed && `${failed} failed`].filter(Boolean).join('. ') + '.';
		adding = false;
	}

	function open(url: string) {
		backend.openURL(url);
	}
</script>

<Panel title="Find papers" index="02" meta="OpenAlex · arXiv" padded={false}>
	<form class="form" onsubmit={(e) => { e.preventDefault(); find(); }}>
		<div class="q"><Input label="Search" type="search" bind:value={query} placeholder="topic, title or author" /></div>
		<div class="years">
			<Input label="From year" bind:value={yearFrom} inputmode="numeric" placeholder="any" />
			<Input label="To year" bind:value={yearTo} inputmode="numeric" placeholder="any" />
		</div>
		<div class="opts">
			<Checkbox label="OpenAlex" bind:checked={useOpenAlex} />
			<Checkbox label="arXiv" bind:checked={useArxiv} />
			<Checkbox label="Open access only" bind:checked={openOnly} />
		</div>
		<Button type="submit" disabled={searching || !query.trim() || (!useOpenAlex && !useArxiv)}>Search</Button>
	</form>

	<div class="bar">
		<p class="nd-meta" role="status" aria-live="polite">{searching ? '> searching…' : status}</p>
		{#if picked.length}
			<Button size="sm" onclick={() => add(picked)} disabled={adding}>Add {picked.length} to {where}</Button>
		{/if}
	</div>
	{#each Object.entries(errors) as [src, err] (src)}
		<p class="warn" role="alert">{sourceNames[src] ?? src} didn't answer ({err}). Results are from the other source.</p>
	{/each}
	{#if notes.length}
		<ul class="notes">{#each notes as n, i (i)}<li class="nd-meta">{n}</li>{/each}</ul>
	{/if}

	<ol class="results">
		{#each results as c, i (i)}
			<li class="result">
				<div class="pick">
					{#if c.in_library}
						<Tag tone="success">In library</Tag>
					{:else}
						<Checkbox label="Choose" bind:checked={chosen[i]} aria-label={`Choose ${c.title}`} />
					{/if}
				</div>
				<div class="body">
					<h3 class="title">{c.title}</h3>
					<p class="nd-meta">
						{authorsShort(c.authors)}{c.year ? ` · ${c.year}` : ''}{c.venue ? ` · ${c.venue}` : ''}{c.cited_by ? ` · cited by ${c.cited_by}` : ''}
					</p>
					<p class="tags">
						{#if c.pdf_url}<Tag tone="info">PDF</Tag>{:else}<Tag>no open PDF</Tag>{/if}
						{#each c.found_in as s (s)}<Tag>{sourceNames[s] ?? s}</Tag>{/each}
						{#if c.versions?.length}<Tag tone="accent-2">{c.versions.length + 1} versions</Tag>{/if}
					</p>
					{#if c.abstract}
						<details>
							<summary class="nd-meta">Abstract</summary>
							<div class="abstract"><Markdown source={c.abstract} onlink={open} /></div>
						</details>
					{/if}
					<p class="links">
						{#if c.arxiv}<a href={`https://arxiv.org/abs/${c.arxiv}`} onclick={(e) => { e.preventDefault(); open(`https://arxiv.org/abs/${c.arxiv}`); }}>arXiv {c.arxiv}</a>{/if}
						{#if c.doi}<a href={`https://doi.org/${c.doi}`} onclick={(e) => { e.preventDefault(); open(`https://doi.org/${c.doi}`); }}>DOI {c.doi}</a>{/if}
					</p>
				</div>
				<div class="act">
					{#if !c.in_library}
						<Button size="sm" variant="outline" onclick={() => add([i])} disabled={adding} aria-label={`Add ${c.title}`}>Add</Button>
					{/if}
				</div>
			</li>
		{/each}
	</ol>
</Panel>

<style>
	.form { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--nd-space-3); padding: var(--nd-space-4); border-bottom: 1px solid var(--nd-line); }
	.years { display: grid; grid-template-columns: 1fr 1fr; gap: var(--nd-space-3); }
	.opts { display: flex; flex-wrap: wrap; gap: var(--nd-space-5); }
	.form :global(button[type='submit']) { justify-self: start; }
	.bar { display: flex; gap: var(--nd-space-4); align-items: center; justify-content: space-between; padding: var(--nd-space-3) var(--nd-space-4); min-height: 3rem; }
	.bar p { margin: 0; }
	.warn { color: var(--nd-warning); margin: 0; padding: 0 var(--nd-space-4) var(--nd-space-2); }
	.notes { margin: 0; padding: 0 var(--nd-space-4) var(--nd-space-3) var(--nd-space-8); }
	.results { list-style: none; margin: 0; padding: 0; max-height: calc(100vh - 30rem); min-height: 12rem; overflow: auto; }
	.result { display: grid; grid-template-columns: 7rem minmax(0, 1fr) auto; gap: var(--nd-space-3); padding: var(--nd-space-3) var(--nd-space-4); border-top: 1px solid var(--nd-line); }
	.title { margin: 0 0 var(--nd-space-1); font-size: var(--nd-text-md); }
	.body p { margin: 0 0 var(--nd-space-2); }
	.tags { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); }
	.links { display: flex; gap: var(--nd-space-4); font-size: var(--nd-text-sm); }
	.links a { display: inline-flex; align-items: center; min-height: 24px; } /* WCAG 2.2 target size */
	.abstract { margin: var(--nd-space-2) 0; }
	summary { cursor: pointer; }
</style>
