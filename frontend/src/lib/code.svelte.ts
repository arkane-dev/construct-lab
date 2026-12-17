// The Code view's open files. Kept outside the page, so switching to another view and back
// keeps the tabs and any unsaved edits.
import { backend, type FileText } from './backend';

export interface OpenFile {
	path: string;
	text: string; // what the editor shows
	saved: string; // what is on disk, as of the last read or save
	mod: number; // the file's mod time on disk, for the changed-on-disk check
	binary: boolean;
	tooBig: boolean;
	size: number;
	error: string;
	conflict: boolean; // the last save was refused: the file changed on disk
}

export const code = $state<{ root: string; files: OpenFile[]; active: string }>({ root: '', files: [], active: '' });

export const isDirty = (f: OpenFile) => f.text !== f.saved;
export const anyDirty = () => code.files.some(isDirty);

function fromDisk(t: FileText): OpenFile {
	return { path: t.path, text: t.text, saved: t.text, mod: t.mod, binary: t.binary, tooBig: t.tooBig, size: t.size, error: '', conflict: false };
}

/** Switch to a project. Open files belong to one project, so they close. */
export function useProject(root: string) {
	if (code.root === root) return;
	code.root = root;
	code.files = [];
	code.active = '';
}

export async function open(path: string) {
	if (!code.files.some((f) => f.path === path)) {
		const t = await backend.readText(code.root, path);
		code.files.push(fromDisk(t));
	}
	code.active = path;
}

export function find(path: string) {
	return code.files.find((f) => f.path === path);
}

/** Save one file. With force, a file changed on disk is overwritten. Returns false on a conflict. */
export async function save(path: string, force = false): Promise<boolean> {
	const f = find(path);
	if (!f || f.binary || f.tooBig) return true;
	const text = f.text;
	try {
		const t = await backend.writeText(code.root, path, text, force ? 0 : f.mod);
		f.saved = text;
		f.mod = t.mod;
		f.error = '';
		f.conflict = false;
		return true;
	} catch (e) {
		const msg = String((e as Error)?.message ?? e);
		f.conflict = msg.includes('changed on disk');
		f.error = f.conflict ? 'This file changed on disk since you opened it.' : msg;
		return false;
	}
}

/** Drop the editor's copy and read the file again. */
export async function reload(path: string) {
	const f = find(path);
	if (!f) return;
	const t = await backend.readText(code.root, path);
	Object.assign(f, fromDisk(t));
}

export function close(path: string) {
	const i = code.files.findIndex((f) => f.path === path);
	if (i < 0) return;
	code.files.splice(i, 1);
	if (code.active === path) code.active = code.files[Math.min(i, code.files.length - 1)]?.path ?? '';
}

/** After a rename or move, open tabs follow the file (or the files in a moved folder). */
export function renamed(from: string, to: string) {
	for (const f of code.files) {
		if (f.path === from) f.path = to;
		else if (f.path.startsWith(from + '/')) f.path = to + f.path.slice(from.length);
	}
	if (code.active === from) code.active = to;
	else if (code.active.startsWith(from + '/')) code.active = to + code.active.slice(from.length);
}
