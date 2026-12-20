<!-- Model providers: add, edit, test, and pick the defaults. Saved by Go; keys stay in Go. -->
<script lang="ts">
	import { Panel, Button, Input, Select, Tag } from '@cyberpunk-apps/neondeck';
	import { backend, prefs, savePrefs, type Model, type ProviderConfig, type ProviderKind } from '#lib';

	const kinds: Record<ProviderKind, string> = {
		anthropic: 'Anthropic',
		bedrock: 'Amazon Bedrock',
		openai: 'OpenAI-compatible'
	};
	const presets: { label: string; make: () => Partial<ProviderConfig> }[] = [
		{ label: 'Anthropic', make: () => ({ kind: 'anthropic', name: 'Claude' }) },
		{ label: 'Amazon Bedrock', make: () => ({ kind: 'bedrock', name: 'Bedrock', region: 'us-east-1', profile: '' }) },
		{ label: 'Ollama', make: () => ({ kind: 'openai', name: 'Ollama (this machine)', baseURL: 'http://localhost:11434/v1' }) },
		{ label: 'OpenAI', make: () => ({ kind: 'openai', name: 'OpenAI', baseURL: 'https://api.openai.com/v1' }) },
		{ label: 'OpenRouter', make: () => ({ kind: 'openai', name: 'OpenRouter', baseURL: 'https://openrouter.ai/api/v1' }) }
	];

	// Per provider: the last test's models or error.
	let tests = $state<Record<string, { busy: boolean; models: Model[]; error: string }>>({});
	let saved = $state(false);

	const providers = $derived(prefs.value?.providers ?? []);
	const defaultModels = $derived(tests[prefs.value?.defaultProvider ?? '']?.models ?? []);

	function add(p: Partial<ProviderConfig>) {
		if (!prefs.value) return;
		const id = `${p.kind}-${Math.random().toString(36).slice(2, 8)}`;
		prefs.value.providers = [...providers, { id, apiKey: '', baseURL: '', region: '', profile: '', ...p } as ProviderConfig];
		if (!prefs.value.defaultProvider) prefs.value.defaultProvider = id;
	}

	async function remove(id: string) {
		if (!prefs.value) return;
		prefs.value.providers = providers.filter((p) => p.id !== id);
		if (prefs.value.defaultProvider === id) {
			prefs.value.defaultProvider = prefs.value.providers[0]?.id ?? '';
			prefs.value.defaultModel = '';
		}
		await save();
	}

	async function save() {
		await savePrefs();
		saved = true;
		setTimeout(() => (saved = false), 1500);
	}

	// Go reads providers from the saved settings, so save before testing.
	async function test(id: string) {
		await savePrefs();
		tests[id] = { busy: true, models: [], error: '' };
		try {
			tests[id] = { busy: false, models: await backend.providerModels(id), error: '' };
		} catch (e) {
			tests[id] = { busy: false, models: [], error: String(e) };
		}
	}

	function setDefaultProvider(id: string) {
		if (!prefs.value) return;
		prefs.value.defaultProvider = id;
		prefs.value.defaultModel = providers.find((p) => p.id === id)?.kind === 'anthropic' ? 'claude-opus-5-5' : '';
		if (!tests[id]) test(id);
	}
</script>

