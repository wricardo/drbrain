import type { AnalyticsMetric, FleetSeries, SessionSummary, ValueSeries } from './api';
import { formatCount, formatMoney } from './analytics-format';

/**
 * The label used in the analytics picker and chart legend: the player's own
 * session name first, then ownership, then the owner's name, then the id.
 */
export function sessionLabel(
	s: Pick<SessionSummary, 'id' | 'displayName' | 'ownerDisplayName' | 'mine'>
): string {
	if (s.displayName) return s.displayName;
	if (s.mine) return 'Your city';
	if (s.ownerDisplayName && s.ownerDisplayName !== 'Guest') {
		return `${s.ownerDisplayName}’s city`;
	}
	return `City …${s.id.slice(-6)}`;
}

/** Most sessions one analytics overlay may select. */
export const MAX_SESSIONS = 6;

/**
 * Parse the `sessions` query parameter into ids: comma-separated, trimmed,
 * de-duplicated, capped at limit. Missing or empty selects nothing, which is
 * the page's default; the URL is the only source of the initial selection.
 */
export function selectionFromParam(raw: string | null, limit = MAX_SESSIONS): string[] {
	const out: string[] = [];
	if (!raw) return out;
	for (const part of raw.split(',')) {
		const id = part.trim();
		if (id && !out.includes(id) && out.length < limit) out.push(id);
	}
	return out;
}

/** One chart in the cumulative operational metric set. */
export interface MetricChart {
	metric: AnalyticsMetric;
	id: string;
	title: string;
	description: string;
	money?: boolean;
	/**
	 * A per-tick level rather than a running total. Sessions have no shared
	 * scale for it, so the headline reads the highest latest value instead of
	 * summing them: adding six cities' open-order counts (or streaks) would be
	 * a number that means nothing.
	 */
	level?: boolean;
}

/** Balance and delivered-volume series, shown first on the play screen. */
export const OVERVIEW_CHARTS: MetricChart[] = [
	{
		metric: 'MONEY',
		level: true,
		id: 'money',
		title: 'Cash by tick',
		description: 'Balance after every checking-account movement.',
		money: true
	},
	{
		metric: 'BOXES_DELIVERED',
		id: 'boxes-delivered',
		title: 'Items delivered by tick',
		description: 'Cumulative boxes from done orders; expired, spoiled and open orders do not count.'
	},
	{
		metric: 'REPUTATION',
		level: true,
		id: 'reputation',
		title: 'Reputation by tick',
		description: 'Recorded standing, scaled 0–5.'
	},
	{
		metric: 'NET_WORTH',
		level: true,
		id: 'net-worth',
		title: 'Net worth by tick',
		description:
			'Cash plus fleet resale plus owned kitchens at bid: whether the decisions compounded. Cash alone falls every time an asset is bought.',
		money: true
	},
	{
		metric: 'SCORE',
		level: true,
		id: 'score',
		title: 'Score by tick',
		description: 'The live run score, frozen once the run ends.'
	}
];

/** Order-count series, shown together on the analytics screens. */
export const ORDER_CHARTS: MetricChart[] = [
	{
		metric: 'ORDERS_OPEN',
		level: true,
		id: 'orders-open',
		title: 'Open orders by tick',
		description: 'Orders still alive at each tick: pending, assigned, or carried.'
	},
	{
		metric: 'ORDERS_UNASSIGNED',
		level: true,
		id: 'orders-unassigned',
		title: 'Unassigned orders by tick',
		description: 'Orders waiting for a car; assigning one takes it off this line.'
	},
	{
		metric: 'ORDERS_CARRYING',
		level: true,
		id: 'orders-carrying',
		title: 'Carrying orders by tick',
		description: 'Orders picked up but not yet delivered. Per-tick levels, not a total.'
	},
	{
		metric: 'DELIVERIES',
		id: 'deliveries',
		title: 'Deliveries by tick',
		description: 'Cumulative on-time orders completed, counted at the delivery tick.'
	},
	{
		metric: 'LATE_DELIVERIES',
		id: 'late-deliveries',
		title: 'Late deliveries by tick',
		description: 'Cumulative orders completed after their deadline.'
	},
	{
		metric: 'EXPIRED_ORDERS',
		id: 'expired-orders',
		title: 'Expired orders by tick',
		description: 'Cumulative orders that expired undelivered, counted just after the deadline.'
	},
	{
		metric: 'ORDERS_SPOILED',
		id: 'orders-spoiled',
		title: 'Spoiled orders by tick',
		description: 'Cumulative cold orders that exceeded their safe cargo time.'
	},
	{
		metric: 'ORDERS_CREATED',
		id: 'orders-created',
		title: 'Orders raised by tick',
		description: 'Every customer order ever raised, including later expired ones.'
	},
	{
		metric: 'STREAK',
		level: true,
		id: 'streak',
		title: 'On-time streak by tick',
		description: 'Consecutive on-time deliveries; a late delivery, expiry or spoil resets it to zero.'
	}
];

