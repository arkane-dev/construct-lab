// Typed access to the Go backend. Inside Wails, calls go through the generated bindings.
// In a plain browser (`npm run dev` without Wails) they fall back to stubs, so the UI can be
// built and screenshot-tested without the desktop shell.
import * as Go from './wailsjs/go/main/App';
import * as Rt from './wailsjs/runtime/runtime';
import type { llm, main } from './wailsjs/go/models';
import { browserCall } from './library-stub';

export type AppInfo = main.AppInfo;
export type Settings = main.Settings;
export type UpdateInfo = main.UpdateInfo;
export type Project = main.Project;
export type SidecarStatus = main.SidecarStatus;
export type ProviderConfig = llm.Config;
export type Model = llm.Model;
/** Plain shapes for model calls. The generated classes carry methods that object literals don't. */
export interface ChatMessage {
	role: 'user' | 'assistant';
	text: string;
}
export interface ChatRequest {
	model: string;
	system?: string;
	messages: ChatMessage[];
	maxTokens?: number;
}
export type ProviderKind = 'anthropic' | 'bedrock' | 'openai';

/** What a finished model call returns, through the "llm:<id>:end" event. */
export interface ChatResult {
	text: string;
	stopReason: string;
	inputTokens: number;
	outputTokens: number;
	model: string;
}
export interface ChatEnd {
	result: ChatResult;
	error: string;
}

export const inWails = typeof window !== 'undefined' && 'go' in window;

const defaults = {
	accent: 'magenta', glowSize: 1, scanlines: false, autoUpdate: true, lastUpdateCheck: '',
	providers: [{ id: 'ollama', kind: 'openai', name: 'Ollama (this machine)', baseURL: 'http://localhost:11434/v1' }],
	defaultProvider: 'ollama', defaultModel: '', recentProjects: [], lastProject: ''
} as unknown as Settings;
const noUpdate = { current: 'dev', latest: 'dev', available: false, canInstall: false, why: '', notes: '', pageUrl: '' } as UpdateInfo;
const browserInfo = {
	name: 'research-companion', version: 'dev', goVersion: '—', os: 'browser', arch: '—', hostname: 'localhost', cpus: 0
} as AppInfo;
const stubProject = {
	path: '/home/you/Research/agent-sims',
	meta: { id: 'stub', name: 'Agent sims (browser stub)', created: '2026-12-16T12:00:00Z', version: 1 },
	git: true
} as unknown as Project;
const needsApp = () => Promise.reject(new Error('This needs the desktop app.'));

export const backend = {
	appInfo: (): Promise<AppInfo> => (inWails ? Go.AppInfo() : Promise.resolve(browserInfo)),
	getSettings: (): Promise<Settings> => (inWails ? Go.GetSettings() : Promise.resolve(structuredClone(defaults))),
	saveSettings: (s: Settings): Promise<void> => (inWails ? Go.SaveSettings(s) : Promise.resolve()),
	settingsPath: (): Promise<string> => (inWails ? Go.SettingsPath() : Promise.resolve('(browser: not saved)')),
	checkForUpdate: (): Promise<UpdateInfo> => (inWails ? Go.CheckForUpdate() : Promise.resolve({ ...noUpdate })),
	installUpdate: (): Promise<void> => (inWails ? Go.InstallUpdate() : needsApp()),
	restartForUpdate: (): Promise<void> => (inWails ? Go.RestartForUpdate() : Promise.resolve()),
	openURL: (url: string): void => {
		if (inWails) Go.OpenURL(url);
		else window.open(url, '_blank', 'noopener');
	},
	/** Go raises "update:available" after its once-a-day startup check finds a release. */
	onUpdateAvailable: (fn: (info: UpdateInfo) => void): (() => void) => (inWails ? Rt.EventsOn('update:available', fn) : () => {}),

	// Projects
	createProject: (parent: string, name: string): Promise<Project> => (inWails ? Go.CreateProject(parent, name) : Promise.resolve(stubProject)),
	openProject: (dir: string): Promise<Project> => (inWails ? Go.OpenProject(dir) : Promise.resolve(stubProject)),
	recentProjects: (): Promise<Project[]> => (inWails ? Go.RecentProjects() : Promise.resolve([stubProject])),
	lastProject: (): Promise<Project> => (inWails ? Go.LastProject() : Promise.reject(new Error('none'))),
	closeProject: (): Promise<void> => (inWails ? Go.CloseProject() : Promise.resolve()),
	pickFolder: (title: string): Promise<string> => (inWails ? Go.PickFolder(title) : Promise.resolve('/home/you/Research')),

	// The Python service
	sidecarStatus: (): Promise<SidecarStatus> =>
		inWails ? Go.SidecarStatus() : Promise.resolve({ state: 'stopped', port: 0, error: 'Needs the desktop app.', log: [] } as unknown as SidecarStatus),
	sidecarRestart: (): Promise<void> => (inWails ? Go.SidecarRestart() : Promise.resolve()),
	sidecarHealth: (): Promise<string> => (inWails ? Go.SidecarHealth() : needsApp()),
	onSidecarStatus: (fn: (s: SidecarStatus) => void): (() => void) => (inWails ? Rt.EventsOn('sidecar:status', fn) : () => {}),

	// Files and the Python service's HTTP API
	pickFiles: (title: string, label: string, pattern: string): Promise<string[]> =>
		inWails ? Go.PickFiles(title, label, pattern).then((x) => x ?? []) : Promise.resolve([]),
	saveText: (title: string, name: string, text: string): Promise<string> => (inWails ? Go.SaveText(title, name, text) : Promise.resolve('')),
	libraryRoot: (): Promise<string> => (inWails ? Go.LibraryRoot() : Promise.resolve('~/Research/library')),
	/** One request to the Python service. JSON answers are parsed, text comes back as a string. */
	async call<T>(method: string, path: string, body?: unknown): Promise<T> {
		if (!inWails) return browserCall<T>(method, path, body);
		const out = await Go.Call(method, path, body === undefined ? '' : JSON.stringify(body));
		try {
			return JSON.parse(out) as T;
		} catch {
			return out as T;
		}
	},

	// Models
	providerModels: (providerId: string): Promise<Model[]> => (inWails ? Go.ProviderModels(providerId) : needsApp()),
	/**
	 * Start a streaming model call. onText gets each piece as it arrives, onEnd the result.
	 * Returns a stop function. Empty provider or model means the defaults from the settings.
	 */
	chat(providerId: string, req: ChatRequest, onText: (t: string) => void, onEnd: (e: ChatEnd) => void): () => void {
		if (!inWails) {
			onEnd({ result: { text: '', stopReason: '', inputTokens: 0, outputTokens: 0, model: '' }, error: 'Model calls need the desktop app.' });
			return () => {};
		}
		const id = crypto.randomUUID();
		const offText = Rt.EventsOn('llm:' + id, onText);
		const offEnd = Rt.EventsOn('llm:' + id + ':end', (e: ChatEnd) => {
			offText();
			offEnd();
			onEnd(e);
		});
		Go.ChatStart(id, providerId, req as llm.Request).catch((err) => {
			offText();
			offEnd();
			onEnd({ result: { text: '', stopReason: '', inputTokens: 0, outputTokens: 0, model: '' }, error: String(err) });
		});
		return () => Go.ChatCancel(id);
	}
};

export const win = {
	minimise: () => inWails && Rt.WindowMinimise(),
	toggleMaximise: () => inWails && Rt.WindowToggleMaximise(),
	quit: () => inWails && Rt.Quit()
};
