<!-- The passages behind checked text: those cited first, the rest folded away. -->
<script lang="ts">
	import { Button } from '@cyberpunk-apps/neondeck';
	import { passageHref, type QaResult, type QaSource } from '#lib';

	let { result, sources }: { result: QaResult; sources: QaSource[] } = $props();

	const cited = $derived(new Set(result.blocks.flatMap((b) => b.sentences.flatMap((x) => x.refs))));
	const used = $derived(sources.filter((x) => cited.has(x.n)));
	const rest = $derived(sources.filter((x) => !cited.has(x.n)));
	const snippet = (t: string) => (t.length > 300 ? t.slice(0, 300).replace(/\s+\S*$/, '') + ' …' : t);
</script>

{#snippet list(items: QaSource[])}
	<ol class="sources">
		{#each items as s (s.n)}
			<li>
				<p class="head"><span class="n">[{s.n}]</span> <span class="title">{s.title}</span> <span class="nd-meta">{s.label}</span></p>
				<blockquote>{snippet(s.text)}</blockquote>
				{#if s.page && s.key}<Button size="sm" variant="outline" href={passageHref(s.key, s.page, s.text)} aria-label={`Open at page ${s.page}: ${s.title}`}>Open at page {s.page}</Button>{/if}
			</li>
		{/each}
	</ol>
{/snippet}

<h3 class="sub">Sources cited</h3>
{@render list(used)}
{#if rest.length}
	<details class="rest">
		<summary class="sub">Also retrieved, not cited ({rest.length})</summary>
		{@render list(rest)}
	</details>
{/if}

<style>
	.sub { margin: 0; padding: var(--nd-space-3) var(--nd-space-4); font-size: var(--nd-text-sm); letter-spacing: 0.1em; text-transform: uppercase; border-top: 1px solid var(--nd-line); }
	.rest > summary { cursor: pointer; }
	.sources { list-style: none; margin: 0; padding: 0 var(--nd-space-4) var(--nd-space-3); }
	.sources li { padding: var(--nd-space-2) 0 var(--nd-space-3); border-bottom: 1px solid var(--nd-line); }
	.head { margin: 0 0 var(--nd-space-1); display: flex; flex-wrap: wrap; gap: var(--nd-space-2); align-items: baseline; }
	.n { color: var(--nd-accent); }
	.title { font-weight: 600; }
	blockquote { margin: 0 0 var(--nd-space-2); padding-left: var(--nd-space-3); border-left: 2px solid var(--nd-line); color: var(--nd-text-dim); }
</style>
