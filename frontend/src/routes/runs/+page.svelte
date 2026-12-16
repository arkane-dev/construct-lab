<script lang="ts">
	import Planned from '#lib/Planned.svelte';
</script>

<Planned zh="实验" title="Runs" phase="Phase 5" items={['Every run recorded: commit, data versions, parameters, environment, metrics and outputs.', 'Your code logs with the normal mlflow API. The app runs its own MLflow-compatible server.', 'Compare runs, and run any of them again from its record.', 'Run on a local SLURM cluster or AWS HyperPod, with S3 for data and backup.']} />
