<!-- Analysis: the plan first, then data, tests and the report (Phase 6). The plan is written
     and locked before the data is analysed, so results can say what was planned. -->
<script lang="ts">
	import { SectionHeader, Tabs } from '@cyberpunk-apps/neondeck';
	import { workspace } from '#lib';
	import PlanView from '#lib/PlanView.svelte';
	import DataTab from '#lib/DataTab.svelte';
	import TestsTab from '#lib/TestsTab.svelte';
	import ReportTab from '#lib/ReportTab.svelte';

	const project = $derived(workspace.project);
	let tab = $state('plan');
</script>

<div class="content">
	<SectionHeader index="01" zh="分析" title="Analysis" meta={project ? (tab === 'data' ? 'analysis/datasets/' : tab === 'tests' ? 'analysis/scripts/' : tab === 'report' ? 'paper/results-draft.md' : 'analysis/plan.toml') : 'no project open'} />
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
					{#key project.path}<ReportTab root={project.path} />{/key}
				{/if}
			{/snippet}
		</Tabs>
	{/if}
</div>

<style>
	.content { padding: var(--nd-space-10) var(--nd-gutter); }
</style>
