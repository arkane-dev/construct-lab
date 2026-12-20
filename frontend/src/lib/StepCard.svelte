<!-- One cleaning step in a dataset: its fields, what it did to the rows, and its error. -->
<script lang="ts">
	import { Button, Input, Select, Textarea, Checkbox, Tag } from '@cyberpunk-apps/neondeck';
	import type { DataStep } from './backend';
	import { stepKinds, exprHelp, rulesText, parseRules, listText, parseList, stepLine } from './data';

	interface Result { rows_before: number; rows_after: number; error: string; skipped: boolean }
	let {
		step = $bindable(),
		n,
		count,
		result,
		columns,
		datasets,
		onmove,
		onremove
	}: {
		step: DataStep;
		n: number;
		count: number;
		result: Result | undefined;
		columns: string[];
		datasets: string[]; // the project's other datasets, for a merge
		onmove: (by: number) => void;
		onremove: () => void;
	} = $props();

	const kindName = $derived(stepKinds.find((k) => k.value === step.kind)?.label ?? step.kind);
	const id = $derived(`step-${n}`);
	// Only filters drop rows. A reshape folds them together, and a merge can add some.
	const drops = $derived(step.kind === 'filter' || step.kind === 'drop_missing');
	const dropped = $derived(drops && result && !result.error && !result.skipped ? result.rows_before - result.rows_after : 0);
</script>

<li class="step" class:off={step.off} class:bad={!!result?.error} aria-labelledby={`${id}-h`}>
	<div class="head">
		<h3 id={`${id}-h`}><span class="n">{n}.</span> {kindName}</h3>
		<div class="state" aria-live="polite">
			{#if result?.error}<Tag tone="danger">error</Tag>
			{:else if step.off}<Tag tone="muted">off</Tag>
			{:else if result?.skipped}<Tag tone="muted">not run</Tag>
			{:else if result}<span class="nd-meta">{result.rows_before} → {result.rows_after} rows{dropped ? ` (${dropped} dropped)` : ''}</span>{/if}
		</div>
		<div class="tools">
			<Button type="button" variant="ghost" size="sm" disabled={n === 1} onclick={() => onmove(-1)} aria-label={`Move step ${n} up`}>↑</Button>
			<Button type="button" variant="ghost" size="sm" disabled={n === count} onclick={() => onmove(1)} aria-label={`Move step ${n} down`}>↓</Button>
			<Button type="button" variant="ghost" size="sm" onclick={onremove} aria-label={`Remove step ${n}: ${stepLine(step)}`}>Remove</Button>
		</div>
	</div>
	{#if result?.error}<p class="err" role="alert">Step {n}: {result.error}. The steps after it didn't run.</p>{/if}

	<div class="fields">
		{#if step.kind === 'compute'}
			<Input label="New variable" bind:value={step.target} placeholder="score" />
			<div class="wide"><Input label="Expression" bind:value={step.expr} placeholder="mean(q1, q2, q3)" hint={exprHelp} /></div>
		{:else if step.kind === 'recode'}
			<Select label="Variable" bind:value={step.source} options={[{ value: '', label: 'Pick one' }, ...columns.map((c) => ({ value: c, label: c }))]} />
			<Input label="Into" bind:value={step.target} placeholder="the same variable" hint="A new name keeps the original." />
			<Textarea
				label="Rules"
				rows={4}
				value={rulesText(step.rules)}
				onchange={(e) => (step.rules = parseRules(e.currentTarget.value))}
				placeholder={'1..2 = 1\n3 = 2\n4..5 = 3\nmissing = 0'}
				hint="One a line: from = to. From is a value, a range such as 1..3, or missing. To is a value or missing."
			/>
			<Select
				label="Other values"
				bind:value={step.otherwise}
				options={[{ value: 'copy', label: 'Keep as they are' }, { value: 'missing', label: 'Make missing' }]}
			/>
		{:else if step.kind === 'filter'}
			<div class="wide"><Input label="Keep rows where" bind:value={step.expr} placeholder="age >= 18 and `attention passed`" hint={exprHelp} /></div>
		{:else if step.kind === 'merge'}
			<Select label="Dataset" bind:value={step.dataset} options={[{ value: '', label: datasets.length ? 'Pick one' : 'No other datasets' }, ...datasets.map((d) => ({ value: d, label: d }))]} />
			<Input
				label="Join on"
				value={listText(step.on)}
				onchange={(e) => (step.on = parseList(e.currentTarget.value))}
				placeholder="id"
				hint="Comma-separated variables that both datasets have."
			/>
			<Select
				label="Rows"
				bind:value={step.how}
				options={[
					{ value: 'left', label: 'Keep every row here (left join)' },
					{ value: 'inner', label: 'Only rows in both (inner join)' },
					{ value: 'outer', label: 'Rows in either (outer join)' }
				]}
			/>
			<p class="nd-meta wide">The other dataset is read with its own steps. A left join needs its keys to be unique, so no row here is copied. A variable both have, other than the keys, gets the other dataset's name: score_{step.dataset || 'visits'}.</p>
		{:else if step.kind === 'reshape_wide'}
			<Input
				label="One row per"
				value={listText(step.variables)}
				onchange={(e) => (step.variables = parseList(e.currentTarget.value))}
				placeholder="id"
				hint="Comma-separated id variables."
			/>
			<Select label="A column for each value of" bind:value={step.key} options={[{ value: '', label: 'Pick one' }, ...columns.map((c) => ({ value: c, label: c }))]} />
			<Input
				label="Values"
				value={listText(step.values)}
				onchange={(e) => (step.values = parseList(e.currentTarget.value))}
				placeholder="score"
				hint="Comma-separated. Each becomes value_key, such as score_1, score_2."
			/>
		{:else if step.kind === 'drop_missing'}
			<div class="wide"><Input
				label="Variables"
				value={listText(step.variables)}
				onchange={(e) => (step.variables = parseList(e.currentTarget.value))}
				placeholder="q1, q2"
				hint="Comma-separated. Empty means any variable."
			/></div>
		{/if}
		<div class="wide"><Input label="Why" bind:value={step.reason} placeholder="Preregistered exclusion: failed the attention check" hint="Goes in the report." /></div>
		<Checkbox label="Don't run this step" bind:checked={step.off} />
	</div>
</li>

<style>
	.step { border: 1px solid var(--nd-line); padding: var(--nd-space-4); display: grid; gap: var(--nd-space-3); list-style: none; }
	.step.bad { border-color: var(--nd-danger); }
	.step.off .fields { opacity: 0.75; }
	.head { display: flex; align-items: center; gap: var(--nd-space-3); flex-wrap: wrap; }
	h3 { margin: 0; font-size: 1rem; font-weight: 600; }
	.n { color: var(--nd-text-dim); }
	.state { flex: 1; }
	.tools { display: flex; gap: var(--nd-space-1); }
	.fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr)); gap: var(--nd-space-3); align-items: start; }
	.fields .wide { grid-column: 1 / -1; }
	.err { color: var(--nd-danger); margin: 0; }
</style>
