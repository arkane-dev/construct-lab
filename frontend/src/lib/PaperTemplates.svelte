<!-- The paper's templates. A paper can have several, one per journal or version, each in its
     own folder of paper/ with its own main file. Text kept once in paper/body.tex is shared by
     all of them, so they stay in step. This lists them, adds one (a journal's zip or folder, or
     a built-in template), moves a paper onto the shared text, and builds them all. -->
<script lang="ts">
	import { Button, Input, Select, Tag } from '@cyberpunk-apps/neondeck';
	import { backend, inWails } from '#lib';
	import type { PaperState, PaperMain } from '#lib/backend.js';

	export interface BuildOutcome {
		ok: boolean;
		errors: number;
		warnings: number;
		message?: string;
	}
	interface Props {
		root: string;
		title: string; // for a built-in template's \title
		st: PaperState;
		current: string; // the main file the page shows
		building: boolean;
		outcomes: Record<string, BuildOutcome>; // the last build of each main file
		onstate: (st: PaperState) => void;
		onadded: (main: string) => void; // show this main file and build it
		onpick: (main: string) => void;
		onbuildall: () => void;
		onshared: (main: string) => void; // main and paper/body.tex changed on disk
		beforeshare: (main: string) => Promise<boolean>; // save the open files first
	}
	let { root, title, st, current, building, outcomes, onstate, onadded, onpick, onbuildall, onshared, beforeshare }: Props = $props();

	const msg = (e: unknown) => String((e as Error)?.message ?? e);
	const label = (m: PaperMain) => m.path.replace(/^paper\//, '');
	// A folder name from a zip or folder: "sn-article-template.zip" → "sn-article-template".
	const slug = (p: string) =>
		(p.split(/[\\/]/).pop() ?? '')
			.replace(/\.zip$/i, '')
			.toLowerCase()
			.replace(/[^a-z0-9_-]+/g, '-')
			.replace(/^-+|-+$/g, '')
			.slice(0, 40) || 'template';
	const folders = $derived(new Set(st.mains.map((m) => m.folder)));
	// A folder that isn't taken: springer, springer-2, …
	function free(base: string) {
		let name = base;
		for (let i = 2; folders.has(name); i++) name = `${base}-${i}`;
		return name;
	}

	// The outcome of the last thing done here, shown until the next.
	let result = $state<{ ok: boolean; text: string; files?: string[] } | null>(null);
	let busy = $state(false);

	// --- A journal's template: pick it, name its folder, import ---
	let pending = $state<{ src: string; kind: 'zip' | 'folder' } | null>(null);
	let folder = $state('');
	async function pick(kind: 'zip' | 'folder') {
		result = null;
		try {
			const src = kind === 'zip' ? (await backend.pickFiles('Import a journal template', 'Zip files', '*.zip'))[0] : await backend.pickFolder('Import a journal template');
			if (!src) return;
			pending = { src, kind };
			// The first template can go at the top of paper/. Later ones get a folder each.
			folder = st.mains.length ? free(slug(src)) : '';
		} catch (e) {
			result = { ok: false, text: msg(e) };
		}
	}
	async function importIt() {
		if (!pending) return;
		busy = true;
		result = null;
		const src = pending.src;
		const into = folder.trim();
		try {
			const imp = await backend.importPaperTemplate(root, src, into);
			onstate(imp.state);
			pending = null;
			const where = into ? `paper/${into}/` : 'paper/';
			const mains = imp.state.mains.filter((m) => m.folder === into);
			const fresh = mains.find((m) => imp.files.includes(m.path)) ?? mains[0];
			if (!imp.files.length) {
				result = { ok: true, text: `Nothing new: those files are already in ${where}.` };
			} else if (!fresh) {
				result = { ok: false, text: `Imported ${imp.files.length} ${imp.files.length === 1 ? 'file' : 'files'} into ${where}, but none of them starts a document (a .tex file with \\documentclass at the top of the folder). Open them to see how the template is meant to start.`, files: imp.files };
			} else {
				const conv = imp.converted.length ? ` ${imp.converted.map((f) => f.replace(/^paper\//, '')).join(', ')} ${imp.converted.length === 1 ? 'was' : 'were'} in an older encoding (Windows-1252) and ${imp.converted.length === 1 ? 'is' : 'are'} now UTF-8.` : '';
				result = { ok: true, text: `Imported ${imp.files.length} ${imp.files.length === 1 ? 'file' : 'files'} into ${where}. Its main file is ${label(fresh)}. It's selected and building now.${conv}`, files: imp.files };
				onadded(fresh.path);
			}
		} catch (e) {
			result = { ok: false, text: `The import failed: ${msg(e)}` };
		} finally {
			busy = false;
		}
	}

	// --- A built-in template ---
	let builtin = $state('article');
	let builtinFolder = $state('');
	$effect(() => {
		if (!builtinFolder) builtinFolder = free(builtin === 'article' ? 'article' : builtin);
	});
	async function make() {
		busy = true;
		result = null;
		const into = builtinFolder.trim();
		try {
			const s = await backend.newPaper(root, builtin, title, '', into);
			onstate(s);
			const main = into ? `paper/${into}/main.tex` : 'paper/main.tex';
			result = { ok: true, text: `Made ${main.replace(/^paper\//, '')} from the ${st.templates.find((t) => t.id === builtin)?.name ?? builtin} template. It's selected and building now.` };
			builtinFolder = '';
			onadded(main);
		} catch (e) {
			result = { ok: false, text: msg(e) };
		} finally {
			busy = false;
		}
	}

	// --- The shared text ---
	const hasBody = $derived(st.mains.some((m) => m.shared));
	async function share(m: PaperMain) {
		busy = true;
		result = null;
		try {
			if (!(await beforeshare(m.path))) {
				result = { ok: false, text: `Save or discard the changes to ${label(m)} first.` };
				return;
			}
			const r = await backend.shareBody(root, m.path);
			result = {
				ok: true,
				text: r.moved
					? `Moved the body of ${label(m)} (${r.lines} lines) into body.tex. ${label(m)} now has \\input{body} there. Use the shared text in your other templates too.`
					: `${label(m)} now uses body.tex. Its own body (${r.lines} lines, the template's sample text) was replaced. Its front matter and bibliography style are as they were.`
			};
			if (r.otherBib.length) result.text += ` It still takes references from ${r.otherBib.join(' and ')}. Change its \\bibliography{…} to refs to use the shared refs.bib.`;
			onshared(m.path);
		} catch (e) {
			result = { ok: false, text: msg(e) };
		} finally {
			busy = false;
		}
	}
	const outcome = (m: PaperMain) => outcomes[m.path];
</script>

<div class="wrap">
	{#if st.mains.length}
		<section aria-labelledby="tpl-list">
			<div class="head">
				<h3 id="tpl-list" class="nd-label">In this paper</h3>
				{#if st.mains.length > 1}
					<Button size="sm" onclick={onbuildall} disabled={building || !st.tectonic.ready || !inWails}>{building ? 'Building…' : `Build all ${st.mains.length}`}</Button>
				{/if}
			</div>
			<ul class="mains">
				{#each st.mains as m (m.path)}
					{@const o = outcome(m)}
					<li class:on={m.path === current}>
						<span class="name">{label(m)}</span>
						{#if m.path === current}<Tag tone="info">shown</Tag>{/if}
						{#if m.shared}<Tag tone="success">shared text</Tag>{/if}
						{#if o}
							{#if !o.ok}<Tag tone="danger">no PDF</Tag>
							{:else if o.errors}<Tag tone="danger">{o.errors} {o.errors === 1 ? 'error' : 'errors'}</Tag>
							{:else}<Tag tone="success">built</Tag>{/if}
						{:else if m.pdf}
							<span class="nd-meta">built before</span>
						{/if}
						<span class="acts">
							{#if m.path !== current}<Button size="sm" variant="outline" onclick={() => onpick(m.path)}>Show</Button>{/if}
							{#if !m.shared}
								<Button size="sm" variant="outline" disabled={busy || !inWails} onclick={() => share(m)} title={hasBody ? 'Replace its body with \\input{body}' : 'Move its body into paper/body.tex'}>{hasBody ? 'Use the shared text' : 'Share its text'}</Button>
							{/if}
						</span>
					</li>
				{/each}
			</ul>
			<p class="nd-meta">
				{#if hasBody}
					The text is in <code>paper/body.tex</code>. Each main file keeps its own title block and bibliography style, and pulls the text in with <code>\input{'{body}'}</code>. Figures and <code>refs.bib</code> at the top of <code>paper/</code> are found from every folder.
				{:else}
					To keep several templates in step, share the text: the body goes into <code>paper/body.tex</code> once, and each main file pulls it in. Title blocks and bibliography styles stay per template.
				{/if}
			</p>
		</section>
	{/if}

	<section aria-labelledby="tpl-add">
		<h3 id="tpl-add" class="nd-label">{st.mains.length ? 'Add a template' : "A journal's template"}</h3>
		<p>Most journals offer a LaTeX template as a zip. Import it as it comes. {st.mains.length ? 'It gets a folder of its own, so it clashes with nothing.' : ''} Nothing is overwritten.</p>
		{#if pending}
			<form class="confirm" onsubmit={(e) => { e.preventDefault(); importIt(); }}>
				<p class="nd-meta">From <code>{pending.src}</code></p>
				<Input label="Folder in paper/" bind:value={folder} hint={folder.trim() ? `Its files go into paper/${folder.trim()}/.` : 'Empty: its files go at the top of paper/.'} />
				<div class="row">
					<Button type="submit" disabled={busy}>{busy ? 'Importing…' : 'Import'}</Button>
					<Button variant="ghost" onclick={() => (pending = null)} disabled={busy}>Cancel</Button>
				</div>
			</form>
		{:else}
			<div class="row">
				<Button variant="outline" onclick={() => pick('zip')} disabled={busy || !inWails}>Import a zip…</Button>
				<Button variant="outline" onclick={() => pick('folder')} disabled={busy || !inWails}>Import a folder…</Button>
			</div>
		{/if}
		{#if st.mains.length}
			<form class="builtin" onsubmit={(e) => { e.preventDefault(); make(); }}>
				<Select label="Or a built-in template" bind:value={builtin} options={st.templates.map((t) => ({ value: t.id, label: t.name }))} onchange={() => (builtinFolder = free(builtin))} />
				<Input label="Folder in paper/" bind:value={builtinFolder} />
				<div><Button type="submit" variant="outline" disabled={busy || !inWails || !builtinFolder.trim()}>Make it</Button></div>
			</form>
		{/if}
	</section>

	{#if result}
		<div class={['result', result.ok ? 'ok' : 'bad']} role={result.ok ? 'status' : 'alert'}>
			<Tag tone={result.ok ? 'success' : 'danger'}>{result.ok ? 'done' : 'failed'}</Tag>
			<p>{result.text}</p>
			{#if result.files?.length}
				<details>
					<summary>The files ({result.files.length})</summary>
					<ul class="files">{#each result.files as f (f)}<li><code>{f}</code></li>{/each}</ul>
				</details>
			{/if}
		</div>
	{/if}
</div>

<style>
	.wrap { display: grid; gap: var(--nd-space-5); }
	section { display: grid; gap: var(--nd-space-3); }
	section p { margin: 0; }
	h3 { margin: 0; font-size: var(--nd-text-sm); }
	.head { display: flex; gap: var(--nd-space-3); align-items: center; justify-content: space-between; }
	.mains { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--nd-space-2); }
	.mains li { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); align-items: center; padding: var(--nd-space-2); border: 1px solid var(--nd-line); }
	.mains li.on { border-color: var(--nd-accent); }
	.name { font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); overflow-wrap: anywhere; }
	.acts { margin-left: auto; display: flex; flex-wrap: wrap; gap: var(--nd-space-2); }
	.row { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); }
	.confirm, .builtin { display: grid; gap: var(--nd-space-3); }
	.confirm code { overflow-wrap: anywhere; }
	.result { display: flex; flex-wrap: wrap; gap: var(--nd-space-2) var(--nd-space-3); align-items: baseline; padding: var(--nd-space-3); border: 1px solid var(--nd-line); border-left-width: 4px; }
	.result.ok { border-left-color: var(--nd-success, var(--nd-accent)); }
	.result.bad { border-left-color: var(--nd-danger); }
	.result p { margin: 0; flex: 1; min-width: 14rem; }
	.result details { flex-basis: 100%; font-size: var(--nd-text-sm); }
	.files { margin: var(--nd-space-2) 0 0; padding-left: var(--nd-space-4); max-height: 10rem; overflow: auto; }
	code { font-family: var(--nd-font-mono); }
</style>
