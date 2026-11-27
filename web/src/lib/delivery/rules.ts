// The numbers behind a city, read from its config document so the How to play
// page never hardcodes a price or a rate that a map author can change.
//
// The formulas mirror the engine (games/delivery/game/engine): rewardFor in
// spawn.go, operating costs and resale in economy.go, and district pay.

type Json = Record<string, unknown>;

export interface ItemRule {
	id: string;
	label: string;
	reward: number;
}

export interface CarRule {
	id: string;
	capacity: number;
	maxBattery: number;
	price: number;
	/** Zero-mileage cash returned by selling a car bought at list price. */
	resale: number;
	wagePerDay: number;
	maintenancePerDay: number;
	agingSteps: number;
}

export interface TierRule {
	id: string;
	title: string;
	description: string;
	licensePrice: number;
	minTick: number;
	minDeliveries: number;
	minReputation: number;
	/** Ticks the council waits after the tier is eligible; 0 means it never forces it. */
	graceTicks: number;
	/** Council fee as a share of the licence price. */
	feeShare: number;
}

export interface OrderSizeRule {
	/** Smallest box count a kind of this shape asks for. */
	minSize: number;
	/** Largest box count it asks for (before any pressure-driven ceiling). */
	maxSize: number;
}

export interface CurveRule {
	base: number;
	perP: number;
	min: number;
	max: number;
}

export interface CityRules {
	name: string;
	startingMoney: number;
	tickMs: number;
	ticksPerMonth: number;
	maxReputation: number;
	items: ItemRule[];
	orderKinds: string[];
	cars: CarRule[];
	bulkBase: number;
	bulkPerBox: number;
	distanceBonusPerTile: number;
	latePayMultiplier: number;
	expireFineDivisor: number;
	reputation: {
		window: number;
		globalWindow: number;
		initialRate: number;
		payFloor: number;
		scores: { onTime: number; late: number; declined: number; expired: number; spoiled: number };
	} | null;
	calendar: { dayTicks: number; peakThreshold: number; curve: [number, number][] } | null;
	pressureAlphaPerMonth: number;
	maxSpawnsPerTick: number;
	curves: {
		targetPerCustomer: CurveRule;
		cooldownScale: CurveRule;
		deadlineSlack: CurveRule;
		rewardMultiplier: CurveRule;
		costMultiplier: CurveRule;
		disruptionRate: CurveRule;
	};
	orderSizes: OrderSizeRule[];
	economy: {
		parkedWageShare: number;
		depotRentPerMonth: number;
		chargerRentPerMonth: number;
		resaleShare: number;
		resaleFloor: number;
		resaleLifeFactor: number;
		billingDayTicks: number;
	} | null;
	towFeePerTile: number;
	towFeeMin: number;
	depotRate: number;
	chargerRate: number;
	chargerPricePerTick: number;
	tiers: TierRule[];
	procedural: { minTicksInTier: number; graceTicks: number; feeShare: number } | null;
	creditConfigured: boolean;
}

const obj = (v: unknown): Json => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Json) : {});
const arr = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);
const num = (v: unknown, fallback = 0): number => (typeof v === 'number' && Number.isFinite(v) ? v : fallback);
const str = (v: unknown, fallback = ''): string => (typeof v === 'string' ? v : fallback);

