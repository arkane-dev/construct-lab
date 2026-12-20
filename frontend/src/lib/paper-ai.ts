// AI edits to a passage of the paper: the prompts, a word diff to review them, and checks that
// the edit kept what the model mustn't touch (citations, references, labels, maths, numbers).
import type { ChatRequest } from './backend.js';

export type EditMode = 'rewrite' | 'shorten' | 'expand' | 'ask';

const SYSTEM = `You edit one passage of a research paper written in LaTeX. Reply with the edited passage only:
no preamble, no explanation, no code fences.
Rules:
- Keep every LaTeX command, \\cite, \\ref, \\label, maths and % comment exactly as written, in a sensible place.
- Add no facts, numbers or citations that aren't in the passage.
- Keep the authors' claims and their strength. Don't hedge a claim they make or firm up one they hedge.
- Write plain, clear academic prose.`;

const ASKS: Record<Exclude<EditMode, 'ask'>, string> = {
	rewrite: 'Rewrite the passage to read more clearly. Keep its length and meaning.',
	shorten: 'Shorten the passage to about half its length. Keep every claim that matters and drop repetition.',
	expand: 'Expand the passage: explain its reasoning and connect its points more fully. Add no new facts, numbers or citations.'
};

export function editRequest(mode: EditMode, passage: string, ask = '', model = ''): ChatRequest {
	const what = mode === 'ask' ? ask.trim() : ASKS[mode];
	const words = passage.split(/\s+/).length;
	return {
		model,
		system: SYSTEM,
		messages: [{ role: 'user', text: `${what}\n\nPassage:\n\n${passage}` }],
		maxTokens: Math.min(4000, Math.max(400, Math.round(words * (mode === 'expand' ? 4 : 2.5))))
	};
}

/** The model's reply as a passage: reasoning, code fences and a leading "Here is…" line removed. */
export function cleanReply(text: string, passage: string): string {
	let t = text.replace(/<think>[\s\S]*?<\/think>/g, '').trim();
	t = t.replace(/^(here is|here's)[^\n]*:\s*\n+/i, '');
	const fence = /^```[a-z]*\n([\s\S]*?)\n```$/i.exec(t);
	if (fence) t = fence[1];
	// Keep the passage's own leading and trailing whitespace, so it fits back in place.
	const lead = /^\s*/.exec(passage)![0];
	const trail = /\s*$/.exec(passage)![0];
	return lead + t.trim() + trail;
}

// --- What an edit must keep ---

function tokens(s: string): Map<string, number> {
	const out = new Map<string, number>();
	const add = (t: string) => out.set(t, (out.get(t) ?? 0) + 1);
	const noComments = s.replace(/(^|[^\\])%.*$/gm, '$1');
	for (const m of noComments.matchAll(/\\(cite[a-z]*|ref|eqref|autoref|cref|Cref|label)\*?\s*(?:\[[^\]]*\]\s*)*\{([^}]*)\}/g)) {
		const kind = m[1].startsWith('cite') ? 'cite' : m[1] === 'label' ? 'label' : 'ref';
		for (const k of m[2].split(',')) if (k.trim()) add(`\\${kind}{${k.trim()}}`);
	}
	for (const m of noComments.matchAll(/\$[^$]+\$|\\\([\s\S]*?\\\)|\\\[[\s\S]*?\\\]/g)) add(m[0].replace(/\s+/g, ' '));
	// Numbers outside maths and commands: 0.43, 95, 2026, .003
	const prose = noComments.replace(/\$[^$]+\$|\\[a-zA-Z]+\*?(\{[^}]*\})?/g, ' ');
	for (const m of prose.matchAll(/(?<![\w.])[-−]?\d*\.?\d+(?![\w])/g)) add(m[0].replace('−', '-'));
	return out;
}

/** What the edit dropped or added among citations, references, labels, maths and numbers. */
export function editChecks(before: string, after: string): { dropped: string[]; added: string[] } {
	const a = tokens(before);
	const b = tokens(after);
	const dropped: string[] = [];
	const added: string[] = [];
	for (const [t, n] of a) if ((b.get(t) ?? 0) < n) dropped.push(t);
	for (const [t, n] of b) if ((a.get(t) ?? 0) < n) added.push(t);
	return { dropped, added };
}

// --- A word diff ---

export interface DiffPart {
	op: 'eq' | 'del' | 'ins';
	text: string;
}

