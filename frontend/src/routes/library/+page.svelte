<!-- Library: the project's papers, or the whole library. Import, find metadata, edit, export. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { SectionHeader, Panel, Button, Input, Tag, Tabs, Dialog, Textarea, Select } from '@cyberpunk-apps/neondeck';
	import { Markdown } from '@cyberpunk-apps/markdown';
	import GroupsPanel from '#lib/GroupsPanel.svelte';
	import SearchPanel from '#lib/SearchPanel.svelte';
	import PassagesPanel from '#lib/PassagesPanel.svelte';
	import AskPanel from '#lib/AskPanel.svelte';
	import ReviewPanel from '#lib/ReviewPanel.svelte';
	import { backend, workspace, service, library, authorsShort, type Paper, type Metadata } from '#lib';

	let scope = $state('project');
	let view = $state('list');
	const views = [{ value: 'list', label: 'List' }, { value: 'groups', label: 'Groups' }, { value: 'ask', label: 'Ask' }, { value: 'review', label: 'Review' }, { value: 'inside', label: 'Search inside' }, { value: 'search', label: 'Find online' }];
	let search = $state('');
	let papers = $state<Paper[]>([]);
	let selected = $state<Paper | null>(null);
	let loading = $state(false);
	let error = $state('');
	let progress = $state(''); // import progress, read out by screen readers

	const project = $derived(workspace.project);
	const collection = $derived(scope === 'project' && project ? project.meta.id : '');
	const ready = $derived(service.status?.state === 'ready' || !('go' in window));

	async function load() {
		if (!ready) return;
		loading = true;
		error = '';
		try {
			papers = await library.list(collection, search);
			if (selected) selected = papers.find((p) => p.key === selected!.key) ?? null;
		} catch (e) {
			error = String(e);
		} finally {
			loading = false;
		}
	}

	// Reload when the scope, the project or the service changes. Search waits for typing to pause.
	let timer: ReturnType<typeof setTimeout>;
	$effect(() => {
		void collection;
		void ready;
		load();
	});
	function onSearch() {
		clearTimeout(timer);
		timer = setTimeout(load, 250);
	}
	onMount(() => () => clearTimeout(timer));

	async function importPdfs() {
		const paths = await backend.pickFiles('Import PDFs', 'PDF files', '*.pdf');
		if (!paths.length) return;
		let added = 0, dup = 0, guessed = 0, failed = 0;
		for (const [i, path] of paths.entries()) {
			progress = `Importing ${i + 1} of ${paths.length}: ${path.split('/').pop()}`;
			try {
				const r = await library.importPdf(path, collection);
				if (r.duplicate) dup++;
				else if (r.matched) added++;
				else guessed++;
			} catch (e) {
				failed++;
				error = String(e);
			}
		}
		progress = [
			added && `${added} added`,
			guessed && `${guessed} added without online metadata (find it from the paper's panel)`,
			dup && `${dup} already in the library`,
			failed && `${failed} failed`
		].filter(Boolean).join('. ') + '.';
		await load();
	}

	async function importBib() {
		const paths = await backend.pickFiles('Import BibTeX', 'BibTeX', '*.bib;*.bibtex');
		let n = 0, dup = 0;
		for (const path of paths) {
			try {
				const rs = await library.importBibtex(path, collection);
				n += rs.filter((r) => !r.duplicate).length;
				dup += rs.filter((r) => r.duplicate).length;
			} catch (e) {
				error = String(e);
			}
		}
		if (paths.length) progress = `${n} entries added. ${dup} already in the library.`;
		await load();
	}

	async function exportBib() {
		const text = await library.exportBibtex(collection);
		const name = (project && scope === 'project' ? project.path.split('/').pop() : 'library') + '.bib';
		const path = await backend.saveText('Export BibTeX', name, text);
		if (path) progress = `Saved ${papers.length} entries to ${path}.`;
	}

	// Edit and lookup

	let editOpen = $state(false);
	let draft = $state({ title: '', authors: '', year: '', venue: '', doi: '', arxiv: '', url: '', kind: 'article', abstract: '' });

	function startEdit(p: Paper) {
		draft = {
			title: p.title, authors: p.authors.join('\n'), year: p.year ? String(p.year) : '', venue: p.venue,
			doi: p.doi, arxiv: p.arxiv, url: p.url, kind: p.kind, abstract: p.abstract
		};
		editOpen = true;
	}

	async function saveEdit() {
		if (!selected) return;
		const fields: Metadata = {
			...draft,
			authors: draft.authors.split('\n').map((a) => a.trim()).filter(Boolean),
			year: draft.year ? Number(draft.year) : null
		};
		try {
			selected = await library.edit(selected.key, fields);
			editOpen = false;
			await load();
		} catch (e) {
			error = String(e);
		}
	}

	let findOpen = $state(false);
	let findQuery = $state('');
	let candidates = $state<Metadata[]>([]);
	let finding = $state(false);

	function startFind(p: Paper) {
		findQuery = p.doi || p.title;
		candidates = [];
		findOpen = true;
		find();
	}

	async function find() {
		finding = true;
		const q = findQuery.trim();
		const doi = /^10\.\d{4,9}\//.test(q) ? q : '';
		const arxiv = /^\d{4}\.\d{4,5}$/.test(q) ? q : '';
		try {
			candidates = await library.lookup(doi || arxiv ? { doi, arxiv } : { query: q });
		} catch (e) {
			error = String(e);
		} finally {
			finding = false;
		}
	}

	async function apply(m: Metadata) {
		if (!selected) return;
		selected = await library.edit(selected.key, { ...m, source: undefined });
		findOpen = false;
		await load();
	}

	async function attach(p: Paper) {
		const [path] = await backend.pickFiles('Attach a PDF', 'PDF files', '*.pdf');
		if (path) {
			selected = await library.attachPdf(p.key, path);
			await load();
		}
	}

	async function toggleProject(p: Paper) {
		if (!project) return;
		if (p.collections.includes(project.meta.id)) await library.uncollect(project.meta.id, [p.key]);
		else await library.collect(project.meta.id, [p.key]);
		await load();
	}

	let confirmDelete = $state(false);
	async function remove() {
		if (!selected) return;
		await library.remove(selected.key);
		confirmDelete = false;
		selected = null;
		await load();
	}

	const kinds = ['article', 'inproceedings', 'incollection', 'book', 'phdthesis', 'techreport', 'misc'].map((k) => ({ value: k, label: k }));
	const scopes = $derived(project ? [{ value: 'project', label: 'This project' }, { value: 'all', label: 'Whole library' }] : [{ value: 'all', label: 'Whole library' }]);
	$effect(() => {
		if (!project) scope = 'all';
	});
