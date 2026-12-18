// Python language support in the Code view: completion, hover docs, signature help and
// diagnostics from basedpyright, one server per project. The server reads the project's own
// .venv, so it knows the packages the code imports. A pyrightconfig.json or [tool.basedpyright]
// in pyproject.toml wins over the settings here.
import type { Extension } from '@codemirror/state';
import { keymap, EditorView } from '@codemirror/view';
import { lintGutter, lintKeymap, forEachDiagnostic } from '@codemirror/lint';
import {
	LSPClient,
	serverCompletion,
	hoverTooltips,
	signatureHelp,
	serverDiagnostics,
	formatKeymap,
	renameKeymap,
	jumpToDefinitionKeymap,
	findReferencesKeymap,
	type Transport
} from '@codemirror/lsp-client';
import { backend } from './backend';
import { ProjectWorkspace, cellUri, type NotebookCell } from './lsp-workspace';
import { open as openFile } from './code.svelte';

export const lsp = $state<{ root: string; state: 'off' | 'starting' | 'ready' | 'error'; message: string }>({
	root: '',
	state: 'off',
	message: ''
});

/** Problems in the file open in the Code view, for its file bar. */
export const problems = $state({ path: '', errors: 0, warnings: 0 });

function counter(path: string): Extension {
	return EditorView.updateListener.of((u) => {
		let errors = 0,
			warnings = 0;
		forEachDiagnostic(u.state, (d) => (d.severity === 'error' ? errors++ : d.severity === 'warning' && warnings++));
		if (problems.path !== path || problems.errors !== errors || problems.warnings !== warnings) Object.assign(problems, { path, errors, warnings });
	});
}

// The signature counter ("1/12") sits left of the text: leave it room.
const look = EditorView.theme({
	'.cm-tooltip.cm-lsp-signature-multiple': { paddingLeft: '3em' },
	'.cm-lsp-signature-tooltip .cm-lsp-signature-num': { left: '6px', top: '6px', color: 'var(--nd-text-dim, #a6a3cf)' }
});

interface Conn {
	root: string;
	id: string;
	client: LSPClient;
	ready: Promise<LSPClient | null>;
	offs: (() => void)[];
}
let conn: Conn | null = null;

/** A file URI for a path in the project, as the server expects: file:///home/… or file:///C:/… */
export function fileUri(root: string, rel: string): string {
	let p = `${root.replace(/\\/g, '/').replace(/\/+$/, '')}/${rel.replace(/\\/g, '/').replace(/^\/+/, '')}`;
	if (!p.startsWith('/')) p = '/' + p;
	return 'file://' + p.split('/').map((seg) => (/^[A-Za-z]:$/.test(seg) ? seg : encodeURIComponent(seg))).join('/');
}

/** Settings the server asks for with workspace/configuration. */
function settings(python: string): Record<string, unknown> {
	const analysis = {
		// basedpyright's default ("recommended") flags most research code. "standard" is pyright's default.
		typeCheckingMode: 'standard',
		diagnosticMode: 'openFilesOnly',
		autoImportCompletions: true,
		useLibraryCodeForTypes: true
	};
	return {
		python: python ? { pythonPath: python, analysis } : { analysis },
		basedpyright: { analysis },
		'python.analysis': analysis,
		'basedpyright.analysis': analysis
	};
}

/** Answers for requests the server sends us. undefined: not one we handle. */
function answer(method: string, params: any, python: string, root: string): unknown {
	switch (method) {
		case 'workspace/configuration': {
			const all = settings(python);
			return (params?.items ?? []).map((it: { section?: string }) => {
				if (!it.section) return all;
				let v: any = all[it.section];
				if (v === undefined) {
					v = all;
					for (const k of it.section.split('.')) v = v?.[k];
				}
				return v ?? null;
			});
		}
		case 'workspace/workspaceFolders':
			return [{ uri: fileUri(root, ''), name: root.split(/[\\/]/).pop() ?? root }];
		case 'client/registerCapability':
		case 'client/unregisterCapability':
		case 'window/workDoneProgress/create':
			return null;
		default:
			return undefined;
	}
}

// Server docs are Markdown, rendered to HTML by the client. Docstrings come from any package
// in the .venv, so strip anything that could run.
function sanitize(html: string): string {
	const doc = new DOMParser().parseFromString(`<div>${html}</div>`, 'text/html');
	doc.querySelectorAll('script, style, iframe, object, embed, link, meta, form, base').forEach((e) => e.remove());
	for (const el of doc.querySelectorAll('*')) {
		for (const a of [...el.attributes]) {
			const bad = a.name.startsWith('on') || (/^(href|src|xlink:href|action)$/i.test(a.name) && /^\s*(javascript|data|vbscript):/i.test(a.value));
			if (bad) el.removeAttribute(a.name);
		}
	}
	return doc.body.firstElementChild?.innerHTML ?? '';
}

function stop() {
	if (!conn) return;
	const c = conn;
	conn = null;
	c.offs.forEach((off) => off());
	if (c.client.connected) c.client.disconnect();
	backend.lspStop(c.id).catch(() => {});
}

