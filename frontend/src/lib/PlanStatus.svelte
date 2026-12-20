<!-- Where the plan stands: draft, locked, or changed since the last lock. Locks it, pushes the
     tag, and lists every version with its changes and exports. -->
<script lang="ts">
	import { Panel, Button, Tag, Dialog, Textarea, Checkbox, Select } from '@cyberpunk-apps/neondeck';
	import { Markdown } from '@cyberpunk-apps/markdown';
	import { backend, type PlanState, type PlanChange, type OSFDraft, type DataCopySettings, type DataCheck } from './backend';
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

	// Data copies: where they go, and checking or restoring a lock's data from them.
	let copies = $state<DataCopySettings>({ kind: 'none', folder: '' } as DataCopySettings);
	let copiesMsg = $state('');
	$effect(() => {
		void root;
		backend.dataCopySettings(root).then((c) => (copies = c)).catch(() => {});
	});
	async function saveCopies(next: DataCopySettings) {
		copiesMsg = error = '';
		try {
			copies = await backend.setDataCopySettings(root, next);
			copiesMsg = copies.kind === 'local' ? `Locks will keep a copy of data/ in ${copies.folder}.` : 'Locks keep hashes only.';
		} catch (e) {
			error = say(e);
		}
	}
	async function chooseFolder() {
		const f = await backend.pickFolder('Folder for copies of locked data');
		if (f) await saveCopies({ kind: 'local', folder: f } as DataCopySettings);
	}
	let check = $state<DataCheck | null>(null);
	let checkOpen = $state(false);
	let checkMsg = $state('');
	let overwrite = $state(false);
	async function runCheck(tag: string) {
		error = checkMsg = '';
		overwrite = false;
		try {
			check = await backend.checkLockData(root, tag);
			checkOpen = true;
		} catch (e) {
			error = say(e);
		}
	}
	async function restore() {
		if (!check) return;
		busy = true;
		error = checkMsg = '';
		try {
			check = await backend.restoreLockData(root, check.tag, overwrite);
			checkMsg = 'Restored from the copies.';
			onstate(await backend.planState(root));
		} catch (e) {
			error = say(e);
		} finally {
			busy = false;
		}
	}
	async function copyNow(tag: string) {
		await act(
			() => backend.copyLockData(root, tag),
			(s) => {
				const x = s.locks.find((y) => y.tag === tag);
				return x?.copyErr ? `Copied part of ${tag}'s data: ${x.copyErr}` : `Copied ${tag}'s data.`;
			}
		);
	}
	const nowText: Record<string, string> = { same: 'as locked', changed: 'changed since', missing: 'missing' };
	const copyText: Record<string, string> = { ok: 'copy checked', missing: 'no copy', damaged: 'copy damaged', '': 'copies off' };
	const canRestore = $derived(!!check?.folder && (check?.files ?? []).some((f) => f.copy === 'ok' && (f.now === 'missing' || (f.now === 'changed' && overwrite))));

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
						{#if l.copied}Data copied to {l.copiedTo} on {when(l.copied)}.
						{:else if l.copyErr}Data copy: {l.copyErr}
						{:else}Data recorded by hash only.{/if}
					</p>
					<p class="nd-meta">
						{#if l.pushed}Tag on {st.upstream || 'the upstream'} since {when(l.pushed)}.
						{:else if l.pushErr}Not pushed: {l.pushErr}
						{:else}Not pushed yet.{/if}
					</p>
					<p class="nd-meta">
						{#if l.ots}OpenTimestamps proof in {l.ots}. It completes a few hours after stamping: run <code>ots upgrade</code> on it, then <code>ots verify</code>.
						{:else}No OpenTimestamps proof. One ties the lock to a Bitcoin block, so its date doesn't rest on this computer's clock. Only the lock record's SHA-256 is sent.{/if}
					</p>
					<div class="row">
						<Button type="button" variant="outline" size="sm" onclick={() => open(`Plan ${l.tag}`, () => backend.planMarkdown(root, l.tag), true)}>View {l.tag}</Button>
						{#if l.osfUrl}
							<Button type="button" variant="outline" size="sm" arrow onclick={() => backend.openURL(l.osfUrl!)}>Open the OSF draft</Button>
						{:else}
							<Button type="button" variant="outline" size="sm" onclick={() => osfStart(l.tag)}>Send {l.tag} to OSF</Button>
						{/if}
						<Button type="button" variant="outline" size="sm" onclick={() => runCheck(l.tag)}>Check {l.tag}'s data</Button>
						{#if copies.kind === 'local' && (!l.copied || l.copyErr)}
							<Button type="button" variant="outline" size="sm" disabled={busy} onclick={() => copyNow(l.tag)}>Copy {l.tag}'s data</Button>
						{/if}
						{#if !l.pushed && st.upstream}
							<Button type="button" variant="outline" size="sm" disabled={busy} onclick={() => act(() => backend.pushPlanLock(root, l.tag), () => `${l.tag} is on ${st.upstream}.`)}>Push {l.tag}</Button>
						{/if}
						{#if !l.ots}
							<Button type="button" variant="outline" size="sm" disabled={busy} onclick={() => act(() => backend.timestampLock(root, l.version), () => `${l.tag} is stamped. The proof is committed beside its record.`)}>Timestamp {l.tag}</Button>
						{/if}
					</div>
				</li>
			{/each}
		</ol>
	{/if}

	<h3>Data copies</h3>
	<p class="nd-meta">A lock always records each data file's SHA-256. A copy of the data as locked lets you check it later and put it back.</p>
	<div class="copies">
		<Select
			label="At each lock, keep"
			value={copies.kind}
			options={[
				{ value: 'none', label: 'Hashes only' },
				{ value: 'local', label: 'Hashes and a copy in a folder' }
			]}
			onchange={(e) => (e.currentTarget.value === 'local' ? (copies.folder ? saveCopies({ kind: 'local', folder: copies.folder } as DataCopySettings) : chooseFolder()) : saveCopies({ kind: 'none', folder: copies.folder } as DataCopySettings))}
		/>
		{#if copies.kind === 'local'}
			<p class="folder"><span class="nd-meta">Folder</span> <code>{copies.folder}</code> <Button type="button" variant="outline" size="sm" onclick={chooseFolder}>Change</Button></p>
		{/if}
	</div>
	<p class="nd-meta">Pick a folder outside the project, such as an external drive. Files are stored once by content, so locks with the same data add nothing. Copies in S3 and its archive classes come later.</p>
	{#if copiesMsg}<p class="nd-meta" role="status">{copiesMsg}</p>{/if}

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
		<li>tags the commit <code>prereg-v{next}</code>{copies.kind === 'local' ? ';' : '.'}</li>
		{#if copies.kind === 'local'}<li>keeps a copy of data/ in <code>{copies.folder}</code>.</li>{/if}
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

<Dialog bind:open={checkOpen} title={`${check?.tag ?? ''}'s data`} size="lg">
	{#if check}
		{#if check.note}<p>{check.note}</p>{/if}
		{#if check.files.length}
			<table class="check">
				<caption>Each file the lock recorded, against data/ now{check.folder ? ` and the copy in ${check.folder}` : ''}</caption>
				<thead><tr><th scope="col">File</th><th scope="col">In data/</th><th scope="col">Copy</th></tr></thead>
				<tbody>
					{#each check.files as f (f.path)}
						<tr>
							<th scope="row"><code>{f.path}</code></th>
							<td><Tag tone={f.now === 'same' ? 'success' : 'warning'}>{nowText[f.now]}</Tag></td>
							<td><Tag tone={f.copy === 'ok' ? 'success' : f.copy === '' ? 'muted' : 'danger'}>{copyText[f.copy]}</Tag></td>
						</tr>
					{/each}
				</tbody>
			</table>
		{/if}
		{#if check.folder && check.files.some((f) => f.now !== 'same')}
			<p>Restore puts the locked version of missing files back in data/.</p>
			{#if check.files.some((f) => f.now === 'changed')}
				<Checkbox label="Also put back files that changed since" bind:checked={overwrite} hint="This replaces the current version in data/. Commit it first if you want to keep it." />
			{/if}
		{/if}
		{#if !check.folder}<p class="nd-meta">This lock has no copies, so its data can be checked but not restored.</p>{/if}
		{#if checkMsg}<p class="nd-meta" role="status">{checkMsg}</p>{/if}
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	{#snippet footer()}
		<Button type="button" variant="outline" onclick={() => (checkOpen = false)}>Close</Button>
		{#if check?.folder}<Button type="button" onclick={restore} disabled={busy || !canRestore}>{busy ? 'Restoring…' : 'Restore'}</Button>{/if}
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
	.copies { display: grid; grid-template-columns: minmax(14rem, 20rem) 1fr; gap: var(--nd-space-4); align-items: end; }
	.folder { display: flex; gap: var(--nd-space-2); align-items: center; flex-wrap: wrap; margin: 0; }
	.folder code { overflow-wrap: anywhere; }
	.check { border-collapse: collapse; width: 100%; font-size: var(--nd-text-sm); }
	.check caption { text-align: left; color: var(--nd-text-dim); padding-bottom: var(--nd-space-2); }
	.check th, .check td { text-align: left; padding: var(--nd-space-2) var(--nd-space-3); border-bottom: 1px solid var(--nd-line); }
	.check thead th { color: var(--nd-text-dim); font-weight: normal; }
	.check tbody th { font-weight: normal; }
	.text { white-space: pre-wrap; font-family: var(--nd-font-mono); font-size: var(--nd-text-sm); margin: 0; }
</style>
