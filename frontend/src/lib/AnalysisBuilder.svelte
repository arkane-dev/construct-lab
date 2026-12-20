<!-- A new analysis: pick the test (with the chooser, from a hypothesis in the plan, or
     directly), the dataset and the variables, then run it. Every run is recorded. -->
<script lang="ts">
	import { Panel, Button, Select, Input, Checkbox, Tag } from '@cyberpunk-apps/neondeck';
	import { backend, type TestInfo, type DatasetInfo, type Dataset, type AnalysisRun, type AnalysisSpec, type Hypothesis } from './backend';
	import { optionsFromForm, optionsToForm, withDefaults } from './spec';
	import { goals, questions, suggest } from './chooser';
	import { say } from './plan';

	let { root, onrun }: { root: string; onrun: (r: AnalysisRun) => void } = $props();

	let catalog = $state<TestInfo[]>([]);
	let datasets = $state<DatasetInfo[]>([]);
	let hyps = $state<Hypothesis[]>([]);
	let dsName = $state('');
	let ds = $state<Dataset | null>(null);
	let goal = $state('');
	let answers = $state<Record<string, string>>({});
	let fromHyp = $state('');
	let busy = $state(false);
	let error = $state('');

	let spec = $state<AnalysisSpec>({ test: '', outcome: '', predictors: [], covariates: [], subject: '', sided: 'two-sided', alpha: 0.05, framework: 'frequentist', prior_scale: 0.707, options: {} });
	let opts = $state<Record<string, string>>({});

	$effect(() => {
		void root;
		Promise.all([backend.testCatalog(), backend.datasets(root), backend.planState(root)])
			.then(([c, d, p]) => {
				catalog = c;
				datasets = d.filter((x) => !x.error);
				hyps = p.plan?.hypotheses ?? [];
				if (!dsName && datasets.length) dsName = datasets[0].name;
			})
			.catch((e) => (error = say(e)));
	});
	$effect(() => {
		if (!dsName) return;
		cols = null;
		backend
			.readDataset(root, dsName)
			.then(async (d) => {
				ds = d;
				// The columns after the steps: merges and reshapes make and remove some.
				cols = await backend.viewDataset(root, d, 0, 1, false).then((v) => v.columns).catch(() => null);
			})
			.catch((e) => (error = say(e)));
	});

	let cols = $state<string[] | null>(null);
	const info = $derived(catalog.find((t) => t.id === spec.test));
	const qs = $derived(goal ? questions(goal, answers) : []);
	const suggestion = $derived(goal ? suggest(goal, answers) : null);
	const name = (id: string) => catalog.find((t) => t.id === id)?.name ?? id;

	// Variables: the dataset's, then those its steps make. When the rows could be read, the
	// columns they have, in their order.
	const vars = $derived.by(() => {
		const out = (ds?.variables ?? []).map((v) => ({ name: v.name, level: v.level, label: v.label }));
		for (const s of ds?.steps ?? []) {
			if (s.off) continue;
			const t = s.kind === 'compute' ? s.target : s.kind === 'recode' ? s.target || s.source : '';
			if (t && !out.some((v) => v.name === t)) out.push({ name: t, level: '', label: 'made by a step' });
		}
		if (!cols) return out;
		return cols.map((c) => out.find((v) => v.name === c) ?? { name: c, level: '', label: 'made by a step' });
	});
	function varOptions(level: string) {
		const fits = (l: string) => !level || !l || l === level || (level === 'scale' && l === 'ordinal');
		const sorted = [...vars].sort((a, b) => Number(fits(b.level)) - Number(fits(a.level)));
		return [{ value: '', label: 'Pick a variable' }, ...sorted.map((v) => ({ value: v.name, label: `${v.name}${v.level ? ` (${v.level})` : ''}${fits(v.level) ? '' : ' ·'}` }))];
	}

	function useTest(id: string) {
		if (spec.test !== id) {
			spec.test = id;
			opts = withDefaults(catalog.find((t) => t.id === id), {});
		}
	}
	function useHypothesis(id: string) {
		fromHyp = id;
		const h = hyps.find((x) => x.id === id);
		if (!h) return;
		useTest(h.test);
		spec.outcome = h.outcome;
		spec.predictors = [...(h.predictors ?? [])];
		spec.covariates = [...(h.covariates ?? [])];
		spec.subject = h.subject ?? '';
		if (h.dataset && datasets.some((d) => d.name === h.dataset)) dsName = h.dataset;
		opts = withDefaults(catalog.find((t) => t.id === h.test), optionsToForm(h.options));
		spec.sided = h.sided || 'two-sided';
		spec.alpha = h.alpha || 0.05;
		spec.framework = h.framework || 'frequentist';
		spec.prior_scale = h.priorScale || 0.707;
		if ((h.test === 'tost_ind' || h.test === 'tost_paired') && h.sesoi && !opts.bound) opts = { ...opts, bound: String(h.sesoi), bound_type: 'd' };
	}

	function single(key: 'outcome' | 'subject' | 'predictors' | 'covariates') {
		return key === 'outcome' ? spec.outcome : key === 'subject' ? spec.subject : (spec[key][0] ?? '');
	}
	function setSingle(key: 'outcome' | 'subject' | 'predictors' | 'covariates', v: string) {
		if (key === 'outcome') spec.outcome = v;
		else if (key === 'subject') spec.subject = v;
		else spec[key] = v ? [v] : [];
	}
	function toggle(key: 'predictors' | 'covariates', v: string, on: boolean) {
		spec[key] = on ? [...spec[key].filter((x) => x !== v), v] : spec[key].filter((x) => x !== v);
	}

	const options = () => optionsFromForm(info, opts);


	async function run() {
		busy = true;
		error = '';
		try {
			const s = $state.snapshot(spec) as AnalysisSpec;
			s.options = options();
			// Number inputs give strings. Wails can't decode a string into a Go float, and then
			// never answers, so convert here.
			s.alpha = Number(s.alpha) || 0.05;
			s.prior_scale = Number(s.prior_scale) || 0.707;
			onrun(await backend.runAnalysis(root, dsName, s));
		} catch (e) {
			error = say(e);
		} finally {
			busy = false;
		}
	}

	const roleIncomplete = $derived((info?.roles ?? []).some((r) => (r.many ? spec[r.key as 'predictors' | 'covariates'].length === 0 : !single(r.key as 'outcome'))));
	const testOptions = $derived([
		{ value: '', label: 'Pick a test' },
		...catalog.map((t) => ({ value: t.id, label: `${t.family}: ${t.name}` }))
	]);
