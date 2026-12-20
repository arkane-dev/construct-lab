<!-- The Plan tab: the analysis plan as a form, saved to analysis/plan.toml as you type, with
     the lock panel beside it. Edits made to the file elsewhere load when the window regains focus. -->
<script lang="ts">
	import { Panel, Button, Input, Select, Textarea, Checkbox } from '@cyberpunk-apps/neondeck';
	import { backend, type PlanState, type TestInfo } from './backend';
	import HypothesisCard from './HypothesisCard.svelte';
	import PowerCalc from './PowerCalc.svelte';
	import PlanStatus from './PlanStatus.svelte';
	import { toForm, fromForm, newHypothesis, dataStatusOptions, correctionOptions, say, type PlanForm } from './plan';

	let { root }: { root: string } = $props();

	let st = $state<PlanState | null>(null);
	let form = $state<PlanForm | null>(null);
	let catalog = $state<TestInfo[]>([]);
	let datasets = $state<string[]>([]);
	let saving = $state(false);
	let error = $state('');
	let powerFor = $state(0); // index of the hypothesis the calculator is for
	let showPower = $state(false);
	let saved = ''; // the form as last saved or loaded, as JSON
	let timer: ReturnType<typeof setTimeout> | undefined;

	function apply(s: PlanState, replace: boolean) {
		st = s;
		if (replace) {
			form = toForm(s.plan);
			saved = JSON.stringify(form);
		}
	}

	async function load(replace = true) {
		try {
			const s = await backend.planState(root);
			// Keep what's being typed. Take the file's version only when it changed elsewhere.
			apply(s, replace || (!timer && !saving && s.hash !== st?.hash));
			error = '';
		} catch (e) {
			error = say(e);
		}
	}

	$effect(() => {
		void root;
		backend.testCatalog().then((c) => (catalog = c));
		backend.datasets(root).then((d) => (datasets = d.filter((x) => !x.error).map((x) => x.name))).catch(() => {});
		load();
		const again = () => document.visibilityState === 'visible' && load(false);
		window.addEventListener('focus', again);
		document.addEventListener('visibilitychange', again);
		return () => {
			window.removeEventListener('focus', again);
			document.removeEventListener('visibilitychange', again);
			clearTimeout(timer);
		};
	});

	// Save shortly after typing stops. A file that doesn't parse is never written over.
	$effect(() => {
		if (!form || st?.error) return;
		const json = JSON.stringify(form);
		if (json === saved) return;
		clearTimeout(timer);
		timer = setTimeout(() => save(json), 600);
	});

	async function save(json: string) {
		timer = undefined;
		saving = true;
		try {
			const s = await backend.savePlan(root, fromForm(JSON.parse(json), catalog));
			saved = json;
			apply(s, false);
			error = '';
		} catch (e) {
			error = say(e);
		} finally {
			saving = false;
		}
	}

	function addHypothesis() {
		if (!form) return;
		form.hypotheses.push(newHypothesis(form.hypotheses.map((h) => h.id)));
	}
	function removeHypothesis(i: number) {
		if (!form) return;
		form.hypotheses.splice(i, 1);
		if (powerFor >= form.hypotheses.length) powerFor = 0;
	}
	function powerOpen(i: number) {
		powerFor = i;
		showPower = true;
		document.getElementById('plan-sample')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
	}
	function useN(n: number, perGroup: boolean, rationale: string) {
		if (!form) return;
		form.sample.n = n;
		form.sample.perGroup = perGroup;
		form.sample.rationale = rationale;
	}
	const locked = $derived(!!st?.locks.length && !st.changed);
</script>

