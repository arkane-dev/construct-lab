// The test chooser: what you want to know, then the design, then a suggested test with its
// alternative. Rules of thumb, as a methods textbook gives them. The researcher decides.

export interface Question {
	key: string;
	label: string;
	options: { value: string; label: string }[];
}

export const goals = [
	{ value: 'compare', label: 'Compare groups or conditions' },
	{ value: 'value', label: 'Compare one group with a fixed value' },
	{ value: 'relate', label: 'Look for a relationship between two variables' },
	{ value: 'predict', label: 'Predict an outcome from several variables' },
	{ value: 'equivalent', label: 'Show that two groups are practically the same' },
	{ value: 'agree', label: 'Check reliability or agreement' },
	{ value: 'models', label: 'Compare two ML models or settings' }
];

const outcome = {
	key: 'outcome',
	label: 'What kind of outcome?',
	options: [
		{ value: 'scale', label: 'Numbers on a scale (time, score, accuracy)' },
		{ value: 'ordinal', label: 'Ranks, ratings, or skewed numbers' },
		{ value: 'nominal', label: 'Categories (yes/no, which option)' }
	]
};

/** The questions to ask for a goal, given the answers so far. */
export function questions(goal: string, a: Record<string, string>): Question[] {
	switch (goal) {
		case 'compare': {
			const qs: Question[] = [
				{ key: 'groups', label: 'How many groups or conditions?', options: [{ value: '2', label: 'Two' }, { value: '3', label: 'Three or more' }] },
				{
					key: 'design',
					label: 'Who is in each?',
					options: [
						{ value: 'independent', label: 'Different people or units (between)' },
						{ value: 'paired', label: 'The same people or units (within, before and after)' }
					]
				},
				outcome
			];
			if (a.design === 'independent' && a.outcome === 'scale')
				qs.push({
					key: 'extra',
					label: 'Anything more?',
					options: [
						{ value: 'none', label: 'No' },
						{ value: 'factors', label: 'Two or more grouping factors at once' },
						{ value: 'covariate', label: 'Adjust for a covariate' }
					]
				});
			return qs;
		}
		case 'value':
			return [outcome];
		case 'relate':
			return [
				{
					key: 'kind',
					label: 'What kind of variables?',
					options: [
						{ value: 'scale', label: 'Both numbers on a scale' },
						{ value: 'ordinal', label: 'Ranks, ratings, or skewed numbers' },
						{ value: 'nominal', label: 'Both categories' }
					]
				},
				{ key: 'control', label: 'Control for a third variable?', options: [{ value: 'no', label: 'No' }, { value: 'yes', label: 'Yes' }] }
			];
		case 'predict':
			return [
				{
					key: 'outcome',
					label: 'What is the outcome?',
					options: [
						{ value: 'scale', label: 'A number on a scale' },
						{ value: 'binary', label: 'One of two values (yes/no)' }
					]
				}
			];
		case 'equivalent':
			return [
				{
					key: 'design',
					label: 'Who is in each?',
					options: [
						{ value: 'independent', label: 'Different people or units' },
						{ value: 'paired', label: 'The same people or units' }
					]
				}
			];
		case 'agree':
			return [
				{
					key: 'kind',
					label: 'What do you have?',
					options: [
						{ value: 'items', label: 'Items of one questionnaire scale' },
						{ value: 'raters', label: 'Two raters coding the same cases' }
					]
				}
			];
		case 'models':
			return [
				{
					key: 'design',
					label: 'How were they scored?',
					options: [
						{ value: 'cv', label: 'On the same cross-validation folds' },
						{ value: 'seeds', label: 'Over random seeds, paired by seed' },
						{ value: 'runs', label: 'Separate runs, not paired' }
					]
				}
			];
	}
	return [];
}

export interface Suggestion {
	test: string;
	alternative?: string;
	why: string;
}

