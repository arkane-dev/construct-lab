// The Paper view's state, kept outside the page so switching views keeps the last build.
// Open files are shared with the Code view (code.svelte.ts), so a file is never open twice.
import type { BuildResult } from './backend';

export const paper = $state<{
	root: string;
	active: string; // the open paper file shown in the editor
	main: string; // the .tex file that's built
	build: BuildResult | null;
	building: boolean;
	note: string; // what the build is doing: "Fetching natbib.sty"
}>({ root: '', active: '', main: '', build: null, building: false, note: '' });

/** Switch to a project: its own paper, its own last build. */
export function usePaperProject(root: string) {
	if (paper.root === root) return;
	paper.root = root;
	paper.active = '';
	paper.main = '';
	paper.build = null;
	paper.building = false;
	paper.note = '';
}

// Builds go to paper/build/, or a template folder's paper/<folder>/build/.
export const isPaperFile = (p: string) => p.startsWith('paper/') && !/^paper\/(?:[^/]+\/)?build\//.test(p);

const buildOnSaveKey = 'rc.paperBuildOnSave';
export const buildOnSave = {
	get: () => localStorage.getItem(buildOnSaveKey) !== '0',
	set: (on: boolean) => localStorage.setItem(buildOnSaveKey, on ? '1' : '0')
};