/** Money-flow series, shown together on the analytics screens. */
export const MONEY_CHARTS: MetricChart[] = [
	{
		metric: 'DELIVERY_INCOME',
		id: 'delivery-income',
		title: 'Delivery income by tick',
		description: 'Cumulative cash paid by completed orders, including on-time batch bonuses.',
		money: true
	},
	{
		metric: 'ORDER_FINES',
		id: 'order-fines',
		title: 'Order fines by tick',
		description: 'Cumulative fines charged for expired or spoiled orders, as spend.',
		money: true
	},
	{
		metric: 'OPERATIONS_SPEND',
		id: 'operations-spend',
		title: 'Operating spend by tick',
		description: 'Cumulative driver wages, vehicle maintenance and property rent paid, as spend.',
		money: true
	},
	{
		metric: 'CHARGING_SPEND',
		id: 'charging-spend',
		title: 'Charging spend by tick',
		description: 'Cumulative paid charging on chargers and depots, as spend.',
		money: true
	},
	{
		metric: 'TOW_SPEND',
		id: 'tow-spend',
		title: 'Tow spend by tick',
		description: 'Cumulative tow fees paid, as spend.',
		money: true
	},
	{
		metric: 'TOWS',
		id: 'tows',
		title: 'Tows by tick',
		description:
			'Cumulative paid recalls to a depot, including free ones clamped by an empty balance. Each tow parks the car for a rest that grows with its tow history.'
	}
];

/**
 * Operating-cost breakdown. These are slices of OPERATIONS_SPEND, so they are
 * charted beneath it rather than as separate totals: wages, maintenance and
 * rent are what the fleet actually costs per day.
 */
export const OPERATING_CHARTS: MetricChart[] = [
	{
		metric: 'WAGE_SPEND',
		id: 'wage-spend',
		title: 'Driver wages by tick',
		description: 'Cumulative wages paid for the fleet, as spend. A slice of operating spend.',
		money: true
	},
	{
		metric: 'MAINTENANCE_SPEND',
		id: 'maintenance-spend',
		title: 'Vehicle maintenance by tick',
		description:
			'Cumulative maintenance paid for wear, as spend. A slice of operating spend; mileage raises it.',
		money: true
	},
	{
		metric: 'RENT_SPEND',
		id: 'rent-spend',
		title: 'Property rent by tick',
		description:
			'Cumulative depot and charger rent paid, as spend. A slice of operating spend.',
		money: true
	}
];

/**
 * The trade-off decisions, one chart per lever plus a combined spend.
 *
 * These are the numbers the epic exists to make visible: without them a player
 * cannot tell whether upgrading, leasing, insuring or buying a kitchen paid for
 * itself. Spend series are magnitudes (what left the account); the income series
 * are what came back.
 */
export const DECISION_CHARTS: MetricChart[] = [
	{
		metric: 'VEHICLE_UPGRADE_SPEND',
		id: 'vehicle-upgrade-spend',
		title: 'Vehicle upgrades by tick',
		description: 'Cumulative cash spent fitting and removing vehicle modifications, as spend.',
		money: true
	},
	{
		metric: 'LEASE_SPEND',
		id: 'lease-spend',
		title: 'Leases by tick',
		description: 'Cumulative lease deposits, monthly payments and exit fees, as spend.',
		money: true
	},
	{
		metric: 'GIG_SHARE_SPEND',
		id: 'gig-share-spend',
		title: 'Gig driver shares by tick',
		description: "Cumulative gig drivers' share of delivery pay, as spend.",
		money: true
	},
	{
		metric: 'INSURANCE_SPEND',
		id: 'insurance-spend',
		title: 'Insurance premiums by tick',
		description: 'Cumulative premiums paid, as spend. Read it against what it covered.',
		money: true
	},
	{
		metric: 'INSURANCE_COVERED',
		id: 'insurance-covered',
		title: 'Insurance paybacks by tick',
		description: 'Cumulative tow fees and fines the policy paid back. The vertical gap to premiums is the answer to "was it worth it".',
		money: true
	},
	{
		metric: 'BUSINESS_SPEND',
		id: 'business-spend',
		title: 'Kitchen costs by tick',
		description: 'Cumulative kitchen purchases, capacity and monthly losses, as spend.',
		money: true
	},
	{
		metric: 'BUSINESS_INCOME',
		id: 'business-income',
		title: 'Kitchen profit by tick',
		description: 'Cumulative monthly profit from owned kitchens.',
		money: true
	},
	{
		metric: 'GUARANTEE_BONUS',
		id: 'guarantee-bonus',
		title: 'Guarantee bonuses by tick',
		description: 'Cumulative extra pay from honoured guarantees.',
		money: true
	},
	{
		metric: 'SURGE_BONUS',
		id: 'surge-bonus',
		title: 'Surge bonuses by tick',
		description: 'Cumulative extra pay from orders out of surged districts.',
		money: true
	}
];

