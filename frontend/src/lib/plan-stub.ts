// The browser preview's plan: kept in memory, so the Analysis view can be tried without the app.
import type { main } from './wailsjs/go/models';

type State = main.PlanState;

const catalog = ([
	{ id: 'ttest_ind', name: 'Independent t-test (Welch)', family: 'Compare means', effect: 'd', power: 'ttest_ind', bayes: true, groups: 2 },
	{ id: 'ttest_paired', name: 'Paired t-test', family: 'Compare means', effect: 'd', power: 'ttest_paired', bayes: true, groups: 0 },
	{ id: 'anova_oneway', name: 'One-way ANOVA (Welch)', family: 'Compare means', effect: 'eta2', power: 'anova', bayes: false, groups: 0 },
	{ id: 'mwu', name: 'Mann-Whitney U', family: 'Non-parametric', effect: 'd', power: 'mwu', bayes: false, groups: 2 },
	{ id: 'chi2_indep', name: 'Chi-square test of independence', family: 'Categorical', effect: 'w', power: 'chi2', bayes: true, groups: 0 },
	{ id: 'pearson', name: 'Pearson correlation', family: 'Correlation', effect: 'r', power: 'corr', bayes: true, groups: 0 },
	{ id: 'linreg', name: 'Linear regression', family: 'Regression', effect: 'f2', power: 'linreg', bayes: true, groups: 0 },
	{ id: 'tost_ind', name: 'Equivalence test (TOST), two groups', family: 'Equivalence', effect: 'd', power: '', bayes: false, groups: 2 }
].map((t) => ({ ...t, roles: [{ key: 'outcome', label: 'Outcome', many: false, level: 'scale' }], options: [] }))) as unknown as main.TestInfo[];

let state: State = {
	plan: {
		study: { title: 'Agents and trust', question: '', design: '', dataStatus: 'none', dataNote: '' },
		hypotheses: [
			{ id: 'H1', statement: '', outcome: '', predictors: [], test: 'ttest_ind', sided: 'two-sided', alpha: 0.05, sesoi: 0, framework: 'frequentist', priorScale: 0.707, bfThreshold: 10 }
		],
		sample: { n: 0, unit: '', perGroup: false, rationale: '', stopping: '', maxN: 0 },
		analysis: { exclusions: '', missing: '', assumptions: '', correction: 'holm' },
		exploratory: '',
		other: ''
	},
	exists: false,
	error: '',
	hash: '',
	locks: [],
	changed: false,
	problems: ['Say what question the study asks.'],
	dataSince: [],
	upstream: 'origin'
} as unknown as State;

const hash = (p: unknown) => {
	let h = 0;
	for (const c of JSON.stringify(p)) h = (h * 31 + c.charCodeAt(0)) | 0;
	return (h >>> 0).toString(16).padStart(8, '0').repeat(8);
};

function check(p: main.Plan): string[] {
	const out: string[] = [];
	if (!p.study.question.trim()) out.push('Say what question the study asks.');
	p.hypotheses.forEach((h) => {
		if (!h.statement.trim()) out.push(`${h.id}: state the hypothesis.`);
		if (!h.outcome.trim()) out.push(`${h.id}: name the outcome variable.`);
		if (!(h.sesoi > 0)) out.push(`${h.id}: give the smallest effect size of interest.`);
	});
	if (!(p.sample.n > 0)) out.push('Give the planned sample size.');
	return out;
}

const copy = <T>(x: T): T => JSON.parse(JSON.stringify(x));

export const planStub = {
	catalog: () => Promise.resolve(catalog),
	state: () => Promise.resolve(copy(state)),
	save(p: main.Plan) {
		state = { ...state, plan: copy(p), exists: true, hash: hash(p), problems: check(p) } as State;
		state.changed = state.locks.length > 0 && state.locks[state.locks.length - 1].hash !== state.hash;
		return Promise.resolve(copy(state));
	},
	lock(reason: string, push: boolean) {
		if (state.problems.length) return Promise.reject(new Error("the plan isn't ready"));
		const v = state.locks.length + 1;
		state.locks = [
			...state.locks,
			{ version: v, time: new Date().toISOString(), hash: state.hash, reason, author: 'You', dataSeen: state.plan.study.dataStatus, data: [], tag: `prereg-v${v}`, pushed: push ? new Date().toISOString() : '', pushedTo: push ? 'git@github.com:you/project.git' : '', pushErr: '' } as unknown as main.Lock
		];
		state.changed = false;
		return Promise.resolve(copy(state));
	},
	diff: (): Promise<main.PlanChange[]> => Promise.resolve([{ field: 'H1: smallest effect of interest', from: '0.3', to: '0.25' }]),
	markdown: (tag: string) => Promise.resolve(`# ${state.plan.study.title}\n\nAnalysis plan ${tag || 'draft'}, from the browser preview.\n`),
	asPredicted: () => Promise.resolve('1) Data collection. Have any data been collected for this study already?\nNo data has been collected yet.\n')
};