{#if error}<p class="err" role="alert">{error}</p>{/if}
{#if st?.error}
	<p class="err" role="alert">{st.error} Fix it in the Code view. The form won't save over the file until it parses.</p>
{/if}

{#if form && st}
	<div class="plan">
		<div class="form">
			{#if locked}
				<p class="note">This plan is locked as {st.locks.at(-1)?.tag}. You can still change it: the next lock records the change as an amendment, with your reason.</p>
			{/if}
			<Panel title="Study" index="02">
				<div class="stack">
					<Input label="Title" bind:value={form.study.title} />
					<Textarea label="Research question" bind:value={form.study.question} rows={2} placeholder="Do agents that explain their choices earn more trust than agents that don't?" />
					<Textarea label="Design" bind:value={form.study.design} rows={3} placeholder="The conditions, and how participants, seeds or tasks are assigned to them." />
					<Select label="Data so far" bind:value={form.study.dataStatus} options={dataStatusOptions} hint="Be exact. A plan made after seeing the data is still worth writing, if it says so." />
					{#if form.study.dataStatus !== 'none'}
						<Textarea label="About that data" bind:value={form.study.dataNote} rows={2} placeholder="A pilot of 20 participants. Only the response rate was looked at." />
					{/if}
				</div>
			</Panel>

			<Panel title="Hypotheses" index="03" meta={`${form.hypotheses.length}`}>
				<p class="nd-meta intro">Each hypothesis names the test that will check it, so a later analysis can be matched to it. Analyses that don't match one are exploratory.</p>
				{#each form.hypotheses as _, i (i)}
					<HypothesisCard bind:h={form.hypotheses[i]} {catalog} {datasets} disabled={!!st.error} onremove={() => removeHypothesis(i)} onpower={() => powerOpen(i)} />
				{/each}
				<Button type="button" variant="outline" onclick={addHypothesis} disabled={!!st.error}>Add a hypothesis</Button>
			</Panel>

			<div id="plan-sample">
				<Panel title="Sample" index="04">
					<div class="cols">
						<Input label="Planned sample size" type="number" min="1" bind:value={form.sample.n} />
						<Input label="Unit" bind:value={form.sample.unit} placeholder="participants, seeds, repositories" />
						<Input label="Maximum, for a sequential design" type="number" min="0" bind:value={form.sample.maxN} hint="Leave blank for a fixed sample." />
					</div>
					<Checkbox label="The size is per group" bind:checked={form.sample.perGroup} />
					<div class="cols">
						<Select
							label="Looks before the planned size"
							bind:value={form.sample.spending}
							options={[
								{ value: '', label: 'None: one look, at the planned size' },
								{ value: 'obf', label: "O'Brien-Fleming-type alpha spending" },
								{ value: 'pocock', label: 'Pocock-type alpha spending' }
							]}
							hint="With alpha spending you may look early. Each look's boundary depends on how much of the sample is in. O'Brien-Fleming keeps early looks strict, Pocock spreads alpha evenly. Bayesian hypotheses stop early when a look passes the threshold, if a maximum is set."
						/>
					</div>
					<div class="stack">
						<Textarea label="How the size was chosen" bind:value={form.sample.rationale} rows={2} placeholder="A power analysis, or a limit such as budget or time." />
						<Textarea label="Stopping rule" bind:value={form.sample.stopping} rows={2} placeholder="Collection stops at the planned size. No analysis before then." />
					</div>
					{#if form.hypotheses.length}
						<div class="row">
							<Button type="button" variant="outline" size="sm" onclick={() => (showPower = !showPower)} aria-expanded={showPower}>Power calculator</Button>
							{#if showPower && form.hypotheses.length > 1}
								<Select label="For" bind:value={powerFor} options={form.hypotheses.map((h, i) => ({ value: i, label: h.id || `Hypothesis ${i + 1}` }))} />
							{/if}
						</div>
						{#if showPower && form.hypotheses[powerFor]}
							{#if form.hypotheses[powerFor].framework === 'bayesian'}
								<p class="nd-meta">Power is a frequentist idea. For a Bayesian hypothesis, plan a maximum sample size and say when a Bayes factor ends collection early.</p>
							{:else if !catalog.find((t) => t.id === form?.hypotheses[powerFor].test)?.power}
								<p class="nd-meta">There's no power calculation for this test here. Say how the size was chosen instead, or use a simulation.</p>
							{:else}
								<PowerCalc h={form.hypotheses[powerFor]} {catalog} onuse={useN} />
							{/if}
						{/if}
					{/if}
				</Panel>
			</div>

			<Panel title="Analysis" index="05">
				<div class="stack">
					<Textarea label="Exclusions and outliers" bind:value={form.analysis.exclusions} rows={2} placeholder="Participants who fail the attention check. Runs that crash before step 100." />
					<Textarea label="Missing data" bind:value={form.analysis.missing} rows={2} placeholder="Complete cases only." />
					<Textarea label="If an assumption check fails" bind:value={form.analysis.assumptions} rows={2} placeholder="Welch's test is the default, so unequal variances change nothing. Strong skew: the rank test instead." />
					{#if form.hypotheses.length > 1}
						<Select label="Correction across hypotheses" bind:value={form.analysis.correction} options={correctionOptions} />
					{/if}
					<Input
						label="Blind until the first lock"
						value={(form.analysis.blind ?? []).join(', ')}
						onchange={(e) => (form!.analysis.blind = e.currentTarget.value.split(',').map((v) => v.trim()).filter(Boolean))}
						placeholder="condition"
						hint="Comma-separated variables. Until the plan is locked, the Data and Tests tabs shuffle their values across rows, so you can set up and check the analysis without seeing the result."
					/>
					<Textarea label="Exploratory analyses" bind:value={form.exploratory} rows={2} placeholder="Analyses you plan to run that aren't tests of a hypothesis." />
					<Textarea label="Anything else" bind:value={form.other} rows={2} />
				</div>
			</Panel>
		</div>
		<aside class="side">
			<PlanStatus {root} {st} {saving} onstate={(s) => apply(s, false)} />
		</aside>
	</div>
{/if}

<style>
	.plan { display: grid; grid-template-columns: minmax(0, 2fr) minmax(18rem, 1fr); gap: var(--nd-space-5); align-items: start; }
	.form { display: grid; gap: var(--nd-space-5); min-width: 0; }
	.side { position: sticky; top: var(--nd-space-4); }
	.stack { display: grid; gap: var(--nd-space-4); }
	.cols { display: grid; grid-template-columns: repeat(auto-fill, minmax(13rem, 1fr)); gap: var(--nd-space-4); margin-bottom: var(--nd-space-4); }
	.row { display: flex; flex-wrap: wrap; align-items: end; gap: var(--nd-space-3); margin-top: var(--nd-space-4); }
	.intro { margin: 0 0 var(--nd-space-4); }
	.note { border-left: 2px solid var(--nd-accent-2); padding-left: var(--nd-space-3); margin: 0; }
	.err { color: var(--nd-danger); }
	@media (max-width: 1100px) {
		.plan { grid-template-columns: minmax(0, 1fr); }
		.side { position: static; }
	}
</style>
