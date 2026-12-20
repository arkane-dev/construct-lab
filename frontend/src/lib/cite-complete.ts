// \cite completion in the Paper view's editor. Inside the braces of \cite, \citep, \textcite
// and the rest, it offers the library's papers and the keys in the paper's .bib files. The
// project's own papers come first. A key from the library gets its .bib entry at the next build.
import { EditorState, type Extension } from '@codemirror/state';
import type { Completion, CompletionContext, CompletionResult } from '@codemirror/autocomplete';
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

/** An editor extension that completes keys from load(), which it calls when completion opens. */
export function citeCompletion(load: () => Promise<CiteSource>): Extension {
	let cached: { at: number; options: Completion[] } | null = null;
	async function options(): Promise<Completion[]> {
		// The library changes slowly. Ask again after half a minute.
		if (!cached || Date.now() - cached.at > 30_000) cached = { at: Date.now(), options: citeOptions(await load()) };
		return cached.options;
	}
	async function source(ctx: CompletionContext): Promise<CompletionResult | null> {
		const line = ctx.state.doc.lineAt(ctx.pos);
		const at = citeAt(line.text, ctx.pos - line.from);
		if (!at) return null;
		const opts = await options().catch(() => []);
		if (!opts.length) return null;
		return { from: line.from + at.from, options: opts, validFor: /^[^{},\s]*$/ };
	}
	return EditorState.languageData.of(() => [{ autocomplete: source }]);
}
