// A small in-memory library for the browser preview (`npm run dev` without Wails), so the
// Library view can be built, screenshot and accessibility-checked without the desktop app.
import type { Candidate, Groups, Note, Paper } from './library';

const now = Date.now() / 1000;
const paper = (p: Partial<Paper>): Paper => ({
	key: '', title: '', authors: [], year: null, venue: '', doi: '', arxiv: '', url: '', abstract: '', kind: 'article',
	pages: 0, has_pdf: false, source: 'arxiv', extra: {}, added: now, updated: now, collections: ['stub'], notes: 0, ...p
});

const papers: Paper[] = [
	paper({ key: 'xie2024large', title: 'Can Large Language Model Agents Simulate Human Trust Behavior?', authors: ['Xie, Chengxing', 'Chen, Canyu', 'Jia, Feiran'], year: 2024, venue: 'NeurIPS', arxiv: '2402.04559', has_pdf: true, pages: 47, notes: 3, abstract: 'We study whether LLM agents can simulate human trust behaviour, using the *Trust Game*. Agents send $x \\in [0, 10]$ and the trustee returns $\\alpha \\cdot 3x$.' }),
	paper({ key: 'xie2024ai', title: 'AI Metropolis: Scaling Large Language Model-based Multi-Agent Simulation with Out-of-order Execution', authors: ['Xie, Zhiqiang', 'Kang, Hao'], year: 2024, venue: 'arXiv', arxiv: '2411.03519', has_pdf: true, pages: 14 }),
	paper({ key: 'law2015simulation', title: 'Simulation Modeling and Analysis', authors: ['Law, Averill M.'], year: 2015, venue: 'McGraw-Hill', kind: 'book', source: 'bibtex' }),
	paper({ key: 'gao2023large', title: 'Large Language Models Empowered Agent-based Modeling and Simulation: A Survey and Perspectives', authors: ['Gao, Chen', 'Lan, Xiaochong'], year: 2023, venue: 'arXiv', arxiv: '2312.11970', has_pdf: true, pages: 49, notes: 1, collections: [] })
];

const notes: Note[] = [];
const cand = (c: Partial<Candidate>): Candidate => ({
	title: '', authors: [], year: null, venue: '', doi: '', arxiv: '', url: '', abstract: '', kind: 'article',
	pdf_url: '', open_access: false, cited_by: null, found_in: ['openalex'], in_library: '', ...c
});
const stubResults: Candidate[] = [
	cand({ title: 'Can Large Language Model Agents Simulate Human Trust Behavior?', authors: ['Xie, Chengxing', 'Chen, Canyu'], year: 2024, venue: 'NeurIPS', arxiv: '2402.04559', doi: '10.48550/x', pdf_url: 'https://arxiv.org/pdf/2402.04559', open_access: true, cited_by: 120, found_in: ['arxiv', 'openalex'], in_library: 'xie2024large', abstract: 'We study trust with $x \\in [0, 10]$.', versions: [{ title: 'Can large language model agents simulate human trust behaviors?', year: 2025, venue: 'NeurIPS', doi: '10.5555/n' }] }),
	cand({ title: 'The Traitors: Deception and Trust in Multi-Agent Language Model Simulations', authors: ['Curvo, Pedro'], year: 2025, venue: 'arXiv', arxiv: '2505.12923', pdf_url: 'https://arxiv.org/pdf/2505.12923', open_access: true, cited_by: 3, found_in: ['arxiv', 'openalex'], abstract: 'Deception in social games.' }),
	cand({ title: 'Queueing Networks in Practice', authors: ['Law, Averill M.'], year: 2019, venue: 'Simulation Journal', doi: '10.5555/queue', cited_by: 5 })
];
const stubGroups: Groups = {
	built: now - 3600, seconds: 15.7, papers: 4, chunks: 120, phrases: 140, stale: true,
	job: { state: 'idle', step: '', error: '', done: 0, total: 0 },
	groups: [
		{ id: 'c1', level: 0, parent: null, name: 'Economic behaviour of LLM agents', summary: 'LLM agents play economic games, and their choices are compared with human subjects.', label: 'agent behaviors, economic behavior, human subjects', phrases: ['agent behaviors', 'economic behavior', 'human subjects', 'trust game', 'social science'],
			papers: [{ key: 'xie2024large', chunks: 20, share: 0.6 }, { key: 'gao2023large', chunks: 9, share: 0.3 }] },
		{ id: 'c2', level: 0, parent: null, name: '', summary: '', label: 'multi-agent simulation, out-of-order execution, scaling', phrases: ['multi-agent simulation', 'out-of-order execution', 'scaling', 'dependency graph'],
			papers: [{ key: 'xie2024ai', chunks: 8, share: 0.7 }] },
		{ id: 'c3', level: 1, parent: 'c1', name: 'Trust games', summary: '', label: 'trust game, repeated trust game', phrases: ['trust game', 'repeated trust game'],
			papers: [{ key: 'xie2024large', chunks: 12, share: 0.4 }] }
	]
};
let lastNote = 0;

