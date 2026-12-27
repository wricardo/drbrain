<script lang="ts">
	import { onDestroy, onMount, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError, SNAPSHOT_FIELDS, type CarView, type CityInfo, type Direction, type SessionSummary, type Snapshot } from '$lib/delivery/api';
	import { canPlayCity, sortCities, statusLabel } from '$lib/delivery/cities';
	import { pageTitle } from '$lib/delivery/brand';
	import { formatDuration } from '$lib/delivery/analytics-format';
	import { subscribeToSession } from '$lib/delivery/subscribe';
	import { forgetSession, ownerTokenFor, rememberSession } from '$lib/delivery/ownerTokens';
	import ClaimBanner from '$lib/delivery/components/ClaimBanner.svelte';
	import Map from '$lib/delivery/Map.svelte';
	import Panel from '$lib/delivery/Panel.svelte';
	import FleetPanel from '$lib/delivery/FleetPanel.svelte';
	import LedgerPanel from '$lib/delivery/LedgerPanel.svelte';
	import MonthlyPanel from '$lib/delivery/MonthlyPanel.svelte';
	import OrdersPanel from '$lib/delivery/OrdersPanel.svelte';
	import DistrictsPanel from '$lib/delivery/DistrictsPanel.svelte';
	import SessionAnalytics from '$lib/delivery/SessionAnalytics.svelte';
	import Hero from '@drbrain/ui/components/Hero.svelte';
	import Button from '@drbrain/ui/components/Button.svelte';
	import Skeleton from '@drbrain/ui/components/Skeleton.svelte';
	import TiersPanel from '$lib/delivery/TiersPanel.svelte';
	import TierUnlockToast from '$lib/delivery/TierUnlockToast.svelte';
	import { parseRules } from '$lib/delivery/rules';
	import type { TierRules } from '$lib/delivery/tiers';
	import AiPromptCard from '@drbrain/ui/components/AiPromptCard.svelte';
	import { buildSessionPrompt } from '$lib/delivery/prompt';
	import { winBackPriceFromConfig } from '$lib/delivery/triage';
	import EconomyPanel from '$lib/delivery/EconomyPanel.svelte';
	import AutomationPanel from '$lib/delivery/AutomationPanel.svelte';
	import { moneyWithCredit, runwayTone, scoreBreakdown } from '$lib/delivery/operations';
	import { countOpenOrders } from '$lib/delivery/orders';
	import { leaderboardHref } from '$lib/delivery/leaderboard';
	import ForecastStrip from '$lib/delivery/ForecastStrip.svelte';
	import ContractsPanel from '$lib/delivery/ContractsPanel.svelte';
	import BuildToolbar from '$lib/delivery/BuildToolbar.svelte';
	import KitchensPanel from '$lib/delivery/KitchensPanel.svelte';
	import BusinessPanel from '$lib/delivery/BusinessPanel.svelte';
	import MarketPanel from '$lib/delivery/MarketPanel.svelte';
	import RiskPanel from '$lib/delivery/RiskPanel.svelte';
	import type { BuildKind, BuildTile } from '$lib/delivery/lateMechanics';

	// --- state ---------------------------------------------------------------

	let snap = $state<Snapshot | null>(null);
	let error = $state<string | null>(null);
	let selectedCarId = $state<string | null>(null);
	/** Which order's route is highlighted on the map. */
	let selectedOrderId = $state<string | null>(null);
	let busy = $state(false);
	let winBackPrice = $state<number | null>(null);
	let winBackPriceLoading = $state(false);
	let winBackPriceError = $state<string | null>(null);
	let tierRules = $state<TierRules | null>(null);
	let driveMode = $state(true);
	let buildKind = $state<BuildKind | null>(null);
	let buildTile = $state<BuildTile | null>(null);
	let buildValidity = $state<boolean | null>(null);
	let riskToast = $state(false);
	let previousRisk = false;
	let riskSession = '';
	$effect(() => {
		const id = snap?.id ?? '';
		const risk = snap?.bankruptcyRisk ?? false;
		if (riskSession !== id) { riskSession = id; previousRisk = false; riskToast = false; }
		if (risk && !previousRisk) riskToast = true;
		previousRisk = risk;
	});
	const configCityId = $derived(snap?.city.id ?? null);

	// A price is static city config, not a per-tick read. Never guess while unavailable.
	$effect(() => {
		const id = configCityId;
		let cancelled = false;
		winBackPrice = null;
		tierRules = null;
		winBackPriceError = null;
		winBackPriceLoading = Boolean(id);
		if (!id) return;
		void api.cityConfig(id).then((raw) => {
			if (cancelled) return;
			winBackPrice = winBackPriceFromConfig(raw);
			tierRules = raw ? parseRules(raw) : null;
			if (winBackPrice === null) winBackPriceError = 'Win-back price unavailable. No purchase can be made.';
		}).catch(() => {
			if (!cancelled) winBackPriceError = 'Could not load the win-back price. No purchase can be made.';
		}).finally(() => {
			if (!cancelled) winBackPriceLoading = false;
		});
		return () => { cancelled = true; };
	});

	/** False when the open session belongs to someone else: the page then only watches. */
	let canPlay = $state(true);
	let editingName = $state(false);
	let nameDraft = $state('');
	let nameSaving = $state(false);
	let nameError = $state<string | null>(null);

	/** Session metadata used to name the open city. */
	let saves = $state<SessionSummary[]>([]);
	let opening = $state(false);
	/** Run mode for the next new session; fixed once the session exists. */
	let selectedMode = $state<'STANDARD' | 'RELAXED'>('STANDARD');
	/** Optional name for the next new session; sent in the create mutation itself. */
	let newName = $state('');
	let confirmingRetire = $state(false);
	let retiring = $state(false);

	/** City catalogue for the start-screen picker. */
	let cities = $state<CityInfo[]>([]);
	let citiesLoading = $state(true);
	let citiesFailed = $state(false);
	let selectedCityId = $state('city');

	const origin = typeof window !== 'undefined' ? window.location.origin : '';
	const aiPrompt = $derived(
		snap && canPlay
			? buildSessionPrompt(origin, snap, {
					ownerToken: ownerTokenFor(snap.id),
					canPlay
				})
			: ''
	);

	const selectedCity = $derived(cities.find((c) => c.id === selectedCityId) ?? null);

	async function loadCities() {
		citiesLoading = true;
		citiesFailed = false;
		try {
			cities = sortCities(await api.cities());
			const stillThere = cities.some((c) => c.id === selectedCityId);
			if (!stillThere) {
				selectedCityId =
					cities.find((c) => c.id === 'city' && canPlayCity(c))?.id ??
					cities.find((c) => canPlayCity(c))?.id ??
					'';
			}
		} catch {
			citiesFailed = true;
			cities = [];
			selectedCityId = '';
		} finally {
			citiesLoading = false;
		}
	}

	async function loadSaves() {
		try {
			// The client already unwraps the GraphQL envelope and guarantees an
			// array, so assigning it directly is safe here.
			saves = await api.sessions();
		} catch {
			saves = [];
		}
	}


	/** The picker entry for the open city, once the saves list has loaded. */
	const openEntry = $derived(saves.find((s) => s.id === snap?.id) ?? null);

	/**
	 * Display name for the open city.
	 *
	 * Ownership resolves in the same order as the picker: the server's `mine`
	 * flag, then the owner's display name, then this browser's owner token
	 * (which is what makes an unclaimed city playable), and finally an id
	 * suffix so a stranger's guest city still has a stable label.
	 */
	const openName = $derived.by(() => {
		if (!snap) return '';
		if (snap.displayName) return snap.displayName;
		if (openEntry?.mine) return 'Your city';
		if (openEntry && openEntry.ownerDisplayName !== 'Guest') {
			return `${openEntry.ownerDisplayName}’s city`;
		}
		if (ownerTokenFor(snap.id)) return 'Your city';
		return `City …${snap.id.slice(-6)}`;
	});

	/** Spectator copy: name a real player's city, keep a stranger's guest city generic. */
	const spectatorText = $derived(
		openName === 'Your city' || openName.startsWith('City …')
			? 'Viewing a city — read-only'
			: `Viewing ${openName} — read-only`
	);

	/** The open city lives in the URL (?city=<id>) so back, refresh and links work. */
	const cityParam = $derived(page.url.searchParams.get('city'));


	async function loadCity(id: string) {
		if (opening) return;
		opening = true;
		try {
			const s = await api.session(id);
			canPlay = await api.canPlay(s.id);
			if (canPlay) rememberSession(s.id);
			snap = s;
			renderedSeq = s.seq;
			selectedCarId = s.cars[0]?.id ?? null;
			error = null;
		} catch (e) {
			error = e instanceof ApiError ? `${e.message} (${e.code})` : String(e);
			void goto('?', { replaceState: true, noScroll: true });
			void loadSaves();
		} finally {
			opening = false;
		}
	}

	/** Speed presets the server accepts. */
	const SPEEDS = [
		{ value: 0, label: 'pause' },
		{ value: 1, label: '1×' },
		{ value: 2, label: '2×' },
		{ value: 4, label: '4×' }
	];

	// The zero-speed button doubles as pause/resume, so its label is derived
	// from state rather than fixed: a button that says "pause" while paused is
	// ambiguous about what clicking does.

	const selectedCar = $derived(
		snap?.cars.find((c) => c.id === selectedCarId) ?? snap?.cars[0] ?? null
	);

	const assignedCarIds = $derived.by(() => {
		const ids = new Set<string>();
		for (const order of snap?.openOrders ?? []) {
			if (order.state === 'ASSIGNED' && order.assignedCar) ids.add(order.assignedCar);
		}
		return ids;
	});

	/** The order whose route is highlighted, falling back to the first open one. */
	const highlightedOrder = $derived.by(() => {
		if (!snap) return null;
		const open = snap.openOrders;
		if (selectedOrderId) {
			const picked = open.find((o) => o.id === selectedOrderId);
			if (picked) return picked;
		}
		return open[0] ?? null;
	});

	/** Live order counts by lifecycle state, for the HUD. */
	const openOrderCounts = $derived(countOpenOrders(snap?.openOrders ?? []));

	/** Recent events, newest first, capped server-side by SNAPSHOT_FIELDS. */
	const feed = $derived(
		snap ? [...snap.events].slice(-40).reverse() : []
	);

	/**
	 * Purchasable classes come from the server, never from a hardcoded list:
	 * prices live in the city file, so a stale client would quote a cost the
	 * server does not charge. Starter classes (price 0) are hidden because the
	 * player already has one.
	 */
	const buyable = $derived(
		(snap?.carClasses ?? [])
			.filter((c) => c.price > 0)
			.map((c) => ({
				cls: c.className,
				price: c.price,
				affordable: c.affordable && c.unlocked,
				unlocked: c.unlocked,
				capacity: c.capacity,
				maxBattery: c.maxBattery
			}))
	);

	// --- networking ----------------------------------------------------------

	/*
	 * History note: this page used to poll. It kept a `pollMs` cadence of one
	 * tick (tickMs / speed) because a fixed 400 ms sampled an interval that does
	 * not divide the tick — at 1x it skipped alternately one and two ticks, and
	 * at 4x it skipped five or six, which is why cars used to jump. The live
	 * subscription below makes that moot: the server pushes exactly one frame
	 * per tick, so the cadence question cannot arise. The glide timing still
	 * derives from the tick length, which is why tickMs is still read here.
	 */

	/**
	 * The id of the session being watched, or null on the picker screen.
	 *
	 * A derived value rather than reading `snap?.id` inside the effect below.
	 * That distinction is load-bearing: an effect that reads `snap` re-runs on
	 * every assignment to it, and since every pushed frame reassigns `snap`,
	 * such an effect would tear down and reopen the stream on every tick — a
	 * reconnect storm (measured: 1204 requests in 6 seconds). A derived value
	 * compares by value, so the effect runs only when the id really changes.
	 */
	const watchedId = $derived(snap?.id ?? null);
	$effect(() => {
		watchedId;
		buildKind = null;
		buildTile = null;
		buildValidity = null;
	});

	// --- live updates --------------------------------------------------------

	/**
	 * Stop function for the current subscription, if any.
	 */
	let unsubscribe: (() => void) | null = null;
	/** Reconnect timer, used only after a stream drops unexpectedly. */
	let reconnectTimer: ReturnType<typeof setTimeout> | undefined;
	/** Consecutive failures, for exponential backoff on reconnect. */
	let streamFailures = 0;
	/**
	 * True when the server refused the stream or streams keep failing.
	 */
	let streamUnavailable = $state(false);

	/**
	 * Highest state-change counter this tab has rendered.
	 *
	 * `seq` is monotonic per session and independent of the clock, so it is what
	 * orders frames. `tick` cannot: a queued move, a purchase or a rename changes
	 * the world without advancing the clock, so several distinct frames share one
	 * tick and a tick-based check would keep a stale one. A frame at or below this
	 * watermark is dropped, which covers both a late frame racing a mutation's own
	 * response and the eager frame a reconnect re-sends.
	 */
	let renderedSeq = 0;

	/**
	 * How long a car takes to glide from the tile it was on to the tile the
	 * latest snapshot puts it on.
	 *
	 * A running clock pushes once per tick, so the glide lasts exactly one tick
	 * and the next frame lands just as the car arrives: continuous motion with
	 * no interpolation needed. A paused clock never moves a car (queued steps
	 * wait for the clock), so there is nothing to glide.
	 */
	const moveMs = $derived.by(() => {
		if (!snap || snap.paused || snap.speed <= 0) return 0;
		return Math.max(50, Math.floor(snap.tickMs / snap.speed));
	});

	/**
	 * Opens the live stream for the current session.
	 *
	 * This replaces polling entirely. The server pushes a frame on every tick
	 * and on every mutation, so a paused city updates the instant a key is
	 * pressed and a running one updates once per tick with no request per
	 * frame. Only the transport is different from the old poll loop: the
	 * snapshot shape is identical, so every consumer downstream is unchanged.
	 */
	function startStream(id: string) {
		stopStream();

		unsubscribe = subscribeToSession(id, SNAPSHOT_FIELDS, {
			next(next) {
				// Ignore frames for a session the player already left, and any
				// frame at or behind the state this tab already rendered (see
				// renderedSeq).
				if (snap?.id !== id) return;
				if (next.seq <= renderedSeq) return;
				streamFailures = 0;
				streamUnavailable = false;
				renderedSeq = next.seq;
				snap = next;
			},
			closed(reason) {
				unsubscribe = null;
				if (snap?.id !== id) return;
				// Back off rather than hot-looping: the usual cause is the server
				// restarting or the session being evicted.
				const delay = Math.min(8000, 250 * 2 ** streamFailures);
				streamFailures++;
				if (streamFailures >= 3) streamUnavailable = true;
				runtimeLog(reason);
				reconnectTimer = setTimeout(() => {
					reconnectTimer = undefined;
					// Reconnect only if the player is still on this session.
					// Guarded by watchedId rather than snap so a frame arriving
					// meanwhile cannot spawn a second stream.
					if (watchedId === id) startStream(id);
				}, delay);
			}
		});
	}

	function stopStream() {
		unsubscribe?.();
		unsubscribe = null;
		if (reconnectTimer) clearTimeout(reconnectTimer);
		reconnectTimer = undefined;
	}

	/**
	 * runtimeLog records a stream problem without spamming the console.
	 *
	 * A dropped stream is recoverable and the UI shows its own indicator, so
	 * this is a debug-level note rather than an error the player must act on.
	 */
	function runtimeLog(reason: string) {
		if (typeof console !== 'undefined') console.debug('[drbrain] live stream:', reason);
	}

	/**
	 * Every mutation returns the full snapshot, so the UI never needs a
	 * follow-up read. That keeps the client a pure renderer of server truth.
	 *
	 * `renderedSeq` is advanced here too, so a frame built before this mutation
	 * landed cannot overwrite the newer state when it arrives just after.
	 */
	async function apply(fn: () => Promise<Snapshot>, propagateError = false) {
		busy = true;
		try {
			snap = await fn();
			renderedSeq = snap.seq;
			error = null;
		} catch (e) {
			error = e instanceof ApiError ? `${e.message} (${e.code})` : String(e);
			if (propagateError) throw e;
		} finally {
			busy = false;
		}
	}

	async function saveName() {
		if (!snap || !canPlay || nameSaving) return;
		const id = snap.id;
		nameSaving = true;
		nameError = null;
		try {
			const updated = await api.renameSession(id, nameDraft);
			if (snap?.id === id) {
				snap = { ...snap, displayName: updated.displayName };
				renderedSeq = updated.seq;
				editingName = false;
			}
		} catch (e) {
			nameError = e instanceof ApiError ? `${e.message} (${e.code})` : String(e);
		} finally {
			nameSaving = false;
		}
	}

	async function retireRun() {
		const cur = snap;
		if (!cur || retiring) return;
		retiring = true;
		try {
			snap = await api.retire(cur.id);
			renderedSeq = snap.seq;
			confirmingRetire = false;
			error = null;
		} catch (e) {
			error = e instanceof ApiError ? `${e.message} (${e.code})` : String(e);
		} finally {
			retiring = false;
		}
	}
	function autoRun(carId: string, enabled: boolean) {
		if (!snap || !canPlay || snap.runOver || busy) return;
		void apply(() => api.setAutoRun(snap!.id, carId, enabled));
	}
	async function autoRunAll(enabled: boolean) {
		if (!snap || !canPlay || snap.runOver || busy) return;
		const id = snap.id;
		const cars = snap.cars.filter(car => car.autoRun !== enabled);
		await apply(async () => {
			let result = snap!;
			for (const car of cars) result = await api.setAutoRun(id, car.id, enabled);
			return result;
		});
	}
	function driveTo(x: number, y: number) {
		if (!snap || !selectedCar || !canPlay || snap.runOver || busy) return;
		void apply(() => api.driveTo(snap!.id, selectedCar!.id, x, y));
	}
	async function acceptContract(offerID: string) {
		const current = snap;
		if (!current || !canPlay || current.runOver || busy) return;
		await apply(() => api.acceptContract(current.id, offerID), true);
	}
	async function buildInfrastructure(kind: BuildKind, x: number, y: number) {
		const current = snap;
		if (!current || !canPlay || current.runOver || busy) throw new Error('This run cannot be edited.');
		await apply(() => api.build(current.id, kind, x, y), true);
	}
	async function transferCargo(orderId: string, toCarId: string) {
		const current = snap;
		if (!current || !canPlay || current.runOver || busy) throw new Error('This run cannot be edited.');
		await apply(() => api.transferOrder(current.id, orderId, toCarId), true);
	}

	async function startSession(cityId?: string, seed?: string) {
		if (opening) return;
		opening = true;
		try {
			const s = await api.createSession(
				undefined,
				seed,
				cityId || undefined,
				selectedMode,
				newName || undefined
			);
			canPlay = true;
			snap = s;
			renderedSeq = s.seq;
			newName = '';
			selectedCarId = s.cars[0]?.id ?? null;
			error = null;
			void goto(`?city=${encodeURIComponent(s.id)}`, { noScroll: true });
		} catch (e) {
			error = e instanceof ApiError ? `${e.message} (${e.code})` : String(e);
		} finally {
			opening = false;
		}
	}

	function startSelectedCity() {
		void startSession(selectedCityId || undefined);
	}


	/** Close the open city. The save stays on disk. */
	async function closeCity() {
		const cur = snap;
		if (cur && canPlay) {
			// Persist before walking away so nothing since the last tick is lost.
			try {
				await api.saveSession(cur.id);
			} catch {
				/* best effort: the server also saves on shutdown */
			}
		}
		if (snap?.id !== cur?.id) return; // another city opened meanwhile
		forgetSession();
		editingName = false;
		nameError = null;
		snap = null;
		selectedCarId = null;
		selectedOrderId = null;
		void loadSaves();
	}

	/**
	 * Queue a step for the selected car.
	 *
	 * Commands and the clock are separate: the step runs on the next tick of
	 * the running clock, and several cars can be loaded with steps before it
	 * gets there. The clock is the only thing that advances the world.
	 */
	function queueStep(dir: Direction) {
		if (!snap || !canPlay || !selectedCar || snap.runOver || busy) return;
		void applyCar(() => api.moveCar(snap!.id, selectedCar!.id, [dir]));
	}

	/**
	 * Queue acknowledgements return only the car, so patch it into the current
	 * snapshot rather than replacing it. The tick and everything else keep coming
	 * from the live stream.
	 */
	async function applyCar(fn: () => Promise<CarView>) {
		busy = true;
		try {
			const car = await fn();
			if (snap) snap = { ...snap, cars: snap.cars.map((c) => (c.id === car.id ? car : c)) };
			error = null;
		} catch (e) {
			error = e instanceof ApiError ? `${e.message} (${e.code})` : String(e);
		} finally {
			busy = false;
		}
	}

	function setSpeed(speed: number) {
		if (!snap || !canPlay || snap.runOver || busy) return;
		void apply(() => api.setSpeed(snap!.id, speed));
	}

	/** Drop the selected car's queued steps before replanning. */
	function clearQueue() {
		if (!snap || !canPlay || !selectedCar || snap.runOver || busy) return;
		void applyCar(() => api.clearMoves(snap!.id, selectedCar!.id));
	}

	/** Assign one order to one car; the caller chose the car. */
	function assign(orderId: string, carId: string) {
		if (!snap || !canPlay || snap.runOver || busy) return;
		void apply(() => api.assignOrder(snap!.id, orderId, carId));
	}

	function unassign(orderId: string) {
		if (!snap || !canPlay || snap.runOver || busy) return;
		void apply(() => api.unassignOrder(snap!.id, orderId));
	}

	async function decline(orderId: string) {
		const current = snap;
		if (!current || !canPlay || current.runOver || busy) return;
		await apply(() => api.declineOrder(current.id, orderId), true);
	}

	async function winBack(customerId: string) {
		const current = snap;
		if (!current || !canPlay || current.runOver || busy) return;
		await apply(() => api.winBackCustomer(current.id, customerId), true);
	}

	function tow(carId: string) {
		if (!snap || !canPlay) return;
		void apply(() => api.towCar(snap!.id, carId));
	}

	function buy(cls: string) {
		if (!snap || !canPlay) return;
		void apply(() => api.buyCar(snap!.id, cls));
	}

	function sell(carId: string) {
		if (!snap || !canPlay) return;
		void apply(() => api.sellCar(snap!.id, carId));
	}

	function fitMod(carId: string, mod: string) {
		if (!snap || !canPlay) return;
		void apply(() => api.fitMod(snap!.id, carId, mod));
	}

	function removeMod(carId: string, mod: string) {
		if (!snap || !canPlay) return;
		void apply(() => api.removeMod(snap!.id, carId, mod));
	}

	/** Passed straight to the panel, which owns the quote display and errors. */
	const modQuote = (carId: string, mod: string) => api.modQuote(snap!.id, carId, mod);

	function lease(cls: string) {
		if (!snap || !canPlay) return;
		void apply(() => api.leaseCar(snap!.id, cls));
	}

	function endLease(carId: string) {
		if (!snap || !canPlay) return;
		void apply(() => api.endLease(snap!.id, carId));
	}

	function setInsurance(enabled: boolean) {
		if (!snap || !canPlay) return;
		void apply(() => api.setInsurance(snap!.id, enabled));
	}

	function setSurge(district: string, enabled: boolean) {
		if (!snap || !canPlay) return;
		void apply(() => api.setSurge(snap!.id, district, enabled));
	}

	function buyBusiness(kitchenId: string) {
		if (!snap || !canPlay) return;
		void apply(() => api.buyBusiness(snap!.id, kitchenId));
	}

	function sellBusiness(kitchenId: string) {
		if (!snap || !canPlay) return;
		void apply(() => api.sellBusiness(snap!.id, kitchenId));
	}

	function setMenuPrice(kitchenId: string, pct: number) {
		if (!snap || !canPlay) return;
		void apply(() => api.setMenuPrice(snap!.id, kitchenId, pct));
	}

	function buyKitchenSlots(kitchenId: string) {
		if (!snap || !canPlay) return;
		void apply(() => api.buyKitchenSlots(snap!.id, kitchenId));
	}

	function setGigDriver(carId: string, enabled: boolean) {
		if (!snap || !canPlay) return;
		void apply(() => api.setGigDriver(snap!.id, carId, enabled));
	}

	function cycleCar(delta: number) {
		if (!snap || snap.cars.length === 0) return;
		const i = snap.cars.findIndex((c) => c.id === selectedCarId);
		const next = (i + delta + snap.cars.length) % snap.cars.length;
		selectedCarId = snap.cars[next].id;
	}

	// --- keyboard ------------------------------------------------------------

	const KEY_DIRS: Record<string, Direction> = {
		w: 'NORTH',
		ArrowUp: 'NORTH',
		s: 'SOUTH',
		ArrowDown: 'SOUTH',
		a: 'WEST',
		ArrowLeft: 'WEST',
		d: 'EAST',
		ArrowRight: 'EAST'
	};

	function onKey(e: KeyboardEvent) {
		if (!snap || e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey) return;
		const target = e.target instanceof Element ? e.target : null;
		// Editing fields own every key. Everything else does not: selecting a car
		// leaves focus on its map or fleet button, and driving from there is the
		// normal way to play, so buttons and links must not swallow the keys.
		if (target?.closest('input, textarea, select, [contenteditable], dialog')) return;
		if (e.key.toLowerCase() === 'g' && canPlay && !snap.runOver && snap.licenses.includes('ROUTE_PLANNER')) { e.preventDefault(); driveMode = !driveMode; return; }
		if (e.key.toLowerCase() === 'r' && selectedCar && snap.licenses.includes('AUTOPILOT')) { e.preventDefault(); autoRun(selectedCar.id, !selectedCar.autoRun); return; }

		const dir = KEY_DIRS[e.key];
		if (dir) {
			e.preventDefault();
			// A direction key queues the step; the running clock applies it.
			queueStep(dir);
			return;
		}
		if (e.key.toLowerCase() === 'c') {
			e.preventDefault();
			cycleCar(e.shiftKey ? -1 : 1);
			return;
		}
		if (e.key === 'p' || e.key === 'P') {
			setSpeed(snap.paused ? 1 : 0);
		}
	}

	// --- lifecycle -----------------------------------------------------------

	/**
	 * Keeps exactly one live stream open for the current session.
	 *
	 * Keyed on the session id rather than called from each of the seven places
	 * that assign `snap` (resume, open, create, leave, mutations): missing one
	 * would leave the page silently frozen, which is exactly the class of bug
	 * that made polling fragile. An effect on the id cannot be missed.
	 *
	 * It also closes the stream when the player leaves the city, so a background
	 * tab is not holding a connection to a session nobody is watching.
	 */
	$effect(() => {
		// Read ONLY watchedId here. Touching `snap` would restart the stream on
		// every frame, because each frame reassigns it.
		const id = watchedId;
		if (!id) {
			stopStream();
			return;
		}
		startStream(id);
		return () => stopStream();
	});

	// URL is the source of truth for which city is open.
	$effect(() => {
		const c = cityParam;
		untrack(() => {
			if (c) {
				if (snap?.id !== c) void loadCity(c);
			} else if (snap) {
				void closeCity();
			}
		});
	});

	onMount(() => {
		void loadSaves();
		void loadCities();
		window.addEventListener('keydown', onKey);
	});

	onDestroy(() => {
		stopStream();
		window.removeEventListener('keydown', onKey);
	});
