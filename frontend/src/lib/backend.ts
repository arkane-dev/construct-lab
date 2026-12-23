// Typed access to the Go backend. Inside Wails, calls go through the generated bindings.
// In a plain browser (`npm run dev` without Wails) they fall back to stubs, so the UI can be
// built and screenshot-tested without the desktop shell.
import { planStub } from './plan-stub';
import * as Go from './wailsjs/go/main/App';
import { filesStub } from './files-stub';
import * as Rt from './wailsjs/runtime/runtime';
import type { llm, main, tracking } from './wailsjs/go/models';
import { stubRuns, stubExperiments, stubHistory } from './runs-stub';
import { browserCall } from './library-stub';

export type AppInfo = main.AppInfo;
export type Settings = main.Settings;
export type UpdateInfo = main.UpdateInfo;
export type Project = main.Project;
export type GitInfo = main.GitInfo;
export type TokenInfo = main.TokenInfo;
export type Plan = main.Plan;
export type Hypothesis = main.Hypothesis;
export type PlanState = main.PlanState;
export type PlanLock = main.Lock;
export type PlanChange = main.PlanChange;
export type TestInfo = main.TestInfo;
export type OSFDraft = main.OSFDraft;
export type DataFileEntry = main.DataFileEntry;
export type DatasetInfo = main.DatasetInfo;
export type DataView = main.DataView;
export type DataViewOpts = main.DataViewOpts;
/** Datasets as plain data (the generated classes add a convertValues method). */
export type DataSource = Omit<main.DataSource, 'convertValues'>;
export type Variable = Omit<main.Variable, 'convertValues'>;
export type DataStep = Omit<main.DataStep, 'convertValues'>;
export type AnalysisRecord = main.AnalysisRecord;
export type Report = main.Report;
export type DataCopySettings = main.DataCopySettings;
export type DataCheck = main.DataCheck;
export type PaperState = main.PaperState;
export type PaperMain = main.PaperMain;
export type PaperImport = main.PaperImport;
export type EPSResult = main.EPSResult;
export type ShareResult = main.ShareResult;
export type BuildResult = Omit<main.BuildResult, 'convertValues'>;
export type Citations = Omit<main.Citations, 'convertValues'>;
export type CiteUse = Omit<main.CiteUse, 'convertValues'>;
export type SourceStatus = main.SourceStatus;
export type TexProblem = main.TexProblem;
export type SyncBox = main.SyncBox;
export type SyncSpot = main.SyncSpot;
export type TectonicStatus = main.TectonicStatus;
/** Sent as "paper:setup" while Tectonic is fetched and its cache warmed. */
export type SetupProgress = { stage: 'download' | 'warm' | 'biber'; done: number; total: number; note: string };
export type HypothesisResult = main.HypothesisResult;
export type Deviation = main.Deviation;
export type AnalysisSpec = Omit<main.AnalysisSpec, 'convertValues'>;
/** A table from the statistics service, already formatted APA-style. */
export interface StatTable { title: string; columns: string[]; rows: string[][]; note: string }
export interface StatCheck { name: string; statistic: string; p: number | null; ok: boolean | null; note: string }
export interface StatResult {
	test: string;
	name: string;
	n: number;
	dropped: number;
	tables: StatTable[];
	assumptions: StatCheck[];
	key: { stat: string | null; value: number | null; df: number | number[] | null; p: number | null; effect: string; effect_value: number | null; ci: (number | null)[] };
	bayes: { bf10: number; prior: string; posterior: { of: string; median: number; ci: number[] } | null; robustness: { prior: string; bf10: number }[] } | null;
	text: string;
	warnings: string[];
	markdown: string;
	latex: string;
	rows?: { read: number; after_steps: number };
}
export interface AnalysisRun { record: AnalysisRecord; spec: AnalysisSpec; result: StatResult }
export interface Dataset { name: string; source: DataSource; note: string; variables: Variable[]; steps: DataStep[] }

