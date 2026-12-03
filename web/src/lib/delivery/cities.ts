import type { CityInfo, CityStatus, CityView } from './api';

/** The catalogue fields that decide what a player may do with a city. */
export type CityAccess = Pick<CityInfo, 'status' | 'ownedByMe'> &
	Partial<Pick<CityInfo, 'builtin' | 'ownerless'>>;

/** Human label for the lifecycle enum. */
export function statusLabel(status: CityStatus): 'Draft' | 'Published' {
	return status === 'DRAFT' ? 'Draft' : 'Published';
}

/** A draft is visible only to its owner; the server already filtered the list. */
export function isDraft(city: CityAccess): boolean {
	return city.status === 'DRAFT';
}

export function isPublished(city: CityAccess): boolean {
	return city.status === 'PUBLISHED';
}

/** Published cities are playable by anyone; a draft only by its owner. */
export function canPlayCity(city: CityAccess): boolean {
	return isPublished(city) || city.ownedByMe;
}

/** Owners edit their own cities; shipped and legacy ownerless cities are the admin path. */
export function canEditCity(city: CityAccess): boolean {
	return city.ownedByMe || requiresAdminKey(city);
}

/** Shipped and legacy unowned cities need the admin key for edit/delete. */
export function requiresAdminKey(city: CityAccess): boolean {
	return !city.ownedByMe && (city.builtin === true || city.ownerless === true);
}

/** Only an owner publishes, and only from DRAFT. */
export function canPublishCity(city: CityAccess): boolean {
	return city.ownedByMe && isDraft(city);
}

/** Owners may delete their own city; shipped/legacy rows are the admin path. */
export function canDeleteCity(city: CityAccess): boolean {
	return city.ownedByMe || requiresAdminKey(city);
}

/** Stable id order for a picker or catalogue grid. */
export function sortCities<T extends { id: string }>(cities: T[]): T[] {
	return [...cities].sort((a, b) => a.id.localeCompare(b.id));
}

/** Pretty JSON for the authoring textarea; empty string for unserialisable input. */
export function formatCityJSON(value: unknown): string {
	return JSON.stringify(value, null, 2) ?? '';
}

/** Parse editor text without throwing, so the textarea can retain the user's input. */
export function parseCityJSON(text: string): { value: unknown; error: null } | { value: null; error: string } {
	try {
		return { value: JSON.parse(text), error: null };
	} catch (error) {
		return { value: null, error: error instanceof Error ? error.message : String(error) };
	}
}

/** Pretty-print a server-returned config document; keep malformed input as-is. */
export function formatCityConfigText(raw: string): string {
	const parsed = parseCityJSON(raw);
	return parsed.error ? raw : formatCityJSON(parsed.value);
}

/**
 * A small, fully valid starter city. The id is the API handle; the display name
 * is deliberately separate so renaming a city does not move it.
 */
export function starterCityConfig(name = 'New city'): Record<string, unknown> {
	return {
		name,
		schema_version: 11,
		tick_ms: 600,
		ground_extra_step_cost: 1,
		ticks_per_month: 600,
		max_events: 500,
		max_reputation: 5,
		autosave_ticks: 60,
		starting_money: 0,
		width: 5,
		height: 5,
		layout: ['.....', '.....', '..D..', '.....', '.....'],
		legend: { '.': 'road', D: 'depot' },
		items: {},
		kitchens: [],
		customers: [],
		depots: [{ id: 'home', pos: { x: 2, y: 2 } }],
		chargers: [],
		initial_cars: [],
		car_classes: {},
		districts: {},
		orders: {
			min_spawn_gap_ticks: 12,
			reward_base: {},
			reward_bulk_base: 0.6,
			reward_bulk_per_box: 0.4,
			expire_fine_divisor: 4,
			min_route_ticks: 5,
			min_deadline_ticks: 10,
			unreachable_leg_ticks: 20,
			distance_bonus_per_tile: 3,
			late_pay_multiplier: 0.6,
			force_first_order_at_tick: 0
		},
		order_kinds: {
			standard: {
				weight: { base: 40, per_p: 0, min: 40, max: 40 },
				min_size: 1, max_size: 3, deadline_mult: 1, pay_mult: 1
			}
		},
		pressure: {
			alpha_per_month: 0.25,
			max_spawns_per_tick: 3,
			curves: {
				target_per_customer: { base: 0.6, per_p: 0.04, min: 0.6, max: 3 },
				cooldown_scale: { base: 1, per_p: -0.045, min: 0.01, max: 1 },
				deadline_slack: { base: 3, per_p: -0.1, min: 2.6, max: 3 },
				reward_multiplier: { base: 1, per_p: 0.2, min: 1, max: 1.8 },
				cost_multiplier: { base: 1, per_p: 0.06, min: 1, max: 5 },
				disruption_rate: { base: 0, per_p: 0.1, min: 0, max: 3 }
			}
		},
		fleet: { tow_fee_per_tile: 2, tow_fee_min: 25, tow_cooldown_ticks: 20, tow_cooldown_growth: 10 },
		charging: {
			depot_rate: 6,
			charger_rate: 2,
			charger_price_per_tick: 1
		},
		infrastructure: {
			enabled: false,
			prices: { charger: 150, road_ground: 30, road_demolish: 150, bridge: 250, depot: 1200, charging_hub: 400 },
			limits: { hub_levels: 3 }
		},
		tiers: []
	};
}

/**
 * Best-effort CityConfig from a rendered CityView.
 *
 * The API returns the static map, not the original config document, so the
 * simulation tables (items, menus, demands, orders, tiers) cannot be recovered
 * from it. This seeds the editor with the layout/entities for authoring; the
 * UI tells the author the converted document needs review before publishing.
 */
export function cityConfigFromView(view: CityView): Record<string, unknown> {
	const legend: Record<string, string> = {
		'.': 'road',
		',': 'ground',
		'#': 'water',
		B: 'building',
		D: 'depot',
		C: 'charger',
		K: 'kitchen',
		h: 'house',
		H: 'house'
	};
	const layout = view.rows.map((row) => row.replaceAll('h', 'H'));
	return {
		...starterCityConfig(view.name),
		width: view.width,
		height: view.height,
		layout,
		legend,
		items: {},
		kitchens: view.kitchens.map((p) => ({
			id: p.id,
			name: p.name,
			pos: { x: p.x, y: p.y },
			menu: []
		})),
		customers: view.customers.map((p) => ({
			id: p.id,
			name: p.name,
			pos: { x: p.x, y: p.y },
			demands: [],
			order_interval_ticks: 1,
			jitter_ticks: 0
		})),
		depots: view.depots.map((p) => ({
			id: p.id,
			pos: { x: p.x, y: p.y }
		})),
		chargers: view.chargers.map((p) => ({
			id: p.id,
			pos: { x: p.x, y: p.y },
			capacity: 1
		})),
		initial_cars: [],
		car_classes: {},
		districts: {},
		charging: {
			depot_rate: view.charging.depotRate,
			charger_rate: view.charging.chargerRate,
			charger_price_per_tick: view.charging.chargerPricePerTick,
			depot_price_per_tick: view.charging.depotPricePerTick
		},
		tiers: []
	};
}
