<!-- One dataset: its rows after the steps (data view), its variables (variable view), and the
     steps. Edits save to analysis/datasets/<name>.toml shortly after typing stops, and the rows
     are read again. The data file is never changed. -->
<script lang="ts">
	import { Button, Checkbox, Input, Select, Tabs, Tag, Dialog } from '@cyberpunk-apps/neondeck';
	import { backend, type Dataset, type DataView } from './backend';
	import StepCard from './StepCard.svelte';
	import { levelOptions, stepKinds, newStep, valuesText, parseValues, listText, parseList, cellText, fmt } from './data';
	import { say } from './plan';

	let {
		root,
		name,
		ondelete,
		onrename,
		onsave
	}: { root: string; name: string; ondelete: () => void; onrename: (to: string) => void; onsave?: () => void } = $props();

	const PAGE = 100;
	let ds = $state<Dataset | null>(null);
	let view = $state<DataView | null>(null);
	let tab = $state('data');
	let raw = $state(false);
	let labels = $state(true);
	let offset = $state(0);
	let error = $state('');
	let viewError = $state('');
	let loading = $state(false);
	let addKind = $state('compute');
	let deleting = $state(false);
	let renaming = $state(false);
	let newName = $state('');
	let renameError = $state('');
	// How the data view shows rows: not part of the recipe.
	let sort = $state('');
	let desc = $state(false);
	let search = $state('');
	let searchTimer: ReturnType<typeof setTimeout> | undefined;
	let others = $state<string[]>([]);
	let saved = '';
	let timer: ReturnType<typeof setTimeout> | undefined;

	$effect(() => {
		void name;
		load();
		return () => clearTimeout(timer);
	});

	async function load() {
		try {
			const d = await backend.readDataset(root, name);
			d.variables ??= [];
			d.steps ??= [];
			ds = d;
			saved = JSON.stringify(d);
			error = '';
			offset = 0;
			others = (await backend.datasets(root).catch(() => [])).map((x) => x.name).filter((n) => n !== name);
			await refresh();
		} catch (e) {
			error = say(e);
		}
	}

	async function refresh() {
		if (!ds) return;
		loading = true;
		try {
			view = await backend.viewDataset(root, $state.snapshot(ds) as Dataset, offset, PAGE, raw, { sort, desc, search });
			viewError = '';
		} catch (e) {
			viewError = say(e);
		} finally {
			loading = false;
		}
	}

	// Save shortly after an edit, then read the rows again.
	$effect(() => {
		if (!ds) return;
		const json = JSON.stringify(ds);
		if (json === saved) return;
		clearTimeout(timer);
		timer = setTimeout(async () => {
			timer = undefined;
			try {
				await backend.saveDataset(root, JSON.parse(json));
				saved = json;
				error = '';
				onsave?.();
				await refresh();
			} catch (e) {
				error = say(e);
			}
		}, 600);
	});

	function page(by: number) {
		offset = Math.max(0, offset + by * PAGE);
		refresh();
	}
	function sortBy(c: string) {
		if (sort === c) {
			if (desc) sort = '';
			desc = !desc;
		} else {
			sort = c;
			desc = false;
		}
		offset = 0;
		refresh();
	}
	function setSearch(v: string) {
		search = v;
		clearTimeout(searchTimer);
		searchTimer = setTimeout(() => {
			offset = 0;
			refresh();
		}, 300);
	}
	async function rename() {
		renameError = '';
		try {
			await backend.renameDataset(root, name, newName.trim());
			renaming = false;
			onrename(newName.trim());
		} catch (e) {
			renameError = say(e);
		}
	}
	function setRaw(v: boolean) {
		raw = v;
		offset = 0;
		refresh();
	}

	const varOf = $derived(new Map((ds?.variables ?? []).map((v) => [v.name, v])));
	// Variables a step can use: the source's, then each compute or recode target.
	const known = $derived.by(() => {
		const out = (ds?.variables ?? []).map((v) => v.name);
		for (const s of ds?.steps ?? []) {
			const t = s.kind === 'compute' ? s.target : s.kind === 'recode' ? s.target || s.source : '';
			if (t && !out.includes(t)) out.push(t);
		}
		// Merges and reshapes make variables the recipe doesn't name: the view has them.
		for (const c of view?.columns ?? []) if (!out.includes(c)) out.push(c);
		return out;
	});
	const guessed = $derived((ds?.variables ?? []).filter((v) => v.guessed).length);

	function move(i: number, by: number) {
		if (!ds) return;
		const j = i + by;
		[ds.steps[i], ds.steps[j]] = [ds.steps[j], ds.steps[i]];
	}
	async function remove() {
		try {
			await backend.deleteDataset(root, name);
			deleting = false;
			ondelete();
		} catch (e) {
			error = say(e);
		}
	}
	const shown = $derived(search.trim() && view ? view.matched : (view?.total ?? 0));
	const last = $derived(Math.min(offset + PAGE, shown));
