// Per-car delivery estimates for the assignment decision.
//
// Assignment is the player's only real decision, so the order list has to say
// what a candidate car would actually cost before the click. The server owns
// the truth (it routes closure-aware and prices ground tiles); this is the
// client's own shortest-path quote over the glyph grid it was sent. It exists
// to surface the two failures a player otherwise cannot see before clicking:
// "this car cannot make the deadline" and "this car cannot make the round trip
// on its battery".
//
// It deliberately under-quotes rather than over-quotes. An estimate that
// frightens the player off a workable assignment is worse than one that stays
// quiet, and the deadline the server already quoted includes slack. Two
// surcharges are therefore left out: closure detours the client cannot see
// coming, and the city's ground surcharge, which is not in the schema.

import { carIndex, glyphStyle } from './glyphs';

/** The slice of the snapshot the estimate needs. */
export interface EstimateCity {
	width: number;
	height: number;
	/** Row-major glyphs. A digit means a car stands there, not that terrain is unknown. */
	rows: string[];
}

export interface EstimateCar {
	x: number;
	y: number;
	battery: number;
	/** Battery per tile for this class, from carClasses. */
	stepCost: number;
}

export interface CarQuote {
	/** Ticks to reach the kitchen. Null when no route exists. */
	pickup: number | null;
	/** Ticks from kitchen to customer. Null when no route exists. */
	delivery: number | null;
	/** Tick the job would finish if the car started now. */
	eta: number | null;
	/** Ticks the finish lands past the deadline; negative is spare time. */
	slack: number | null;
	/** Battery the round trip spends, road tiles only. Null when unreachable. */
	batteryCost: number | null;
	/** True when the round trip clearly exceeds the car's current charge. */
	batteryShort: boolean;
}

const DIRS = [
	[0, -1],
	[0, 1],
	[1, 0],
	[-1, 0]
] as const;

/**
 * Shortest route length in ticks from `from` to `to`.
 *
 * One tick per tile entered, which is how the engine advances a car and so the
 * same clock the order's deadline was quoted against. Null when the
 * destination is unreachable or off-grid.
 */
export function routeTicks(city: EstimateCity, from: { x: number; y: number }, to: { x: number; y: number }): number | null {
	const { width, height, rows } = city;
	if (width <= 0 || height <= 0) return null;
	const inside = (x: number, y: number) => x >= 0 && y >= 0 && x < width && y < height;
	if (!inside(from.x, from.y) || !inside(to.x, to.y)) return null;

	// A digit is a car sitting on a tile; `rows` replaced the terrain character,
	// but a car could only be standing on something passable.
	const passableAt = (x: number, y: number) => {
		const ch = rows[y]?.[x];
		if (ch === undefined) return false;
		return carIndex(ch) !== null || glyphStyle(ch).passable;
	};
	if (!passableAt(to.x, to.y)) return null;

	const start = from.y * width + from.x;
	const goal = to.y * width + to.x;
	if (start === goal) return 0;

	// Flat typed buffers: no per-tile object, and the shipped maps are ~850
	// tiles while this runs once per candidate car.
	const dist = new Int32Array(width * height).fill(-1);
	const queue = new Int32Array(width * height);
	let head = 0;
	let tail = 0;
	dist[start] = 0;
	queue[tail++] = start;

	while (head < tail) {
		const index = queue[head++];
		const x = index % width;
		const y = (index - x) / width;
		for (const [dx, dy] of DIRS) {
			const nx = x + dx;
			const ny = y + dy;
			if (!inside(nx, ny) || !passableAt(nx, ny)) continue;
			const next = ny * width + nx;
			if (dist[next] !== -1) continue;
			dist[next] = dist[index] + 1;
			if (next === goal) return dist[next];
			queue[tail++] = next;
		}
	}
	return null;
}

/**
 * quoteCar answers "what would this car cost me" for one order.
 *
 * `readyTick` and `deadlineTick` come from the order, `tick` is the clock now.
 * Waiting for kitchen preparation is part of the ETA, so a preparing order does
 * not look artificially early.
 */
export function quoteCar(options: {
	city: EstimateCity;
	car: EstimateCar;
	tick: number;
	kitchen: { x: number; y: number };
	customer: { x: number; y: number };
	readyTick: number;
	deadlineTick: number;
}): CarQuote {
	const { city, car, tick, kitchen, customer, readyTick, deadlineTick } = options;
	const pickup = routeTicks(city, car, kitchen);
	const delivery = routeTicks(city, kitchen, customer);
	if (pickup === null || delivery === null) {
		return { pickup, delivery, eta: null, slack: null, batteryCost: null, batteryShort: false };
	}
	const depart = Math.max(tick + pickup, readyTick);
	const eta = depart + delivery;
	// Road-tile cost only, so this is a floor the engine may exceed on ground.
	const batteryCost = (pickup + delivery) * car.stepCost;
	return {
		pickup,
		delivery,
		eta,
		slack: eta - deadlineTick,
		batteryCost,
		batteryShort: batteryCost > car.battery
	};
}

/**
 * A one-line verdict for the candidate car, or null when it looks workable.
 *
 * Exported because OrdersPanel renders it and a future test needs to assert the
 * precedence (unreachable beats late beats battery): three branches that must
 * stay in this order are not a one-expression wrapper.
 */
export function quoteWarning(quote: CarQuote): { text: string; tone: 'danger' | 'warn' } | null {
	if (quote.eta === null) return { text: 'no route to this order', tone: 'danger' };
	if (quote.slack !== null && quote.slack > 0) {
		return { text: quote.slack === 1 ? 'late by 1 tick' : `late by ${quote.slack} ticks`, tone: 'danger' };
	}
	if (quote.batteryShort && quote.batteryCost !== null) {
		return { text: `round trip needs ${quote.batteryCost} battery`, tone: 'warn' };
	}
	return null;
}
