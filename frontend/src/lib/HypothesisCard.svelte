<!-- One hypothesis in the plan: what it predicts, the test that checks it, and the smallest
     effect that would matter. Bayesian fields show when the framework uses Bayes factors. -->
<script lang="ts">
	import { Input, Select, Textarea, Button } from '@cyberpunk-apps/neondeck';
	import type { TestInfo } from './backend';
	import { effects, sidedOptions, frameworkOptions, byFamily, type HypForm } from './plan';

	let {
		h = $bindable(),
		catalog,
		datasets = [],
		disabled = false,
		onremove,
		onpower
	}: { h: HypForm; catalog: TestInfo[]; datasets?: string[]; disabled?: boolean; onremove?: () => void; onpower?: () => void } = $props();

	const test = $derived(catalog.find((t) => t.id === h.test));
	const eff = $derived(effects[test?.effect ?? 'd'] ?? effects.d);
	const bayes = $derived(h.framework !== 'frequentist');
	const hasRole = (k: string) => (test?.roles ?? []).find((r) => r.key === k);
	const datasetOptions = $derived([
		{ value: '', label: 'Not named' },
		...[...new Set([...datasets, ...(h.dataset ? [h.dataset] : [])])].map((d) => ({ value: d, label: d }))
	]);
	// Options left blank use the test's default. Defaults aren't written into the plan, so
	// opening a locked plan never changes it.
	const opt = (k: string, d: string) => h.options?.[k] ?? d;
	function setOpt(k: string, v: string) {
		h.options = { ...(h.options ?? {}), [k]: v };
	}
</script>

<fieldset class="hyp" {disabled}>
	<legend>{h.id || 'New hypothesis'}</legend>
	<div class="top">
		<Input label="Id" bind:value={h.id} placeholder="H1" />
		<Textarea label="Hypothesis" bind:value={h.statement} rows={2} placeholder="What you predict, and in which direction. Agents that explain their choices earn more trust." />
	</div>
	<div class="cols">
		<Input label="Outcome variable" bind:value={h.outcome} placeholder="trust" hint="The dependent variable, as named in the data." />
		<Input label="Predictors" bind:value={h.predictors} placeholder="condition" hint="Grouping or predictor variables, separated by commas." />
		{#if hasRole('covariates')}
			<Input label={hasRole('covariates')?.label ?? 'Covariates'} bind:value={h.covariates} hint="Separated by commas." />
		{/if}
		{#if hasRole('subject')}
			<Input label={hasRole('subject')?.label ?? 'Subject id'} bind:value={h.subject} />
		{/if}
		<Select label="Dataset" bind:value={h.dataset} options={datasetOptions} hint="The dataset from the Data tab. Naming it locks its exclusions with the plan." />
		<Select label="Test" bind:value={h.test}>
			{#each byFamily(catalog) as [family, tests] (family)}
				<optgroup label={family}>
					{#each tests as t (t.id)}<option value={t.id}>{t.name}</option>{/each}
				</optgroup>
			{/each}
		</Select>
		<Select label="Direction" bind:value={h.sided} options={sidedOptions} hint="One-sided only if the plan says which way before the data." />
		<Select label="Framework" bind:value={h.framework} options={frameworkOptions} />
		{#if h.framework !== 'bayesian'}
			<Input label="Alpha" type="number" step="0.001" min="0" max="1" bind:value={h.alpha} placeholder="0.05" />
		{/if}
		<Input label={`Smallest effect of interest (${eff.label})`} type="number" step="any" min="0" bind:value={h.sesoi} hint={eff.hint} />
		{#each test?.options ?? [] as o (o.key)}
			{#if o.kind === 'choice'}
				<Select label={o.label} value={opt(o.key, o.default)} options={o.choices.map((c) => ({ value: c, label: c }))} hint={o.hint || undefined} onchange={(e) => setOpt(o.key, e.currentTarget.value)} />
			{:else}
				<Input label={o.label} value={opt(o.key, '')} placeholder={o.default} hint={o.hint || undefined} oninput={(e) => setOpt(o.key, e.currentTarget.value)} />
			{/if}
		{/each}
		{#if bayes}
			<Input label="Prior scale" type="number" step="any" min="0" bind:value={h.priorScale} hint="For t-tests the Cauchy prior's width. 0.707 means each test's default: 0.707 for t-tests, 1 for correlation, 0.5 for ANOVA, as JASP." />
			<Input label="Bayes factor threshold" type="number" step="any" min="1" bind:value={h.bfThreshold} hint={`Evidence for the hypothesis above BF₁₀ = ${h.bfThreshold || '…'}, against it below 1/${h.bfThreshold || '…'}.`} />
		{/if}
	</div>
	{#if bayes && test && !test.bayes}
		<p class="warn" role="note">The {test.name} has no Bayesian version here. Pick frequentist, or another test.</p>
	{/if}
	<div class="row">
		{#if test?.power && h.framework !== 'bayesian'}
			<Button type="button" variant="outline" size="sm" onclick={onpower} {disabled}>Sample size for {h.id || 'this'}</Button>
		{/if}
		<Button type="button" variant="outline" size="sm" onclick={onremove} {disabled}>Remove {h.id || 'hypothesis'}</Button>
	</div>
</fieldset>

<style>
	.hyp { border: 1px solid var(--nd-line); padding: var(--nd-space-4) var(--nd-space-5) var(--nd-space-5); margin: 0 0 var(--nd-space-5); min-width: 0; }
	.hyp:disabled { opacity: 0.85; }
	legend { font-family: var(--nd-font-mono); color: var(--nd-accent-2); padding: 0 var(--nd-space-2); }
	.top { display: grid; grid-template-columns: 7rem minmax(0, 1fr); gap: var(--nd-space-4); }
	.cols { display: grid; grid-template-columns: repeat(auto-fill, minmax(15rem, 1fr)); gap: var(--nd-space-4); margin-top: var(--nd-space-4); }
	.row { display: flex; flex-wrap: wrap; gap: var(--nd-space-3); margin-top: var(--nd-space-4); }
	.warn { color: var(--nd-warning); margin: var(--nd-space-3) 0 0; }
</style>
