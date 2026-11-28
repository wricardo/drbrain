<script lang="ts">
	import { getContextClient, gql } from '@urql/svelte';
	import { onMount } from 'svelte';
	import { PROGRESS_QUERY } from '$lib/tesla/queries';
	import {
		emptyProgress,
		formatProgressValue,
		latestMove,
		latestValue,
		PROGRESS_CHARTS,
		toSeriesInput,
		type ProgressMetric,
		type ProgressSeries
	} from '$lib/tesla/progress';
	import { describeError } from '@drbrain/ui/errors';
	import SeriesChart from '@drbrain/ui/components/SeriesChart.svelte';

	/**
	 * The session's own progress, for the play screen: the stored counters over
	 * the run's move axis, rendered at dashboard size under the board. The
	 * server samples the per-move log, which the mutation path writes as the run
	 * happens, so this reads back exactly what the player did — refetch it on
	 * demand rather than on every frame.
	 */
	interface Props {
		sessionId: string;
		/** Live move count; the panel refetches every REFETCH_MOVES of them. */
		moves?: number;
		/** Live reset count; a reset always refetches, since it zeroes a chart. */
		resets?: number;
	}

	/** How many moves may pass between refetches of the sampled log. */
	const REFETCH_MOVES = 25;

	let { sessionId, moves = 0, resets = 0 }: Props = $props();

	const client = getContextClient();

	/**
	 * A change here means "read the log again": every REFETCH_MOVES moves, and
	 * immediately after a reset, which drops two of the three charts to zero.
	 */
	const version = $derived(Math.floor(moves / REFETCH_MOVES) * 1_000_000 + resets);

	/** Move cap the player can drag to; null means the newest recorded move. */
	let cap = $state<number | null>(null);
	/** Bumped by an explicit refetch (slider release, retry, "show all"). */
	let manual = $state(0);
	let metrics = $state<Record<ProgressMetric, ProgressSeries[]>>(emptyProgress());
	let loading = $state(true);
	let error = $state<string | null>(null);
	let loadedSession = $state('');
	let loadedStamp = $state('');

	const stamp = $derived(`${version}:${manual}`);

	async function open(id: string, at: string, toMove: number | null) {
		loadedSession = id;
		loadedStamp = at;
		loading = true;
		error = null;
		const result = await client
			.query(
				gql(PROGRESS_QUERY),
				{ ids: [id], fromMove: null, toMove: toMove && toMove > 0 ? toMove : null, maxPoints: 300 },
				{ requestPolicy: 'network-only' }
			)
			.toPromise();
		if (loadedSession !== id || loadedStamp !== at) return;
		if (result.error) {
			error = describeError([result.error])?.message ?? result.error.message;
			metrics = emptyProgress();
		} else {
			metrics = {
				TOTAL_MOVES: result.data?.totalMoves ?? [],
				RESETS: result.data?.resets ?? [],
				PARKS_SINCE_RESET: result.data?.parksSinceReset ?? [],
				MOVES_SINCE_RESET: result.data?.movesSinceReset ?? []
			};
		}
		loading = false;
	}

	/** Re-read the log in the current window. */
	function reload() {
		manual += 1;
	}

	onMount(() => {
		if (sessionId) void open(sessionId, stamp, null);
	});

	// A new session starts at its own full history; a refresh (more moves, a
	// reset, an explicit reload) keeps the window the player chose.
	$effect(() => {
		if (!sessionId) return;
		const changed = sessionId !== loadedSession;
		if (changed) cap = null;
		if (!changed && stamp === loadedStamp) return;
		void open(sessionId, stamp, changed ? null : cap);
	});

	const all = $derived([
		...metrics.TOTAL_MOVES,
		...metrics.MOVES_SINCE_RESET,
		...metrics.PARKS_SINCE_RESET,
		...metrics.RESETS
	]);
	const maxMove = $derived(Math.max(latestMove(metrics.MOVES_SINCE_RESET), latestMove(metrics.RESETS)));
	const capValue = $derived(cap === null ? maxMove : Math.max(0, Math.min(cap, maxMove)));
	const hasData = $derived(all.some((s) => s.points.length > 0));
</script>

{#if error}
	<p
		class="rounded-lg border border-[var(--db-danger)]/40 bg-[var(--db-danger)]/10 px-3 py-2 text-xs text-[var(--db-danger)]"
		role="alert"
	>
		{error}
		<button type="button" class="ml-1 underline" onclick={reload}>Retry</button>
	</p>
{:else if loading && !hasData}
	<p class="py-6 text-center text-sm text-muted">Loading progress…</p>
{:else if !hasData}
	<p class="py-6 text-center text-sm text-muted">
		No recorded moves yet. Progress appears here after the first move.
	</p>
{:else}
	<div class="space-y-4">
		<div class="flex flex-wrap items-center gap-x-3 gap-y-2 border-b border-[var(--db-line)] pb-3">
			<label for="progress-cap-{sessionId}" class="text-xs font-semibold">Max move</label>
			<input
				id="progress-cap-{sessionId}"
				type="range"
				class="min-w-32 flex-1 accent-[var(--db-accent)]"
				min="0"
				max={Math.max(maxMove, 1)}
				step="1"
				value={capValue}
				disabled={maxMove === 0}
				oninput={(e) => (cap = e.currentTarget.valueAsNumber)}
				onchange={reload}
				aria-valuetext={`move ${capValue} of ${maxMove}`}
			/>
			<button
				type="button"
				class="text-xs underline text-[var(--db-muted)] disabled:opacity-50"
				disabled={cap === null}
				onclick={() => {
					cap = null;
					reload();
				}}>Show all</button
			>
			<p class="w-full text-xs text-[var(--db-muted)]">
				Moves 0–{capValue.toLocaleString('en-US')} of {maxMove.toLocaleString('en-US')}. Every attempted move
				counts, and a reset keeps the numbering going.
			</p>
		</div>

		<div class="grid gap-5 md:grid-cols-2">
			{#each PROGRESS_CHARTS as chart (chart.metric)}
				<div class="min-w-0">
					<h3 class="text-sm font-bold text-[var(--db-ink)]">{chart.title}</h3>
					<p class="mb-1 text-xs text-[var(--db-muted)]">
						{chart.description} Latest: {formatProgressValue(latestValue(metrics[chart.metric]))}.
					</p>
					<SeriesChart
						series={toSeriesInput(metrics[chart.metric])}
						labels={{ [sessionId]: 'This run' }}
						formatValue={formatProgressValue}
						ariaLabel={`${chart.title} by move`}
						height={300}
					/>
				</div>
			{/each}
		</div>
	</div>
{/if}
