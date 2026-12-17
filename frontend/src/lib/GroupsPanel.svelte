<!-- Topic groups for a collection: build them, then browse each group's papers. -->
<script lang="ts">
	import { onDestroy } from 'svelte';
	import { Button, Panel, Tag } from '@cyberpunk-apps/neondeck';
	import { library, authorsShort, complete, type Group, type Groups, type Paper } from '#lib';

	let {
		collection,
		papers,
		selected = '',
		onselect
	}: { collection: string; papers: Paper[]; selected?: string; onselect: (p: Paper) => void } = $props();

	let data = $state<Groups | null>(null);
	let error = $state('');
	let timer: ReturnType<typeof setTimeout> | undefined;
	let naming = $state('');
	let nameNote = $state('');
	let stopNaming: (() => void) | null = null;
	let stopped = false;

	const byKey = $derived(new Map(papers.map((p) => [p.key, p])));
	const top = $derived(data?.groups.filter((g) => g.level === 0) ?? []);
	const children = (id: string) => data?.groups.filter((g) => g.parent === id) ?? [];
	const ungrouped = $derived(papers.filter((p) => !top.some((g) => g.papers.some((x) => x.key === p.key))));
	const running = $derived(data?.job.state === 'running');

	async function load() {
		clearTimeout(timer);
		try {
			data = await library.groups(collection);
			error = data.job.state === 'error' ? data.job.error : '';
			if (data.job.state === 'running') timer = setTimeout(load, 1000);
			else if (justBuilt && data.job.state === 'done') {
				justBuilt = false;
				nameAll(false);
			}
		} catch (e) {
			error = String(e);
		}
	}

	$effect(() => {
		void collection;
		load();
	});
	onDestroy(() => clearTimeout(timer));

	let justBuilt = false;
	async function build() {
		justBuilt = true;
		await library.buildGroups(collection);
		await load();
	}

	/** Name groups with the default model: new or changed groups, or all of them when forced. */
	async function nameAll(force: boolean) {
		if (naming) return;
		nameNote = '';
		stopped = false;
		try {
			const { todo } = await library.groupsToName(collection, force);
			if (!todo.length) return;
			const replies: Record<string, string> = {};
			let model = '';
			for (const [i, t] of todo.entries()) {
				if (stopped) break;
				naming = `naming group ${i + 1} of ${todo.length}`;
				const c = complete({ model: '', system: t.system, messages: [{ role: 'user', text: t.prompt }], maxTokens: 300 });
				stopNaming = c.stop;
				const r = await c.done;
				replies[t.id] = r.text;
				model = r.model;
			}
			const out = await library.saveGroupNames(collection, replies, model);
			if (out.failed.length) nameNote = `${out.failed.length} ${out.failed.length === 1 ? 'group' : 'groups'} could not be named. Try again.`;
		} catch (e) {
			const msg = e instanceof Error ? e.message : String(e);
			nameNote = msg === 'stopped' ? '' : `Groups keep their key phrases as names. The model didn't answer: ${msg}`;
		} finally {
			naming = '';
			stopNaming = null;
			await load();
		}
	}
	function stopNames() {
		stopped = true;
		stopNaming?.();
	}
	onDestroy(() => stopNaming?.());

	const title = (g: Group) => g.name || g.label;
	const unnamed = $derived(top.some((g) => g.papers.length && !g.name));

	const when = (t: number) => new Date(t * 1000).toLocaleString();
	const tooFew = $derived(papers.length < 3);
</script>

