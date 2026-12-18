<!-- A Jupyter notebook as cells. Code cells run in the notebook's own kernel, in the project's
     .venv. The notebook stays a text file in the Code view's store: every edit writes the
     nbformat JSON back, so saving, unsaved marks and changed-on-disk checks work as for any file. -->
<script lang="ts">
	import { Button, Select } from '@cyberpunk-apps/neondeck';
	import { Editor } from '@cyberpunk-apps/editor';
	import { Markdown } from '@cyberpunk-apps/markdown';
	import { tick, untrack, onMount, onDestroy } from 'svelte';
	import type { Extension } from '@codemirror/state';
	import { notebookSupport, syncNotebook, closeNotebook } from './lsp.svelte';
	import OutputView from './OutputView.svelte';
	import { run as runCode, interrupt, restart, busy, FINISHED, type KernelRun } from './kernels.svelte';
	import { parse, serialize, newCell, type Notebook, type Cell, type CellType } from './notebook';
	import { code, find, type OpenFile } from './code.svelte';

	// The file comes from the Code view's store by path: edits write to the store, not to a prop.
	let { path, onsave }: { path: string; onsave?: () => void } = $props();
	const file = $derived(find(path) as OpenFile);

	// Completion, hover and diagnostics in code cells. The server reads the code cells in order,
	// so a name defined in one cell is known in the next.
	const root = code.root;
	const noExt: Extension = [];
	let support = $state.raw<((id: string) => Extension) | null>(null);
	const exts = new Map<string, Extension>();
	function extFor(id: string): Extension {
		if (!support) return noExt;
		let e = exts.get(id);
		if (!e) exts.set(id, (e = support(id)));
		return e;
	}
	const codeCells = () => (nb ? nb.cells.filter((c) => c.cell_type === 'code').map((c) => ({ id: c.id, source: c.source })) : []);
	let gone = false;
	onMount(() => {
		if (!('go' in window) || !root) return;
		notebookSupport(root, path).then((s) => {
			if (gone || !s) return;
			syncNotebook(root, path, codeCells());
			support = s;
		});
	});
	onDestroy(() => {
		gone = true;
		closeNotebook(root, path);
	});

	let nb = $state<Notebook | null>(null);
	let error = $state('');
	let last = ''; // the text nb was read from or last wrote
	let msg = $state('');

	// Read the file when it opens, and again when it changes under us (a reload from disk).
	$effect(() => {
		const text = file.text;
		if (text === last) return;
		try {
			nb = parse(text);
			error = '';
		} catch (e) {
			nb = null;
			error = String((e as Error)?.message ?? e);
		}
		last = text;
	});

	// Which cells are code, in order. When that changes, the server gets the new list.
	const codeKey = $derived(nb ? nb.cells.map((c) => (c.cell_type === 'code' ? c.id : '-')).join(',') : '');
	$effect(() => {
		void codeKey;
		if (support) untrack(() => syncNotebook(root, path, codeCells()));
	});

	function commit() {
		if (!nb) return;
		last = serialize(nb);
		file.text = last;
	}

	// Live runs by cell id: their output shows as it comes.
	let live = $state<Record<string, KernelRun>>({});
	let editing = $state<Record<string, boolean>>({});
	let running = $state(false);

	async function runCell(cell: Cell): Promise<boolean> {
		if (cell.cell_type === 'markdown') {
			editing[cell.id] = false;
			return true;
		}
		if (cell.cell_type !== 'code') return true;
		cell.outputs = [];
		cell.execution_count = null;
		commit();
		const r = await runCode(file.path, cell.source, (r) => (live[cell.id] = r)).catch((e) => {
			msg = String((e as Error)?.message ?? e);
			return undefined;
		});
		const done = r ?? live[cell.id];
		if (done) {
			cell.outputs = $state.snapshot(done.outputs);
			if (done.error) cell.outputs.push({ output_type: 'error', ename: 'Kernel', evalue: done.error, traceback: [done.error] });
			cell.execution_count = done.execution_count;
		}
		delete live[cell.id];
		commit();
		return !!done && done.state === 'done';
	}

	async function runAll() {
		if (!nb) return;
		running = true;
		msg = '';
		for (const c of nb.cells) {
			if (!(await runCell(c))) {
				msg = 'Stopped at a cell that failed.';
				break;
			}
		}
		running = false;
	}

	function add(at: number, type: CellType) {
		if (!nb) return;
		const c = newCell(type);
		nb.cells.splice(at, 0, c);
		if (type === 'markdown') editing[c.id] = true;
		commit();
		tick().then(() => focusCell(at));
	}

	function move(i: number, by: number) {
		if (!nb) return;
		const j = i + by;
		if (j < 0 || j >= nb.cells.length) return;
		const [c] = nb.cells.splice(i, 1);
		nb.cells.splice(j, 0, c);
		commit();
	}

	function remove(i: number) {
		if (!nb) return;
		nb.cells.splice(i, 1);
		commit();
	}

	function setType(cell: Cell, type: CellType) {
		cell.cell_type = type;
		if (type !== 'code') {
			cell.outputs = [];
			cell.execution_count = null;
		}
		if (type === 'markdown') editing[cell.id] = true;
		commit();
	}

	function clearOutputs() {
		if (!nb) return;
		for (const c of nb.cells) {
			c.outputs = [];
			c.execution_count = null;
		}
		commit();
	}

	let cellEls: HTMLElement[] = $state([]);
	function focusCell(i: number) {
		const el = cellEls[i];
		(el?.querySelector('.cm-content') as HTMLElement | null)?.focus();
		el?.scrollIntoView({ block: 'nearest' });
	}

	// Shift+Enter runs the cell and moves on; Ctrl+Enter runs it and stays.
	async function cellKeys(e: KeyboardEvent, i: number) {
		if (e.key !== 'Enter' || !(e.shiftKey || e.ctrlKey || e.metaKey) || !nb) return;
		e.preventDefault();
		e.stopPropagation();
		const cell = nb.cells[i];
		const next = e.shiftKey && !(e.ctrlKey || e.metaKey);
		const ran = runCell(cell);
		if (next) {
			if (i === nb.cells.length - 1) add(i + 1, 'code');
			else tick().then(() => focusCell(i + 1));
		}
		await ran;
	}

	const prompt = (c: Cell) => (live[c.id] ? (FINISHED.includes(live[c.id].state) ? live[c.id].execution_count : '*') : c.execution_count);
	const types = [
		{ value: 'code', label: 'Code' },
		{ value: 'markdown', label: 'Markdown' },
		{ value: 'raw', label: 'Raw' }
	];
