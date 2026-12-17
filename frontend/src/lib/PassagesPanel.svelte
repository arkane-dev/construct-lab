<!-- Search inside the papers: passages from the index, each opening the reader at its page. -->
<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { Button, Input, Panel, Tag } from '@cyberpunk-apps/neondeck';
	import { library, authorsShort, type Hit, type IndexStatus, type Paper } from '#lib';

	let { collection, papers, onpick }: { collection: string; papers: Paper[]; onpick: (key: string) => void } = $props();

	let query = $state('');
	let hits = $state<Hit[]>([]);
	let note = $state('');
	let status = $state<IndexStatus | null>(null);
	let searching = $state(false);
	let said = $state('');
	let timer: ReturnType<typeof setInterval> | undefined;

	const byKey = $derived(new Map(papers.map((p) => [p.key, p])));
	const running = $derived(status?.job.state === 'running');

	async function refresh() {
		try {
			status = await library.indexStatus();
		} catch {
			status = null;
		}
	}
	onMount(() => {
		refresh();
		timer = setInterval(() => running && refresh(), 1500);
	});
	onDestroy(() => clearInterval(timer));

	async function find() {
		const q = query.trim();
		if (!q) return;
		searching = true;
		try {
			const r = await library.passages(q, collection);
			hits = r.hits;
			note = r.note;
			said = `${hits.length} ${hits.length === 1 ? 'passage' : 'passages'} found.`;
		} catch (e) {
			said = String(e);
		} finally {
			searching = false;
		}
	}

	async function reindex() {
		await library.reindex();
		await refresh();
	}

	function readerHref(h: Hit) {
		const q = h.text.split(/\s+/).slice(0, 12).join(' ');
		return `#/library/read?key=${encodeURIComponent(h.key)}&page=${h.page}&q=${encodeURIComponent(q)}`;
	}
	const label = (p: Paper | undefined, key: string) => (p ? `${authorsShort(p.authors)}${p.year ? ` ${p.year}` : ''}` : key);
	const snippet = (t: string) => (t.length > 420 ? t.slice(0, 420).replace(/\s+\S*$/, '') + ' …' : t);
</script>

<Panel title="Search inside papers" index="02" meta={status ? `${status.papers} papers · ${status.passages} passages` : ''} padded={false}>
	<div class="state">
		{#if !status}
			<p class="nd-meta">Index status unavailable.</p>
		{:else if running}
			<p class="nd-meta" role="status">> indexing: {status.job.step}</p>
		{:else if status.embed_error}
			<p class="warn">Keyword search only. The embedding model ({status.model}) didn't answer: {status.embed_error}.</p>
			<Button size="sm" variant="outline" onclick={reindex}>Try again</Button>
		{:else}
			<p class="nd-meta">Keyword and meaning search. {status.embedded} of {status.passages} passages embedded with {status.model}.</p>
		{/if}
	</div>
	<form class="form" onsubmit={(e) => { e.preventDefault(); find(); }}>
		<div class="q"><Input label="Question or words" type="search" bind:value={query} placeholder="how do agents decide whom to trust?" /></div>
		<Button type="submit" disabled={searching || !query.trim()}>Search</Button>
	</form>
	<p class="nd-meta said" role="status" aria-live="polite">{searching ? '> searching…' : said}</p>
	{#if note && !status?.embed_error}<p class="warn">{note}</p>{/if}

	<ol class="hits">
		{#each hits as h (h.id)}
			{@const p = byKey.get(h.key)}
			<li class="hit">
				<p class="head">
					<span class="title">{p?.title ?? h.key}</span>
					<span class="nd-meta">{label(p, h.key)} · {h.page ? `page ${h.page}` : 'title and abstract'}</span>
				</p>
				<blockquote>{snippet(h.text)}</blockquote>
				<p class="acts">
					{#if h.keyword_rank}<Tag>words #{h.keyword_rank}</Tag>{/if}
					{#if h.vector_rank}<Tag tone="info">meaning #{h.vector_rank}</Tag>{/if}
					<span class="spacer"></span>
					{#if h.page && p?.has_pdf}
						<Button size="sm" href={readerHref(h)} aria-label={`Open at page ${h.page}: ${p.title}`}>Open at page {h.page}</Button>
					{:else}
						<Button size="sm" variant="outline" onclick={() => onpick(h.key)} aria-label={`Show paper: ${p?.title ?? h.key}`}>Show paper</Button>
					{/if}
				</p>
			</li>
		{/each}
	</ol>
</Panel>

<style>
	.state { display: flex; gap: var(--nd-space-3); align-items: center; padding: var(--nd-space-3) var(--nd-space-4); border-bottom: 1px solid var(--nd-line); }
	.state p { margin: 0; }
	.warn { color: var(--nd-warning); margin: 0; padding: 0 var(--nd-space-4) var(--nd-space-2); }
	.state .warn { padding: 0; }
	.form { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: var(--nd-space-3); align-items: end; padding: var(--nd-space-4); }
	.said { margin: 0; padding: 0 var(--nd-space-4) var(--nd-space-3); min-height: 1.5rem; }
	.hits { list-style: none; margin: 0; padding: 0; max-height: calc(100vh - 24rem); min-height: 12rem; overflow: auto; }
	.hit { padding: var(--nd-space-3) var(--nd-space-4); border-top: 1px solid var(--nd-line); }
	.head { display: flex; flex-wrap: wrap; gap: var(--nd-space-1) var(--nd-space-3); align-items: baseline; margin: 0 0 var(--nd-space-2); }
	.title { font-weight: 600; }
	blockquote { margin: 0 0 var(--nd-space-2); padding-left: var(--nd-space-3); border-left: 2px solid var(--nd-line); color: var(--nd-text-dim); }
	.acts { display: flex; gap: var(--nd-space-2); align-items: center; margin: 0; }
	.spacer { flex: 1; }
</style>
