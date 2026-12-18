// The language client's view of the project: which files are open in editors, and how their
// edits reach the server. Plain files are text documents. Notebook cells are cells of a
// notebook document (LSP 3.17), so the server reads them in order, as one program: a name
// defined in one cell is known in the next.
import { Workspace, LSPPlugin, type LSPClient, type WorkspaceFile } from '@codemirror/lsp-client';
import type { EditorView } from '@codemirror/view';
import type { Text, ChangeSet } from '@codemirror/state';

// Not exported by the client.
type WorkspaceFileUpdate = { file: WorkspaceFile; prevDoc: Text; changes: ChangeSet };

const CELL = 'vscode-notebook-cell:';

/** The URI of one notebook cell. basedpyright reads the notebook path from it and ignores the id. */
export const cellUri = (notebookUri: string, id: string) => `${CELL}${notebookUri.slice('file://'.length)}#${id}`;

/** The notebook a cell URI belongs to, or null for other URIs. */
export const notebookOf = (uri: string) => (uri.startsWith(CELL) ? 'file://' + uri.slice(CELL.length).replace(/#.*$/, '') : null);

class File implements WorkspaceFile {
	constructor(
		public uri: string,
		public languageId: string,
		public version: number,
		public doc: Text,
		public view: EditorView
	) {}
	getView() {
		return this.view;
	}
}

export interface NotebookCell {
	id: string;
	source: string;
}

interface Notebook {
	uri: string;
	version: number;
	cells: NotebookCell[]; // code cells only, in order
	open: boolean; // the server has it
}

export interface Host {
	/** Open a file in an editor. False if it can't be opened here, such as a file outside the project. */
	show(uri: string): boolean;
}

export class ProjectWorkspace extends Workspace {
	files: File[] = [];
	private versions: Record<string, number> = {};
	private notebooks = new Map<string, Notebook>();
	private waiting = new Map<string, (v: EditorView | null) => void>();
	private live = false; // initialized, so notifications may go out

	constructor(
		client: LSPClient,
		private host: Host
	) {
		super(client);
	}

	private nextVersion(uri: string) {
		return (this.versions[uri] = (this.versions[uri] ?? -1) + 1);
	}

	getFile(uri: string): File | null {
		return this.files.find((f) => f.uri === uri) ?? null;
	}

	/** Take an editor's edits into its file. Returns what changed, or null. */
	private take(file: File) {
		const plugin = LSPPlugin.get(file.view);
		if (!plugin || plugin.unsyncedChanges.empty) return null;
		const update = { file, changes: plugin.unsyncedChanges, prevDoc: file.doc };
		file.doc = file.view.state.doc;
		file.version = this.nextVersion(file.uri);
		plugin.clear();
		return update;
	}

	syncFiles(): readonly WorkspaceFileUpdate[] {
		const plain: WorkspaceFileUpdate[] = [];
		const cells = new Map<string, { document: { uri: string; version: number }; changes: { text: string }[] }[]>();
		for (const file of this.files) {
			const nb = notebookOf(file.uri);
			if (nb && !this.notebooks.get(nb)?.open) continue; // sent in full when the notebook opens
			const update = this.take(file);
			if (!update) continue;
			if (!nb) {
				plain.push(update);
				continue;
			}
			// Cells are short: send the whole text.
			if (!cells.has(nb)) cells.set(nb, []);
			cells.get(nb)!.push({ document: { uri: file.uri, version: file.version }, changes: [{ text: file.doc.toString() }] });
		}
		for (const [uri, textContent] of cells) {
			const n = this.notebooks.get(uri)!;
			n.version++;
			this.client.notification('notebookDocument/didChange', {
				notebookDocument: { uri, version: n.version },
				change: { cells: { textContent } }
			});
		}
		return plain;
	}

	openFile(uri: string, languageId: string, view: EditorView) {
		const old = this.getFile(uri);
		if (old) {
			old.view = view; // a new editor for a file already open
		} else {
			const file = new File(uri, languageId, this.nextVersion(uri), view.state.doc, view);
			this.files.push(file);
			if (!notebookOf(uri)) {
				if (this.live) this.client.didOpen(file);
			} else {
				const n = this.notebooks.get(notebookOf(uri)!);
				// The server got this cell's text when the notebook opened. If the editor holds other text, send it.
				const sent = n?.cells.find((c) => cellUri(n.uri, c.id) === uri)?.source;
				if (n?.open && sent !== undefined && sent !== file.doc.toString()) this.reopen(n);
			}
		}
		const resolve = this.waiting.get(uri);
		if (resolve) {
			this.waiting.delete(uri);
			resolve(view);
		}
	}

	closeFile(uri: string, view: EditorView) {
		const file = this.getFile(uri);
		if (!file || file.view !== view) return;
		this.files = this.files.filter((f) => f !== file);
		if (!notebookOf(uri) && this.live) this.client.didClose(uri);
	}

	connected() {
		this.live = true;
		for (const f of this.files) if (!notebookOf(f.uri)) this.client.didOpen(f);
		for (const n of this.notebooks.values()) this.open(n);
	}

	disconnected() {
		this.live = false;
		for (const n of this.notebooks.values()) n.open = false;
	}

	async requestFile(uri: string) {
		return this.getFile(uri);
	}

	/** Show a file for go to definition: an open editor, or a new tab for a file of the project. */
	displayFile(uri: string): Promise<EditorView | null> {
		const open = this.getFile(uri);
		if (open) {
			open.view.dom.scrollIntoView({ block: 'nearest' });
			open.view.focus();
			return Promise.resolve(open.view);
		}
		if (notebookOf(uri) || !this.host.show(uri)) return Promise.resolve(null);
		return new Promise<EditorView | null>((resolve) => {
			this.waiting.get(uri)?.(null);
			this.waiting.set(uri, resolve);
			setTimeout(() => {
				if (this.waiting.get(uri) === resolve) {
					this.waiting.delete(uri);
					resolve(null);
				}
			}, 15000);
		}).then((v) => {
			v?.focus();
			return v;
		});
	}

	/** Tell the server a notebook's code cells. Call again when cells are added, removed, moved or retyped. */
	setNotebook(uri: string, cells: NotebookCell[]) {
		const n = this.notebooks.get(uri);
		if (n && n.cells.map((c) => c.id).join() === cells.map((c) => c.id).join()) return;
		if (!n) {
			const fresh = { uri, version: 0, cells, open: false };
			this.notebooks.set(uri, fresh);
			this.open(fresh);
			return;
		}
		n.cells = cells;
		this.reopen(n);
	}

	closeNotebook(uri: string) {
		const n = this.notebooks.get(uri);
		if (!n) return;
		this.close(n);
		this.notebooks.delete(uri);
	}

	// A change of cells is sent as a close and an open: simpler than a structure diff, and cells are few.
	private reopen(n: Notebook) {
		this.close(n);
		n.version++;
		this.open(n);
	}

	private open(n: Notebook) {
		if (!this.live || n.open) return;
		const docs = n.cells.map((c) => {
			const uri = cellUri(n.uri, c.id);
			const f = this.getFile(uri);
			if (f) this.take(f);
			const text = f ? f.doc.toString() : c.source;
			c.source = text;
			return { uri, languageId: 'python', version: f?.version ?? 0, text };
		});
		this.client.notification('notebookDocument/didOpen', {
			notebookDocument: { uri: n.uri, notebookType: 'jupyter-notebook', version: n.version, cells: docs.map((d) => ({ kind: 2, document: d.uri })) },
			cellTextDocuments: docs
		});
		n.open = true;
	}

	private close(n: Notebook) {
		if (!n.open) return;
		n.open = false;
		if (!this.live) return;
		this.client.notification('notebookDocument/didClose', {
			notebookDocument: { uri: n.uri },
			cellTextDocuments: n.cells.map((c) => ({ uri: cellUri(n.uri, c.id) }))
		});
	}
}