// The browser preview's repo: two changed files and one data file, never pushed.
const stubGit = (over: Partial<GitInfo> = {}): GitInfo =>
	({ repo: true, branch: 'main', commit: 'abc1234', remote: '', url: '', tracking: false, changes: 2, data: 1, ahead: 0, behind: 0, synced: false, ...over }) as GitInfo;
export type FileEntry = main.FileEntry;
export type FileText = main.FileText;
export type TermKinds = main.TermKinds;
export type TrackingInfo = main.TrackingInfo;
export type ExperimentSummary = main.ExperimentSummary;
export type ArtifactEntry = main.ArtifactEntry;
export type Run = tracking.Run;
export type Metric = tracking.Metric;
export type Launch = main.Launch;
export type Cluster = main.Cluster;
export type ClusterCheck = main.ClusterCheck;
export type Resources = main.Resources;
export type LogChunk = main.LogChunk;
export type Drift = main.Drift;
export type LoggedModel = tracking.LoggedModel;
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
// Dev only (see vite.config.ts): a real Python service and a local model behind the dev server.
const devSidecar = !inWails && import.meta.env.VITE_RC_DEV_SIDECAR === '1';
const devModel: string = inWails ? '' : (import.meta.env.VITE_RC_DEV_MODEL ?? '');

async function devCall<T>(method: string, path: string, body?: unknown): Promise<T> {
	const r = await fetch('/dev-sidecar' + path, {
		method,
		headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
		body: body === undefined ? undefined : JSON.stringify(body)
	});
	const out = await r.text();
	if (!r.ok) throw new Error(`${r.status}: ${out}`);
	try {
		return JSON.parse(out) as T;
	} catch {
		return out as T;
	}
}

/** Dev only: stream from Ollama's OpenAI-compatible API, the way ChatStart streams from Go. */
function devChat(req: ChatRequest, onText: (t: string) => void, onEnd: (e: ChatEnd) => void): () => void {
	const stop = new AbortController();
	const model = req.model || devModel;
	const messages = [...(req.system ? [{ role: 'system', content: req.system }] : []), ...req.messages.map((m) => ({ role: m.role, content: m.text }))];
	const end = (text: string, error = '') => onEnd({ result: { text, stopReason: error ? '' : 'end', inputTokens: 0, outputTokens: 0, model }, error });
	(async () => {
		let text = '';
		try {
			const r = await fetch('/dev-ollama/v1/chat/completions', {
				method: 'POST', signal: stop.signal, headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ model, messages, stream: true, temperature: 0 })
			});
			const reader = r.body!.pipeThrough(new TextDecoderStream()).getReader();
			let buf = '';
			for (;;) {
				const { value, done } = await reader.read();
				if (done) break;
				buf += value;
				const lines = buf.split('\n');
				buf = lines.pop() ?? '';
				for (const line of lines) {
					if (!line.startsWith('data: ') || line.includes('[DONE]')) continue;
					const piece = JSON.parse(line.slice(6)).choices?.[0]?.delta?.content ?? '';
					if (piece) {
						text += piece;
						onText(piece);
					}
				}
			}
			end(text);
		} catch (e) {
			end(text, stop.signal.aborted ? 'stopped' : String(e));
		}
	})();
	return () => stop.abort();
}

