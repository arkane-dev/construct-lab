// Helpers for the Data tab: the short text forms used to edit value labels, missing codes and
// recode rules, and plain-language lines for each step.
import type { DataStep, Variable } from './backend';

export const levelOptions = [
	{ value: 'scale', label: 'Scale' },
	{ value: 'ordinal', label: 'Ordinal' },
	{ value: 'nominal', label: 'Nominal' }
];

export const stepKinds = [
	{ value: 'compute', label: 'Compute a variable' },
	{ value: 'recode', label: 'Recode values' },
	{ value: 'filter', label: 'Keep rows where…' },
	{ value: 'drop_missing', label: 'Drop rows with missing values' },
	{ value: 'merge', label: 'Merge another dataset' },
	{ value: 'reshape_wide', label: 'Long to wide' }
];

export const exprHelp =
	'Use variable names (in `backticks` if they have spaces), numbers, "text", + - * / ** %, == != < <= > >=, and, or, not, in [1, 2], and abs, sqrt, log, log10, exp, round, missing, mean, sum, min, max.';

export function newStep(kind: string): DataStep {
	return {
		kind, target: '', expr: '', source: '', rules: [], otherwise: kind === 'recode' ? 'copy' : '', variables: [],
		dataset: '', on: [], how: kind === 'merge' ? 'left' : '', key: '', values: [], reason: '', off: false
	} as DataStep;
}

/** "1 = Disagree; 5 = Agree" ⇄ { "1": "Disagree", "5": "Agree" } */
export function valuesText(v: Record<string, string> | undefined): string {
	return Object.entries(v ?? {})
		.map(([k, l]) => `${k} = ${l}`)
		.join('; ');
}
export function parseValues(text: string): Record<string, string> {
	const out: Record<string, string> = {};
	for (const part of text.split(';')) {
		const i = part.indexOf('=');
		if (i < 0) continue;
		const k = part.slice(0, i).trim();
		const l = part.slice(i + 1).trim();
		if (k) out[k] = l;
	}
	return out;
}

/** "-99, -999..-900" ⇄ ["-99", "-999..-900"] */
export const listText = (xs: string[] | undefined) => (xs ?? []).join(', ');
export const parseList = (text: string) =>
	text
		.split(',')
		.map((x) => x.trim())
		.filter(Boolean);

/** One rule a line, "1..2 = 1" ⇄ [["1..2", "1"]] */
export function rulesText(rules: string[][] | undefined): string {
	return (rules ?? []).map(([f, t]) => `${f} = ${t}`).join('\n');
}
export function parseRules(text: string): string[][] {
	return text
		.split('\n')
		.map((line) => {
			const i = line.indexOf('=');
			return i < 0 ? null : [line.slice(0, i).trim(), line.slice(i + 1).trim()];
		})
		.filter((r): r is string[] => !!r && r[0] !== '');
}

/** A step in a line, for the list and for screen readers. */
export function stepLine(s: DataStep): string {
	switch (s.kind) {
		case 'compute':
			return `${s.target || '?'} = ${s.expr || '?'}`;
		case 'recode':
			return `Recode ${s.source || '?'}${s.target && s.target !== s.source ? ` into ${s.target}` : ''} (${(s.rules ?? []).length} rules)`;
		case 'filter':
			return `Keep rows where ${s.expr || '?'}`;
		case 'drop_missing':
			return `Drop rows missing ${(s.variables ?? []).join(', ') || 'any variable'}`;
		case 'merge':
			return `Merge ${s.dataset || '?'} on ${(s.on ?? []).join(', ') || '?'} (${s.how || 'left'} join)`;
		case 'reshape_wide':
			return `One row per ${(s.variables ?? []).join(', ') || '?'}, a column for each ${s.key || '?'}`;
	}
	return s.kind;
}

/** A cell as text: value labels when asked, numbers to at most 4 decimals. */
export function cellText(v: unknown, variable: Variable | undefined, labels: boolean): string {
	if (v === null || v === undefined) return '';
	if (labels && variable?.values) {
		const key = String(v);
		if (key in variable.values) return variable.values[key];
	}
	if (typeof v === 'number') return Number.isInteger(v) ? String(v) : String(Math.round(v * 1e4) / 1e4);
	if (typeof v === 'boolean') return v ? 'true' : 'false';
	return String(v);
}

export const fmt = (n: number | undefined | null, d = 2) => (n === undefined || n === null ? '—' : n.toFixed(d));

export const sizeText = (n: number) =>
	n < 1024 ? `${n} B` : n < 1048576 ? `${(n / 1024).toFixed(1)} KB` : n < 1073741824 ? `${(n / 1048576).toFixed(1)} MB` : `${(n / 1073741824).toFixed(2)} GB`;
