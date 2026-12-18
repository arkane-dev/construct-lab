// Helpers for the Runs view.
import type { Run } from './backend';

/** Metric values come from Go as numbers, or as "NaN", "Infinity" and "-Infinity". */
export const num = (v: unknown): number => (typeof v === 'number' ? v : Number(v));

export function fmt(v: number): string {
	if (!Number.isFinite(v)) return String(v);
	const a = Math.abs(v);
	return a !== 0 && (a < 1e-3 || a >= 1e6) ? v.toExponential(2) : String(+v.toPrecision(4));
}

export function duration(r: Run, now = Date.now()): string {
	const end = r.info.end_time || (r.info.status === 'RUNNING' ? now : 0);
	if (!end || !r.info.start_time) return '—';
	const s = Math.max(0, Math.round((end - r.info.start_time) / 1000));
	if (s < 60) return `${s}s`;
	if (s < 3600) return `${Math.floor(s / 60)}m ${s % 60}s`;
	return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
}

export function started(ms: number): string {
	if (!ms) return '—';
	const d = new Date(ms);
	const today = new Date().toDateString() === d.toDateString();
	return today ? d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : d.toLocaleDateString([], { month: 'short', day: 'numeric' }) + ' ' + d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

export const metricMap = (r: Run) => Object.fromEntries((r.data.metrics ?? []).map((m) => [m.key, num(m.value)]));
export const paramMap = (r: Run) => Object.fromEntries((r.data.params ?? []).map((p) => [p.key, p.value]));
export const userTags = (r: Run) => (r.data.tags ?? []).filter((t) => !t.key.startsWith('mlflow.'));

/** Keys seen across runs, most common first, then by name. */
export function keysOf(runs: Run[], pick: (r: Run) => Record<string, unknown>): string[] {
	const n = new Map<string, number>();
	for (const r of runs) for (const k of Object.keys(pick(r))) n.set(k, (n.get(k) ?? 0) + 1);
	return [...n.keys()].sort((a, b) => n.get(b)! - n.get(a)! || a.localeCompare(b));
}

/** An order_by clause in MLflow's syntax. Backticks keep keys with dots or spaces whole. */
export const orderClause = (kind: 'metrics' | 'params' | 'attributes', key: string, desc: boolean) => `${kind}.\`${key}\` ${desc ? 'DESC' : 'ASC'}`;

export const statusTone = (s: string) => (s === 'FINISHED' ? 'success' : s === 'FAILED' ? 'danger' : s === 'KILLED' ? 'warning' : 'info');

/** Series colours in the design language's fixed order. */
export const SERIES = Array.from({ length: 8 }, (_, i) => `var(--nd-series-${i + 1})`);

/** Splits a command line into arguments the way a shell would for plain cases: spaces separate,
 *  quotes group, a backslash escapes the next character outside single quotes. */
export function splitArgs(line: string): string[] {
	const out: string[] = [];
	let cur = '';
	let has = false;
	let quote: '"' | "'" | null = null;
	for (let i = 0; i < line.length; i++) {
		const c = line[i];
		if (quote) {
			if (c === quote) quote = null;
			else if (c === '\\' && quote === '"' && i + 1 < line.length) cur += line[++i];
			else cur += c;
		} else if (c === '"' || c === "'") {
			quote = c;
			has = true;
		} else if (c === '\\' && i + 1 < line.length) {
			cur += line[++i];
			has = true;
		} else if (/\s/.test(c)) {
			if (has || cur) out.push(cur);
			cur = '';
			has = false;
		} else cur += c;
	}
	if (has || cur) out.push(cur);
	return out;
}

/** Shows arguments so splitArgs reads them back the same. */
export const joinArgs = (args: string[]) => args.map((a) => (a === '' || /[\s"'\\]/.test(a) ? `'${a.replace(/'/g, `'"'"'`)}'` : a)).join(' ');

export const launchTone = (s: string) => (s === 'finished' ? 'success' : s === 'failed' ? 'danger' : s === 'running' ? 'info' : 'warning');

/** States in which a launch can still change: on this machine or on a cluster. */
export const ACTIVE = ['running', 'preparing', 'queued', 'fetching'];
export const isActive = (s: string) => ACTIVE.includes(s);

/** The Code view asks the Runs view to open a launch it started. */
export const FOCUS_LAUNCH = 'rc.focusLaunch';
