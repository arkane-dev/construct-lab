<!-- The project's git repo: branch, last commit and upstream. The upstream is read from
     .git/config each time, so a remote set with the git CLI shows here too. -->
<script lang="ts">
	import { Panel, Button, Input, Readout } from '@cyberpunk-apps/neondeck';
	import { backend, type GitInfo } from './backend';
	import { workspace } from './project.svelte';

	let { root, index = '04' }: { root: string; index?: string } = $props();

	let info = $state<GitInfo | null>(null);
	let url = $state('');
	let editing = $state(false);
	let busy = $state(false);
	let error = $state('');
	let saved = $state('');

	async function load() {
		try {
			info = await backend.projectGit(root);
			if (!editing) url = info.url;
			error = '';
		} catch (e) {
			error = String((e as Error)?.message ?? e);
		}
	}

	$effect(() => {
		void root;
		editing = false;
		load();
		// Back from a terminal or the git CLI: read the config again.
		const again = () => document.visibilityState === 'visible' && load();
		window.addEventListener('focus', again);
		document.addEventListener('visibilitychange', again);
		return () => {
			window.removeEventListener('focus', again);
			document.removeEventListener('visibilitychange', again);
		};
	});

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = saved = '';
		try {
			info = await backend.setProjectUpstream(root, url);
			url = info.url;
			editing = false;
			saved = `${info.branch} now tracks ${info.remote}.`;
		} catch (e) {
			error = String((e as Error)?.message ?? e);
		} finally {
			busy = false;
		}
	}

	async function makeRepo() {
		busy = true;
		error = '';
		try {
			workspace.project = await backend.makeProjectRepo(root);
			await load();
		} catch (e) {
			error = String((e as Error)?.message ?? e);
		} finally {
			busy = false;
		}
	}
</script>

<Panel title="Git" {index} class="span-2">
	{#if info && !info.repo}
		<p>This project has no git repo yet. Making one adds its settings, code, notes and paper in a first commit. Data stays out.</p>
		<div class="row"><Button onclick={makeRepo} disabled={busy}>Make a git repo</Button></div>
	{:else if info}
		<div class="readouts">
			<Readout label="Branch" value={info.branch || '—'} />
			<Readout label="Commit" value={info.commit || 'none yet'} />
			<Readout label="Upstream" value={info.url ? (info.tracking ? info.remote : `${info.remote}, not tracked`) : 'none'} neon={!!info.url} />
		</div>
		<form onsubmit={save}>
			<Input
				label="Upstream repository"
				bind:value={url}
				oninput={() => ((editing = true), (saved = ''))}
				placeholder="git@github.com:you/project.git"
				hint={info.url ? '' : 'Where you push this project. Make an empty repository on GitHub or GitLab first.'}
			/>
			<div class="row">
				<Button type="submit" variant="outline" size="sm" disabled={busy || !url.trim() || url.trim() === info.url}>
					{info.url ? 'Change upstream' : 'Set upstream'}
				</Button>
			</div>
		</form>
		<p class="nd-meta">Set with <code>git remote</code> or <code>git push -u</code>? It shows here on its own.</p>
	{/if}
	{#if saved}<p class="nd-meta" role="status">{saved}</p>{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
</Panel>

<style>
	.readouts { display: grid; grid-template-columns: repeat(3, 1fr); gap: var(--nd-space-6); margin-bottom: var(--nd-space-5); }
	form { display: grid; gap: var(--nd-space-2); }
	.row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--nd-space-3); margin-top: var(--nd-space-3); }
	p { margin: var(--nd-space-3) 0 0; }
	.err { color: var(--nd-danger); }
</style>