</script>

{#if error}<p class="err" role="alert">{error}</p>{/if}
{#if ds}
	<div class="top">
		<div>
			<h2>{ds.name}</h2>
			<p class="nd-meta">
				{ds.source.kind === 'runs' ? 'MLflow runs' : ds.source.path}{ds.source.sheet ? `, sheet ${ds.source.sheet}` : ''} · analysis/datasets/{ds.name}.toml
			</p>
		</div>
		<p class="count" aria-live="polite">
			{#if view}
				{#if raw}{view.raw_total} rows as read{:else}{view.total} of {view.raw_total} rows after {ds.steps.filter((s) => !s.off).length} steps{/if}
			{/if}
		</p>
		<Button type="button" variant="ghost" size="sm" onclick={() => { newName = ds!.name; renameError = ''; renaming = true; }}>Rename</Button>
		<Button type="button" variant="ghost" size="sm" onclick={() => (deleting = true)}>Delete dataset</Button>
	</div>

	<Tabs
		label="Dataset"
		bind:value={tab}
		items={[
			{ value: 'data', label: 'Data' },
			{ value: 'variables', label: `Variables${guessed ? ` (${guessed} to check)` : ''}` },
			{ value: 'steps', label: `Steps (${ds.steps.length})` }
		]}
	>
		{#snippet children(v)}
			{#if !ds}{''}{:else if v === 'data'}
				<div class="bar">
					<Checkbox label="As read, before missing codes and steps" checked={raw} onchange={(e) => setRaw(e.currentTarget.checked)} />
					<Checkbox label="Show value labels" bind:checked={labels} />
					<div class="search"><Input label="Search the rows" prompt="" value={search} oninput={(e) => setSearch(e.currentTarget.value)} placeholder="text in any column" /></div>
					<span class="grow"></span>
					{#if search.trim() && view}<span class="nd-meta" role="status">{view.matched} of {view.total} rows match</span>{/if}
					{#if view && shown > PAGE}
						<Button type="button" variant="outline" size="sm" disabled={offset === 0} onclick={() => page(-1)}>Previous</Button>
						<span class="nd-meta">Rows {offset + 1}–{last} of {shown}</span>
						<Button type="button" variant="outline" size="sm" disabled={last >= shown} onclick={() => page(1)}>Next</Button>
					{/if}
				</div>
				{#if viewError}<p class="err" role="alert">{viewError}</p>{/if}
				{#if view?.blinded?.length}<p class="blind" role="note"><Tag tone="warning">blind</Tag> The values of {view.blinded.join(', ')} are shuffled across rows until the plan is locked. The plan says so.</p>{/if}
				{#if view}
					<!-- It scrolls and holds nothing focusable, so keyboard users focus it to scroll (WCAG 2.1.1). -->
					<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
					<div class="tablewrap" aria-busy={loading} tabindex="0" role="region" aria-label={`Rows of ${ds.name}`}>
						<table>
							<caption class="sr-only">Rows {offset + 1} to {last} of {ds.name}{raw ? ', as read' : ', after the steps'}{search.trim() ? `, with "${search.trim()}"` : ''}{sort ? `, sorted by ${sort}` : ''}. Empty cells are missing. The row numbers count the rows shown.</caption>
							<thead>
								<tr>
									<th scope="col" class="num"><span class="sr-only">Row</span></th>
									{#each view.columns as c, j (c)}
										<th scope="col" class:n={view.rows.some((r) => typeof r[j] === 'number')} aria-sort={sort === c ? (desc ? 'descending' : 'ascending') : 'none'}>
											<button type="button" class="sortbtn" onclick={() => sortBy(c)}>{c}<span aria-hidden="true">{sort === c ? (desc ? ' ▼' : ' ▲') : ''}</span><span class="sr-only">, sort</span></button>
										</th>
									{/each}
								</tr>
							</thead>
							<tbody>
								{#each view.rows as row, i (offset + i)}
									<tr>
										<th scope="row" class="num">{offset + i + 1}</th>
										{#each row as cell, j (j)}
											{@const text = cellText(cell, raw ? undefined : varOf.get(view.columns[j]), labels)}
											<td class:n={typeof cell === 'number'} class:miss={cell === null}>{#if cell === null}<span class="sr-only">missing</span>{:else}{text}{/if}</td>
										{/each}
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{/if}
			{:else if v === 'variables'}
				<p class="nd-meta">
					Levels marked "guess" are the app's guess from the values: check them, since the tests use them. Value labels: <code>1 = Disagree; 5 = Agree</code>. Missing codes: <code>-99, -999..-900</code>.
				</p>
				<div class="tablewrap vars" role="region" aria-label="Variables">
					<table>
						<caption class="sr-only">Variables of {ds.name}, with their summaries after the steps.</caption>
						<thead>
							<tr><th scope="col">Name</th><th scope="col">Label</th><th scope="col">Type</th><th scope="col">Level</th><th scope="col">Summary</th><th scope="col">Value labels</th><th scope="col">Missing codes</th></tr>
						</thead>
						<tbody>
							{#each ds.variables as variable (variable.name)}
								{@const s = view?.summaries?.[variable.name]}
								<tr>
									<th scope="row" class="mono">{variable.name}</th>
									<td><Input aria-label={`Label of ${variable.name}`} prompt="" bind:value={variable.label} /></td>
									<td class="nd-meta type">{variable.type}</td>
									<td class="level">
										<Select aria-label={`Level of ${variable.name}`} value={variable.level} options={levelOptions} onchange={(e) => { variable.level = e.currentTarget.value; variable.guessed = false; }} />
										{#if variable.guessed}<Tag tone="warning">guess</Tag>{/if}
									</td>
									<td class="sum">
										{#if s}
											{s.valid} valid{s.missing ? `, ${s.missing} missing` : ''}
											{#if s.mean !== undefined && s.mean !== null}<br />M = {fmt(s.mean)}, SD = {fmt(s.sd)}, {fmt(s.min)} to {fmt(s.max)}{/if}
											{#if s.top}<br />{s.distinct} values: {s.top.slice(0, 3).map(([k, n]) => `${cellText(k, variable, labels)} (${n})`).join(', ')}{/if}
										{/if}
									</td>
									<td><Input aria-label={`Value labels of ${variable.name}`} prompt="" value={valuesText(variable.values)} onchange={(e) => (variable.values = parseValues(e.currentTarget.value))} /></td>
									<td><Input aria-label={`Missing codes of ${variable.name}`} prompt="" value={listText(variable.missing)} onchange={(e) => (variable.missing = parseList(e.currentTarget.value))} /></td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{:else}
				<p class="nd-meta">Steps run in order, every time the data is read. A step that fails stops the ones after it.</p>
				{#if ds.steps.length}
					<ol class="steps">
						{#each ds.steps as _, i (i)}
							<StepCard
								bind:step={ds.steps[i]}
								n={i + 1}
								count={ds.steps.length}
								result={raw ? undefined : view?.steps?.[i]}
								columns={known}
								datasets={others}
								onmove={(by) => move(i, by)}
								onremove={() => ds!.steps.splice(i, 1)}
							/>
						{/each}
					</ol>
				{:else}
					<p>No steps yet. The data is used as read, with its missing codes.</p>
				{/if}
				<div class="add">
					<Select label="Add a step" bind:value={addKind} options={stepKinds} />
					<Button type="button" onclick={() => ds!.steps.push(newStep(addKind))}>Add</Button>
				</div>
			{/if}
		{/snippet}
	</Tabs>

	<Dialog bind:open={renaming} title={`Rename ${ds.name}`} size="sm">
		<form id="rename-form" onsubmit={(e) => { e.preventDefault(); rename(); }}>
			<Input label="New name" bind:value={newName} hint="Lower-case letters, digits, - and _. The plan and other datasets' merges follow the new name." />
		</form>
		{#if renameError}<p class="err" role="alert">{renameError}</p>{/if}
		{#snippet footer()}
			<Button type="button" variant="outline" onclick={() => (renaming = false)}>Cancel</Button>
			<Button type="submit" form="rename-form" disabled={!newName.trim() || newName.trim() === ds?.name}>Rename</Button>
		{/snippet}
	</Dialog>

	<Dialog bind:open={deleting} title={`Delete ${ds.name}?`} size="sm">
		<p>This removes analysis/datasets/{ds.name}.toml: its variables and steps. The data file stays.</p>
		{#snippet footer()}
			<Button type="button" variant="outline" onclick={() => (deleting = false)}>Cancel</Button>
			<Button type="button" variant="danger" onclick={remove}>Delete</Button>
		{/snippet}
	</Dialog>
{/if}

<style>
	.top { display: flex; align-items: flex-start; gap: var(--nd-space-4); flex-wrap: wrap; margin-bottom: var(--nd-space-4); }
	h2 { margin: 0; font-size: 1.2rem; }
	.top p { margin: 0.2rem 0 0; }
	.count { flex: 1; text-align: right; color: var(--nd-text-dim); }
	.bar { display: flex; align-items: center; gap: var(--nd-space-4); flex-wrap: wrap; margin: var(--nd-space-4) 0; }
	.grow { flex: 1; }
	.search { min-width: 14rem; }
	.sortbtn { all: unset; cursor: pointer; text-transform: inherit; letter-spacing: inherit; }
	.sortbtn:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: 2px; }
	.tablewrap { overflow: auto; max-height: 34rem; border: 1px solid var(--nd-line); }
	.tablewrap:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: 2px; }
	table { border-collapse: collapse; width: 100%; font-size: 0.9rem; }
	thead th { position: sticky; top: 0; background: var(--nd-surface-1); z-index: 1; color: var(--nd-text-dim); font-size: 0.8rem; font-weight: normal; text-transform: uppercase; letter-spacing: 0.04em; }
	.vars thead th { text-transform: none; letter-spacing: 0; }
	th, td { padding: 0.3rem 0.6rem; text-align: left; border-bottom: 1px solid var(--nd-line); white-space: nowrap; }
	tbody th { font-weight: normal; }
	.num { color: var(--nd-text-dim); text-align: right; font-family: var(--nd-font-mono); }
	th.n { text-align: right; }
	td.n { text-align: right; font-family: var(--nd-font-mono); }
	td.miss { background: var(--nd-surface-2); }
	.mono { font-family: var(--nd-font-mono); }
	.vars td, .vars tbody th { vertical-align: top; }
	.vars td { min-width: 11rem; }
	.vars tbody th { position: sticky; left: 0; background: var(--nd-surface-1); z-index: 1; padding-top: 0.8rem; }
	.vars thead th:first-child { left: 0; z-index: 2; }
	.vars .type { min-width: 0; padding-top: 0.8rem; }
	.vars .level { min-width: 9.5rem; }
	.vars .level :global(.nd-tag) { margin-top: 0.3rem; }
	.sum { white-space: normal; min-width: 15rem; font-size: 0.85rem; color: var(--nd-text-dim); padding-top: 0.6rem; }
	.sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
	.steps { display: grid; gap: var(--nd-space-4); padding: 0; margin: var(--nd-space-4) 0; }
	.add { display: flex; align-items: flex-end; gap: var(--nd-space-3); margin-top: var(--nd-space-4); max-width: 30rem; }
	.err { color: var(--nd-danger); }
	.blind { margin: 0 0 var(--nd-space-3); }
	code { font-family: var(--nd-font-mono); }
</style>
