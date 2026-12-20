// The paper library, through the Python service.
import { backend } from './backend';

export interface Paper {
	key: string;
	title: string;
	authors: string[]; // "Family, Given"
	year: number | null;
	venue: string;
	doi: string;
	arxiv: string;
	url: string;
	abstract: string;
	kind: string;
	pages: number;
	has_pdf: boolean;
	source: string;
	extra: Record<string, string>;
	added: number;
	updated: number;
	collections: string[];
	notes: number;
}

export interface Imported {
	paper: Paper;
	duplicate: boolean;
	matched: boolean;
}

export interface Note {
	id: number;
	key: string;
	page: number;
	quote: string;
	prefix: string;
	suffix: string;
	body: string;
	created: number;
	updated: number;
}

export interface Group {
	id: string;
	level: number; // 0 is the top
	parent: string | null;
	label: string; // key phrases, from the build
	name: string; // from a model, '' until named
	summary: string;
	phrases: string[];
	papers: { key: string; chunks: number; share: number }[];
}

export interface Groups {
	built: number | null; // unix seconds
	seconds: number | null;
	papers: number;
	chunks: number;
	phrases: number;
	stale: boolean | null; // papers changed since the build
	job: { state: 'idle' | 'running' | 'done' | 'error'; step: string; error: string; done: number; total: number };
	groups: Group[];
}

export interface Candidate {
	title: string;
	authors: string[];
	year: number | null;
	venue: string;
	doi: string;
	arxiv: string;
	url: string;
	abstract: string;
	kind: string;
	pdf_url: string;
	open_access: boolean;
	cited_by: number | null;
	found_in: string[];
	in_library: string; // the key, or ''
	versions?: { title: string; year: number | null; venue: string; doi: string }[];
}

export interface SearchQuery {
	query: string;
	sources?: string[];
	n?: number;
	year_from?: number | null;
	year_to?: number | null;
	open_access?: boolean;
}

export interface Hit {
	id: number;
	key: string;
	page: number; // 0: title and abstract
	text: string;
	score: number;
	keyword_rank: number | null;
	vector_rank: number | null;
}

export interface IndexStatus {
	papers: number;
	passages: number;
	embedded: number;
	model: string;
	embed_error: string;
	job: { state: string; step: string; error: string; done: number; total: number };
}

export interface QaSource {
	n: number;
	id: number;
	key: string;
	page: number;
	text: string;
	title: string;
	label: string; // "Xie et al. 2024, p. 5"
}
export type Verdict = 'supported' | 'partial' | 'contradicted' | 'unsupported' | 'uncited' | 'unchecked';
export interface QaSentence {
	text: string;
	refs: number[];
	claim: number | null; // null: not a claim (a lead-in, a short aside)
	added?: boolean; // the refs came from the sentences around it, not from the model
	verdict?: Verdict;
	note?: string;
}
export interface QaResult {
	refused: boolean;
	blocks: { kind: 'p' | 'li'; sentences: QaSentence[] }[];
	tally?: Record<Verdict, number>;
	id?: number;
}
export interface QaCheck {
	claim: number;
	system: string;
	prompt: string;
}
export interface SavedAnswer {
	id: number;
	collection: string;
	question: string;
	answer: string;
	result: QaResult;
	sources: QaSource[];
	model: string;
	created: number;
}

export interface ReviewSection {
	title: string;
	summary: string;
	keys: string[]; // the section's papers
	group: string; // the group it came from, '' for "Other work"
	answer?: string;
	sources?: QaSource[];
	result?: QaResult;
}
export interface Review {
	id?: number;
	collection: string;
	title: string;
	question: string;
	sections: ReviewSection[];
	model: string;
	created?: number;
	updated?: number;
}
export interface ReviewListing extends Omit<Review, 'sections'> {
	sections: number;
}

export type Metadata = Partial<Pick<Paper, 'title' | 'authors' | 'year' | 'venue' | 'doi' | 'arxiv' | 'url' | 'abstract' | 'kind' | 'source'>>;

const q = (params: Record<string, string>) => '?' + new URLSearchParams(params).toString();
const enc = encodeURIComponent;

