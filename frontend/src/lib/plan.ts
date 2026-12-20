// The analysis plan in the form: numbers may be blank while typing, so the form holds its own
// copy (PlanForm) and converts to and from the Go plan on load and save.
import type { Plan, Hypothesis, TestInfo } from './backend';
import { optionsFromForm, optionsToForm, type OptForm } from './spec';

type Num = number | '';
export type HypForm = Omit<Hypothesis, 'alpha' | 'sesoi' | 'priorScale' | 'bfThreshold' | 'predictors' | 'covariates' | 'options' | 'convertValues'> & {
	alpha: Num;
	sesoi: Num;
	priorScale: Num;
	bfThreshold: Num;
	predictors: string; // comma-separated in the form
	covariates: string; // comma-separated in the form
	options: OptForm;
};
export type PlanForm = Omit<Plan, 'hypotheses' | 'sample' | 'convertValues'> & {
	hypotheses: HypForm[];
	sample: Omit<Plan['sample'], 'n' | 'maxN'> & { n: Num; maxN: Num };
};

const blank = (n: number | null | undefined): Num => (n ? n : '');
const num = (n: Num): number => Number(n) || 0;

export function toForm(p: Plan): PlanForm {
	return {
		...p,
		hypotheses: (p.hypotheses ?? []).map((h) => ({
			...h,
			alpha: blank(h.alpha),
			sesoi: blank(h.sesoi),
			priorScale: blank(h.priorScale),
			bfThreshold: blank(h.bfThreshold),
			predictors: (h.predictors ?? []).join(', '),
			covariates: (h.covariates ?? []).join(', '),
			dataset: h.dataset ?? '',
			subject: h.subject ?? '',
			options: optionsToForm(h.options)
		})),
		sample: { ...p.sample, n: blank(p.sample.n), maxN: blank(p.sample.maxN) }
	};
}

const list = (s: string) => s.split(',').map((x) => x.trim()).filter(Boolean);

/** The plan to save. The catalog says how to read each test's options. */
export function fromForm(f: PlanForm, catalog: TestInfo[] = []): Plan {
	return {
		...f,
		hypotheses: f.hypotheses.map((h) => ({
			...h,
			alpha: num(h.alpha),
			sesoi: num(h.sesoi),
			priorScale: num(h.priorScale),
			bfThreshold: num(h.bfThreshold),
			predictors: list(h.predictors),
			covariates: list(h.covariates ?? ''),
			options: optionsFromForm(catalog.length ? catalog.find((t) => t.id === h.test) : undefined, h.options)
		})),
		sample: { ...f.sample, n: Math.round(num(f.sample.n)), maxN: Math.round(num(f.sample.maxN)) }
	} as Plan;
}

export function newHypothesis(taken: string[]): HypForm {
	let i = 1;
	while (taken.includes(`H${i}`)) i++;
	return { id: `H${i}`, statement: '', outcome: '', predictors: '', covariates: '', dataset: '', subject: '', options: {}, test: 'ttest_ind', sided: 'two-sided', alpha: 0.05, sesoi: '', framework: 'frequentist', priorScale: 0.707, bfThreshold: 10 };
}

/** The effect size a test's smallest effect of interest is given in, with rough benchmarks. */
export const effects: Record<string, { label: string; hint: string }> = {
	d: { label: "Cohen's d", hint: 'Cohen called 0.2 small, 0.5 medium and 0.8 large. Pick what matters in your field.' },
	eta2: { label: 'η² (eta squared)', hint: 'About 0.01 is small, 0.06 medium and 0.14 large.' },
	w: { label: "Cohen's w", hint: '0.1 is small, 0.3 medium and 0.5 large.' },
	w_kendall: { label: "Kendall's W", hint: '0.1 is small, 0.3 medium and 0.5 large.' },
	or: { label: 'Odds ratio', hint: 'Above 1. Around 1.5 is small, 2.5 medium and 4.3 large.' },
	h: { label: "Cohen's h", hint: '0.2 is small, 0.5 medium and 0.8 large.' },
	r: { label: 'Correlation r', hint: '0.1 is small, 0.3 medium and 0.5 large.' },
	f2: { label: "Cohen's f²", hint: '0.02 is small, 0.15 medium and 0.35 large.' },
	b: { label: 'B', hint: "A slope in the outcome's units: the smallest change per unit of the predictor that would matter." },
	alpha: { label: "Cronbach's α", hint: 'The lowest reliability you would accept, such as 0.7.' },
	kappa: { label: "Cohen's κ", hint: 'The lowest agreement you would accept, such as 0.6.' }
};

export const sidedOptions = [
	{ value: 'two-sided', label: 'Two-sided' },
	{ value: 'greater', label: 'One-sided: greater' },
	{ value: 'less', label: 'One-sided: less' }
];
export const frameworkOptions = [
	{ value: 'frequentist', label: 'Frequentist (p-value)' },
	{ value: 'bayesian', label: 'Bayesian (Bayes factor)' },
	{ value: 'both', label: 'Both' }
];
export const dataStatusOptions = [
	{ value: 'none', label: 'No data has been collected yet' },
	{ value: 'unseen', label: 'Some data exists, but nobody has looked at it' },
	{ value: 'seen', label: 'Some data exists and has been looked at' }
];
export const correctionOptions = [
	{ value: 'holm', label: 'Holm (controls the chance of any false positive)' },
	{ value: 'bonferroni', label: 'Bonferroni (simpler, more conservative)' },
	{ value: 'fdr_bh', label: 'Benjamini-Hochberg (controls the false discovery rate)' },
	{ value: 'none', label: 'None' }
];

/** Tests grouped by family, in catalog order, for <optgroup>. */
export function byFamily(catalog: TestInfo[]): [string, TestInfo[]][] {
	const m = new Map<string, TestInfo[]>();
	for (const t of catalog) m.set(t.family, [...(m.get(t.family) ?? []), t]);
	return [...m];
}

export const say = (e: unknown) => {
	const s = String((e as Error)?.message ?? e).trim();
	return s.charAt(0).toUpperCase() + s.slice(1) + (/[.!?]$/.test(s) ? '' : '.');
};