const defaults = {
	accent: 'magenta', glowSize: 1, scanlines: false, autoUpdate: true, lastUpdateCheck: '',
	providers: [{ id: 'ollama', kind: 'openai', name: 'Ollama (this machine)', baseURL: 'http://localhost:11434/v1' }],
	defaultProvider: 'ollama', defaultModel: '', checkProvider: '', checkModel: '', writeProvider: '', writeModel: '', recentProjects: [], lastProject: ''
} as unknown as Settings;
const noUpdate = { current: 'dev', latest: 'dev', available: false, canInstall: false, why: '', notes: '', pageUrl: '' } as UpdateInfo;
const browserInfo = {
	name: 'construct-lab', version: 'dev', goVersion: '—', os: 'browser', arch: '—', hostname: 'localhost', cpus: 0
} as AppInfo;
const stubProject = {
	path: '/home/you/Research/agent-sims',
	meta: { id: 'stub', name: 'Agent sims (browser stub)', created: '2026-12-16T12:00:00Z', version: 1 },
	git: true
} as unknown as Project;
const needsApp = () => Promise.reject(new Error('This needs the desktop app.'));
// The browser preview has no Tectonic, so the Paper view shows its setup step.
const stubPaper = () =>
	({
		tectonic: { ready: false, path: '', source: '', version: '', canFetch: true, warmed: false },
		biber: { ready: false, path: '', source: '', version: '2.17', canFetch: true },
		usesBiber: false,
		mains: [],
		templates: [
			{ id: 'article', name: 'Article', note: "LaTeX's own article class, one column, numbered citations. Good for preprints and drafts." },
			{ id: 'ieeetran', name: 'IEEE', note: 'IEEEtran, the conference layout. Most IEEE conferences and journals.' }
		]
	}) as unknown as PaperState;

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
	projectGit: (root: string): Promise<GitInfo> => (inWails ? Go.ProjectGit(root) : Promise.resolve(stubGit())),
	setProjectUpstream: (root: string, url: string): Promise<GitInfo> =>
		inWails ? Go.SetProjectUpstream(root, url) : Promise.resolve(stubGit({ remote: 'origin', url, tracking: true })),
	commitProject: (root: string, message: string): Promise<GitInfo> =>
		inWails ? Go.CommitProject(root, message) : Promise.resolve(stubGit({ changes: 0, ahead: 1 })),
	pushProject: (root: string): Promise<GitInfo> => (inWails ? Go.PushProject(root) : Promise.resolve(stubGit({ ahead: 0 }))),
	pullProject: (root: string): Promise<GitInfo> => (inWails ? Go.PullProject(root) : Promise.resolve(stubGit({ behind: 0 }))),
	gitTokenHost: (url: string): Promise<TokenInfo> =>
		inWails ? Go.GitTokenHost(url) : Promise.resolve({ host: url.startsWith('https://') ? new URL(url).host : '', saved: false, kind: url.startsWith('https://') ? 'https' : 'ssh' } as TokenInfo),
	saveGitToken: (url: string, user: string, token: string): Promise<void> => (inWails ? Go.SaveGitToken(url, user, token) : Promise.resolve()),
	// The analysis plan (analysis/plan.toml) and its locks
	testCatalog: (): Promise<TestInfo[]> => (inWails ? Go.TestCatalog() : planStub.catalog()),
	planState: (root: string): Promise<PlanState> => (inWails ? Go.PlanState(root) : planStub.state()),
	savePlan: (root: string, p: Plan): Promise<PlanState> => (inWails ? Go.SavePlan(root, p) : planStub.save(p)),
	lockPlan: (root: string, reason: string, push: boolean): Promise<PlanState> =>
		inWails ? Go.LockPlan(root, reason, push) : planStub.lock(reason, push),
	pushPlanLock: (root: string, tag: string): Promise<PlanState> => (inWails ? Go.PushPlanLock(root, tag) : planStub.state()),
	timestampLock: (root: string, version: number): Promise<PlanState> => (inWails ? Go.TimestampLock(root, version) : planStub.state()),
	/** What changed from a lock to the next, or to the plan now when to is "". */
	planDiff: (root: string, from: string, to: string): Promise<PlanChange[]> => (inWails ? Go.PlanDiff(root, from, to) : planStub.diff()),
	planMarkdown: (root: string, tag: string): Promise<string> => (inWails ? Go.PlanMarkdown(root, tag) : planStub.markdown(tag)),
	osfTokenSaved: (): Promise<boolean> => (inWails ? Go.OSFTokenSaved() : Promise.resolve(false)),
	saveOSFToken: (token: string): Promise<void> => (inWails ? Go.SaveOSFToken(token) : Promise.resolve()),
	/** Makes an OSF draft registration from a locked version. accept: the user agreed to OSF's acceptable use terms. */
	sendPlanToOSF: (root: string, tag: string, accept: boolean): Promise<OSFDraft> =>
		inWails
			? Go.SendPlanToOSF(root, tag, accept)
			: Promise.resolve({ id: 'abc12', url: 'https://osf.io/registries/drafts/abc12/', template: 'OSF Preregistration, version 4', filled: 14, left: ['Foreknowledge of data or evidence', 'Study type', 'Blinding of experimental treatments'] } as OSFDraft),
	// Datasets (Analysis → Data). They need the app: the files are read by its Python service.
	dataFiles: (root: string): Promise<DataFileEntry[]> => (inWails ? Go.DataFiles(root) : Promise.resolve([])),
	datasets: (root: string): Promise<DatasetInfo[]> => (inWails ? Go.Datasets(root) : Promise.resolve([])),
	dataSheets: (root: string, path: string): Promise<string[]> => (inWails ? Go.DataSheets(root, path) : Promise.resolve([])),
	newDataset: (root: string, name: string, src: DataSource): Promise<Dataset> =>
		inWails ? (Go.NewDataset(root, name, src as main.DataSource) as Promise<Dataset>) : needsApp(),
	readDataset: (root: string, name: string): Promise<Dataset> => (inWails ? (Go.ReadDataset(root, name) as Promise<Dataset>) : needsApp()),
	saveDataset: (root: string, d: Dataset): Promise<void> => (inWails ? Go.SaveDataset(root, d as main.Dataset) : needsApp()),
	deleteDataset: (root: string, name: string): Promise<void> => (inWails ? Go.DeleteDataset(root, name) : needsApp()),
	viewDataset: (root: string, d: Dataset, offset: number, limit: number, raw: boolean, opts: DataViewOpts = { sort: '', desc: false, search: '' }): Promise<DataView> =>
		inWails ? Go.ViewDataset(root, d as main.Dataset, offset, limit, raw, opts) : needsApp(),
	renameDataset: (root: string, from: string, to: string): Promise<void> => (inWails ? Go.RenameDataset(root, from, to) : needsApp()),
	// Analyses (Analysis → Tests): run in the Python service, recorded as MLflow runs.
	runAnalysis: (root: string, dataset: string, spec: AnalysisSpec): Promise<AnalysisRun> =>
		inWails ? (Go.RunAnalysis(root, dataset, spec as main.AnalysisSpec) as unknown as Promise<AnalysisRun>) : needsApp(),
	analyses: (root: string): Promise<AnalysisRecord[]> => (inWails ? Go.Analyses(root) : Promise.resolve([])),
	readAnalysis: (root: string, runId: string): Promise<AnalysisRun> => (inWails ? (Go.ReadAnalysis(root, runId) as unknown as Promise<AnalysisRun>) : needsApp()),
	dropAnalysis: (root: string, runId: string, reason: string): Promise<AnalysisRecord> => (inWails ? Go.DropAnalysis(root, runId, reason) : needsApp()),
	analysisReport: (root: string): Promise<Report> => (inWails ? Go.AnalysisReport(root) : needsApp()),
	sayWhy: (root: string, d: Deviation, why: string): Promise<void> => (inWails ? Go.SayWhy(root, d as main.Deviation, why) : needsApp()),
	writeResultsDraft: (root: string): Promise<string> => (inWails ? Go.WriteResultsDraft(root) : needsApp()),
	writeResultsLatex: (root: string): Promise<string> => (inWails ? Go.WriteResultsLatex(root) : needsApp()),
	dataCopySettings: (root: string): Promise<DataCopySettings> => (inWails ? Go.DataCopySettings(root) : Promise.resolve({ kind: 'none', folder: '' } as DataCopySettings)),
	setDataCopySettings: (root: string, st: DataCopySettings): Promise<DataCopySettings> => (inWails ? Go.SetDataCopySettings(root, st) : needsApp()),
	copyLockData: (root: string, tag: string): Promise<PlanState> => (inWails ? Go.CopyLockData(root, tag) : needsApp()),
	checkLockData: (root: string, tag: string): Promise<DataCheck> => (inWails ? Go.CheckLockData(root, tag) : needsApp()),
	restoreLockData: (root: string, tag: string, overwrite: boolean): Promise<DataCheck> => (inWails ? Go.RestoreLockData(root, tag, overwrite) : needsApp()),
	paperState: (root: string): Promise<PaperState> => (inWails ? Go.PaperState(root) : Promise.resolve(stubPaper())),
	setUpTectonic: (): Promise<TectonicStatus> => (inWails ? Go.SetUpTectonic() : needsApp()),
	setUpBiber: (): Promise<main.BiberStatus> => (inWails ? Go.SetUpBiber() : needsApp()),
	/** folder: "" for the top of paper/, or a folder in it, one per template. */
	newPaper: (root: string, template: string, title: string, author: string, folder: string): Promise<PaperState> =>
		inWails ? Go.NewPaper(root, template, title, author, folder) : needsApp(),
	importPaperTemplate: (root: string, src: string, folder: string): Promise<PaperImport> => (inWails ? Go.ImportPaperTemplate(root, src, folder) : needsApp()),
	convertEPS: (root: string, main: string): Promise<EPSResult> => (inWails ? Go.ConvertEPS(root, main) : needsApp()),
	shareBody: (root: string, main: string): Promise<ShareResult> => (inWails ? Go.ShareBody(root, main) : needsApp()),
	buildPaper: (root: string, main: string): Promise<BuildResult> => (inWails ? Go.BuildPaper(root, main) : needsApp()),
	bibKeys: (root: string): Promise<string[]> => (inWails ? Go.BibKeys(root) : Promise.resolve([])),
	paperSources: (root: string): Promise<SourceStatus[]> => (inWails ? Go.PaperSources(root) : Promise.resolve([])),
	addFromRun: (root: string, runId: string, artifact: string): Promise<SourceStatus> => (inWails ? Go.AddFromRun(root, runId, artifact) : needsApp()),
	addMetricPlot: (root: string, runId: string, key: string): Promise<SourceStatus> => (inWails ? Go.AddMetricPlot(root, runId, key) : needsApp()),
	updatePaperSource: (root: string, path: string, force: boolean): Promise<SourceStatus> => (inWails ? Go.UpdatePaperSource(root, path, force) : needsApp()),
	forgetPaperSource: (root: string, path: string): Promise<void> => (inWails ? Go.ForgetPaperSource(root, path) : needsApp()),
	syncToPDF: (root: string, main: string, file: string, line: number): Promise<SyncBox[]> => (inWails ? Go.SyncToPDF(root, main, file, line) : needsApp()),
	syncToSource: (root: string, main: string, page: number, x: number, y: number): Promise<SyncSpot> =>
		inWails ? Go.SyncToSource(root, main, page, x, y) : needsApp(),
	onPaperSetup: (fn: (p: SetupProgress) => void): (() => void) => (inWails ? Rt.EventsOn('paper:setup', fn) : () => {}),
	onPaperBuild: (fn: (p: { root: string; note: string; n: number }) => void): (() => void) => (inWails ? Rt.EventsOn('paper:build', fn) : () => {}),
	/** The URL of a built PDF, for pdf.js. mod makes a new build load fresh. */
	paperPdfUrl: (pdf: string, mod: number) => `/paper-files/${pdf.replace(/^paper\//, '').split('/').map(encodeURIComponent).join('/')}?v=${mod}`,
	planAsPredicted: (root: string): Promise<string> => (inWails ? Go.PlanAsPredicted(root) : planStub.asPredicted()),
	makeProjectRepo: (root: string): Promise<Project> => (inWails ? Go.MakeProjectRepo(root) : Promise.resolve(stubProject)),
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
	// The open project's files, for the Code view. Paths are relative to the project folder.
	listDir: (root: string, dir: string): Promise<FileEntry[]> => (inWails ? Go.ListDir(root, dir).then((x) => x ?? []) : filesStub.list(dir)),
	readText: (root: string, path: string): Promise<FileText> => (inWails ? Go.ReadText(root, path) : filesStub.read(path)),
	/** expectMod is the file's mod time when it was read. If it changed since, the save is refused. 0 overwrites. */
	/** Rewrite a Windows-1252 file (FileText.encoding) as UTF-8. */
	convertToUTF8: (root: string, path: string, expectMod: number): Promise<FileText> => (inWails ? Go.ConvertToUTF8(root, path, expectMod) : needsApp()),
	writeText: (root: string, path: string, text: string, expectMod: number): Promise<FileText> =>
		inWails ? Go.WriteText(root, path, text, expectMod) : filesStub.write(path, text, expectMod),
	newFile: (root: string, path: string): Promise<FileEntry> => (inWails ? Go.NewFile(root, path) : filesStub.newFile(path)),
	newFolder: (root: string, path: string): Promise<FileEntry> => (inWails ? Go.NewFolder(root, path) : filesStub.newFolder(path)),
	renamePath: (root: string, from: string, to: string): Promise<FileEntry> => (inWails ? Go.RenamePath(root, from, to) : filesStub.rename(from, to)),
	statPaths: (root: string, paths: string[]): Promise<FileEntry[]> => (inWails ? Go.StatPaths(root, paths).then((x) => x ?? []) : filesStub.stat(paths)),
	/** Which open files have unsaved edits, so closing the window can ask first. */
	setUnsaved: (paths: string[]): Promise<void> => (inWails ? Go.SetUnsaved(paths) : Promise.resolve()),
	deletePath: (root: string, path: string): Promise<void> => (inWails ? Go.DeletePath(root, path) : filesStub.remove(path)),
	// Terminals in the project folder: a shell, or Claude Code. Output arrives base64-encoded.
	termKinds: (): Promise<TermKinds> => (inWails ? Go.TermKinds() : Promise.resolve({ shell: '', claude: '' })),
	termStart: (root: string, kind: 'shell' | 'claude', cols: number, rows: number): Promise<string> =>
		inWails ? Go.TermStart(root, kind, cols, rows) : Promise.reject(new Error('Terminals need the desktop app.')),
	termWrite: (id: string, data: string): Promise<void> => (inWails ? Go.TermWrite(id, data) : Promise.resolve()),
	termResize: (id: string, cols: number, rows: number): Promise<void> => (inWails ? Go.TermResize(id, cols, rows) : Promise.resolve()),
	termClose: (id: string): Promise<void> => (inWails ? Go.TermClose(id) : Promise.resolve()),
	onTermData: (id: string, fn: (b64: string) => void): (() => void) => (inWails ? Rt.EventsOn('term:' + id, fn) : () => {}),
	onTermExit: (id: string, fn: (code: number) => void): (() => void) => (inWails ? Rt.EventsOn('term:' + id + ':exit', fn) : () => {}),
	/** The project's Python language server (basedpyright). One per project, started on first use. */
	lspStart: (root: string): Promise<main.LspInfo> =>
		inWails ? Go.LspStart(root) : Promise.reject(new Error('Python language support needs the desktop app.')),
	lspSend: (id: string, msg: string): Promise<void> => (inWails ? Go.LspSend(id, msg) : Promise.resolve()),
	lspStop: (id: string): Promise<void> => (inWails ? Go.LspStop(id) : Promise.resolve()),
	onLsp: (id: string, fn: (msg: string) => void): (() => void) => (inWails ? Rt.EventsOn('lsp:' + id, fn) : () => {}),
	onLspExit: (id: string, fn: () => void): (() => void) => (inWails ? Rt.EventsOn('lsp:' + id + ':exit', fn) : () => {}),
	/** The project's MLflow-compatible tracking server: started on first use. */
	trackingInfo: (root: string): Promise<TrackingInfo> =>
		inWails ? Go.TrackingInfo(root) : Promise.resolve({ uri: '', token: '', store: '' }),
	runExperiments: (root: string): Promise<ExperimentSummary[]> => (inWails ? Go.RunExperiments(root) : Promise.resolve(stubExperiments)),
	/** MLflow's search: filter and order_by in its own syntax. */
	searchRuns: (root: string, experimentIDs: string[], filter: string, orderBy: string[]): Promise<Run[]> =>
		inWails ? Go.SearchRuns(root, experimentIDs, filter, orderBy) : Promise.resolve(experimentIDs.includes('1') ? stubRuns : []),
	metricHistory: (root: string, runID: string, key: string): Promise<Metric[]> =>
		inWails ? Go.MetricHistory(root, runID, key) : Promise.resolve(stubHistory(runID, key)),
	/** The logged models a run made (mlflow.<flavor>.log_model). */
	runModels: (root: string, runID: string): Promise<LoggedModel[]> => (inWails ? Go.RunModels(root, runID) : Promise.resolve([])),
	runArtifacts: (root: string, runID: string, dir: string): Promise<ArtifactEntry[]> =>
		inWails ? Go.RunArtifacts(root, runID, dir) : Promise.resolve([]),
	/** Run a project script as a recorded launch: its command, code, packages and output are kept. */
	launchScript: (root: string, script: string, args: string[]): Promise<Launch> =>
		inWails ? Go.LaunchScript(root, script, args) : needsApp(),
	/** Run a project script as a Slurm job on a cluster from settings. */
	launchOnCluster: (root: string, script: string, args: string[], cluster: string, res: Resources): Promise<Launch> =>
		inWails ? Go.LaunchOnCluster(root, script, args, cluster, res) : needsApp(),
	/** Connect to a cluster and report its Slurm, partitions, uv and Python. */
	checkCluster: (c: Cluster): Promise<ClusterCheck> => (inWails ? Go.CheckCluster(c) : needsApp()),
	rerunLaunch: (root: string, id: string): Promise<Launch> => (inWails ? Go.RerunLaunch(root, id) : needsApp()),
	stopLaunch: (id: string): Promise<void> => (inWails ? Go.StopLaunch(id) : Promise.resolve()),
	launches: (root: string): Promise<Launch[]> => (inWails ? Go.Launches(root) : Promise.resolve([])),
	launchLog: (root: string, id: string, offset: number): Promise<LogChunk> =>
		inWails ? Go.LaunchLog(root, id, offset) : Promise.resolve({ text: '', offset, state: 'finished' }),
	/** What changed in data/ and the packages since a launch. */
	launchDrift: (root: string, id: string): Promise<Drift> => (inWails ? Go.LaunchDrift(root, id) : needsApp()),
	launchPackages: (root: string, id: string): Promise<string> => (inWails ? Go.LaunchPackages(root, id) : Promise.resolve('')),
	libraryRoot: (): Promise<string> => (inWails ? Go.LibraryRoot() : Promise.resolve('~/Research/library')),
	/** One request to the Python service. JSON answers are parsed, text comes back as a string. */
	async call<T>(method: string, path: string, body?: unknown): Promise<T> {
		if (devSidecar) return devCall<T>(method, path, body);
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
		if (devModel) return devChat(req, onText, onEnd);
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

/**
 * One model call as a promise, with the whole text at the end. `stop()` ends it early;
 * the promise then rejects with "stopped". Empty provider or model means the defaults.
 */
export function complete(
	req: ChatRequest,
	onText?: (t: string) => void,
	providerId = ''
): { done: Promise<{ text: string; model: string }>; stop: () => void } {
	let stop = () => {};
	const done = new Promise<{ text: string; model: string }>((resolve, reject) => {
		stop = backend.chat(providerId, req, onText ?? (() => {}), (end) => {
			if (end.error) reject(new Error(end.error));
			else resolve({ text: end.result.text, model: end.result.model });
		});
	});
	return { done, stop: () => stop() };
}

export const win = {
	minimise: () => inWails && Rt.WindowMinimise(),
	toggleMaximise: () => inWails && Rt.WindowToggleMaximise(),
	quit: () => inWails && Rt.Quit()
};