</script>

<div class="content">
	<SectionHeader index="01" zh="文献" title="Library" meta={scope === 'project' && project ? project.meta.name : 'all papers'} />

	<div class="bar">
		<Tabs items={scopes} bind:value={scope} label="Which papers" />
		<Tabs items={views} bind:value={view} label="View" />
		<div class="search">
			<Input label="Search" type="search" bind:value={search} oninput={onSearch} placeholder="title, author, year, key" />
		</div>
		<div class="actions">
			<Button onclick={importPdfs} disabled={!ready}>Import PDFs</Button>
			<Button variant="outline" onclick={importBib} disabled={!ready}>Import BibTeX</Button>
			<Button variant="outline" onclick={exportBib} disabled={!ready || !papers.length}>Export BibTeX</Button>
		</div>
	</div>
	<p class="nd-meta status" role="status" aria-live="polite">
		{#if !ready}{service.status?.state === 'error' && service.status.error ? `The Python service didn't start. ${service.status.error}.` : `The Python service is ${service.status?.state ?? 'starting'}.`}{:else if loading}&gt; loading…{:else}{progress}{/if}
	</p>
	{#if error}<p class="err" role="alert">{error}</p>{/if}

	<div class="split" class:wide={view === 'review'}>
		{#if view === 'review'}
			<ReviewPanel {collection} {papers} where={scope === 'project' && project ? 'project' : 'library'} />
		{:else if view === 'ask'}
			<AskPanel {collection} where={scope === 'project' && project ? 'project' : 'library'} />
		{:else if view === 'inside'}
			<PassagesPanel {collection} {papers} onpick={(key) => (selected = papers.find((p) => p.key === key) ?? selected)} />
		{:else if view === 'search'}
			<SearchPanel
				{collection}
				where={scope === 'project' && project ? 'project' : 'library'}
				onadded={async (key) => {
					await load();
					selected = papers.find((p) => p.key === key) ?? selected;
				}}
			/>
		{:else if view === 'groups'}
			<GroupsPanel {collection} {papers} selected={selected?.key} onselect={(p) => (selected = p)} />
		{:else}
		<Panel title="Papers" index="02" meta={String(papers.length)} padded={false}>
			{#if papers.length}
				<ul class="list" aria-label="Papers">
					{#each papers as p (p.key)}
						<li>
							<button class="row" class:on={selected?.key === p.key} aria-pressed={selected?.key === p.key} onclick={() => (selected = p)}>
								<span class="title">{p.title || p.key}</span>
								<span class="nd-meta">
									{authorsShort(p.authors)}{p.year ? ` · ${p.year}` : ''}{p.venue ? ` · ${p.venue}` : ''}
								</span>
								<span class="tags">
									<code>{p.key}</code>
									{#if p.has_pdf}<Tag tone="info">PDF</Tag>{/if}
									{#if p.notes}<Tag tone="accent-2">{p.notes} notes</Tag>{/if}
									{#if p.source === 'pdf'}<Tag tone="warning">no metadata</Tag>{/if}
								</span>
							</button>
						</li>
					{/each}
				</ul>
			{:else if ready && !loading}
				<p class="empty nd-meta">
					{search ? 'No papers match.' : scope === 'project' ? 'No papers in this project yet. Import PDFs or BibTeX, or add papers from the whole library.' : 'The library is empty.'}
				</p>
			{/if}
		</Panel>
		{/if}

		{#if view !== 'review'}
		<Panel title="Paper" index="03" accent="cyan" meta={selected?.key ?? ''}>
			{#if selected}
				{@const p = selected}
				<h2 class="ptitle">{p.title || p.key}</h2>
				<p>{p.authors.join('; ') || 'No authors'}</p>
				<p class="nd-meta">
					{[p.year, p.venue, p.kind].filter(Boolean).join(' · ')}{p.pages ? ` · ${p.pages} pages` : ''}
				</p>
				<p class="nd-meta">
					{#if p.doi}DOI <a href={'https://doi.org/' + p.doi} onclick={(e) => { e.preventDefault(); backend.openURL('https://doi.org/' + p.doi); }}>{p.doi}</a>{/if}
					{#if p.arxiv}{p.doi ? ' · ' : ''}arXiv <a href={'https://arxiv.org/abs/' + p.arxiv} onclick={(e) => { e.preventDefault(); backend.openURL('https://arxiv.org/abs/' + p.arxiv); }}>{p.arxiv}</a>{/if}
				</p>
				<p class="nd-meta">Metadata from {p.source || 'unknown'}.</p>
				{#if p.abstract}<div class="abstract"><Markdown source={p.abstract} onlink={backend.openURL} /></div>{/if}
				<div class="row-actions">
					{#if p.has_pdf}<Button href={`#/library/read?key=${encodeURIComponent(p.key)}`}>Read</Button>
					{:else}<Button variant="outline" onclick={() => attach(p)}>Attach PDF</Button>{/if}
					<Button variant="outline" onclick={() => startEdit(p)}>Edit</Button>
					<Button variant="outline" onclick={() => startFind(p)}>Find metadata</Button>
					{#if project}
						<Button variant="ghost" onclick={() => toggleProject(p)}>
							{p.collections.includes(project.meta.id) ? 'Remove from project' : 'Add to project'}
						</Button>
					{/if}
					<Button variant="danger" onclick={() => (confirmDelete = true)}>Delete</Button>
				</div>
			{:else}
				<p class="nd-meta">Pick a paper to see it here.</p>
			{/if}
		</Panel>
		{/if}
	</div>
</div>

<Dialog bind:open={editOpen} title="Edit paper" size="lg" meta={selected?.key}>
	<form id="edit-paper" class="form" onsubmit={(e) => { e.preventDefault(); saveEdit(); }}>
		<Input label="Title" bind:value={draft.title} required />
		<Textarea label="Authors, one per line (Family, Given)" bind:value={draft.authors} rows={4} />
		<div class="three">
			<Input label="Year" bind:value={draft.year} inputmode="numeric" pattern="\d{4}" />
			<Input label="Venue" bind:value={draft.venue} />
			<Select label="Type" bind:value={draft.kind} options={kinds} />
		</div>
		<div class="three">
			<Input label="DOI" bind:value={draft.doi} />
			<Input label="arXiv id" bind:value={draft.arxiv} />
			<Input label="URL" bind:value={draft.url} />
		</div>
		<Textarea label="Abstract" bind:value={draft.abstract} rows={5} />
	</form>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (editOpen = false)}>Cancel</Button>
		<Button type="submit" form="edit-paper">Save</Button>
	{/snippet}
</Dialog>

<Dialog bind:open={findOpen} title="Find metadata" size="lg" meta={selected?.key}>
	<form class="findbar" onsubmit={(e) => { e.preventDefault(); find(); }}>
		<Input label="DOI, arXiv id or title" bind:value={findQuery} />
		<Button type="submit" variant="outline" disabled={finding}>Search</Button>
	</form>
	<p class="nd-meta" role="status" aria-live="polite">
		{finding ? '> searching…' : candidates.length ? `${candidates.length} found. Pick the right one.` : 'Nothing found yet.'}
	</p>
	<ul class="cands">
		{#each candidates as c, i (i)}
			<li>
				<div>
					<strong>{c.title}</strong>
					<span class="nd-meta">{authorsShort(c.authors ?? [])} · {c.year ?? 'n.d.'} · {c.venue || '—'}{c.doi ? ` · ${c.doi}` : ''}</span>
				</div>
				<Button size="sm" onclick={() => apply(c)}>Use this</Button>
			</li>
		{/each}
	</ul>
</Dialog>

<Dialog bind:open={confirmDelete} title="Delete paper" size="sm">
	<p>Delete <strong>{selected?.title || selected?.key}</strong> from the whole library, with its PDF and {selected?.notes ?? 0} notes? Every project loses it.</p>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (confirmDelete = false)}>Keep it</Button>
		<Button variant="danger" onclick={remove}>Delete</Button>
	{/snippet}
</Dialog>

<style>
	.content { padding: var(--nd-space-10) var(--nd-gutter); }
	.bar { display: flex; flex-wrap: wrap; gap: var(--nd-space-4); align-items: end; }
	.search { flex: 1; min-width: 14rem; }
	.actions { display: flex; flex-wrap: wrap; gap: var(--nd-space-3); }
	.status { min-height: 1.5em; margin: var(--nd-space-3) 0; }
	.split { display: grid; grid-template-columns: minmax(0, 3fr) minmax(0, 2fr); gap: var(--nd-space-5); align-items: start; }
	.list { list-style: none; margin: 0; padding: 0; max-height: calc(100vh - 20rem); overflow: auto; }
	.row {
		display: grid; gap: 4px; width: 100%; text-align: left; cursor: pointer;
		padding: var(--nd-space-3) var(--nd-space-4); background: none; color: var(--nd-text);
		border: 0; border-bottom: 1px solid var(--nd-line); border-left: 2px solid transparent;
	}
	/* No background fill: tags keep their contrast. Hover and selection show as lines. */
	.row:hover { box-shadow: inset 0 0 0 1px var(--nd-line-strong, var(--nd-text-dim)); }
	.row:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: -2px; }
	.row.on { border-left: 4px solid var(--nd-accent); }
	.row.on .title { color: var(--nd-accent); }
	.title { font-weight: 600; }
	.tags { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); align-items: center; }
	.tags code { font-size: var(--nd-text-xs); color: var(--nd-text-dim); }
	.empty { padding: var(--nd-space-5); }
	.ptitle { font-size: var(--nd-text-lg); margin: 0 0 var(--nd-space-3); }
	.abstract { margin-top: var(--nd-space-4); max-height: 18rem; overflow: auto; }
	.row-actions { display: flex; flex-wrap: wrap; gap: var(--nd-space-3); margin-top: var(--nd-space-5); }
	.form { display: grid; gap: var(--nd-space-4); }
	.three { display: grid; grid-template-columns: repeat(3, 1fr); gap: var(--nd-space-4); }
	.findbar { display: flex; gap: var(--nd-space-3); align-items: end; }
	.findbar :global(:first-child) { flex: 1; }
	.cands { list-style: none; padding: 0; margin: var(--nd-space-4) 0 0; display: grid; gap: var(--nd-space-3); }
	.cands li { display: flex; gap: var(--nd-space-4); align-items: center; justify-content: space-between; padding: var(--nd-space-3); border: 1px solid var(--nd-line); }
	.cands div { display: grid; gap: 2px; }
	.err { color: var(--nd-danger); }
	.split.wide { grid-template-columns: minmax(0, 1fr); }
	@media (max-width: 1100px) { .split { grid-template-columns: 1fr; } }
</style>