<Panel title="Groups" index="02" meta={data?.built ? `${top.length} groups` : ''} padded={false}>
	<div class="head">
		<p class="nd-meta" role="status" aria-live="polite">
			{#if running}
				&gt; {data?.job.step || 'building'}…
			{:else if naming}
				&gt; {naming}…
			{:else if data?.built}
				Built {when(data.built)} from {data.papers} papers in {data.seconds} s.{data.stale ? ' Papers have changed since.' : ''}
			{:else if tooFew}
				Groups need at least 3 papers.
			{:else}
				Find topics shared across these papers. The first build reads every paper and takes a while.
			{/if}
		</p>
		<span class="acts">
			{#if naming}
				<Button size="sm" variant="outline" onclick={stopNames}>Stop</Button>
			{:else if data?.built && top.length}
				<Button size="sm" variant="outline" onclick={() => nameAll(!unnamed)} disabled={running}>{unnamed ? 'Name groups' : 'Rename groups'}</Button>
			{/if}
			<Button size="sm" variant={data?.built && !data.stale ? 'outline' : 'primary'} onclick={build} disabled={running || tooFew || !!naming}>
				{data?.built ? 'Rebuild groups' : 'Build groups'}
			</Button>
		</span>
	</div>
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	{#if nameNote}<p class="note" role="status">{nameNote}</p>{/if}

	{#if data?.built}
		<ol class="groups">
			{#each top as g (g.id)}
				<li class="group">
					<h3 class="label">{title(g)}</h3>
					{#if g.summary}<p class="summary">{g.summary}</p>{/if}
					<p class="phrases">
						{#each g.phrases.slice(g.name ? 0 : 3, g.name ? 6 : 8) as ph (ph)}<Tag>{ph}</Tag>{/each}
					</p>
					<ul class="papers" aria-label={`Papers in ${title(g)}`}>
						{#each g.papers as x (x.key)}
							{@const p = byKey.get(x.key)}
							{#if p}
								<li>
									<button class="paper" class:on={selected === p.key} aria-pressed={selected === p.key} onclick={() => onselect(p)}>
										<span class="title">{p.title || p.key}</span>
										<span class="nd-meta">{authorsShort(p.authors)}{p.year ? ` · ${p.year}` : ''} · {Math.round(x.share * 100)}% of the paper</span>
									</button>
								</li>
							{/if}
						{/each}
					</ul>
					{#if children(g.id).length}
						<details>
							<summary class="nd-meta">{children(g.id).length} {children(g.id).length === 1 ? 'subgroup' : 'subgroups'}</summary>
							<ul class="subs">
								{#each children(g.id) as c (c.id)}
									<li>
										<strong>{title(c)}</strong>
										<span class="nd-meta">{c.papers.map((x) => byKey.get(x.key)?.key ?? x.key).join(', ')}</span>
									</li>
								{/each}
							</ul>
						</details>
					{/if}
				</li>
			{/each}
		</ol>
		{#if ungrouped.length}
			<details class="ungrouped">
				<summary class="nd-meta">{ungrouped.length} {ungrouped.length === 1 ? 'paper' : 'papers'} in no group</summary>
				<ul class="papers">
					{#each ungrouped as p (p.key)}
						<li>
							<button class="paper" class:on={selected === p.key} aria-pressed={selected === p.key} onclick={() => onselect(p)}>
								<span class="title">{p.title || p.key}</span>
							</button>
						</li>
					{/each}
				</ul>
			</details>
		{/if}
	{/if}
</Panel>

<style>
	.head { display: flex; gap: var(--nd-space-4); align-items: center; justify-content: space-between; padding: var(--nd-space-4); border-bottom: 1px solid var(--nd-line); }
	.head p { margin: 0; }
	.acts { display: flex; gap: var(--nd-space-2); flex-shrink: 0; }
	.summary { margin: 0 0 var(--nd-space-3); color: var(--nd-text-dim); }
	.note { color: var(--nd-warning); padding: var(--nd-space-2) var(--nd-space-4) 0; margin: 0; }
	.groups { list-style: none; margin: 0; padding: 0; max-height: calc(100vh - 22rem); overflow: auto; }
	.group { padding: var(--nd-space-4); border-bottom: 1px solid var(--nd-line); }
	.label { margin: 0 0 var(--nd-space-2); font-size: var(--nd-text-md); color: var(--nd-accent-2); }
	.phrases { display: flex; flex-wrap: wrap; gap: var(--nd-space-2); margin: 0 0 var(--nd-space-3); }
	.papers { list-style: none; margin: 0; padding: 0; display: grid; gap: 2px; }
	.paper {
		display: grid; gap: 2px; width: 100%; text-align: left; cursor: pointer; padding: var(--nd-space-2) var(--nd-space-3);
		background: none; color: var(--nd-text); border: 0; border-left: 2px solid var(--nd-line);
	}
	.paper:hover { box-shadow: inset 0 0 0 1px var(--nd-line-strong, var(--nd-text-dim)); }
	.paper:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: -2px; }
	.paper.on { border-left: 4px solid var(--nd-accent); }
	.paper.on .title { color: var(--nd-accent); }
	.title { font-weight: 600; }
	details { margin-top: var(--nd-space-3); }
	summary { cursor: pointer; }
	.subs { margin: var(--nd-space-2) 0 0; padding-left: var(--nd-space-5); display: grid; gap: var(--nd-space-2); }
	.subs li { display: grid; }
	.ungrouped { padding: var(--nd-space-4); }
	.err { color: var(--nd-danger); padding: 0 var(--nd-space-4); }
</style>
