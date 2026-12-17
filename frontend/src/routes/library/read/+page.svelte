<!-- Reader: a library PDF with notes anchored to passages. Select text, write a note, save. -->
<script lang="ts">
	import { onDestroy, tick } from 'svelte';
	import { page } from '$app/state';
	import * as pdfjs from 'pdfjs-dist';
	import workerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
	import { Button, Panel, Textarea } from '@cyberpunk-apps/neondeck';
	import { Markdown } from '@cyberpunk-apps/markdown';
	import { backend, library, authorsShort, describe, locate, highlight, type Paper, type Note } from '#lib';

	pdfjs.GlobalWorkerOptions.workerSrc = workerUrl;

	// The hash router keeps "?key=..." inside the hash, so read it from there. page.url makes it update.
	const params = $derived.by(() => {
		void page.url;
		return new URLSearchParams(location.hash.split('?')[1] ?? '');
	});
	const key = $derived(params.get('key') ?? '');
	// A passage to show, from a search hit: "&page=N&q=its first words".
	const target = $derived({ page: Number(params.get('page') ?? 0), quote: params.get('q') ?? '' });

	let paper = $state<Paper | null>(null);
	let notes = $state<Note[]>([]);
	let error = $state('');
	let pageCount = $state(0);
	let current = $state(1);
	let scale = $state(1.25);
	let sizes = $state<{ w: number; h: number }[]>([]); // each page at scale 1

	let doc: pdfjs.PDFDocumentProxy | null = null;
	let task: pdfjs.PDFDocumentLoadingTask | null = null;
	let scroller = $state<HTMLElement>();
	const pageEls = $state<HTMLElement[]>([]);
	const rendered = new Map<number, { scale: number; layer: HTMLElement }>();
	let observer: IntersectionObserver | null = null;

	// Load the paper, its notes and the PDF whenever the key changes.
	$effect(() => {
		const k = key;
		if (!k) return;
		open(k);
	});

	async function open(k: string) {
		error = '';
		reset();
		try {
			[paper, notes] = await Promise.all([library.get(k), library.notes(k)]);
			if (!paper.has_pdf) {
				error = 'This paper has no PDF yet. Attach one from the Library.';
				return;
			}
			task = pdfjs.getDocument({ url: library.pdfUrl(k) });
			doc = await task.promise;
			const s = [];
			for (let n = 1; n <= doc.numPages; n++) {
				const vp = (await doc.getPage(n)).getViewport({ scale: 1 });
				s.push({ w: vp.width, h: vp.height });
			}
			sizes = s;
			pageCount = doc.numPages;
			await tick();
			watch();
			if (target.page > 0) await showPassage(target.page, target.quote);
		} catch (e) {
			error = String(e);
		}
	}

	function reset() {
		observer?.disconnect();
		rendered.clear();
		task?.destroy();
		task = null;
		doc = null;
		sizes = [];
		pageCount = 0;
		pending = null;
	}
	onDestroy(() => {
		reset();
		highlight('rc-notes', []);
		highlight('rc-active', []);
		highlight('rc-passage', []);
	});

	// Render pages as they come near the viewport.
	function watch() {
		observer?.disconnect();
		observer = new IntersectionObserver(
			(entries) => {
				for (const e of entries) if (e.isIntersecting) render(Number((e.target as HTMLElement).dataset.page));
			},
			{ root: scroller, rootMargin: '600px 0px' }
		);
		pageEls.forEach((el) => el && observer!.observe(el));
	}

	async function render(n: number) {
		if (!doc || rendered.get(n)?.scale === scale) return;
		const at = scale;
		const el = pageEls[n - 1];
		const p = await doc.getPage(n);
		const vp = p.getViewport({ scale: at });
		const dpr = window.devicePixelRatio || 1;
		const canvas = document.createElement('canvas');
		canvas.width = Math.floor(vp.width * dpr);
		canvas.height = Math.floor(vp.height * dpr);
		canvas.style.width = `${vp.width}px`;
		canvas.style.height = `${vp.height}px`;
		canvas.setAttribute('aria-hidden', 'true');
		const layer = document.createElement('div');
		layer.className = 'textLayer';
		await p.render({ canvas, viewport: vp, transform: dpr === 1 ? undefined : [dpr, 0, 0, dpr, 0, 0] }).promise;
		await new pdfjs.TextLayer({ textContentSource: p.streamTextContent(), container: layer, viewport: vp }).render();
		if (at !== scale) return; // zoom changed while this page was drawing
		el.replaceChildren(canvas, layer);
		rendered.set(n, { scale: at, layer });
		paint();
	}

	// Zoom: redraw what's visible; the rest redraws as it scrolls in.
	function zoom(by: number) {
		const keep = current;
		scale = Math.min(3, Math.max(0.5, Math.round((scale + by) * 100) / 100));
		rendered.clear();
		tick().then(() => {
			pageEls[keep - 1]?.scrollIntoView({ block: 'start' });
			watch();
		});
	}

	function onScroll() {
		if (!scroller) return;
		const mid = scroller.scrollTop + scroller.clientHeight / 3;
		let n = 1;
		for (const el of pageEls) if (el && el.offsetTop <= mid) n = Number(el.dataset.page);
		current = n;
	}

	// Highlights for every note on the drawn pages, plus the one in focus.
	let active = $state<number | null>(null);
	function paint() {
		const all: Range[] = [];
		const on: Range[] = [];
		for (const note of notes) {
			const r = rendered.get(note.page);
			const range = r && note.quote ? locate(r.layer, note.quote, note.prefix, note.suffix) : null;
			if (range) (note.id === active ? on : all).push(range);
		}
		highlight('rc-notes', all);
		highlight('rc-active', on);
		const found = findPassage();
		highlight('rc-passage', found ? [found] : []);
	}

	async function goTo(note: Note) {
		active = note.id;
		pageEls[note.page - 1]?.scrollIntoView({ block: 'start' });
		await render(note.page);
		const r = rendered.get(note.page);
		const range = r && note.quote ? locate(r.layer, note.quote, note.prefix, note.suffix) : null;
		if (range && scroller) {
			const box = range.getBoundingClientRect();
			const top = scroller.getBoundingClientRect().top;
			scroller.scrollTop += box.top - top - scroller.clientHeight / 3;
		}
		paint();
	}

	// A passage from search: its page, then its words where the text layer has them.
	// pdf.js and PDFium split text a little differently, so shorter starts are tried too.
	let passage = $state<{ page: number; quote: string } | null>(null);
	function findPassage(): Range | null {
		const r = passage && rendered.get(passage.page);
		if (!r || !passage) return null;
		const words = passage.quote.split(/\s+/).filter(Boolean);
		for (const n of [12, 8, 5]) {
			if (words.length < Math.min(n, 3)) continue;
			const range = locate(r.layer, words.slice(0, n).join(' '));
			if (range) return range;
		}
		return null;
	}
	async function showPassage(n: number, quote: string) {
		passage = { page: n, quote };
		pageEls[n - 1]?.scrollIntoView({ block: 'start' });
		await render(n);
		const range = findPassage();
		if (range && scroller) {
			const box = range.getBoundingClientRect();
			scroller.scrollTop += box.top - scroller.getBoundingClientRect().top - scroller.clientHeight / 3;
		}
		paint();
	}

	// Selecting text offers a note on it.
	let pending = $state<{ page: number; quote: string; prefix: string; suffix: string } | null>(null);
	let body = $state('');

	function onSelect() {
		const sel = window.getSelection();
		if (!sel || sel.isCollapsed || !sel.rangeCount) return;
		const range = sel.getRangeAt(0);
		const start = (range.startContainer.parentElement as HTMLElement | null)?.closest('.pdf-page') as HTMLElement | null;
		const layer = start?.querySelector('.textLayer');
		if (!start || !layer || !layer.contains(range.endContainer)) return; // one page at a time
		const d = describe(layer, range);
		if (d.quote) pending = { page: Number(start.dataset.page), ...d };
	}

	function pageNote() {
		pending = { page: current, quote: '', prefix: '', suffix: '' };
	}

	async function save() {
		if (!pending || !paper) return;
		try {
			const n = await library.addNote(paper.key, { ...pending, body });
			notes = [...notes, n].sort((a, b) => a.page - b.page || a.id - b.id);
			pending = null;
			body = '';
			window.getSelection()?.removeAllRanges();
			active = n.id;
			paint();
		} catch (e) {
			error = String(e);
		}
	}

	let editing = $state<number | null>(null);
	let draft = $state('');
	async function saveEdit(n: Note) {
		const updated = await library.editNote(n.id, draft);
		notes = notes.map((x) => (x.id === n.id ? updated : x));
		editing = null;
	}
	async function remove(n: Note) {
		await library.removeNote(n.id);
		notes = notes.filter((x) => x.id !== n.id);
		paint();
	}
