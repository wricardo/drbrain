// Reading helpers for the city detail page. The page renders the authored city
// document (`cityConfig`), so these types describe only what the page reads; the
// server stays the authority on the full schema.

export interface CityPos {
	x: number;
	y: number;
}

export interface CityKitchenConfig {
	id: string;
	name: string;
	pos: CityPos;
	menu?: string[];
	prep_ticks?: Record<string, number>;
	slots?: number;
}

export interface CityCustomerConfig {
	id: string;
	name: string;
	pos: CityPos;
	demands?: string[];
	order_interval_ticks?: number;
	jitter_ticks?: number;
}

export interface CityDepotConfig {
	id: string;
	name?: string;
	pos: CityPos;
	charge_slots?: number;
}

export interface CityChargerConfig {
	id: string;
	pos: CityPos;
	capacity?: number;
	rate?: number;
	price_per_tick?: number | null;
}

export interface CityInitialCarConfig {
	class: string;
	name: string;
	pos: CityPos;
}

export interface CityDistrictConfig {
	description?: string;
	hidden?: boolean;
	rects?: number[][];
}

/** One atomic change a tier makes to the world. Only the fields the page reads. */
export interface CityTierEffect {
	type: string;
	tiles?: { x: number; y: number; terrain?: string }[];
	district?: string;
	entities?: { id?: string; name?: string }[];
	depot?: string;
	charge_slots?: number;
	class?: string;
	amount?: number;
	width?: number;
	height?: number;
}

export interface CityTierConfig {
	id: string;
	title?: string;
	description?: string;
	requires?: { min_tick?: number; min_deliveries?: number; min_reputation?: number };
	unlocks?: string[];
	effects?: CityTierEffect[];
}

export interface CityOrderKindConfig {
	mechanic?: string;
	min_size?: number;
	max_size?: number;
	pay_mult?: number;
	deadline_mult?: number;
	weight?: { base?: number; per_p?: number; min?: number; max?: number };
}

export interface CityCalendarConfig {
	day_ticks?: number;
	peak_threshold?: number;
	demand_curve?: [number, number][];
}

export interface CityDetailConfig {
	name?: string;
	starting_money?: number;
	tick_ms?: number;
	ticks_per_month?: number;
	items?: Record<string, string>;
	kitchens?: CityKitchenConfig[];
	customers?: CityCustomerConfig[];
	depots?: CityDepotConfig[];
	chargers?: CityChargerConfig[];
	initial_cars?: CityInitialCarConfig[];
	car_classes?: Record<string, Record<string, unknown>>;
	districts?: Record<string, CityDistrictConfig>;
	charging?: Record<string, number>;
	tiers?: CityTierConfig[];
	orders?: Record<string, unknown> & { reward_base?: Record<string, number> };
	order_kinds?: Record<string, CityOrderKindConfig>;
	calendar?: CityCalendarConfig;
	[key: string]: unknown;
}

/** Top-level keys with a dedicated section (or shown on the map) on the detail page. */
const DEDICATED_KEYS: Record<string, true> = {
	name: true,
	width: true,
	height: true,
	layout: true,
	legend: true,
	items: true,
	kitchens: true,
	customers: true,
	depots: true,
	chargers: true,
	initial_cars: true,
	car_classes: true,
	districts: true,
	charging: true,
	tiers: true,
	orders: true,
	order_kinds: true,
	calendar: true,
	starting_money: true,
	tick_ms: true,
	ticks_per_month: true,
	schema_version: true
};

/** Parse the server's config document; null when it is not a JSON object. */
export function parseCityDetail(raw: string): CityDetailConfig | null {
	try {
		const value: unknown = JSON.parse(raw);
		if (value === null || typeof value !== 'object' || Array.isArray(value)) return null;
		return value as CityDetailConfig;
	} catch {
		return null;
	}
}

/** "(x, y)" for a grid position. */
export function formatPos(pos: CityPos | undefined): string {
	return pos ? `(${pos.x}, ${pos.y})` : '—';
}

/** "order_kinds" -> "Order kinds". */
export function sectionLabel(key: string): string {
	const text = key.replace(/_/g, ' ');
	return text.charAt(0).toUpperCase() + text.slice(1);
}

/** Display name for an item id, falling back to the id itself. */
export function itemName(items: Record<string, string> | undefined, id: string): string {
	return items?.[id] ?? id;
}

