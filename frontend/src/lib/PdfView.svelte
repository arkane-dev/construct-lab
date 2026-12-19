<!-- PdfView: a PDF drawn with pdf.js, for the paper preview. Pages draw as they scroll near.
     When the URL changes (a new build), the new PDF loads behind the old one and each page is
     swapped once it's drawn, so the place you're reading stays put. `marks` highlights boxes
     (in PDF points from a page's top-left) and scrolls to the first. A double-click reports
     its place in the same units through `onpick`. -->
<script lang="ts">
	import { onDestroy, tick } from 'svelte';
	import * as pdfjs from 'pdfjs-dist';
	import workerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
	import { Button } from '@cyberpunk-apps/neondeck';

	pdfjs.GlobalWorkerOptions.workerSrc = workerUrl;

	export type Mark = { page: number; x: number; y: number; w: number; h: number };
	interface Props {
		url: string;
		/** The accessible name of the pages. */
		label?: string;
		/** Boxes to highlight. A new object scrolls to the first again. */
		marks?: { boxes: Mark[] } | null;
		onpick?: (page: number, x: number, y: number) => void;
	}
	let { url, label = 'PDF pages', marks = null, onpick }: Props = $props();

	let error = $state('');
	let pageCount = $state(0);
	let current = $state(1);
	let scale = $state(1);
	let fitted = $state(true); // follow the panel's width until the user zooms
	let sizes = $state<{ w: number; h: number }[]>([]);

	let doc: pdfjs.PDFDocumentProxy | null = null;
	let task: pdfjs.PDFDocumentLoadingTask | null = null;
	let scroller = $state<HTMLElement>();
	const pageEls = $state<HTMLElement[]>([]);
	const rendered = new Map<number, number>(); // page → the scale it was drawn at
	let observer: IntersectionObserver | null = null;
	let loadSeq = 0;

	$effect(() => {
		const u = url;
		if (u) load(u);
	});

	async function load(u: string) {
		const seq = ++loadSeq;
		error = '';
		const next = pdfjs.getDocument({ url: u });
		try {
			const d = await next.promise;
			if (seq !== loadSeq) return void next.destroy();
			const s = [];
			for (let n = 1; n <= d.numPages; n++) {
				const vp = (await d.getPage(n)).getViewport({ scale: 1 });
				s.push({ w: vp.width, h: vp.height });
			}
			if (seq !== loadSeq) return void next.destroy();
			const old = task;
			const keep = scroller ? { top: scroller.scrollTop, left: scroller.scrollLeft } : null;
			doc = d;
			task = next;
			sizes = s;
			pageCount = d.numPages;
			if (fitted) fit(false);
			rendered.clear();
			await tick();
			if (keep && scroller) {
				scroller.scrollTop = keep.top;
				scroller.scrollLeft = keep.left;
			}
			watch();
			old?.destroy();
		} catch (e) {
			if (seq === loadSeq) error = `The PDF couldn't be shown: ${String((e as Error)?.message ?? e)}`;
		}
	}

	onDestroy(() => {
		observer?.disconnect();
		task?.destroy();
	});

	function watch() {
		observer?.disconnect();
		observer = new IntersectionObserver(
			(entries) => {
				for (const e of entries) if (e.isIntersecting) render(Number((e.target as HTMLElement).dataset.page));
			},
			{ root: scroller, rootMargin: '800px 0px' }
		);
		pageEls.slice(0, pageCount).forEach((el) => el && observer!.observe(el));
	}

	async function render(n: number) {
		const d = doc;
		if (!d || rendered.get(n) === scale) return;
		const at = scale;
		rendered.set(n, at);
		try {
			const p = await d.getPage(n);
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
			if (at !== scale || d !== doc) return; // zoomed or rebuilt while drawing
			pageEls[n - 1]?.replaceChildren(canvas, layer);
		} catch {
			rendered.delete(n);
		}
	}

	function setScale(s: number) {
		const keep = current;
		scale = Math.min(3, Math.max(0.4, Math.round(s * 100) / 100));
		rendered.clear();
		tick().then(() => {
			pageEls[keep - 1]?.scrollIntoView({ block: 'start' });
			watch();
		});
	}
	function zoom(by: number) {
		fitted = false;
		setScale(scale + by);
	}
	/** Fit the widest page to the panel. */
	function fit(redraw = true) {
		if (!scroller || !sizes.length) return;
		const room = scroller.clientWidth - 32;
		const widest = Math.max(...sizes.map((s) => s.w));
		const s = Math.min(3, Math.max(0.4, Math.floor((room / widest) * 100) / 100));
		fitted = true;
		if (redraw) setScale(s);
		else scale = s;
	}

	// Follow the panel's width while fitted.
	let lastWidth = 0;
	$effect(() => {
		if (!scroller) return;
		const ro = new ResizeObserver(() => {
			const w = scroller!.clientWidth;
			if (fitted && Math.abs(w - lastWidth) > 24) {
				lastWidth = w;
				fit();
			}
		});
		ro.observe(scroller);
		return () => ro.disconnect();
	});

	// Show the first mark: scroll so it sits a third of the way down.
	$effect(() => {
		const m = marks?.boxes[0];
		if (!m || !scroller || !pageCount) return;
		const el = pageEls[m.page - 1];
		if (!el) return;
		const host = el.parentElement as HTMLElement;
		const top = host.offsetTop - scroller.offsetTop + m.y * scale;
		scroller.scrollTo({ top: Math.max(0, top - scroller.clientHeight / 3), behavior: 'smooth' });
	});

	function pick(e: MouseEvent) {
		if (!onpick) return;
		const host = (e.target as HTMLElement).closest('.pdf-page') as HTMLElement | null;
		if (!host) return;
		const r = host.getBoundingClientRect();
		onpick(Number(host.dataset.page), (e.clientX - r.left) / scale, (e.clientY - r.top) / scale);
	}

	function onScroll() {
		if (!scroller) return;
		const mid = scroller.scrollTop + scroller.clientHeight / 3;
		let n = 1;
		for (const el of pageEls.slice(0, pageCount)) if (el && el.parentElement!.offsetTop - scroller.offsetTop <= mid) n = Number(el.dataset.page);
		current = n;
	}
</script>

<div class="pdf">
	<div class="bar">
		<div class="tools" role="group" aria-label="Zoom">
			<Button size="sm" variant="outline" onclick={() => zoom(-0.1)} disabled={scale <= 0.4} aria-label="Zoom out">−</Button>
			<span class="nd-meta pct" aria-live="polite">{Math.round(scale * 100)}%</span>
			<Button size="sm" variant="outline" onclick={() => zoom(0.1)} disabled={scale >= 3} aria-label="Zoom in">+</Button>
			<Button size="sm" variant="ghost" onclick={() => fit()} aria-pressed={fitted}>Fit width</Button>
		</div>
		<span class="nd-meta">page {pageCount ? current : '…'} of {pageCount || '…'}</span>
	</div>
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	<!-- svelte-ignore a11y_no_noninteractive_tabindex: the scroll area takes focus so keys can scroll it -->
	<section class="pages" bind:this={scroller} onscroll={onScroll} ondblclick={pick} tabindex="0" aria-label={label}>
		{#each sizes as s, i (i)}
			<div class="pdf-page" data-page={i + 1} style:width="{s.w * scale}px" style:height="{s.h * scale}px" style:--total-scale-factor={scale}>
				<div class="draw" data-page={i + 1} bind:this={pageEls[i]}></div>
				{#if marks}
					{#key marks}
						{#each marks.boxes.filter((m) => m.page === i + 1) as m, j (j)}
							<div class="mark" style:left="{m.x * scale - 2}px" style:top="{m.y * scale - 2}px" style:width="{Math.max(m.w, 6) * scale + 4}px" style:height="{m.h * scale + 4}px"></div>
						{/each}
					{/key}
				{/if}
			</div>
		{/each}
	</section>
</div>

<style>
	.pdf { display: grid; grid-template-rows: auto auto minmax(0, 1fr); min-height: 0; height: 100%; }
	.bar { display: flex; gap: var(--nd-space-3); align-items: center; justify-content: space-between; flex-wrap: wrap; padding: var(--nd-space-2) 0; }
	.tools { display: flex; gap: var(--nd-space-2); align-items: center; }
	.pct { min-width: 3.5em; text-align: center; }
	.pages { overflow: auto; padding: var(--nd-space-4); display: grid; justify-content: center; align-content: start; gap: var(--nd-space-4); background: var(--nd-bg); border: 1px solid var(--nd-line); }
	.pages:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: -2px; }
	.pdf-page { position: relative; background: #fff; box-shadow: 0 0 0 1px var(--nd-line); }
	.draw { position: absolute; inset: 0; }
	/* Shown, then faded, so it marks the place without hiding the text. */
	.mark { position: absolute; pointer-events: none; z-index: 2; background: rgb(255 60 200 / 0.18); outline: 2px solid rgb(255 60 200 / 0.9); animation: fade 2.5s ease-in 1.5s forwards; }
	@keyframes fade { to { opacity: 0; } }
	@media (prefers-reduced-motion: reduce) { .mark { animation: none; } }
	.err { color: var(--nd-danger); margin: 0; }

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
</style>