export const library = {
	list: (collection = '', search = '') => backend.call<Paper[]>('GET', '/library/papers' + q({ collection, q: search })),
	get: (key: string) => backend.call<Paper>('GET', `/library/papers/${enc(key)}`),
	edit: (key: string, fields: Metadata) => backend.call<Paper>('PATCH', `/library/papers/${enc(key)}`, { fields }),
	remove: (key: string) => backend.call('DELETE', `/library/papers/${enc(key)}`),
	importPdf: (path: string, collection: string) => backend.call<Imported>('POST', '/library/import/pdf', { path, collection }),
	importBibtex: (path: string, collection: string) => backend.call<Imported[]>('POST', '/library/import/bibtex', { path, collection }),
	attachPdf: (key: string, path: string) => backend.call<Paper>('POST', `/library/papers/${enc(key)}/pdf`, { path }),
	exportBibtex: (collection = '') => backend.call<string>('GET', '/library/export/bibtex' + q({ collection })),
	lookup: (by: { doi?: string; arxiv?: string; query?: string }) => backend.call<Metadata[]>('POST', '/library/lookup', by),
	collect: (collection: string, keys: string[]) => backend.call('POST', `/library/collections/${enc(collection)}/add`, { keys }),
	uncollect: (collection: string, keys: string[]) => backend.call('POST', `/library/collections/${enc(collection)}/remove`, { keys }),
	notes: (key: string) => backend.call<Note[]>('GET', `/library/papers/${enc(key)}/notes`),
	addNote: (key: string, n: Pick<Note, 'page' | 'quote' | 'prefix' | 'suffix' | 'body'>) => backend.call<Note>('POST', `/library/papers/${enc(key)}/notes`, n),
	editNote: (id: number, body: string) => backend.call<Note>('PATCH', `/library/notes/${id}`, { body }),
	removeNote: (id: number) => backend.call('DELETE', `/library/notes/${id}`),
	groups: (collection = '') => backend.call<Groups>('GET', '/library/groups' + q({ collection })),
	buildGroups: (collection = '') => backend.call('POST', '/library/groups/build', { collection }),
	search: (q: SearchQuery) => backend.call<{ results: Candidate[]; errors: Record<string, string> }>('POST', '/library/search', q),
	fetch: (candidate: Candidate, collection: string) =>
		backend.call<Imported & { note: string }>('POST', '/library/fetch', { candidate, collection }),
	passages: (query: string, collection: string, k = 12) =>
		backend.call<{ hits: Hit[]; note: string }>('POST', '/index/search', { query, collection, k }),
	indexStatus: () => backend.call<IndexStatus>('GET', '/index/status'),
	reindex: () => backend.call<{ state: string }>('POST', '/index/update'),
	qaPrepare: (question: string, collection: string) =>
		backend.call<{ sources: QaSource[]; system: string; prompt: string; note: string }>('POST', '/qa/prepare', { question, collection }),
	/** fill 'inherit': a sentence that cites nothing takes the sources of the cited sentences around it. */
	qaClaims: (answer: string, sources: QaSource[], fill = '') =>
		backend.call<QaResult & { checks: QaCheck[] }>('POST', '/qa/claims', { answer, sources, fill }),
	qaApply: (b: { answer: string; sources: QaSource[]; replies: Record<number, string>; question: string; collection: string; model: string; fill?: string }) =>
		backend.call<QaResult>('POST', '/qa/apply', b),
	answers: (collection: string) => backend.call<SavedAnswer[]>('GET', `/qa/answers?collection=${enc(collection)}`),
	deleteAnswer: (id: number) => backend.call<{ ok: boolean }>('DELETE', `/qa/answers/${id}`),
	groupsToName: (collection: string, force = false) =>
		backend.call<{ todo: { id: string; system: string; prompt: string }[] }>('GET', `/library/groups/naming?collection=${enc(collection)}&force=${force}`),
	saveGroupNames: (collection: string, replies: Record<string, string>, model: string) =>
		backend.call<{ named: number; failed: string[] }>('POST', '/library/groups/names', { collection, replies, model }),
	reviewOutline: (collection: string) =>
		backend.call<{ sections: ReviewSection[]; grouped: boolean; stale: boolean | null }>('GET', `/review/outline?collection=${enc(collection)}`),
	reviewSection: (s: { title: string; summary: string; keys: string[]; question: string }) =>
		backend.call<{ sources: QaSource[]; system: string; prompt: string; note: string }>('POST', '/review/section', s),
	paperDraft: (b: { heading: string; notes: string; collection: string; results: { name: string; text: string; status: string }[]; library: boolean }) =>
		backend.call<{ sources: QaSource[]; system: string; prompt: string; note: string }>('POST', '/paper/draft', b),
	paperLatex: (b: { heading: string; result: QaResult; sources: QaSource[]; level?: string }) =>
		backend.call<{ text: string; cited: string[]; flags: number }>('POST', '/paper/latex', b),
	reviewSave: (r: Review) => backend.call<{ id: number }>('POST', '/review/save', r),
	reviews: (collection: string) => backend.call<ReviewListing[]>('GET', `/review/list?collection=${enc(collection)}`),
	review: (id: number) => backend.call<Review>('GET', `/review/${id}`),
	deleteReview: (id: number) => backend.call<{ ok: boolean }>('DELETE', `/review/${id}`),
	exportReview: (id: number, format: 'markdown' | 'latex') =>
		backend.call<{ text: string; bib: string; flags: number; cited: number }>('GET', `/review/${id}/export?format=${format}`),
	pdfUrl: (key: string) => `/library-files/${enc(key)}/original.pdf`
};

/** "Yao, Shunyu" → "Yao". Three or more authors → "Yao et al." */
export const verdictLabels: Record<Verdict, string> = {
	supported: 'supported', partial: 'partly supported', contradicted: 'sources disagree',
	unsupported: 'not in the cited passage', uncited: 'no source', unchecked: 'not checked'
};

/** "12 claims: 10 supported, 1 partly supported, 1 no source." */
export function tallyText(r: QaResult): string {
	if (!r.tally) return '';
	const t = r.tally;
	const total = Object.values(t).reduce((a, b) => a + b, 0);
	const parts = (Object.keys(verdictLabels) as Verdict[]).filter((v) => v !== 'supported' && t[v]).map((v) => `${t[v]} ${verdictLabels[v]}`);
	return `${total} ${total === 1 ? 'claim' : 'claims'}: ${t.supported} supported${parts.length ? ', ' + parts.join(', ') : ''}.`;
}

/** The reader, opened at a passage: its page, highlighted by its first words. */
export function passageHref(key: string, page: number, text: string): string {
	const q = text.split(/\s+/).slice(0, 12).join(' ');
	return `#/library/read?key=${encodeURIComponent(key)}&page=${page}&q=${encodeURIComponent(q)}`;
}

export function authorsShort(authors: string[]): string {
	const fam = authors.map((a) => a.split(',')[0].trim());
	if (fam.length === 0) return '—';
	if (fam.length === 1) return fam[0];
	if (fam.length === 2) return `${fam[0]} and ${fam[1]}`;
	return `${fam[0]} et al.`;
}
