<!-- Ask the library: an answer from its passages, each claim cited and checked against what it cites. -->
<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { Button, Panel, Tag, Textarea } from '@cyberpunk-apps/neondeck';
	import {
		backend, library, passageHref,
		type ChatRequest, type QaResult, type QaSentence, type QaSource, type SavedAnswer, type Verdict
	} from '#lib';

	let { collection, where }: { collection: string; where: string } = $props();

	let question = $state('');
	let phase = $state<'' | 'finding' | 'writing' | 'checking'>('');
	let progress = $state('');
	let draft = $state(''); // the answer as it streams in
	let error = $state('');
	let shown = $state<{ question: string; result: QaResult; sources: QaSource[]; model: string } | null>(null);
	let history = $state<SavedAnswer[]>([]);
	let stop: (() => void) | null = null;
	let stopped = false;

	const busy = $derived(phase !== '');
	const marks: Record<Verdict, string> = {
		supported: '',
		partial: 'partly supported',
		contradicted: 'sources disagree',
		unsupported: 'not in the cited passage',
		uncited: 'no source',
		unchecked: 'not checked'
	};
	const tones: Partial<Record<Verdict, 'warning' | 'danger' | 'info'>> = {
		partial: 'warning', contradicted: 'danger', unsupported: 'danger', uncited: 'warning', unchecked: 'info'
	};

	async function loadHistory() {
		try {
			history = await library.answers(collection);
		} catch {
			history = [];
		}
	}
	onMount(loadHistory);
	$effect(() => {
		void collection;
		shown = null;
		loadHistory();
	});
	onDestroy(() => stop?.());

	/** One model call through the app (keys stay in Go). Resolves with the whole text. */
	function call(req: ChatRequest, onText?: (t: string) => void): Promise<{ text: string; model: string }> {
		return new Promise((resolve, reject) => {
			stop = backend.chat('', req, onText ?? (() => {}), (end) => {
				stop = null;
				if (end.error) reject(new Error(end.error));
				else resolve({ text: end.result.text, model: end.result.model });
			});
		});
	}

	async function ask() {
		const q = question.trim();
		if (!q || busy) return;
		error = '';
		draft = '';
		shown = null;
		stopped = false;
		try {
			phase = 'finding';
			const prep = await library.qaPrepare(q, collection);
			if (!prep.sources.length) {
				shown = { question: q, result: { refused: true, blocks: [] }, sources: [], model: '' };
				return;
			}
			phase = 'writing';
			const answer = await call(
				{ model: '', system: prep.system, messages: [{ role: 'user', text: prep.prompt }], maxTokens: 1500 },
				(t) => (draft += t)
			);
			phase = 'checking';
			const claims = await library.qaClaims(answer.text, prep.sources);
			const replies: Record<number, string> = {};
			for (const [i, c] of claims.checks.entries()) {
				if (stopped) break;
				progress = `checking claim ${i + 1} of ${claims.checks.length}`;
				replies[c.claim] = (await call({ model: '', system: c.system, messages: [{ role: 'user', text: c.prompt }], maxTokens: 400 })).text;
			}
			const result = await library.qaApply({ answer: answer.text, sources: prep.sources, replies, question: q, collection, model: answer.model });
			shown = { question: q, result, sources: prep.sources, model: answer.model };
			await loadHistory();
		} catch (e) {
			error = stopped ? 'Stopped.' : String(e instanceof Error ? e.message : e);
		} finally {
			phase = '';
			progress = '';
		}
	}

	function halt() {
		stopped = true;
		stop?.();
	}

	function show(a: SavedAnswer) {
		shown = { question: a.question, result: a.result, sources: a.sources, model: a.model };
		question = a.question;
	}

	async function forget(a: SavedAnswer) {
		await library.deleteAnswer(a.id);
		if (shown?.result.id === a.id) shown = null;
		await loadHistory();
	}

	const source = (n: number) => shown?.sources.find((s) => s.n === n);
	const flagged = (s: QaSentence) => s.verdict && s.verdict !== 'supported';
	const tallyText = (r: QaResult) => {
		if (!r.tally) return '';
		const t = r.tally;
		const total = Object.values(t).reduce((a, b) => a + b, 0);
		const parts = (Object.keys(marks) as Verdict[]).filter((v) => v !== 'supported' && t[v]).map((v) => `${t[v]} ${marks[v]}`);
		return `${total} ${total === 1 ? 'claim' : 'claims'}: ${t.supported} supported${parts.length ? ', ' + parts.join(', ') : ''}.`;
	};
	const when = (t: number) => new Date(t * 1000).toLocaleDateString(undefined, { day: 'numeric', month: 'short' });
	const snippet = (t: string) => (t.length > 300 ? t.slice(0, 300).replace(/\s+\S*$/, '') + ' …' : t);