export async function browserCall<T>(method: string, path: string, _body?: unknown): Promise<T> {
	const url = new URL(path, 'http://stub');
	if (method === 'POST' && url.pathname === '/stats/power') {
		// A rough stand-in: the normal approximation for two groups. The app uses pingouin.
		const b = _body as { effect: number; power: number; alpha: number };
		const z = (p: number) => Math.sqrt(2) * erfinv(2 * p - 1);
		const n = Math.ceil((2 * (z(1 - b.alpha / 2) + z(b.power)) ** 2) / b.effect ** 2);
		return { n, counts: 'per group', effect: 'd', power: b.power, alpha: b.alpha, note: 'Browser preview: an approximation.' } as T;
	}
	if (method === 'GET' && url.pathname === '/library/papers') {
		const c = url.searchParams.get('collection') ?? '';
		const s = (url.searchParams.get('q') ?? '').toLowerCase();
		return papers.filter((p) => (!c || p.collections.includes(c)) && (!s || (p.title + p.authors.join()).toLowerCase().includes(s))) as T;
	}
	const m = url.pathname.match(/^\/library\/papers\/([^/]+)(\/notes)?$/);
	if (m && method === 'GET' && m[2]) return notes.filter((n) => n.key === m[1]) as T;
	if (m && method === 'POST' && m[2]) {
		const n = { id: ++lastNote, key: m[1], created: now, updated: now, ...(_body as object) } as Note;
		notes.push(n);
		return n as T;
	}
	if (m && method === 'GET') {
		const p = papers.find((x) => x.key === decodeURIComponent(m[1]));
		if (p) return p as T;
		throw new Error(`no paper ${m[1]}`);
	}
	const nm = url.pathname.match(/^\/library\/notes\/(\d+)$/);
	if (nm) {
		const i = notes.findIndex((n) => n.id === Number(nm[1]));
		if (method === 'DELETE') notes.splice(i, 1);
		else if (method === 'PATCH') notes[i] = { ...notes[i], body: (_body as { body: string }).body };
		return (notes[i] ?? { ok: true }) as T;
	}
	if (method === 'POST' && url.pathname === '/library/search') return { results: stubResults, errors: { arxiv: 'ConnectTimeout: stub' } } as T;
	if (method === 'POST' && url.pathname === '/library/fetch') {
		const c = (_body as { candidate: Candidate }).candidate;
		const key = (c.authors[0] ?? 'anon').split(',')[0].toLowerCase() + (c.year ?? '') + 'x';
		c.in_library = key;
		const p = paper({ key, title: c.title, authors: c.authors, year: c.year, venue: c.venue, has_pdf: !!c.pdf_url });
		papers.push(p);
		return { paper: p, duplicate: false, matched: true, note: c.pdf_url ? '' : 'No open-access PDF. Attach it by hand.' } as T;
	}
	if (method === 'GET' && url.pathname === '/index/status')
		return { papers: papers.length, passages: 120, embedded: 0, model: 'nomic-embed-text', embed_error: 'no answer from http://localhost:11434/v1 (ConnectError)', job: { state: 'done', step: '', error: '', done: 0, total: 0 } } as T;
	if (method === 'POST' && url.pathname === '/index/update') return { state: 'running' } as T;
	if (method === 'POST' && url.pathname === '/index/search') {
		const words = String((_body as { query: string }).query).toLowerCase().split(/\W+/).filter((w) => w.length > 2);
		const hits = papers
			.filter((p) => words.some((w) => p.title.toLowerCase().includes(w)))
			.map((p, i) => ({ id: i, key: p.key, page: i % 2 ? 0 : 3, text: `${p.title}. Agents in a trust game send money to a partner, and the amount sent measures trust. We compare $\\beta$ across models and find the agents trust humans more than other agents.`, score: 0.03 - i / 1000, keyword_rank: i + 1, vector_rank: null }));
		return { hits, note: 'Keyword search only: no answer from http://localhost:11434/v1 (ConnectError)' } as T;
	}
	if (method === 'GET' && url.pathname === '/library/groups') return stubGroups as T;
	if (method === 'GET' && url.pathname === '/library/groups/naming')
		return { todo: stubGroups.groups.filter((g) => !g.name || url.searchParams.get('force') === 'true').map((g) => ({ id: g.id, system: 'Name the group.', prompt: g.label })) } as T;
	if (method === 'POST' && url.pathname === '/library/groups/names') return { named: 0, failed: [] } as T;
	if (method === 'POST' && url.pathname === '/library/groups/build') {
		stubGroups.job = { state: 'done', step: '', error: '', done: 0, total: 0 };
		stubGroups.built = Date.now() / 1000;
		stubGroups.stale = false;
		return { state: 'running' } as T;
	}
	if (method === 'GET' && url.pathname === '/library/export/bibtex') return '@misc{stub,\n  title = {Browser preview}\n}\n' as T;
	throw new Error('The library needs the desktop app.');
}

// For the power stand-in above. Giles's single-precision approximation is close enough here.
function erfinv(x: number): number {
	const w = -Math.log((1 - x) * (1 + x));
	let p: number;
	if (w < 5) {
		const v = w - 2.5;
		p = 2.81022636e-8;
		for (const c of [3.43273939e-7, -3.5233877e-6, -4.39150654e-6, 0.00021858087, -0.00125372503, -0.00417768164, 0.246640727, 1.50140941]) p = c + p * v;
	} else {
		const v = Math.sqrt(w) - 3;
		p = -0.000200214257;
		for (const c of [0.000100950558, 0.00134934322, -0.00367342844, 0.00573950773, -0.0076224613, 0.00943887047, 1.00167406, 2.83297682]) p = c + p * v;
	}
	return p * x;
}
