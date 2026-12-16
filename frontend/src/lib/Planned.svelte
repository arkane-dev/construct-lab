<!-- A view that a later phase builds. Says what it will do, so the shell reads as a plan. -->
<script lang="ts">
	import { SectionHeader, Panel, Tag } from '@cyberpunk-apps/neondeck';
	import { workspace } from '#lib';

	interface Props {
		zh: string;
		title: string;
		phase: string;
		items: string[];
	}
	let { zh, title, phase, items }: Props = $props();
</script>

<div class="content">
	<SectionHeader index="01" {zh} {title} meta={workspace.project?.meta.name ?? 'no project open'} />
	<Panel title="Planned" index="02">
		<p><Tag tone="info">{phase}</Tag></p>
		<ul>
			{#each items as item (item)}<li>{item}</li>{/each}
		</ul>
	</Panel>
</div>

<style>
	.content { padding: var(--nd-space-10) var(--nd-gutter); max-width: 48rem; }
	ul { margin: var(--nd-space-4) 0 0; padding-left: 1.2rem; display: grid; gap: var(--nd-space-2); }
</style>
