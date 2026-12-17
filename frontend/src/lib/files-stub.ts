// The browser stand-in for project files: a small project in memory, so the Code view
// can be tried and tested without the desktop app. Nothing is saved.
import type { FileEntry, FileText } from './backend';

const files = new Map<string, { text: string; mod: number }>();
const dirs = new Set<string>(['', 'code', 'data', 'notes', 'paper', 'runs']);
let clock = Date.parse('2026-12-17T12:00:00Z');

function put(path: string, text: string) {
	files.set(path, { text, mod: (clock += 1000) });
	const parts = path.split('/');
	for (let i = 1; i < parts.length; i++) dirs.add(parts.slice(0, i).join('/'));
}

put('code/train.py', `"""Train the trust-game agents."""\nimport json\n\n\ndef step(model, batch, lr: float = 3e-4) -> float:\n    loss = model(batch).loss\n    loss.backward()\n    return loss.item()\n\n\nif __name__ == "__main__":\n    print(json.dumps({"ok": True}))\n`);
put('code/params.yaml', 'train:\n  lr: 0.0003\n  seed: 1\n');
put('notes/README.md', '# Agent sims\n\nNotes for this project.\n');
put('paper/main.tex', '\\documentclass{article}\n\\begin{document}\nHello.\n\\end{document}\n');
put('research.toml', 'id = "stub"\nname = "Agent sims"\n');
put('.gitignore', '/runs/\n__pycache__/\n');
files.set('data/results.parquet', { text: '\0', mod: clock });

const name = (p: string) => p.split('/').pop() ?? p;
const parent = (p: string) => (p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '');
const clean = (p: string) => {
	const out = p.replace(/^\/+/, '').replace(/\/+$/, '');
	if (out.split('/').includes('..')) throw new Error(`"${p}" is outside the project`);
	return out;
};
const exists = (p: string) => files.has(p) || dirs.has(p);

export const filesStub = {
	async list(dir: string): Promise<FileEntry[]> {
		dir = clean(dir);
		if (!dirs.has(dir)) throw new Error(`${dir} doesn't exist`);
		const out: FileEntry[] = [];
		for (const d of dirs) if (d && parent(d) === dir) out.push({ name: name(d), path: d, dir: true, size: 0, mod: 0 });
		for (const [p, f] of files) if (parent(p) === dir) out.push({ name: name(p), path: p, dir: false, size: f.text.length, mod: f.mod });
		return out.sort((a, b) => (a.dir !== b.dir ? (a.dir ? -1 : 1) : a.name.toLowerCase().localeCompare(b.name.toLowerCase())));
	},
	async read(path: string): Promise<FileText> {
		path = clean(path);
		const f = files.get(path);
		if (!f) throw new Error(`${path} doesn't exist`);
		const binary = f.text.includes('\0');
		return { path, text: binary ? '' : f.text, mod: f.mod, size: f.text.length, binary, tooBig: false };
	},
	async write(path: string, text: string, expectMod: number): Promise<FileText> {
		path = clean(path);
		const f = files.get(path);
		if (f && expectMod && f.mod !== expectMod) throw new Error('the file changed on disk since you opened it');
		put(path, text);
		return this.read(path);
	},
	async newFile(path: string): Promise<FileEntry> {
		path = clean(path);
		if (exists(path)) throw new Error(`${path} already exists`);
		put(path, '');
		return { name: name(path), path, dir: false, size: 0, mod: clock };
	},
	async newFolder(path: string): Promise<FileEntry> {
		path = clean(path);
		if (exists(path)) throw new Error(`${path} already exists`);
		const parts = path.split('/');
		for (let i = 1; i <= parts.length; i++) dirs.add(parts.slice(0, i).join('/'));
		return { name: name(path), path, dir: true, size: 0, mod: 0 };
	},
	async rename(from: string, to: string): Promise<FileEntry> {
		from = clean(from);
		to = clean(to);
		if (exists(to)) throw new Error(`${to} already exists`);
		if (files.has(from)) {
			files.set(to, files.get(from)!);
			files.delete(from);
			return { name: name(to), path: to, dir: false, size: 0, mod: 0 };
		}
		for (const p of [...files.keys()]) if (p.startsWith(from + '/')) { files.set(to + p.slice(from.length), files.get(p)!); files.delete(p); }
		for (const d of [...dirs]) if (d === from || d.startsWith(from + '/')) { dirs.delete(d); dirs.add(to + d.slice(from.length)); }
		return { name: name(to), path: to, dir: true, size: 0, mod: 0 };
	},
	async stat(paths: string[]): Promise<FileEntry[]> {
		return paths.map((p) => {
			const f = files.get(p);
			return { name: name(p), path: p, dir: dirs.has(p), size: f?.text.length ?? 0, mod: f?.mod ?? 0 };
		});
	},
	/** Change a file as another program would, for tests. */
	touch(path: string, text: string) {
		put(path, text);
	},
	async remove(path: string): Promise<void> {
		path = clean(path);
		if (!path || path === 'research.toml') throw new Error('that is the project itself');
		if (files.delete(path)) return;
		if ([...files.keys(), ...dirs].some((p) => p.startsWith(path + '/'))) throw new Error(`${path} isn't empty`);
		dirs.delete(path);
	}
};
