<script lang="ts">
	import { api, ApiError, type ValueSeries } from './api';
	import {
		emptyMetrics,
		formatMetric,
		latestSeriesMax,
		latestSeriesValue,
		MONEY_CHARTS,
		ORDER_CHARTS,
		OVERVIEW_CHARTS
	} from './analytics';
	import { formatDuration } from './analytics-format';
	import SeriesChart from './SeriesChart.svelte';
	import Button from '@drbrain/ui/components/Button.svelte';
	import Skeleton from '@drbrain/ui/components/Skeleton.svelte';

	/**
	 * Cumulative analytics for the session being played. Unlike the analytics
	 * tab this is one city only, so the charts read as that city's own trend.
	 * History comes from the indexed projection, which the autosave refreshes,
	 * so a new fetch every AUTOSAVE_TICKS keeps it close without querying on
	 * every frame.
	 */
	interface Props {
		sessionId: string;
		tick?: number;
	}

	const AUTOSAVE_TICKS = 60;

	let { sessionId, tick = 0 }: Props = $props();

	let metrics = $state(emptyMetrics());
	let durations = $state<ValueSeries[]>([]);
	let loading = $state(true);
	let error = $state<string | null>(null);
	let loadedId = $state('');
	let loadedTick = $state(-1);
	let requestSeq = 0;

	/** Max tick to draw; null means the session's current tick. */
	let tickCap = $state<number | null>(null);

	const labels = $derived({ [sessionId]: 'This city' });
	const hasData = $derived(
		durations.length > 0 || Object.values(metrics).some((rows) => rows.length > 0)
	);
	const maxTick = $derived(Math.max(0, tick));
	/** Slider position; the cap clamped to the session's current tick. */
	const capValue = $derived(tickCap === null ? maxTick : Math.max(0, Math.min(tickCap, maxTick)));

	/** Clamp a typed or dragged tick to the session's range. */
	function setCap(value: number) {
		if (!Number.isFinite(value)) return;
		tickCap = Math.max(0, Math.min(Math.trunc(value), maxTick));
	}

	function resetCap() {
		tickCap = null;
		void load(sessionId, tick);
	}

	function message(e: unknown): string {
		return e instanceof ApiError ? `${e.message} (${e.code})` : String(e);
	}

	async function load(id: string, atTick: number) {
		const seq = ++requestSeq;
		loading = true;
		error = null;
		const toTick = tickCap === null ? undefined : Math.min(tickCap, Math.max(0, atTick));
		try {
			const [rows, timings] = await Promise.all([
				api.metricsHistory([id], { maxPoints: 300, toTick }),
				api.tickDurations([id], { maxPoints: 300, toTick })
			]);
			if (seq !== requestSeq) return;
			metrics = rows;
			durations = timings;
			loadedId = id;
			loadedTick = atTick;
		} catch (e) {
			if (seq !== requestSeq) return;
			error = message(e);
		} finally {
			if (seq === requestSeq) loading = false;
		}
	}

	$effect(() => {
		if (!sessionId) return;
		const changed = sessionId !== loadedId;
		// A different city starts at its own full history, not the old window.
		if (changed) tickCap = null;
		if (!changed && tick - loadedTick < AUTOSAVE_TICKS) return;
		void load(sessionId, tick);
	});
</script>

{#if error}
	<p
		class="m-3 rounded-lg border border-[var(--db-danger)]/40 bg-[var(--db-danger)]/10 px-3 py-2 text-xs text-[var(--db-danger)]"
		role="alert"
	>
		{error}
		<button type="button" class="ml-1 underline" onclick={() => load(sessionId, tick)}>Retry</button>
	</p>
{:else if loading && !hasData}
	<div class="p-3">
		<Skeleton label="Loading analytics…" />
	</div>
{:else if !hasData}
	<p class="p-3 text-sm text-muted">
		No saved history yet. Charts appear after the city autosaves, about every 60 ticks.
	</p>
{:else}
	<div class="space-y-4 p-3">
		<div class="flex flex-wrap items-center gap-x-3 gap-y-2 border-b border-edge pb-3">
			<label for="play-tick-cap" class="text-xs font-semibold">Max tick</label>
			<input
				id="play-tick-cap"
				type="range"
				class="min-w-32 flex-1 accent-[var(--db-accent)]"
				min="0"
				max={Math.max(maxTick, 1)}
				step="1"
				value={capValue}
				disabled={maxTick === 0}
				oninput={(e) => setCap(e.currentTarget.valueAsNumber)}
				onchange={() => void load(sessionId, tick)}
				aria-valuetext={`tick ${capValue} of ${maxTick}`}
			/>
			<input
				type="number"
				class="w-20 rounded-lg border border-edge-strong bg-surface px-2 py-1 text-xs tabular-nums"
				min="0"
				max={maxTick}
				value={capValue}
				disabled={maxTick === 0}
				aria-label="Max tick value"
				onchange={(e) => {
					setCap(e.currentTarget.valueAsNumber);
					void load(sessionId, tick);
				}}
			/>
			<Button variant="quiet" onclick={resetCap} disabled={tickCap === null}>Show all</Button>
			<p class="w-full text-xs text-muted">
				Showing ticks 0–{capValue.toLocaleString('en-US')} of {maxTick.toLocaleString('en-US')}.
				Drag to zoom into early ticks; the number box takes an exact value.
			</p>
		</div>
		{#each [{ title: 'Overview', charts: OVERVIEW_CHARTS, timing: false }, { title: 'Timing', charts: [], timing: true }, { title: 'Orders', charts: ORDER_CHARTS, timing: false }, { title: 'Money flow', charts: MONEY_CHARTS, timing: false }] as group (group.title)}
			<section aria-label={`${group.title} by tick`}>
				<h3 class="mb-2 text-xs font-semibold tracking-wide text-muted uppercase">
					{group.title}
				</h3>
				<div class="grid gap-4 md:grid-cols-2">
					{#if group.timing}
						<div class="min-w-0">
							<p class="text-xs font-semibold text-body">Time to reach tick</p>
							<p class="mb-1 text-xs text-muted">
								Wall-clock seconds since the first tick. Pauses count, so a flat stretch means
								the clock was stopped. Latest: {formatDuration(latestSeriesMax(durations))}.
							</p>
							<SeriesChart
								series={durations}
								{labels}
								formatValue={formatDuration}
								ariaLabel="Time to reach tick for this city"
								height={220}
							/>
						</div>
					{:else}
						{#each group.charts as chart (chart.metric)}
							{@const series = metrics[chart.metric] ?? []}
							<div class="min-w-0">
								<p class="text-xs font-semibold text-body">{chart.title}</p>
								<p class="mb-1 text-xs text-muted">
									{chart.description} Latest: {formatMetric(chart, latestSeriesValue(chart, series))}.
								</p>
								<SeriesChart
									{series}
									{labels}
									formatValue={(value: number) => formatMetric(chart, value)}
									ariaLabel={`${chart.title} for this city`}
									height={220}
								/>
							</div>
						{/each}
					{/if}
				</div>
			</section>
		{/each}
		<p class="text-xs text-faint">
			History comes from the autosave projection, so the newest ~60 ticks can lag.
		</p>
	</div>
{/if}