/** The suggestion, once every question has an answer. */
export function suggest(goal: string, a: Record<string, string>): Suggestion | null {
	if (questions(goal, a).some((q) => !a[q.key])) return null;
	switch (goal) {
		case 'compare': {
			const two = a.groups === '2';
			const paired = a.design === 'paired';
			if (a.outcome === 'nominal') {
				if (paired) return two ? { test: 'mcnemar', why: 'Two paired yes/no measures: McNemar compares the pairs that changed.' } : { test: 'chi2_indep', why: 'No common test for 3+ paired categories here. Cochran\'s Q is not in this version.' };
				return { test: 'chi2_indep', alternative: two ? 'fisher' : undefined, why: 'Counts in a table. Fisher\'s exact test suits a 2 × 2 table with small counts.' };
			}
			if (a.extra === 'factors') return { test: 'anova_factorial', why: 'Two or more grouping factors and their interaction.' };
			if (a.extra === 'covariate') return { test: 'ancova', why: 'Groups compared after adjusting for a covariate.' };
			if (a.outcome === 'scale') {
				if (two) return paired ? { test: 'ttest_paired', alternative: 'wilcoxon', why: 'Mean differences within pairs.' } : { test: 'ttest_ind', alternative: 'mwu', why: "Welch's t-test doesn't assume equal variances." };
				return paired ? { test: 'rm_anova', alternative: 'friedman', why: 'Means across conditions within subjects. The data needs one row per subject and condition.' } : { test: 'anova_oneway', alternative: 'kruskal', why: "Welch's ANOVA doesn't assume equal variances." };
			}
			if (two) return paired ? { test: 'wilcoxon', alternative: 'ttest_paired', why: 'Ranks of the paired differences.' } : { test: 'mwu', alternative: 'ttest_ind', why: 'Ranks, not means: suits ratings and skewed data.' };
			return paired ? { test: 'friedman', alternative: 'rm_anova', why: 'Ranks within subjects across conditions.' } : { test: 'kruskal', alternative: 'anova_oneway', why: 'Ranks across three or more groups.' };
		}
		case 'value':
			if (a.outcome === 'nominal') return { test: 'binom', alternative: 'chi2_gof', why: 'A proportion against a value. For more than two categories, a goodness-of-fit test.' };
			return { test: 'ttest_one', alternative: a.outcome === 'ordinal' ? 'wilcoxon' : undefined, why: 'A mean against a fixed value.' };
		case 'relate':
			if (a.kind === 'nominal') return { test: 'chi2_indep', why: 'Association between two categorical variables.' };
			if (a.control === 'yes') return { test: 'partial_corr', why: 'A correlation with the third variable held constant.' };
			return a.kind === 'scale' ? { test: 'pearson', alternative: 'spearman', why: 'A linear relationship.' } : { test: 'spearman', alternative: 'kendall', why: 'A monotonic relationship, by ranks.' };
		case 'predict':
			return a.outcome === 'binary' ? { test: 'logreg', why: 'Odds of the outcome from the predictors.' } : { test: 'linreg', why: 'The outcome from several predictors at once.' };
		case 'equivalent':
			return a.design === 'paired' ? { test: 'tost_paired', why: 'Two one-sided tests against the smallest effect of interest.' } : { test: 'tost_ind', why: 'Two one-sided tests against the smallest effect of interest. A non-significant t-test does not show equivalence.' };
		case 'agree':
			return a.kind === 'items' ? { test: 'cronbach', why: 'Internal consistency of the items.' } : { test: 'kappa', why: 'Agreement beyond chance between two raters.' };
		case 'models':
			if (a.design === 'cv') return { test: 'cv_ttest', why: 'Folds share training data, so a plain paired t-test overstates the evidence. This corrects the variance.' };
			if (a.design === 'seeds') return { test: 'ttest_paired', alternative: 'wilcoxon', why: 'Scores paired by seed. The data needs one column per model.' };
			return { test: 'bootstrap', alternative: 'ttest_ind', why: 'A bootstrap interval for the difference makes few assumptions about the scores.' };
	}
	return null;
}
