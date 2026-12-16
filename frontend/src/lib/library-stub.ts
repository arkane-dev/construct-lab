// A small in-memory library for the browser preview (`npm run dev` without Wails), so the
// Library view can be built, screenshot and accessibility-checked without the desktop app.
import type { Paper } from './library';

const now = Date.now() / 1000;
const paper = (p: Partial<Paper>): Paper => ({
	key: '', title: '', authors: [], year: null, venue: '', doi: '', arxiv: '', url: '', abstract: '', kind: 'article',
	pages: 0, has_pdf: false, source: 'arxiv', extra: {}, added: now, updated: now, collections: ['stub'], notes: 0, ...p
});

const papers: Paper[] = [
	paper({ key: 'xie2024large', title: 'Can Large Language Model Agents Simulate Human Trust Behavior?', authors: ['Xie, Chengxing', 'Chen, Canyu', 'Jia, Feiran'], year: 2024, venue: 'NeurIPS', arxiv: '2402.04559', has_pdf: true, pages: 47, notes: 3, abstract: 'We study whether LLM agents can simulate human trust behaviour, using the Trust Game and related games from behavioural economics.' }),
	paper({ key: 'xie2024ai', title: 'AI Metropolis: Scaling Large Language Model-based Multi-Agent Simulation with Out-of-order Execution', authors: ['Xie, Zhiqiang', 'Kang, Hao'], year: 2024, venue: 'arXiv', arxiv: '2411.03519', has_pdf: true, pages: 14 }),
	paper({ key: 'law2015simulation', title: 'Simulation Modeling and Analysis', authors: ['Law, Averill M.'], year: 2015, venue: 'McGraw-Hill', kind: 'book', source: 'bibtex' }),
	paper({ key: 'gao2023large', title: 'Large Language Models Empowered Agent-based Modeling and Simulation: A Survey and Perspectives', authors: ['Gao, Chen', 'Lan, Xiaochong'], year: 2023, venue: 'arXiv', arxiv: '2312.11970', has_pdf: true, pages: 49, notes: 1, collections: [] })
];

export async function browserCall<T>(method: string, path: string, _body?: unknown): Promise<T> {
	const url = new URL(path, 'http://stub');
	if (method === 'GET' && url.pathname === '/library/papers') {
		const c = url.searchParams.get('collection') ?? '';
		const s = (url.searchParams.get('q') ?? '').toLowerCase();
		return papers.filter((p) => (!c || p.collections.includes(c)) && (!s || (p.title + p.authors.join()).toLowerCase().includes(s))) as T;
	}
	if (method === 'GET' && url.pathname.startsWith('/library/papers/') && url.pathname.endsWith('/notes')) return [] as T;
	if (method === 'GET' && url.pathname === '/library/export/bibtex') return '@misc{stub,\n  title = {Browser preview}\n}\n' as T;
	throw new Error('The library needs the desktop app.');
}
