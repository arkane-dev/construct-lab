<!-- Analysis: the plan first, then data, tests and the report (Phase 6). The plan is written
     and locked before the data is analysed, so results can say what was planned. -->
<script lang="ts">
	import { SectionHeader, Panel, Tabs, Tag } from '@cyberpunk-apps/neondeck';
	import { workspace } from '#lib';
	import PlanView from '#lib/PlanView.svelte';
	import DataTab from '#lib/DataTab.svelte';
	import TestsTab from '#lib/TestsTab.svelte';

	const project = $derived(workspace.project);
	let tab = $state('plan');
	const later: Record<string, { phase: string; items: string[] }> = {
		report: { phase: 'Phase 6d', items: ['Every analysis run, listed, including ones you dropped.', 'Results that match a locked hypothesis are confirmatory. The rest are exploratory.', 'A Results draft for the paper, null results included, with a table of changes from the plan.'] }
	};
</script>

<div class="content">
	<SectionHeader index="01" zh="分析" title="Analysis" meta={project ? (tab === 'data' ? 'analysis/datasets/' : tab === 'tests' ? 'analysis/scripts/' : 'analysis/plan.toml') : 'no project open'} />
	{#if !project}
		<p>Open a project on the Project page first.</p>
	{:else}
		<Tabs
			label="Analysis"
			bind:value={tab}
			items={[{ value: 'plan', label: 'Plan' }, { value: 'data', label: 'Data' }, { value: 'tests', label: 'Tests' }, { value: 'report', label: 'Report' }]}
		>
			{#snippet children(v)}
				{#if v === 'plan'}
					{#key project.path}<PlanView root={project.path} />{/key}
				{:else if v === 'data'}
					{#key project.path}<DataTab root={project.path} />{/key}
				{:else if v === 'tests'}
					{#key project.path}<TestsTab root={project.path} />{/key}
				{:else}
					<Panel title="Planned" index="02">
						<p><Tag tone="info">{later[v].phase}</Tag></p>
						<ul>{#each later[v].items as item (item)}<li>{item}</li>{/each}</ul>
					</Panel>
				{/if}
			{/snippet}
		</Tabs>
	{/if}
</div>

<style>
	.content { padding: var(--nd-space-10) var(--nd-gutter); }
	ul { margin: var(--nd-space-4) 0 0; padding-left: 1.2rem; display: grid; gap: var(--nd-space-2); max-width: 48rem; }
</style>
