<!-- Project: open or create a project, then see its layout and the Python service. -->
<script lang="ts">
	import { SectionHeader, Panel, Button, Input, Tag, Dialog, Readout } from '@cyberpunk-apps/neondeck';
	import { backend, workspace, service, openProject, createProject, closeProject } from '#lib';

	let newOpen = $state(false);
	let newName = $state('');
	let newParent = $state('');
	let health = $state('');
	let healthError = $state('');

	async function pickParent() {
		const dir = await backend.pickFolder('Where should the project folder go?');
		if (dir) newParent = dir;
	}

	async function create() {
		await createProject(newParent, newName);
		if (!workspace.error) {
			newOpen = false;
			newName = '';
		}
	}

	async function openFolder() {
		const dir = await backend.pickFolder('Open a research project folder');
		if (dir) await openProject(dir);
	}

	async function checkHealth() {
		health = healthError = '';
		try {
			health = JSON.stringify(JSON.parse(await backend.sidecarHealth()), null, 2);
		} catch (e) {
			healthError = String(e);
		}
	}

	const created = (iso: string) => new Date(iso).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' });
	const folders = [
		['research.toml', 'project settings'],
		['code/', 'your code, in git'],
		['data/', 'data, versioned by DVC'],
		['runs/', 'experiment runs and outputs'],
		['paper/', 'the LaTeX paper'],
		['notes/', 'Markdown notes']
	];
</script>

<div class="content">
	{#if workspace.project}
		{@const p = workspace.project}
		<SectionHeader index="01" zh="项目" title={p.meta.name} meta={p.path} />
		<div class="grid">
			<Panel title="Project" index="02" class="span-2">
				<div class="readouts">
					<Readout label="Created" value={created(p.meta.created)} />
					<Readout label="Git" value={p.git ? 'yes' : 'no'} neon={p.git} />
					<Readout label="Layout" value={'v' + p.meta.version} />
				</div>
				<ul class="tree" aria-label="Project folders">
					{#each folders as [name, what] (name)}
						<li><code>{name}</code><span class="nd-meta">{what}</span></li>
					{/each}
				</ul>
				{#if !p.git}
					<p class="nd-meta warn">This project has no git repo. Install git, then run <code>git init</code> in the folder.</p>
				{/if}
				<div class="row">
					<Button variant="outline" onclick={closeProject}>Close project</Button>
				</div>
			</Panel>

			<Panel title="Python service" index="03" accent="cyan">
				<p class="state" role="status" aria-live="polite">
					<Tag tone={service.status?.state === 'ready' ? 'success' : service.status?.state === 'error' ? 'danger' : 'warning'} dot>
						{service.status?.state ?? '…'}
					</Tag>
					{#if service.status?.state === 'ready'}<span class="nd-meta">127.0.0.1:{service.status.port}</span>{/if}
					{#if service.status?.state === 'starting'}<span class="nd-meta">The first start installs Python and its packages.</span>{/if}
				</p>
				{#if service.status?.error}<p class="err">{service.status.error}</p>{/if}
				<div class="row">
					<Button variant="outline" size="sm" onclick={checkHealth} disabled={service.status?.state !== 'ready'}>Check health</Button>
					<Button variant="ghost" size="sm" onclick={() => backend.sidecarRestart()}>Restart</Button>
				</div>
				{#if health}<pre>{health}</pre>{/if}
				{#if healthError}<p class="err">{healthError}</p>{/if}
				{#if service.status?.log?.length}
					<details>
						<summary class="nd-label">Log ({service.status.log.length} lines)</summary>
						<pre class="log">{service.status.log.join('\n')}</pre>
					</details>
				{/if}
			</Panel>
		</div>
	{:else}
		<SectionHeader index="01" zh="项目" title="Projects" meta="no project open" />
		<div class="grid">
			<Panel title="Start" index="02" glow>
				<p>A project is a folder with your code, data, runs, paper and notes, in one git repo.</p>
				<div class="row">
					<Button onclick={() => (newOpen = true)}>New project</Button>
					<Button variant="outline" onclick={openFolder}>Open a folder…</Button>
				</div>
				{#if workspace.error}<p class="err" role="alert">{workspace.error}</p>{/if}
			</Panel>

			<Panel title="Recent" index="03" class="span-2" meta={String(workspace.recent.length)}>
				{#if workspace.recent.length}
					<ul class="recent">
						{#each workspace.recent as r (r.path)}
							<li>
								<button class="open" onclick={() => openProject(r.path)}>
									<span class="name">{r.meta.name}</span>
									<span class="nd-meta">{r.path}</span>
								</button>
							</li>
						{/each}
					</ul>
				{:else}
					<p class="nd-meta">No projects yet.</p>
				{/if}
			</Panel>
		</div>
	{/if}
</div>

<Dialog bind:open={newOpen} title="New project" size="sm">
	<form
		id="new-project"
		onsubmit={(e) => {
			e.preventDefault();
			create();
		}}
	>
		<Input label="Name" bind:value={newName} required placeholder="Agent simulations of trust" />
		<div class="parent">
			<Input label="Folder it goes in" bind:value={newParent} required placeholder="/home/you/Research" />
			<Button type="button" variant="outline" onclick={pickParent}>Choose…</Button>
		</div>
		{#if workspace.error}<p class="err" role="alert">{workspace.error}</p>{/if}
	</form>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (newOpen = false)}>Cancel</Button>
		<Button type="submit" form="new-project" disabled={!newName.trim() || !newParent.trim()}>Create</Button>
	{/snippet}
</Dialog>

<style>
	.content { padding: var(--nd-space-10) var(--nd-gutter); }
	.grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--nd-space-5); }
	.grid :global(.span-2) { grid-column: span 2; }
	.readouts { display: grid; grid-template-columns: repeat(3, 1fr); gap: var(--nd-space-6); margin-bottom: var(--nd-space-6); }
	.row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--nd-space-3); margin-top: var(--nd-space-4); }
	.tree, .recent { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--nd-space-2); }
	.tree li { display: flex; gap: var(--nd-space-4); align-items: baseline; }
	.tree code { min-width: 9rem; color: var(--nd-accent-2); }
	.open {
		display: grid; gap: 2px; width: 100%; text-align: left; cursor: pointer;
		padding: var(--nd-space-3); background: none; color: var(--nd-text);
		border: 1px solid var(--nd-line); border-radius: 0;
	}
	.open:hover, .open:focus-visible { border-color: var(--nd-accent); background: var(--nd-accent-tint); }
	.name { font-weight: 600; }
	.state { display: flex; flex-wrap: wrap; gap: var(--nd-space-3); align-items: center; }
	.parent { display: flex; gap: var(--nd-space-3); align-items: end; margin-top: var(--nd-space-4); }
	.parent :global(:first-child) { flex: 1; }
	pre { margin-top: var(--nd-space-4); white-space: pre-wrap; word-break: break-all; }
	.log { max-height: 16rem; overflow: auto; }
	details { margin-top: var(--nd-space-4); }
	.err { color: var(--nd-danger); margin-top: var(--nd-space-3); }
	.warn { color: var(--nd-warning); margin-top: var(--nd-space-3); }
	@media (max-width: 1100px) {
		.grid { grid-template-columns: 1fr; }
		.grid :global(.span-2) { grid-column: auto; }
	}
</style>
