<!-- An AI edit of a passage in the paper, as a word diff to accept or reject. It lists any
     citation, reference, label, maths or number the edit dropped or added, since those are the
     changes a reader can't spot in the flow of the text. -->
<script lang="ts">
	import { onDestroy } from 'svelte';
	import { Button, Tag } from '@cyberpunk-apps/neondeck';
	import { complete, writer } from '#lib';
	import { editRequest, cleanReply, editChecks, diffWords, texSymbols, type EditMode } from './paper-ai.js';

	interface Props {
		passage: string;
		mode: EditMode;
		ask: string;
		where: string; // "main.tex, lines 30–34"
		tex?: boolean; // a LaTeX file: symbols Latin Modern lacks become commands
		onaccept: (text: string) => void;
		onclose: () => void;
	}
	let { passage, mode, ask, where, tex = false, onaccept, onclose }: Props = $props();

	let text = $state('');
	let model = $state('');
	let running = $state(false);
	let error = $state('');
	let stop: (() => void) | null = null;

	async function run() {
		stop?.();
		text = '';
		error = '';
		running = true;
		const w = writer();
		const c = complete(editRequest(mode, passage, ask, w.model), (t) => (text += t), w.provider);
		stop = c.stop;
		try {
			const r = await c.done;
			text = cleanReply(r.text, passage);
			if (tex) text = texSymbols(text);
			model = r.model;
		} catch (e) {
			error = String((e as Error)?.message ?? e);
		} finally {
			running = false;
			stop = null;
		}
	}
	// A new request (another selection or mode) starts again.
	$effect(() => {
		void [passage, mode, ask];
		run();
	});
	onDestroy(() => stop?.());

	const done = $derived(!running && !error && text.trim() !== '');
	const parts = $derived(done ? diffWords(passage, text) : []);
	// Checked against the passage with the same symbols, so BF₁₀ and BF\textsubscript{10} match.
	const checks = $derived(done ? editChecks(tex ? texSymbols(passage) : passage, text) : { dropped: [], added: [] });
	const same = $derived(done && text === passage);
	const title: Record<EditMode, string> = { rewrite: 'Rewrite', shorten: 'Shorten', expand: 'Expand', ask: 'Edit' };
	const words = (s: string) => s.split(/\s+/).filter(Boolean).length;
</script>

<section class="edit" aria-label="Suggested edit">
	<div class="head">
		<h2 class="nd-label">{title[mode]}: {where}</h2>
		{#if mode === 'ask'}<span class="nd-meta ask">“{ask}”</span>{/if}
		{#if done}<span class="nd-meta">{words(passage)} → {words(text)} words{model ? `, ${model}` : ''}</span>{/if}
	</div>
	{#if error}
		<p class="err" role="alert">{error}</p>
	{:else if running}
		<p class="nd-meta" role="status">Writing…</p>
		<pre class="stream">{text}</pre>
	{:else if same}
		<p class="nd-meta" role="status">The model left the passage as it was.</p>
	{:else if done}
		{#if checks.dropped.length || checks.added.length}
			<div class="checks" role="note">
				{#if checks.dropped.length}<p><Tag tone="danger">dropped</Tag> {#each checks.dropped as t (t)}<code>{t}</code> {/each}</p>{/if}
				{#if checks.added.length}<p><Tag tone="warning">added</Tag> {#each checks.added as t (t)}<code>{t}</code> {/each}</p>{/if}
				<p class="nd-meta">Citations, references, labels, maths and numbers should come through unchanged. Check these before you accept.</p>
			</div>
		{/if}
		<p class="diff" aria-label="The passage with the edit marked: deletions struck through, insertions underlined">
			{#each parts as p, i (i)}{#if p.op === 'eq'}{p.text}{:else if p.op === 'del'}<del>{p.text}</del>{:else}<ins>{p.text}</ins>{/if}{/each}
		</p>
	{/if}
	<div class="row">
		{#if done && !same}<Button size="sm" onclick={() => onaccept(text)}>Accept</Button>{/if}
		{#if running}<Button size="sm" variant="outline" onclick={() => stop?.()}>Stop</Button>{:else}<Button size="sm" variant="outline" onclick={run}>Try again</Button>{/if}
		<Button size="sm" variant="ghost" onclick={() => { stop?.(); onclose(); }}>{done && !same ? 'Reject' : 'Close'}</Button>
	</div>
</section>

<style>
	.edit { border: 1px solid var(--nd-accent); padding: var(--nd-space-3); margin: var(--nd-space-2) 0; display: grid; gap: var(--nd-space-2); max-height: 40vh; overflow: auto; }
	.head { display: flex; flex-wrap: wrap; gap: var(--nd-space-3); align-items: baseline; }
	.head h2 { margin: 0; font-size: var(--nd-text-sm); }
	.ask { font-style: italic; }
	.stream, .diff { margin: 0; white-space: pre-wrap; font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); line-height: 1.6; }
	.stream { color: var(--nd-text-dim); }
	del { color: var(--nd-danger); text-decoration: line-through; background: color-mix(in srgb, var(--nd-danger) 12%, transparent); }
	ins { color: var(--nd-success, #5fe3a1); text-decoration: underline; background: color-mix(in srgb, var(--nd-success, #5fe3a1) 12%, transparent); }
	.checks { display: grid; gap: var(--nd-space-1); }
	.checks p { margin: 0; display: flex; flex-wrap: wrap; gap: var(--nd-space-2); align-items: baseline; }
	code { font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); }
	.row { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); }
	.err { color: var(--nd-danger); margin: 0; }
</style>
