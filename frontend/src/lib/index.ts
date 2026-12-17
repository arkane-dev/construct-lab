export { app } from './config.js';
export { backend, win, inWails, complete } from './backend.js';
export type {
	AppInfo, Settings, UpdateInfo, Project, SidecarStatus, ProviderConfig, ProviderKind, Model, ChatMessage, ChatRequest, ChatEnd, ChatResult
} from './backend.js';
export { update, checkForUpdate, installUpdate, listenForUpdates } from './update.svelte.js';
export { prefs, loadPrefs, savePrefs } from './prefs.svelte.js';
export { workspace, service, loadWorkspace, openProject, createProject, closeProject, watchService } from './project.svelte.js';
export { library, authorsShort, passageHref } from './library.js';
export type { Paper, Imported, Note, Metadata, Group, Groups, Candidate, SearchQuery, Hit, IndexStatus, QaSource, QaSentence, QaResult, QaCheck, SavedAnswer, Verdict } from './library.js';
export { describe, locate, highlight } from './anchor.js';
