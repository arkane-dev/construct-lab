// Jupyter notebooks (nbformat 4): read into cells, write back the way Jupyter does, so a
// notebook saved here diffs cleanly against one saved by Jupyter. Fields this app doesn't
// use are kept as they were.
import type { Output } from './kernels.svelte';

export type CellType = 'code' | 'markdown' | 'raw';

export interface Cell {
	id: string;
	cell_type: CellType;
	source: string;
	metadata: Record<string, unknown>;
	outputs: Output[]; // code cells only
	execution_count: number | null;
	/** Keys this app doesn't use, such as attachments, kept for writing back. */
	rest: Record<string, unknown>;
}

export interface Notebook {
	cells: Cell[];
	metadata: Record<string, unknown>;
	nbformat: number;
	nbformat_minor: number;
	rest: Record<string, unknown>;
}

/** Multiline strings come as a string or a list of lines. */
const joined = (v: unknown): string => (Array.isArray(v) ? v.join('') : typeof v === 'string' ? v : '');

/** Jupyter's way to store text: lines, each keeping its newline. */
export function lines(s: string): string[] {
	if (!s) return [];
	return s.split(/(?<=\n)/);
}

let counter = 0;
export function newId(): string {
	counter = (counter + 1) % 1e6;
	const r = Math.random().toString(36).slice(2, 10);
	return (r + counter.toString(36)).slice(0, 12).padEnd(8, '0');
}

function readOutput(o: Record<string, unknown>): Output {
	const out = { ...o } as Record<string, unknown>;
	if ('text' in out) out.text = joined(out.text);
	if (out.data && typeof out.data === 'object') {
		const d: Record<string, string> = {};
		for (const [k, v] of Object.entries(out.data as Record<string, unknown>)) {
			// JSON outputs (application/json) are objects: keep them as text.
			d[k] = typeof v === 'string' || Array.isArray(v) ? joined(v) : JSON.stringify(v);
		}
		out.data = d;
	}
	return out as unknown as Output;
}

function writeOutput(o: Output): Record<string, unknown> {
	const out: Record<string, unknown> = { ...o };
	if (typeof out.text === 'string') out.text = lines(out.text);
	if (o.data) {
		const d: Record<string, unknown> = {};
		for (const [k, v] of Object.entries(o.data)) {
			if (k === 'application/json' || k.endsWith('+json')) {
				try {
					d[k] = JSON.parse(v);
					continue;
				} catch {
					/* keep as text */
				}
			}
			// Images are one base64 string; text types are lines.
			d[k] = k.startsWith('image/') && k !== 'image/svg+xml' ? v : lines(v);
		}
		out.data = d;
	}
	if (o.output_type === 'execute_result' || o.output_type === 'display_data') out.metadata ??= {};
	if (o.output_type === 'execute_result') out.execution_count ??= null;
	return out;
}

export function parse(text: string): Notebook {
	const raw = JSON.parse(text) as Record<string, unknown>;
	if (!raw || typeof raw !== 'object' || !Array.isArray(raw.cells)) throw new Error('Not a Jupyter notebook: there is no list of cells.');
	const nbformat = Number(raw.nbformat ?? 4);
	if (nbformat !== 4) throw new Error(`This notebook is nbformat ${nbformat}. Only version 4 opens here.`);
	const { cells, metadata, nbformat: _n, nbformat_minor, ...rest } = raw;
	void _n;
	return {
		cells: (cells as Record<string, unknown>[]).map((c) => {
			const { id, cell_type, source, metadata: m, outputs, execution_count, ...crest } = c;
			const type = (['code', 'markdown', 'raw'].includes(String(cell_type)) ? cell_type : 'raw') as CellType;
			return {
				id: typeof id === 'string' && id ? id : newId(),
				cell_type: type,
				source: joined(source),
				metadata: (m as Record<string, unknown>) ?? {},
				outputs: Array.isArray(outputs) ? outputs.map((o) => readOutput(o as Record<string, unknown>)) : [],
				execution_count: typeof execution_count === 'number' ? execution_count : null,
				rest: crest
			};
		}),
		metadata: (metadata as Record<string, unknown>) ?? {},
		nbformat: 4,
		nbformat_minor: Number(nbformat_minor ?? 5),
		rest
	};
}

/** JSON with keys sorted and one-space indents, as Jupyter writes it. */
function stable(v: unknown): unknown {
	if (Array.isArray(v)) return v.map(stable);
	if (v && typeof v === 'object') {
		const out: Record<string, unknown> = {};
		for (const k of Object.keys(v as object).sort()) out[k] = stable((v as Record<string, unknown>)[k]);
		return out;
	}
	return v;
}

export function serialize(nb: Notebook): string {
	const withIds = nb.nbformat_minor >= 5;
	const cells = nb.cells.map((c) => {
		const out: Record<string, unknown> = { ...c.rest, cell_type: c.cell_type, metadata: c.metadata, source: lines(c.source) };
		if (withIds) out.id = c.id;
		if (c.cell_type === 'code') {
			out.outputs = c.outputs.map(writeOutput);
			out.execution_count = c.execution_count;
		}
		return out;
	});
	const doc = { ...nb.rest, cells, metadata: nb.metadata, nbformat: 4, nbformat_minor: nb.nbformat_minor };
	return JSON.stringify(stable(doc), null, 1) + '\n';
}

/** A new notebook with one empty code cell, for the project's Python. */
export function blank(): string {
	return serialize({
		cells: [{ id: newId(), cell_type: 'code', source: '', metadata: {}, outputs: [], execution_count: null, rest: {} }],
		metadata: { kernelspec: { display_name: 'Python 3', language: 'python', name: 'python3' }, language_info: { name: 'python' } },
		nbformat: 4,
		nbformat_minor: 5,
		rest: {}
	});
}

export function newCell(type: CellType): Cell {
	return { id: newId(), cell_type: type, source: '', metadata: {}, outputs: [], execution_count: null, rest: {} };
}