function connect(root: string): Conn {
	const client = new LSPClient({
		rootUri: fileUri(root, ''),
		workspace: (client) => new ProjectWorkspace(client, { show: (uri) => show(root, uri) }),
		timeout: 10000,
		sanitizeHTML: sanitize,
		extensions: [
			{ clientCapabilities: { workspace: { configuration: true, workspaceFolders: true } } },
			serverCompletion({ override: true }),
			hoverTooltips(),
			signatureHelp(),
			serverDiagnostics(),
			lintGutter(),
			look,
			// Ctrl+Shift+M lists the problems; F8 moves to the next one.
			keymap.of([...lintKeymap, ...formatKeymap, ...renameKeymap, ...jumpToDefinitionKeymap, ...findReferencesKeymap])
		]
	});
	const c: Conn = { root, id: '', client, ready: Promise.resolve(null), offs: [] };
	lsp.root = root;
	lsp.state = 'starting';
	lsp.message = 'Starting Python language support…';
	c.ready = (async () => {
		try {
			const info = await backend.lspStart(root);
			if (conn !== c) {
				backend.lspStop(info.id).catch(() => {});
				return null;
			}
			c.id = info.id;
			let handlers: ((m: string) => void)[] = [];
			c.offs.push(
				backend.onLsp(info.id, (msg) => {
					let v: any;
					try {
						v = JSON.parse(msg);
					} catch {
						return;
					}
					if (v && 'id' in v && 'method' in v) {
						const result = answer(v.method, v.params, info.python, info.root);
						if (result !== undefined) {
							backend.lspSend(info.id, JSON.stringify({ jsonrpc: '2.0', id: v.id, result })).catch(() => {});
							return;
						}
					}
					for (const h of handlers) h(msg);
				}),
				backend.onLspExit(info.id, () => {
					if (conn !== c) return;
					stop();
					lsp.state = 'error';
					lsp.message = 'The Python language server stopped. Reopen the file to start it again.';
				})
			);
			const transport: Transport = {
				send: (m) => void backend.lspSend(info.id, m).catch(() => {}),
				subscribe: (h) => void handlers.push(h),
				unsubscribe: (h) => void (handlers = handlers.filter((x) => x !== h))
			};
			client.connect(transport);
			await client.initializing;
			if (conn !== c) return null;
			lsp.state = 'ready';
			lsp.message = info.python ? '' : 'No .venv in this project: imports from it show as missing.';
			return client;
		} catch (e) {
			if (conn === c) {
				conn = null;
				lsp.state = 'error';
				lsp.message = String((e as Error)?.message ?? e);
			}
			return null;
		}
	})();
	return c;
}

/** The project path of a file URI, or null if the file is outside the project. */
export function relPath(root: string, uri: string): string | null {
	if (!uri.startsWith('file://')) return null;
	let p = decodeURIComponent(uri.slice('file://'.length));
	if (/^\/[A-Za-z]:/.test(p)) p = p.slice(1); // file:///C:/… on Windows
	const r = root.replace(/\\/g, '/').replace(/\/+$/, '');
	const windows = /^[A-Za-z]:/.test(r);
	const [a, b] = windows ? [p.toLowerCase(), r.toLowerCase()] : [p, r];
	return a.startsWith(b + '/') ? p.slice(r.length + 1) : null;
}

let noticeTimer: ReturnType<typeof setTimeout> | undefined;
function notice(text: string) {
	lsp.message = text;
	clearTimeout(noticeTimer);
	noticeTimer = setTimeout(() => lsp.message === text && (lsp.message = ''), 8000);
}

// Go to definition in another file: open it in a tab. Library code outside the project, such
// as the standard library's stubs, can't open here.
function show(root: string, uri: string): boolean {
	const rel = relPath(root, uri);
	if (rel === null) {
		const name = decodeURIComponent(uri).split('/').pop();
		notice(`That definition is in ${name}, outside the project. It can't open here.`);
		return false;
	}
	openFile(rel).catch((e) => notice(String((e as Error)?.message ?? e)));
	return true;
}

const workspaceOf = (root: string) => (conn?.root === root ? (conn.client.workspace as ProjectWorkspace) : null);

/**
 * Language support for a notebook's code cells. Returns a function that gives each cell's
 * editor its extension, or null if the server can't run. Call syncNotebook first, then
 * whenever cells are added, removed, moved or retyped.
 */
export async function notebookSupport(root: string, path: string): Promise<((cellId: string) => Extension) | null> {
	if (conn && conn.root !== root) stop();
	if (!conn) conn = connect(root);
	const client = await conn.ready;
	if (!client) return null;
	const nb = fileUri(root, path);
	return (id) => client.plugin(cellUri(nb, id), 'python');
}

export function syncNotebook(root: string, path: string, cells: NotebookCell[]) {
	workspaceOf(root)?.setNotebook(fileUri(root, path), cells);
}

export function closeNotebook(root: string, path: string) {
	workspaceOf(root)?.closeNotebook(fileUri(root, path));
}

/** Language support for one Python file of a project, or nothing if the server can't run. */
export async function pythonSupport(root: string, path: string): Promise<Extension> {
	if (conn && conn.root !== root) stop();
	if (!conn) conn = connect(root);
	const client = await conn.ready;
	return client ? [client.plugin(fileUri(root, path), 'python'), counter(path)] : [];
}

/** Stop the server, as when the project closes. */
export function stopPython() {
	stop();
	lsp.state = 'off';
	lsp.message = '';
}