/** Words, each with the space after it, compared by longest common subsequence. Short
 * unchanged bits between two changes are folded into them, so a reworded phrase reads as one
 * deletion and one insertion rather than a word-by-word interleave. */
export function diffWords(a: string, b: string): DiffPart[] {
	const split = (s: string) => s.match(/^\s+|\S+\s*/g) ?? [];
	const x = split(a);
	const y = split(b);
	// Past this size the table is too big to fill quickly: show it as one replacement.
	if (x.length * y.length > 4_000_000) return [{ op: 'del', text: a }, { op: 'ins', text: b }];
	const key = (t: string) => t.trimEnd();
	const n = x.length;
	const m = y.length;
	const L: Uint32Array[] = Array.from({ length: n + 1 }, () => new Uint32Array(m + 1));
	for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) L[i][j] = key(x[i]) === key(y[j]) ? L[i + 1][j + 1] + 1 : Math.max(L[i + 1][j], L[i][j + 1]);
	const raw: { op: DiffPart['op']; a: string; b: string }[] = [];
	let i = 0;
	let j = 0;
	while (i < n && j < m) {
		if (key(x[i]) === key(y[j])) raw.push({ op: 'eq', a: x[i++], b: y[j++] });
		else if (L[i + 1][j] >= L[i][j + 1]) raw.push({ op: 'del', a: x[i++], b: '' });
		else raw.push({ op: 'ins', a: '', b: y[j++] });
	}
	while (i < n) raw.push({ op: 'del', a: x[i++], b: '' });
	while (j < m) raw.push({ op: 'ins', a: '', b: y[j++] });

	// Runs of equal words. A run of at most two words with changes on both sides joins them.
	type Run = { eq: boolean; a: string; b: string; words: number };
	const runs: Run[] = [];
	for (const r of raw) {
		const eq = r.op === 'eq';
		const last = runs[runs.length - 1];
		if (last && last.eq === eq) {
			last.a += r.a;
			last.b += r.b;
			last.words++;
		} else runs.push({ eq, a: r.a, b: r.b, words: 1 });
	}
	for (let k = 1; k < runs.length - 1; k++) if (runs[k].eq && runs[k].words <= 2 && !runs[k - 1].eq && !runs[k + 1].eq) runs[k].eq = false;
	const out: DiffPart[] = [];
	let del = '';
	let ins = '';
	const flush = () => {
		if (del) out.push({ op: 'del', text: del });
		if (ins) out.push({ op: 'ins', text: ins });
		del = ins = '';
	};
	for (const r of runs) {
		if (r.eq) {
			flush();
			out.push({ op: 'eq', text: r.a });
		} else {
			del += r.a;
			ins += r.b;
		}
	}
	flush();
	return out;
}

// --- Symbols Latin Modern lacks ---
// The same mapping as texUnicode in report.go: Greek letters and maths signs become
// \ensuremath commands, and sub- and superscript digits \textsubscript and \textsuperscript,
// so a model's "BF₁₀" or "η²" shows in the PDF instead of going missing.

const digit: Record<string, string> = { '₀': '0', '₁': '1', '₂': '2', '₃': '3', '₄': '4', '₅': '5', '₆': '6', '₇': '7', '₈': '8', '₉': '9', 'ₛ': 's', '²': '2', '³': '3' };
const mathSym: Record<string, string> = {
	'η': '\\eta', 'ω': '\\omega', 'χ': '\\chi', 'ε': '\\varepsilon', 'κ': '\\kappa', 'α': '\\alpha', 'β': '\\beta', 'δ': '\\delta',
	'ρ': '\\rho', 'τ': '\\tau', 'θ': '\\theta', 'μ': '\\mu', 'σ': '\\sigma', '−': '-', '×': '\\times', '±': '\\pm', '≤': '\\leq',
	'≥': '\\geq', '∞': '\\infty', '→': '\\rightarrow'
};

/** Writes the symbols Latin Modern lacks as LaTeX commands. Safe on LaTeX source. */
export function texSymbols(s: string): string {
	const conv = (m: string) => [...m].map((c) => digit[c]).join('');
	return s
		.replace(/[₀₁₂₃₄₅₆₇₈₉ₛ]+/g, (m) => `\\textsubscript{${conv(m)}}`)
		.replace(/[²³]+/g, (m) => `\\textsuperscript{${conv(m)}}`)
		.replace(/[ηωχεκαβδρτθμσ−×±≤≥∞→]/g, (c) => `\\ensuremath{${mathSym[c]}}`);
}