</script>

<div class="nb">
	<div class="bar">
		<Button size="sm" variant="outline" onclick={runAll} disabled={!nb || running}>Run all</Button>
		<Button size="sm" variant="outline" onclick={() => interrupt(file.path)} disabled={!busy(file.path)}>Interrupt</Button>
		<Button size="sm" variant="outline" onclick={() => restart(file.path).then(() => (msg = 'Kernel restarted. Variables are gone.'))}>Restart</Button>
		<Button size="sm" variant="ghost" onclick={clearOutputs} disabled={!nb}>Clear outputs</Button>
		<span class="nd-meta" role="status" aria-live="polite">{msg}</span>
	</div>

	{#if error}
		<p class="nd-meta note">{error} It shows as JSON below, so you can fix it here.</p>
		<div class="src raw"><Editor bind:value={file.text} language="json" label={`${file.path} as JSON`} {onsave} /></div>
	{:else if nb}
		<ol class="cells" aria-label={`Cells of ${file.path}`}>
			{#each nb.cells as cell, i (cell.id)}
				<li class="cell {cell.cell_type}" bind:this={cellEls[i]} onkeydowncapture={(e) => cellKeys(e, i)}>
					<div class="head">
						<span class="prompt" aria-hidden="true">{cell.cell_type === 'code' ? `[${prompt(cell) ?? ' '}]` : ''}</span>
						<div class="type"><Select aria-label={`Cell ${i + 1} type`} value={cell.cell_type} options={types} onchange={(e: Event) => setType(cell, (e.currentTarget as HTMLSelectElement).value as CellType)} /></div>
						<span class="tools">
							{#if cell.cell_type === 'code'}
								<Button size="sm" variant="ghost" onclick={() => runCell(cell)} disabled={!!live[cell.id]} aria-label={`Run cell ${i + 1}`} title="Ctrl+Enter, or Shift+Enter to run and move on">Run</Button>
							{:else if cell.cell_type === 'markdown'}
								<Button size="sm" variant="ghost" onclick={() => (editing[cell.id] = !editing[cell.id])} aria-label={`${editing[cell.id] ? 'Show' : 'Edit'} cell ${i + 1}`}>{editing[cell.id] ? 'Show' : 'Edit'}</Button>
							{/if}
							<Button size="sm" variant="ghost" onclick={() => move(i, -1)} disabled={i === 0} aria-label={`Move cell ${i + 1} up`}>↑</Button>
							<Button size="sm" variant="ghost" onclick={() => move(i, 1)} disabled={i === nb.cells.length - 1} aria-label={`Move cell ${i + 1} down`}>↓</Button>
							<Button size="sm" variant="ghost" onclick={() => remove(i)} aria-label={`Delete cell ${i + 1}`}>Delete</Button>
						</span>
					</div>
					{#if cell.cell_type === 'markdown' && !editing[cell.id] && cell.source.trim()}
						<!-- svelte-ignore a11y_no_static_element_interactions -->
						<div class="md" ondblclick={() => (editing[cell.id] = true)}><Markdown source={cell.source} /></div>
					{:else}
						<div class="src">
							<Editor
								value={cell.source}
								extensions={cell.cell_type === 'code' ? extFor(cell.id) : noExt}
								language={cell.cell_type === 'code' ? 'python' : cell.cell_type === 'markdown' ? 'markdown' : 'text'}
								label={`Cell ${i + 1}, ${cell.cell_type}`}
								onchange={(v) => {
									cell.source = v;
									commit();
								}}
								{onsave}
							/>
						</div>
					{/if}
					{#if cell.cell_type === 'code'}
						{@const outs = live[cell.id]?.outputs ?? cell.outputs}
						{#if outs.length || live[cell.id]}
							<div class="outs" aria-label={`Output of cell ${i + 1}`} role="group">
								{#if live[cell.id] && !outs.length}<p class="nd-meta">{live[cell.id].step || 'running'}…</p>{/if}
								<OutputView outputs={outs} n={`cell ${i + 1}`} />
							</div>
						{/if}
					{/if}
					<div class="add">
						<Button size="sm" variant="ghost" onclick={() => add(i + 1, 'code')} aria-label={`Add a code cell after cell ${i + 1}`}>+ Code</Button>
						<Button size="sm" variant="ghost" onclick={() => add(i + 1, 'markdown')} aria-label={`Add a Markdown cell after cell ${i + 1}`}>+ Markdown</Button>
					</div>
				</li>
			{:else}
				<li class="nd-meta">An empty notebook. <Button size="sm" variant="ghost" onclick={() => add(0, 'code')}>+ Code</Button></li>
			{/each}
		</ol>
	{/if}
</div>

<style>
	.nb { display: flex; flex-direction: column; min-height: 0; height: 100%; }
	.bar { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); align-items: center; padding: var(--nd-space-2) 0; }
	.note { padding: var(--nd-space-4); }
	.cells { list-style: none; margin: 0; padding: 0 var(--nd-space-2) var(--nd-space-8) 0; overflow: auto; flex: 1; display: grid; gap: var(--nd-space-2); align-content: start; }
	.cell { border-left: 2px solid var(--nd-line); padding-left: var(--nd-space-3); }
	.cell:focus-within { border-left-color: var(--nd-accent); }
	.head { display: flex; align-items: center; gap: var(--nd-space-2); }
	.prompt { font-family: var(--nd-font-mono); color: var(--nd-text-dim); font-size: var(--nd-text-sm); min-width: 3.2rem; }
	.type { width: 8rem; font-size: var(--nd-text-xs); }
	.type :global(select) { padding-top: 0.2rem; padding-bottom: 0.2rem; }
	.tools { margin-left: auto; display: flex; gap: 2px; opacity: 0.85; }
	.src { border: 1px solid var(--nd-line); min-height: 2.4rem; }
	/* Cells fit their code: the shared editor fills its box by default. */
	.cell .src :global(.nd-editor) { height: auto; min-height: 0; }
	.cell .src :global(.cm-editor) { height: auto; max-height: 40rem; }
	.cell .src :global(.cm-scroller) { min-height: 2.2rem; }
	.raw { flex: 1; min-height: 0; overflow: auto; }
	.md { padding: var(--nd-space-2) var(--nd-space-3); }
	.outs { padding: var(--nd-space-2) 0 0 0; }
	.add { display: flex; gap: 2px; opacity: 0.7; }
	.add:hover, .add:focus-within { opacity: 1; }
</style>