/** parseRules reads a city config document. It throws on text that is not a JSON object. */
export function parseRules(raw: string): CityRules {
	const parsed: unknown = JSON.parse(raw);
	if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
		throw new Error('city config is not an object');
	}
	const doc = obj(parsed);
	const orders = obj(doc.orders);
	const fleet = obj(doc.fleet);
	const charging = obj(doc.charging);
	const reputation = doc.reputation ? obj(doc.reputation) : null;
	const scores = obj(reputation?.scores);
	const calendar = doc.calendar ? obj(doc.calendar) : null;
	const economy = doc.economy ? obj(doc.economy) : null;
	const procedural = doc.procedural ? obj(doc.procedural) : null;
	const rewards = obj(orders.reward_base);
	const labels = obj(doc.items);
	const pressure = obj(doc.pressure);
	const curves = obj(pressure.curves);
	const curve = (value: unknown): CurveRule => {
		const c = obj(value);
		return { base: num(c.base), perP: num(c.per_p), min: num(c.min), max: num(c.max) };
	};

	const resaleShare = economy ? num(economy.resale_share) : 0.7;
	const cars = Object.entries(obj(doc.car_classes)).map(([id, v]): CarRule => {
		const c = obj(v);
		const capacity = num(c.capacity);
		const price = num(c.price);
		return {
			id,
			capacity,
			maxBattery: num(c.max_battery),
			price,
			resale: Math.floor(price * resaleShare),
			wagePerDay: num(c.wage_per_day),
			maintenancePerDay: num(c.maintenance_per_day),
			agingSteps: num(c.aging_steps)
		};
	});
	cars.sort((a, b) => a.price - b.price);

	return {
		name: str(doc.name),
		startingMoney: num(doc.starting_money),
		tickMs: num(doc.tick_ms, 600),
		ticksPerMonth: num(doc.ticks_per_month),
		maxReputation: num(doc.max_reputation, 5),
		orderKinds: Object.keys(obj(doc.order_kinds)),
		items: Object.entries(rewards).map(([id, reward]) => ({
			id,
			label: str(labels[id], id),
			reward: num(reward)
		})),
		cars,
		bulkBase: num(orders.reward_bulk_base),
		bulkPerBox: num(orders.reward_bulk_per_box),
		distanceBonusPerTile: num(orders.distance_bonus_per_tile),
		latePayMultiplier: num(orders.late_pay_multiplier),
		expireFineDivisor: Math.max(1, num(orders.expire_fine_divisor, 1)),
		reputation: reputation ? {
			window: num(reputation.window),
			globalWindow: num(reputation.global_window),
			initialRate: num(reputation.initial_rate),
			payFloor: num(reputation.pay_floor),
			scores: {
				onTime: num(scores.on_time), late: num(scores.late), declined: num(scores.declined),
				expired: num(scores.expired), spoiled: num(scores.spoiled)
			}
		} : null,
		calendar: calendar ? {
			dayTicks: num(calendar.day_ticks),
			peakThreshold: num(calendar.peak_threshold) || 2,
			curve: arr(calendar.demand_curve).map((point): [number, number] => {
				const p = arr(point);
				return [num(p[0]), num(p[1])];
			})
		} : null,
		pressureAlphaPerMonth: num(pressure.alpha_per_month),
		maxSpawnsPerTick: num(pressure.max_spawns_per_tick),
		curves: {
			targetPerCustomer: curve(curves.target_per_customer),
			cooldownScale: curve(curves.cooldown_scale),
			deadlineSlack: curve(curves.deadline_slack),
			rewardMultiplier: curve(curves.reward_multiplier),
			costMultiplier: curve(curves.cost_multiplier),
			disruptionRate: curve(curves.disruption_rate)
		},
		orderSizes: Object.values(obj(doc.order_kinds))
			.map((kind): OrderSizeRule => {
				const k = obj(kind);
				return { minSize: num(k.min_size), maxSize: num(k.max_size) };
			})
			.filter((s) => s.maxSize > 0)
			.sort((a, b) => a.minSize - b.minSize),
		economy: economy ? {
			parkedWageShare: num(economy.parked_wage_share),
			depotRentPerMonth: num(economy.depot_rent_per_month),
			chargerRentPerMonth: num(economy.charger_rent_per_month),
			resaleShare,
			resaleFloor: num(economy.resale_floor),
			resaleLifeFactor: num(economy.resale_life_factor),
			billingDayTicks: num(economy.billing_day_ticks)
		} : null,
		towFeePerTile: num(fleet.tow_fee_per_tile),
		towFeeMin: num(fleet.tow_fee_min),
		depotRate: num(charging.depot_rate),
		chargerRate: num(charging.charger_rate),
		chargerPricePerTick: num(charging.charger_price_per_tick),
		tiers: arr(doc.tiers).map((t): TierRule => {
			const tier = obj(t);
			const req = obj(tier.requires);
			return {
				id: str(tier.id),
				title: str(tier.title),
				description: str(tier.description),
				licensePrice: num(tier.license_price),
				minTick: num(req.min_tick),
				minDeliveries: num(req.min_deliveries),
				minReputation: num(req.min_reputation),
				graceTicks: num(tier.council_grace_ticks),
				feeShare: num(tier.forced_fee_share)
			};
		}),
		procedural: procedural ? {
			minTicksInTier: num(procedural.min_ticks_in_tier),
			graceTicks: num(procedural.council_grace_ticks),
			feeShare: num(procedural.forced_fee_share)
		} : null,
		creditConfigured: Boolean(doc.credit)
	};
}

/**
 * quotedReward is what an order is worth before reputation and lateness:
 * base x pressure reward multiplier x (bulkBase + bulkPerBox x boxes), plus the distance
 * bonus for the kitchen-to-customer route, rounded half up like the engine.
 */
export function quotedReward(r: CityRules, item: ItemRule, boxes: number, routeTiles: number, pressure = 0): number {
	const c = r.curves.rewardMultiplier;
	const mult = Math.max(c.min, Math.min(c.max, c.base + c.perP * pressure));
	const bulk = r.bulkBase + r.bulkPerBox * boxes;
	return Math.floor(item.reward * mult * bulk + (routeTiles > 0 ? routeTiles * r.distanceBonusPerTile : 0) + 0.5);
}

/** districtPayShare quotes pay from district service rate, not aggregate reputation. */
export function districtPayShare(rate: number, payFloor: number): number {
	return payFloor + (1 - payFloor) * rate;
}

/** expiryFine is the flat cash penalty for an order nobody delivered. */
export function expiryFine(r: CityRules, item: ItemRule): number {
	return Math.floor(item.reward / r.expireFineDivisor);
}

/** ticksToSeconds converts game ticks to wall-clock seconds at 1x. */
export function ticksToSeconds(r: CityRules, ticks: number): number {
	return (ticks * r.tickMs) / 1000;
}

/** formatDuration renders seconds as "45 s" or "7 min". */
export function formatDuration(seconds: number): string {
	if (seconds < 90) return `${Math.round(seconds)} s`;
	const minutes = seconds / 60;
	return minutes < 10 ? `${minutes.toFixed(1)} min` : `${Math.round(minutes)} min`;
}
