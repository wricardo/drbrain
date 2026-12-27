<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { page } from '$app/state';
	import { api, ApiError, type ReplayInfo, type TickSnapshot } from '$lib/delivery/api';
	import { pageTitle } from '$lib/delivery/brand';
	import { formatDuration } from '$lib/delivery/analytics-format';
	import { formatCountdown } from '$lib/delivery/orders';
	import CityMap from '$lib/delivery/Map.svelte';
	import Panel from '$lib/delivery/Panel.svelte';
	import SessionAnalytics from '$lib/delivery/SessionAnalytics.svelte';
	import Button from '@drbrain/ui/components/Button.svelte';
	import EmptyState from '@drbrain/ui/components/EmptyState.svelte';
	import Skeleton from '@drbrain/ui/components/Skeleton.svelte';

	/** Ticks per request. The server caps `tickSnapshots` at 500. */
	const PAGE = 500;
	/** Frames kept in memory around the playhead; older pages are refetched on a seek. */
	const MAX_CACHE = 4000;
	/** Playback speed 1× in ticks per second. Delivery's shipped tick is 250 ms. */
	const BASE_TICKS_PER_SECOND = 4;
	const SPEEDS = [1, 2, 4, 8] as const;

	const id = $derived(page.params.id ?? '');

	let info = $state<ReplayInfo | null>(null);
	let error = $state<string | null>(null);
	let ready = $state(false);
	let loading = $state(true);

	// The frame cache is not reactive on its own: `frameTicks` is reassigned on
	// every merge so the derived lookups below see new frames.
	const frames = new Map<number, TickSnapshot>();
	let frameTicks = $state<number[]>([]);
	let loadedHigh = $state(0);

	let firstTick = $state(0);
	let lastTick = $state(0);
	let playhead = $state(0);
	let playing = $state(false);
	let speed = $state(2);
	let selectedCarId = $state<string | null>(null);
	let fetching = $state(false);
	let queuedFrom: number | null = null;
	let requestedFor = -1;

	const ticksPerSecond = $derived(BASE_TICKS_PER_SECOND * speed);
	const moveMs = $derived(Math.max(0, Math.round(1000 / ticksPerSecond)));

	const current = $derived.by(() => nearestFrame(playhead));
	/**
	 * The frame's orders projected onto what the map draws. A recorded order
	 * carries both sites as bare ids (TickOrder.kitchenId/customerId), while a
	 * live order carries the resolved sites; the map only needs the ids.
	 */
	const mapOrders = $derived((current?.orders ?? []).map((order) => ({ ...order, kitchen: { id: order.kitchenId }, customer: { id: order.customerId } })));
	const selectedCar = $derived(current?.cars.find((c) => c.id === selectedCarId) ?? null);
	const assignedCarIds = $derived.by(() => {
		const ids = new Set<string>();
		for (const order of current?.orders ?? []) {
			if ((order.state === 'ASSIGNED' || order.state === 'PICKED_UP') && order.assignedCar) ids.add(order.assignedCar);
		}
		return ids;
	});
	const title = $derived(info ? info.displayName || info.cityName : 'Replay');
	const progress = $derived(lastTick > firstTick ? playhead - firstTick : 0);
	const span = $derived(Math.max(1, lastTick - firstTick));

	/** The latest recorded frame at or before `tick`, or the first frame. */
	function nearestFrame(tick: number): TickSnapshot | null {
		const ticks = frameTicks;
		if (ticks.length === 0) return null;
		let lo = 0;
		let hi = ticks.length - 1;
		let best = -1;
		while (lo <= hi) {
			const mid = (lo + hi) >> 1;
			if (ticks[mid] <= tick) {
				best = mid;
				lo = mid + 1;
			} else {
				hi = mid - 1;
			}
		}
		return frames.get(ticks[best >= 0 ? best : 0]) ?? null;
	}

	function clampTick(value: number): number {
		return Math.max(firstTick, Math.min(lastTick, Math.round(value)));
	}

	function mergeFrames(rows: TickSnapshot[]) {
		if (rows.length === 0) return;
		for (const row of rows) frames.set(row.tick, row);
		loadedHigh = Math.max(loadedHigh, rows[rows.length - 1].tick);
		trimCache();
		frameTicks = [...frames.keys()].sort((a, b) => a - b);
	}

	function trimCache() {
		if (frames.size <= MAX_CACHE) return;
		const keepFrom = playhead - MAX_CACHE / 2;
		for (const tick of frames.keys()) {
			if (tick < keepFrom) frames.delete(tick);
		}
	}

	function requestPage(from: number) {
		if (!id || from < 1) return;
		if (lastTick > 0 && from > lastTick) return;
		if (fetching) {
			queuedFrom = queuedFrom === null ? from : Math.min(queuedFrom, from);
			return;
		}
		void runPage(from);
	}

	async function runPage(from: number) {
		fetching = true;
		try {
			const rows = await api.tickSnapshots(id, { fromTick: from, limit: PAGE });
			if (rows.length === 0) return;
			mergeFrames(rows);
			// A dropped frame leaves a hole; skip the playhead to the next
			// recorded tick instead of asking for the same page forever.
			if (!frames.has(playhead) && rows[0].tick > playhead) playhead = rows[0].tick;
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'Could not load the replay.';
		} finally {
			fetching = false;
			if (queuedFrom !== null) {
				const next = queuedFrom;
				queuedFrom = null;
				requestPage(next);
			}
		}
	}

	/** Keep a page ahead of the playhead while it runs. */
	function ensureLoaded() {
		if (!frames.has(playhead)) {
			if (requestedFor !== playhead) {
				requestedFor = playhead;
				requestPage(playhead);
			}
			return;
		}
		if (loadedHigh < lastTick && playhead > loadedHigh - 50) requestPage(loadedHigh + 1);
	}

	// --- clock ---------------------------------------------------------------

	let raf = 0;
	let lastTs = 0;
	let acc = 0;

	function loop(ts: number) {
		if (!playing) return;
		const per = 1000 / ticksPerSecond;
		const dt = Math.min(ts - lastTs, 250);
		lastTs = ts;
		acc += dt;
		while (acc >= per && playhead < lastTick) {
			acc -= per;
			playhead += 1;
		}
		if (playhead >= lastTick) {
			playhead = lastTick;
			playing = false;
			return;
		}
		ensureLoaded();
		raf = requestAnimationFrame(loop);
	}

	function play() {
		if (playing || !ready) return;
		if (playhead >= lastTick) playhead = firstTick;
		playing = true;
		lastTs = performance.now();
		acc = 0;
		raf = requestAnimationFrame(loop);
	}

	function pause() {
		playing = false;
		cancelAnimationFrame(raf);
	}

	function toggle() {
		if (playing) pause();
		else play();
	}

	function step(delta: number) {
		pause();
		playhead = clampTick(playhead + delta);
		ensureLoaded();
	}

	function seek(value: number) {
		pause();
		playhead = clampTick(value);
		ensureLoaded();
	}

	function onKey(event: KeyboardEvent) {
		const target = event.target as HTMLElement | null;
		const tag = target?.tagName;
		if (tag === 'INPUT' || tag === 'SELECT' || tag === 'TEXTAREA') return;
		if (event.key === ' ') {
			event.preventDefault();
			toggle();
		} else if (event.key === 'ArrowRight') {
			event.preventDefault();
			step(1);
		} else if (event.key === 'ArrowLeft') {
			event.preventDefault();
			step(-1);
		} else if (event.key === 'Home') {
			event.preventDefault();
			seek(firstTick);
		} else if (event.key === 'End') {
			event.preventDefault();
			seek(lastTick);
		}
	}

	// --- load ----------------------------------------------------------------

	async function init() {
		if (!id) {
			loading = false;
			return;
		}
		try {
			const meta = await api.replayInfo(id);
			info = meta;
			const head = await api.tickSnapshots(id, { limit: 1 });
			if (head.length === 0) {
				loading = false;
				return;
			}
			firstTick = head[0].tick;
			const tail = await api.tickSnapshots(id, {
				fromTick: Math.max(firstTick, meta.tick - PAGE + 1),
				limit: PAGE
			});
			lastTick = tail.length > 0 ? tail[tail.length - 1].tick : firstTick;
			mergeFrames(head);
			mergeFrames(tail);
			playhead = firstTick;
			// A shared link can point at any recorded tick; a missing one snaps
			// forward to the next frame when its page loads.
			const wanted = Number(page.url.searchParams.get('tick') ?? '');
			if (Number.isFinite(wanted) && wanted > 0) playhead = clampTick(wanted);
			ready = true;
			ensureLoaded();
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'Could not load this replay.';
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		window.addEventListener('keydown', onKey);
		void init();
		return () => {
			window.removeEventListener('keydown', onKey);
			cancelAnimationFrame(raf);
		};
	});

	onDestroy(pause);

	// --- formatting ----------------------------------------------------------

	const money = (value: number) => `$${value.toLocaleString()}`;
