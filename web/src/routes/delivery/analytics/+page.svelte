<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError, type FleetSeries, type SessionSummary, type ValueSeries } from '$lib/delivery/api';
	import {
		emptyMetrics,
		fleetByClass,
		fleetTotal,
		formatMetric,
		latestSeriesMax,
		latestSeriesValue,
		MAX_SESSIONS,
		MONEY_CHARTS,
		OPERATING_CHARTS,
		ORDER_CHARTS,
		selectionFromParam,
		sessionLabel
	} from '$lib/delivery/analytics';
	import { formatCount, formatDuration, formatMoney, formatReputation } from '$lib/delivery/analytics-format';
	import type { SeriesInput } from '@drbrain/ui/series';
	import { pageTitle } from '$lib/delivery/brand';
	import SeriesChart from '@drbrain/ui/components/SeriesChart.svelte';
	import Button from '@drbrain/ui/components/Button.svelte';
	import EmptyState from '@drbrain/ui/components/EmptyState.svelte';
	import Skeleton from '@drbrain/ui/components/Skeleton.svelte';
	import { absoluteTime, relativeTime } from '@drbrain/ui/time';

	const MAX_SELECTED = MAX_SESSIONS;
	const SELECTION_PARAM = 'sessions';

	let saves = $state<SessionSummary[]>([]);
	let loading = $state(true);
	let failed = $state(false);
	let error = $state<string | null>(null);

	let selected = $state<string[]>([]);
	/** Max tick to draw; null means the newest saved tick of the selection. */
	let tickCap = $state<number | null>(null);
	let metrics = $state(emptyMetrics());
	let durations = $state<ValueSeries[]>([]);
	let fleet = $state<FleetSeries[]>([]);
	let chartLoading = $state(false);
	let chartError = $state<string | null>(null);
	let requestSeq = 0;

	const labels = $derived(Object.fromEntries(saves.map((s) => [s.id, sessionLabel(s)])));
	const maxTick = $derived(selectedMaxTick(selected));
	/** Slider position; the cap clamped to the selected sessions' newest tick. */
	const capValue = $derived(tickCap === null ? maxTick : Math.min(tickCap, maxTick));

	/** Newest saved tick among ids; zero when none of them has history. */
	function selectedMaxTick(ids: string[]): number {
		let max = 0;
		for (const s of saves) {
			if (ids.includes(s.id) && s.tick > max) max = s.tick;
		}
		return max;
	}
	const metricsEmpty = $derived(Object.values(metrics).every((rows) => rows.length === 0));
	const money = $derived<SeriesInput[]>(metrics.MONEY);
	const items = $derived(metrics.BOXES_DELIVERED);
	const reputation = $derived(metrics.REPUTATION);
	const latestCash = $derived(latestSeriesMax(money));
	const latestItems = $derived(
		items.reduce((sum, h) => sum + (h.points[h.points.length - 1]?.value ?? 0), 0)
	);
	const fleetSize = $derived<SeriesInput[]>(fleetTotal(fleet));
	const latestFleet = $derived(latestSeriesMax(fleetSize));
	const fleetClasses = $derived(fleetByClass(fleet));
	const latestFleetClasses = $derived(latestSeriesMax(fleetClasses.flatMap((c) => c.series)));

	function message(e: unknown): string {
		return e instanceof ApiError ? `${e.message} (${e.code})` : String(e);
	}

	async function loadSeries() {
		const ids = selected.slice();
		if (ids.length === 0) {
			metrics = emptyMetrics();
			durations = [];
			fleet = [];
			chartError = null;
			chartLoading = false;
			return;
		}
		const seq = ++requestSeq;
		chartLoading = true;
		chartError = null;
		const cap = tickCap === null ? undefined : Math.min(tickCap, selectedMaxTick(ids));
		try {
			const [rows, timings, fleetRows] = await Promise.all([
				api.metricsHistory(ids, { maxPoints: 500, toTick: cap }),
				api.tickDurations(ids, { maxPoints: 500, toTick: cap }),
				api.fleetHistory(ids, { maxPoints: 500, toTick: cap })
			]);
			if (seq !== requestSeq) return;
			metrics = rows;
			durations = timings;
			fleet = fleetRows;
		} catch (e) {
			if (seq !== requestSeq) return;
			metrics = emptyMetrics();
			durations = [];
			fleet = [];
			chartError = message(e);
		} finally {
			if (seq === requestSeq) chartLoading = false;
		}
	}

	async function loadSaves() {
		loading = true;
		failed = false;
		error = null;
		try {
			saves = await api.sessions();
			const available = new Set(saves.map((s) => s.id));
			selected = selectionFromParam(page.url.searchParams.get(SELECTION_PARAM)).filter((id) =>
				available.has(id)
			);
			await loadSeries();
		} catch (e) {
			failed = true;
			error = message(e);
		} finally {
			loading = false;
		}
	}

	function toggle(id: string) {
		if (selected.includes(id)) {
			selected = selected.filter((s) => s !== id);
		} else if (selected.length < MAX_SELECTED) {
			selected = [...selected, id];
		}
		if (tickCap !== null) tickCap = Math.min(tickCap, selectedMaxTick(selected));
		syncSelectionURL();
		void loadSeries();
	}

	/** Keep the URL the source of truth so a reload restores the same overlay. */
	function syncSelectionURL() {
		const params = new URLSearchParams(page.url.searchParams);
		if (selected.length === 0) params.delete(SELECTION_PARAM);
		else params.set(SELECTION_PARAM, selected.join(','));
		const search = params.toString();
		void goto(`${page.url.pathname}${search ? `?${search}` : ''}`, {
			replaceState: true,
			keepFocus: true,
			noScroll: true
		});
	}

	/** Clamp a typed or dragged tick to the selection's range. */
	function setCap(value: number) {
		if (!Number.isFinite(value)) return;
		tickCap = Math.max(0, Math.min(Math.trunc(value), maxTick));
	}

	function resetCap() {
		tickCap = null;
		void loadSeries();
	}

	onMount(() => {
		void loadSaves();
	});
