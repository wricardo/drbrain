<script lang="ts">
	import PageHeader from '@drbrain/ui/components/PageHeader.svelte';
	import { getContextClient, gql } from '@urql/svelte';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ANALYTICS_SESSIONS_QUERY, PROGRESS_QUERY } from '$lib/tesla/queries';
	import {
		emptyProgress,
		formatProgressValue,
		latestMove,
		latestValue,
		MAX_PROGRESS_SESSIONS,
		progressLabel,
		PROGRESS_CHARTS,
		toSeriesInput,
		type ProgressMetric,
		type ProgressSeries,
	} from '$lib/tesla/progress';
	import { describeError } from '@drbrain/ui/errors';
	import Button from '@drbrain/ui/components/Button.svelte';
	import EmptyState from '@drbrain/ui/components/EmptyState.svelte';
	import SeriesChart from '@drbrain/ui/components/SeriesChart.svelte';
	import Skeleton from '@drbrain/ui/components/Skeleton.svelte';
	import { relativeTime } from '@drbrain/ui/time';

	interface PickRow {
		id: string;
		displayName: string | null;
		mapName: string;
		lastActionAt: string;
		moves: number;
		resets: number;
		parks: number;
	}

	/** One row of the analytics picker, as the sessions query returns it. */
	interface SessionRow {
		id: string;
		displayName: string | null;
		mapName: string;
		lastActionAt: string;
		gameState: { totalMoves: number; resetCount: number; score: number };
	}

	const SELECTION_PARAM = 'sessions';
	const MAP_PARAM = 'map';
	const client = getContextClient();

	let saves = $state<PickRow[]>([]);
	let loading = $state(true);
	let failed = $state<string | null>(null);
	let selected = $state<string[]>([]);
	/** Map shown in the picker; empty means every map, grouped. */
	let mapFilter = $state('');
	let metrics = $state<Record<ProgressMetric, ProgressSeries[]>>(emptyProgress());
	let chartLoading = $state(false);
	let chartError = $state<string | null>(null);
	let tickCap = $state<number | null>(null);
	let requestSeq = 0;

	const labels = $derived(Object.fromEntries(saves.map((s) => [s.id, progressLabel(s)])));
	const mapNames = $derived([...new Set(saves.map((s) => s.mapName))].sort((a, b) => a.localeCompare(b)));
	const groups = $derived.by(() => {
		const byMap = new Map<string, PickRow[]>();
		for (const s of saves) {
			if (mapFilter && s.mapName !== mapFilter) continue;
			const rows = byMap.get(s.mapName);
			if (rows) rows.push(s);
			else byMap.set(s.mapName, [s]);
		}
		return [...byMap.entries()]
			.map(([mapName, rows]) => ({ mapName, rows }))
			.sort((a, b) => a.mapName.localeCompare(b.mapName));
	});
	const maxMove = $derived(selectedMaxMove(selected));
	const capValue = $derived(tickCap === null ? maxMove : Math.min(tickCap, maxMove));

	/** The map a session plays; the picker and the URL group by this. */
	function mapOf(id: string): string {
		return saves.find((s) => s.id === id)?.mapName ?? '';
	}

	/** Newest recorded move among the selection, from the picker rows. */
	function selectedMaxMove(ids: string[]): number {
		let max = 0;
		for (const s of saves) {
			if (ids.includes(s.id) && s.moves > max) max = s.moves;
		}
		return max;
	}

	/**
	 * Parse `?sessions=a,b,c` into ids: trimmed, de-duplicated, capped at the
	 * overlay limit. The URL is the only source of the initial selection, so a
	 * shared link reproduces the same comparison.
	 */
	function selectionFromParam(raw: string | null): string[] {
		const out: string[] = [];
		if (!raw) return out;
		for (const part of raw.split(',')) {
			const id = part.trim();
			if (id && !out.includes(id) && out.length < MAX_PROGRESS_SESSIONS) out.push(id);
		}
		return out;
	}

	async function loadSeries() {
		const ids = selected.slice();
		if (ids.length === 0) {
			metrics = emptyProgress();
			chartError = null;
			chartLoading = false;
			return;
		}
		const seq = ++requestSeq;
		chartLoading = true;
		chartError = null;
		const toMove = tickCap === null ? null : Math.min(tickCap, selectedMaxMove(ids));
		const result = await client
			.query(
				gql(PROGRESS_QUERY),
				{
					ids,
					fromMove: null,
					toMove: toMove && toMove > 0 ? toMove : null,
					maxPoints: 500,
				},
				{ requestPolicy: 'network-only' },
			)
			.toPromise();
		if (seq !== requestSeq) return;
		if (result.error) {
			chartError = describeError([result.error])?.message ?? result.error.message;
			metrics = emptyProgress();
		} else {
			metrics = {
				TOTAL_MOVES: result.data?.totalMoves ?? [],
				RESETS: result.data?.resets ?? [],
				PARKS_SINCE_RESET: result.data?.parksSinceReset ?? [],
				MOVES_SINCE_RESET: result.data?.movesSinceReset ?? [],
			};
		}
		chartLoading = false;
	}

	async function loadSaves() {
		loading = true;
		failed = null;
		const result = await client.query(gql(ANALYTICS_SESSIONS_QUERY), {}, { requestPolicy: 'network-only' }).toPromise();
		if (result.error) {
			failed = describeError([result.error])?.message ?? result.error.message;
			loading = false;
			return;
		}
		const rows: PickRow[] = (result.data?.sessions?.sessions ?? []).map((s: SessionRow) => ({
			id: s.id,
			displayName: s.displayName ?? null,
			mapName: s.mapName,
			lastActionAt: s.lastActionAt,
			moves: s.gameState.totalMoves,
			resets: s.gameState.resetCount,
			parks: s.gameState.score,
		}));
		saves = rows;
		const available = new Set(rows.map((s) => s.id));
		const byId = new Map(rows.map((s) => [s.id, s]));
		const maps = new Set(rows.map((s) => s.mapName));
		const requestedMap = page.url.searchParams.get(MAP_PARAM)?.trim() ?? '';
		mapFilter = requestedMap && maps.has(requestedMap) ? requestedMap : '';
		selected = selectionFromParam(page.url.searchParams.get(SELECTION_PARAM)).filter((id) => available.has(id));
		// Overlays compare one map at a time: a bare ?sessions= link opens on the
		// map its first session plays, and the selection stays within that map.
		if (!mapFilter && selected.length > 0) mapFilter = byId.get(selected[0])?.mapName ?? '';
		if (mapFilter) selected = selected.filter((id) => byId.get(id)?.mapName === mapFilter);
		loading = false;
		await loadSeries();
	}

	/** Keep the URL the source of truth so a reload restores the comparison. */
	function syncSelectionURL() {
		const params = new URLSearchParams(page.url.searchParams);
		if (mapFilter) params.set(MAP_PARAM, mapFilter);
		else params.delete(MAP_PARAM);
		if (selected.length === 0) params.delete(SELECTION_PARAM);
		else params.set(SELECTION_PARAM, selected.join(','));
		const search = params.toString();
		void goto(`${page.url.pathname}${search ? `?${search}` : ''}`, {
			replaceState: true,
			keepFocus: true,
			noScroll: true,
		});
	}

	/** Filters the picker to one map and drops comparisons from other maps. */
	function chooseMap(name: string) {
		mapFilter = name;
		if (name) selected = selected.filter((id) => mapOf(id) === name);
		syncSelectionURL();
		void loadSeries();
	}

	function toggle(id: string) {
		if (selected.includes(id)) {
			selected = selected.filter((s) => s !== id);
		} else if (selected.length >= MAX_PROGRESS_SESSIONS) {
			return;
		} else if (selected.length > 0 && mapOf(selected[0]) !== mapOf(id)) {
			// A comparison is per-map: a click on another map starts a new one.
			selected = [id];
			mapFilter = mapOf(id);
		} else {
			selected = [...selected, id];
		}
		if (tickCap !== null) tickCap = Math.min(tickCap, selectedMaxMove(selected));
		syncSelectionURL();
		void loadSeries();
	}

	function setCap(value: number) {
		if (!Number.isFinite(value)) return;
		tickCap = Math.max(0, Math.min(Math.trunc(value), maxMove));
	}

	const chartOf = $derived(
		Object.fromEntries(PROGRESS_CHARTS.map((c) => [c.metric, toSeriesInput(metrics[c.metric])])) as Record<
			ProgressMetric,
			ReturnType<typeof toSeriesInput>
		>,
	);
	const chartsEmpty = $derived(
		Object.values(metrics).every((rows) => rows.length === 0 || rows.every((r) => r.points.length === 0)),
	);
	const anySelected = $derived(selected.length > 0);

	onMount(() => {
		void loadSaves();
	});