/** Settings without a dedicated section, in key order, for the "More settings" block. */
export function otherSections(config: CityDetailConfig): { key: string; label: string; value: unknown }[] {
	return Object.keys(config)
		.filter((key) => !Object.hasOwn(DEDICATED_KEYS, key))
		.sort()
		.map((key) => ({ key, label: sectionLabel(key), value: config[key] }));
}

/** Entity names by "x,y", so the map can label kitchen, customer, depot and charger tiles. */
export function siteNames(config: CityDetailConfig): Map<string, string> {
	const sites = new Map<string, string>();
	const add = (pos: CityPos | undefined, label: string) => {
		if (pos) sites.set(`${pos.x},${pos.y}`, label);
	};
	for (const k of config.kitchens ?? []) add(k.pos, `${k.name} (kitchen)`);
	for (const c of config.customers ?? []) add(c.pos, `${c.name} (customer)`);
	for (const d of config.depots ?? []) add(d.pos, `${d.name ?? d.id} (depot)`);
	for (const c of config.chargers ?? []) add(c.pos, `${c.id} (charger)`);
	return sites;
}

/** Distinct glyphs in a map, in first-seen order, for the legend. */
export function distinctGlyphs(rows: readonly string[]): string[] {
	const seen = new Set<string>();
	for (const row of rows) for (const ch of row) seen.add(ch);
	return [...seen];
}

/** Dollar amount for a config price; "Free" for zero. */
export function formatPrice(value: unknown): string {
	if (typeof value !== 'number') return '—';
	return value === 0 ? 'Free' : `$${value.toLocaleString('en-US')}`;
}

/** One line describing what a tier effect does to the city. */
export function describeTierEffect(effect: CityTierEffect): string {
	const names = (list: { id?: string; name?: string }[] | undefined) =>
		(list ?? []).map((e) => e.name ?? e.id ?? '?').join(', ');
	const count = effect.tiles?.length ?? 0;
	switch (effect.type) {
		case 'reveal_district':
			return `Reveals the ${sectionLabel(effect.district ?? '?').toLowerCase()} district`;
		case 'pave_road':
			return `Paves ${count} tile${count === 1 ? '' : 's'}`;
		case 'build_bridge':
			return `Builds a bridge (${count} tile${count === 1 ? '' : 's'})`;
		case 'add_kitchen':
			return `Adds kitchen: ${names(effect.entities)}`;
		case 'add_customer':
			return `Adds customer: ${names(effect.entities)}`;
		case 'add_charger':
			return `Adds charger: ${names(effect.entities)}`;
		case 'add_depot':
			return `Adds depot: ${names(effect.entities)}`;
		case 'upgrade_depot':
			return `Upgrades depot ${effect.depot ?? '?'} to ${effect.charge_slots ?? '?'} charge slots`;
		case 'grant_car_class':
			return `Unlocks vehicle class ${effect.class ?? '?'}`;
		case 'grant_money':
			return `Grants ${formatPrice(effect.amount)}`;
		case 'grow_grid':
			return `Grows the grid to ${effect.width ?? '?'} × ${effect.height ?? '?'}`;
		default:
			return sectionLabel(effect.type);
	}
}

/** Leaf settings of a nested value as "path → text" rows for a readable key/value table. */
export function flattenSetting(value: unknown, path = ''): { path: string; value: string }[] {
	if (Array.isArray(value)) {
		if (value.every((v) => v === null || typeof v !== 'object')) {
			return [{ path, value: value.join(', ') || '—' }];
		}
		return value.flatMap((v, i) => flattenSetting(v, `${path}[${i}]`));
	}
	if (value !== null && typeof value === 'object') {
		const rows = Object.entries(value).flatMap(([k, v]) => flattenSetting(v, path ? `${path}.${k}` : k));
		return rows.length ? rows : [{ path, value: '—' }];
	}
	return [{ path, value: typeof value === 'boolean' ? (value ? 'yes' : 'no') : String(value) }];
}

/** Demand multiplier across the day: fraction of the day, its tick, and the multiplier. */
export function demandCurveRows(calendar: CityCalendarConfig): { at: string; tick: number | null; multiplier: number; peak: boolean }[] {
	return (calendar.demand_curve ?? []).map(([fraction, multiplier]) => ({
		at: `${Math.round(fraction * 100)}%`,
		tick: calendar.day_ticks === undefined ? null : Math.round(fraction * calendar.day_ticks),
		multiplier,
		peak: calendar.peak_threshold !== undefined && multiplier >= calendar.peak_threshold
	}));
}