</script>

<svelte:head>
	<title>{pageTitle('Analytics')}</title>
</svelte:head>

<div class="db-container py-8">
	<header class="mb-6 flex flex-wrap items-end justify-between gap-4">
		<div>
			<p class="db-kicker">Delivery</p>
			<h1 class="text-3xl font-bold tracking-tight">Analytics by tick</h1>
			<p class="mt-1 max-w-2xl text-sm text-muted">
				Compare cash, boxes delivered, reputation, orders and spend on the same game clock.
				Tick 0 is each session’s start, so sessions played at different times line up.
			</p>
		</div>
	</header>

	{#if error}
		<p
			class="mb-4 rounded-lg border border-[var(--db-danger)]/40 bg-[var(--db-danger)]/10 px-4 py-3 text-sm text-[var(--db-danger)]"
			role="alert"
		>
			{error}
		</p>
	{/if}

	{#if loading}
		<div class="grid gap-4 lg:grid-cols-[minmax(0,20rem)_minmax(0,1fr)]">
			<Skeleton label="Loading saves…" />
			<Skeleton label="Loading analytics…" />
		</div>
	{:else if failed}
		<EmptyState title="Could not load analytics" description="Try loading the saves again.">
			<Button variant="secondary" onclick={loadSaves}>Retry</Button>
		</EmptyState>
	{:else if saves.length === 0}
		<EmptyState
			title="No saved cities yet"
			description="Start a city and drive a delivery. Its history appears here after it saves."
		>
			<Button href="/delivery">Start a city</Button>
		</EmptyState>
	{:else}
		<div class="grid items-start gap-6 lg:grid-cols-[minmax(0,20rem)_minmax(0,1fr)]">
			<section class="db-panel p-4" aria-labelledby="analytics-sessions">
				<div class="mb-2 flex items-baseline justify-between gap-2">
					<h2 id="analytics-sessions" class="text-sm font-bold">Sessions</h2>
					<span class="text-xs text-faint">{selected.length}/{MAX_SELECTED}</span>
				</div>
				<p class="mb-3 text-xs text-muted">
					Pick up to {MAX_SELECTED}. Each chart spans every selected session from tick 0 to
					its latest saved tick, or to the max-tick slider.
				</p>
				<ul class="max-h-96 divide-y divide-edge overflow-y-auto">
					{#each saves as s (s.id)}
						{@const checked = selected.includes(s.id)}
						<li>
							<label
								class="flex min-h-11 cursor-pointer items-center gap-3 px-1 py-2 hover:bg-surface-muted"
							>
								<input
									type="checkbox"
									class="h-4 w-4 shrink-0 accent-[var(--db-accent)]"
									{checked}
									disabled={!checked && selected.length >= MAX_SELECTED}
									onchange={() => toggle(s.id)}
								/>
								<span class="min-w-0 flex-1">
									<span class="block truncate text-sm">{labels[s.id]}</span>
									<span class="block truncate text-xs text-faint">
										tick {s.tick.toLocaleString('en-US')} · {formatMoney(s.money)}
										{#if s.loaded}· live{/if}
									</span>
									<span class="block truncate text-xs text-faint" title={absoluteTime(s.createdAt)}>
										created {relativeTime(s.createdAt)}
									</span>
								</span>
							</label>
						</li>
					{/each}
				</ul>
			</section>

			<div class="grid min-w-0 gap-6">
				{#if selected.length > 0}
					<div class="db-panel flex flex-wrap items-center gap-x-4 gap-y-2 p-4">
					<label for="tick-cap" class="text-sm font-bold">Max tick</label>
					<div class="flex min-w-48 flex-1 items-center gap-2 text-xs text-muted">
						<input
							id="tick-cap"
							type="range"
							class="w-full accent-[var(--db-accent)]"
							min="0"
							max={Math.max(maxTick, 1)}
							step="1"
							value={capValue}
							disabled={maxTick === 0}
							oninput={(e) => setCap(e.currentTarget.valueAsNumber)}
							onchange={() => void loadSeries()}
							aria-valuetext={`tick ${capValue} of ${maxTick}`}
						/>
					</div>
					<input
						type="number"
						class="w-28 rounded-lg border border-edge-strong bg-surface px-3 py-2 text-sm tabular-nums"
						min="0"
						max={maxTick}
						value={capValue}
						disabled={maxTick === 0}
						aria-label="Max tick value"
						onchange={(e) => {
							setCap(e.currentTarget.valueAsNumber);
							void loadSeries();
						}}
					/>
					<Button variant="quiet" onclick={resetCap} disabled={tickCap === null}>
						Show all
					</Button>
					<p class="w-full text-xs text-muted">
						Showing ticks 0–{capValue.toLocaleString('en-US')} of {maxTick.toLocaleString('en-US')}.
						Drag to zoom into early ticks; the number box takes an exact value.
						{#if tickCap === null}Full saved history.{/if}
					</p>
					</div>
				{/if}

				{#if chartError}
					<p
						class="rounded-lg border border-[var(--db-danger)]/40 bg-[var(--db-danger)]/10 px-4 py-3 text-sm text-[var(--db-danger)]"
						role="alert"
					>
						{chartError}
					</p>
				{:else if selected.length === 0}
					<EmptyState
						title="Select a session"
						description="Pick at least one session to draw its history."
					/>
				{:else if chartLoading && money.length === 0 && items.length === 0 && reputation.length === 0 && metricsEmpty}
					<Skeleton label="Loading analytics…" />
				{:else if metricsEmpty}
					<EmptyState
						title="No saved history in this window"
						description="Charts appear after a session autosaves. A city that has never saved has no projection yet."
					/>
				{:else}
					<section class="db-panel min-w-0 p-4 sm:p-6" aria-labelledby="chart-money">
						<div class="mb-3">
							<h2 id="chart-money" class="text-sm font-bold">Cash by tick</h2>
							<p class="mt-0.5 text-xs text-muted">
								Every movement of the balance. Sessions: {money.length} · latest cash in
								view: {formatMoney(latestCash)}.
							</p>
						</div>
						<SeriesChart series={money} {labels} formatValue={formatMoney} ariaLabel="Cash by tick" />
					</section>

					<section class="db-panel min-w-0 p-4 sm:p-6" aria-labelledby="chart-items">
						<div class="mb-3">
							<h2 id="chart-items" class="text-sm font-bold">Items delivered by tick</h2>
							<p class="mt-0.5 text-xs text-muted">
								Cumulative boxes from done orders; expired and open orders do not count.
								Boxes in view: {formatCount(latestItems)}.
							</p>
						</div>
						<SeriesChart
							series={items}
							{labels}
							formatValue={formatCount}
							ariaLabel="Items delivered by tick"
						/>
					</section>

					<section class="db-panel min-w-0 p-4 sm:p-6" aria-labelledby="chart-reputation">
						<div class="mb-3">
							<h2 id="chart-reputation" class="text-sm font-bold">Reputation by tick</h2>
							<p class="mt-0.5 text-xs text-muted">
								Recorded standing, scaled 0–5. Sessions saved before the reputation ledger
								existed start at their current recorded value.
							</p>
						</div>
						<SeriesChart
							series={reputation}
							{labels}
							formatValue={formatReputation}
							ariaLabel="Reputation by tick"
						/>
					</section>

					<section class="db-panel min-w-0 p-4 sm:p-6" aria-labelledby="chart-fleet">
						<div class="mb-3">
							<h2 id="chart-fleet" class="text-sm font-bold">Fleet size by tick</h2>
							<p class="mt-0.5 text-xs text-muted">
								Vehicles owned at each tick, read from the per-tick census the clock records.
								A purchase or a resale moves this line; the cash ledger alone cannot say how
								many cars a city had. Largest fleet in view: {formatCount(latestFleet)}.
							</p>
						</div>
						<SeriesChart
							series={fleetSize}
							{labels}
							formatValue={formatCount}
							ariaLabel="Fleet size by tick"
						/>
					</section>

					<section aria-labelledby="charts-fleet-classes">
						<h2 id="charts-fleet-classes" class="text-lg font-bold">Vehicles by type</h2>
						<p class="mb-4 mt-1 text-sm text-muted">
							One chart per vehicle class that a selected city ever owned. A class a city never
							bought has no line for it; counts are per-tick levels, not running totals.
							Largest count in view: {formatCount(latestFleetClasses)}.
						</p>
						{#if fleetClasses.length === 0}
							<p class="py-6 text-center text-sm text-muted">
								No vehicle-class census recorded for these sessions yet.
							</p>
						{:else}
							<div class="grid gap-6 xl:grid-cols-2">
								{#each fleetClasses as entry (entry.carClass)}
									<section
										class="db-panel min-w-0 p-4 sm:p-5"
										aria-labelledby={`chart-fleet-${entry.carClass}`}
									>
										<div class="mb-3">
											<h3 id={`chart-fleet-${entry.carClass}`} class="text-sm font-bold">
												{entry.label} by tick
											</h3>
											<p class="mt-0.5 text-xs text-muted">
												{entry.label} count at each tick. Latest in view:
												{formatCount(latestSeriesMax(entry.series))}.
											</p>
										</div>
										<SeriesChart
											series={entry.series}
											{labels}
											formatValue={formatCount}
											ariaLabel={`${entry.label} count by tick`}
										/>
									</section>
								{/each}
							</div>
						{/if}
					</section>

					<section class="db-panel min-w-0 p-4 sm:p-6" aria-labelledby="chart-duration">
						<div class="mb-3">
							<h2 id="chart-duration" class="text-sm font-bold">Time to reach tick</h2>
							<p class="mt-0.5 text-xs text-muted">
								Wall-clock seconds from each session's first tick, sampled at the recorded
								ticks. Read it as “how long this city took to get to tick N”. Pauses between
								ticks count, so a flat stretch means the clock was stopped; the max-tick
								slider zooms in for exact early ticks.
							</p>
						</div>
						{#if durations.length > 0}
							<SeriesChart
								series={durations}
								{labels}
								formatValue={formatDuration}
								ariaLabel="Time to reach tick"
							/>
						{:else}
							<p class="py-8 text-center text-sm text-muted">
								No per-tick timing recorded for these sessions.
							</p>
						{/if}
					</section>

					<section aria-labelledby="charts-orders">
						<h2 id="charts-orders" class="text-lg font-bold">Orders by tick</h2>
						<p class="mb-4 mt-1 text-sm text-muted">
							Cumulative counts from the indexed order history, plus per-tick levels
							from the order gauges. Expired and open orders never count as deliveries.
						</p>
						<div class="grid gap-6 xl:grid-cols-2">
							{#each ORDER_CHARTS as chart (chart.metric)}
								{@const series = metrics[chart.metric] ?? []}
								<section
									class="db-panel min-w-0 p-4 sm:p-5"
									aria-labelledby={`chart-${chart.id}`}
								>
									<div class="mb-3">
										<h3 id={`chart-${chart.id}`} class="text-sm font-bold">{chart.title}</h3>
										<p class="mt-0.5 text-xs text-muted">
											{chart.description} Latest in view:
											{formatMetric(chart, latestSeriesValue(chart, series))}.
										</p>
									</div>
									<SeriesChart
										{series}
										{labels}
										formatValue={(value) => formatMetric(chart, value)}
										ariaLabel={chart.title}
									/>
								</section>
							{/each}
						</div>
					</section>

					<section aria-labelledby="charts-money-flow">
						<h2 id="charts-money-flow" class="text-lg font-bold">Money flow by tick</h2>
						<p class="mb-4 mt-1 text-sm text-muted">
							Cumulative cash movement by category. Spend is plotted as a positive
							magnitude so income and costs share one scale.
						</p>
						<div class="grid gap-6 xl:grid-cols-2">
							{#each MONEY_CHARTS as chart (chart.metric)}
								{@const series = metrics[chart.metric] ?? []}
								<section
									class="db-panel min-w-0 p-4 sm:p-5"
									aria-labelledby={`chart-${chart.id}`}
								>
									<div class="mb-3">
										<h3 id={`chart-${chart.id}`} class="text-sm font-bold">{chart.title}</h3>
										<p class="mt-0.5 text-xs text-muted">
											{chart.description} Latest in view:
											{formatMetric(chart, latestSeriesValue(chart, series))}.
										</p>
									</div>
									<SeriesChart
										{series}
										{labels}
										formatValue={(value) => formatMetric(chart, value)}
										ariaLabel={chart.title}
									/>
								</section>
							{/each}
						</div>
					</section>

					<section aria-labelledby="charts-operating">
						<h2 id="charts-operating" class="text-lg font-bold">Operating costs by tick</h2>
						<p class="mb-4 mt-1 text-sm text-muted">
							What running the fleet costs, split into its parts. These are slices of
							operating spend, not extra money: wages and maintenance bill every day, rent
							monthly. Spend is plotted as a positive magnitude.
						</p>
						<div class="grid gap-6 xl:grid-cols-2">
							{#each OPERATING_CHARTS as chart (chart.metric)}
								{@const series = metrics[chart.metric] ?? []}
								<section
									class="db-panel min-w-0 p-4 sm:p-5"
									aria-labelledby={`chart-${chart.id}`}
								>
									<div class="mb-3">
										<h3 id={`chart-${chart.id}`} class="text-sm font-bold">{chart.title}</h3>
										<p class="mt-0.5 text-xs text-muted">
											{chart.description} Latest in view:
											{formatMetric(chart, latestSeriesValue(chart, series))}.
										</p>
									</div>
									<SeriesChart
										{series}
										{labels}
										formatValue={(value) => formatMetric(chart, value)}
										ariaLabel={chart.title}
									/>
								</section>
							{/each}
						</div>
					</section>
				{/if}
			</div>
		</div>
	{/if}
</div>

{#if !loading && saves.length > 0}
	<p class="db-container pb-8 text-xs text-faint">
		Charts read the indexed delivery projection, not live sessions. History can lag a running
		session by one autosave interval; deleting a session deletes its projection.
	</p>
{/if}
