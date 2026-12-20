<!-- Draft a section of the paper from the library's passages and the recorded results. Every
     claim is checked against what it cites, as in Ask. Inserting it writes LaTeX with \cite for
     library papers and a "% CHECK" comment on each flagged claim. -->
<script lang="ts">
	import { onDestroy } from 'svelte';
	import { Dialog, Button, Input, Textarea, Checkbox } from '@cyberpunk-apps/neondeck';
	import CitedText from './CitedText.svelte';
	import { backend, checker, writer, complete, library, tallyText, inWails, type QaResult, type QaSource } from '#lib';

	interface Props {
		root: string;
		collection: string;
		open: boolean; // bindable
		oninsert: (latex: string, what: string) => void;
	}
	let { root, collection, open = $bindable(), oninsert }: Props = $props();

	let heading = $state('Related work');
	let notes = $state('');
	let useLibrary = $state(true);
	let useResults = $state(true);
	let phase = $state<'' | 'finding' | 'writing' | 'checking' | 'inserting'>('');
	let progress = $state('');
	let draft = $state('');
	let error = $state('');
	let note = $state('');
	let shown = $state<{ result: QaResult; sources: QaSource[]; model: string } | null>(null);
	let stop: (() => void) | null = null;
	let stopped = false;
	const busy = $derived(phase !== '');

	function call(req: Parameters<typeof complete>[0], onText?: (t: string) => void, provider = '') {
		const c = complete(req, onText, provider);
		stop = c.stop;
		return c.done.finally(() => (stop = null));
	}

	// The recorded analyses, as the service needs them: confirmatory and interim first.
	async function results() {
		const order: Record<string, number> = { confirmatory: 0, interim: 1, exploratory: 2 };
		const rs = (await backend.analyses(root)).filter((a) => !a.dropped && !a.deleted && a.text);
		rs.sort((a, b) => (order[a.status] ?? 3) - (order[b.status] ?? 3));
		return rs.map((a) => ({ name: a.hypothesis ? `${a.hypothesis}, ${a.name}` : a.name, text: a.text, status: a.status }));
	}

	async function write() {
		if (!heading.trim() || busy) return;
		error = '';
		note = '';
		draft = '';
		shown = null;
		stopped = false;
		try {
			phase = 'finding';
			const prep = await library.paperDraft({ heading, notes, collection, results: useResults ? await results() : [], library: useLibrary });
			note = prep.note;
			phase = 'writing';
			const w = writer();
			const answer = await call({ model: w.model, system: prep.system, messages: [{ role: 'user', text: prep.prompt }], maxTokens: 2000 }, (t) => (draft += t), w.provider);
			phase = 'checking';
			const claims = await library.qaClaims(answer.text, prep.sources, 'inherit');
			const replies: Record<number, string> = {};
			for (const [i, c] of claims.checks.entries()) {
				if (stopped) break;
				progress = `checking claim ${i + 1} of ${claims.checks.length}`;
				const ck = checker();
				replies[c.claim] = (await call({ model: ck.model, system: c.system, messages: [{ role: 'user', text: c.prompt }], maxTokens: 400 }, undefined, ck.provider)).text;
			}
			const result = await library.qaApply({ answer: answer.text, sources: prep.sources, replies, question: '', collection, model: answer.model, fill: 'inherit' });
			shown = { result, sources: prep.sources, model: answer.model };
		} catch (e) {
			error = stopped ? 'Stopped.' : String((e as Error)?.message ?? e);
		} finally {
			phase = '';
			progress = '';
		}
	}
	function halt() {
		stopped = true;
		stop?.();
	}
	onDestroy(() => stop?.());

	async function insert() {
		if (!shown) return;
		phase = 'inserting';
		try {
			const tex = await library.paperLatex({ heading, result: shown.result, sources: shown.sources });
			oninsert(tex.text, `the ${heading} draft${tex.flags ? `, with ${tex.flags} flagged ${tex.flags === 1 ? 'claim' : 'claims'} marked % CHECK` : ''}`);
			open = false;
		} catch (e) {
			error = String((e as Error)?.message ?? e);
		} finally {
			phase = '';
		}
	}

	const ours = $derived(shown ? shown.sources.filter((s) => !s.key).length : 0);
</script>

<Dialog bind:open title="Draft a section" size="lg">
	<div class="body">
		<form class="form" onsubmit={(e) => { e.preventDefault(); write(); }}>
			<Input label="Heading" bind:value={heading} />
			<Textarea label="What it should cover" bind:value={notes} rows={2} placeholder="How explanations change trust in agents, and where studies disagree" />
			<div class="row">
				<Checkbox label="The library's papers in this project" bind:checked={useLibrary} />
				<Checkbox label="The recorded results" bind:checked={useResults} />
			</div>
			<div class="row">
				{#if busy && phase !== 'inserting'}<Button variant="outline" onclick={halt}>Stop</Button>{:else}<Button type="submit" disabled={!heading.trim() || (!useLibrary && !useResults) || !inWails}>{shown ? 'Draft again' : 'Draft it'}</Button>{/if}
				<span class="nd-meta" role="status" aria-live="polite">
					{#if phase === 'finding'}Finding passages…{:else if phase === 'writing'}Writing…{:else if phase === 'checking'}{progress || 'Checking claims…'}{/if}
				</span>
			</div>
			<p class="nd-meta">Each sentence cites what it draws on, and each claim is checked against those sources. Your results count as sources: a wrong number is flagged like a wrong citation.</p>
		</form>

		{#if phase === 'writing'}
			<pre class="stream">{draft}</pre>
		{:else if shown}
			{#if shown.result.refused || !shown.result.blocks.length}
				<p class="nd-meta">The model found nothing to write from these sources.</p>
			{:else}
				<div class="draft">
					<CitedText result={shown.result} sources={shown.sources} />
				</div>
				<p class="nd-meta">{tallyText(shown.result)} {ours ? `Sources ${shown.sources.length - ours + 1} to ${shown.sources.length} are your results.` : ''}{shown.model ? ` Model: ${shown.model}.` : ''}</p>
				<div class="row">
					<Button onclick={insert} disabled={busy}>Insert as LaTeX</Button>
					<span class="nd-meta">Library papers become <code>\cite</code> keys. Flagged claims keep a <code>% CHECK</code> comment.</span>
				</div>
			{/if}
		{/if}
		<p class="nd-meta msg" role="status" aria-live="polite">{#if error}<span class="err">{error}</span>{:else}{note}{/if}</p>
	</div>
</Dialog>

<style>
	.body, .form { display: grid; gap: var(--nd-space-3); }
	.form p { margin: 0; }
	.row { display: flex; flex-wrap: wrap; gap: var(--nd-space-4); align-items: center; }
	.stream { white-space: pre-wrap; font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); color: var(--nd-text-dim); margin: 0; }
	.draft { border-left: 2px solid var(--nd-line); padding-left: var(--nd-space-3); }
	code { font-family: var(--nd-font-mono); }
	.msg { min-height: 1.5em; margin: 0; }
	.err { color: var(--nd-danger); }
</style>
