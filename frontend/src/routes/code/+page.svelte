<!-- Code: the project's files in a tree, open files in tabs, a CodeMirror editor.
     Saves are refused if the file changed on disk since it was opened, so nothing is lost. -->
<script lang="ts">
	import { SectionHeader, Button, Input, Select, Tag, Dialog } from '@cyberpunk-apps/neondeck';
	import { Editor, languageFor } from '@cyberpunk-apps/editor';
	import { onMount, tick } from 'svelte';
	import { goto } from '$app/navigation';
	import FileTree from '#lib/FileTree.svelte';
	import TerminalView from '#lib/TerminalView.svelte';
	import OutputPanel from '#lib/OutputPanel.svelte';
	import NotebookView from '#lib/NotebookView.svelte';
	import { blank as blankNotebook } from '#lib/notebook.js';
	import type { EditorView } from '@codemirror/view';
	import type { Extension } from '@codemirror/state';
	import { lsp, problems, pythonSupport } from '#lib/lsp.svelte.js';
	import { openLintPanel } from '@codemirror/lint';
	import { useRoot as useKernelRoot, run as runCode, runsFor, busy, cellAt } from '#lib/kernels.svelte.js';
	import { backend, workspace, prefs, inWails, type FileEntry, type TermKinds, type Resources } from '#lib';
	import { terms, start as startTerm, close as closeTerm, useRoot } from '#lib/terminals.svelte.js';
	import { splitArgs, FOCUS_LAUNCH } from '#lib/runs.js';
	import { code, open, save, reload, close, renamed, find, isDirty, useProject, checkDisk, toUTF8 } from '#lib/code.svelte.js';

	const project = $derived(workspace.project);
	$effect(() => { if (project) { useProject(project.path); useRoot(project.path); useKernelRoot(project.path); } });

	let kinds = $state<TermKinds>({ shell: '', claude: '' });
	onMount(() => {
		backend.termKinds().then((k) => (kinds = k));
		// Other programs change files too: Claude Code, a script, git. Look every two seconds,
		// and when the window comes back into focus. The tree refreshes every few looks.
		let n = 0;
		const look = async () => {
			if (document.hidden) return;
			const changed = await checkDisk().catch(() => false);
			if (changed || ++n % 3 === 0) version++;
		};
		const timer = setInterval(look, 2000);
		window.addEventListener('focus', look);
		return () => {
			clearInterval(timer);
			window.removeEventListener('focus', look);
		};
	});
	const activeTerm = $derived(terms.sessions.find((t) => t.key === terms.active));
	const desktop = 'go' in window;

	// Completion, hover docs and diagnostics for Python files, from the project's language server.
	const noExt: Extension = [];
	let langExt = $state.raw<Extension>(noExt);
	$effect(() => {
		const path = active && !active.binary && !active.tooBig && /\.pyi?$/i.test(active.path) ? active.path : '';
		const root = project?.path ?? '';
		langExt = noExt;
		if (!path || !root || !desktop) return;
		let live = true;
		pythonSupport(root, path).then((ext) => live && (langExt = ext));
		return () => (live = false);
	});

	let selected = $state<FileEntry | null>(null);
	let version = $state(0);
	let status = $state('');
	let error = $state('');
	let confirmClose = $state('');

	// The name dialog, for new files and folders and for renames.
	let ask = $state<{ kind: 'file' | 'folder' | 'rename'; value: string } | null>(null);
	let askOpen = $state(false);

	// Launch: run the file as a recorded program, with arguments, here or on a cluster. The Runs
	// view shows it. The last choice of where and with what resources is kept per project.
	// Number fields stay empty, not 0, so their placeholders show the cluster's defaults.
	type ResForm = Omit<Resources, 'nodes' | 'cpus' | 'gpus'> & { nodes: number | ''; cpus: number | ''; gpus: number | '' };
	type LaunchForm = { path: string; args: string; target: string; res: ResForm };
	let launchFor = $state<LaunchForm | null>(null);
	let launchOpen = $state(false);
	let launchErr = $state('');
	const clusters = $derived(prefs.value?.clusters ?? []);
	const argsKey = (p: string) => `rc.launchArgs.${project?.path}:${p}`;
	const placeKey = () => `rc.launchPlace.${project?.path}`;
	const noRes = (): ResForm => ({ partition: '', time: '', nodes: '', cpus: '', mem: '', gpus: '', extra: '' }) as ResForm;
	const blank = (n: unknown) => (Number(n) > 0 ? Number(n) : '');
	function askLaunch() {
		if (!active) return;
		let place: { target: string; res: Partial<ResForm> } = { target: '', res: noRes() };
		try {
			place = { ...place, ...JSON.parse(localStorage.getItem(placeKey()) ?? '{}') };
		} catch {}
		if (place.target && !clusters.some((c) => c.id === place.target)) place.target = '';
		const res = { ...noRes(), ...place.res };
		launchFor = {
			path: active.path,
			args: localStorage.getItem(argsKey(active.path)) ?? '',
			target: place.target,
			res: { ...res, nodes: blank(res.nodes), cpus: blank(res.cpus), gpus: blank(res.gpus) }
		};
		launchErr = '';
		launchOpen = true;
	}
	async function doLaunch() {
		if (!launchFor || !project) return;
		const { path, args, target } = launchFor;
		const res = { ...launchFor.res, nodes: Number(launchFor.res.nodes) || 0, cpus: Number(launchFor.res.cpus) || 0, gpus: Number(launchFor.res.gpus) || 0 } as Resources;
		launchErr = '';
		try {
			const f = find(path);
			// The launch runs what's on disk, so save first.
			if (f && isDirty(f) && !(await save(path))) {
				launchErr = 'The file changed on disk since you opened it. Save it from the editor first.';
				return;
			}
			const l = target
				? await backend.launchOnCluster(project.path, path, splitArgs(args), target, res)
				: await backend.launchScript(project.path, path, splitArgs(args));
			localStorage.setItem(argsKey(path), args);
			localStorage.setItem(placeKey(), JSON.stringify({ target, res }));
			sessionStorage.setItem(FOCUS_LAUNCH, l.id);
			launchOpen = false;
			// goto, not location.hash: the hash router reloads the page on a bare hash change.
			await goto('#/runs');
		} catch (e) {
			launchErr = String((e as Error)?.message ?? e);
		}
	}

	const active = $derived(find(code.active));
	// New items go in the selected folder, or beside the selected file.
	const here = $derived(!selected ? 'code' : selected.dir ? selected.path : selected.path.split('/').slice(0, -1).join('/'));

	async function run(f: () => Promise<unknown>, done = '') {
		error = '';
		try {
			await f();
			status = done;
		} catch (e) {
			error = String((e as Error)?.message ?? e);
		}
	}

	function openFile(e: FileEntry) {
		run(() => open(e.path));
	}

	async function saveActive() {
		if (!active) return;
		const path = active.path;
		if (await save(path)) status = `Saved ${path}.`;
	}

	function startNew(kind: 'file' | 'folder') {
		ask = { kind, value: here ? here + '/' : '' };
		askOpen = true;
	}
	function startRename() {
		if (!selected) return;
		ask = { kind: 'rename', value: selected.path };
		askOpen = true;
	}

	async function finishAsk() {
		if (!ask || !project) return;
		const a = ask;
		const path = a.value.trim().replace(/^\/+/, '');
		if (!path) return;
		askOpen = false;
		await run(async () => {
			if (a.kind === 'file') {
				const e = await backend.newFile(project.path, path);
				// A new notebook starts as a valid one, with one empty code cell.
				if (/\.ipynb$/i.test(e.path)) await backend.writeText(project.path, e.path, blankNotebook(), 0);
				selected = e;
				await open(e.path);
			} else if (a.kind === 'folder') {
				selected = await backend.newFolder(project.path, path);
			} else if (selected) {
				const from = selected.path;
				selected = await backend.renamePath(project.path, from, path);
				renamed(from, path);
			}
			version++;
		}, a.kind === 'rename' ? `Renamed to ${path}.` : `Made ${path}.`);
	}

	// Delete asks once: the first click arms it, the second deletes. Picking another item disarms it.
	let armed = $state('');
	$effect(() => { if (selected?.path !== armed) armed = ''; });

	async function remove() {
		if (!selected || !project) return;
		const target = selected;
		if (armed !== target.path) {
			armed = target.path;
			return;
		}
		armed = '';
		await run(async () => {
			await backend.deletePath(project.path, target.path);
			close(target.path);
			selected = null;
			version++;
		}, `Deleted ${target.path}.`);
	}

	function tryClose(path: string) {
		const f = find(path);
		if (f && isDirty(f) && confirmClose !== path) {
			confirmClose = path;
			return;
		}
		confirmClose = '';
		close(path);
	}

	function keys(e: KeyboardEvent) {
		// Ctrl/Cmd+S outside the editor (the editor handles its own).
		if ((e.ctrlKey || e.metaKey) && e.key === 's' && !(e.target as HTMLElement)?.closest?.('.cm-editor')) {
			e.preventDefault();
			saveActive();
		}
	}

	// Running Python: Ctrl+Enter or the Run button.
	let editorView = $state<EditorView | null>(null);
	let outputShown = $state<Record<string, boolean>>({});
	const notebook = $derived(!!active && /\.ipynb$/i.test(active.path));
	const runnable = $derived(!!active && /\.py$/i.test(active.path) && !active.binary && !active.tooBig);
	// Notebooks show output in their cells, not in the side panel.
	const showOutput = $derived(!!active && !notebook && (outputShown[active.path] ?? runsFor(active.path).length > 0));

	async function runAt(whole = false) {
		if (!active || !runnable) return;
		const path = active.path;
		const text = active.text;
		const sel = editorView?.state.selection.main;
		const { code } = whole || !sel ? { code: text } : cellAt(text, sel.from, sel.to);
		if (!code.trim()) return;
		outputShown[path] = true;
		error = '';
		try {
			await runCode(path, code);
		} catch (e) {
			error = String((e as Error)?.message ?? e);
		}
	}

	function editorKeys(e: KeyboardEvent) {
		if ((e.ctrlKey || e.metaKey) && e.key === 'Enter' && runnable) {
			e.preventDefault();
			e.stopPropagation();
			runAt(e.shiftKey);
		}
	}

	const name = (p: string) => p.split('/').pop() ?? p;
	const lang = $derived(active ? languageFor(active.path).label : '');
	const lines = $derived(active ? active.text.split('\n').length : 0);
	// A quick count: parsing a big notebook on every keystroke would slow typing.
	const cellCount = $derived(notebook && active ? (active.text.match(/"cell_type":/g) ?? []).length : 0);

	// The tabs wrap and scroll down past three rows: keep the active one in sight.
	$effect(() => {
		void code.active;
		void code.files.length;
		tick().then(() => document.querySelector('ul.tabs[aria-label="Open files"] .tab.on')?.scrollIntoView({ block: 'nearest', inline: 'nearest' }));
	});
