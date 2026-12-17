<!-- What running a file printed and drew: text, results, errors and plots, newest last. -->
<script lang="ts">
	import { Button, Tag } from '@cyberpunk-apps/neondeck';
	import { runsFor, busy, interrupt, restart, clear, stripAnsi, FINISHED, type Output } from './kernels.svelte';

	let { path }: { path: string } = $props();
	const runs = $derived(runsFor(path));
	const running = $derived(busy(path));
	let scroller: HTMLDivElement | undefined = $state();
	let msg = $state('');

	// Follow new output, unless the reader scrolled up.
	$effect(() => {
		void runs.map((r) => r.version).join();
		if (!scroller) return;
		const near = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 80;
		if (near) requestAnimationFrame(() => scroller && (scroller.scrollTop = scroller.scrollHeight));
	});

	const tone = (s: string) => (s === 'done' ? 'success' : s === 'error' ? 'danger' : s === 'interrupted' ? 'warning' : 'info');

	function image(o: Output): { src: string; type: string } | null {
		const d = o.data ?? {};
		if (d['image/png']) return { src: `data:image/png;base64,${d['image/png']}`, type: 'png' };
		if (d['image/jpeg']) return { src: `data:image/jpeg;base64,${d['image/jpeg']}`, type: 'jpeg' };
		// SVG as an image: scripts in it never run.
		if (d['image/svg+xml']) return { src: `data:image/svg+xml;charset=utf-8,${encodeURIComponent(d['image/svg+xml'])}`, type: 'svg' };
		return null;
	}

	// A figure's text/plain is often a repr like <Figure size 640x480 with 1 Axes>: no help as alt text.
	function altText(o: Output, n: number): string {
		const plain = stripAnsi(o.data?.['text/plain'] ?? '').trim();
		return plain && !/^<.*>$/s.test(plain) ? plain : `Figure from run ${n}`;
	}

	async function act(f: () => Promise<unknown>, done: string) {
		try {
			await f();
			msg = done;
		} catch (e) {
			msg = String((e as Error)?.message ?? e);
		}
	}
</script>

<section class="out" aria-label={`Output of ${path}`}>
	<div class="bar">
		<span class="nd-label">Output</span>
		<Button size="sm" variant="outline" onclick={() => act(() => interrupt(path), 'Interrupted.')} disabled={!running}>Interrupt</Button>
		<Button size="sm" variant="outline" onclick={() => act(() => restart(path), 'Kernel restarted. Variables are gone.')}>Restart</Button>
		<Button size="sm" variant="ghost" onclick={() => clear(path)} disabled={!runs.length}>Clear</Button>
		<span class="nd-meta" role="status" aria-live="polite">{msg}</span>
	</div>
	<!-- Focusable so keyboard users can scroll long output. -->
	<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
	<div class="scroll" bind:this={scroller} tabindex="0" role="log" aria-label="Run output">
		{#if !runs.length}
			<p class="nd-meta empty">Ctrl+Enter runs the selection, or the <code># %%</code> cell at the cursor, or the whole file. Each file keeps its own Python session.</p>
		{/if}
		{#each runs as r, i (r.id)}
			<article class="run" aria-label={`Run ${r.execution_count ?? i + 1}`}>
				<header>
					<span class="count">[{r.execution_count ?? ' '}]</span>
					<code class="label">{r.label}</code>
					<Tag tone={tone(r.state)}>{r.state}</Tag>
					{#if r.step}<span class="nd-meta">{r.step}…</span>{/if}
				</header>
				{#if r.error}<pre class="err">{r.error}</pre>{/if}
				{#each r.outputs as o, j (j)}
					{#if o.output_type === 'stream'}
						<pre class:stderr={o.name === 'stderr'}>{stripAnsi(o.text ?? '')}</pre>
					{:else if o.output_type === 'error'}
						<pre class="err">{stripAnsi((o.traceback ?? []).join('\n')) || `${o.ename}: ${o.evalue}`}</pre>
					{:else}
						{@const img = image(o)}
						{#if img}
							<img src={img.src} alt={altText(o, r.execution_count ?? i + 1)} />
						{:else if o.data?.['text/plain']}
							<pre>{stripAnsi(o.data['text/plain'])}</pre>
						{/if}
					{/if}
				{/each}
				{#if !FINISHED.includes(r.state) && !r.outputs.length && !r.step}<p class="nd-meta">running…</p>{/if}
			</article>
		{/each}
	</div>
</section>

<style>
	.out { display: flex; flex-direction: column; min-height: 0; height: 100%; border: 1px solid var(--nd-line); }
	.bar { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); align-items: center; padding: var(--nd-space-2) var(--nd-space-3); border-bottom: 1px solid var(--nd-line); }
	.scroll { overflow: auto; flex: 1; padding: var(--nd-space-3); }
	.scroll:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: -2px; }
	.empty { margin: 0; }
	.run { border-bottom: 1px solid var(--nd-line); padding: var(--nd-space-2) 0 var(--nd-space-3); }
	header { display: flex; gap: var(--nd-space-2); align-items: center; flex-wrap: wrap; margin-bottom: var(--nd-space-2); }
	.count { font-family: var(--nd-font-mono); color: var(--nd-text-dim); font-size: var(--nd-text-sm); }
	.label { color: var(--nd-text-dim); font-size: var(--nd-text-xs); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 20rem; }
	pre { margin: 0 0 var(--nd-space-2); white-space: pre-wrap; word-break: break-word; font-size: var(--nd-text-sm); background: var(--nd-void); padding: var(--nd-space-2); }
	.stderr { color: #f6bd6a; }
	.err { color: #ff7a8f; }
	img { max-width: 100%; background: #fff; display: block; margin: 0 0 var(--nd-space-2); }
</style>
