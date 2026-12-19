<!-- Where the plan stands: draft, locked, or changed since the last lock. Locks it, pushes the
     tag, and lists every version with its changes and exports. -->
<script lang="ts">
	import { Panel, Button, Tag, Dialog, Textarea, Checkbox } from '@cyberpunk-apps/neondeck';
	import { Markdown } from '@cyberpunk-apps/markdown';
	import { backend, type PlanState, type PlanChange, type OSFDraft } from './backend';
	import { Input } from '@cyberpunk-apps/neondeck';
	import { say } from './plan';

	let { root, st, onstate, saving }: { root: string; st: PlanState; onstate: (s: PlanState) => void; saving: boolean } = $props();

	const last = $derived(st.locks.at(-1));
	const next = $derived(st.locks.length + 1);
	let lockOpen = $state(false);
	let reason = $state('');
	let push = $state(true);
	let busy = $state(false);
	let error = $state('');
	let done = $state('');
	let changes = $state<PlanChange[] | null>(null);
	let view = $state<{ title: string; text: string; md: boolean } | null>(null);
	let viewOpen = $state(false);

	const when = (iso: string) => new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });

	async function act(f: () => Promise<PlanState>, ok: (s: PlanState) => string) {
		busy = true;
		error = done = '';
		try {
			const s = await f();
			onstate(s);
			done = ok(s);
			return true;
		} catch (e) {
			error = say(e);
			return false;
		} finally {
			busy = false;
		}
	}

	async function lock() {
		const ok = await act(
			() => backend.lockPlan(root, reason, push && !!st.upstream),
			(s) => {
				const l = s.locks.at(-1)!;
				if (l.pushed) return `Locked as ${l.tag}, and the tag is on ${s.upstream}.`;
				if (l.pushErr) return `Locked as ${l.tag}. The tag didn't reach ${s.upstream}: ${l.pushErr}`;
				return `Locked as ${l.tag}. The tag is only on this machine.`;
			}
		);
		if (ok) {
			lockOpen = false;
			reason = '';
		}
	}

	async function showChanges() {
		if (!last) return;
		try {
			changes = await backend.planDiff(root, last.tag, '');
		} catch (e) {
			error = say(e);
		}
	}
	$effect(() => {
		void st.hash;
		changes = null;
	});

	async function open(title: string, f: () => Promise<string>, md: boolean) {
		try {
			view = { title, text: await f(), md };
			viewOpen = true;
		} catch (e) {
			error = say(e);
		}
	}
	// OSF: a draft registration from a locked version.
	let osfOpen = $state(false);
	let osfTag = $state('');
	let osfSaved = $state(false);
	let osfToken = $state('');
	let osfAccept = $state(false);
	let osfDraft = $state<OSFDraft | null>(null);
	async function osfStart(tag: string) {
		osfTag = tag;
		osfDraft = null;
		osfAccept = false;
		error = '';
		osfSaved = await backend.osfTokenSaved();
		osfOpen = true;
	}
	async function osfSend() {
		busy = true;
		error = '';
		try {
			if (!osfSaved) {
				await backend.saveOSFToken(osfToken);
				osfToken = '';
				osfSaved = true;
			}
			osfDraft = await backend.sendPlanToOSF(root, osfTag, osfAccept);
			onstate(await backend.planState(root));
		} catch (e) {
			error = say(e);
		} finally {
			busy = false;
		}
	}
	async function osfForget() {
		await backend.saveOSFToken('');
		osfSaved = false;
	}

	let copied = $state('');
	async function copy() {
		if (!view) return;
		await navigator.clipboard.writeText(view.text);
		copied = 'Copied.';
		setTimeout(() => (copied = ''), 2000);
	}
</script>

