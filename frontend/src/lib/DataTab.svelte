<!-- The Data tab: the project's datasets, and a form to make one from a file in data/ or from
     the project's MLflow runs. -->
<script lang="ts">
	import { Panel, Button, Select, Input } from '@cyberpunk-apps/neondeck';
	import { backend, type DatasetInfo, type DataFileEntry } from './backend';
	import DatasetEditor from './DatasetEditor.svelte';
	import { say } from './plan';
	import { sizeText } from './data';

	let { root }: { root: string } = $props();

	let list = $state<DatasetInfo[]>([]);
	let files = $state<DataFileEntry[]>([]);
	let open = $state('');
	let pick = $state('');
	let sheets = $state<string[]>([]);
	let sheet = $state('');
	let name = $state('');
	let busy = $state(false);
	let error = $state('');

	async function load() {
		try {
			[list, files] = await Promise.all([backend.datasets(root), backend.dataFiles(root)]);
			if (!open && list.length) open = list[0].name;
			error = '';
		} catch (e) {
			error = say(e);
		}
	}
	$effect(() => {
		void root;
		load();
	});

	async function picked() {
		sheets = [];
		sheet = '';
		if (/\.xlsx?m?$/i.test(pick)) {
			try {
				sheets = await backend.dataSheets(root, pick);
				sheet = sheets[0] ?? '';
			} catch (e) {
				error = say(e);
			}
		}
	}

	async function create() {
		busy = true;
		error = '';
		try {
			const src = pick === '@runs' ? { kind: 'runs', path: '', sheet: '', experiments: [], filter: '' } : { kind: 'file', path: pick, sheet, experiments: [], filter: '' };
			const d = await backend.newDataset(root, name.trim(), src);
			pick = '';
			name = '';
			sheets = [];
			await load();
			open = d.name;
		} catch (e) {
			error = say(e);
		} finally {
			busy = false;
		}
	}

	const sources = $derived([
		{ value: '', label: files.length ? 'Pick a file' : 'No readable files in data/' },
		...files.map((f) => ({ value: f.path, label: `${f.path.replace(/^data\//, '')} (${sizeText(f.size)})` })),
		{ value: '@runs', label: "This project's MLflow runs" }
	]);
</script>

<div class="grid">
	<div class="side">
		<Panel title="Datasets" index="02">
			{#if list.length}
				<ul class="list">
					{#each list as d (d.name)}
						<li>
							<button type="button" class:on={open === d.name} aria-current={open === d.name ? 'true' : undefined} onclick={() => (open = d.name)}>
								<span class="name">{d.name}</span>
								<span class="nd-meta">{d.error || `${d.source} · ${d.steps} steps`}</span>
							</button>
						</li>
					{/each}
				</ul>
			{:else}
				<p>No datasets yet. Make one from a file in data/.</p>
			{/if}
		</Panel>
		<Panel title="New dataset" index="03">
			<form class="new" onsubmit={(e) => { e.preventDefault(); create(); }}>
				<Select label="From" bind:value={pick} options={sources} onchange={picked} />
				{#if sheets.length > 1}<Select label="Sheet" bind:value={sheet} options={sheets.map((s) => ({ value: s, label: s }))} />{/if}
				<Input label="Name" bind:value={name} placeholder="from the file's name" hint="Lower-case letters, digits, - and _." />
				<Button type="submit" disabled={busy || !pick}>{busy ? 'Reading…' : 'Make the dataset'}</Button>
				<p class="nd-meta">CSV, TSV, Excel, Parquet, SPSS, Stata and SAS files. The file is never changed.</p>
			</form>
		</Panel>
		{#if error}<p class="err" role="alert">{error}</p>{/if}
	</div>
	<div class="main">
		{#if open}
			{#key open}<DatasetEditor {root} name={open} ondelete={() => { open = ''; load(); }} onrename={(to) => { open = to; load(); }} onsave={load} />{/key}
		{/if}
	</div>
</div>

<style>
	.grid { display: grid; grid-template-columns: minmax(15rem, 19rem) minmax(0, 1fr); gap: var(--nd-space-6); margin-top: var(--nd-space-6); align-items: start; }
	.side { display: grid; gap: var(--nd-space-6); }
	.main { min-width: 0; }
	.list { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--nd-space-1); }
	.list button { width: 100%; display: grid; gap: 0.1rem; text-align: left; background: none; border: 1px solid transparent; color: var(--nd-text); padding: 0.4rem 0.5rem; font: inherit; cursor: pointer; }
	.list button:hover { border-color: var(--nd-line-strong); }
	.list button.on { border-color: var(--nd-line-strong); background: var(--nd-surface-2); }
	.name { font-family: var(--nd-font-mono); }
	.new { display: grid; gap: var(--nd-space-3); }
	.new p { margin: 0; }
	.err { color: var(--nd-danger); }
	@media (max-width: 900px) { .grid { grid-template-columns: 1fr; } }
</style>
