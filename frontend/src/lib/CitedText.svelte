<!-- Checked, cited text (a Q&A answer or a review section). Citations open the reader at their
     passage. Claims the sources don't support carry a wavy underline, a label and the check's note.
     Citations the app added from the sentences around a claim are dotted, and say so on hover. -->
<script lang="ts">
	import { Tag } from '@cyberpunk-apps/neondeck';
	import { passageHref, type QaResult, type QaSentence, type QaSource, type Verdict } from '#lib';

	let { result, sources }: { result: QaResult; sources: QaSource[] } = $props();

	const marks: Record<Verdict, string> = {
		supported: '', partial: 'partly supported', contradicted: 'sources disagree',
		unsupported: 'not in the cited passage', uncited: 'no source', unchecked: 'not checked'
	};
	const tones: Partial<Record<Verdict, 'warning' | 'danger' | 'info'>> = {
		partial: 'warning', contradicted: 'danger', unsupported: 'danger', uncited: 'warning', unchecked: 'info'
	};
	const source = (n: number) => sources.find((s) => s.n === n);
	const flagged = (s: QaSentence) => s.verdict && s.verdict !== 'supported';
</script>

{#each result.blocks as b, bi (bi)}
	<svelte:element this={b.kind === 'li' ? 'div' : 'p'} class={['block', b.kind === 'li' && 'li']}>
		{#if b.kind === 'li'}<span class="bullet" aria-hidden="true">›</span>{/if}
		{#each b.sentences as s, si (si)}
			<span class={['claim', flagged(s) && `v-${s.verdict}`]}>{s.text}</span>{#each s.refs as n (n)}{@const src = source(n)}<a
					class={['cite', s.added && 'added']}
					href={src?.key ? passageHref(src.key, src.page, src.text) : undefined}
					title={s.added ? `${src?.label ?? ''}. Taken from the sentences around it, then checked.` : src?.label}
					aria-label={`Source ${n}${s.added ? ', from the sentences around it' : ''}: ${src?.label ?? ''}`}>[{n}]</a
				>{/each}{#if flagged(s) && s.verdict}<span class="mark"><Tag tone={tones[s.verdict]}>{marks[s.verdict]}</Tag></span
				>{#if s.note}<span class="note"> {s.note}</span>{/if}{/if}{' '}
		{/each}
	</svelte:element>
{/each}

<style>
	.block { margin: 0 0 var(--nd-space-3); line-height: 1.65; }
	.li { position: relative; padding-left: 1.25em; }
	.li > .bullet { position: absolute; left: 0; color: var(--nd-accent); }
	.cite { font-size: 0.85em; margin-left: 0.15em; text-decoration: none; white-space: nowrap; }
	.cite:hover, .cite:focus-visible { text-decoration: underline; }
	.cite.added { text-decoration: underline dotted; text-underline-offset: 3px; }
	.claim.v-partial, .claim.v-uncited { text-decoration: underline wavy var(--nd-warning); text-underline-offset: 3px; }
	.claim.v-contradicted, .claim.v-unsupported { text-decoration: underline wavy var(--nd-danger); text-underline-offset: 3px; }
	.mark { margin-left: 0.4em; }
	.mark :global(.nd-tag) { vertical-align: 0.1em; }
	.note { color: var(--nd-text-dim); font-style: italic; }
</style>