<Panel title="Models" index="02">
	<p class="nd-meta hint">
		Keys are saved in the settings file, readable only by you, and used only by the app's Go side. Leave a key empty to use the
		environment: <code>ant auth login</code> or <code>ANTHROPIC_API_KEY</code> for Anthropic, <code>OPENAI_API_KEY</code> for OpenAI. Bedrock
		uses your AWS profiles.
	</p>

	{#each providers as p (p.id)}
		{@const t = tests[p.id]}
		<fieldset class="provider">
			<legend>
				<Tag tone="accent-2">{kinds[p.kind as ProviderKind] ?? p.kind}</Tag>
				{#if prefs.value?.defaultProvider === p.id}<Tag tone="success" dot>default</Tag>{/if}
			</legend>
			<div class="fields">
				<Input label="Name" bind:value={p.name} />
				{#if p.kind === 'anthropic'}
					<Input label="API key" type="password" autocomplete="off" bind:value={p.apiKey} placeholder="from the environment" />
					<Input label="Base URL (optional)" bind:value={p.baseURL} placeholder="https://api.anthropic.com" />
				{:else if p.kind === 'bedrock'}
					<Input label="Region" bind:value={p.region} placeholder="us-east-1" />
					<Input label="AWS profile" bind:value={p.profile} placeholder="default credential chain" />
				{:else}
					<Input label="Base URL" bind:value={p.baseURL} placeholder="http://localhost:11434/v1" />
					<Input label="API key" type="password" autocomplete="off" bind:value={p.apiKey} placeholder="none, or from the environment" />
				{/if}
			</div>
			<div class="row">
				<Button size="sm" variant="outline" onclick={() => test(p.id)} disabled={t?.busy}>Test and list models</Button>
				{#if prefs.value?.defaultProvider !== p.id}
					<Button size="sm" variant="ghost" onclick={() => setDefaultProvider(p.id)}>Make default</Button>
				{/if}
				<Button size="sm" variant="danger" onclick={() => remove(p.id)}>Remove</Button>
				<span class="nd-meta" role="status" aria-live="polite">
					{#if t?.busy}&gt; connecting…
					{:else if t?.error}<span class="err">{t.error}</span>
					{:else if t}{t.models.length} models available
					{/if}
				</span>
			</div>
		</fieldset>
	{/each}

	<div class="row add">
		<span class="nd-label">Add</span>
		{#each presets as pr (pr.label)}
			<Button size="sm" variant="outline" onclick={() => add(pr.make())}>{pr.label}</Button>
		{/each}
	</div>

	{#if prefs.value && providers.length}
		<div class="defaults">
			<Select
				label="Default provider"
				value={prefs.value.defaultProvider}
				onchange={(e) => setDefaultProvider((e.currentTarget as HTMLSelectElement).value)}
				options={providers.map((p) => ({ value: p.id, label: p.name || p.id }))}
			/>
			<Input label="Default model" bind:value={prefs.value.defaultModel} list="default-models" placeholder="test the provider to list its models" />
			<datalist id="default-models">
				{#each defaultModels as m (m.id)}<option value={m.id}>{m.name}</option>{/each}
			</datalist>
			<Select
				label="Claim checks"
				bind:value={prefs.value.checkProvider}
				options={[{ value: '', label: 'The default model' }, ...providers.map((p) => ({ value: p.id, label: p.name || p.id }))]}
			/>
			{#if prefs.value.checkProvider}
				<Input label="Checking model" bind:value={prefs.value.checkModel} list="check-models" placeholder="a different model from the default" />
				<datalist id="check-models">
					{#each tests[prefs.value.checkProvider]?.models ?? [] as m (m.id)}<option value={m.id}>{m.name}</option>{/each}
				</datalist>
			{/if}
			<Select
				label="Paper writing"
				bind:value={prefs.value.writeProvider}
				options={[{ value: '', label: 'The default model' }, ...providers.map((p) => ({ value: p.id, label: p.name || p.id }))]}
			/>
			{#if prefs.value.writeProvider}
				<Input label="Writing model" bind:value={prefs.value.writeModel} list="write-models" placeholder="test the provider to list its models" />
				<datalist id="write-models">
					{#each tests[prefs.value.writeProvider]?.models ?? [] as m (m.id)}<option value={m.id}>{m.name}</option>{/each}
				</datalist>
			{/if}
		</div>
		<p class="nd-meta hint">Paper writing covers edits and section drafts in the Paper view. Answers, reviews and drafts are checked claim by claim. A different model from the one that wrote them is a fairer judge.</p>
	{/if}

	<div class="row">
		<Button onclick={save}>Save</Button>
		{#if saved}<Tag tone="success" dot>saved</Tag>{/if}
	</div>
</Panel>

<style>
	.hint { margin: 0 0 var(--nd-space-5); }
	.provider { border: 1px solid var(--nd-line-strong); margin: 0 0 var(--nd-space-5); padding: var(--nd-space-4); }
	legend { display: flex; gap: var(--nd-space-2); padding: 0 var(--nd-space-2); }
	.fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr)); gap: var(--nd-space-4); }
	.row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--nd-space-3); margin-top: var(--nd-space-4); }
	.add { margin-bottom: var(--nd-space-5); }
	.defaults { display: grid; grid-template-columns: 1fr 1fr; gap: var(--nd-space-4); }
	.err { color: var(--nd-danger); }
</style>
