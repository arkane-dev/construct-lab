// Anchor a note to a passage of a PDF page, and find that passage again later.
//
// A note keeps its quote plus a little text either side. To find it, every non-space
// character of the page's text layer is indexed, so spacing differences between the
// selection and the text layer don't matter. The prefix and suffix pick the right
// occurrence when the quote appears more than once.

const CONTEXT = 32;
const squash = (s: string) => s.replace(/\s+/g, '');

interface Indexed {
	text: string; // the page's text with all whitespace removed
	at: { node: Text; offset: number }[]; // where each of those characters lives
}

function index(root: Node): Indexed {
	const at: Indexed['at'] = [];
	let text = '';
	const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
	for (let n = walk.nextNode() as Text | null; n; n = walk.nextNode() as Text | null) {
		const s = n.data;
		for (let i = 0; i < s.length; i++) {
			if (!/\s/.test(s[i])) {
				text += s[i];
				at.push({ node: n, offset: i });
			}
		}
	}
	return { text, at };
}

/** The quote and its context for a selection inside one page's text layer. */
export function describe(layer: Element, range: Range): { quote: string; prefix: string; suffix: string } {
	const quote = range.toString().replace(/\s+/g, ' ').trim();
	const before = document.createRange();
	before.selectNodeContents(layer);
	before.setEnd(range.startContainer, range.startOffset);
	const after = document.createRange();
	after.selectNodeContents(layer);
	after.setStart(range.endContainer, range.endOffset);
	return {
		quote,
		prefix: squash(before.toString()).slice(-CONTEXT),
		suffix: squash(after.toString()).slice(0, CONTEXT)
	};
}

/** A Range over the passage in this layer, or null if it isn't there. */
export function locate(layer: Element, quote: string, prefix = '', suffix = ''): Range | null {
	const q = squash(quote);
	if (!q) return null;
	const { text, at } = index(layer);
	let best = -1;
	let bestScore = -1;
	for (let i = text.indexOf(q); i !== -1; i = text.indexOf(q, i + 1)) {
		let score = 0;
		const p = squash(prefix), s = squash(suffix);
		while (score < p.length && text[i - 1 - score] === p[p.length - 1 - score]) score++;
		let k = 0;
		while (k < s.length && text[i + q.length + k] === s[k]) k++;
		if (score + k > bestScore) [best, bestScore] = [i, score + k];
	}
	if (best < 0) return null;
	const start = at[best], end = at[best + q.length - 1];
	const r = document.createRange();
	r.setStart(start.node, start.offset);
	r.setEnd(end.node, end.offset + 1);
	return r;
}

/** Mark ranges with the CSS Custom Highlight API, where the engine has it. */
export function highlight(name: string, ranges: Range[]) {
	const css = globalThis.CSS as unknown as { highlights?: Map<string, unknown> };
	const H = (globalThis as unknown as { Highlight?: new (...r: Range[]) => unknown }).Highlight;
	if (!css?.highlights || !H) return false;
	if (ranges.length) css.highlights.set(name, new H(...ranges));
	else css.highlights.delete(name);
	return true;
}
