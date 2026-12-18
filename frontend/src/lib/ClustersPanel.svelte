<!-- Slurm clusters for launches: add, edit, test the connection. The app uses the system's ssh,
     so hosts from ~/.ssh/config, keys and the agent work as in a terminal. -->
<script lang="ts">
	import { Panel, Button, Input, Tag } from '@cyberpunk-apps/neondeck';
	import { backend, prefs, savePrefs, type Cluster, type ClusterCheck } from '#lib';

	let checks = $state<Record<string, { busy: boolean; r: ClusterCheck | null; error: string }>>({});
	let saved = $state(false);
	const clusters = $derived(prefs.value?.clusters ?? []);

	function add() {
		if (!prefs.value) return;
		const id = `cluster-${Math.random().toString(36).slice(2, 8)}`;
		const c = { id, name: 'Cluster', host: '', port: 0, keyFile: '', workDir: '', partition: '', account: '', setup: '' } as Cluster;
		prefs.value.clusters = [...clusters, c];
	}

	async function remove(id: string) {
		if (!prefs.value) return;
		prefs.value.clusters = clusters.filter((c) => c.id !== id);
		await save();
	}

	async function save() {
		if (prefs.value) for (const c of prefs.value.clusters ?? []) c.port = Number(c.port) || 0;
		await savePrefs();
		saved = true;
		setTimeout(() => (saved = false), 1500);
	}

	async function check(c: Cluster) {
		checks[c.id] = { busy: true, r: null, error: '' };
		try {
			checks[c.id] = { busy: false, r: await backend.checkCluster({ ...c, port: Number(c.port) || 0 } as Cluster), error: '' };
		} catch (e) {
			checks[c.id] = { busy: false, r: null, error: String((e as Error)?.message ?? e) };
		}
	}
</script>

<Panel title="Clusters" index="04">
	<p class="nd-meta hint">
		Slurm clusters for launches. The app connects with this machine's <code>ssh</code>, so a host alias from <code>~/.ssh/config</code>, your keys
		and the agent all work. The login must not ask for a password. Each job gets an environment with the launch's packages, made with
		<code>uv</code> when the cluster has it.
	</p>

	{#each clusters as c (c.id)}
		{@const t = checks[c.id]}
		<fieldset class="cluster">
			<legend><Tag tone="accent-2">Slurm</Tag></legend>
			<div class="fields">
				<Input label="Name" bind:value={c.name} />
				<Input label="SSH host" bind:value={c.host} placeholder="an alias, or user@login.cluster.edu" />
				<Input label="Port" type="number" bind:value={c.port} placeholder="22" />
				<Input label="Key file (optional)" bind:value={c.keyFile} placeholder="ssh's default keys and agent" />
				<Input label="Work folder on the cluster" bind:value={c.workDir} placeholder="~/research-companion" />
				<Input label="Default partition" bind:value={c.partition} placeholder="the cluster's default" />
				<Input label="Account (optional)" bind:value={c.account} placeholder="sbatch --account" />
			</div>
			<label class="setup">
				<span class="nd-label">Before each job</span>
				<textarea bind:value={c.setup} rows="2" spellcheck="false" placeholder="module load cuda/12.4"></textarea>
			</label>
			<div class="row">
				<Button size="sm" variant="outline" onclick={() => check(c)} disabled={t?.busy || !c.host}>Test connection</Button>
				<Button size="sm" variant="danger" onclick={() => remove(c.id)}>Remove</Button>
				<span class="nd-meta" role="status" aria-live="polite">
					{#if t?.busy}&gt; connecting…
					{:else if t?.error}<span class="err">{t.error}</span>
					{:else if t?.r}{t.r.problems.length ? 'Connected, with problems.' : 'Connected.'}
					{/if}
				</span>
			</div>
			{#if t?.r}
				<dl class="found">
					<dt>Slurm</dt><dd>{t.r.slurm || 'not found'}</dd>
					<dt>Partitions</dt><dd>{t.r.partitions.join(', ') || 'none listed'}</dd>
					<dt>uv</dt><dd>{t.r.uv || 'not found: jobs use python3 -m venv'}</dd>
					<dt>Python</dt><dd>{t.r.python || 'not found'}</dd>
					<dt>Machine</dt><dd>{t.r.arch}, home {t.r.home}</dd>
				</dl>
				{#each t.r.problems as p (p)}<p class="err">{p}</p>{/each}
			{/if}
		</fieldset>
	{/each}

	<div class="row add">
		<Button size="sm" variant="outline" onclick={add}>Add a Slurm cluster</Button>
	</div>
	<div class="row">
		<Button onclick={save}>Save</Button>
		{#if saved}<Tag tone="success" dot>saved</Tag>{/if}
	</div>
</Panel>

<style>
	.hint { margin: 0 0 var(--nd-space-5); }
	.cluster { border: 1px solid var(--nd-line-strong); margin: 0 0 var(--nd-space-5); padding: var(--nd-space-4); }
	legend { padding: 0 var(--nd-space-2); }
	.fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr)); gap: var(--nd-space-4); }
	.setup { display: grid; gap: var(--nd-space-2); margin-top: var(--nd-space-4); }
	textarea { background: var(--nd-surface-1); color: var(--nd-text); border: 1px solid var(--nd-line-strong); font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); padding: var(--nd-space-2); resize: vertical; }
	textarea:focus-visible { outline: 2px solid var(--nd-focus); outline-offset: 1px; }
	.row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--nd-space-3); margin-top: var(--nd-space-4); }
	.add { margin-bottom: var(--nd-space-2); }
	.found { display: grid; grid-template-columns: auto 1fr; gap: 0.15rem 0.8rem; margin: var(--nd-space-3) 0 0; font-size: 0.85rem; }
	.found dt { color: var(--nd-text-dim); }
	.found dd { margin: 0; font-family: var(--nd-font-mono); overflow-wrap: anywhere; }
	.err { color: var(--nd-danger); margin: var(--nd-space-2) 0 0; }
</style>