</script>

<svelte:head>
	<title>{pageTitle(title)}</title>
</svelte:head>

<div class="db-container flex flex-col gap-3 py-4">
	<header class="flex flex-wrap items-end justify-between gap-3">
		<div class="min-w-0">
			<a
				class="text-xs text-faint hover:text-body"
				href={`/delivery?city=${encodeURIComponent(id)}`}>← Back to city</a
			>
			<h1 class="truncate text-xl font-semibold tracking-tight" data-testid="replay-title">{title}</h1>
			<p class="text-sm text-[var(--db-muted)]">
				Rewatch · tick <span class="tabular-nums text-body">{playhead}</span>
				{#if lastTick}
					of <span class="tabular-nums">{lastTick}</span>
				{/if}
			</p>
		</div>
		<div class="flex items-center gap-1.5" role="group" aria-label="Playback speed">
			{#each SPEEDS as s (s)}
				<button
					type="button"
					class="min-h-11 min-w-11 rounded-lg px-2 text-sm font-semibold transition-colors {speed === s
						? 'bg-[var(--db-accent)]/15 text-[var(--db-accent)]'
						: 'text-faint hover:text-body'}"
					aria-pressed={speed === s}
					onclick={() => (speed = s)}
					title={`Play at ${s}× speed`}
				>
					{s}×
				</button>
			{/each}
		</div>
	</header>

	{#if loading}
		<Skeleton label="Loading replay…" />
	{:else if error}
		<EmptyState title="Could not load the replay" description={error}>
			<Button variant="secondary" onclick={() => location.reload()}>Retry</Button>
		</EmptyState>
	{:else if !ready || !current}
		<EmptyState
			title="No recorded ticks"
			description="This save has no per-tick log. Sessions recorded before the tick recorder was enabled have no frames to replay."
		>
			<Button variant="secondary" href={`/delivery?city=${encodeURIComponent(id)}`}
				>Open the city</Button
			>
		</EmptyState>
	{:else}
		<div
			class="flex flex-wrap items-center gap-2 rounded-lg border border-edge-strong bg-surface-muted px-3 py-2"
		>
			<button
				type="button"
				class="min-h-11 min-w-24 rounded-lg bg-[var(--db-accent)]/15 px-3 text-sm font-semibold text-[var(--db-accent)] hover:bg-[var(--db-accent)]/25"
				onclick={toggle}
				aria-label={playing ? 'Pause replay' : 'Play replay'}
			>
				{playing ? 'Pause' : playhead >= lastTick ? 'Replay' : 'Play'}
			</button>
			<button
				type="button"
				class="min-h-11 min-w-11 rounded-lg text-sm text-faint hover:text-body"
				onclick={() => step(-1)}
				aria-label="Previous tick"
				title="Previous tick (←)"
			>
				◀
			</button>
			<button
				type="button"
				class="min-h-11 min-w-11 rounded-lg text-sm text-faint hover:text-body"
				onclick={() => step(1)}
				aria-label="Next tick"
				title="Next tick (→)"
			>
				▶
			</button>
			<label class="flex min-w-40 flex-1 items-center gap-2 text-xs text-muted" for="replay-scrub">
				<input
					id="replay-scrub"
					type="range"
					class="w-full accent-[var(--db-accent)]"
					min={firstTick}
					max={lastTick}
					step="1"
					value={playhead}
					oninput={(e) => seek(Number(e.currentTarget.value))}
					aria-label="Replay position in ticks"
					aria-valuetext={`tick ${playhead} of ${lastTick}`}
				/>
			</label>
			<span class="tabular-nums text-xs text-faint">{progress}/{span}</span>
		</div>

		<dl
			class="grid grid-cols-2 gap-x-4 gap-y-1 rounded-lg border border-edge-strong bg-surface-muted px-4 py-2 text-xs sm:grid-cols-3 lg:grid-cols-7"
		>
			<div class="flex flex-col">
				<dt class="text-faint">Tick</dt>
				<dd class="tabular-nums">{current.tick}</dd>
			</div>
			<div class="flex flex-col">
				<dt class="text-faint">Elapsed</dt>
				<dd class="tabular-nums">{formatDuration(current.durationSeconds)}</dd>
			</div>
			<div class="flex flex-col">
				<dt class="text-faint">Money</dt>
				<dd class="tabular-nums text-[var(--color-money)]">{money(current.money)}</dd>
			</div>
			<div class="flex flex-col">
				<dt class="text-faint">Reputation</dt>
				<dd class="tabular-nums">{current.reputation.toFixed(2)}</dd>
			</div>
			<div class="flex flex-col">
				<dt class="text-faint">Deliveries</dt>
				<dd class="tabular-nums">{current.deliveries}</dd>
			</div>
			<div class="flex flex-col">
				<dt class="text-faint">Expired</dt>
				<dd class="tabular-nums">{current.expiredOrders}</dd>
			</div>
			{#if current.ordersSpoiled > 0}
				<div class="flex flex-col text-[var(--db-danger)]">
					<dt>Spoiled</dt>
					<dd class="tabular-nums">{current.ordersSpoiled}</dd>
				</div>
			{/if}
			<div class="flex flex-col">
				<dt class="text-faint">Live orders</dt>
				<dd class="tabular-nums">{current.orders.filter((order) => order.state === 'PENDING' || order.state === 'ASSIGNED' || order.state === 'PICKED_UP').length}</dd>
			</div>
		</dl>

		<div class="grid min-h-0 grid-cols-[minmax(0,1fr)] gap-3 pb-5 lg:grid-cols-[minmax(0,1fr)_360px]">
			<div class="flex min-w-0 flex-col gap-3">
				<!-- svelte-ignore a11y_no_noninteractive_tabindex (Keyboard users can scroll a wide map.) -->
				<div
					class="w-fit max-w-full self-center overflow-x-auto rounded-xl"
					tabindex="0"
					role="region"
					aria-label="Replay city map"
				>
					<CityMap
						city={current.city}
						cars={current.cars}
						orders={mapOrders}
						{assignedCarIds}
						selectedCarId={selectedCar?.id ?? null}
						disruptions={current.activeDisruptions}
						tick={current.tick}
						{moveMs}
						initialRenderer="3d"
						storageKey="drbrain-delivery.renderer"
						onSelectCar={(carId) => (selectedCarId = carId)}
					/>
				</div>
				<Panel title="Analytics" summary="this city" defaultOpen>
					<SessionAnalytics sessionId={id} tick={playhead} replay />
				</Panel>
			</div>

			<aside class="flex min-w-0 flex-col gap-3">
				<Panel
					title="Fleet"
					summary={`${current.cars.length} car${current.cars.length === 1 ? '' : 's'}`}
					defaultOpen
				>
					<ul class="flex flex-col gap-1 px-3 py-2 text-xs">
						{#each current.cars as car (car.id)}
							<li>
								<button
									type="button"
									class="flex w-full items-center justify-between gap-2 rounded-md px-2 py-1 text-left transition-colors hover:bg-surface {selectedCarId ===
									car.id
										? 'bg-[var(--db-accent)]/10 text-[var(--db-accent)]'
										: ''}"
									onclick={() => (selectedCarId = car.id)}
									aria-pressed={selectedCarId === car.id}
								>
									<span class="truncate">{car.name}</span>
									<span class="shrink-0 tabular-nums text-faint"
										>{car.battery}⚡ {car.cargo.length ? `${car.cargo.length} box` : ''}</span
									>
								</button>
							</li>
						{:else}
							<li class="py-1 text-muted">No cars at this tick.</li>
						{/each}
					</ul>
				</Panel>

				<Panel title="Orders" summary={`${current.orders.length} recorded`} defaultOpen>
					<ul class="flex flex-col gap-1 px-3 py-2 text-xs">
						{#each current.orders as order (order.id)}
							<li class="flex flex-wrap items-center justify-between gap-2">
								<span class="min-w-0">{order.item} × {order.quantity}{order.kind !== 'STANDARD' ? ` · ${order.kind.toLowerCase()}` : ''}{order.batchId ? ` · batch ${order.batchId}` : ''}</span>
								<span class="shrink-0 {order.state === 'SPOILED' ? 'font-semibold text-[var(--db-danger)]' : 'text-faint'}">{order.state.toLowerCase()}</span>
								{#if order.kind === 'COLD' && order.state === 'PICKED_UP' && order.spoilTick !== null}
									<p class="w-full text-[var(--db-danger)]">Cold safe time: {formatCountdown(Math.max(0, order.spoilTick - current.tick), 'remaining')} · safe through tick {order.spoilTick}</p>
								{/if}
								{#if order.kind === 'SCHEDULED' && (order.state === 'PENDING' || order.state === 'ASSIGNED') && order.readyTick > current.tick}
									<p class="w-full text-muted">Pickup in {formatCountdown(order.readyTick - current.tick, '')} · ready at tick {order.readyTick}</p>
								{/if}
							</li>
						{:else}
							<li class="py-1 text-muted">No recorded orders at this tick.</li>
						{/each}
					</ul>
					{#each current.batches as batch (batch.id)}
						<p class="border-t border-edge px-3 py-2 text-xs text-muted">Batch {batch.id}: {batch.delivered}/{batch.members.length} delivered · {batch.onTime}/{batch.members.length} on time · ${batch.bonus} on-time bonus{batch.onTime === batch.members.length ? ' earned' : ''}</p>
					{/each}
				</Panel>

				{#if selectedCar}
					<Panel title="Selected car" summary={selectedCar.name} defaultOpen>
						<dl class="grid grid-cols-2 gap-x-3 gap-y-1 px-3 py-2 text-xs">
							<dt class="text-faint">Position</dt>
							<dd class="tabular-nums">{selectedCar.x},{selectedCar.y}</dd>
							<dt class="text-faint">Battery</dt>
							<dd class="tabular-nums">{selectedCar.battery}⚡</dd>
							<dt class="text-faint">Cargo</dt>
							<dd class="tabular-nums">{selectedCar.cargo.length} box(es)</dd>
							<dt class="text-faint">Moves</dt>
							<dd class="tabular-nums">{selectedCar.stepsTaken}</dd>
							<dt class="text-faint">Tows</dt>
							<dd class="tabular-nums">{selectedCar.tows}</dd>
							{#if selectedCar.towCooldownTicks > 0}
								<dt class="text-faint">Resting</dt>
								<dd class="tabular-nums">{selectedCar.towCooldownTicks} tick{selectedCar.towCooldownTicks === 1 ? '' : 's'} after tow</dd>
							{/if}
							<dt class="text-faint">Queued</dt>
							<dd class="truncate">{selectedCar.queuedMove ?? '—'}</dd>
							{#if selectedCar.lastReject}
								<dt class="text-faint">Last rejection</dt>
								<dd>{selectedCar.lastReject}{selectedCar.lastReject === 'RESTRICTED' ? ' — vehicle access restriction: lane, terrain or peak district ban' : ''}</dd>
							{/if}
						</dl>
					</Panel>
				{/if}
			</aside>
		</div>
	{/if}
</div>