<Panel title="Lock" index="06" meta={saving ? 'saving…' : st.exists ? 'saved' : 'not saved yet'}>
	<p class="state">
		{#if !last}<Tag tone="info">Draft</Tag>
		{:else if st.changed}<Tag tone="warning">Changed since {last.tag}</Tag>
		{:else}<Tag tone="success" dot>Locked as {last.tag}</Tag>{/if}
	</p>

	{#if last && !st.changed}
		<p>Locked {when(last.time)}. SHA-256 <code>{last.hash.slice(0, 12)}</code>.</p>
	{/if}
	{#if st.changed}
		<p>The plan has changed since {last?.tag}. Locking it again makes {`prereg-v${next}`}, an amendment with a reason. Results will say which version they ran under.</p>
		<div class="row"><Button type="button" variant="outline" size="sm" onclick={showChanges}>Show the changes</Button></div>
		{#if changes}
			<ul class="changes" aria-label="Changes since {last?.tag}">
				{#each changes as c (c.field)}<li><strong>{c.field}:</strong> {c.from || '(none)'} → {c.to || '(none)'}</li>{/each}
				{#if !changes.length}<li>Only the file's layout changed.</li>{/if}
			</ul>
		{/if}
	{/if}

	{#if st.problems.length && (!last || st.changed)}
		<h3>Before you can lock</h3>
		<ul class="problems">{#each st.problems as p (p)}<li>{p}</li>{/each}</ul>
	{/if}

	{#if !last || st.changed}
		<div class="row">
			<Button type="button" onclick={() => ((lockOpen = true), (error = ''))} disabled={busy || saving || st.problems.length > 0}>
				{last ? `Lock as v${next}` : 'Lock the plan'}
			</Button>
		</div>
	{/if}

	{#if st.dataSince.length && last}
		<h3>Data since {last.tag}</h3>
		<ul class="nd-meta">{#each st.dataSince.slice(0, 8) as d (d)}<li>{d}</li>{/each}</ul>
		{#if st.dataSince.length > 8}<p class="nd-meta">And {st.dataSince.length - 8} more.</p>{/if}
	{/if}

	{#if st.locks.length}
		<h3>Versions</h3>
		<ol class="locks">
			{#each [...st.locks].reverse() as l (l.tag)}
				<li>
					<div class="head"><code>{l.tag}</code> <span class="nd-meta">{when(l.time)}</span></div>
					{#if l.reason}<p>{l.reason}</p>{/if}
					<p class="nd-meta">
						{#if l.pushed}Tag on {st.upstream || 'the upstream'} since {when(l.pushed)}.
						{:else if l.pushErr}Not pushed: {l.pushErr}
						{:else}Not pushed yet.{/if}
					</p>
					<div class="row">
						<Button type="button" variant="outline" size="sm" onclick={() => open(`Plan ${l.tag}`, () => backend.planMarkdown(root, l.tag), true)}>View {l.tag}</Button>
						{#if l.osfUrl}
							<Button type="button" variant="outline" size="sm" arrow onclick={() => backend.openURL(l.osfUrl!)}>Open the OSF draft</Button>
						{:else}
							<Button type="button" variant="outline" size="sm" onclick={() => osfStart(l.tag)}>Send {l.tag} to OSF</Button>
						{/if}
						{#if !l.pushed && st.upstream}
							<Button type="button" variant="outline" size="sm" disabled={busy} onclick={() => act(() => backend.pushPlanLock(root, l.tag), () => `${l.tag} is on ${st.upstream}.`)}>Push {l.tag}</Button>
						{/if}
					</div>
				</li>
			{/each}
		</ol>
	{/if}

	<h3>Export</h3>
	<div class="row">
		<Button type="button" variant="outline" size="sm" onclick={() => open('The plan as Markdown', () => backend.planMarkdown(root, last && !st.changed ? last.tag : ''), false)}>Markdown</Button>
		<Button type="button" variant="outline" size="sm" onclick={() => open('Answers for AsPredicted', () => backend.planAsPredicted(root), false)}>AsPredicted</Button>
	</div>
	<p class="nd-meta">AsPredicted has no API: copy the answers into its form.</p>

	{#if done}<p class="nd-meta" role="status">{done}</p>{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
</Panel>

<Dialog bind:open={lockOpen} title={last ? `Lock as v${next}` : 'Lock the plan'} size="md">
	<p>Locking:</p>
	<ul>
		<li>records the plan's SHA-256, the time, and what data/ holds (each file's SHA-256);</li>
		<li>commits the plan with a readable copy, <code>analysis/prereg-v{next}.md</code>;</li>
		<li>tags the commit <code>prereg-v{next}</code>.</li>
	</ul>
	{#if last}
		<Textarea label="Why the plan changed" bind:value={reason} rows={3} placeholder="The pilot showed the effect is smaller than planned, so the sample is larger." hint="Kept with the version, in the tag and the readable copy." />
	{/if}
	{#if st.upstream}
		<Checkbox label={`Push the tag to ${st.upstream}`} bind:checked={push} hint="The upstream's copy shows the plan existed before the analysis. The tag's own date comes from this computer." />
	{:else}
		<p class="warn">No upstream is set, so the tag stays on this machine. Anyone can make a local tag with any date. Set an upstream on the Project page, then push the tag from here.</p>
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	{#snippet footer()}
		<Button type="button" variant="outline" onclick={() => (lockOpen = false)}>Cancel</Button>
		<Button type="button" onclick={lock} disabled={busy || (!!last && !reason.trim())}>{busy ? 'Locking…' : `Lock as prereg-v${next}`}</Button>
	{/snippet}
</Dialog>

<Dialog bind:open={osfOpen} title={`Send ${osfTag} to OSF`} size="md">
	{#if osfDraft}
		<p role="status">OSF has a draft registration of {osfTag}. Template: {osfDraft.template}. The app filled {osfDraft.filled} text answers.</p>
		{#if osfDraft.left.length}
			<p>Finish these on OSF, then submit it there:</p>
			<ul>{#each osfDraft.left as q (q)}<li>{q}</li>{/each}</ul>
		{/if}
		<p class="nd-meta">Submitting, an embargo and approval all happen on OSF. The registration's date is OSF's record of when the plan existed.</p>
	{:else}
		<p>This makes a draft registration on OSF from {osfTag}, on the "OSF Preregistration" template. The app fills the text answers from the plan, and adds the plan's SHA-256 and git tag. You pick the study type, blinding and data status on OSF, and submit it there.</p>
		{#if osfSaved}
			<p class="nd-meta">An OSF token is saved. <button type="button" class="link" onclick={osfForget}>Remove it</button></p>
		{:else}
			<Input label="OSF personal access token" type="password" autocomplete="off" bind:value={osfToken} hint="Make one at osf.io/settings/tokens with the osf.full_write scope. It stays on this machine, readable only by you." />
		{/if}
		<Checkbox label="I agree to OSF's acceptable use terms" bind:checked={osfAccept} hint="OSF asks for this before it makes a draft registration." />
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	{#snippet footer()}
		{#if osfDraft}
			<Button type="button" variant="outline" onclick={() => (osfOpen = false)}>Close</Button>
			<Button type="button" arrow onclick={() => backend.openURL(osfDraft!.url)}>Open on OSF</Button>
		{:else}
			<Button type="button" variant="outline" onclick={() => (osfOpen = false)}>Cancel</Button>
			<Button type="button" onclick={osfSend} disabled={busy || !osfAccept || (!osfSaved && !osfToken.trim())}>{busy ? 'Sending…' : 'Send to OSF'}</Button>
		{/if}
	{/snippet}
</Dialog>

<Dialog bind:open={viewOpen} title={view?.title ?? ''} size="lg">
	{#if view}
		{#if view.md}<Markdown source={view.text} />{:else}<pre class="text">{view.text}</pre>{/if}
	{/if}
	{#snippet footer()}
		{#if copied}<span class="nd-meta" role="status">{copied}</span>{/if}
		<Button type="button" variant="outline" onclick={copy}>Copy</Button>
		<Button type="button" onclick={() => (viewOpen = false)}>Close</Button>
	{/snippet}
</Dialog>

<style>
	.state { margin: 0 0 var(--nd-space-3); }
	h3 { font-family: var(--nd-font-ui); font-size: var(--nd-text-sm); letter-spacing: var(--nd-tracking-label); text-transform: uppercase; color: var(--nd-text-dim); margin: var(--nd-space-6) 0 var(--nd-space-2); }
	ul, ol { margin: 0; padding-left: 1.2rem; display: grid; gap: var(--nd-space-2); }
	.problems li { color: var(--nd-warning); }
	.changes { margin-top: var(--nd-space-3); }
	.locks { list-style: none; padding: 0; gap: var(--nd-space-4); }
	.locks li { border-left: 2px solid var(--nd-line); padding-left: var(--nd-space-3); }
	.locks p { margin: var(--nd-space-1) 0; }
	.row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--nd-space-3); margin-top: var(--nd-space-3); }
	p { margin: var(--nd-space-2) 0; }
	.err { color: var(--nd-danger); }
	.warn { color: var(--nd-warning); }
	.link { background: none; border: 0; padding: 0; color: var(--nd-accent-2); text-decoration: underline; cursor: pointer; font: inherit; }
	.text { white-space: pre-wrap; font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); margin: 0; }
</style>
