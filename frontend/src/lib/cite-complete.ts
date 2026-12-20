// \cite completion in the Paper view's editor. Inside the braces of \cite, \citep, \textcite
// and the rest, it offers the library's papers and the keys in the paper's .bib files. The
// project's own papers come first. A key from the library gets its .bib entry at the next build.
// Keys that are in neither get a wavy underline as you type.
import { EditorState, type Extension } from '@codemirror/state';
import type { Completion, CompletionContext, CompletionResult } from '@codemirror/autocomplete';
import { linter, type Diagnostic } from '@codemirror/lint';
import type { Paper } from './library.js';

export interface CiteSource {
	papers: Paper[]; // the whole library
	bib: string[]; // keys in the paper's .bib files
	collection: string; // the project's collection
}

// The text from the command to the cursor: \citep[see][p. 3]{a, b, par
const openCite = /\\[A-Za-z]*cite[A-Za-z]*\*?\s*(?:\[[^\]\n]*\]\s*){0,2}\{[^}\n]*$/;

/** What the line holds just before pos when the cursor is inside a \cite's braces: the partial key and where it starts. */
export function citeAt(line: string, pos: number): { from: number; typed: string } | null {
	const before = line.slice(0, pos);
	if (!openCite.test(before) || /\\citestyle\s*\{[^}]*$/.test(before)) return null;
	const typed = /[^{,\s]*$/.exec(before)![0];
	return { from: pos - typed.length, typed };
}

const family = (a: string) => a.split(',')[0].trim();

function byline(p: Paper): string {
	const names = p.authors.map(family);
	const who = names.length > 2 ? `${names[0]} et al.` : names.join(' and ');
	return [who, p.year].filter(Boolean).join(', ');
}

/** The completion options, the project's papers first. */
export function citeOptions(src: CiteSource): Completion[] {
	const out: Completion[] = [];
	const seen = new Set<string>();
	for (const p of src.papers) {
		seen.add(p.key);
		const ours = p.collections?.includes(src.collection);
		out.push({
			label: p.key,
			detail: byline(p),
			info: p.title || undefined,
			type: ours ? 'variable' : 'text',
			boost: ours || src.bib.includes(p.key) ? 2 : 0,
			section: ours ? 'This project' : 'Library'
		});
	}
	for (const k of src.bib) if (!seen.has(k)) out.push({ label: k, detail: 'in the .bib file', type: 'variable', boost: 1, section: 'This project' });
	return out;
}

// A citing command and its keys: \citep[see][p. 3]{a, b}. Group 1 is the keys.
const citeCmd = /\\(?!citestyle)[A-Za-z]*cite[A-Za-z]*\*?\s*(?:\[[^\]]*\]\s*){0,2}\{([^}]*)\}/g;

/** The keys a document cites, with where each starts. Comments and text after \end{document} are skipped. */
export function citedKeys(doc: string): { key: string; from: number }[] {
	const end = doc.search(/\\end\{document\}/);
	// Blank out comments, keeping offsets: a % that isn't escaped, to the end of its line.
	const text = (end >= 0 ? doc.slice(0, end) : doc).replace(/(^|[^\\])(%.*)$/gm, (_m, a: string, c: string) => a + ' '.repeat(c.length));
	const out: { key: string; from: number }[] = [];
	for (const m of text.matchAll(citeCmd)) {
		const start = m.index! + m[0].length - 1 - m[1].length;
		let at = 0;
		for (const part of m[1].split(',')) {
			const key = part.trim();
			if (key) out.push({ key, from: start + at + part.indexOf(key) });
			at += part.length + 1;
		}
	}
	return out;
}

/** Editor extensions: completion from load(), which is called when completion opens, and an
 *  underline under cited keys that are neither in the .bib files nor in the library. */
export function citeCompletion(load: () => Promise<CiteSource>): Extension {
	let cached: { at: number; src: CiteSource; options: Completion[] } | null = null;
	async function get() {
		// The library changes slowly. Ask again after half a minute.
		if (!cached || Date.now() - cached.at > 30_000) {
			const src = await load();
			cached = { at: Date.now(), src, options: citeOptions(src) };
		}
		return cached;
	}
	async function source(ctx: CompletionContext): Promise<CompletionResult | null> {
		const line = ctx.state.doc.lineAt(ctx.pos);
		const at = citeAt(line.text, ctx.pos - line.from);
		if (!at) return null;
		const opts = (await get().catch(() => null))?.options ?? [];
		if (!opts.length) return null;
		return { from: line.from + at.from, options: opts, validFor: /^[^{},\s]*$/ };
	}
	const unknown = linter(
		async (view) => {
			const c = await get().catch(() => null);
			// With nothing loaded (no library, no .bib), every key would show: say nothing instead.
			if (!c || (!c.src.papers.length && !c.src.bib.length)) return [];
			const known = new Set([...c.src.bib, ...c.src.papers.map((p) => p.key)]);
			const head = view.state.selection.main.head;
			const out: Diagnostic[] = [];
			for (const { key, from } of citedKeys(view.state.doc.toString())) {
				const to = from + key.length;
				if (known.has(key) || (head >= from && head <= to)) continue; // not while it's being typed
				out.push({ from, to, severity: 'warning', source: 'citations', message: `${key} isn't in the .bib files or the library.` });
			}
			return out;
		},
		{ delay: 800 }
	);
	return [EditorState.languageData.of(() => [{ autocomplete: source }]), unknown];
}
