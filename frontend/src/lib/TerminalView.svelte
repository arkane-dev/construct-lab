<!-- Shows one terminal session's screen. Unmounting hides it; the program keeps running. -->
<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import '@xterm/xterm/css/xterm.css';
	import { attach, detach, refit } from './terminals.svelte';

	let { key, label }: { key: number; label: string } = $props();
	let host: HTMLDivElement;
	let observer: ResizeObserver | null = null;

	onMount(() => {
		attach(key, host);
		observer = new ResizeObserver(() => refit(key));
		observer.observe(host);
	});
	onDestroy(() => {
		observer?.disconnect();
		detach(key);
	});
</script>

<div class="term" bind:this={host} role="group" aria-label={label}></div>

<style>
	.term { height: 100%; width: 100%; background: #03040c; padding: 4px 0 0 6px; box-sizing: border-box; overflow: hidden; }
	.term :global(.rc-term-screen), .term :global(.xterm) { height: 100%; }
	.term :global(.xterm-viewport) { background: #03040c !important; }
</style>