</script>

{#snippet list(items: QaSource[])}
	<ol class="sources">
		{#each items as s (s.n)}
			<li>
				<p class="head"><span class="n">[{s.n}]</span> <span class="title">{s.title}</span> <span class="nd-meta">{s.label}</span></p>
				<blockquote>{snippet(s.text)}</blockquote>
				{#if s.page}<Button size="sm" variant="outline" href={passageHref(s.key, s.page, s.text)} aria-label={`Open at page ${s.page}: ${s.title}`}>Open at page {s.page}</Button>{/if}
			</li>
		{/each}
	</ol>
{/snippet}

<Panel title="Ask" index="02" meta={`answers from the ${where}`} padded={false}>
	<form class="form" onsubmit={(e) => { e.preventDefault(); ask(); }}>
		<Textarea label="Question" bind:value={question} rows={2} placeholder="Do LLM agents trust humans more than other agents?"
			onkeydown={(e: KeyboardEvent) => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); ask(); } }} />
		<div class="row">
			<Button type="submit" disabled={busy || !question.trim()}>Ask</Button>
			{#if busy}<Button variant="outline" onclick={halt}>Stop</Button>{/if}
			<p class="nd-meta" role="status" aria-live="polite">
				{#if phase === 'finding'}> finding passages…{:else if phase === 'writing'}> writing the answer…{:else if phase === 'checking'}> {progress || 'checking claims…'}{/if}
			</p>
		</div>
		{#if error}<p class="err" role="alert">{error}</p>{/if}
	</form>

	{#if busy && draft}
		<div class="draft" aria-busy="true"><p class="nd-meta">Draft, before checking</p><p>{draft}</p></div>
	{/if}

	{#if shown}
		<article class="answer" aria-label="Answer">
			<h3 class="q">{shown.question}</h3>
			{#if shown.result.refused}
				<p>The {where} doesn't answer this. No passage found says enough to answer it.</p>
			{:else}
				{#each shown.result.blocks as b, bi (bi)}
					{@const body = b.sentences}
					<svelte:element this={b.kind === 'li' ? 'div' : 'p'} class={b.kind === 'li' ? 'li' : ''}>
						{#if b.kind === 'li'}<span class="bullet" aria-hidden="true">›</span>{/if}
						{#each body as s, si (si)}
							<span class={['claim', flagged(s) && `v-${s.verdict}`]}>{s.text}</span>{#each s.refs as n (n)}{@const src = source(n)}<a
									class="cite"
									href={src ? passageHref(src.key, src.page, src.text) : undefined}
									title={src?.label}
									aria-label={`Source ${n}: ${src?.label ?? ''}`}>[{n}]</a
								>{/each}{#if flagged(s) && s.verdict}<span class="mark"> <Tag tone={tones[s.verdict]}>{marks[s.verdict]}</Tag></span
								>{#if s.note}<span class="note"> {s.note}</span>{/if}{/if}{' '}
						{/each}
					</svelte:element>
				{/each}
				<p class="nd-meta tally">{tallyText(shown.result)} Each claim was checked against the passages it cites.{shown.model ? ` Model: ${shown.model}.` : ''}</p>
			{/if}
		</article>

		{#if shown.sources.length && !shown.result.refused}
			{@const cited = new Set(shown.result.blocks.flatMap((b) => b.sentences.flatMap((x) => x.refs)))}
			{@const used = shown.sources.filter((x) => cited.has(x.n))}
			{@const rest = shown.sources.filter((x) => !cited.has(x.n))}
			<h3 class="sub">Sources cited</h3>
			{@render list(used)}
			{#if rest.length}
				<details class="rest">
					<summary class="sub">Also retrieved, not cited ({rest.length})</summary>
					{@render list(rest)}
				</details>
			{/if}
		{/if}
	{/if}

	{#if history.length}
		<h3 class="sub">Earlier questions</h3>
		<ul class="history">
			{#each history as a (a.id)}
				<li>
					<button class="link" onclick={() => show(a)}>{a.question}</button>
					<span class="nd-meta">{when(a.created)}</span>
					<button class="x" onclick={() => forget(a)} aria-label={`Delete the answer to: ${a.question}`}>×</button>
				</li>
			{/each}
		</ul>
	{/if}
</Panel>

<style>
	.form { display: grid; gap: var(--nd-space-3); padding: var(--nd-space-4); border-bottom: 1px solid var(--nd-line); }
	.row { display: flex; gap: var(--nd-space-3); align-items: center; }
	.row p { margin: 0; }
	.err { color: var(--nd-danger); margin: 0; }
	.draft { padding: var(--nd-space-3) var(--nd-space-4); border-bottom: 1px solid var(--nd-line); color: var(--nd-text-dim); white-space: pre-wrap; }
	.draft p { margin: 0 0 var(--nd-space-2); }
	.answer { padding: var(--nd-space-4); line-height: 1.65; }
	.q { margin: 0 0 var(--nd-space-3); font-size: var(--nd-text-md); }
	.answer p, .answer .li { margin: 0 0 var(--nd-space-3); }
	.li { position: relative; padding-left: 1.25em; }
	.li > .bullet { position: absolute; left: 0; color: var(--nd-accent); }
	.cite { font-size: 0.85em; margin-left: 0.15em; text-decoration: none; white-space: nowrap; }
	.cite:hover, .cite:focus-visible { text-decoration: underline; }
	.claim.v-partial, .claim.v-uncited { text-decoration: underline wavy var(--nd-warning); text-underline-offset: 3px; }
	.claim.v-contradicted, .claim.v-unsupported { text-decoration: underline wavy var(--nd-danger); text-underline-offset: 3px; }
	.mark { margin-left: 0.4em; }
	.mark :global(.nd-tag) { vertical-align: 0.1em; }
	.note { color: var(--nd-text-dim); font-style: italic; }
	.tally { margin-top: var(--nd-space-3); }
	.sub { margin: 0; padding: var(--nd-space-3) var(--nd-space-4); font-size: var(--nd-text-sm); letter-spacing: 0.1em; text-transform: uppercase; border-top: 1px solid var(--nd-line); }
	.sources { list-style: none; margin: 0; padding: 0 var(--nd-space-4) var(--nd-space-3); }
	.sources li { padding: var(--nd-space-2) 0 var(--nd-space-3); border-bottom: 1px solid var(--nd-line); }
	.head { margin: 0 0 var(--nd-space-1); display: flex; flex-wrap: wrap; gap: var(--nd-space-2); align-items: baseline; }
	.n { color: var(--nd-accent); }
	.title { font-weight: 600; }
	blockquote { margin: 0 0 var(--nd-space-2); padding-left: var(--nd-space-3); border-left: 2px solid var(--nd-line); color: var(--nd-text-dim); }
	.rest > summary { cursor: pointer; }
	.history { list-style: none; margin: 0; padding: 0 var(--nd-space-4) var(--nd-space-4); }
	.history li { display: flex; gap: var(--nd-space-3); align-items: center; min-height: 32px; }
	.link { background: none; border: 0; padding: 4px 0; color: var(--nd-text); text-align: left; cursor: pointer; flex: 1; font: inherit; min-height: 24px; }
	.link:hover, .link:focus-visible { color: var(--nd-accent); text-decoration: underline; }
	.x { background: none; border: 0; color: var(--nd-text-mute); cursor: pointer; min-width: 24px; min-height: 24px; font-size: 1.1rem; }
	.x:hover, .x:focus-visible { color: var(--nd-danger); }
</style>