</script>

<svelte:window onkeydown={keys} />

<div class="content">
	<SectionHeader index="01" zh="代码" title="Code" meta={project?.meta.name ?? 'no project open'} />
	{#if !project}
		<p class="nd-meta">Open a project to see its files.</p>
	{:else}
		<div class="layout" class:with-out={showOutput}>
			<nav class="tree" aria-label="Project files">
				<div class="tools">
					<Button size="sm" variant="outline" onclick={() => startNew('file')}>New file</Button>
					<Button size="sm" variant="outline" onclick={() => startNew('folder')}>New folder</Button>
					<Button size="sm" variant="outline" onclick={startRename} disabled={!selected}>Rename</Button>
					<Button size="sm" variant="danger" onclick={remove} disabled={!selected}>{armed && armed === selected?.path ? `Delete ${name(armed)}?` : 'Delete'}</Button>
					<Button size="sm" variant="ghost" onclick={() => version++}>Refresh</Button>
				</div>
				<div class="scroll">
					<FileTree root={project.path} dir="" selected={selected?.path ?? ''} {version} onselect={(e) => (selected = e)} onopen={openFile} />
				</div>
			</nav>

			<section class="main" aria-label="Editor">
				{#if code.files.length}
					<ul class="tabs" aria-label="Open files">
						{#each code.files as f (f.path)}
							<li class="tab" class:on={f.path === code.active}>
								<button aria-current={f.path === code.active ? 'true' : undefined} title={f.path} onclick={() => (code.active = f.path)}>
									{name(f.path)}{#if isDirty(f)}<span class="dot" aria-label="unsaved">●</span>{/if}
								</button>
								<button class="x" aria-label={confirmClose === f.path ? `Close ${name(f.path)} without saving` : `Close ${name(f.path)}`} onclick={() => tryClose(f.path)}>
									{confirmClose === f.path ? 'discard?' : '×'}
								</button>
							</li>
						{/each}
					</ul>
				{/if}

				{#if active}
					{#if active.error}
						<div class="banner" role="alert">
							<span>{active.error}</span>
							{#if active.conflict}
								<Button size="sm" variant="outline" onclick={() => reload(active.path)}>Load theirs</Button>
								<Button size="sm" variant="danger" onclick={() => save(active.path, true).then((ok) => ok && (status = `Saved ${active.path}.`))}>Keep mine</Button>
							{/if}
						</div>
					{/if}
					<div class="editor" onkeydowncapture={editorKeys}>
						{#if active.binary && active.encoding}
							<div class="note legacy">
								<p>{active.path} is in an older encoding, Windows-1252, not UTF-8. The editor needs UTF-8. Converting keeps the text and changes only how characters such as curly quotes are stored.</p>
								<Button onclick={() => toUTF8(active.path).then(() => (status = `Converted ${active.path} to UTF-8.`)).catch((e) => (error = String((e as Error)?.message ?? e)))} disabled={!inWails}>Convert to UTF-8</Button>
							</div>
						{:else if active.binary}
							<p class="nd-meta note">{active.path} isn't text ({active.size.toLocaleString()} bytes). Open it with another program.</p>
						{:else if active.tooBig}
							<p class="nd-meta note">{active.path} is {(active.size / 1048576).toFixed(1)} MB, too big to edit here.</p>
						{:else}
							{#key active.path}
								{#if notebook}
									<NotebookView path={active.path} onsave={saveActive} />
								{:else}
									<Editor bind:value={active.text} bind:view={editorView} filename={active.path} label={active.path} onsave={saveActive} extensions={langExt} />
								{/if}
							{/key}
						{/if}
					</div>
					<div class="filebar">
						<span class="nd-meta fpath" title={active.path}>{active.path}</span>
						<span class="nd-meta">{notebook ? `Notebook · ${cellCount} cells` : `${lang} · ${lines} lines`}</span>
						{#if problems.path === active.path && langExt !== noExt && (problems.errors || problems.warnings)}
							<Button size="sm" variant="ghost" onclick={() => editorView && openLintPanel(editorView)} title="Ctrl+Shift+M lists them, F8 goes to the next">
								{[problems.errors && `${problems.errors} ${problems.errors === 1 ? 'error' : 'errors'}`, problems.warnings && `${problems.warnings} ${problems.warnings === 1 ? 'warning' : 'warnings'}`].filter(Boolean).join(', ')}
							</Button>
						{/if}
						{#if /\.pyi?$/i.test(active.path) && lsp.message}<span class="nd-meta lspnote" role="status" title={lsp.message}>{lsp.state === 'starting' ? 'Starting checks…' : lsp.message}</span>{/if}
						{#if isDirty(active)}<Tag tone="warning">unsaved</Tag>{:else}<Tag tone="success">saved</Tag>{/if}
						<div class="acts">
						{#if runnable}
							<Button size="sm" variant="outline" onclick={() => runAt(false)} disabled={busy(active.path)} title="Ctrl+Enter: the selection or the # %% cell at the cursor">Run cell</Button>
							<Button size="sm" variant="outline" onclick={() => runAt(true)} disabled={busy(active.path)} title="Ctrl+Shift+Enter">Run file</Button>
							{#if active.path.endsWith('.py') && desktop}
								<Button size="sm" variant="outline" onclick={askLaunch} title="Run as its own program, recorded with its runs">Launch…</Button>
							{/if}
							<Button size="sm" variant="ghost" onclick={() => (outputShown[active.path] = !showOutput)} aria-expanded={showOutput}>{showOutput ? 'Hide' : 'Show'} output</Button>
						{/if}
						<Button size="sm" onclick={saveActive} disabled={!isDirty(active)}>Save</Button>
						</div>
					</div>
				{:else}
					<p class="nd-meta empty">Pick a file on the left. Ctrl+S saves.</p>
				{/if}

				<div class="termbar">
					<ul class="tabs termtabs" aria-label="Terminals">
						{#each terms.sessions as t (t.key)}
							<li class="tab" class:on={terms.shown && t.key === terms.active}>
								<button aria-current={terms.shown && t.key === terms.active ? 'true' : undefined} onclick={() => { terms.active = t.key; terms.shown = true; }}>
									{t.label}{#if t.ended !== null}<span class="ended">ended</span>{/if}
								</button>
								<button class="x" aria-label={`Close ${t.label}`} onclick={() => closeTerm(t.key)}>×</button>
							</li>
						{/each}
					</ul>
					<Button size="sm" variant="outline" onclick={() => startTerm('shell')} disabled={!desktop}>+ Shell</Button>
					<Button size="sm" variant="outline" onclick={() => startTerm('claude')} disabled={!desktop || !kinds.claude}>+ Claude Code</Button>
					{#if terms.sessions.length}
						<Button size="sm" variant="ghost" onclick={() => (terms.shown = !terms.shown)} aria-expanded={terms.shown}>{terms.shown ? 'Hide' : 'Show'} terminals</Button>
					{/if}
					{#if !desktop}<span class="nd-meta">Terminals need the desktop app.</span>
					{:else if !kinds.claude}<span class="nd-meta">Claude Code isn't on PATH.</span>{/if}
				</div>
				{#if terms.shown && activeTerm}
					<div class="termarea">
						{#key activeTerm.key}<TerminalView key={activeTerm.key} label={activeTerm.label} />{/key}
					</div>
				{/if}
			</section>
			{#if showOutput && active}
				<OutputPanel path={active.path} />
			{/if}
		</div>
		<p class="nd-meta msg" role="status" aria-live="polite">{#if error}<span class="err">{error}</span>{:else}{status}{/if}</p>
	{/if}
</div>

<Dialog bind:open={askOpen} title={ask?.kind === 'rename' ? 'Rename' : ask?.kind === 'folder' ? 'New folder' : 'New file'} size="sm">
	{#if ask}
		<form onsubmit={(e) => { e.preventDefault(); finishAsk(); }}>
			<Input label="Path in the project" bind:value={ask.value} placeholder="code/train.py" />
		</form>
	{/if}
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (askOpen = false)}>Cancel</Button>
		<Button onclick={finishAsk}>{ask?.kind === 'rename' ? 'Rename' : 'Make'}</Button>
	{/snippet}
</Dialog>

<Dialog bind:open={launchOpen} title="Launch" size={launchFor?.target ? 'md' : 'sm'}>
	{#if launchFor}
		<form onsubmit={(e) => { e.preventDefault(); doLaunch(); }}>
			{#if clusters.length}
				<Select label="Run on" bind:value={launchFor.target} options={[{ value: '', label: 'This machine' }, ...clusters.map((c) => ({ value: c.id, label: `${c.name} (Slurm)` }))]} />
			{/if}
			{#if launchFor.target}
				{@const c = clusters.find((x) => x.id === launchFor?.target)}
				<p class="nd-meta">Sends <code>{launchFor.path}</code>, a copy of <code>code/</code> and the changed files of <code>data/</code> to {c?.name}, makes an environment there with the <code>.venv</code>'s packages, and submits a job. Its mlflow runs and new files come back when it ends.</p>
				<div class="res">
					<Input label="Partition" bind:value={launchFor.res.partition} placeholder={c?.partition || 'default'} />
					<Input label="Time limit" bind:value={launchFor.res.time} placeholder="minutes or HH:MM:SS" />
					<Input label="CPUs" type="number" bind:value={launchFor.res.cpus} placeholder="1" />
					<Input label="Memory" bind:value={launchFor.res.mem} placeholder="8G" />
					<Input label="GPUs" type="number" bind:value={launchFor.res.gpus} placeholder="0" />
					<Input label="Nodes" type="number" bind:value={launchFor.res.nodes} placeholder="1" />
				</div>
				<label class="extra">
					<span class="nd-label">More sbatch options, one per line</span>
					<textarea bind:value={launchFor.res.extra} rows="2" spellcheck="false" placeholder="--qos=long"></textarea>
				</label>
			{:else}
				<p class="nd-meta">Runs <code>{launchFor.path}</code> as its own program in the project's <code>.venv</code>. mlflow runs it makes are kept with the command, a copy of <code>code/</code> and the package list, so you can run it again later.</p>
			{/if}
			<Input label="Arguments" bind:value={launchFor.args} placeholder="--seed 1 --rounds 20" error={launchErr} />
		</form>
	{/if}
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (launchOpen = false)}>Cancel</Button>
		<Button onclick={doLaunch}>{launchFor?.target ? 'Submit' : 'Launch'}</Button>
	{/snippet}
</Dialog>

<style>
	.content { padding: var(--nd-space-8) var(--nd-gutter) var(--nd-space-4); }
	.layout.with-out { grid-template-columns: minmax(12rem, 16rem) minmax(0, 1fr) minmax(16rem, 0.8fr); }
	.layout { display: grid; grid-template-columns: minmax(12rem, 18rem) minmax(0, 1fr); gap: var(--nd-space-4); height: calc(100vh - 15rem); min-height: 22rem; }
	.tree { display: flex; flex-direction: column; border: 1px solid var(--nd-line); min-height: 0; }
	.tools { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); padding: var(--nd-space-3); border-bottom: 1px solid var(--nd-line); }
	.scroll { overflow: auto; flex: 1; padding: var(--nd-space-2) 0; }
	.main { display: flex; flex-direction: column; min-width: 0; min-height: 0; }
	/* Open files wrap onto more rows: a sideways scrollbar covered the tabs. Past three rows they scroll down. */
	.tabs { display: flex; flex-wrap: wrap; max-height: 5.5rem; overflow-y: auto; scrollbar-gutter: stable; list-style: none; margin: 0; padding: 0; border-bottom: 1px solid var(--nd-line); flex: none; }
	.tab { display: flex; align-items: center; min-width: 0; max-width: 100%; border-right: 1px solid var(--nd-line); border-top: 2px solid transparent; border-bottom: 1px solid var(--nd-line); margin-bottom: -1px; }
	.tab.on { border-top-color: var(--nd-accent); }
	.tab button { background: none; border: 0; color: var(--nd-text-dim); cursor: pointer; font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); min-height: 28px; padding: 0 var(--nd-space-3); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
	.tab.on button { color: var(--nd-text); }
	.tab button:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: -2px; }
	.tab .x { padding: 0 var(--nd-space-2); min-width: 24px; flex: none; }
	.dot { color: var(--nd-warning, #f6bd6a); margin-left: 0.4rem; }
	.editor { flex: 1; min-height: 0; }
	.note { padding: var(--nd-space-5); border: 1px solid var(--nd-line); }
	.legacy { display: grid; gap: var(--nd-space-3); justify-items: start; }
	.legacy p { margin: 0; }
	.banner { display: flex; flex-wrap: wrap; gap: var(--nd-space-3); align-items: center; padding: var(--nd-space-3); border: 1px solid var(--nd-danger); margin: var(--nd-space-2) 0; }
	.termbar { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); align-items: center; border-top: 1px solid var(--nd-line); padding-top: var(--nd-space-2); }
	.termtabs { border-bottom: 0; }
	.ended { color: var(--nd-text-dim); margin-left: 0.4rem; font-size: var(--nd-text-xs); }
	.termarea { height: 40%; min-height: 10rem; border: 1px solid var(--nd-line); margin-top: var(--nd-space-2); }
	.filebar { display: flex; flex-wrap: wrap; gap: var(--nd-space-4); align-items: center; padding: var(--nd-space-2) 0; }
	.acts { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); justify-content: flex-end; margin-left: auto; }
	.fpath { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 16rem; }
	.with-out .fpath { display: none; }
	.lspnote { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; max-width: 24rem; }
	.empty { padding: var(--nd-space-6); border: 1px dashed var(--nd-line-strong, var(--nd-line)); }
	.msg { min-height: 1.5em; margin: var(--nd-space-2) 0 0; }
	.err { color: var(--nd-danger); }
	form { display: grid; gap: var(--nd-space-3); }
	.res { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--nd-space-3); }
	.extra { display: grid; gap: var(--nd-space-2); }
	.extra textarea { background: var(--nd-surface-1); color: var(--nd-text); border: 1px solid var(--nd-line-strong); font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); padding: var(--nd-space-2); resize: vertical; }
	.extra textarea:focus-visible { outline: 2px solid var(--nd-focus); outline-offset: 1px; }
</style>
