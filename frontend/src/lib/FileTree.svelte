<!-- One folder of the project, listed on demand. Folders expand in place; files open in the editor. -->
<script lang="ts">
	import { backend, type FileEntry } from './backend';
	import FileTree from './FileTree.svelte';

	interface Props {
		root: string;
		dir: string;
		selected: string;
		/** Bumped by the parent to reload every open folder. */
		version: number;
		onselect: (e: FileEntry) => void;
		onopen: (e: FileEntry) => void;
		depth?: number;
	}
	let { root, dir, selected, version, onselect, onopen, depth = 0 }: Props = $props();

	let entries = $state<FileEntry[]>([]);
	let error = $state('');
	let expanded = $state<Record<string, boolean>>({});

	$effect(() => {
		void version;
		backend.listDir(root, dir).then(
			(x) => { entries = x; error = ''; },
			(e) => (error = String(e?.message ?? e))
		);
	});

	function click(e: FileEntry) {
		onselect(e);
		if (e.dir) expanded[e.path] = !expanded[e.path];
		else onopen(e);
	}
</script>

{#if error}<p class="nd-meta err">{error}</p>{/if}
<ul class:top={depth === 0}>
	{#each entries as e (e.path)}
		<li>
			<button
				class="item"
				class:on={selected === e.path}
				style="padding-left: calc({depth} * 0.9rem + 0.5rem)"
				aria-expanded={e.dir ? !!expanded[e.path] : undefined}
				aria-current={selected === e.path ? 'true' : undefined}
				onclick={() => click(e)}
			>
				<span class="icon" aria-hidden="true">{e.dir ? (expanded[e.path] ? '▾' : '▸') : '·'}</span>{e.name}{e.dir ? '/' : ''}
			</button>
			{#if e.dir && expanded[e.path]}
				<FileTree {root} dir={e.path} {selected} {version} {onselect} {onopen} depth={depth + 1} />
			{/if}
		</li>
	{/each}
</ul>

<style>
	ul { list-style: none; margin: 0; padding: 0; }
	.item {
		display: flex; gap: 0.4rem; align-items: center; width: 100%; min-height: 26px; text-align: left; cursor: pointer;
		background: none; border: 0; border-left: 2px solid transparent; color: var(--nd-text);
		font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); padding-right: 0.5rem; white-space: nowrap;
	}
	.item:hover { box-shadow: inset 0 0 0 1px var(--nd-line-strong, var(--nd-text-dim)); }
	.item:focus-visible { outline: 2px solid var(--nd-accent); outline-offset: -2px; }
	.item.on { border-left-color: var(--nd-accent); color: var(--nd-accent); }
	.icon { width: 0.8rem; color: var(--nd-text-dim); }
	.err { color: var(--nd-danger); padding: 0 0.5rem; }
</style>
