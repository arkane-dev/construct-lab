<script lang="ts">
	import '@cyberpunk-apps/neondeck/styles.css';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { AppShell, Tag } from '@cyberpunk-apps/neondeck';
	import { app, backend, inWails, prefs, loadPrefs, listenForUpdates, workspace, service, loadWorkspace, watchService, type AppInfo } from '#lib';
	import WindowControls from '#lib/WindowControls.svelte';
	import UpdateBanner from '#lib/UpdateBanner.svelte';
	import { code, isDirty } from '#lib/code.svelte.js';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();
	let info = $state<AppInfo | null>(null);

	onMount(() => {
		const stop = listenForUpdates();
		const stopService = watchService();
		backend.appInfo().then((i) => (info = i));
		loadPrefs();
		loadWorkspace();
		return () => {
			stop();
			stopService();
		};
	});

	// Tell Go which files have unsaved edits, so closing the window asks first. Only when the
	// list changes, not on every keystroke.
	let lastUnsaved = '';
	$effect(() => {
		const paths = code.files.filter(isDirty).map((f) => f.path);
		const key = paths.join('\n');
		if (key !== lastUnsaved) {
			lastUnsaved = key;
			backend.setUnsaved(paths);
		}
	});
	// Browsers get the same guard from beforeunload.
	function beforeUnload(e: BeforeUnloadEvent) {
		if (!inWails && code.files.some(isDirty)) e.preventDefault();
	}

	// With the hash router, page.url.hash holds the route ("#/settings"); "" means home.
	const current = $derived(page.url.hash || '#/');
	const viewName = $derived(app.nav.find((n) => n.href === current)?.label ?? 'Research Companion');
	const tone = (s?: string) => (s === 'ready' ? 'success' : s === 'error' ? 'danger' : 'warning');
</script>

<svelte:window onbeforeunload={beforeUnload} />

<svelte:head>
	<title>{viewName} · Research Companion</title>
</svelte:head>

<AppShell brand={app.brand} home="#/" scanlines={prefs.value?.scanlines ?? false}>
	{#snippet actions()}
		<WindowControls />
	{/snippet}

	{#snippet sidebar()}
		<nav class="side" aria-label="App">
			{#each app.nav as item (item.href)}
				<a href={item.href} class:active={current === item.href} aria-current={current === item.href ? 'page' : undefined}>
					<span class="zh" lang="zh-Hans">{item.zh}</span>{item.label}
				</a>
			{/each}
		</nav>
	{/snippet}

	{#snippet status()}
		<span><Tag tone={inWails ? 'success' : 'warning'} dot>{inWails ? 'native' : 'browser'}</Tag></span>
		<span>project: {workspace.project?.meta.name ?? 'none'}</span>
		<span><Tag tone={tone(service.status?.state)} dot pulse={service.status?.state === 'starting'}>python {service.status?.state ?? '…'}</Tag></span>
		<span style="margin-left:auto">v{info?.version ?? '…'} // root@{app.name}:~#</span>
	{/snippet}

	{@render children()}
	<UpdateBanner />
</AppShell>

<style>
	/* The top bar is the window's title bar: drag it to move the window. */
	:global(.nd-shell > .topbar) { --wails-draggable: drag; }
	:global(.nd-shell > .topbar a, .nd-shell > .topbar button) { --wails-draggable: no-drag; }

	/* Sticky, so the nav stays in view on long pages. */
	.side { position: sticky; top: var(--nd-topbar-h); display: grid; gap: 2px; }
	.side a {
		display: flex;
		align-items: baseline;
		gap: var(--nd-space-3);
		padding: var(--nd-space-2) var(--nd-space-3);
		border-left: 2px solid transparent;
		color: var(--nd-text-dim);
		font-family: var(--nd-font-ui);
		font-weight: 600;
		letter-spacing: var(--nd-tracking-label);
		text-decoration: none;
		text-transform: uppercase;
	}
	.side a:hover { background: var(--nd-surface-2); color: var(--nd-text); text-shadow: none; }
	.side a.active { border-left-color: var(--nd-accent); background: var(--nd-accent-tint); color: var(--nd-accent); }
	.zh { font-family: var(--nd-font-cjk); font-weight: 900; letter-spacing: 0.04em; }
</style>
