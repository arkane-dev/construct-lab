<!-- One metric over steps, one line per run. One y-axis. Hover shows every run's value at a step.
     Identity never rests on colour: a legend, end labels for up to four runs, and a table view. -->
<script lang="ts" module>
	export interface Series {
		id: string;
		name: string;
		color: string;
		points: { step: number; value: number }[];
	}
</script>

<script lang="ts">
	import { fmt } from './runs';
	let { metric, series }: { metric: string; series: Series[] } = $props();

	let width = $state(640);
	const height = 260;
	const pad = { top: 12, right: 112, bottom: 28, left: 56 };

	// NaN and infinities are left out of the line, so it breaks there.
	const finite = (v: number) => Number.isFinite(v);
	const all = $derived(series.flatMap((s) => s.points.filter((p) => finite(p.value))));
	const steps = $derived([...new Set(series.flatMap((s) => s.points.map((p) => p.step)))].sort((a, b) => a - b));

	function nice(lo: number, hi: number, n = 5): number[] {
		if (lo === hi) [lo, hi] = [lo - Math.abs(lo || 1) * 0.5, hi + Math.abs(hi || 1) * 0.5];
		const raw = (hi - lo) / n;
		const mag = 10 ** Math.floor(Math.log10(raw));
		const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? raw;
		const out: number[] = [];
		for (let v = Math.floor(lo / step) * step; v <= hi + step * 1e-9; v += step) out.push(+v.toPrecision(12));
		if (out[out.length - 1] < hi) out.push(+(out[out.length - 1] + step).toPrecision(12));
		return out;
	}
	const yTicks = $derived(all.length ? nice(Math.min(...all.map((p) => p.value)), Math.max(...all.map((p) => p.value))) : [0, 1]);
	const xMin = $derived(steps[0] ?? 0);
	const xMax = $derived(steps[steps.length - 1] ?? 1);
	const plotW = $derived(Math.max(120, width - pad.left - pad.right));
	const plotH = height - pad.top - pad.bottom;
	// One value per run (a final score, say) reads better as bars than as a column of dots.
	const single = $derived(steps.length === 1 && series.length > 1);
	const barTicks = $derived(single ? nice(Math.min(0, ...all.map((p) => p.value)), Math.max(0, ...all.map((p) => p.value))) : []);
	const bx = (v: number) => pad.left + ((v - barTicks[0]) / (barTicks[barTicks.length - 1] - barTicks[0])) * plotW;
	const barH = 14;
	const barsHeight = $derived(series.length * (barH + 10) + pad.bottom + 4);
	const x = (s: number) => pad.left + (xMax === xMin ? plotW / 2 : ((s - xMin) / (xMax - xMin)) * plotW);
	const y = (v: number) => pad.top + plotH - ((v - yTicks[0]) / (yTicks[yTicks.length - 1] - yTicks[0])) * plotH;
	const xTicks = $derived(xMax === xMin ? [xMin] : nice(xMin, xMax, Math.max(2, Math.floor(plotW / 90))).filter((t) => t >= xMin && t <= xMax));

	function path(points: Series['points']): string {
		let d = '';
		let pen = false;
		for (const p of points) {
			if (!finite(p.value)) {
				pen = false;
				continue;
			}
			d += `${pen ? 'L' : 'M'}${x(p.step).toFixed(1)},${y(p.value).toFixed(1)}`;
			pen = true;
		}
		return d;
	}

	// End labels: the last finite point of each run, nudged apart so they don't overlap.
	const ends = $derived.by(() => {
		if (series.length > 4) return [];
		const out = series
			.map((s) => {
				const last = [...s.points].reverse().find((p) => finite(p.value));
				return last ? { s, at: y(last.value), last } : null;
			})
			.filter((e) => e !== null)
			.sort((a, b) => a.at - b.at);
		for (let i = 1; i < out.length; i++) out[i].at = Math.max(out[i].at, out[i - 1].at + 14);
		return out;
	});

	// Hover: the nearest step to the pointer.
	let hover = $state<number | null>(null);
	function move(e: PointerEvent) {
		const svg = e.currentTarget as SVGSVGElement;
		const px = e.clientX - svg.getBoundingClientRect().left;
		let best: number | null = null;
		for (const s of steps) if (best === null || Math.abs(x(s) - px) < Math.abs(x(best) - px)) best = s;
		hover = best;
	}
	const at = (s: Series, step: number) => s.points.find((p) => p.step === step);
	const tipLeft = $derived(hover === null ? 0 : x(hover) > pad.left + plotW / 2 ? x(hover) - 12 : x(hover) + 12);
	const tipRight = $derived(hover !== null && x(hover) > pad.left + plotW / 2);
</script>

