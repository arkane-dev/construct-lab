<!-- The project's git repo: commit, push and pull, and the upstream. The upstream is read from
     .git/config each time, so a remote set with the git CLI shows here too. -->
<script lang="ts">
	import { Panel, Button, Input, Readout } from '@cyberpunk-apps/neondeck';
	import { backend, type GitInfo, type TokenInfo } from './backend';
	import { workspace } from './project.svelte';

	let { root, index = '04' }: { root: string; index?: string } = $props();

	let info = $state<GitInfo | null>(null);
	let url = $state('');
	let editing = $state(false);
	let busy = $state(false);
	let error = $state('');
	let saved = $state('');
	let message = $state('');
	let token = $state('');
	let tokenInfo = $state<TokenInfo>({ host: '', saved: false, kind: '' });

	// Go errors start lower case with no full stop. The panel shows them as sentences.
	const say = (e: unknown) => {
		const s = String((e as Error)?.message ?? e).trim();
		return s.charAt(0).toUpperCase() + s.slice(1) + (/[.!?]$/.test(s) ? '' : '.');
	};
	const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? '' : 's'}`;

	// Where the branch stands against its upstream, as of the last push or pull.
	let syncState = $derived.by(() => {
		if (!info?.url) return '';
		if (!info.tracking) return `${info.branch} doesn't track ${info.remote} yet. Set the upstream to fix that.`;
		if (!info.synced) return `Never pushed to ${info.remote}.`;
		const parts = [info.ahead && `${plural(info.ahead, 'commit')} to push`, info.behind && `${plural(info.behind, 'commit')} to pull`].filter(Boolean);
		return parts.length ? `${parts.join(', ')}.`.replace(/^./, (c) => c.toUpperCase()) : `Up to date with ${info.remote}, as of the last push or pull.`;
	});

	async function load() {
		try {
			info = await backend.projectGit(root);
			if (!editing) url = info.url;
			tokenInfo = info.url ? await backend.gitTokenHost(info.url) : { host: '', saved: false, kind: '' };
			error = '';
		} catch (e) {
			error = say(e);
		}
	}

	// run does one git action, with the buttons off while it runs.
	async function run(what: () => Promise<GitInfo>, done: (i: GitInfo) => string) {
		busy = true;
		error = saved = '';
		try {
			const before = info;
			info = await what();
			saved = done(before ?? info);
			tokenInfo = info.url ? await backend.gitTokenHost(info.url) : tokenInfo;
		} catch (e) {
			const why = say(e);
			await load(); // load clears the error, so it's set after
			error = why;
		} finally {
			busy = false;
		}
	}

	function commit(e: SubmitEvent) {
		e.preventDefault();
		run(
			() => backend.commitProject(root, message),
			(b) => ((message = ''), `Committed ${plural(b.changes, 'file')}.`)
		);
	}
	const push = () => run(() => backend.pushProject(root), (b) => (b.ahead ? `Pushed ${plural(b.ahead, 'commit')}.` : 'Pushed. The upstream is up to date.'));
	const pull = () =>
		run(
			() => backend.pullProject(root),
			(b) => (info && info.commit !== b.commit ? `Pulled. Now at ${info.commit}.` : 'Nothing new upstream.')
		);

	async function saveToken(e: SubmitEvent) {
		e.preventDefault();
		await setToken(token);
	}
	async function setToken(t: string) {
		if (!info) return;
		busy = true;
		error = saved = '';
		try {
			await backend.saveGitToken(info.url, '', t);
			token = '';
			tokenInfo = await backend.gitTokenHost(info.url);
			saved = t ? `Token saved for ${tokenInfo.host}.` : `Token removed for ${tokenInfo.host}.`;
		} catch (e) {
			error = say(e);
		} finally {
			busy = false;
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
			tokenInfo = await backend.gitTokenHost(info.url);
			saved = `${info.branch} now tracks ${info.remote}.`;
		} catch (e) {
			error = say(e);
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
			error = say(e);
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
			<Readout size="sm" label="Branch" value={info.branch || '—'} />
			<Readout size="sm" label="Commit" value={info.commit || 'none yet'} />
			<Readout size="sm" label="Changes" value={info.changes ? plural(info.changes, 'file') : 'none'} />
			<Readout size="sm" label="Upstream" value={info.url ? info.remote : 'none'} />
		</div>
		{#if syncState}<p class="nd-meta sync">{syncState}</p>{/if}

		<form onsubmit={commit}>
			<Input label="Commit message" bind:value={message} placeholder="What changed, in a few words" />
			<div class="row">
				<Button type="submit" size="sm" disabled={busy || !info.changes || !message.trim()}>
					{info.changes ? `Commit ${plural(info.changes, 'file')}` : 'Nothing to commit'}
				</Button>
				{#if info.url}
					<Button type="button" variant="outline" size="sm" onclick={push} disabled={busy || !info.commit}>
						{info.ahead ? `Push ${plural(info.ahead, 'commit')}` : 'Push'}
					</Button>
					<Button type="button" variant="outline" size="sm" onclick={pull} disabled={busy || !info.synced}>Pull</Button>
				{/if}
			</div>
		</form>
		{#if info.data}
			<p class="nd-meta">{plural(info.data, 'changed file')} in data/ {info.data === 1 ? 'stays' : 'stay'} out of git. Data can be large, so it goes in through DVC.</p>
		{/if}
		{#if info.url && !info.synced}
			<p class="nd-meta">Pull opens after the first push.</p>
		{/if}

		<form onsubmit={save} class="gap">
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

		{#if tokenInfo.host}
			<form onsubmit={saveToken} class="gap">
				{#if tokenInfo.saved}
					<p>A token is saved for {tokenInfo.host}.</p>
					<div class="row"><Button type="button" variant="outline" size="sm" onclick={() => setToken('')} disabled={busy}>Remove token</Button></div>
				{:else}
					<Input
						label={`Access token for ${tokenInfo.host}`}
						type="password"
						bind:value={token}
						autocomplete="off"
						hint="Needed to push over https, unless git already has a login for this host. It stays on this machine, readable only by you."
					/>
					<div class="row"><Button type="submit" variant="outline" size="sm" disabled={busy || !token.trim()}>Save token</Button></div>
				{/if}
			</form>
		{:else if tokenInfo.kind === 'ssh'}
			<p class="nd-meta">An SSH upstream uses your SSH key: the one in ssh-agent, or one in ~/.ssh with no passphrase.</p>
		{/if}
	{/if}
	{#if saved}<p class="nd-meta" role="status">{saved}</p>{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
</Panel>

<style>
	.readouts { display: grid; grid-template-columns: repeat(4, 1fr); gap: var(--nd-space-6); margin-bottom: var(--nd-space-5); }
	.sync { margin: 0 0 var(--nd-space-5); }
	form { display: grid; gap: var(--nd-space-2); }
	.gap { margin-top: var(--nd-space-6); }
	.row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--nd-space-3); margin-top: var(--nd-space-3); }
	p { margin: var(--nd-space-3) 0 0; }
	.err { color: var(--nd-danger); }
</style>