</script>

<svelte:head>
	<title>Progress · Tesla Road Trip · drbrain</title>
</svelte:head>

<div class="db-container py-8">
	<div class="mb-6">
		<PageHeader
			title="Progress"
			description="Tesla has no clock, so the move count is the timeline. Each chart reads the per-move log recorded during the run; a reset shows as the attempt counters dropping back to zero."
		/>
	</div>

	{#if failed}
		<div
			class="rounded-lg border border-[var(--db-danger)]/40 bg-[var(--db-danger)]/10 px-4 py-3 text-sm text-[var(--db-danger)]"
			role="alert"
		>
			{failed}
			<button type="button" class="ml-2 underline" onclick={() => void loadSaves()}>Retry</button>
		</div>
	{:else if loading}
		<Skeleton label="Loading sessions…" />
	{:else}
		<div class="grid items-start gap-6 lg:grid-cols-[minmax(0,20rem)_minmax(0,1fr)]">
			<section
				class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-4"
				aria-labelledby="progress-sessions"
			>
				<div class="mb-2 flex items-baseline justify-between gap-2">
					<h2 id="progress-sessions" class="text-lg font-semibold text-[var(--db-ink)]">Sessions</h2>
					<span class="text-xs text-[var(--db-muted)]">{selected.length}/{MAX_PROGRESS_SESSIONS}</span>
				</div>
				<p class="mb-3 text-xs text-[var(--db-muted)]">
					Sessions are grouped by map and one comparison covers a single map. Pick up to {MAX_PROGRESS_SESSIONS};
					every chart spans each session from move 0 to its latest recorded move, or to the max-move slider.
				</p>
				{#if saves.length === 0}
					<EmptyState title="No sessions yet" description="Start a session and make a move; its progress appears here.">
						<Button href="/tesla">Start a session</Button>
					</EmptyState>
				{:else}
					<label for="progress-map" class="mb-1 block text-xs font-semibold text-[var(--db-ink)]">Map</label>
					<select
						id="progress-map"
						class="db-input mb-4 w-full"
						bind:value={mapFilter}
						onchange={(e) => chooseMap(e.currentTarget.value)}
					>
						<option value="">All maps</option>
						{#each mapNames as name (name)}
							<option value={name}>{name}</option>
						{/each}
					</select>
					<div class="max-h-96 space-y-4 overflow-y-auto pr-1">
						{#each groups as group, i (group.mapName)}
							<section aria-labelledby={`progress-map-${i}`}>
								<h3
									id={`progress-map-${i}`}
									class="flex items-baseline justify-between gap-2 border-b border-[var(--db-line)] px-1 pb-1 text-sm font-semibold text-[var(--db-ink)]"
								>
									<span class="min-w-0 truncate">{group.mapName}</span>
									<span class="shrink-0 text-xs font-normal text-[var(--db-muted)]">
										{group.rows.length} session{group.rows.length === 1 ? '' : 's'}
									</span>
								</h3>
								<ul class="divide-y divide-[var(--db-line)]">
									{#each group.rows as s (s.id)}
										{@const checked = selected.includes(s.id)}
										<li>
											<label class="flex min-h-11 cursor-pointer items-center gap-3 px-1 py-2 hover:bg-[var(--db-page)]">
												<input
													type="checkbox"
													class="h-4 w-4 shrink-0 accent-[var(--db-accent)]"
													{checked}
													disabled={!checked && selected.length >= MAX_PROGRESS_SESSIONS}
													onchange={() => toggle(s.id)}
												/>
												<span class="min-w-0 flex-1">
													<span class="block truncate text-sm text-[var(--db-ink)]">{labels[s.id]}</span>
													<span class="block truncate text-xs text-[var(--db-muted)]">
														{s.moves.toLocaleString('en-US')} move{s.moves === 1 ? '' : 's'} · {s.parks} park{s.parks === 1
															? ''
															: 's'} · {s.resets}
														reset{s.resets === 1 ? '' : 's'}
													</span>
													<span class="block truncate text-xs text-[var(--db-muted)]">
														updated {relativeTime(s.lastActionAt)}
													</span>
												</span>
											</label>
										</li>
									{/each}
								</ul>
							</section>
						{/each}
					</div>
				{/if}
			</section>

			<div class="grid min-w-0 gap-6">
				{#if anySelected}
					<div
						class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-4 flex flex-wrap items-center gap-x-4 gap-y-2"
					>
						<label for="progress-cap" class="text-sm font-semibold text-[var(--db-ink)]">Max move</label>
						<input
							id="progress-cap"
							type="range"
							class="min-w-48 flex-1 accent-[var(--db-accent)]"
							min="0"
							max={Math.max(maxMove, 1)}
							step="1"
							value={capValue}
							disabled={maxMove === 0}
							oninput={(e) => setCap(e.currentTarget.valueAsNumber)}
							onchange={() => void loadSeries()}
							aria-valuetext={`move ${capValue} of ${maxMove}`}
						/>
						<Button
							variant="quiet"
							disabled={tickCap === null}
							onclick={() => {
								tickCap = null;
								void loadSeries();
							}}>Show all</Button
						>
					</div>
				{/if}

				{#if chartError}
					<div
						class="rounded-lg border border-[var(--db-danger)]/40 bg-[var(--db-danger)]/10 px-4 py-3 text-sm text-[var(--db-danger)]"
						role="alert"
					>
						{chartError}
					</div>
				{:else if !anySelected}
					<EmptyState title="Select a session" description="Pick at least one session to draw its progress." />
				{:else if chartLoading && chartsEmpty}
					<Skeleton label="Loading progress…" />
				{:else if chartsEmpty}
					<EmptyState
						title="No recorded moves in this window"
						description="Progress is logged from the first move; a session that has never moved has nothing to draw."
					/>
				{:else}
					<div class="grid gap-6 xl:grid-cols-3">
						{#each PROGRESS_CHARTS as chart (chart.metric)}
							<section
								class="min-w-0 bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-4"
								aria-labelledby={`chart-${chart.id}`}
							>
								<h2 id={`chart-${chart.id}`} class="text-lg font-semibold text-[var(--db-ink)]">
									{chart.title}
								</h2>
								<p class="mt-0.5 mb-2 text-xs text-[var(--db-muted)]">
									{chart.description} Highest in view:
									{formatProgressValue(latestValue(metrics[chart.metric]))}.
								</p>
								<SeriesChart
									series={chartOf[chart.metric]}
									{labels}
									formatValue={formatProgressValue}
									ariaLabel={chart.title}
								/>
							</section>
						{/each}
					</div>
					<p class="text-xs text-[var(--db-muted)]">
						Every attempted move is logged — a blocked direction counts, and resetting keeps the move numbering going,
						so a restart is visible as a drop in the per-attempt charts.
					</p>
				{/if}
			</div>
		</div>
	{/if}
</div>
