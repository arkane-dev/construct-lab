// Running Python from the Code view. Each file gets its own kernel in the project's Python,
// so state carries between runs as in a notebook. Runs are polled: each poll waits up to a
// second on the service for new output.
import { backend } from './backend';

export interface Output {
	output_type: 'stream' | 'display_data' | 'execute_result' | 'error';
	name?: 'stdout' | 'stderr';
	text?: string;
	data?: Record<string, string>;
	execution_count?: number | null;
	ename?: string;
	evalue?: string;
	traceback?: string[];
}

export interface KernelRun {
	id: string;
	root: string;
	path: string;
	state: 'queued' | 'starting' | 'running' | 'done' | 'error' | 'interrupted';
	step: string;
	error: string;
	execution_count: number | null;
	outputs: Output[];
	version: number;
	/** The first line of the code, to label the run. */
	label: string;
}

export const FINISHED = ['done', 'error', 'interrupted'];
const KEEP = 30; // runs kept per file

export const kernel = $state<{ root: string; runs: Record<string, KernelRun[]> }>({ root: '', runs: {} });

export function useRoot(root: string) {
	if (kernel.root === root) return;
	kernel.root = root;
	kernel.runs = {};
}

export function runsFor(path: string): KernelRun[] {
	return kernel.runs[path] ?? [];
}

export function busy(path: string): boolean {
	return runsFor(path).some((r) => !FINISHED.includes(r.state));
}

function labelOf(code: string): string {
	const line = code.split('\n').find((l) => l.trim() && !/^#\s*%%/.test(l.trim())) ?? '';
	return line.trim().slice(0, 60);
}

/** Runs code in the file's kernel. onstart gets the live run, which fills in as output comes. */
export async function run(path: string, code: string, onstart?: (r: KernelRun) => void): Promise<KernelRun | undefined> {
	const root = kernel.root;
	// mlflow in the code logs to the project's own tracking server.
	const t = await backend.trackingInfo(root).catch(() => null);
	const env: Record<string, string> = t?.uri ? { MLFLOW_TRACKING_URI: t.uri, MLFLOW_TRACKING_TOKEN: t.token } : {};
	const started = await backend.call<KernelRun>('POST', '/kernels/run', { root, path, code, env });
	// Read the list back from the state: `??=` would hand back the plain array, not the reactive one.
	if (!kernel.runs[path]) kernel.runs[path] = [];
	const list = kernel.runs[path];
	list.push({ ...started, label: labelOf(code) });
	if (list.length > KEEP) list.splice(0, list.length - KEEP);
	let r = list[list.length - 1];
	onstart?.(r);
	while (!FINISHED.includes(r.state)) {
		const next = await backend.call<KernelRun>('GET', `/kernels/runs/${r.id}?since=${r.version}&wait=1`);
		if (kernel.root !== root) return; // another project opened meanwhile
		Object.assign(r, next);
		r = list.find((x) => x.id === r.id) ?? r;
	}
	return r;
}

const act = (what: string, path: string) => backend.call('POST', `/kernels/${what}`, { root: kernel.root, path });
export const interrupt = (path: string) => act('interrupt', path);
export const restart = (path: string) => act('restart', path);
export const shutdownAll = () => act('shutdown', '');

export function clear(path: string) {
	kernel.runs[path] = runsFor(path).filter((r) => !FINISHED.includes(r.state));
}

/**
 * The code to run at a cursor: the selection if there is one, else the `# %%` cell around the
 * cursor, else the whole file. Cells are the convention VS Code, Spyder and Jupytext share.
 */
export function cellAt(text: string, from: number, to: number): { code: string; start: number; end: number } {
	if (to > from) return { code: text.slice(from, to), start: from, end: to };
	const marks: number[] = [];
	const re = /^#\s*%%.*$/gm;
	for (let m = re.exec(text); m; m = re.exec(text)) marks.push(m.index);
	if (!marks.length) return { code: text, start: 0, end: text.length };
	let start = 0;
	let end = text.length;
	for (const m of marks) {
		if (m <= from) start = m;
		else {
			end = m;
			break;
		}
	}
	return { code: text.slice(start, end), start, end };
}

/** Terminal colour codes in tracebacks, removed for plain display. */
export function stripAnsi(s: string): string {
	// eslint-disable-next-line no-control-regex
	return s.replace(/\x1b\[[0-9;?]*[A-Za-z]/g, '');
}
