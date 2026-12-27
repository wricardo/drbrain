<script lang="ts">
	import { untrack } from 'svelte';
	import type { CarView, CityView, OrderView, Snapshot } from '$lib/delivery/api';
	import { carGlyphStyle, carIndex, glyphStyle } from '$lib/delivery/glyphs';
	import MapIcon from '$lib/delivery/MapIcon.svelte';
	import { satisfactionTone } from '$lib/delivery/triage';
	import Button from '@drbrain/ui/components/Button.svelte';
	import Modal from '@drbrain/ui/components/Modal.svelte';
	import { BUILD_KINDS, disruptionArea, disruptionName, type BuildGhost } from './lateMechanics';
	import PixiMap from './PixiMap.svelte';
	import Board3D from './scene/Board3D.svelte';
	import { SIN, TOP_PAD, boardBox, projectTile, tileHeight, tileTop } from './scene/board';

	/**
	 * The fields the map actually draws. A live CarView satisfies this; a
	 * recorded frame carries a TickCar, which has no derived `state`, so that
	 * one field is optional and a replay simply loses the stranded tint.
	 */
	type MapCar = Pick<CarView, 'id' | 'name' | 'className' | 'x' | 'y' | 'cargo'> & {
		state?: CarView['state'];
		autoRun?: boolean;
		stops?: { x: number; y: number }[];
		queuedMoves?: CarView['queuedMoves'];
		towCooldownTicks?: CarView['towCooldownTicks'];
	};
	/**
	 * Order fields the map reads: endpoints and lifecycle, nothing else. The
	 * dropoff site is just its id here, so a recorded TickOrder (which carries
	 * kitchenId/customerId rather than resolved sites) can be projected onto it.
	 */
	type MapOrder = {
		state: OrderView['state'];
		kitchen: { id: string };
		customer: { id: string };
		assignedCar: string | null;
	};

	type Renderer = '3d' | 'current' | 'pixi';

	interface Props {
		city: CityView;
		assignedCarIds: ReadonlySet<string>;
		cars: MapCar[];
		orders: MapOrder[];
		/** Revealed relationships from the live snapshot, including idle homes. */
		customers?: Snapshot['customers'];
		tick?: number;
		winBackPrice?: number | null;
		winBackPriceLoading?: boolean;
		winBackPriceError?: string | null;
		money?: number;
		disabled?: boolean;
		onWinBack?: (customerId: string) => void | Promise<void>;
		onDriveTo?: (x: number, y: number) => void;
		onBuildTile?: (x: number, y: number) => void;
		buildGhost?: BuildGhost | null;
		disruptions?: Snapshot['activeDisruptions'];
		selectedCarId: string | null;
		/** Kitchen and customer of the order being highlighted, if any. */
		highlightKitchen?: string | null;
		highlightCustomer?: string | null;
		/**
		 * How long a car takes to glide from the tile it was on to the tile it
		 * is on now, in milliseconds.
		 *
		 * A running clock passes its tick length, so a car arrives just as the
		 * next snapshot lands and the motion is continuous. A paused clock
		 * passes a fixed step duration: sessions start paused and manual driving
		 * is the normal case, so 0 here would teleport a car a whole tile on
		 * every keystroke. Only reduced-motion legitimately reaches 0, and
		 * app.css already forces transitions to zero for that.
		 */
		moveMs?: number;
		onSelectCar?: (id: string) => void;
		/** Which renderer opens first; the live page passes 3d. */
		initialRenderer?: Renderer;
		/** localStorage key that remembers the chosen renderer. */
		storageKey?: string;
	}

	let {
		city,
		assignedCarIds,
		cars,
		orders,
		customers = [],
		tick = 0,
		winBackPrice = null,
		winBackPriceLoading = false,
		winBackPriceError = null,
		money = 0,
		disabled = false,
		onWinBack,
		onDriveTo,
		onBuildTile,
		buildGhost = null,
		disruptions = [],
		selectedCarId,
		highlightKitchen = null,
		highlightCustomer = null,
		moveMs = 0,
		onSelectCar,
		initialRenderer = 'current',
		storageKey = ''
	}: Props = $props();

	function initialRendererFor(fallback: Renderer, key: string): Renderer {
		if (!key || typeof localStorage === 'undefined') return fallback;
		try {
			const saved = localStorage.getItem(key);
			if (saved === '3d' || saved === 'current' || saved === 'pixi') return saved;
		} catch {
			// storage unavailable: fall back to the caller's default
		}
		return fallback;
	}
	let renderer = $state<Renderer>(untrack(() => initialRendererFor(initialRenderer, storageKey)));
	let pixiReady = $state(false);
	let pixiError = $state<string | null>(null);
	let threeReady = $state(false);
	let threeError = $state<string | null>(null);
	/** 3D is active unless it failed and fell back to the 2D tiles. */
	const is3d = $derived(renderer === '3d' && !threeError);
	const showFullPage = $derived((renderer === '3d' && !threeError) || (renderer === 'pixi' && !pixiError));

	function changeRenderer() {
		pixiReady = false;
		pixiError = null;
		threeReady = false;
		threeError = null;
		if (storageKey) {
			try {
				localStorage.setItem(storageKey, renderer);
			} catch {
				// storage unavailable: the choice lasts for this visit
			}
		}
	}

	function retry3d() {
		threeReady = false;
		threeError = null;
	}
	/**
	 * Full-page preview: the map card becomes a viewport overlay so the whole
	 * city fits at the largest tile size the window allows, instead of the
	 * dashboard size that reserves room for the HUD and side panels.
	 */
	let fullView = $state(false);

	/**
	 * Tile size adapts to the viewport so the whole dashboard fits without the
	 * player having to scroll to see their own car and controls at once. It is
	 * clamped so a very small window does not make tiles unreadable and a huge
	 * one does not push everything else off screen.
	 */
	let viewportH = $state(900);
	let viewportW = $state(1440);

	const TILE = $derived.by(() => {
		// In 3D the board is foreshortened vertically and reserves room for building tops
		// above row 0, so the same pixel budget shows a slightly larger tile.
		const rowsNeeded = is3d ? city.height * SIN + TOP_PAD : Math.max(city.height, 1);
		if (fullView) {
			const byHeight = Math.floor((viewportH - 96) / rowsNeeded);
			const byWidth = Math.floor((viewportW - 48) / Math.max(city.width, 1));
			// A 14px floor would overflow a phone: the whole city must fit here.
			return Math.max(8, Math.min(64, byHeight, byWidth));
		}
		const hudSpace = 415;
		const sidePanelSpace = viewportW >= 1024 ? 465 : 68;
		const byHeight = Math.floor((viewportH - hudSpace) / rowsNeeded);
		const byWidth = Math.floor((viewportW - sidePanelSpace) / Math.max(city.width, 1));
		return Math.max(14, Math.min(32, byHeight, byWidth));
	});

	/** Board box in CSS pixels: square tiles in 2D, the pitched 3D projection otherwise. */
	const boardSize = $derived(is3d ? boardBox(city.width, city.height, TILE) : { width: city.width * TILE, height: city.height * TILE });

	// Full page enlarges the GPU renderers, not the HTML fallbacks, so it closes
	// whenever neither WebGL view is active.
	$effect(() => {
		if (!showFullPage && fullView) fullView = false;
	});

	$effect(() => {
		if (!fullView) return;
		const previous = document.body.style.overflow;
		document.body.style.overflow = 'hidden';
		return () => { document.body.style.overflow = previous; };
	});

	function handleKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && fullView) {
			event.preventDefault();
			fullView = false;
		}
	}

	const rows = $derived(city.rows);
	const preparingKitchens = $derived(city.kitchens.filter((kitchen) => typeof kitchen.queueLength === 'number' && typeof kitchen.slots === 'number' && kitchen.slots > 0 && rows[kitchen.y]?.[kitchen.x] !== undefined && rows[kitchen.y]?.[kitchen.x] !== '?'));
	const plannedCar = $derived(cars.find(car => car.id === selectedCarId));
	const plannedSteps = $derived.by(() => {
		if (!plannedCar) return [];
		const points = [{ x: plannedCar.x, y: plannedCar.y }];
		for (const direction of plannedCar.queuedMoves ?? []) {
			const previous = points[points.length - 1];
			points.push({ x: previous.x + (direction === 'EAST' ? 1 : direction === 'WEST' ? -1 : 0), y: previous.y + (direction === 'SOUTH' ? 1 : direction === 'NORTH' ? -1 : 0) });
		}
		return points;
	});

	const visibleCustomers = $derived(customers.filter((customer) => {
		const ch = rows[customer.y]?.[customer.x];
		return ch === 'H' || ch === 'h' || (ch !== undefined && carIndex(ch) !== null);
	}));
	const customerAt = $derived(new Map(visibleCustomers.map((customer) => [`${customer.x},${customer.y}`, customer])));
	const disruptionOverlays = $derived.by(() => {
		const overlays: { id: string; x: number; y: number; kind: string; label: string }[] = [];
		const chargingTiles = new Set([...(city.chargers ?? []), ...(city.depots ?? [])].map(site => `${site.x},${site.y}`));
		for (const disruption of disruptions) {
			// The strike's kitchen arrives on the disruption; no city scan per overlay.
			const kitchen = disruption.kind === 'strike' ? disruption.kitchen : undefined;
			const tiles = kitchen ? [kitchen] : disruption.tiles;
			for (const tile of tiles) {
				const glyph = rows[tile.y]?.[tile.x];
				if (!glyph || glyph === '?') continue;
				if (disruption.kind === 'outage' && !chargingTiles.has(`${tile.x},${tile.y}`)) continue;
				overlays.push({ id: `${disruption.id}:${tile.x},${tile.y}`, x: tile.x, y: tile.y, kind: disruption.kind, label: `${disruptionName(disruption.kind)} at ${tile.x},${tile.y}, ends t${disruption.endTick}` });
			}
		}
		return overlays;
	});
	const ringClass = {
		green: 'border-emerald-700',
		amber: 'border-amber-600',
		red: 'border-red-700',
		churned: 'border-slate-500 border-dashed',
		unknown: 'border-transparent'
	};
	let winBackId = $state<string | null>(null);
	let winningBack = $state(false);
	let winBackError = $state<string | null>(null);
	const winBackCustomer = $derived(customers.find((customer) => customer.id === winBackId && customer.churned) ?? null);
	$effect(() => {
		if (winBackId && !winBackCustomer) winBackId = null;
	});

	function relationshipLabel(customer: Snapshot['customers'][number] | undefined): string {
		if (!customer) return '';
		if (customer.churned) {
			const countdown = customer.churnedUntil === null
				? 'return time unavailable'
				: `returns in ${Math.max(0, customer.churnedUntil - tick)} ticks`;
			return `${customer.name} — churned, ${countdown}`;
		}
		return customer.satisfaction === null ? customer.name : `${customer.name} — satisfaction ${Math.round(customer.satisfaction)}/100`;
	}

	async function winBack() {
		if (!winBackCustomer || !onWinBack || disabled || winningBack || winBackPrice === null || money < winBackPrice) return;
		winningBack = true;
		winBackError = null;
		try {
			await onWinBack(winBackCustomer.id);
			winBackId = null;
		} catch (error) {
			winBackError = error instanceof Error ? error.message : String(error);
		} finally {
			winningBack = false;
		}
	}

	// Only mark straight, uninterrupted road segments; intersections stay clear.
	function roadAt(x: number, y: number): boolean {
		return rows[y]?.[x] === '.';
	}

	function roadDirection(x: number, y: number): string {
		const north = roadAt(x, y - 1);
		const south = roadAt(x, y + 1);
		const east = roadAt(x + 1, y);
		const west = roadAt(x - 1, y);
		if (north && south && !east && !west) return 'road-vertical';
		if (east && west && !north && !south) return 'road-horizontal';
		return '';
	}

	/**
	 * Cars grouped by tile.
	 *
	 * A tile is not limited to one car any more: a depot holds any number,
	 * and a charger holds its own capacity.
	 * Rows can only draw one digit per tile, so a plain `map.set` per car
	 * silently made every car but the last unselectable — the glyph and the
	 * click target also disagreed about which car they meant.
	 */
	const carsAt = $derived.by(() => {
		const map = new Map<string, MapCar[]>();
		for (const c of cars) {
			const k = `${c.x},${c.y}`;
			const list = map.get(k);
			if (list) list.push(c);
			else map.set(k, [c]);
		}
		return map;
	});

	/**
	 * The move each car is currently animating: where it started and how long
	 * that move lasts.
	 *
	 * Deliberately non-reactive, and updated in an $effect rather than inside
	 * `drawn`. Writing to it from the derivation made the derivation depend on
	 * its own previous write: the second time Svelte evaluated it — which it may
	 * do more than once per change — every car looked stationary and every glide
	 * collapsed to zero.
	 *
	 * `ms` is stored, not recomputed, and that is the part that matters for a
	 * live stream. A single logical step now arrives as two renders: the
	 * mutation's own response, then the pushed frame for the same tick. The
	 * second render sees the car already at its new tile, so a freshly derived
	 * duration would be 0 — and setting `transition-duration: 0` on a running
	 * transition cancels it and snaps the car to the end, which is a visible
	 * teleport exactly like the bug this animation exists to prevent. Reusing
	 * the stored duration for an unchanged position leaves the transition alone.
	 */
	const lastMove = new Map<string, { x: number; y: number; ms: number }>();

	/**
	 * Longest a single catch-up glide may last. A hidden tab or a burst tick can
	 * move a car many tiles at once; without a cap the car would crawl across
	 * the map long after the state settled.
	 */
	const MAX_GLIDE_MS = 600;

	/**
	 * The cars to draw, one element per car keyed by id.
	 *
	 * They used to be glyphs painted inside the tile buttons, which meant a car
	 * could only ever sit on a tile boundary: every step was a discrete jump of
	 * a whole tile, and at 4x a poll advanced the clock six ticks at once so the
	 * car teleported six tiles. As their own absolutely-positioned elements they
	 * keep their identity across a move and can transition left/top, so a step
	 * reads as driving rather than as a redraw.
	 *
	 * Each entry carries the duration for *its own* move: a car that advanced
	 * three tiles gets three tiles' worth of glide (capped), because a single
	 * fixed duration would race across two tiles and crawl across half of one.
	 *
	 * Only the first car on a tile is painted: rows can carry one digit, and a
	 * depot holding four cars would otherwise stack four glyphs on one square.
	 * The others are still rendered (invisible) so that promoting one of them
	 * when the car in front drives off animates, instead of appearing in place.
	 */
	/**
	 * How long a car's current move should take, given where it was last
	 * painted and where it is now.
	 *
	 * Shared by `drawn` (which needs it for the style attribute) and the
	 * bookkeeping effect (which stores it), so the two can never disagree.
	 */
	function glideFor(
		prev: { x: number; y: number; ms: number } | undefined,
		c: MapCar
	): number {
		if (!prev) return 0; // first sight of this car: it appeared, it did not move
		const tiles = Math.max(Math.abs(c.x - prev.x), Math.abs(c.y - prev.y));
		// Already at the tracked tile: reuse the duration of the move that put
		// it there, so a repeat frame for the same tick does not cancel the
		// transition mid-flight (see lastMove).
		if (tiles === 0) return prev.ms;
		if (moveMs === 0) return 0;
		// The 3D scene only glides adjacent steps (never a shortcut across a block); its
		// DOM badge must snap on longer jumps so the number stays on the car.
		if (is3d && tiles > 1) return 0;
		return Math.min(moveMs * tiles, MAX_GLIDE_MS);
	}

	const drawn = $derived.by(() => {
		const out: {
			car: MapCar;
			digit: number;
			first: boolean;
			here: MapCar[];
			glideMs: number;
		}[] = [];
		const seen = new Set<string>();
		for (let i = 0; i < cars.length; i++) {
			const c = cars[i];
			const row = rows[c.y];
			// A car on an unexplored tile is not drawn at all: rows render '?'
			// there, and an overlay that leaked the position would make the fog
			// decorative rather than a gate.
			if (row === undefined || c.x < 0 || c.x >= row.length || row[c.x] === '?') continue;
			const k = `${c.x},${c.y}`;
			const first = !seen.has(k);
			seen.add(k);

			// A car seen for the first time is not moving: it just appeared, so
			// it must not glide in from wherever a same-numbered car used to be.
			const glideMs = glideFor(lastMove.get(c.id), c);

			out.push({ car: c, digit: i + 1, first, here: carsAt.get(k) ?? [c], glideMs });
		}
		return out;
	});

	// Remember what was just painted, for the next snapshot to compare against.
	// Built into a fresh map rather than clearing in place, because the stored
	// durations are derived from the previous entries.
	$effect(() => {
		const next = new Map<string, { x: number; y: number; ms: number }>();
		for (const c of cars) next.set(c.id, { x: c.x, y: c.y, ms: glideFor(lastMove.get(c.id), c) });
		lastMove.clear();
		for (const [k, v] of next) lastMove.set(k, v);
	});

	/**
	 * Coordinates of the order's two endpoints, so the player can see where the
	 * highlighted job actually goes rather than hunting for K and H markers.
	 */
	const highlightTiles = $derived.by(() => {
		const set = new Set<string>();
		if (highlightKitchen) {
			const k = city.kitchens.find((x) => x.id === highlightKitchen);
			if (k) set.add(`${k.x},${k.y}`);
		}
		if (highlightCustomer) {
			const c = city.customers.find((x) => x.id === highlightCustomer);
			if (c) set.add(`${c.x},${c.y}`);
		}
		return set;
	});

	type SiteState = { x: number; y: number; state: 'pending' | 'assigned' | 'carrying'; hasPending: boolean; fleetNumbers: number[] };

	// An endpoint can have several active orders; cargo in transit takes
	// precedence over an assignment still awaiting pickup.
	const siteStates = $derived.by(() => {
		const kitchens = new Map(city.kitchens.map((site) => [site.id, site]));
		const customers = new Map(city.customers.map((site) => [site.id, site]));
		const fleetNumbers = new Map(cars.map((car, index) => [car.id, index + 1]));
		const states = new Map<string, SiteState>();
		function mark(site: { x: number; y: number } | undefined, glyph: string, state: SiteState['state'], number: number | undefined) {
			if (!site) return;
			const ch = rows[site.y]?.[site.x];
			// Never draw an endpoint through fog or unrelated terrain. A car digit
			// can legitimately cover the site's own glyph.
			if (!ch || (ch !== glyph && carIndex(ch) === null)) return;
			const key = `${site.x},${site.y}`;
			let entry = states.get(key);
			if (!entry) {
				entry = { x: site.x, y: site.y, state, hasPending: state === 'pending', fleetNumbers: [] };
				states.set(key, entry);
			} else {
				if (state === 'pending') entry.hasPending = true;
				else if (state === 'carrying' || entry.state === 'pending') entry.state = state;
			}
			if (number !== undefined && !entry.fleetNumbers.includes(number)) entry.fleetNumbers.push(number);
		}
		for (const order of orders) {
			if (order.state === 'PENDING') {
				mark(customers.get(order.customer.id), 'H', 'pending', undefined);
				continue;
			}
			const state = order.state === 'PICKED_UP' ? 'carrying' : order.state === 'ASSIGNED' ? 'assigned' : null;
			if (!state) continue;
			const number = order.assignedCar ? fleetNumbers.get(order.assignedCar) : undefined;
			mark(kitchens.get(order.kitchen.id), 'K', state, state === 'assigned' ? number : undefined);
			mark(customers.get(order.customer.id), 'H', state, number);
		}
		for (const site of states.values()) site.fleetNumbers.sort((a, b) => a - b);
		return states;
	});

	function siteStatusLabel(site: SiteState | undefined): string {
		if (!site) return '';
		const status = site.state === 'carrying' ? 'order picked up' : site.state === 'assigned' ? 'assigned, awaiting pickup' : 'unassigned order';
		const pending = site.hasPending && site.state !== 'pending' ? ', unassigned order' : '';
		return `${status}${pending}${site.fleetNumbers.length ? `, fleet ${site.fleetNumbers.join(', ')}` : ''}`;
	}

	/** Top of a tile's ground rectangle, in board pixels; square tiles in 2D, pitched in 3D. */
	function rowTop(y: number): number {
		return is3d ? tileTop(y, TILE) : y * TILE;
	}

	const rowHeight = $derived(is3d ? tileHeight(TILE) : TILE);
	const pointAt = (x: number, y: number) => (is3d ? projectTile(x, y, TILE) : { x: x + 0.5, y: y + 0.5 });
	const highlightRects = $derived(
		[...highlightTiles].map((key) => {
			const [x, y] = key.split(',').map(Number);
			return { key, x, y };
		})
	);

	/** Tooltip text for a 3D tile under the pointer; mirrors the 2D tile and car titles. */
	function describeTile(x: number, y: number): string {
		const ch = rows[y]?.[x];
		if (ch === undefined) return '';
		const here = carsAt.get(`${x},${y}`) ?? [];
		if (here.length > 0) {
			const names = here
				.map((car) => `${car.name} (${car.state}${car.cargo.length ? ', carrying an order' : assignedCarIds.has(car.id) ? ', assigned to an order' : ''}${(car.towCooldownTicks ?? 0) > 0 ? `, resting ${car.towCooldownTicks ?? 0} ticks after a tow` : ''})`)
				.join(', ');
			return `${here.length} car${here.length === 1 ? '' : 's'} at ${x},${y}, ${names}${here.length > 1 ? ' — click to cycle' : ''}`;
		}
		const label = carIndex(ch) === null ? glyphStyle(ch).label : carGlyphStyle().label;
		const site = siteStates.get(`${x},${y}`);
		const customer = customerAt.get(`${x},${y}`);
		return `${label}${site ? ` — ${siteStatusLabel(site)}` : ''}${customer ? ` — ${relationshipLabel(customer)}` : ''} [${x},${y}]`;
	}

	function handleTile(x: number, y: number) {
		if (onBuildTile && !disabled) { onBuildTile(x, y); return; }
		if (onDriveTo && !disabled && !(carsAt.get(`${x},${y}`)?.length)) { onDriveTo(x, y); return; }
		const here = carsAt.get(`${x},${y}`);
		if (!here || here.length === 0 || !onSelectCar) return;
		// Several cars on one depot tile: clicking cycles through them, starting
		// from the one after the current selection. Picking the first one always
		// would make the cars behind it reachable only by clicking blind.
		const i = here.findIndex((c) => c.id === selectedCarId);
		onSelectCar(here[(i + 1) % here.length].id);
	}

	// Track the viewport so TILE can adapt. A fixed tile size clipped the
	// controls below the map on shorter screens.
	$effect(() => {
		if (typeof window === 'undefined') return;
		const sync = () => {
			viewportH = window.innerHeight;
			viewportW = window.innerWidth;
		};
		sync();
		window.addEventListener('resize', sync);
		return () => window.removeEventListener('resize', sync);
	});