<figure class="chart">
	<figcaption class="nd-label">{metric} <span class="nd-meta">{single ? 'one value per run' : 'by step'}</span></figcaption>
	{#if series.length > 1}
		<ul class="legend" aria-label="Runs">
			{#each series as s (s.id)}<li><span class="key" style:background={s.color}></span>{s.name}</li>{/each}
		</ul>
	{/if}
	<div class="plot" bind:clientWidth={width}>
		{#if !all.length}
			<p class="nd-meta">No finite values to draw.</p>
		{:else if single}
			<svg {width} height={barsHeight} role="img" aria-label={`${metric}, one value per run: ${series.map((s) => `${s.name} ${s.points[0] ? fmt(s.points[0].value) : 'none'}`).join(', ')}.`}>
				{#each barTicks as t (t)}
					<line class="grid" x1={bx(t)} x2={bx(t)} y1={0} y2={barsHeight - pad.bottom} />
					<text class="tick" x={bx(t)} y={barsHeight - 8} text-anchor="middle">{fmt(t)}</text>
				{/each}
				{#each series as s, i (s.id)}
					{@const v = s.points[0]?.value}
					{#if v !== undefined && Number.isFinite(v)}
						{@const x0 = bx(Math.min(0, v))}
						{@const w = Math.max(2, Math.abs(bx(v) - bx(0)))}
						<g>
							<title>{s.name}: {fmt(v)}</title>
							<rect x={x0} y={i * (barH + 10) + 4} width={w} height={barH} rx="4" fill={s.color} />
							<text class="end" x={x0 + w + 6} y={i * (barH + 10) + 4 + barH / 2 + 4}>{s.name} {fmt(v)}</text>
						</g>
					{/if}
				{/each}
			</svg>
		{:else}
			<svg {width} {height} role="img" aria-label={`${metric} by step for ${series.map((s) => s.name).join(', ')}. The table below has the values.`} onpointermove={move} onpointerleave={() => (hover = null)}>
				{#each yTicks as t (t)}
					<line class="grid" x1={pad.left} x2={pad.left + plotW} y1={y(t)} y2={y(t)} />
					<text class="tick" x={pad.left - 8} y={y(t) + 4} text-anchor="end">{fmt(t)}</text>
				{/each}
				{#each xTicks as t (t)}
					<text class="tick" x={x(t)} y={height - 8} text-anchor="middle">{fmt(t)}</text>
				{/each}
				{#each series as s (s.id)}
					<path d={path(s.points)} stroke={s.color} />
					{#if s.points.filter((p) => finite(p.value)).length === 1}
						{@const p = s.points.find((q) => finite(q.value))!}
						<circle cx={x(p.step)} cy={y(p.value)} r="4" fill={s.color} />
					{/if}
				{/each}
				{#each ends as e (e.s.id)}
					<text class="end" x={pad.left + plotW + 8} y={e.at + 4}>{e.s.name.length > 14 ? e.s.name.slice(0, 13) + '…' : e.s.name}</text>
				{/each}
				{#if hover !== null}
					<line class="cross" x1={x(hover)} x2={x(hover)} y1={pad.top} y2={pad.top + plotH} />
					{#each series as s (s.id)}
						{@const p = at(s, hover)}
						{#if p && finite(p.value)}<circle class="dot" cx={x(p.step)} cy={y(p.value)} r="4" fill={s.color} />{/if}
					{/each}
				{/if}
			</svg>
			{#if hover !== null}
				<div class="tip" class:right={tipRight} style:left={`${tipLeft}px`} aria-hidden="true">
					<div class="nd-meta">step {hover}</div>
					{#each series as s (s.id)}
						{@const p = at(s, hover)}
						{#if p}<div><span class="key" style:background={s.color}></span>{s.name} <b>{fmt(p.value)}</b></div>{/if}
					{/each}
				</div>
			{/if}
		{/if}
	</div>
	<details>
		<summary class="nd-meta">Table view</summary>
		<div class="tablewrap">
			<table>
				<thead><tr><th scope="col">step</th>{#each series as s (s.id)}<th scope="col">{s.name}</th>{/each}</tr></thead>
				<tbody>
					{#each steps as st (st)}
						<tr><th scope="row">{st}</th>{#each series as s (s.id)}{@const p = at(s, st)}<td>{p ? fmt(p.value) : '—'}</td>{/each}</tr>
					{/each}
				</tbody>
			</table>
		</div>
	</details>
</figure>

<style>
	.chart { margin: 0; display: grid; gap: var(--nd-space-2); }
	.plot { position: relative; min-height: 2rem; }
	svg { display: block; touch-action: none; }
	path { fill: none; stroke-width: 2; stroke-linejoin: round; stroke-linecap: round; }
	.grid { stroke: var(--nd-line, rgba(255, 255, 255, 0.08)); stroke-width: 1; opacity: 0.5; }
	.tick, .end { fill: var(--nd-text-dim); font-size: 11px; font-family: var(--nd-font-mono, monospace); }
	.end { fill: var(--nd-text); }
	.cross { stroke: var(--nd-text-dim); stroke-width: 1; stroke-dasharray: 3 3; }
	.dot { stroke: var(--nd-bg); stroke-width: 2; }
	.legend { display: flex; flex-wrap: wrap; gap: var(--nd-space-2) var(--nd-space-4); list-style: none; margin: 0; padding: 0; font-size: 0.85rem; }
	.key { display: inline-block; width: 0.8rem; height: 0.25rem; border-radius: 2px; margin-right: 0.35rem; vertical-align: middle; }
	.tip { position: absolute; top: 8px; pointer-events: none; background: var(--nd-surface-2, #12163a); border: 1px solid var(--nd-line-strong, #333); padding: 0.4rem 0.6rem; font-size: 0.8rem; white-space: nowrap; z-index: 2; }
	.tip.right { transform: translateX(-100%); }
	.tablewrap { max-height: 16rem; overflow: auto; }
	table { border-collapse: collapse; font-size: 0.8rem; font-family: var(--nd-font-mono, monospace); }
	th, td { padding: 0.15rem 0.6rem; text-align: right; border-bottom: 1px solid var(--nd-line, #222); }
</style>