</script>

<div class="builder">
	<Panel title="Which test?" index="02">
		<div class="row">
			<Select label="What do you want to know?" value={goal} options={[{ value: '', label: 'Pick one' }, ...goals]} onchange={(e) => { goal = e.currentTarget.value; answers = {}; }} />
			{#each qs as q (q.key)}
				<Select label={q.label} value={answers[q.key] ?? ''} options={[{ value: '', label: 'Pick one' }, ...q.options]} onchange={(e) => (answers = { ...answers, [q.key]: e.currentTarget.value })} />
			{/each}
		</div>
		{#if suggestion}
			<div class="suggest" role="status">
				<p><strong>{name(suggestion.test)}</strong>. {suggestion.why}</p>
				<div class="row">
					<Button type="button" size="sm" onclick={() => useTest(suggestion.test)}>Use {name(suggestion.test)}</Button>
					{#if suggestion.alternative}<Button type="button" size="sm" variant="outline" onclick={() => useTest(suggestion.alternative!)}>Use {name(suggestion.alternative)} instead</Button>{/if}
				</div>
				<p class="nd-meta">A rule of thumb. If the plan names a test, use that one.</p>
			</div>
		{/if}
		<div class="row">
			{#if hyps.length}
				<Select label="Or a hypothesis from the plan" value={fromHyp} options={[{ value: '', label: 'Pick one' }, ...hyps.map((h) => ({ value: h.id, label: `${h.id}: ${h.statement || name(h.test)}` }))]} onchange={(e) => useHypothesis(e.currentTarget.value)} />
			{/if}
			<Select label="Or pick the test" value={spec.test} options={testOptions} onchange={(e) => useTest(e.currentTarget.value)} />
		</div>
	</Panel>

	{#if info}
		<Panel title={info.name} index="03">
			{#if !datasets.length}
				<p>Make a dataset in the Data tab first.</p>
			{:else}
				<form class="form" onsubmit={(e) => { e.preventDefault(); run(); }}>
					<div class="row">
						<Select label="Dataset" bind:value={dsName} options={datasets.map((d) => ({ value: d.name, label: d.name }))} />
					</div>
					<div class="row">
						{#each info.roles as r (r.key + r.label)}
							{#if r.many}
								<fieldset class="many">
									<legend>{r.label}</legend>
									<div class="checks">
										{#each vars as v (v.name)}
											<Checkbox label={`${v.name}${v.level ? ` (${v.level})` : ''}`} checked={spec[r.key as 'predictors' | 'covariates'].includes(v.name)} onchange={(e) => toggle(r.key as 'predictors' | 'covariates', v.name, e.currentTarget.checked)} />
										{/each}
									</div>
								</fieldset>
							{:else}
								<Select label={r.label} value={single(r.key as 'outcome')} options={varOptions(r.level)} onchange={(e) => setSingle(r.key as 'outcome', e.currentTarget.value)} hint={r.level ? `Usually ${r.level}. · marks other levels.` : undefined} />
							{/if}
						{/each}
					</div>
					{#if info.options.length}
						<div class="row">
							{#each info.options as o (o.key)}
								{#if o.kind === 'choice'}
									<Select label={o.label} bind:value={opts[o.key]} options={o.choices.map((c) => ({ value: c, label: c }))} hint={o.hint || undefined} />
								{:else}
									<Input label={o.label} bind:value={opts[o.key]} inputmode={o.kind === 'number' ? 'decimal' : undefined} hint={o.hint || undefined} />
								{/if}
							{/each}
						</div>
					{/if}
					<div class="row">
						<Select label="Direction" bind:value={spec.sided} options={[{ value: 'two-sided', label: 'Two-sided' }, { value: 'greater', label: 'One-sided: greater' }, { value: 'less', label: 'One-sided: less' }]} />
						<Input label="Alpha" type="number" step="any" min="0" max="0.5" bind:value={spec.alpha} />
						{#if info.bayes}
							<Select label="Framework" bind:value={spec.framework} options={[{ value: 'frequentist', label: 'Frequentist' }, { value: 'bayesian', label: 'Bayesian' }, { value: 'both', label: 'Both' }]} />
							{#if spec.framework !== 'frequentist'}<Input label="Prior scale" type="number" step="any" min="0" bind:value={spec.prior_scale} hint="t-tests: Cauchy r (0.707). Correlation: beta width (1). ANOVA: g prior scale (0.5). 0.707 means each test's default." />{/if}
						{/if}
					</div>
					<div class="run">
						<Button type="submit" disabled={busy || roleIncomplete || !dsName}>{busy ? 'Running…' : 'Run and record'}</Button>
						{#if fromHyp}<Tag tone="info">from {fromHyp}</Tag>{/if}
						<span class="nd-meta">Each run is recorded, with the plan version it ran under.</span>
					</div>
				</form>
			{/if}
		</Panel>
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
</div>

<style>
	.builder { display: grid; gap: var(--nd-space-6); }
	.row { display: grid; grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr)); gap: var(--nd-space-4); align-items: start; margin-bottom: var(--nd-space-4); }
	.suggest { border: 1px solid var(--nd-line-strong); padding: var(--nd-space-4); margin-bottom: var(--nd-space-4); }
	.suggest p { margin: 0 0 var(--nd-space-3); }
	.form { display: grid; }
	.many { border: 1px solid var(--nd-line); padding: var(--nd-space-3); margin: 0; grid-column: 1 / -1; }
	.many legend { font-size: 0.8rem; text-transform: uppercase; letter-spacing: 0.08em; color: var(--nd-text-dim); padding: 0 0.3rem; }
	.checks { display: grid; grid-template-columns: repeat(auto-fill, minmax(12rem, 1fr)); gap: var(--nd-space-2); max-height: 14rem; overflow: auto; }
	.run { display: flex; gap: var(--nd-space-3); align-items: center; flex-wrap: wrap; }
	.err { color: var(--nd-danger); }
</style>
