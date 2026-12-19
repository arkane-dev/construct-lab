<!-- Sample size for one hypothesis: the n that gives the target power at its smallest effect of
     interest. Runs pingouin in the Python service. "Use this" fills in the sample section. -->
<script lang="ts">
	import { Button, Input, Select } from '@cyberpunk-apps/neondeck';
	import { backend, type TestInfo } from './backend';
	import { effects, say, type HypForm } from './plan';

	interface Result {
		n: number;
		counts: string;
		effect: string;
		power: number;
		alpha: number;
		note: string;
	}
	let { h, catalog, onuse }: { h: HypForm; catalog: TestInfo[]; onuse: (n: number, perGroup: boolean, rationale: string) => void } = $props();

	let power = $state('0.8');
	let k = $state<number | ''>(3);
	let m = $state<number | ''>(3);
	let corr = $state<number | ''>(0.5);
	let dof = $state<number | ''>(1);
	let predictors = $state<number | ''>(1);
	let result = $state<Result | null>(null);
	let error = $state('');
	let busy = $state(false);

	const test = $derived(catalog.find((t) => t.id === h.test));
	const kind = $derived(test?.power ?? '');
	const effectName = $derived(effects[test?.effect ?? 'd']?.label ?? 'effect');
	const groups = $derived(kind === 'anova' || kind === 'kruskal' ? Number(k) || 2 : 2);

	$effect(() => {
		void h.test, h.sesoi, h.alpha, h.sided;
		result = null;
		error = '';
	});

	async function run() {
		busy = true;
		error = '';
		result = null;
		try {
			result = await backend.call<Result>('POST', '/stats/power', {
				kind, effect: Number(h.sesoi), power: Number(power), alpha: Number(h.alpha) || 0.05, sided: h.sided,
				k: Number(k) || 2, m: Number(m) || 2, corr: Number(corr) || 0.5, dof: Number(dof) || 1, predictors: Number(predictors) || 1
			});
		} catch (e) {
			// The service answers a bad input with {"detail": "..."}.
			const text = String((e as Error)?.message ?? e);
			const detail = text.match(/"detail":\s*"([^"]+)"/)?.[1];
			error = say(detail ?? text);
		} finally {
			busy = false;
		}
	}

	const sidedText = (s: string) => (s === 'two-sided' ? 'two-sided' : `one-sided (${s})`);
	function use() {
		if (!result || !test) return;
		const per = result.counts === 'per group';
		const rationale =
			`${Math.round(result.power * 100)}% power to detect ${effectName} = ${h.sesoi} at alpha ${result.alpha}, ${sidedText(h.sided)}, ` +
			`with the ${test.name} (${h.id}): ${result.n} ${result.counts === 'total' ? 'in all' : result.counts}. Calculated with pingouin.` +
			(result.note ? ` ${result.note}` : '');
		onuse(result.n, per, rationale);
	}
</script>

<div class="calc">
	<p class="nd-meta">For {h.id}: the {test?.name ?? 'test'}, {effectName} = {h.sesoi || '…'}, alpha {h.alpha || 0.05}, {sidedText(h.sided)}.</p>
	<div class="cols">
		<Select label="Power" bind:value={power} options={[{ value: '0.8', label: '80%' }, { value: '0.9', label: '90%' }, { value: '0.95', label: '95%' }]} />
		{#if kind === 'anova' || kind === 'kruskal'}<Input label="Groups" type="number" min="2" bind:value={k} />{/if}
		{#if kind === 'rm_anova'}
			<Input label="Measurements" type="number" min="2" bind:value={m} />
			<Input label="Correlation between them" type="number" step="0.05" min="0" max="0.99" bind:value={corr} />
		{/if}
		{#if kind === 'chi2'}<Input label="Degrees of freedom" type="number" min="1" bind:value={dof} hint="(rows − 1) × (columns − 1)" />{/if}
		{#if kind === 'linreg'}<Input label="Predictors" type="number" min="1" bind:value={predictors} />{/if}
	</div>
	<div class="row">
		<Button type="button" size="sm" onclick={run} disabled={busy || !(Number(h.sesoi) > 0)}>{busy ? 'Calculating…' : 'Calculate'}</Button>
		{#if !(Number(h.sesoi) > 0)}<span class="nd-meta">Give {h.id}'s smallest effect of interest first.</span>{/if}
	</div>
	<div role="status" aria-live="polite">
		{#if result}
			<p class="answer"><strong>n = {result.n}</strong> {result.counts === 'total' ? 'in all' : result.counts}{#if result.counts === 'per group'}, {result.n * groups} in all for {groups} groups{/if}.</p>
			{#if result.note}<p class="nd-meta">{result.note}</p>{/if}
			<Button type="button" variant="outline" size="sm" onclick={use}>Use this sample size</Button>
		{/if}
	</div>
	{#if error}<p class="err" role="alert">{error}</p>{/if}
</div>

<style>
	.calc { border-left: 2px solid var(--nd-accent-2); padding-left: var(--nd-space-4); margin-top: var(--nd-space-4); }
	.cols { display: grid; grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr)); gap: var(--nd-space-4); margin-top: var(--nd-space-3); }
	.row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--nd-space-3); margin: var(--nd-space-3) 0; }
	.answer { font-size: var(--nd-text-lg); margin: var(--nd-space-2) 0; }
	p { margin: var(--nd-space-2) 0; }
	.err { color: var(--nd-danger); }
</style>
