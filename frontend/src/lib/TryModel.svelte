<!-- Send one prompt to a model and watch the reply stream in. Checks a provider end to end. -->
<script lang="ts">
	import { Panel, Button, Textarea, Select, Input } from '@cyberpunk-apps/neondeck';
	import { backend, prefs, type ChatResult } from '#lib';

	let providerId = $state('');
	let model = $state('');
	let prompt = $state('In two sentences: what is a discrete-event simulation?');
	let reply = $state('');
	let error = $state('');
	let result = $state<ChatResult | null>(null);
	let stop = $state<(() => void) | null>(null);

	const providers = $derived(prefs.value?.providers ?? []);

	function send() {
		reply = error = '';
		result = null;
		stop = backend.chat(
			providerId,
			{ model, system: 'Answer briefly and plainly.', messages: [{ role: 'user', text: prompt }], maxTokens: 0 },
			(t) => (reply += t),
			(end) => {
				stop = null;
				result = end.result;
				error = end.error;
			}
		);
	}
</script>

<Panel title="Try a model" index="03" accent="cyan">
	<div class="pick">
		<Select
			label="Provider"
			bind:value={providerId}
			options={[{ value: '', label: 'Default' }, ...providers.map((p) => ({ value: p.id, label: p.name || p.id }))]}
		/>
		<Input label="Model" bind:value={model} placeholder={prefs.value?.defaultModel || 'the default model'} />
	</div>
	<Textarea label="Prompt" bind:value={prompt} rows={3} />
	<div class="row">
		{#if stop}
			<Button variant="danger" onclick={() => stop?.()}>Stop</Button>
		{:else}
			<Button onclick={send} disabled={!prompt.trim()}>Send</Button>
		{/if}
	</div>
	<div class="out" aria-live="polite" aria-busy={stop !== null}>
		{#if reply}<p class="reply">{reply}{#if stop}<span class="nd-cursor"></span>{/if}</p>{/if}
		{#if error}<p class="err" role="alert">{error}</p>{/if}
		{#if result && !error}
			<p class="nd-meta">{result.model} · {result.stopReason} · {result.inputTokens} in / {result.outputTokens} out</p>
		{/if}
	</div>
</Panel>

<style>
	.pick { display: grid; grid-template-columns: 1fr 1fr; gap: var(--nd-space-4); margin-bottom: var(--nd-space-4); }
	.row { display: flex; gap: var(--nd-space-3); margin-top: var(--nd-space-4); }
	.out { margin-top: var(--nd-space-4); }
	.reply { white-space: pre-wrap; }
	.err { color: var(--nd-danger); }
</style>
