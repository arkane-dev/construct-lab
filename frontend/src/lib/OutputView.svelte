<!-- Outputs of one run or one notebook cell: text, results, errors and figures. -->
<script lang="ts">
	import { Markdown } from '@cyberpunk-apps/markdown';
	import { stripAnsi, type Output } from './kernels.svelte';

	/** n names the run or cell in figure alt text. */
	let { outputs, n }: { outputs: Output[]; n: number | string } = $props();

	function image(o: Output): { src: string; type: string } | null {
		const d = o.data ?? {};
		if (d['image/png']) return { src: `data:image/png;base64,${d['image/png'].replace(/\s/g, '')}`, type: 'png' };
		if (d['image/jpeg']) return { src: `data:image/jpeg;base64,${d['image/jpeg'].replace(/\s/g, '')}`, type: 'jpeg' };
		// SVG as an image: scripts in it never run.
		if (d['image/svg+xml']) return { src: `data:image/svg+xml;charset=utf-8,${encodeURIComponent(d['image/svg+xml'])}`, type: 'svg' };
		return null;
	}

	// A figure's text/plain is often a repr like <Figure size 640x480 with 1 Axes>: no help as alt text.
	function altText(o: Output): string {
		const plain = stripAnsi(o.data?.['text/plain'] ?? '').trim();
		return plain && !/^<.*>$/s.test(plain) ? plain : `Figure from ${typeof n === 'number' ? `run ${n}` : n}`;
	}
</script>

{#each outputs as o, j (j)}
	{#if o.output_type === 'stream'}
		<pre class:stderr={o.name === 'stderr'}>{stripAnsi(o.text ?? '')}</pre>
	{:else if o.output_type === 'error'}
		<pre class="err">{stripAnsi((o.traceback ?? []).join('\n')) || `${o.ename}: ${o.evalue}`}</pre>
	{:else}
		{@const img = image(o)}
		{#if img}
			<img src={img.src} alt={altText(o)} />
		{:else if o.data?.['text/markdown']}
			<div class="md"><Markdown source={o.data['text/markdown']} /></div>
		{:else if o.data?.['text/plain']}
			<pre>{stripAnsi(o.data['text/plain'])}</pre>
		{:else if o.data?.['text/html']}
			<!-- HTML from a notebook, such as a pandas table: shown sandboxed, with no scripts. -->
			<iframe class="html" sandbox="" srcdoc={o.data['text/html']} title={`HTML output ${j + 1}`}></iframe>
		{/if}
	{/if}
{/each}

<style>
	pre { margin: 0 0 var(--nd-space-2); white-space: pre-wrap; word-break: break-word; font-size: var(--nd-text-sm); background: var(--nd-void); padding: var(--nd-space-2); }
	.stderr { color: #f6bd6a; }
	.err { color: #ff7a8f; }
	img { max-width: 100%; background: #fff; display: block; margin: 0 0 var(--nd-space-2); }
	.md { margin: 0 0 var(--nd-space-2); }
	.html { width: 100%; height: 16rem; border: 1px solid var(--nd-line); background: #fff; margin: 0 0 var(--nd-space-2); }
</style>
