// The open project and the Python service's status, shared by every view.
import { backend, type Project, type SidecarStatus } from './backend';

export const workspace = $state<{ project: Project | null; recent: Project[]; error: string }>({
	project: null,
	recent: [],
	error: ''
});

export const service = $state<{ status: SidecarStatus | null }>({ status: null });

/** Reopen last session's project, if it still exists, and load the recent list. */
export async function loadWorkspace() {
	workspace.recent = await backend.recentProjects();
	try {
		workspace.project = await backend.lastProject();
	} catch {
		workspace.project = null;
	}
}

async function run(f: () => Promise<Project>) {
	workspace.error = '';
	try {
		workspace.project = await f();
		workspace.recent = await backend.recentProjects();
	} catch (e) {
		workspace.error = String(e);
	}
}

export const openProject = (dir: string) => run(() => backend.openProject(dir));
export const createProject = (parent: string, name: string) => run(() => backend.createProject(parent, name));

export async function closeProject() {
	await backend.closeProject();
	workspace.project = null;
	workspace.recent = await backend.recentProjects();
}

export function watchService(): () => void {
	backend.sidecarStatus().then((s) => {
		service.status = s;
	});
	return backend.onSidecarStatus((s) => {
		service.status = s;
	});
}