</script>

<svelte:document onselectionchange={onSelect} />

<div class="reader">
	<header class="bar">
		<a class="back nd-meta" href="#/library">← Library</a>
		<h1 class="title">{paper ? `${authorsShort(paper.authors)}${paper.year ? ` ${paper.year}` : ''}: ${paper.title}` : 'Reader'}</h1>
		<div class="tools" role="group" aria-label="Zoom">
			<Button size="sm" variant="outline" onclick={() => zoom(-0.25)} disabled={scale <= 0.5} aria-label="Zoom out">−</Button>
			<span class="nd-meta" aria-live="polite">{Math.round(scale * 100)}%</span>
			<Button size="sm" variant="outline" onclick={() => zoom(0.25)} disabled={scale >= 3} aria-label="Zoom in">+</Button>
		</div>
		<span class="nd-meta">page {current} of {pageCount || '…'}</span>
	</header>
	{#if error}<p class="err" role="alert">{error}</p>{/if}

	<div class="body">
		<!-- svelte-ignore a11y_no_noninteractive_tabindex: the scroll area takes focus so keys can scroll it -->
		<section class="pages" bind:this={scroller} onscroll={onScroll} tabindex="0" aria-label="PDF pages">
			{#each sizes as s, i (i)}
				<div
					class="pdf-page"
					data-page={i + 1}
					bind:this={pageEls[i]}
					style:width="{s.w * scale}px"
					style:height="{s.h * scale}px"
					style:--total-scale-factor={scale}
				></div>
			{/each}
		</section>

		<aside class="side">
			<Panel title="Notes" index="02" meta={String(notes.length)}>
				{#if pending}
					<form class="new" onsubmit={(e) => { e.preventDefault(); save(); }}>
						{#if pending.quote}
							<blockquote>{pending.quote}</blockquote>
						{/if}
						<Textarea label={`Note on page ${pending.page} (Markdown, $maths$)`} bind:value={body} rows={4} />
						<div class="row">
							<Button type="submit" size="sm">Save note</Button>
							<Button size="sm" variant="ghost" onclick={() => (pending = null)}>Cancel</Button>
						</div>
					</form>
				{:else}
					<p class="nd-meta">Select text in the paper to note it.</p>
					<Button size="sm" variant="outline" onclick={pageNote} disabled={!pageCount}>Note on page {current}</Button>
				{/if}

				<ol class="notes">
					{#each notes as n (n.id)}
						<li class:on={active === n.id}>
							<button class="jump" onclick={() => goTo(n)}>
								<span class="nd-meta"><span class="vh">Go to </span>p. {n.page}</span>
								{#if n.quote}<span class="quote">“{n.quote}”</span>{/if}
							</button>
							{#if editing === n.id}
								<Textarea label="Note" bind:value={draft} rows={3} />
								<div class="row">
									<Button size="sm" onclick={() => saveEdit(n)}>Save</Button>
									<Button size="sm" variant="ghost" onclick={() => (editing = null)}>Cancel</Button>
								</div>
							{:else}
								{#if n.body}<div class="text"><Markdown source={n.body} onlink={backend.openURL} /></div>{/if}
								<div class="row">
									<Button size="sm" variant="ghost" onclick={() => { editing = n.id; draft = n.body; }}>Edit</Button>
									<Button size="sm" variant="ghost" onclick={() => remove(n)}>Delete</Button>
								</div>
							{/if}
						</li>
					{/each}
				</ol>
			</Panel>
		</aside>
	</div>
</div>

<style>
	/* The shell grows with its content, so the reader sets its own height: the window less the bars. */
	.reader { display: grid; grid-template-rows: auto auto 1fr; height: calc(100dvh - var(--nd-topbar-h) - var(--nd-statusbar-h)); min-height: 24rem; }
	.bar {
		display: flex; gap: var(--nd-space-4); align-items: center; flex-wrap: wrap;
		padding: var(--nd-space-3) var(--nd-gutter); border-bottom: 1px solid var(--nd-line);
	}
	.back { text-decoration: none; }
	.title { flex: 1; min-width: 0; margin: 0; font-size: var(--nd-text-md); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
	.tools { display: flex; gap: var(--nd-space-2); align-items: center; }
	.body { display: grid; grid-template-columns: minmax(0, 1fr) 22rem; min-height: 0; }
	.pages { overflow: auto; padding: var(--nd-space-5); display: grid; justify-content: center; gap: var(--nd-space-4); background: var(--nd-bg); }
	.pages:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: -2px; }
	.pdf-page { position: relative; background: #fff; box-shadow: 0 0 0 1px var(--nd-line); }
	.side { overflow: auto; padding: var(--nd-space-4); border-left: 1px solid var(--nd-line); }
	.new { display: grid; gap: var(--nd-space-3); }
	blockquote { margin: 0; padding-left: var(--nd-space-3); border-left: 2px solid var(--nd-accent); font-style: italic; max-height: 8rem; overflow: auto; }
	.row { display: flex; gap: var(--nd-space-2); }
	.notes { list-style: none; padding: 0; margin: var(--nd-space-5) 0 0; display: grid; gap: var(--nd-space-3); }
	.notes li { border: 1px solid var(--nd-line); padding: var(--nd-space-3); display: grid; gap: var(--nd-space-2); }
	.notes li.on { border-left: 4px solid var(--nd-accent); }
	.jump { all: unset; cursor: pointer; display: grid; gap: 2px; }
	.jump:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: 2px; }
	.quote { font-style: italic; display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
	.text { margin: 0; }
	.vh { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
	.err { color: var(--nd-danger); padding: 0 var(--nd-gutter); }

	/* pdf.js text layer: transparent text over the canvas, there to select and search. From pdf.js (Apache-2.0). */
	.pdf-page :global(canvas) { display: block; }
	.pdf-page :global(.textLayer) {
		position: absolute; inset: 0; overflow: clip; line-height: 1; text-align: initial; transform-origin: 0 0;
		--min-font-size: 1;
		--text-scale-factor: calc(var(--total-scale-factor) * var(--min-font-size));
		--min-font-size-inv: calc(1 / var(--min-font-size));
	}
	.pdf-page :global(.textLayer :is(span, br)) {
		color: transparent; position: absolute; white-space: pre; cursor: text; transform-origin: 0% 0%; user-select: text;
	}
	.pdf-page :global(.textLayer > :not(.markedContent)),
	.pdf-page :global(.textLayer .markedContent span:not(.markedContent)) {
		z-index: 1;
		--font-height: 0;
		font-size: calc(var(--text-scale-factor) * var(--font-height));
		--scale-x: 1;
		--rotate: 0deg;
		transform: rotate(var(--rotate)) scaleX(var(--scale-x)) scale(var(--min-font-size-inv));
	}
	.pdf-page :global(.textLayer .markedContent) { display: contents; }
	.pdf-page :global(.textLayer ::selection) { background: rgb(0 120 255 / 0.3); color: transparent; }
	.pdf-page :global(.textLayer .endOfContent) { display: block; position: absolute; inset: 100% 0 0; user-select: none; }
	:global(::highlight(rc-notes)) { background-color: rgb(255 210 0 / 0.4); }
	:global(::highlight(rc-active)) { background-color: rgb(255 60 200 / 0.4); }
	:global(::highlight(rc-passage)) { background-color: rgb(0 230 255 / 0.35); }
</style>
