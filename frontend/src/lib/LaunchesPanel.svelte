<!-- Launches: programs started from the Code view, with their output, and a way to stop them
     or run them again from their record. -->
<script lang="ts">
	import { Panel, Button, Tag } from '@cyberpunk-apps/neondeck';
	import { onMount } from 'svelte';
	import { backend, type Launch } from '#lib';
	import { joinArgs, launchTone, started, FOCUS_LAUNCH } from './runs';

	// poke: bump it to make the panel look again (and open a launch someone asked for).
	let { root, poke = 0, onruns }: { root: string; poke?: number; onruns?: (launch: string) => void } = $props();

	let list = $state<Launch[]>([]);
	let all = $state(false);
	let open = $state<string | null>(null);
	let log = $state('');
	let offset = 0;
	let logState = $state('');
	let packages = $state<{ id: string; text: string } | null>(null);
	let msg = $state('');
	let logEl: HTMLPreElement | undefined = $state();

	const shown = $derived(all ? list : list.slice(0, 5));

	async function refresh() {
		list = await backend.launches(root).catch(() => list);
	}

	async function readLog() {
		if (!open) return;
		const id = open;
		const chunk = await backend.launchLog(root, id, offset).catch(() => null);
		if (!chunk || open !== id) return;
		offset = chunk.offset;
		logState = chunk.state;
		if (chunk.text) {
			const near = logEl ? logEl.scrollHeight - logEl.scrollTop - logEl.clientHeight < 60 : true;
			log += chunk.text;
			if (near) requestAnimationFrame(() => logEl && (logEl.scrollTop = logEl.scrollHeight));
		}
	}

	function show(id: string) {
		if (open === id) {
			open = null;
			return;
		}
		open = id;
		log = '';
		offset = 0;
		logState = '';
		packages = null;
		readLog();
	}

	async function act(f: () => Promise<unknown>, done: string) {
		msg = '';
		try {
			await f();
			msg = done;
		} catch (e) {
			msg = String((e as Error)?.message ?? e);
		}
		await refresh();
	}

	async function again(l: Launch) {
		await act(async () => {
			const n = await backend.rerunLaunch(root, l.id);
			await refresh();
			show(n.id);
		}, `Running ${l.script} again from launch ${l.id}.`);
	}

	async function showPackages(l: Launch) {
		packages = packages?.id === l.id ? null : { id: l.id, text: await backend.launchPackages(root, l.id).catch((e) => String(e)) };
	}

	$effect(() => {
		void root;
		void poke;
		refresh().then(() => {
			const want = sessionStorage.getItem(FOCUS_LAUNCH);
			if (want) {
				sessionStorage.removeItem(FOCUS_LAUNCH);
				if (open !== want) show(want);
			}
		});
	});
	onMount(() => {
		const timer = setInterval(() => {
			if (document.hidden) return;
			if (list.some((l) => l.state === 'running')) refresh();
			if (open && (logState === 'running' || logState === '')) readLog();
		}, 1000);
		return () => clearInterval(timer);
	});

	function took(l: Launch): string {
		const end = l.ended || (l.state === 'running' ? Date.now() : 0);
		if (!end) return '';
		const s = Math.round((end - l.started) / 1000);
		return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`;
	}
</script>

{#if list.length}
	<Panel title="Launches" index="L" meta={`${list.length} recorded`}>
		<ul class="launches">
			{#each shown as l (l.id)}
				<li class:open={open === l.id}>
					<div class="row">
						<Tag tone={launchTone(l.state)} pulse={l.state === 'running'}>{l.state}</Tag>
						<code class="cmd" title={`${l.script} ${joinArgs(l.args)}`}>{l.script}{l.args.length ? ' ' + joinArgs(l.args) : ''}</code>
						<span class="nd-meta">{started(l.started)}{took(l) ? ` · ${took(l)}` : ''}</span>
						{#if l.runs.length}
							<button type="button" class="link" onclick={() => onruns?.(l.id)}>{l.runs.length} {l.runs.length === 1 ? 'run' : 'runs'}</button>
						{:else}
							<span class="nd-meta">no runs</span>
						{/if}
						<span class="btns">
							<Button size="sm" variant="ghost" onclick={() => show(l.id)} aria-expanded={open === l.id}>{open === l.id ? 'Hide' : 'Output'}</Button>
							{#if l.state === 'running'}
								<Button size="sm" variant="outline" onclick={() => act(() => backend.stopLaunch(l.id), 'Stopped.')}>Stop</Button>
							{:else}
								<Button size="sm" variant="outline" onclick={() => again(l)} title="The copy of the code this launch ran, with the same arguments">Run again</Button>
							{/if}
						</span>
					</div>
					{#if open === l.id}
						<dl class="record">
							<dt>Launch</dt><dd>{l.id}{l.from ? ` (reran ${l.from})` : ''}</dd>
							<dt>Python</dt><dd>{l.python || '—'} <button type="button" class="link" onclick={() => showPackages(l)} aria-expanded={packages?.id === l.id}>packages</button></dd>
							<dt>Git</dt><dd>{l.commit ? l.commit.slice(0, 10) + (l.dirty ? ', with uncommitted changes' : '') : 'not a git repo'}</dd>
							<dt>Folder</dt><dd>{l.dir}</dd>
							{#if l.state !== 'running'}<dt>Exit code</dt><dd>{l.exitCode}</dd>{/if}
							{#if l.note}<dt>Note</dt><dd>{l.note}</dd>{/if}
						</dl>
						{#if packages?.id === l.id}<pre class="pk" aria-label="Packages at launch">{packages.text}</pre>{/if}
						<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
						<pre class="log" bind:this={logEl} tabindex="0" role="log" aria-label={`Output of ${l.script}`}>{log || (logState === 'running' ? 'Waiting for output…' : 'No output.')}</pre>
					{/if}
				</li>
			{/each}
		</ul>
		{#if list.length > 5}
			<Button size="sm" variant="ghost" onclick={() => (all = !all)}>{all ? 'Show fewer' : `Show all ${list.length}`}</Button>
		{/if}
		<p class="nd-meta" role="status" aria-live="polite">{msg}</p>
	</Panel>
{/if}

<style>
	.launches { list-style: none; margin: 0; padding: 0; display: grid; gap: 2px; }
	.launches > li { border-bottom: 1px solid var(--nd-line); padding: 0.4rem 0; }
	.row { display: flex; align-items: center; gap: var(--nd-space-3); flex-wrap: wrap; }
	.cmd { flex: 1; min-width: 10rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 0.85rem; }
	.btns { display: flex; gap: var(--nd-space-2); }
	.link { background: none; border: 0; color: var(--nd-text); font: inherit; text-decoration: underline; text-underline-offset: 3px; cursor: pointer; padding: 0; }
	.record { display: grid; grid-template-columns: auto 1fr; gap: 0.15rem 0.8rem; margin: var(--nd-space-3) 0; font-size: 0.85rem; }
	.record dt { color: var(--nd-text-dim); }
	.record dd { margin: 0; font-family: var(--nd-font-mono); overflow-wrap: anywhere; }
	.log, .pk { background: var(--nd-surface-1); padding: var(--nd-space-3); max-height: 22rem; overflow: auto; font-size: 0.8rem; margin: 0 0 var(--nd-space-2); white-space: pre-wrap; }
	.pk { max-height: 12rem; }
</style>
