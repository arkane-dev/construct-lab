<!-- Paper: the LaTeX in paper/, an editor, and a PDF preview built by Tectonic. A build carries
     on past errors, so the preview shows as much as it can. Its errors and warnings jump to
     their line. -->
<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { SectionHeader, Panel, Button, Input, Select, Checkbox, Tag, Meter, Dialog } from '@cyberpunk-apps/neondeck';
	import { Editor } from '@cyberpunk-apps/editor';
	import { EditorView } from '@codemirror/view';
	import FileTree from '#lib/FileTree.svelte';
	import PdfView from '#lib/PdfView.svelte';
	import PaperFigures from '#lib/PaperFigures.svelte';
	import PaperEdit from '#lib/PaperEdit.svelte';
	import PaperDraft from '#lib/PaperDraft.svelte';
	import PaperTemplates, { type BuildOutcome } from '#lib/PaperTemplates.svelte';
	import type { EditMode } from '#lib/paper-ai.js';
	import { backend, workspace, inWails, type FileEntry } from '#lib';
	import type { PaperState, TexProblem, SetupProgress, SyncBox, CiteUse, SourceStatus } from '#lib/backend.js';
	import { library } from '#lib/library.js';
	import { citeCompletion } from '#lib/cite-complete.js';
	import { code, open, save, reload, close, find, isDirty, useProject, checkDisk, toUTF8 } from '#lib/code.svelte.js';
	import { paper, usePaperProject, isPaperFile, buildOnSave } from '#lib/paper.svelte.js';

	const project = $derived(workspace.project);
	$effect(() => {
		if (project) {
			useProject(project.path);
			usePaperProject(project.path);
			load();
		}
	});

	let st = $state<PaperState | null>(null);
	let error = $state('');
	let status = $state('');
	let onSave = $state(true);
	let selected = $state<FileEntry | null>(null);
	let version = $state(0);
	let editorView = $state<EditorView | null>(null);

	const mainKey = () => `rc.paperMain.${project?.path}`;

	async function load() {
		if (!project) return;
		const root = project.path;
		try {
			const s = await backend.paperState(root);
			if (project?.path !== root) return;
			st = s;
			const names = s.mains.map((m) => m.path);
			if (!names.includes(paper.main)) {
				const saved = localStorage.getItem(mainKey()) ?? '';
				paper.main = names.includes(saved) ? saved : (names[0] ?? '');
			}
			backend.paperSources(root).then((ss) => project?.path === root && (sources = ss)).catch(() => {});
			// Open the main file the first time, so there's something to write in.
			if (paper.main && !paper.active) await show(paper.main);
		} catch (e) {
			error = msg(e);
		}
	}

	onMount(() => {
		onSave = buildOnSave.get();
		const offSetup = backend.onPaperSetup((p) => (setup = p));
		const offBuild = backend.onPaperBuild((p) => {
			if (p.root === paper.root) paper.note = `Fetching ${p.note} (${p.n})`;
		});
		// Other programs change files too, Claude Code for one. Open tabs follow the disk, as in
		// the Code view.
		let n = 0;
		const look = async () => {
			if (document.hidden) return;
			const changed = await checkDisk().catch(() => false);
			if (changed || ++n % 3 === 0) version++;
		};
		const timer = setInterval(look, 2000);
		window.addEventListener('focus', look);
		return () => {
			offSetup();
			offBuild();
			clearInterval(timer);
			window.removeEventListener('focus', look);
		};
	});

	const msg = (e: unknown) => String((e as Error)?.message ?? e);

	// --- Setting up Tectonic ---
	let setup = $state<SetupProgress | null>(null);
	let settingUp = $state(false);
	async function setUp() {
		settingUp = true;
		error = '';
		setup = null;
		try {
			await backend.setUpTectonic();
			status = 'LaTeX is ready.';
		} catch (e) {
			error = msg(e);
		} finally {
			settingUp = false;
			setup = null;
			await load();
		}
	}
	const mb = (n: number) => (n / 1048576).toFixed(1);
	let settingUpBiber = $state(false);
	async function setUpBiber() {
		settingUpBiber = true;
		error = '';
		setup = null;
		try {
			await backend.setUpBiber();
			status = `biber is ready.${paper.main ? ' Build again to use it.' : ''}`;
		} catch (e) {
			error = msg(e);
		} finally {
			settingUpBiber = false;
			setup = null;
			await load();
		}
	}

	// --- A new paper, or a journal's template ---
	let form = $state({ template: 'article', title: '', author: '' });
	$effect(() => {
		if (project && !form.title) form.title = project.meta.name;
	});
	const template = $derived(st?.templates.find((t) => t.id === form.template));
	async function makePaper() {
		if (!project) return;
		error = '';
		try {
			st = await backend.newPaper(project.path, form.template, form.title, form.author, '');
			paper.main = 'paper/main.tex';
			await show(paper.main);
			version++;
			status = 'Made paper/main.tex and paper/refs.bib.';
			if (st.tectonic.ready) build();
		} catch (e) {
			error = msg(e);
		}
	}
	// --- Templates: several side by side, each with its own main file ---
	let templatesOpen = $state(false);
	let outcomes = $state<Record<string, BuildOutcome>>({});
	const label = (p: string) => p.replace(/^paper\//, '');
	async function added(main: string) {
		version++;
		pickMain(main);
		error = '';
		status = `Added ${label(main)}.`;
		await show(main).catch((e) => (error = msg(e)));
		if (st?.tectonic.ready) build();
	}
	async function showMain(main: string) {
		pickMain(main);
		templatesOpen = false;
		await show(main).catch((e) => (error = msg(e)));
	}
	// Save the paper's open files before something else rewrites them on disk.
	async function saveAll(): Promise<boolean> {
		for (const f of files) if (isDirty(f) && !(await save(f.path))) return false;
		return true;
	}
	async function shared(main: string) {
		for (const p of [main, 'paper/body.tex']) if (find(p)) await reload(p);
		version++;
		await load();
		if (paper.main !== main) pickMain(main);
		await show(main).catch(() => {});
		if (st?.tectonic.ready) build();
	}
	// Build every main file in turn, and say how each went.
	let buildingAll = $state(false);
	async function buildAll() {
		if (!project || !st || paper.building) return;
		const root = project.path;
		buildingAll = true;
		paper.building = true;
		error = '';
		try {
			if (!(await saveAll())) throw new Error('A paper file changed on disk since you opened it. Load theirs or keep yours first.');
			const lines: string[] = [];
			for (const m of st.mains) {
				paper.note = `Building ${label(m.path)}…`;
				try {
					const res = await backend.buildPaper(root, m.path);
					if (paper.root !== root) return;
					record(res);
					if (res.main === paper.main) paper.build = res;
					const e = outcomes[m.path].errors;
					lines.push(`${label(m.path)}: ${res.ok ? (e ? `${e} ${e === 1 ? 'error' : 'errors'}` : 'built') : 'no PDF'}`);
				} catch (err) {
					outcomes[m.path] = { ok: false, errors: 1, warnings: 0, message: msg(err) };
					lines.push(`${label(m.path)}: ${msg(err)}`);
				}
			}
			status = `Built all ${st.mains.length}. ${lines.join('. ')}.`;
		} catch (e) {
			error = msg(e);
		} finally {
			paper.building = false;
			buildingAll = false;
			paper.note = '';
		}
	}
	function record(res: import('#lib/backend.js').BuildResult) {
		outcomes[res.main] = { ok: res.ok, errors: res.problems.filter((p) => p.level === 'error').length, warnings: res.problems.filter((p) => p.level === 'warning').length };
		if (res.ok && st) st.mains = st.mains.map((m) => (m.path === res.main ? { ...m, pdf: res.pdf, mod: res.mod } : m));
	}

	// --- EPS figures: Tectonic can't read them, Ghostscript converts them ---
	let converting = $state(false);
	async function convertEPS() {
		if (!project || !paper.main) return;
		converting = true;
		error = '';
		try {
			if (!(await saveAll())) throw new Error('Save or discard your changes first.');
			const r = await backend.convertEPS(project.path, paper.main);
			for (const p of r.edited) if (find(p)) await reload(p);
			version++;
			status = `Converted ${r.converted.length ? r.converted.map(label).join(', ') : 'nothing new (the PDFs were there)'}, and ${r.edited.map(label).join(', ')} now ${r.edited.length === 1 ? 'includes' : 'include'} the PDF. Building again.`;
			build();
		} catch (e) {
			error = msg(e);
		} finally {
			converting = false;
		}
	}

	// --- Files and the editor ---
	const files = $derived(code.files.filter((f) => isPaperFile(f.path)));
	const active = $derived(find(paper.active));
	async function show(path: string) {
		await open(path);
		paper.active = path;
	}
	function openEntry(e: FileEntry) {
		show(e.path).catch((err) => (error = msg(err)));
	}
	function closeTab(path: string) {
		const f = find(path);
		if (f && isDirty(f) && confirmClose !== path) {
			confirmClose = path;
			return;
		}
		confirmClose = '';
		const i = files.findIndex((x) => x.path === path);
		close(path);
		if (paper.active === path) paper.active = files.filter((x) => x.path !== path)[Math.max(0, i - 1)]?.path ?? '';
	}
	let confirmClose = $state('');

	async function saveActive() {
		if (!active) return;
		const path = active.path;
		if (!(await save(path))) return;
		status = `Saved ${path}.`;
		if (onSave && st?.tectonic.ready && paper.main) build();
	}

	// --- Building ---
	let again = false;
	async function build() {
		if (!project || !paper.main) return;
		if (paper.building) {
			again = true; // one more when this one ends: the files changed during it
			return;
		}
		const root = project.path;
		paper.building = true;
		paper.note = 'Building…';
		error = '';
		try {
			// A build reads the disk, so save the paper's open files first.
			for (const f of files) if (isDirty(f) && !(await save(f.path))) throw new Error(`${f.path} changed on disk since you opened it. Load theirs or keep yours first.`);
			const res = await backend.buildPaper(root, paper.main);
			if (paper.root !== root) return;
			paper.build = res;
			record(res);
			const e = res.problems.filter((p) => p.level === 'error').length;
			status = res.ok
				? `Built in ${res.seconds.toFixed(1)} s${res.offline ? ', offline from the cache' : ''}${e ? `, with ${e} ${e === 1 ? 'error' : 'errors'}` : ''}.`
				: 'The build made no PDF. The problems below say why.';
			const added = res.cites?.added ?? [];
			if (added.length) status += ` Added ${list(added)} to ${name(res.cites.bib)} from the library.`;
			backend.paperSources(root).then((ss) => paper.root === root && (sources = ss)).catch(() => {});
			// The files may now load biblatex: the biber panel follows them.
			backend.paperState(root).then((s) => paper.root === root && st && ((st.usesBiber = s.usesBiber), (st.biber = s.biber))).catch(() => {});
		} catch (e) {
			error = msg(e);
		} finally {
			paper.building = false;
			paper.note = '';
			if (again) {
				again = false;
				build();
			}
		}
	}

	const mainInfo = $derived(st?.mains.find((m) => m.path === paper.main));
	const pdfUrl = $derived(mainInfo?.pdf ? backend.paperPdfUrl(mainInfo.pdf, mainInfo.mod) : '');
	const problems = $derived(paper.build?.main === paper.main ? paper.build.problems : []);
	const errors = $derived(problems.filter((p) => p.level === 'error'));
	// EPS figures get a notice of their own above the editor: a button in the problems list was missed.
	const eps = $derived(problems.filter((p) => p.message.startsWith("Tectonic can't read EPS")));
	const epsNames = $derived([...new Set(eps.map((p) => /: (.+?\.eps) /.exec(p.message)?.[1]).filter(Boolean))] as string[]);
	const canConvert = $derived(eps.some((p) => p.fix === 'eps'));
	const others = $derived(problems.filter((p) => p.level !== 'error'));
	const unknown = $derived(paper.build?.main === paper.main ? (paper.build.cites?.unknown ?? []) : []);
	const counts = $derived({
		error: problems.filter((p) => p.level === 'error').length,
		warning: problems.filter((p) => p.level === 'warning').length + unknown.length
	});
	let showOutput = $state(false);

	function pickMain(path: string) {
		paper.main = path;
		localStorage.setItem(mainKey(), path);
	}

	// --- Jumping to a problem's line ---
	let jumpTo = $state<{ path: string; line: number } | null>(null);
	async function jump(p: TexProblem) {
		if (!p.file) return;
		try {
			await show(p.file);
			jumpTo = { path: p.file, line: p.line };
		} catch (e) {
			error = msg(e);
		}
	}
	$effect(() => {
		const j = jumpTo;
		const v = editorView;
		if (!j || !v || active?.path !== j.path) return;
		jumpTo = null;
		tick().then(() => {
			const doc = v.state.doc;
			const ln = doc.line(Math.min(Math.max(1, j.line || 1), doc.lines));
			v.dispatch({ selection: { anchor: ln.from, head: ln.to }, effects: EditorView.scrollIntoView(ln.from, { y: 'center' }) });
			v.focus();
		});
	});

	// --- Citations: completion from the library, and fixing keys it doesn't know ---
	const citeExt = citeCompletion(async () => {
		const root = project?.path ?? '';
		const [papers, bib] = await Promise.all([library.list().catch(() => []), backend.bibKeys(root).catch(() => [])]);
		return { papers, bib, collection: project?.meta.id ?? '' };
	});
	// The selection, for AI edits.
	let sel = $state({ from: 0, to: 0, lines: '' });
	const selExt = EditorView.updateListener.of((u) => {
		if (!u.selectionSet && !u.docChanged) return;
		const r = u.state.selection.main;
		const a = u.state.doc.lineAt(r.from).number;
		const b = u.state.doc.lineAt(r.to).number;
		sel = { from: r.from, to: r.to, lines: a === b ? `line ${a}` : `lines ${a}–${b}` };
	});
	const isTex = $derived(!!active && /\.tex$/i.test(active.path));
	$effect(() => {
		void active?.path;
		sel = { from: 0, to: 0, lines: '' }; // another file: its editor starts with no selection
	});
	const extensions = $derived(isTex ? [citeExt, selExt] : []);

	// Swap an unknown key for a library one where it's cited, then save and build.
	async function useKey(u: CiteUse, key: string) {
		error = '';
		try {
			await show(u.file);
			const f = find(u.file);
			if (!f) return;
			const lines = f.text.split('\n');
			const line = lines[u.line - 1] ?? '';
			if (line.slice(u.col, u.col + u.key.length) !== u.key) {
				error = `Line ${u.line} of ${name(u.file)} has changed since the build. Build again first.`;
				return;
			}
			lines[u.line - 1] = line.slice(0, u.col) + key + line.slice(u.col + u.key.length);
			f.text = lines.join('\n');
			if (!(await save(f.path))) return;
			status = `Cited ${key} in place of ${u.key}.`;
			jumpTo = { path: u.file, line: u.line };
			if (st?.tectonic.ready) build();
		} catch (e) {
			error = msg(e);
		}
	}
	const list = (ks: string[]) => (ks.length > 3 ? `${ks.slice(0, 3).join(', ')} and ${ks.length - 3} more` : ks.join(', '));

	// --- Figures and tables from runs, and the Results draft ---
	let figuresOpen = $state(false);
	let sources = $state<SourceStatus[]>([]);
	const stale = $derived(sources.filter((s) => s.state === 'redone' || s.state === 'changed' || s.state === 'missing').length);
	// Put a snippet on the line after the cursor in the open .tex file, or on the clipboard.
	// Where inserted text goes: after the cursor's line, unless the cursor is outside the
	// document body (in the preamble, or after \end{document}). Then it goes at the body's end,
	// before the bibliography.
	function insertPoint(doc: string, head: number): { pos: number; moved: string } {
		const begin = doc.search(/\\begin\{document\}/);
		const end = doc.search(/\\end\{document\}/);
		if (begin < 0 || end < 0 || (head > begin && head < end)) return { pos: head, moved: '' };
		const body = doc.slice(begin, end);
		const bib = body.search(/^[ \t]*\\(printbibliography|bibliography\{|bibliographystyle\{|begin\{thebibliography\})/m);
		const stop = bib >= 0 ? begin + bib : end;
		// The end of the line before the stop, so the text lands on lines of its own.
		const pos = Math.max(begin, doc.lastIndexOf('\n', stop - 1) - 1);
		return { pos, moved: `at the end of the document${bib >= 0 ? ', before the bibliography' : ''}, since the cursor was outside its body` };
	}

	async function insertSnippet(snippet: string, what: string) {
		const v = editorView;
		if (active && /\.tex$/i.test(active.path) && v) {
			const at = insertPoint(v.state.doc.toString(), v.state.selection.main.head);
			const line = v.state.doc.lineAt(at.pos);
			const text = (line.text.trim() ? '\n' : '') + snippet.replace(/\n$/, '');
			v.dispatch({ changes: { from: line.to, insert: text }, selection: { anchor: line.to + text.length }, scrollIntoView: true });
			v.focus();
			status = `Inserted ${what.replace(/^paper\//, '')} in ${name(active.path)}${at.moved ? `, ${at.moved}` : ''}. Save to build.`;
		} else {
			await navigator.clipboard.writeText(snippet).catch(() => {});
			status = `Copied the LaTeX for ${what.replace(/^paper\//, '')}. Open a .tex file and paste it.`;
		}
		version++;
	}
	let writingResults = $state(false);
	async function writeResults() {
		if (!project) return;
		writingResults = true;
		error = '';
		try {
			const path = await backend.writeResultsLatex(project.path);
			const f = find(path);
			if (f && !isDirty(f)) await reload(path);
			version++;
			const used = code.files.some((x) => isPaperFile(x.path) && /\\input\{results(\.tex)?\}/.test(x.text));
			status = `Wrote ${path} from the recorded analyses.${used ? '' : ' Put \\input{results} where the Results go.'}`;
			await show(path);
		} catch (e) {
			error = msg(e);
		} finally {
			writingResults = false;
		}
	}

	// --- AI help: edit a selection, or draft a section ---
	let edit = $state<{ path: string; from: number; to: number; passage: string; mode: EditMode; ask: string; where: string } | null>(null);
	let askText = $state('');
	let draftOpen = $state(false);
	const canEdit = $derived(isTex && sel.to - sel.from >= 20 && !!editorView);
	function startEdit(mode: EditMode) {
		const v = editorView;
		if (!v || !active || !canEdit) return;
		if (mode === 'ask' && !askText.trim()) return;
		const r = v.state.selection.main;
		edit = { path: active.path, from: r.from, to: r.to, passage: v.state.sliceDoc(r.from, r.to), mode, ask: askText.trim(), where: `${name(active.path)}, ${sel.lines}` };
	}
	// Put the accepted edit where the passage is now: the file may have changed meanwhile.
	function acceptEdit(text: string) {
		const e = edit;
		const v = editorView;
		if (!e || !v) return;
		if (active?.path !== e.path) {
			error = `Open ${name(e.path)} to apply the edit.`;
			return;
		}
		const doc = v.state.doc.toString();
		let from = e.from;
		if (doc.slice(e.from, e.to) !== e.passage) {
			from = doc.indexOf(e.passage);
			if (from < 0 || doc.indexOf(e.passage, from + 1) >= 0) {
				error = 'The passage changed while the edit was written, so it was left alone.';
				return;
			}
		}
		v.dispatch({ changes: { from, to: from + e.passage.length, insert: text }, selection: { anchor: from, head: from + text.length }, scrollIntoView: true });
		v.focus();
		edit = null;
		status = `Applied the edit to ${e.where}. Ctrl+Z undoes it.`;
	}

	// --- SyncTeX: from the cursor's line to the PDF, and from a double-click back ---
	let marks = $state<{ boxes: SyncBox[] } | null>(null);
	const syncable = $derived(!!active && /\.(tex|ltx|sty|cls)$/i.test(active.path) && !!mainInfo?.pdf);
	async function showInPdf() {
		if (!project || !active || !editorView) return;
		const line = editorView.state.doc.lineAt(editorView.state.selection.main.head).number;
		error = '';
		try {
			const boxes = await backend.syncToPDF(project.path, paper.main, active.path, line);
			if (!boxes.length) status = `Line ${line} of ${name(active.path)} isn't in the PDF. Build first if you've added it.`;
			else {
				marks = { boxes };
				status = `Line ${line} is on page ${boxes[0].page}.`;
			}
		} catch (e) {
			error = msg(e);
		}
	}
	async function fromPdf(page: number, x: number, y: number) {
		if (!project || !paper.main) return;
		error = '';
		try {
			const spot = await backend.syncToSource(project.path, paper.main, page, x, y);
			await show(spot.file);
			jumpTo = { path: spot.file, line: spot.line };
			status = `Page ${page} comes from ${spot.file.replace(/^paper\//, '')}, line ${spot.line}.`;
		} catch (e) {
			error = msg(e);
		}
	}
	function editorKeys(e: KeyboardEvent) {
		// Ctrl+Alt+J: show the cursor's line in the PDF, as in LaTeX Workshop.
		if ((e.ctrlKey || e.metaKey) && e.altKey && e.key.toLowerCase() === 'j' && syncable) {
			e.preventDefault();
			showInPdf();
		}
	}

	const name = (p: string) => p.split('/').pop() ?? p;
	const where = (p: TexProblem) => (p.file ? `${p.file.replace(/^paper\//, '')}${p.line ? `:${p.line}` : ''}` : '');
	const tone = (l: string) => (l === 'error' ? 'danger' : l === 'warning' ? 'warning' : 'info');

	function keys(e: KeyboardEvent) {
		if ((e.ctrlKey || e.metaKey) && e.key === 's' && !(e.target as HTMLElement)?.closest?.('.cm-editor')) {
			e.preventDefault();
			saveActive();
		}
	}

	// The tabs wrap and scroll down past three rows: keep the active one in sight.
	$effect(() => {
		void paper.active;
		void files.length;
		tick().then(() => document.querySelector('ul.tabs[aria-label="Open paper files"] .tab.on')?.scrollIntoView({ block: 'nearest', inline: 'nearest' }));
	});
</script>

<svelte:window onkeydown={keys} />

{#snippet templates()}
	{#if project && st}
		<PaperTemplates
			root={project.path}
			title={form.title || project.meta.name}
			{st}
			current={paper.main}
			building={paper.building}
			{outcomes}
			onstate={(s) => (st = s)}
			onadded={added}
			onpick={showMain}
			onbuildall={buildAll}
			onshared={shared}
			beforeshare={saveAll}
		/>
	{/if}
{/snippet}

<div class="content">
	<SectionHeader index="01" zh="论文" title="Paper" meta={project ? (paper.main || 'no paper yet') : 'no project open'} />
	{#if !project}
		<p class="nd-meta">Open a project to write its paper.</p>
	{:else if st}
		{#if !st.tectonic.ready || !st.tectonic.warmed}
			<Panel title="Set up LaTeX" index="01" glow>
				<div class="setup">
					{#if st.tectonic.ready}
						<p>Tectonic is here. Its first build fetches the LaTeX packages most papers use and keeps them, so later builds work offline. This happens once.</p>
					{:else if st.tectonic.canFetch}
						<p>Papers are built with <a href="https://tectonic-typesetting.github.io" onclick={(e) => { e.preventDefault(); backend.openURL('https://tectonic-typesetting.github.io'); }}>Tectonic</a>, a self-contained LaTeX engine. The app fetches Tectonic {inWails ? '' : '(about 10 MB) '}and checks it against its published SHA-256. Its first build then fetches the packages most papers use and keeps them, so later builds work offline.</p>
					{:else}
						<p>There's no Tectonic release for this computer. Install <code>tectonic</code> from its website, then restart the app.</p>
					{/if}
					{#if settingUp}
						{#if setup?.stage === 'download' && setup.total > 0}
							<Meter value={(setup.done / setup.total) * 100} label="Downloading Tectonic" meta={`${mb(setup.done)} / ${mb(setup.total)} MB`} />
						{:else}
							<p class="nd-meta" role="status">{setup?.stage === 'warm' ? `Fetching packages: ${setup.note} (${setup.done})` : 'Starting…'}</p>
						{/if}
					{:else if st.tectonic.ready || st.tectonic.canFetch}
						<div><Button onclick={setUp} disabled={!inWails}>{st.tectonic.ready ? 'Fetch the packages' : 'Set up LaTeX'}</Button></div>
					{/if}
				</div>
			</Panel>
		{/if}

		{#if st.usesBiber && !st.biber.ready && st.tectonic.ready}
			<Panel title="Set up biber" index="02" glow>
				<div class="setup">
					<p>This paper uses biblatex, which sorts its references with biber. Tectonic's biblatex needs biber {st.biber.version} exactly. {st.biber.canFetch ? `The app fetches it from SourceForge (about 25 MB, or 90 MB on macOS) and checks it against a pinned SHA-256.` : `There's no biber ${st.biber.version} build for this computer. Install it yourself, or switch the paper to natbib and BibTeX.`}</p>
					{#if settingUpBiber}
						{#if setup?.stage === 'biber' && setup.total > 0}
							<Meter value={(setup.done / setup.total) * 100} label="Downloading biber" meta={`${mb(setup.done)} / ${mb(setup.total)} MB`} />
						{:else}
							<p class="nd-meta" role="status">Starting…</p>
						{/if}
					{:else if st.biber.canFetch}
						<div><Button onclick={setUpBiber} disabled={!inWails}>Set up biber</Button></div>
					{/if}
				</div>
			</Panel>
		{/if}

		{#if !st.mains.length}
			<div class="start">
				<Panel title="New paper" index="02">
					<form class="form" onsubmit={(e) => { e.preventDefault(); makePaper(); }}>
						<Select label="Template" bind:value={form.template} options={st.templates.map((t) => ({ value: t.id, label: t.name }))} hint={template?.note} />
						<Input label="Title" bind:value={form.title} />
						<Input label="Authors" bind:value={form.author} placeholder="A. Author and B. Author" />
						<div><Button type="submit" disabled={!inWails}>Make the paper</Button></div>
						<p class="nd-meta">Writes <code>paper/main.tex</code> with the usual sections, and <code>paper/refs.bib</code> for references.</p>
					</form>
				</Panel>
				<Panel title="A journal's template" index="03">
					{@render templates()}
				</Panel>
			</div>
		{:else}
			<div class="toolbar">
				{#if st.mains.length > 1}
					<div class="main-pick"><Select label="Build" value={paper.main} options={st.mains.map((m) => ({ value: m.path, label: label(m.path) }))} onchange={(e) => showMain((e.currentTarget as HTMLSelectElement).value)} /></div>
				{/if}
				<Button onclick={build} disabled={!st.tectonic.ready || paper.building || !inWails}>{paper.building && !buildingAll ? 'Building…' : 'Build'}</Button>
				{#if st.mains.length > 1}
					<Button variant="outline" onclick={buildAll} disabled={!st.tectonic.ready || paper.building || !inWails}>{buildingAll ? 'Building all…' : `Build all ${st.mains.length}`}</Button>
				{/if}
				<Button variant="outline" onclick={() => (templatesOpen = true)}>Templates{st.mains.length > 1 ? ` (${st.mains.length})` : ''}</Button>
				<Checkbox label="Build on save" bind:checked={onSave} onchange={() => buildOnSave.set(onSave)} />
				<Button variant="outline" onclick={() => (figuresOpen = true)}>Figures and tables{stale ? ` (${stale} out of date)` : ''}</Button>
				<Button variant="outline" onclick={() => (draftOpen = true)}>Draft a section</Button>
				<Button variant="outline" onclick={writeResults} disabled={writingResults || !inWails} title="Writes paper/results.tex from the recorded analyses, the same as the Markdown draft">Write the Results</Button>
				<span class="nd-meta note" role="status" aria-live="polite">{paper.building ? paper.note : ''}</span>
			</div>

			{#if eps.length}
				<div class={['epsnote', paper.build?.ok ? 'warn' : 'bad']} role="alert">
					<p>
						<strong>{paper.build?.ok ? 'Figures missing from the PDF.' : 'No PDF: an EPS figure stopped the build.'}</strong>
						{epsNames.length ? epsNames.join(', ') : 'An EPS figure'} {epsNames.length > 1 ? 'are' : 'is'} EPS, which Tectonic can't read.
						{canConvert ? (epsNames.length > 1 ? 'Convert writes a PDF beside each one and changes the \\includegraphics to use it. The EPS files stay.' : 'Convert writes a PDF beside it and changes the \\includegraphics to use it. The EPS file stays.') : 'Install Ghostscript and the app can convert it, or save it as PDF yourself and include the .pdf.'}
					</p>
					{#if canConvert}
						<Button onclick={convertEPS} disabled={converting || paper.building || !inWails}>{converting ? 'Converting…' : `Convert ${epsNames.length > 1 ? `${epsNames.length} figures` : 'the figure'} to PDF`}</Button>
					{/if}
				</div>
			{/if}
			<div class="layout">
				<nav class="tree" aria-label="Paper files">
					<div class="scroll">
						<FileTree root={project.path} dir="paper" selected={selected?.path ?? ''} {version} onselect={(e) => (selected = e)} onopen={openEntry} />
					</div>
				</nav>

				<section class="main" aria-label="Editor">
					{#if files.length}
						<ul class="tabs" aria-label="Open paper files">
							{#each files as f (f.path)}
								<li class="tab" class:on={f.path === paper.active}>
									<button aria-current={f.path === paper.active ? 'true' : undefined} title={f.path} onclick={() => (paper.active = f.path)}>
										{name(f.path)}{#if isDirty(f)}<span class="dot" aria-label="unsaved">●</span>{/if}
									</button>
									<button class="x" aria-label={confirmClose === f.path ? `Close ${name(f.path)} without saving` : `Close ${name(f.path)}`} onclick={() => closeTab(f.path)}>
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
									<Button size="sm" variant="danger" onclick={() => save(active.path, true)}>Keep mine</Button>
								{/if}
							</div>
						{/if}
						<div class="editor" onkeydowncapture={editorKeys}>
							{#if active.binary && active.encoding}
								<div class="pad legacy">
									<p>{active.path} is in an older encoding, Windows-1252, not UTF-8. The editor and LaTeX need UTF-8. Converting keeps the text and changes only how characters such as curly quotes are stored.</p>
									<Button onclick={() => toUTF8(active.path).then(() => (status = `Converted ${active.path} to UTF-8.`)).catch((e) => (error = msg(e)))} disabled={!inWails}>Convert to UTF-8</Button>
								</div>
							{:else if active.binary}
								<p class="nd-meta pad">{active.path} isn't text ({active.size.toLocaleString()} bytes).</p>
							{:else if active.tooBig}
								<p class="nd-meta pad">{active.path} is too big to edit here.</p>
							{:else}
								{#key active.path}
									<Editor bind:value={active.text} bind:view={editorView} filename={active.path} label={active.path} onsave={saveActive} {extensions} />
								{/key}
							{/if}
						</div>
						<div class="filebar">
							<span class="nd-meta fpath" title={active.path}>{active.path}</span>
							{#if isDirty(active)}<Tag tone="warning">unsaved</Tag>{:else}<Tag tone="success">saved</Tag>{/if}
							{#if syncable}<Button size="sm" variant="outline" onclick={showInPdf} title="Ctrl+Alt+J. Double-click the PDF to come back.">Show in PDF</Button>{/if}
							<Button size="sm" onclick={saveActive} disabled={!isDirty(active)}>Save</Button>
						</div>
						{#if canEdit && !edit}
							<form class="airow" aria-label="AI edit of the selection" onsubmit={(e) => { e.preventDefault(); startEdit('ask'); }}>
								<span class="nd-meta">Selection, {sel.lines}:</span>
								<Button size="sm" variant="outline" onclick={() => startEdit('rewrite')}>Rewrite</Button>
								<Button size="sm" variant="outline" onclick={() => startEdit('shorten')}>Shorten</Button>
								<Button size="sm" variant="outline" onclick={() => startEdit('expand')}>Expand</Button>
								<input class="askin" bind:value={askText} placeholder="or ask: make it more formal" aria-label="Ask for an edit" />
								<Button size="sm" type="submit" disabled={!askText.trim()}>Ask</Button>
							</form>
						{/if}
						{#if edit}
							<PaperEdit passage={edit.passage} mode={edit.mode} ask={edit.ask} where={edit.where} tex={/\.tex$/i.test(edit.path)} onaccept={acceptEdit} onclose={() => (edit = null)} />
						{/if}
					{:else}
						<p class="nd-meta pad empty">Pick a file on the left. Ctrl+S saves{onSave ? ' and builds' : ''}.</p>
					{/if}

					<div class="problems">
						<div class="phead">
							<h2 class="nd-label">Problems</h2>
							{#if paper.build?.main === paper.main}
								<span class="nd-meta">{counts.error} {counts.error === 1 ? 'error' : 'errors'}, {counts.warning} {counts.warning === 1 ? 'warning' : 'warnings'}</span>
								<Button size="sm" variant="ghost" onclick={() => (showOutput = !showOutput)} aria-expanded={showOutput}>{showOutput ? 'Hide' : 'Show'} Tectonic's output</Button>
							{/if}
						</div>
						{#if showOutput && paper.build}
							<pre class="output">{paper.build.output}</pre>
						{/if}
						{#if !paper.build || paper.build.main !== paper.main}
							<p class="nd-meta">Build to see errors and warnings.</p>
						{:else if !problems.length && !unknown.length}
							<p class="nd-meta">None.</p>
						{:else}
							<ul class="plist">
								{#each errors as p, i (i)}
									<li>
										<Tag tone={tone(p.level)}>{p.level}</Tag>
										{#if p.file}
											<button class="link" onclick={() => jump(p)}><span class="vh">Go to </span>{where(p)}</button>
										{/if}
										<span class="pmsg">{p.message}</span>
										{#if p.fix === 'eps'}
											<Button size="sm" variant="outline" onclick={convertEPS} disabled={converting || paper.building || !inWails}>{converting ? 'Converting…' : 'Convert to PDF'}</Button>
										{/if}
									</li>
								{/each}
								{#each unknown as u, i (i)}
									<li>
										<Tag tone="warning">warning</Tag>
										<button class="link" onclick={() => jump({ level: 'warning', file: u.file, line: u.line, message: '' })}><span class="vh">Go to </span>{where({ level: 'warning', file: u.file, line: u.line, message: '' })}</button>
										<span class="pmsg">
											<code>{u.key}</code> isn't in {name(paper.build.cites.bib || 'refs.bib')}{paper.build.cites.library ? ' or the library.' : ". The library wasn't running, so it wasn't checked."}
										</span>
										{#if u.suggest.length}
											<span class="suggest">
												{#each u.suggest as s (s.key)}
													<Button size="sm" variant="outline" onclick={() => useKey(u, s.key)} title={s.title}>Use <span class="key">{s.key}</span></Button>
												{/each}
											</span>
										{/if}
									</li>
								{/each}
								{#each others as p, i (i)}
									<li>
										<Tag tone={tone(p.level)}>{p.level}</Tag>
										{#if p.file}
											<button class="link" onclick={() => jump(p)}><span class="vh">Go to </span>{where(p)}</button>
										{/if}
										<span class="pmsg">{p.message}</span>
										{#if p.fix === 'eps'}
											<Button size="sm" variant="outline" onclick={convertEPS} disabled={converting || paper.building || !inWails}>{converting ? 'Converting…' : 'Convert to PDF'}</Button>
										{/if}
									</li>
								{/each}
							</ul>
						{/if}
					</div>
				</section>

				<section class="preview" aria-label="PDF preview">
					{#if pdfUrl}
						<PdfView url={pdfUrl} label={`${name(paper.main)} as a PDF. Double-click a place to open its line.`} {marks} onpick={fromPdf} />
					{:else}
						<p class="nd-meta pad empty">{!st.tectonic.ready ? 'Set up LaTeX to build the PDF.' : eps.length && !paper.build?.ok ? 'No PDF yet: convert the EPS figures above, then it builds.' : 'Build to see the PDF.'}</p>
					{/if}
				</section>
			</div>
		{/if}
		{#if project && st.mains.length}
			<Dialog bind:open={templatesOpen} title="Templates" size="lg">
				{@render templates()}
			</Dialog>
		{/if}
		{#if project}
			<PaperFigures root={project.path} bind:open={figuresOpen} bind:sources oninsert={insertSnippet} />
			<PaperDraft root={project.path} collection={project.meta.id} bind:open={draftOpen} oninsert={insertSnippet} />
		{/if}
		<p class="nd-meta msg" role="status" aria-live="polite">{#if error}<span class="err">{error}</span>{:else}{status}{/if}</p>
	{/if}
</div>

<style>
	.content { padding: var(--nd-space-8) var(--nd-gutter) var(--nd-space-4); display: grid; gap: var(--nd-space-4); }
	.setup, .form { display: grid; gap: var(--nd-space-3); }
	.setup p, .form p { margin: 0; }
	.start { display: grid; grid-template-columns: repeat(auto-fit, minmax(20rem, 1fr)); gap: var(--nd-space-4); align-items: start; }
	.toolbar { display: flex; flex-wrap: wrap; gap: var(--nd-space-4); align-items: end; }
	.main-pick { min-width: 12rem; }
	.note { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 28rem; }
	.layout { display: grid; grid-template-columns: minmax(10rem, 14rem) minmax(0, 1fr) minmax(0, 1fr); gap: var(--nd-space-4); height: calc(100vh - 17rem); min-height: 24rem; }
	.tree { border: 1px solid var(--nd-line); min-height: 0; display: flex; flex-direction: column; }
	.scroll { overflow: auto; flex: 1; padding: var(--nd-space-2) 0; }
	.main { display: flex; flex-direction: column; min-width: 0; min-height: 0; }
	.editor { flex: 1; min-height: 8rem; }
	.preview { min-width: 0; min-height: 0; display: flex; flex-direction: column; }
	/* Open files wrap onto more rows: a sideways scrollbar covered the tabs. Past three rows they scroll down. */
	.tabs { display: flex; flex-wrap: wrap; max-height: 5.5rem; overflow-y: auto; scrollbar-gutter: stable; list-style: none; margin: 0; padding: 0; border-bottom: 1px solid var(--nd-line); flex: none; }
	.tab { display: flex; align-items: center; min-width: 0; max-width: 100%; border-right: 1px solid var(--nd-line); border-top: 2px solid transparent; border-bottom: 1px solid var(--nd-line); margin-bottom: -1px; }
	.tab.on { border-top-color: var(--nd-accent); }
	.tab button { background: none; border: 0; color: var(--nd-text-dim); cursor: pointer; font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); min-height: 28px; padding: 0 var(--nd-space-3); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
	.tab.on button { color: var(--nd-text); }
	.tab button:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: -2px; }
	.tab .x { padding: 0 var(--nd-space-2); min-width: 24px; flex: none; }
	.dot { color: var(--nd-warning, #f6bd6a); margin-left: 0.4rem; }
	.legacy { display: grid; gap: var(--nd-space-3); justify-items: start; }
	.legacy p { margin: 0; }
	.epsnote { display: flex; flex-wrap: wrap; gap: var(--nd-space-3); align-items: center; padding: var(--nd-space-3) var(--nd-space-4); border: 1px solid var(--nd-line); border-left-width: 4px; }
	.epsnote.bad { border-left-color: var(--nd-danger); }
	.epsnote.warn { border-left-color: var(--nd-warning, #f6bd6a); }
	.epsnote p { margin: 0; flex: 1; min-width: 20rem; }
	.banner { display: flex; flex-wrap: wrap; gap: var(--nd-space-3); align-items: center; padding: var(--nd-space-3); border: 1px solid var(--nd-danger); margin: var(--nd-space-2) 0; }
	.filebar { display: flex; gap: var(--nd-space-3); align-items: center; padding: var(--nd-space-2) 0; }
	.airow { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); align-items: center; padding-bottom: var(--nd-space-2); }
	.askin { flex: 1; min-width: 10rem; background: var(--nd-surface-1); border: 1px solid var(--nd-line); color: var(--nd-text); font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); min-height: 28px; padding: 0 var(--nd-space-2); }
	.askin:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: 1px; }
	.fpath { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-right: auto; }
	.pad { padding: var(--nd-space-5); }
	.empty { border: 1px dashed var(--nd-line-strong, var(--nd-line)); margin: 0; }
	.problems { border-top: 1px solid var(--nd-line); padding-top: var(--nd-space-2); max-height: 34%; overflow: auto; flex: none; }
	.phead { display: flex; flex-wrap: wrap; gap: var(--nd-space-3); align-items: center; }
	.phead h2 { margin: 0; font-size: var(--nd-text-sm); }
	.plist { list-style: none; margin: var(--nd-space-2) 0 0; padding: 0; display: grid; gap: var(--nd-space-2); }
	.plist li { display: flex; gap: var(--nd-space-2); align-items: baseline; flex-wrap: wrap; font-size: var(--nd-text-sm); }
	.pmsg { min-width: 0; overflow-wrap: anywhere; }
	.suggest { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); }
	.key { text-transform: none; letter-spacing: 0; }
	.link { background: none; border: 0; padding: 0; color: var(--nd-accent); font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); cursor: pointer; text-decoration: underline; min-height: 24px; }
	.link:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: 2px; }
	.output { max-height: 12rem; overflow: auto; font-size: var(--nd-text-xs); background: var(--nd-surface-1); padding: var(--nd-space-2); white-space: pre-wrap; margin: var(--nd-space-2) 0; }
	.vh { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
	.msg { min-height: 1.5em; margin: 0; }
	.err { color: var(--nd-danger); }
	code { font-family: var(--nd-font-mono); }
</style>
