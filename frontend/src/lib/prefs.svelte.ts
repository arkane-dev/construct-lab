// Shared, reactive user preferences. Loaded once from Go, applied to the document, saved on change.
import { backend, type Settings } from './backend';

export const prefs = $state<{ value: Settings | null; path: string }>({ value: null, path: '' });

export function apply(s: Settings) {
	const root = document.documentElement;
	root.dataset.ndAccent = s.accent;
	root.style.setProperty('--nd-glow-size', String(s.glowSize));
}

/** Go leaves empty provider fields out of the JSON. The forms bind to every field, so fill them. */
function normalise(s: Settings): Settings {
	s.providers = (s.providers ?? []).map((p) => ({ ...p, name: p.name ?? '', apiKey: p.apiKey ?? '', baseURL: p.baseURL ?? '', region: p.region ?? '', profile: p.profile ?? '' }) as typeof p);
	s.recentProjects ??= [];
	s.defaultProvider ??= '';
	s.defaultModel ??= '';
	return s;
}

export async function loadPrefs() {
	prefs.value = normalise(await backend.getSettings());
	prefs.path = await backend.settingsPath();
	apply(prefs.value);
}

export async function savePrefs() {
	if (!prefs.value) return;
	apply(prefs.value);
	await backend.saveSettings(prefs.value);
}

/** The provider and model for paper edits and drafts: the ones set for writing, or '' for the defaults. */
export function writer(): { provider: string; model: string } {
	const s = prefs.value;
	if (!s?.writeProvider) return { provider: '', model: '' };
	return { provider: s.writeProvider, model: s.writeModel ?? '' };
}

/** The provider and model for claim checks: the ones set for checking, or '' for the defaults. */
export function checker(): { provider: string; model: string } {
	const s = prefs.value;
	if (!s?.checkProvider) return { provider: '', model: '' };
	return { provider: s.checkProvider, model: s.checkModel ?? '' };
}