</script>

<svelte:head>
	<title>{snap ? pageTitle(openName) : pageTitle()}</title>
</svelte:head>

{#if cityParam && !snap && opening}
	<div class="db-container flex flex-col gap-3 py-4">
		<Skeleton label="Opening city…" />
	</div>
{:else if !snap}
	<ClaimBanner />
	<div class="db-container game-landing">
		<Hero
			label="Delivery"
			title="Run the fleet."
			accent="Grow the city."
			description="Drive a delivery van, pick up orders and earn enough to expand your fleet. The city grows as you deliver."
			image="/art/delivery.webp"
			wideArt
		>
			<div class="flex flex-col gap-3">
				<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
					<label class="block min-w-0 sm:col-span-2" for="city-select">
						<span class="text-xs font-semibold uppercase tracking-wide text-muted">City</span>
						{#if citiesLoading}
							<Skeleton label="Loading cities…" />
						{:else if citiesFailed}
							<span class="mt-1 flex items-center gap-2 text-sm text-muted">
								Catalogue unavailable.
								<Button variant="secondary" onclick={loadCities}>Retry</Button>
							</span>
						{:else if cities.length === 0}
							<span class="mt-1 block text-sm text-muted">Using the server's default city.</span>
						{:else}
							<select id="city-select" class="db-input mt-1 w-full min-w-0" bind:value={selectedCityId}>
								{#each cities as c (c.id)}
									<option value={c.id}>
										{c.name} · {statusLabel(c.status)}{c.ownedByMe ? ' · yours' : ''}
									</option>
								{/each}
							</select>
						{/if}
					</label>
					<label class="block min-w-0" for="mode-select">
						<span class="text-xs font-semibold uppercase tracking-wide text-muted">Mode</span>
						<select id="mode-select" class="db-input mt-1 w-full" bind:value={selectedMode} data-testid="mode-select">
							<option value="STANDARD">Standard</option>
							<option value="RELAXED">Relaxed</option>
						</select>
					</label>
					<label class="block min-w-0" for="name-input">
						<span class="text-xs font-semibold uppercase tracking-wide text-muted">Name (optional)</span>
						<input
							id="name-input"
							class="db-input mt-1 w-full min-w-0"
							placeholder="Name this save"
							maxlength="80"
							bind:value={newName}
							data-testid="new-session-name"
						/>
					</label>
					<div class="flex flex-wrap gap-2 sm:col-span-2">
						<Button disabled={opening || citiesLoading} onclick={startSelectedCity} data-testid="start-city">
							{opening
								? 'Opening city…'
								: selectedCity
									? `Play ${selectedCity.name}`
									: 'Start the default city'}
							<span aria-hidden="true">→</span>
						</Button>
						<Button href="/delivery/cities" variant="secondary">Browse cities</Button>
					</div>
				</div>
				{#if selectedCity}
					<p class="text-xs text-muted">
						{selectedCity.width} × {selectedCity.height} tiles · {statusLabel(selectedCity.status)}{selectedCity.ownedByMe
							? ' · your draft'
							: ''}
					</p>
				{/if}
			</div>
		</Hero>
		{#if error}<p class="mt-4 rounded-lg border border-[var(--db-danger)]/40 bg-[var(--db-danger)]/10 px-4 py-3 text-sm text-[var(--db-danger)]" role="alert">{error}</p>{/if}
	</div>
{:else}
	<div class="db-container flex min-h-0 flex-col gap-3 py-4">
		<header class="db-panel game-run-title !justify-start !gap-x-3 !gap-y-1 !px-3 !py-1">
			{#if editingName && canPlay}
				<form class="flex flex-wrap items-center gap-1" onsubmit={(event) => { event.preventDefault(); void saveName(); }}>
					<input class="db-input" aria-label="Session name" bind:value={nameDraft} maxlength="80" placeholder="Session name" />
					<button type="submit" class="min-h-11 rounded-lg px-2 text-sm font-semibold text-[var(--db-accent)]" disabled={nameSaving}>{nameSaving ? 'Saving…' : 'Save'}</button>
					<button type="button" class="min-h-11 rounded-lg px-2 text-sm text-muted" disabled={nameSaving} onclick={() => { editingName = false; nameError = null; }}>Cancel</button>
					{#if nameError}<p class="text-sm text-[var(--db-danger)]" role="alert">{nameError}</p>{/if}
				</form>
			{:else}
				<div class="flex min-w-0 items-center">
					<h1 class="text-xl font-semibold tracking-tight" data-testid="open-city-name">{openName}</h1>
					{#if canPlay}
						<button type="button" class="flex min-h-11 min-w-11 items-center justify-center rounded-lg text-faint hover:bg-surface-muted hover:text-body" aria-label="Edit session name" title="Edit session name" onclick={() => { nameDraft = snap?.displayName ?? ''; editingName = true; }}>
							<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 20h9" /><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L8 18l-4 1 1-4Z" /></svg>
						</button>
					{/if}
				</div>
			{/if}
			<div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm tabular-nums">
				<span class="text-faint">Tick <strong class="text-body">{snap.tick}</strong></span>
				<span
					class="text-faint"
					title="Wall-clock time since the first tick. Pauses count, and the value stops while the clock is paused."
				>
					Elapsed <span class="text-body">{formatDuration(snap.durationSeconds)}</span>
				</span>
				<span class="text-[var(--color-money)]">{moneyWithCredit(snap.ledger.money, snap.creditLimit)}</span>
				<span>{snap.mode === 'RELAXED' ? 'Relaxed' : 'Standard'}</span>
				<span>Score {snap.score}</span>
				{#if snap.calendar}<span>Day {snap.calendar.day} · {String(Math.floor(snap.calendar.timeOfDay * 24)).padStart(2, '0')}:{String(Math.floor(snap.calendar.timeOfDay * 1440) % 60).padStart(2, '0')} {snap.calendar.isPeak ? '· Peak demand' : ''}</span>{/if}
				{#if snap.economy}<span class={runwayTone(snap.economy.runwayMonths) === 'green' ? 'text-emerald-700' : runwayTone(snap.economy.runwayMonths) === 'amber' ? 'text-amber-700' : 'text-red-700'}>Runway {snap.economy.runwayMonths.toFixed(1)} months</span>{/if}
				<span
					class="text-faint"
					title="City-wide rolling service aggregate. Orders use their customer's district pay share, not this aggregate."
				>
					Reputation <span class="text-body">{snap.ledger.reputation.toFixed(2)}</span>
				</span>
				<span class="text-faint">
					Deliveries <span class="text-body">{snap.ledger.deliveries}</span>
				</span>
				<!--
					Live orders by lifecycle state. These are the rows the Orders panel
					acts on; the ledger counts above are settled history, so the two
					together answer "what is waiting on me".
				-->
				<span class="text-faint" title="Live orders with no car assigned.">
					Open <span class="text-body tabular-nums">{openOrderCounts.pending}</span>
				</span>
				<span class="text-faint" title="Live orders with a car promised, boxes still at the kitchen.">
					Assigned <span class="text-body tabular-nums">{openOrderCounts.assigned}</span>
				</span>
				<span class="text-faint" title="Live orders whose boxes are on a car.">
					Carrying <span class="text-body tabular-nums">{openOrderCounts.carrying}</span>
				</span>
				<!--
					The three ways an order can fail to pay. They cost reputation in
					the engine's rolling aggregate, so they belong next to Deliveries
					rather than buried in the replay: without them a player sees a
					falling reputation score with nothing on screen explaining why.
				-->
				{#if snap.ledger.lateDeliveries > 0}
					<span class="text-[var(--color-warn)]" title="Delivered after the deadline. Pays 60% and costs reputation.">
						Late <span class="tabular-nums">{snap.ledger.lateDeliveries}</span>
					</span>
				{/if}
				{#if snap.ledger.expiredOrders > 0}
					<span class="text-[var(--db-danger)]" title="Never collected before the deadline. No pay, and costs more reputation than a late delivery.">
						Expired <span class="tabular-nums">{snap.ledger.expiredOrders}</span>
					</span>
				{/if}
				{#if snap.ledger.declinedOrders > 0}
					<span class="text-muted" title="Refused before pickup. No fine, but the customer's satisfaction drops.">
						Declined <span class="tabular-nums">{snap.ledger.declinedOrders}</span>
					</span>
				{/if}
				{#if snap.ledger.ordersSpoiled > 0}
					<span class="text-[var(--db-danger)]">Spoiled <span class="tabular-nums">{snap.ledger.ordersSpoiled}</span></span>
				{/if}
				{#if snap.ledger.onTimeStreak > 0}
					<span class="text-[var(--color-money)]">streak {snap.ledger.onTimeStreak}</span>
				{/if}
				<!--
					The live stream can drop (a server restart, or the session being
					evicted). Without a marker the page would simply stop updating,
					which looks like a frozen game rather than a transport problem —
					exactly the silent failure the old poll loop had.
				-->
				{#if streamUnavailable}
					<span
						class="text-[var(--color-warn)]"
						data-stream="reconnecting"
						title="Live updates stopped. Retrying; the state shown may be stale."
					>
						reconnecting…
					</span>
				{/if}
			</div>

			<div class="flex flex-wrap items-center gap-1.5">
				{#if canPlay}
					{#each SPEEDS as s (s.value)}
						<button
							type="button"
							class="min-h-11 min-w-11 rounded-lg px-2 text-sm font-semibold transition-colors {snap.speed === s.value
								? 'bg-[var(--db-accent)]/15 text-[var(--db-accent)]'
								: 'text-faint hover:text-body'}"
							onclick={() => setSpeed(s.value)}
							aria-pressed={snap.speed === s.value}
							title={s.value === 0 ? 'Pause the clock' : `Run at ${s.value}× speed`}
						>
							{s.value === 0 ? (snap.paused ? 'paused' : 'pause') : s.label}
						</button>
					{/each}
				{/if}
				<a
					class="flex min-h-11 items-center rounded-lg px-2 text-sm text-faint hover:text-body"
					href={`/delivery/replay/${encodeURIComponent(snap.id)}`}
					title="Rewatch the recorded run from its first tick">Rewatch</a
				>
				{#if canPlay && !snap.runOver}
					{#if confirmingRetire}
						<span class="flex items-center gap-1.5 text-sm" role="group" aria-label="Confirm retire">
							<span class="text-muted">End this run for good?</span>
							<button type="button" class="min-h-11 rounded-lg px-2 font-semibold text-[var(--db-danger)] hover:bg-[var(--db-danger)]/10 disabled:opacity-60" disabled={retiring} onclick={retireRun} data-testid="retire-confirm">Yes, retire</button>
							<button type="button" class="min-h-11 rounded-lg px-2 text-faint hover:text-body" onclick={() => (confirmingRetire = false)}>Cancel</button>
						</span>
					{:else}
						<button type="button" class="min-h-11 rounded-lg px-2 text-sm text-faint hover:text-body" onclick={() => (confirmingRetire = true)} data-testid="retire">Retire</button>
					{/if}
				{/if}
			</div>
		</header>
		<ForecastStrip forecast={snap.forecast} active={snap.activeDisruptions} tick={snap.tick} />

		{#if snap.runOver}
			{@const breakdown = scoreBreakdown(snap)}
			<section class="db-panel space-y-2 p-4" role="status" data-testid="run-over" aria-label="Run results">
				<h2 class="text-lg font-semibold">Run over — {snap.endReason}</h2>
				<p>Final tick {snap.endTick} · Final score {snap.finalScore} · {snap.mode === 'RELAXED' ? 'Relaxed' : 'Standard'}</p>
				<p class="text-sm">Tier {breakdown.tier} + net capital {breakdown.cash} + service {breakdown.service}. Net capital counts cash minus opening capital plus ${breakdown.fleet} fleet resale, floored at zero and divided by 100.</p>
				<div class="flex flex-wrap gap-2"><button class="min-h-11 rounded border border-edge px-3" disabled={opening} onclick={() => { selectedMode = snap!.mode; void startSession(snap!.city.id, snap!.seed); }}>New run (same seed)</button><button class="min-h-11 rounded border border-edge px-3" disabled={opening} onclick={() => { selectedMode = snap!.mode; void startSession(snap!.city.id); }}>New run</button><a class="flex min-h-11 items-center px-3 underline" href="#run-analytics">View analytics</a></div>
				<a class="db-text-link inline-flex min-h-11 items-center" href={leaderboardHref({ cityId: snap.city.id, mode: snap.mode, seed: snap.seed, finishedOnly: true, limit: 100 }, snap.id)}>See where you rank</a>
			</section>
		{/if}
		{#if riskToast && !snap.runOver}<div class="flex flex-wrap items-center justify-between gap-2 rounded border border-amber-600 bg-amber-50 p-3 text-sm text-amber-950" role="status">Bankruptcy risk: projected bills would exceed your credit. Reduce costs or earn more before month end.<button class="min-h-11 px-2 underline" onclick={() => riskToast = false}>Dismiss</button></div>{/if}
		<TierUnlockToast sessionId={snap.id} tiers={snap.tiers} />

		{#if !canPlay}
			<p class="rounded-lg border border-edge bg-surface-muted px-4 py-2 text-sm text-muted" role="status" data-testid="spectator-notice">
				{spectatorText}
			</p>
		{/if}

		{#if error}
			<div
				class="rounded-lg border border-[var(--db-danger)]/40 bg-[var(--db-danger)]/10 px-4 py-2 text-sm text-[var(--db-danger)]" role="alert"
			>
				{error}
			</div>
		{/if}

		<!-- body -->
		<div
			class="grid min-h-0 grid-cols-[minmax(0,1fr)] gap-3 pb-5 lg:grid-cols-[minmax(0,1fr)_360px]"
		>
			<div class="flex min-w-0 flex-col gap-3">
				{#if canPlay}
					<BuildToolbar {snap} bind:kind={buildKind} bind:tile={buildTile} bind:validity={buildValidity} disabled={busy || snap.runOver} onBuild={buildInfrastructure} />
				{/if}
				<!-- svelte-ignore a11y_no_noninteractive_tabindex (Keyboard users can scroll a wide map.) -->
				<div class="w-fit max-w-full self-center overflow-x-auto rounded-xl" tabindex="0" role="region" aria-label="Scrollable city map">
					<Map
						city={snap.city}
						cars={snap.cars}
						orders={snap.openOrders}
						customers={snap.customers}
						tick={snap.tick}
						{winBackPrice}
						{winBackPriceLoading}
						{winBackPriceError}
						money={snap.ledger.money}
						disabled={busy || snap.runOver}
						onWinBack={canPlay && !snap.runOver ? winBack : undefined}
						{assignedCarIds}
						disruptions={snap.activeDisruptions}
						buildGhost={buildKind && buildTile ? { ...buildTile, kind: buildKind, valid: buildValidity } : null}
						onBuildTile={canPlay && buildKind && !snap.runOver ? (x, y) => { buildTile = { x, y }; } : undefined}
						onDriveTo={canPlay && !snap.runOver && !buildKind && driveMode && snap.licenses.includes('ROUTE_PLANNER') ? driveTo : undefined}
						selectedCarId={selectedCar?.id ?? null}
						highlightKitchen={highlightedOrder?.kitchen.id ?? null}
						highlightCustomer={highlightedOrder?.customer.id ?? null}
						{moveMs}
						initialRenderer="3d"
						storageKey="drbrain-delivery.renderer"
						onSelectCar={(id) => (selectedCarId = id)}
					/>
				</div>

				{#if canPlay}
					<Panel
						title="Controls"
						summary={selectedCar ? `driving ${selectedCar.name}` : ''}
					>
						<div class="flex flex-wrap items-center gap-x-4 gap-y-2 px-3 py-2 text-xs text-muted">
							{#if snap.licenses.includes('ROUTE_PLANNER')}
								<button class="min-h-11 rounded border border-edge px-2" aria-pressed={driveMode} disabled={busy || snap.runOver} onclick={() => driveMode = !driveMode}>Click-to-drive {driveMode ? 'on' : 'off'} (g)</button>
								{#if selectedCar}<button class="min-h-11 rounded border border-edge px-2" disabled={busy || snap.runOver} onclick={() => void apply(() => api.cancelDrive(snap!.id, selectedCar!.id))}>Cancel route</button>{/if}
							{/if}
							<!-- A D-pad, because keyboard-only excludes mouse and touch. -->
							<div class="grid grid-cols-3 gap-1" role="group" aria-label="Drive">
								<span></span>
								<button
									type="button"
									class="size-11 rounded-lg border border-edge-strong text-base font-semibold text-body hover:border-[var(--db-accent)] hover:text-[var(--db-accent)]"
									onclick={() => queueStep('NORTH')}
									aria-label="Move north"
									title="Queue north (w)">↑</button
								>
								<span></span>
								<button
									type="button"
									class="size-11 rounded-lg border border-edge-strong text-base font-semibold text-body hover:border-[var(--db-accent)] hover:text-[var(--db-accent)]"
									onclick={() => queueStep('WEST')}
									aria-label="Move west"
									title="Queue west (a)">←</button
								>
								<span></span>
								<button
									type="button"
									class="size-11 rounded-lg border border-edge-strong text-base font-semibold text-body hover:border-[var(--db-accent)] hover:text-[var(--db-accent)]"
									onclick={() => queueStep('EAST')}
									aria-label="Move east"
									title="Queue east (d)">→</button
								>
								<span></span>
								<button
									type="button"
									class="size-11 rounded-lg border border-edge-strong text-base font-semibold text-body hover:border-[var(--db-accent)] hover:text-[var(--db-accent)]"
									onclick={() => queueStep('SOUTH')}
									aria-label="Move south"
									title="Queue south (s)">↓</button
								>
								<span></span>
							</div>

							<div class="flex flex-col gap-0.5">
								<span><kbd class="text-body">w a s d</kbd> queue a step</span>
								<span>queued steps run as the clock advances</span>
								<span><kbd class="text-body">c</kbd> switch car</span>
								<span><kbd class="text-body">p</kbd> pause/resume</span>
								<span><kbd class="text-body">x</kbd> decline selected order</span>
								<span><kbd class="text-body">g</kbd> drive-to mode · <kbd class="text-body">r</kbd> auto-run</span>
							</div>
						</div>
						{#if selectedCar}
							<div class="border-t border-edge px-3 py-1.5 text-xs text-muted">
								driving <span class="text-body">{selectedCar.name}</span>
								{#if selectedCar.queuedMoves.length > 0}
									<span class="text-faint"> — {selectedCar.queuedMoves.length} queued</span>
									<button
										type="button"
										class="ml-1 underline hover:text-body"
										onclick={clearQueue}>clear</button
									>
								{/if}
								{#if selectedCar.batteryPct <= 25}
									<span class="text-[var(--color-warn)]"> — low battery</span>
								{/if}
								{#if selectedCar.towCooldownTicks > 0}
									<span class="text-[var(--color-warn)]">
										— resting {selectedCar.towCooldownTicks} tick{selectedCar.towCooldownTicks === 1 ? '' : 's'} after tow
										{#if selectedCar.tows > 0}<span class="text-faint">(towed {selectedCar.tows}×)</span>{/if}
									</span>
								{/if}
							</div>
						{/if}
					</Panel>
				{/if}

				<Panel title="Activity" summary="{feed.length} event{feed.length === 1 ? '' : 's'}">
					<ul class="max-h-44 overflow-y-auto px-3 py-1">
						{#each feed as e, i (i)}
							<li class="py-0.5 text-xs text-muted">
								<span class="text-faint">t{e.tick}</span>
								{e.message}
							</li>
						{/each}
						{#if feed.length === 0}
							<li class="py-0.5 text-xs text-faint">Nothing has happened yet.</li>
						{/if}
					</ul>
				</Panel>

				<div id="run-analytics"></div>
				<Panel title="Analytics" summary="this city">
					<SessionAnalytics sessionId={snap.id} tick={snap.tick} />
				</Panel>
			</div>

			<div class="flex min-h-0 flex-col gap-3 overflow-y-auto">
				<OrdersPanel
					orders={snap.openOrders}
					tick={snap.tick}
					batches={snap.batches}
					selectedCarId={selectedCar?.id ?? null}
					selectedCarCapacity={selectedCar?.capacity ?? null}
					selectedOrderId={highlightedOrder?.id ?? null}
					cars={snap.cars}
					city={snap.city}
					onSelectCar={(id) => (selectedCarId = id)}
					autoRunLicensed={snap.licenses.includes('AUTOPILOT')}
					onAssign={canPlay && !snap.runOver ? assign : undefined}
					onUnassign={canPlay ? unassign : undefined}
					onDecline={canPlay && !snap.runOver ? decline : undefined}
					disabled={busy || snap.runOver}
					onSelectOrder={(id) => (selectedOrderId = id)}
				/>
				<DistrictsPanel districts={snap.districts} />
				<ContractsPanel offers={snap.contractOffers} active={snap.activeContracts} history={snap.contractHistory} tick={snap.tick} disabled={!canPlay || busy || snap.runOver} onAccept={canPlay && !snap.runOver ? acceptContract : undefined} />
				<EconomyPanel {snap} />
				<AutomationPanel {snap} disabled={!canPlay || busy || snap.runOver} onBuy={(license) => { if (canPlay && !snap!.runOver) void apply(() => api.buyLicense(snap!.id, license)); }} />
				<FleetPanel
					cars={snap.cars}
					depots={snap.city.depots}
					onTransfer={canPlay && !snap.runOver ? transferCargo : undefined}
					autoRunLicensed={snap.licenses.includes('AUTOPILOT')}
					disabled={!canPlay || busy || snap.runOver}
					onAutoRun={canPlay ? autoRun : undefined}
					onAutoRunAll={canPlay ? autoRunAll : undefined}
					economy={snap.economy}
					{assignedCarIds}
					selectedCarId={selectedCar?.id ?? null}
					onSelect={(id) => (selectedCarId = id)}
					onTow={canPlay && !snap.runOver && !busy ? tow : undefined}
					onSell={canPlay && !snap.runOver && !busy ? sell : undefined}
					buyable={canPlay && !snap.runOver && !busy ? buyable : []}
					onBuy={canPlay && !snap.runOver && !busy ? buy : undefined}
					mods={snap.vehicleModOffers}
					onModQuote={canPlay && !snap.runOver ? modQuote : undefined}
					onFitMod={canPlay && !snap.runOver && !busy ? fitMod : undefined}
					onRemoveMod={canPlay && !snap.runOver && !busy ? removeMod : undefined}
					leaseOffers={snap.leaseOffers}
					gigTerms={snap.gigTerms}
					onLease={canPlay && !snap.runOver && !busy ? lease : undefined}
					onEndLease={canPlay && !snap.runOver && !busy ? endLease : undefined}
					onSetGigDriver={canPlay && !snap.runOver && !busy ? setGigDriver : undefined}
				/>
				<MonthlyPanel months={snap.ledger.months} ticksPerMonth={snap.ledger.ticksPerMonth} />
				{#if snap.kitchens.length > 0}
					<KitchensPanel
						kitchens={snap.kitchens}
						names={Object.fromEntries(snap.city.kitchens.map((k) => [k.id, k.name]))}
					/>
				{/if}
				{#if snap.risk}
					<RiskPanel
						risk={snap.risk}
						districts={snap.districts.map((d) => d.name)}
						disabled={!canPlay || busy || snap.runOver}
						onSetInsurance={canPlay && !snap.runOver && !busy ? setInsurance : undefined}
						onSetSurge={canPlay && !snap.runOver && !busy ? setSurge : undefined}
					/>
				{/if}
				{#if snap.marketListings.length > 0 || snap.marketHistory.length > 0}
					<MarketPanel
						listings={snap.marketListings}
						history={snap.marketHistory}
						names={Object.fromEntries(snap.city.kitchens.map((k) => [k.id, k.name]))}
						tick={snap.tick}
						disabled={!canPlay || busy || snap.runOver}
						onBuy={canPlay && !snap.runOver && !busy ? buyBusiness : undefined}
					/>
				{/if}
				{#if snap.businesses.length > 0}
					<BusinessPanel
						businesses={snap.businesses}
						names={Object.fromEntries(snap.city.kitchens.map((k) => [k.id, k.name]))}
						disabled={!canPlay || busy || snap.runOver}
						onBuy={canPlay && !snap.runOver && !busy ? buyBusiness : undefined}
						onSell={canPlay && !snap.runOver && !busy ? sellBusiness : undefined}
						onSetPrice={canPlay && !snap.runOver && !busy ? setMenuPrice : undefined}
						onBuySlots={canPlay && !snap.runOver && !busy ? buyKitchenSlots : undefined}
					/>
				{/if}
				<LedgerPanel entries={snap.ledger.cashEntries} money={snap.ledger.money} />
				{#if canPlay}
					<AiPromptCard
						prompt={aiPrompt}
						blurb={`Copy this prompt into an AI chat to let it run city ${snap.id}.`}
					/>
				{/if}
				<TiersPanel
					tiers={snap.tiers}
					tick={snap.tick}
					deliveries={snap.ledger.deliveries}
					reputation={snap.ledger.reputation}
					rules={tierRules}
					modifiers={snap.modifiers}
					runOver={snap.runOver}
				/>
			</div>
		</div>
	</div>
{/if}
