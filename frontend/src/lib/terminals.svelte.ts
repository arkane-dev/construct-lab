// The Code view's terminals. Each session owns an xterm.js screen and a pseudo-terminal in Go.
// Sessions live here, not in a component, so switching to another view and back keeps them
// running: a Claude Code session or a long training run is never cut off by navigation.
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { backend } from './backend';

export type TermKind = 'shell' | 'claude';

export interface Session {
	key: number;
	kind: TermKind;
	label: string;
	ended: number | null; // the exit code, once the program ends
	error: string;
}

interface Live {
	term: Terminal;
	fit: FitAddon;
	el: HTMLDivElement; // the screen, moved into whichever host shows it
	id: string;
	offs: (() => void)[];
}

// ANSI colours from the NEONDECK palette, each at least 4.5:1 on the background.
export const THEME = {
	background: '#03040c', foreground: '#ecebff', cursor: '#ff2bd6', cursorAccent: '#03040c',
	selectionBackground: 'rgba(255, 43, 214, 0.35)',
	black: '#8885b9', red: '#ff5470', green: '#3ff0b8', yellow: '#f5ec58', blue: '#7aa2ff', magenta: '#ff2bd6', cyan: '#22f2f7', white: '#ecebff',
	brightBlack: '#a49fd9', brightRed: '#ff7a8f', brightGreen: '#7af5cf', brightYellow: '#f8f18c', brightBlue: '#a3bfff',
	brightMagenta: '#ff6be3', brightCyan: '#7af7fa', brightWhite: '#ffffff'
};

export const terms = $state<{ root: string; sessions: Session[]; active: number; shown: boolean }>({
	root: '', sessions: [], active: 0, shown: false
});
const live = new Map<number, Live>();
let nextKey = 0;
let counts: Record<TermKind, number> = { shell: 0, claude: 0 };

function decode(b64: string): Uint8Array {
	const s = atob(b64);
	const out = new Uint8Array(s.length);
	for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
	return out;
}

/** Start a terminal. Its screen is made now and shown by TerminalView. */
export function start(kind: TermKind): number {
	const key = ++nextKey;
	counts[kind]++;
	const label = kind === 'claude' ? (counts.claude > 1 ? `Claude Code ${counts.claude}` : 'Claude Code') : `Shell ${counts.shell}`;
	const session: Session = { key, kind, label, ended: null, error: '' };
	terms.sessions.push(session);
	terms.active = key;
	terms.shown = true;

	const el = document.createElement('div');
	el.className = 'rc-term-screen';
	const mono = getComputedStyle(document.documentElement).getPropertyValue('--nd-font-mono').trim();
	const term = new Terminal({ theme: THEME, fontFamily: mono || 'monospace', fontSize: 13, cursorBlink: true, scrollback: 5000 });
	const fit = new FitAddon();
	term.loadAddon(fit);
	term.loadAddon(new WebLinksAddon((_e, url) => backend.openURL(url)));
	const l: Live = { term, fit, el, id: '', offs: [] };
	live.set(key, l);
	return key;
}

/** Called by TerminalView once the screen is in the page and sized: starts the program. */
export async function attach(key: number, host: HTMLElement) {
	const l = live.get(key);
	const s = find(key);
	if (!l || !s) return;
	host.appendChild(l.el);
	if (!l.term.element) {
		l.term.open(l.el);
		l.el.querySelector('textarea')?.setAttribute('aria-label', `${s.label} input`);
		refit(key);
		try {
			l.id = await backend.termStart(terms.root, s.kind, l.term.cols, l.term.rows);
		} catch (e) {
			s.error = String((e as Error)?.message ?? e);
			s.ended = -1;
			l.term.write(`\x1b[33m${s.error}\x1b[0m\r\n`);
			return;
		}
		l.offs.push(backend.onTermData(l.id, (b) => l.term.write(decode(b))));
		l.offs.push(
			backend.onTermExit(l.id, (code) => {
				const s2 = find(key);
				if (s2) s2.ended = code;
				l.term.write(`\r\n\x1b[2m[ended, exit code ${code}]\x1b[0m\r\n`);
			})
		);
		l.term.onData((d) => find(key)?.ended === null && backend.termWrite(l.id, d));
		l.term.onResize(({ cols, rows }) => find(key)?.ended === null && backend.termResize(l.id, cols, rows));
	}
	refit(key);
	l.term.focus();
}

/** Take the screen out of the page without stopping the program. */
export function detach(key: number) {
	live.get(key)?.el.remove();
}

export function refit(key: number) {
	const l = live.get(key);
	if (!l || !l.el.isConnected || !l.el.offsetParent) return;
	try {
		l.fit.fit();
	} catch {
		/* not laid out yet */
	}
}

export function find(key: number) {
	return terms.sessions.find((s) => s.key === key);
}

/** Stop the program and drop the terminal. */
export function close(key: number) {
	const l = live.get(key);
	if (l) {
		if (l.id && find(key)?.ended === null) backend.termClose(l.id);
		l.offs.forEach((f) => f());
		l.term.dispose();
		l.el.remove();
		live.delete(key);
	}
	const i = terms.sessions.findIndex((s) => s.key === key);
	if (i >= 0) terms.sessions.splice(i, 1);
	if (terms.active === key) terms.active = terms.sessions[Math.min(i, terms.sessions.length - 1)]?.key ?? 0;
	if (!terms.sessions.length) terms.shown = false;
}

/** Terminals run in one project's folder. Opening another project ends them. */
export function useRoot(root: string) {
	if (terms.root === root) return;
	for (const s of [...terms.sessions]) close(s.key);
	terms.root = root;
	counts = { shell: 0, claude: 0 };
}