/** Empty metric set, so a component can render before its first fetch. */
export function emptyMetrics(): Record<AnalyticsMetric, ValueSeries[]> {
	return {
		MONEY: [],
		BOXES_DELIVERED: [],
		REPUTATION: [],
		DELIVERIES: [],
		LATE_DELIVERIES: [],
		EXPIRED_ORDERS: [],
		ORDERS_SPOILED: [],
		ORDERS_CREATED: [],
		DELIVERY_INCOME: [],
		ORDER_FINES: [],
		OPERATIONS_SPEND: [],
		CHARGING_SPEND: [],
		TOW_SPEND: [],
		TOWS: [],
		WAGE_SPEND: [],
		MAINTENANCE_SPEND: [],
		RENT_SPEND: [],
		ORDERS_OPEN: [],
		ORDERS_UNASSIGNED: [],
		ORDERS_CARRYING: [],
		STREAK: [],
		VEHICLE_UPGRADE_SPEND: [],
		LEASE_SPEND: [],
		GIG_SHARE_SPEND: [],
		INSURANCE_SPEND: [],
		INSURANCE_COVERED: [],
		BUSINESS_SPEND: [],
		BUSINESS_INCOME: [],
		GUARANTEE_BONUS: [],
		SURGE_BONUS: [],
		NET_WORTH: [],
		SCORE: []
	};
}

/** Sum of the last point across every session series. */
export function latestSeriesTotal(series: ValueSeries[]): number {
	return series.reduce((sum, h) => sum + (h.points[h.points.length - 1]?.value ?? 0), 0);
}

/** Highest latest value across the series; the headline for a level chart. */
export function latestSeriesMax(series: ValueSeries[]): number {
	let max = 0;
	for (const h of series) {
		const value = h.points[h.points.length - 1]?.value ?? 0;
		if (value > max) max = value;
	}
	return max;
}

/** The headline number for a chart: a max for levels, a sum for totals. */
export function latestSeriesValue(chart: MetricChart, series: ValueSeries[]): number {
	return chart.level ? latestSeriesMax(series) : latestSeriesTotal(series);
}

/** Format a chart value using the metric's own unit. */
export function formatMetric(chart: MetricChart, value: number): string {
	return chart.money ? formatMoney(value) : formatCount(value);
}

/**
 * Display name for a fleet census series: the whole fleet, or a car class key
 * ("cargo_bike") turned into "Cargo bike". Unknown keys are just prettified;
 * the label is presentation only and never keys a rule.
 */
export function fleetClassLabel(carClass: string): string {
	if (!carClass) return 'All vehicles';
	const words = carClass.replace(/[_-]+/g, ' ').trim();
	return words.charAt(0).toUpperCase() + words.slice(1);
}

/** The whole-fleet census series, as the chart's series input. */
export function fleetTotal(rows: FleetSeries[]): ValueSeries[] {
	return rows
		.filter((row) => row.carClass === '')
		.map((row) => ({ sessionId: row.sessionId, cityId: row.cityId, points: row.points }));
}

/**
 * Fleet census grouped by car class, one entry per class that at least one
 * selected session ever owned, alphabetically after the totals. Each entry's
 * series cover every session in `rows`, so a class only some cities had is
 * drawn for those cities and simply absent for the others.
 */
export function fleetByClass(rows: FleetSeries[]): { carClass: string; label: string; series: ValueSeries[] }[] {
	const byClass = new Map<string, ValueSeries[]>();
	for (const row of rows) {
		if (row.carClass === '') continue;
		const series = byClass.get(row.carClass) ?? [];
		series.push({ sessionId: row.sessionId, cityId: row.cityId, points: row.points });
		byClass.set(row.carClass, series);
	}
	return [...byClass.entries()]
		.sort(([a], [b]) => a.localeCompare(b))
		.map(([carClass, series]) => ({ carClass, label: fleetClassLabel(carClass), series }));
}
