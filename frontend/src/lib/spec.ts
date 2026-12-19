// A test's options in a form are strings. The Tests tab and the plan convert them the same way,
// so a run's options and its hypothesis's options compare equal when they say the same thing.
import type { TestInfo } from './backend';

export type OptForm = Record<string, string>;

function parse(kind: string, v: string): unknown {
	if (kind === 'number') return Number(v);
	if (kind === 'levels') return v.split(',').map((x) => x.trim()).filter(Boolean);
	if (kind === 'proportions')
		return Object.fromEntries(
			v.split(';').map((p) => p.split('=').map((x) => x.trim())).filter((p) => p.length === 2 && p[0]).map(([k, x]) => [k, Number(x)])
		);
	return v;
}

/** Options from the form, as the service and the plan take them. Blank fields are left out. */
export function optionsFromForm(info: TestInfo | undefined, f: OptForm | null | undefined): Record<string, unknown> {
	const out: Record<string, unknown> = {};
	if (!f) return out;
	if (!info) {
		// No catalog yet: keep every option, guessing the kind from the text.
		for (const [k, raw] of Object.entries(f)) {
			const v = (raw ?? '').trim();
			if (!v) continue;
			out[k] = v.includes('=') ? parse('proportions', v) : v.includes(',') ? parse('levels', v) : Number.isFinite(Number(v)) ? Number(v) : v;
		}
		return out;
	}
	for (const o of info.options ?? []) {
		const v = (f[o.key] ?? '').trim();
		if (v) out[o.key] = parse(o.kind, v);
	}
	return out;
}

/** Options as form strings. */
export function optionsToForm(o: Record<string, unknown> | null | undefined): OptForm {
	const out: OptForm = {};
	for (const [k, v] of Object.entries(o ?? {})) {
		if (Array.isArray(v)) out[k] = v.join(', ');
		else if (v && typeof v === 'object') out[k] = Object.entries(v).map(([a, b]) => `${a} = ${b}`).join('; ');
		else if (v !== null && v !== undefined) out[k] = String(v);
	}
	return out;
}

/** The form for a test's options: its defaults, then what's set. */
export function withDefaults(info: TestInfo | undefined, f: OptForm): OptForm {
	return { ...Object.fromEntries((info?.options ?? []).map((o) => [o.key, o.default])), ...f };
}