</script>

<svelte:window onkeydown={handleKeydown} />

<div
	class="rounded-lg border border-edge-strong bg-[var(--color-map)] p-3 {fullView
		? 'fixed inset-0 z-[60] flex flex-col overflow-auto rounded-none border-0'
		: ''}"
	role={fullView ? 'region' : undefined}
	aria-label={fullView ? 'Full page city map' : undefined}
>
	<div class="mb-3 flex flex-wrap items-center gap-2 text-xs text-muted">
		<label class="flex min-h-11 items-center gap-2">
			Map renderer
			<select class="db-input min-h-11" bind:value={renderer} onchange={changeRenderer}>
				<option value="3d">3D city</option>
				<option value="current">2D tiles</option>
				<option value="pixi">2D PixiJS prototype</option>
			</select>
		</label>
		{#if showFullPage}
			<button
				type="button"
				class="min-h-11 rounded-lg border border-edge-strong px-3 font-semibold text-body"
				aria-pressed={fullView}
				onclick={() => (fullView = !fullView)}
			>
				{fullView ? 'Exit full page (Esc)' : 'Full page'}
			</button>
		{/if}
		{#if renderer === '3d'}
			<span role="status">{threeError ? `3D unavailable: ${threeError} Showing 2D tiles.` : threeReady ? '3D city · click a tile to drive or build' : 'Loading the 3D city…'}</span>
			{#if threeError}
				<button type="button" class="min-h-11 rounded-lg border border-edge-strong px-3 font-semibold text-body" onclick={retry3d}>Try 3D again</button>
			{/if}
		{:else if renderer === 'pixi'}
			<span role="status">{pixiError ? `PixiJS unavailable: ${pixiError} 2D tiles remain active.` : pixiReady ? 'WebGL terrain + vehicles · existing controls' : 'Loading PixiJS; 2D tiles remain active…'}</span>
		{/if}
	</div>
	<div
		class="relative {fullView ? 'mx-auto my-auto' : 'mx-auto'}"
		style="width: {boardSize.width}px; height: {boardSize.height}px;"
	>
		{#if is3d}
			<Board3D
				{city}
				{cars}
				tile={TILE}
				{moveMs}
				describe={describeTile}
				onready={() => (threeReady = true)}
				onerror={(message) => {
					threeReady = false;
					threeError = message;
				}}
				ontileclick={handleTile}
			/>
		{/if}
		{#if renderer === 'pixi' && !pixiError}
			<PixiMap {city} {cars} tile={TILE} {moveMs} onready={() => { pixiReady = true; }} onerror={(message) => { pixiReady = false; pixiError = message; }} />
		{/if}
		{#if !is3d}
			{#each rows as row, y (y)}
				{#each [...row] as ch, x (x)}
					{@const ci = carIndex(ch)}
					{@const style = ci === null ? glyphStyle(ch) : carGlyphStyle()}
					{@const here = carsAt.get(`${x},${y}`) ?? []}
					{@const highlighted = highlightTiles.has(`${x},${y}`)}
					{@const site = siteStates.get(`${x},${y}`)}
					{@const customer = customerAt.get(`${x},${y}`)}
					{@const siteState = site?.state}
					{@const flush = ci !== null || ch === '.' || ch === 'L' || ch === ',' || ch === 'X' || ch === 'D' || ch === 'C' || ch === 'K' || ch === 'H' || ch === 'h' || ch === 'B' || ch === '#' || ch === '?'}
					<button
						type="button"
						class="absolute flex items-center justify-center text-[12px] leading-none transition-[filter] hover:brightness-150 {flush
							? 'rounded-none'
							: 'rounded-[3px]'} {style.cls} {highlighted ? 'ring-2 ring-[var(--color-body)] z-10' : ''} {ch === 'B' ? 'roof' : ''} {ch === '#' ? 'water' : ''} {ch === ',' ? 'ground' : ''} {ch === '?' ? 'fog' : ''} {ch === 'X' ? 'works' : ''} {ch === '.' ? roadDirection(x, y) : ''}"
						style="left: {x * TILE}px; top: {y * TILE}px; width: {flush ? TILE : TILE - 1}px; height: {flush
							? TILE
							: TILE - 1}px; background-position: {-x * TILE}px {-y * TILE}px; {ch === 'B' ? `border-top: ${rows[y - 1]?.[x] === 'B' ? 0 : 1}px solid var(--color-roof-edge); border-right: ${row[x + 1] === 'B' ? 0 : 1}px solid var(--color-roof-edge); border-bottom: ${rows[y + 1]?.[x] === 'B' ? 0 : 1}px solid var(--color-roof-edge); border-left: ${row[x - 1] === 'B' ? 0 : 1}px solid var(--color-roof-edge);` : ''}"
						title="{style.label}{site ? ` — ${siteStatusLabel(site)}` : ''}{customer ? ` — ${relationshipLabel(customer)}` : ''} [{x},{y}]"
						aria-label="{style.label} at {x},{y}{site ? `, ${siteStatusLabel(site)}` : ''}{customer ? `, ${relationshipLabel(customer)}` : ''}"
						disabled={disabled || (here.length === 0 && !onDriveTo && !onBuildTile)}
						tabindex={-1}
						class:pixi-terrain={pixiReady}
						onclick={() => handleTile(x, y)}
					>
						{#if ch === 'K' || ch === 'H' || ch === 'D' || ch === 'C' || ch === 'h'}
							<span class="h-full w-full p-px {ch === 'h' ? 'text-[var(--color-customer)]' : 'text-white'} {siteState === 'carrying' ? 'drop-shadow-[0_0_4px_#f59e0b]' : siteState === 'assigned' ? 'drop-shadow-[0_0_4px_#0284c7]' : siteState === 'pending' ? 'drop-shadow-[0_0_4px_#dc2626]' : ''}"><MapIcon kind={ch} /></span>
						{/if}
						{#if ch === 'L'}<span class="h-full w-full p-px text-teal-900"><MapIcon kind="L" /></span>{/if}
					</button>
				{/each}
			{/each}
		{/if}
		{#if is3d}
			{#each highlightRects as rect (rect.key)}
				<div
					class="pointer-events-none absolute z-10 rounded-[3px] ring-2 ring-[var(--color-body)]"
					style="left: {rect.x * TILE}px; top: {rowTop(rect.y)}px; width: {TILE}px; height: {rowHeight}px;"
					aria-hidden="true"
				></div>
			{/each}
		{/if}
		{#if plannedCar}
			<svg
				class="pointer-events-none absolute inset-0 h-full w-full"
				aria-label="Planned route and numbered stops"
				role="img"
				viewBox={is3d ? `0 0 ${boardSize.width} ${boardSize.height}` : `0 0 ${city.width} ${city.height}`}
			>
				<polyline
					points={plannedSteps.map((step) => { const p = pointAt(step.x, step.y); return `${p.x},${p.y}`; }).join(' ')}
					fill="none"
					stroke="var(--db-accent)"
					stroke-width={is3d ? 3 : 0.13}
				/>
				{#each plannedCar.stops ?? [] as stop, i}
					{@const p = pointAt(stop.x, stop.y)}
					<circle cx={p.x} cy={p.y} r={is3d ? 7 : 0.35} fill="white" stroke="var(--db-accent)" stroke-width={is3d ? 1.5 : 0.08} />
					<text x={p.x} y={p.y + (is3d ? 3.5 : 0.15)} text-anchor="middle" font-size={is3d ? 10 : 0.45}>{i + 1}</text>
				{/each}
			</svg>
		{/if}

		<!-- The car layer. Sits above the terrain and below nothing, so a car
		     parked on a kitchen still reads as a car. -->
		<div class="pointer-events-none absolute inset-0">
			{#each drawn as d (d.car.id)}
				{@const car = d.car}
				{@const selected = d.here.some((c) => c.id === selectedCarId)}
				{@const carrying = d.here.some((c) => c.cargo.length > 0)}
				{@const assigned = !carrying && d.here.some((c) => assignedCarIds.has(c.id))}
				<!-- Hidden cars retain their elements so promotion still animates. -->
				<button
					type="button"
					class="absolute flex items-center justify-center rounded-[3px] bg-[#1e1b4b] text-[12px] leading-none font-bold text-white {d.first
						? 'pointer-events-auto'
						: 'invisible'} {selected
						? 'z-20 ring-2 ring-[var(--db-accent)] ring-offset-1 ring-offset-[var(--color-map)]'
						: 'z-10'} {carrying ? 'drop-shadow-[0_0_4px_#f59e0b]' : assigned ? 'drop-shadow-[0_0_4px_#0284c7]' : ''}"
					style="left: {car.x * TILE}px; top: {rowTop(car.y)}px; width: {TILE}px; height: {rowHeight}px; transition: left {d.glideMs}ms linear, top {d.glideMs}ms linear;"
					class:pixi-car={pixiReady}
					class:board3d-car={is3d}
					title="{d.here.map((c) => `${c.name} (${c.state}${c.cargo.length ? ', carrying an order' : assignedCarIds.has(c.id) ? ', assigned to an order' : ''}${(c.towCooldownTicks ?? 0) > 0 ? `, resting ${c.towCooldownTicks ?? 0} ticks after a tow` : ''})`).join(', ')}{d.here.length > 1
						? ` — ${d.here.length} cars here; click to cycle`
						: ''} [{car.x},{car.y}]"
					aria-label="{d.here.length} car{d.here.length === 1
						? ''
						: 's'} at {car.x},{car.y}, {d.here
						.map((c) => `${c.name}${c.cargo.length ? ' (carrying an order)' : assignedCarIds.has(c.id) ? ' (assigned to an order)' : ''}${(c.towCooldownTicks ?? 0) > 0 ? ` (resting ${c.towCooldownTicks ?? 0} ticks after a tow)` : ''}`)
						.join(', ')}{siteStates.has(`${car.x},${car.y}`) ? `; location: ${siteStatusLabel(siteStates.get(`${car.x},${car.y}`))}` : ''}"
					tabindex={d.first ? 0 : -1}
					onclick={() => handleTile(car.x, car.y)}
				>
					<span class="h-full w-full p-px" class:text-[var(--color-danger)]={car.state === 'STRANDED'}><MapIcon kind={car.className.toLowerCase()} /></span>
					{#if car.autoRun}<span class="absolute -top-2 left-0 rounded bg-[var(--db-solid)] px-0.5 text-[8px] text-white" aria-label="Auto-run enabled">AUTO</span>{/if}
					{#if carrying || assigned}
						<span class="absolute -top-0.5 -left-0.5 h-1.5 w-1.5 rounded-full ring-1 {carrying ? 'bg-amber-300 ring-amber-900' : 'bg-sky-300 ring-sky-900'}" aria-hidden="true"></span>
					{/if}
					<span class="absolute -right-1 -bottom-1 rounded-full bg-[#1e1b4b] px-0.5 text-[9px] leading-none text-white">{d.digit}</span>
					{#if d.first && d.here.length > 1}
						<span
							class="absolute -top-0.5 -right-0.5 rounded-full bg-[#1e1b4b] px-1 text-[11px] font-bold text-white"
							>×{d.here.length}</span
						>
					{/if}
				</button>
			{/each}
		</div>
		<!-- Rings stay visible over cars; a churned home's action remains reachable. -->
		<div class="pointer-events-none absolute inset-0 z-30">
			{#each visibleCustomers as customer (customer.id)}
				{@const tone = satisfactionTone(customer.satisfaction, customer.churned)}
				{#if tone !== 'unknown'}
					{#if customer.churned}
						<button
							type="button"
							class="pointer-events-auto absolute rounded-full border-2 {ringClass[tone]}"
							style="left: {customer.x * TILE}px; top: {rowTop(customer.y)}px; width: {TILE}px; height: {rowHeight}px;"
							title={relationshipLabel(customer)}
							aria-label="Win back {relationshipLabel(customer)}"
							onclick={() => { winBackId = customer.id; winBackError = null; }}
						></button>
					{:else}
						<span
							class="absolute rounded-full border-2 {ringClass[tone]}"
							style="left: {customer.x * TILE}px; top: {rowTop(customer.y)}px; width: {TILE}px; height: {rowHeight}px;"
							aria-hidden="true"
							data-satisfaction={tone}
						></span>
					{/if}
				{/if}
			{/each}
		</div>
		<!-- Keep endpoint status visible even when a vehicle covers its tile. -->
		<div class="pointer-events-none absolute inset-0 z-30" aria-hidden="true">
			{#each [...siteStates.values()] as site (`${site.x},${site.y}`)}
				<span class="absolute h-1.5 w-1.5 rounded-full ring-1 {site.state === 'carrying' ? 'bg-amber-300 ring-amber-900 drop-shadow-[0_0_4px_#f59e0b]' : site.state === 'assigned' ? 'bg-sky-300 ring-sky-900 drop-shadow-[0_0_4px_#0284c7]' : 'bg-red-500 ring-red-900 drop-shadow-[0_0_4px_#dc2626]'}" style="left: {(site.x + 1) * TILE - 4}px; top: {rowTop(site.y) - 2}px;"></span>
				{#if site.hasPending && site.state !== 'pending'}
					<span class="absolute h-1.5 w-1.5 rounded-full bg-red-500 ring-1 ring-red-900 drop-shadow-[0_0_4px_#dc2626]" style="left: {site.x * TILE - 2}px; top: {rowTop(site.y) - 2}px;"></span>
				{/if}
				{#if site.fleetNumbers.length}
					<span class="absolute whitespace-nowrap rounded-sm bg-[#1e1b4b] px-0.5 text-[9px] leading-none font-bold tabular-nums text-white" style="left: {(site.x + 1) * TILE - 2}px; top: {rowTop(site.y) + rowHeight - 5}px; transform: translateX(-50%);">{site.fleetNumbers.join(',')}</span>
				{/if}
			{/each}
		</div>
		<div class="pointer-events-none absolute inset-0 z-30">
			{#each preparingKitchens as kitchen (kitchen.id)}
				<span role="img" class="absolute rounded-sm bg-white px-0.5 text-[9px] font-semibold leading-none tabular-nums text-[var(--color-kitchen)] ring-1 ring-[var(--color-kitchen)]" style="left: {kitchen.x * TILE}px; top: {rowTop(kitchen.y) + rowHeight - 7}px;" title="{kitchen.name}: {kitchen.queueLength} preparing / {kitchen.slots} slots" aria-label="{kitchen.name}: {kitchen.queueLength} preparing / {kitchen.slots} slots">{kitchen.queueLength}/{kitchen.slots}</span>
			{/each}
		</div>
		<div class="pointer-events-none absolute inset-0 z-30">
			{#each disruptionOverlays as overlay (overlay.id)}
				<span role="img" aria-label={overlay.label} title={overlay.label} data-disruption={overlay.kind} class="absolute flex items-center justify-center text-[11px] font-bold {overlay.kind === 'storm' ? 'bg-sky-900/25 ring-1 ring-inset ring-sky-800/50' : overlay.kind === 'festival' ? 'bg-fuchsia-400/25 ring-1 ring-inset ring-fuchsia-700/60' : 'rounded-sm bg-amber-100 text-amber-950 ring-1 ring-amber-800'}" style="left: {overlay.x * TILE}px; top: {rowTop(overlay.y)}px; width: {TILE}px; height: {rowHeight}px;">
					{overlay.kind === 'outage' ? 'ϟ×' : overlay.kind === 'strike' ? '⏸' : overlay.kind === 'festival' ? '✦' : ''}
				</span>
			{/each}
		</div>
		{#if buildGhost}
			<div role="img" aria-label="Build preview: {buildGhost.kind} at {buildGhost.x},{buildGhost.y}, {buildGhost.valid === null ? 'checking' : buildGhost.valid ? 'valid' : 'invalid'}" class="pointer-events-none absolute z-40 flex items-center justify-center border-2 border-dashed text-[10px] font-bold {buildGhost.valid === null ? 'border-slate-800 bg-slate-100/80 text-slate-950' : buildGhost.valid ? 'border-emerald-800 bg-emerald-100/80 text-emerald-950' : 'border-red-800 bg-red-100/80 text-red-950'}" style="left: {buildGhost.x * TILE}px; top: {rowTop(buildGhost.y)}px; width: {TILE}px; height: {rowHeight}px;">
				{BUILD_KINDS.find(option => option.kind === buildGhost.kind)?.glyph}
			</div>
		{/if}
	</div>

	<div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted">
		<span class="flex items-center gap-1">
			<span class="inline-block h-3 w-3 rounded-[2px] bg-[var(--color-road)]" aria-hidden="true"></span>road
		</span>
		{#if rows.some((row) => row.includes('L'))}
			<span class="flex items-center gap-1">
				<span class="inline-block h-4 w-4 rounded-[2px] bg-teal-100 text-teal-900" aria-hidden="true"><MapIcon kind="L" /></span>bike lane · lane-access vehicles only
			</span>
		{/if}
		<span class="flex items-center gap-1">
			<span class="inline-block h-3 w-3 rounded-[2px] bg-[var(--color-ground)]" aria-hidden="true"></span>ground&nbsp;(2⚡)
		</span>
		<span class="flex items-center gap-1">
			<span class="inline-block h-3 w-3 rounded-[2px] bg-[var(--color-water)]" aria-hidden="true"></span>water
		</span>
		{#each [{ kind: 'D', label: 'depot', color: 'bg-[var(--color-depot)] text-white' }, { kind: 'C', label: 'charger', color: 'bg-[var(--color-charger)] text-white' }, { kind: 'K', label: 'kitchen', color: 'bg-[var(--color-kitchen)] text-white' }, { kind: 'H', label: 'customer waiting', color: 'bg-[var(--color-customer)] text-white' }, { kind: 'h', label: 'house, nobody home', color: 'bg-[var(--color-customer)]/20 text-[var(--color-customer)]' }] as item (item.kind)}
			<span class="flex items-center gap-1">
				<span class="inline-block h-4 w-4 rounded-[2px] p-px {item.color}" aria-hidden="true"><MapIcon kind={item.kind} /></span>{item.label}
			</span>
		{/each}
		<span class="flex items-center gap-1">
			<span class="inline-block h-3 w-3 rounded-[2px] bg-[var(--color-building)]" aria-hidden="true"></span>building
		</span>
		<span class="flex items-center gap-1">
			<span class="fog inline-block h-3 w-3" aria-hidden="true"></span>unexplored
		</span>
		<span class="flex items-center gap-1">
			<span
				class="inline-flex h-4 w-4 items-center justify-center rounded-[2px] bg-[#1e1b4b] p-px text-white"
				aria-hidden="true"><MapIcon kind="van" /></span
			>car
		</span>
		<span class="flex items-center gap-1">
			<span class="h-2 w-2 rounded-full bg-red-500 ring-1 ring-red-900" aria-hidden="true"></span>unassigned order
		</span>
		<span class="flex items-center gap-1">
			<span class="h-2 w-2 rounded-full bg-sky-300 ring-1 ring-sky-900" aria-hidden="true"></span>assigned, awaiting pickup
		</span>
		<span class="flex items-center gap-1">
			<span class="h-2 w-2 rounded-full bg-amber-300 ring-1 ring-amber-900" aria-hidden="true"></span>order picked up
		</span>
		{#if disruptions.some((disruption) => disruption.kind === 'closure')}
			<span class="flex items-center gap-1 text-[var(--color-warn)]">
				<span class="inline-flex h-3.5 w-3.5 items-center justify-center rounded-[2px] bg-[var(--color-warn)]/40 text-[11px] font-bold text-ink" aria-hidden="true"
					>X</span
				>works
			</span>
		{/if}
		<span class="ml-auto">{city.hiddenTiles} tiles still dark</span>
	</div>
	{#if visibleCustomers.some((customer) => customer.satisfaction !== null || customer.churned)}
		<p class="mt-2 text-xs text-muted">
			Customer rings: <span class="text-emerald-800">green ≥60</span> · <span class="text-amber-800">amber 30–59</span> · <span class="text-red-800">red &lt;30</span> · grey dashed = churned (click to win back).
		</p>
	{/if}
	{#if preparingKitchens.length > 0}
		<ul class="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted" aria-label="Kitchen preparation queues">
			{#each preparingKitchens as kitchen (kitchen.id)}
				<li>{kitchen.name}: {kitchen.queueLength} preparing / {kitchen.slots} slots</li>
			{/each}
		</ul>
	{/if}

	{#if disruptions.length > 0}
		<ul class="mt-2 space-y-1 border-t border-edge pt-2 text-xs text-muted" aria-label="Active map disruptions">
			{#each disruptions as disruption (disruption.id)}
				<li>{disruptionName(disruption.kind)} · {disruptionArea(disruption)} · ends in {Math.max(0, disruption.endTick - tick)} ticks</li>
			{/each}
		</ul>
	{/if}
</div>

{#if winBackCustomer}
	<Modal title="Win back {winBackCustomer.name}?" onclose={() => { if (!winningBack) winBackId = null; }}>
		<p class="text-sm text-muted">{relationshipLabel(winBackCustomer)}.</p>
		{#if winBackPriceLoading}
			<p class="mt-2 text-sm text-muted" role="status">Loading win-back price…</p>
		{:else if winBackPrice === null}
			<p class="mt-2 text-sm text-muted" role="status">{winBackPriceError ?? 'Win-back price unavailable. No purchase can be made.'}</p>
		{:else if money < winBackPrice && onWinBack}
			<p class="mt-2 text-sm text-muted">Not enough cash to win this customer back.</p>
		{/if}
		{#if !onWinBack}<p class="mt-2 text-sm text-muted">This city is read-only.</p>{/if}
		{#if winBackError}<p class="mt-2 text-sm text-[var(--db-danger)]" role="alert">{winBackError}</p>{/if}
		<div class="mt-4 flex flex-wrap gap-2">
			<Button variant="secondary" disabled={winningBack} onclick={() => (winBackId = null)}>Not now</Button>
			{#if onWinBack}
				<Button disabled={disabled || winningBack || winBackPriceLoading || winBackPrice === null || money < winBackPrice} onclick={winBack}>
					{winningBack ? 'Winning back…' : winBackPrice === null ? 'Win back' : `Win back ($${winBackPrice})`}
				</Button>
			{/if}
		</div>
	</Modal>
{/if}

<style>
	.roof {
		background-image: repeating-linear-gradient(135deg, transparent 0 7px, rgb(255 255 255 / 0.1) 7px 8px);
	}
	.water {
		background-image: repeating-linear-gradient(170deg, transparent 0 12px, rgb(255 255 255 / 0.22) 12px 13px, transparent 13px 20px);
	}
	.ground {
		background-image: radial-gradient(rgb(142 118 78 / 0.2) 0.7px, transparent 1px);
		background-size: 8px 8px;
	}
	.fog {
		background-color: #d7dfea;
		background-image: repeating-linear-gradient(135deg, transparent 0 14px, rgb(126 144 168 / 0.1) 14px 15px, transparent 15px 28px);
	}
	.works {
		background-image: repeating-linear-gradient(135deg, transparent 0 3px, rgb(146 64 14 / 0.45) 3px 5px);
	}
	.road-vertical::after, .road-horizontal::after {
		content: '';
		position: absolute;
		background: var(--color-road-marking);
		border-radius: 1px;
	}
	.road-vertical::after { width: 1px; height: 40%; }
	.road-horizontal::after { width: 40%; height: 1px; }
	.pixi-terrain { opacity: 0; }
	.pixi-car { background: transparent; }
	.pixi-car > span:first-child { visibility: hidden; }
	/* The 3D canvas draws the cars; the DOM button keeps its digit, AUTO and markers. */
	.board3d-car { background: transparent; }
	.board3d-car > span:first-child { visibility: hidden; }
</style>
