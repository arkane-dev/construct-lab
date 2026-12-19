<!-- How an analysis stands against the locked plan, as a tag: confirmatory for H1, an
     interim look, or exploratory. -->
<script lang="ts">
	import { Tag } from '@cyberpunk-apps/neondeck';
	import type { AnalysisRecord } from './backend';

	let { rec }: { rec: AnalysisRecord } = $props();
	const tone = $derived(rec.deleted || rec.dropped ? 'muted' : rec.status === 'confirmatory' ? 'success' : rec.status === 'interim' ? 'info' : 'warning');
	const label = $derived(
		rec.deleted
			? 'deleted'
			: rec.status === 'confirmatory'
				? `confirmatory ${rec.hypothesis}`
				: rec.status === 'interim'
					? `interim look ${rec.hypothesis}`
					: 'exploratory'
	);
</script>

<Tag {tone}>{label}</Tag>
