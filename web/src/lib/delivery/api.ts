// GraphQL client for the DrBrain Delivery API.
//
// GraphQL is the only transport: there is no REST surface. Types come from
// api-types.ts, which is generated from graph/schema.graphqls by `make types`,
// so the queries below are checked against the real schema at compile time.
//
// Each operation asks for exactly what a screen needs. Mutations return the full
// snapshot, so the client never needs a follow-up read to know the new state.

import { authHeaders } from '$lib/account/token';
import { unsignedSeed } from './operations';
import { leaderboardFilters, type LeaderboardFilters } from './leaderboard';
import { getAdminKey } from './admin';
import { forgetOwnerTokens, ownerTokenFor, rememberSession } from './ownerTokens';
import type {
	Delivery_AnalyticsMetric as AnalyticsMetric,
	Delivery_CarView as CarView,
	Delivery_CarWindow as CarWindow,
	Delivery_ClaimStatus as ClaimStatus,
	Delivery_CityInfo as CityInfo,
	Delivery_CityValidationResult as CityValidationResult,
	Delivery_CityView as CityView,
	Delivery_Direction as Direction,
	Delivery_BuildQuote as BuildQuote,
	Delivery_BuildKind as BuildKind,
	Delivery_EventView as EventView,
	Delivery_FleetSeries as FleetSeries,
	Delivery_Mode,
	Delivery_LeaderboardRow as LeaderboardRow,
	Delivery_ModQuote as ModQuote,
	Delivery_LeaseOffer as LeaseOffer,
	Delivery_KitchenEconomics as KitchenEconomics,
	Delivery_KitchenMonth as KitchenMonth,
	Delivery_BusinessOffer as BusinessOffer,
	Delivery_MarketListing as MarketListing,
	Delivery_SectorHistory as SectorHistory,
	Delivery_RiskView as RiskView,
	Delivery_SessionSort as SessionSort,
	Delivery_SessionSummary as SessionSummary,
	Delivery_Snapshot as Snapshot,
	Delivery_TickSnapshot as TickSnapshot,
	Delivery_ValuePoint as ValuePoint,
	Delivery_ValueSeries as ValueSeries
} from '../graphql-types';

export * from '../graphql-types';

// Keep the delivery-local names the UI already uses.
export type {
	Delivery_AnalyticsMetric as AnalyticsMetric,
	Delivery_CarState as CarState,
	Delivery_BatchView as BatchView,
	Delivery_TierView as TierView,
	Delivery_VehicleModOffer as VehicleModOffer,
	Delivery_CarView as CarView,
	Delivery_CalendarView as CalendarView,
	Delivery_DistrictView as DistrictView,
	Delivery_CashEntryView as CashEntryView,
	Delivery_CashKind as CashKind,
	Delivery_CashCategory as CashCategory,
	Delivery_MonthView as MonthView,
	Delivery_MonthCategoryView as MonthCategoryView,
	Delivery_CityInfo as CityInfo,
	Delivery_CityStatus as CityStatus,
	Delivery_CityValidationResult as CityValidationResult,
	Delivery_CityView as CityView,
	Delivery_BuildQuote as BuildQuote,
	Delivery_ContractOffer as ContractOffer,
	Delivery_Contract as Contract,
	Delivery_Disruption as Disruption,
	Delivery_Direction as Direction,
	Delivery_OrderState as OrderState,
	Delivery_OrderView as OrderView,
	Delivery_SessionSort as SessionSort,
	Delivery_LeaderboardRow as LeaderboardRow,
	Delivery_ModQuote as ModQuote,
	Delivery_LeaseOffer as LeaseOffer,
	Delivery_KitchenEconomics as KitchenEconomics,
	Delivery_KitchenMonth as KitchenMonth,
	Delivery_BusinessOffer as BusinessOffer,
	Delivery_MarketListing as MarketListing,
	Delivery_SectorHistory as SectorHistory,
	Delivery_RiskView as RiskView,
	Delivery_SessionSummary as SessionSummary,
	Delivery_Snapshot as Snapshot,
	Delivery_TickSnapshot as TickSnapshot,
	Delivery_FleetSeries as FleetSeries,
	Delivery_ValuePoint as ValuePoint,
	Delivery_ValueSeries as ValueSeries
} from '../graphql-types';

const ENDPOINT = '/graphql';

/** ApiError carries the server's machine-readable code, not just prose. */
export class ApiError extends Error {
	readonly code: string;

	constructor(message: string, code: string) {
		super(message);
		this.name = 'ApiError';
		this.code = code;
	}
}

/** GraphQL error envelope. */
interface GraphQLResponse<T> {
	data?: T;
	errors?: { message: string; extensions?: Record<string, unknown> }[];
}

/**
 * mutate sends one operation and returns the GraphQL `data` object.
 * Delivery mutations are flat root fields (deliveryMoveCar, ...) so aliased
 * operations in one document run in order; queries go through post below.
 *
 * Errors are surfaced as ApiError with a code, because the resolvers prefix
 * messages with one ("not_found: …"). That keeps client branching possible
 * without inventing an extensions scheme the schema does not declare.
 */
async function mutate<D>(query: string, variables?: Record<string, unknown>): Promise<D> {
	const adminKey = getAdminKey();
	const res = await fetch(ENDPOINT, {
		method: 'POST',
		headers: {
			'Content-Type': 'application/json',
			...authHeaders(),
			...(adminKey ? { 'X-Admin-Key': adminKey } : {})
		},
		body: JSON.stringify({ query, variables })
	});

	if (!res.ok) {
		throw new ApiError(`HTTP ${res.status} ${res.statusText}`, 'http_error');
	}

	const body = (await res.json()) as GraphQLResponse<D>;
	if (body.errors && body.errors.length > 0) {
		const first = body.errors[0];
		const msg = first.message;
		// Newer city resolvers put the code in extensions; older session
		// resolvers prefix the message with it. Support both.
		const extensionCode = first.extensions?.code;
		if (typeof extensionCode === 'string' && extensionCode) {
			throw new ApiError(msg, extensionCode);
		}
		const idx = msg.indexOf(':');
		if (idx > 0 && idx < 32) {
			throw new ApiError(msg.slice(idx + 1).trim(), msg.slice(0, idx).trim());
		}
		throw new ApiError(msg, 'graphql_error');
	}
	if (!body.data) {
		throw new ApiError('empty GraphQL response', 'empty_response');
	}
	return body.data;
}

/** post sends a namespaced query and returns the contents of its `delivery` object. */
async function post<T>(query: string, variables?: Record<string, unknown>): Promise<T> {
	const data = (await mutate<{ delivery?: T }>(query, variables)).delivery;
	if (!data) {
		throw new ApiError('empty GraphQL response', 'empty_response');
	}
	return data;
}

// --- field selections ------------------------------------------------------
//
// Kept as constants so a schema rename is a single edit, and so the queries stay
// readable. The fragment shape mirrors the generated Snapshot type.

const CAR_FIELDS = `
	id name className x y
	battery maxBattery batteryPct capacity load freeBoxes
	cargo cargoOrders { id item itemName quantity kind state customer { id name x y } }
	state queuedMove queuedMoves lastReject
	chargeDue purchasePrice resaleValue stepCost autoRun stops { x y }
	mods lease { startTick monthly termMonths endTick exitFee } gig gigNoShow overtime
	tows towCooldownTicks
`;

/** SESSION_SUMMARY_FIELDS is the save-picker row, shared by the list queries. */
export const SESSION_SUMMARY_FIELDS = `
	id createdAt displayName tick speed money reputation deliveries tier carCount loaded
	ownerDisplayName ownerHandle mine cursor
`;

const ORDER_FIELDS = `
	id item itemName quantity kind
	kitchen { id name x y } customer { id name x y } district payMultiplier
	state assignedCar guaranteed car { ${CAR_FIELDS} }
	createdTick readyTick spoilTick batchId deadlineTick declinedTick ticksLeft
	reward paid late
`;

/** CITY_VIEW_FIELDS is the metadata plus static map for one catalogue city. */
export const CITY_VIEW_FIELDS = `
	id name width height status ownedByMe builtin ownerless rows hiddenTiles
	kitchens { id name x y queueLength slots }
	customers { id name x y }
	depots { id name x y }
	chargers { id name x y }
	charging { depotRate chargerRate chargerPricePerTick depotPricePerTick }
`;

const DISRUPTION_FIELDS = `id kind announceTick startTick endTick district kitchenID kitchen { id name x y } tiles { x y }`;
const CONTRACT_OFFER_FIELDS = `id kind month startTick endTick offerUntilTick district kitchenID kitchen { id name x y } target minOnTimeRate bonus penalty penaltyEach`;
const CONTRACT_FIELDS = `${CONTRACT_OFFER_FIELDS} acceptedTick delivered onTime outcomes failures settled succeeded settledTick`;

/**
 * FEED_EVENTS is how many events a snapshot carries. The activity feed shows the
 * newest 40, so asking for the whole retained ring (up to max_events, 500 on the
 * shipped maps) would re-download history the page never renders — on every
 * streamed frame, since the ring never shrinks. The events query is the read for
 * anything older.
 */
export const FEED_EVENTS = 40;

/**
 * SNAPSHOT_FIELDS is the field selection for one session snapshot.
 *
 * Exported because the subscription must ask for exactly the same shape as the
 * query: a stream that omitted a field the page renders would leave that field
 * undefined only after the first pushed frame replaced the fetched snapshot.
 */
export const SNAPSHOT_FIELDS = `
	id createdAt displayName tick seq speed paused tickMs durationSeconds mode runOver endReason endTick
	seed startingMoney creditLimit interestDueEstimate bankruptcyRisk score finalScore licenses
	licenseOffers { license price perDay owned requires }
	vehicleModOffers { mod name description price removalPrice classes excludes effects }
	leaseOffers { className deposit monthly termMonths exitFee unlocked affordable }
	gigTerms { paySharePct noShowChancePct }
	kitchens { kitchenId trailingProfit months { index revenue foodCost waste opex orders profit } }
	businesses { kitchenId owned ask bid trailingProfit monthProfit priceMultiplierPct extraSlots costBasis unrealisedGain sector listed offerUntilTick }
	marketListings { kitchenId sector ask offerUntilTick }
	marketHistory { sector firstMonth months }
	risk { insurance { premiumPerMonth coversTows coversSpoil } guarantee { bonusPct fineMultiplierPct satisfactionPenaltyPct } surge { payBonusPct cooldownPct satisfactionDriftPct } overtime { wageMultiplierPct } insured insurancePremium surgedDistricts }
	city {
		id name width height rows hiddenTiles
		kitchens { id name x y queueLength slots }
		customers { id name x y }
		charging { depotRate chargerRate chargerPricePerTick depotPricePerTick }
		depots { id name x y }
		chargers { id name x y }
	}
	customers { id name x y satisfaction churned churnedUntil }
	districts { name rate outcomes payMultiplier customers }
	calendar { day timeOfDay multiplier isPeak nextPeakTick curve }
	cars { ${CAR_FIELDS} }
	economy {
		dailyCostEstimate monthlyCostEstimate runwayMonths nextBillingTick
		wagePerDay maintenancePerDay rentPerMonth automationPerDay daysPerMonth
		carCosts { carId name wagePerDay maintenancePerDay odometer saleValue }
	}
	openOrders { ${ORDER_FIELDS} }
	batches { id members delivered onTime bonus }
	ledger {
		money moneyEarned reputation
		deliveries lateDeliveries expiredOrders ordersSpoiled declinedOrders ordersSpawned
		onTimeStreak tows
		operationsPaid towFees
		ticksPerMonth
		cashEntries { seq tick kind category amount balance carId carName orderId memo }
		months {
			index startTick endTick income expenses net
			categories { category income expenses }
		}
		deliveriesByItem { item count }
	}
	carClasses { className price capacity maxBattery stepCost unlocked affordable }
	tier
	pressure
	tiers { id index title description applied appliedTick eligible unmet unlocks }
	modifiers { id title description stacks }
	events(limit: ${FEED_EVENTS}) { tick type message carId x y }
	forecast { ${DISRUPTION_FIELDS} }
	activeDisruptions { ${DISRUPTION_FIELDS} }
	contractOffers { ${CONTRACT_OFFER_FIELDS} }
	activeContracts { ${CONTRACT_FIELDS} }
	contractHistory { ${CONTRACT_FIELDS} }
	builds { kind x y tick id capacity rate pricePerTick }
	infrastructure {
		enabled allowedKinds
		prices { charger roadGround roadDemolish bridge depot chargingHub }
		limits { hubLevels }
	}
`;

/**
 * REPLAY_FRAME_FIELDS is one recorded tick: the state to draw plus the city
 * that state was played on. The city is per frame because growth and street
 * works change it, so a replay from tick 1 must not reuse the current map.
 */
export const REPLAY_FRAME_FIELDS = `
	tick durationSeconds money moneyEarned reputation deliveries lateDeliveries expiredOrders ordersSpoiled
	ordersSpawned onTimeStreak tows operationsPaid towFees
	batches { id members delivered onTime bonus }
	cars { id name className x y battery cargo chargeDue queuedMove lastReject stepsTaken tows towCooldownTicks }
	orders { id item quantity kind kitchenId customerId assignedCar state createdTick readyTick spoilTick batchId deadlineTick deliveredTick reward penalty paid late }
	city {
		id name width height rows hiddenTiles
		kitchens { id name x y queueLength slots }
		customers { id name x y }
		depots { id name x y }
		chargers { id name x y }
		charging { depotRate chargerRate chargerPricePerTick depotPricePerTick }
	}
	activeDisruptions { ${DISRUPTION_FIELDS} }
`;

/** TickFrameQuery pages the replay log; zero/omitted bounds mean unset. */
export interface TickFrameQuery {
	fromTick?: number;
	toTick?: number;
	afterTick?: number;
	limit?: number;
}

/** ReplayInfo is the header and clock bounds for a rewatch. */
export interface ReplayInfo {
	id: string;
	displayName: string;
	tick: number;
	cityName: string;
}

export const api = {
	buyLicense: async (id: string, license: 'ROUTE_PLANNER' | 'AUTOPILOT'): Promise<Snapshot> => {
		const d = await mutate<{ deliveryBuyLicense: Snapshot }>(`mutation ($id: ID!, $license: Delivery_License!, $ownerToken: String) { deliveryBuyLicense(id: $id, license: $license, ownerToken: $ownerToken) { ${SNAPSHOT_FIELDS} } }`, { id, license, ownerToken: ownerTokenFor(id) });
		return d.deliveryBuyLicense;
	},
	driveTo: async (id: string, carId: string, x: number, y: number): Promise<Snapshot> => {
		const d = await mutate<{ deliveryDriveTo: Snapshot }>(`mutation ($id: ID!, $carId: ID!, $x: Int!, $y: Int!, $ownerToken: String) { deliveryDriveTo(id: $id, carId: $carId, x: $x, y: $y, ownerToken: $ownerToken) { ${SNAPSHOT_FIELDS} } }`, { id, carId, x, y, ownerToken: ownerTokenFor(id) });
		return d.deliveryDriveTo;
	},
	setAutoRun: async (id: string, carId: string, enabled: boolean): Promise<Snapshot> => {
		const d = await mutate<{ deliverySetAutoRun: Snapshot }>(`mutation ($id: ID!, $carId: ID!, $enabled: Boolean!, $ownerToken: String) { deliverySetAutoRun(id: $id, carId: $carId, enabled: $enabled, ownerToken: $ownerToken) { ${SNAPSHOT_FIELDS} } }`, { id, carId, enabled, ownerToken: ownerTokenFor(id) });
		return d.deliverySetAutoRun;
	},
	cancelDrive: async (id: string, carId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryCancelDrive: Snapshot }>(`mutation ($id: ID!, $carId: ID!, $ownerToken: String) { deliveryCancelDrive(id: $id, carId: $carId, ownerToken: $ownerToken) { ${SNAPSHOT_FIELDS} } }`, { id, carId, ownerToken: ownerTokenFor(id) });
		return d.deliveryCancelDrive;
	},
	/** Liveness probe. */
	health: async () => {
		const d = await post<{ health: { status: string } }>(
			`query { delivery { health { status } } }`
		);
		return d.health;
	},

	/**
	 * The exact authored city JSON (decoded/defaulted server-side) for a
	 * published city, a builtin, or the caller's own draft. Hidden or missing
	 * cities return null.
	 */
	cityConfig: async (id: string): Promise<string | null> => {
		const d = await post<{ cityConfig: string | null }>(
			`query ($id: ID!) { delivery { cityConfig(id: $id) } }`,
			{ id }
		);
		return d.cityConfig;
	},

	/** The city catalogue: published cities plus the caller's own drafts. */
	cities: async (): Promise<CityInfo[]> => {
		const d = await post<{ cities: CityInfo[] }>(`query {
			delivery { cities { id name width height status ownedByMe builtin ownerless } }
		}`);
		return d.cities ?? [];
	},

	/**
	 * One city's static map and metadata. Omitted id selects the server's
	 * default city. Missing cities and other players' drafts return null.
	 */
	city: async (id?: string): Promise<CityView | null> => {
		const d = await post<{ city: CityView | null }>(
			`query ($id: ID) { delivery { city(id: $id) { ${CITY_VIEW_FIELDS} } } }`,
			{ id: id ?? null }
		);
		return d.city;
	},

	/** Saved sessions; `mine` keeps the signed-in viewer's saves and needs auth. */
	sessions: async (options: {
		sort?: SessionSort;
		limit?: number;
		mine?: boolean;
	} = {}): Promise<SessionSummary[]> => {
		const d = await post<{ sessions: SessionSummary[] }>(
			`query ($sort: Delivery_SessionSort, $limit: Int, $mine: Boolean) {
				delivery { sessions(sort: $sort, limit: $limit, mine: $mine) { ${SESSION_SUMMARY_FIELDS} } }
			}`,
			{ sort: options.sort ?? null, limit: options.limit ?? null, mine: options.mine ?? null }
		);
		return d.sessions ?? [];
	},

	/** Ranked saved runs; an unsigned seed travels as a plain decimal string. */
	leaderboard: async (filters: LeaderboardFilters): Promise<LeaderboardRow[]> => {
		const checked = leaderboardFilters(new URLSearchParams({
			city: filters.cityId, mode: filters.mode, seed: filters.seed,
			finishedOnly: String(filters.finishedOnly), limit: String(filters.limit)
		}));
		const d = await post<{ leaderboard: LeaderboardRow[] }>(
			`query ($cityId: ID!, $mode: Delivery_Mode, $seed: String, $finishedOnly: Boolean, $limit: Int) {
				delivery { leaderboard(cityId: $cityId, mode: $mode, seed: $seed, finishedOnly: $finishedOnly, limit: $limit) {
					rank sessionId displayName accountName seed tier score endReason endTick createdAt
				} }
			}`,
			{ cityId: checked.cityId, mode: checked.mode, seed: checked.seed || null, finishedOnly: checked.finishedOnly, limit: checked.limit }
		);
		return d.leaderboard;
	},

	/**
	 * Every analytics series in one request: balances, delivered boxes,
	 * reputation, and the cumulative operational counters. Spending metrics
	 * return positive magnitudes.
	 */
	metricsHistory: async (
		ids: string[],
		options: { cityId?: string; fromTick?: number; toTick?: number; maxPoints?: number } = {}
	): Promise<Record<AnalyticsMetric, ValueSeries[]>> => {
		const d = await post<{
			money: ValueSeries[];
			boxesDelivered: ValueSeries[];
			reputation: ValueSeries[];
			deliveries: ValueSeries[];
			lateDeliveries: ValueSeries[];
			expiredOrders: ValueSeries[];
			ordersSpoiled: ValueSeries[];
			ordersCreated: ValueSeries[];
			deliveryIncome: ValueSeries[];
			orderFines: ValueSeries[];
			operationsSpend: ValueSeries[];
			wageSpend: ValueSeries[];
			maintenanceSpend: ValueSeries[];
			rentSpend: ValueSeries[];
			chargingSpend: ValueSeries[];
			towSpend: ValueSeries[];
			tows: ValueSeries[];
			ordersOpen: ValueSeries[];
			ordersUnassigned: ValueSeries[];
			ordersCarrying: ValueSeries[];
			streak: ValueSeries[];
			vehicleUpgradeSpend: ValueSeries[];
			leaseSpend: ValueSeries[];
			gigShareSpend: ValueSeries[];
			insuranceSpend: ValueSeries[];
			insuranceCovered: ValueSeries[];
			businessSpend: ValueSeries[];
			businessIncome: ValueSeries[];
			guaranteeBonus: ValueSeries[];
			surgeBonus: ValueSeries[];
			netWorth: ValueSeries[];
			score: ValueSeries[];
		}>(
			`query ($ids: [ID!], $cityId: ID, $fromTick: Int, $toTick: Int, $maxPoints: Int) {
				delivery {
					money: metricHistory(metric: MONEY, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					boxesDelivered: metricHistory(metric: BOXES_DELIVERED, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					reputation: metricHistory(metric: REPUTATION, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					deliveries: metricHistory(metric: DELIVERIES, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					lateDeliveries: metricHistory(metric: LATE_DELIVERIES, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					expiredOrders: metricHistory(metric: EXPIRED_ORDERS, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					ordersSpoiled: metricHistory(metric: ORDERS_SPOILED, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					ordersCreated: metricHistory(metric: ORDERS_CREATED, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					deliveryIncome: metricHistory(metric: DELIVERY_INCOME, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					orderFines: metricHistory(metric: ORDER_FINES, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					operationsSpend: metricHistory(metric: OPERATIONS_SPEND, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					wageSpend: metricHistory(metric: WAGE_SPEND, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					maintenanceSpend: metricHistory(metric: MAINTENANCE_SPEND, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					rentSpend: metricHistory(metric: RENT_SPEND, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					chargingSpend: metricHistory(metric: CHARGING_SPEND, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					towSpend: metricHistory(metric: TOW_SPEND, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					tows: metricHistory(metric: TOWS, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					ordersOpen: metricHistory(metric: ORDERS_OPEN, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					ordersUnassigned: metricHistory(metric: ORDERS_UNASSIGNED, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					ordersCarrying: metricHistory(metric: ORDERS_CARRYING, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					streak: metricHistory(metric: STREAK, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					vehicleUpgradeSpend: metricHistory(metric: VEHICLE_UPGRADE_SPEND, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					leaseSpend: metricHistory(metric: LEASE_SPEND, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					gigShareSpend: metricHistory(metric: GIG_SHARE_SPEND, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					insuranceSpend: metricHistory(metric: INSURANCE_SPEND, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					insuranceCovered: metricHistory(metric: INSURANCE_COVERED, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					businessSpend: metricHistory(metric: BUSINESS_SPEND, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					businessIncome: metricHistory(metric: BUSINESS_INCOME, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					guaranteeBonus: metricHistory(metric: GUARANTEE_BONUS, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					surgeBonus: metricHistory(metric: SURGE_BONUS, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					netWorth: metricHistory(metric: NET_WORTH, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
					score: metricHistory(metric: SCORE, ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
				}
			}`,
			{
				ids,
				cityId: options.cityId ?? null,
				fromTick: options.fromTick ?? null,
				toTick: options.toTick ?? null,
				maxPoints: options.maxPoints ?? 500
			}
		);
		return {
			MONEY: d.money ?? [],
			BOXES_DELIVERED: d.boxesDelivered ?? [],
			REPUTATION: d.reputation ?? [],
			DELIVERIES: d.deliveries ?? [],
			LATE_DELIVERIES: d.lateDeliveries ?? [],
			EXPIRED_ORDERS: d.expiredOrders ?? [],
			ORDERS_SPOILED: d.ordersSpoiled ?? [],
			ORDERS_CREATED: d.ordersCreated ?? [],
			DELIVERY_INCOME: d.deliveryIncome ?? [],
			ORDER_FINES: d.orderFines ?? [],
			OPERATIONS_SPEND: d.operationsSpend ?? [],
			WAGE_SPEND: d.wageSpend ?? [],
			MAINTENANCE_SPEND: d.maintenanceSpend ?? [],
			RENT_SPEND: d.rentSpend ?? [],
			CHARGING_SPEND: d.chargingSpend ?? [],
			TOW_SPEND: d.towSpend ?? [],
			TOWS: d.tows ?? [],
			ORDERS_OPEN: d.ordersOpen ?? [],
			ORDERS_UNASSIGNED: d.ordersUnassigned ?? [],
			ORDERS_CARRYING: d.ordersCarrying ?? [],
			STREAK: d.streak ?? [],
			VEHICLE_UPGRADE_SPEND: d.vehicleUpgradeSpend ?? [],
			LEASE_SPEND: d.leaseSpend ?? [],
			GIG_SHARE_SPEND: d.gigShareSpend ?? [],
			INSURANCE_SPEND: d.insuranceSpend ?? [],
			INSURANCE_COVERED: d.insuranceCovered ?? [],
			BUSINESS_SPEND: d.businessSpend ?? [],
			BUSINESS_INCOME: d.businessIncome ?? [],
			GUARANTEE_BONUS: d.guaranteeBonus ?? [],
			SURGE_BONUS: d.surgeBonus ?? [],
			NET_WORTH: d.netWorth ?? [],
			SCORE: d.score ?? []
		};
	},

	/**
	 * Wall-clock seconds since each session's first recorded tick, sampled at
	 * the recorded ticks. Reuses metricHistory's window and downsampling
	 * contract so the timing chart lines up with the other analytics charts.
	 */
	tickDurations: async (
		ids: string[],
		options: { cityId?: string; fromTick?: number; toTick?: number; maxPoints?: number } = {}
	): Promise<ValueSeries[]> => {
		const d = await post<{ tickDurations: ValueSeries[] }>(
			`query ($ids: [ID!], $cityId: ID, $fromTick: Int, $toTick: Int, $maxPoints: Int) {
				delivery {
					tickDurations(ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId points { tick value }
					}
				}
			}`,
			{
				ids,
				cityId: options.cityId ?? null,
				fromTick: options.fromTick ?? null,
				toTick: options.toTick ?? null,
				maxPoints: options.maxPoints ?? 500
			}
		);
		return d.tickDurations ?? [];
	},

	/**
	 * Per-tick fleet census for the selected sessions: the whole fleet
	 * (carClass "") plus one series per car class that existed. Counts are
	 * levels, so a class absent at a tick has no point there rather than zero.
	 */
	fleetHistory: async (
		ids: string[],
		options: { cityId?: string; fromTick?: number; toTick?: number; maxPoints?: number } = {}
	): Promise<FleetSeries[]> => {
		const d = await post<{ fleetHistory: FleetSeries[] }>(
			`query ($ids: [ID!], $cityId: ID, $fromTick: Int, $toTick: Int, $maxPoints: Int) {
				delivery {
					fleetHistory(ids: $ids, cityId: $cityId, fromTick: $fromTick, toTick: $toTick, maxPoints: $maxPoints) {
						sessionId cityId carClass points { tick value }
					}
				}
			}`,
			{
				ids,
				cityId: options.cityId ?? null,
				fromTick: options.fromTick ?? null,
				toTick: options.toTick ?? null,
				maxPoints: options.maxPoints ?? 500
			}
		);
		return d.fleetHistory ?? [];
	},

	session: async (id: string): Promise<Snapshot> => {
		const d = await post<{ session: Snapshot }>(
			`query ($id: ID!) { delivery { session(id: $id) { ${SNAPSHOT_FIELDS} } } }`,
			{ id }
		);
		return d.session;
	},

	/**
	 * The save's name and its last completed tick. Deliberately narrow: a full
	 * session snapshot would ship every order just to size a scrubber.
	 */
	replayInfo: async (id: string): Promise<ReplayInfo> => {
		const d = await post<{
			session: { id: string; displayName: string; tick: number; city: { name: string } };
		}>(
			`query ($id: ID!) {
				delivery { session(id: $id) { id displayName tick city { name } } }
			}`,
			{ id }
		);
		return {
			id: d.session.id,
			displayName: d.session.displayName,
			tick: d.session.tick,
			cityName: d.session.city.name
		};
	},

	/** One page of the recorded tick log, oldest first. */
	tickSnapshots: async (id: string, q: TickFrameQuery = {}): Promise<TickSnapshot[]> => {
		const d = await post<{ tickSnapshots: TickSnapshot[] }>(
			`query ($sessionId: ID!, $fromTick: Int, $toTick: Int, $afterTick: Int, $limit: Int) {
				delivery {
					tickSnapshots(sessionId: $sessionId, fromTick: $fromTick, toTick: $toTick, afterTick: $afterTick, limit: $limit) {
						${REPLAY_FRAME_FIELDS}
					}
				}
			}`,
			{
				sessionId: id,
				fromTick: q.fromTick ?? null,
				toTick: q.toTick ?? null,
				afterTick: q.afterTick ?? null,
				limit: q.limit ?? null
			}
		);
		return d.tickSnapshots ?? [];
	},

	/** A window of the city around one car: the cheap poll. */
	carView: async (id: string, carId: string, radius = 2): Promise<CarWindow> => {
		const d = await post<{ carView: CarWindow }>(
			`query ($id: ID!, $carId: ID!, $radius: Int!) {
				delivery {
					carView(id: $id, carId: $carId, radius: $radius) {
						rowSpan colSpan rows originX originY
						car { ${CAR_FIELDS} }
						visibleCars { ${CAR_FIELDS} }
						nearbyOrders { ${ORDER_FIELDS} }
					}
				}
			}`,
			{ id, carId, radius }
		);
		return d.carView;
	},

	/** Events newer than a tick, for incremental polling. */
	events: async (id: string, sinceTick = 0): Promise<EventView[]> => {
		const d = await post<{ events: { events: EventView[] } }>(
			`query ($id: ID!, $sinceTick: Int!) {
				delivery { events(id: $id, sinceTick: $sinceTick) { events { tick type message carId x y } } }
			}`,
			{ id, sinceTick }
		);
		return d.events?.events ?? [];
	},

	// --- mutations ---------------------------------------------------------

	/** Creates a session on a city (omitted = server default) and keeps the owner token. */
	createSession: async (
		id?: string,
		seed?: number | string,
		cityId?: string,
		mode: Delivery_Mode = 'STANDARD',
		displayName?: string
	): Promise<Snapshot> => {
		// Validate here, not in the server error path: a bad seed is a caller bug
		// and should never reach the network.
		const seedValue = seed === undefined ? null : unsignedSeed(String(seed));
		const d = await mutate<{ deliveryCreateSession: { session: Snapshot; ownerToken: string } }>(
			`mutation ($id: ID, $seed: String, $cityId: ID, $mode: Delivery_Mode, $displayName: String) {
				deliveryCreateSession(id: $id, seed: $seed, cityId: $cityId, mode: $mode, displayName: $displayName) { session { ${SNAPSHOT_FIELDS} } ownerToken }
			}`,
			{ id: id ?? null, seed: seedValue, cityId: cityId ?? null, mode, displayName: displayName?.trim() || null }
		);
		const { session, ownerToken } = d.deliveryCreateSession;
		rememberSession(session.id, ownerToken);
		return session;
	},

	/** Saves a new owned DRAFT city. config is raw city JSON. */
	createCity: async (id: string, config: string): Promise<CityView> => {
		const d = await mutate<{ deliveryCreateCity: CityView }>(
			`mutation ($id: ID!, $config: String!) {
				deliveryCreateCity(id: $id, config: $config) { ${CITY_VIEW_FIELDS} }
			}`,
			{ id, config }
		);
		return d.deliveryCreateCity;
	},

	/** Replaces an owned city (or a shipped/legacy city with an admin key); owners get DRAFT back. */
	updateCity: async (id: string, config: string): Promise<CityView> => {
		const d = await mutate<{ deliveryUpdateCity: CityView }>(
			`mutation ($id: ID!, $config: String!) {
				deliveryUpdateCity(id: $id, config: $config) { ${CITY_VIEW_FIELDS} }
			}`,
			{ id, config }
		);
		return d.deliveryUpdateCity;
	},

	/** Publishes an owner's draft after full validation. */
	publishCity: async (id: string): Promise<CityView> => {
		const d = await mutate<{ deliveryPublishCity: CityView }>(
			`mutation ($id: ID!) { deliveryPublishCity(id: $id) { ${CITY_VIEW_FIELDS} } }`,
			{ id }
		);
		return d.deliveryPublishCity;
	},

	/** Deletes an owned city (or a shipped/legacy city with an admin key). */
	deleteCity: async (id: string): Promise<boolean> => {
		const d = await mutate<{ deliveryDeleteCity: boolean }>(
			`mutation ($id: ID!) { deliveryDeleteCity(id: $id) }`,
			{ id }
		);
		return d.deliveryDeleteCity;
	},

	/** Checks raw city JSON without storing it. */
	validateCity: async (config: string): Promise<CityValidationResult> => {
		const d = await mutate<{ deliveryValidateCity: CityValidationResult }>(
			`mutation ($config: String!) { deliveryValidateCity(config: $config) { valid publishable issues } }`,
			{ config }
		);
		return d.deliveryValidateCity;
	},

	/**
	 * Queue one step for one car. Does not advance the clock. Returns that car
	 * only: position is unchanged until the next tick, and `lastReject` is still
	 * the previous tick's.
	 */
	moveCar: async (id: string, carId: string, directions: Direction[]): Promise<CarView> => {
		const d = await mutate<{ deliveryMoveCar: CarView }>(
			`mutation ($id: ID!, $ownerToken: String, $carId: ID!, $directions: [Delivery_Direction!]!) {
				deliveryMoveCar(id: $id, ownerToken: $ownerToken, carId: $carId, directions: $directions) { ${CAR_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), carId, directions }
		);
		return d.deliveryMoveCar;
	},

	setSpeed: async (id: string, speed: number): Promise<Snapshot> => {
		const d = await mutate<{ deliverySetSpeed: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $speed: Int!) {
				deliverySetSpeed(id: $id, ownerToken: $ownerToken, speed: $speed) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), speed }
		);
		return d.deliverySetSpeed;
	},

	/** Drop a car's queued steps so a replanned route starts from the next tick. */
	clearMoves: async (id: string, carId: string): Promise<CarView> => {
		const d = await mutate<{ deliveryClearMoves: CarView }>(
			`mutation ($id: ID!, $ownerToken: String, $carId: ID!) {
				deliveryClearMoves(id: $id, ownerToken: $ownerToken, carId: $carId) { ${CAR_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), carId }
		);
		return d.deliveryClearMoves;
	},

	assignOrder: async (id: string, orderId: string, carId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryAssignOrder: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $orderId: ID!, $carId: ID!) {
				deliveryAssignOrder(id: $id, ownerToken: $ownerToken, orderId: $orderId, carId: $carId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), orderId, carId }
		);
		return d.deliveryAssignOrder;
	},

	unassignOrder: async (id: string, orderId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryUnassignOrder: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $orderId: ID!) {
				deliveryUnassignOrder(id: $id, ownerToken: $ownerToken, orderId: $orderId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), orderId }
		);
		return d.deliveryUnassignOrder;
	},

	/** Refuse an order before pickup when the city has unlocked decline. */
	declineOrder: async (id: string, orderId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryDeclineOrder: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $orderId: ID!) {
				deliveryDeclineOrder(id: $id, ownerToken: $ownerToken, orderId: $orderId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), orderId }
		);
		return d.deliveryDeclineOrder;
	},

	/** Pay to restore a churned customer when satisfaction is unlocked. */
	winBackCustomer: async (id: string, customerId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryWinBackCustomer: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $customerId: ID!) {
				deliveryWinBackCustomer(id: $id, ownerToken: $ownerToken, customerId: $customerId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), customerId }
		);
		return d.deliveryWinBackCustomer;
	},

	buyCar: async (id: string, className: string, depotId = 'd_main'): Promise<Snapshot> => {
		const d = await mutate<{ deliveryBuyCar: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $className: String!, $depotId: ID!) {
				deliveryBuyCar(id: $id, ownerToken: $ownerToken, className: $className, depotId: $depotId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), className, depotId }
		);
		return d.deliveryBuyCar;
	},

	/**
	 * Prices fitting a modification on a car. The refusal, the stat line and the
	 * resale cost all come from the server, so no fit rule is re-implemented here.
	 */
	modQuote: async (id: string, carId: string, mod: string): Promise<ModQuote> => {
		const d = await post<{ modQuote: ModQuote }>(
			`query ($id: ID!, $carId: ID!, $mod: String!) {
				delivery { modQuote(id: $id, carId: $carId, mod: $mod) { mod price valid reason effects resaleAfter capacity maxBattery stepCost } }
			}`,
			{ id, carId, mod }
		);
		return d.modQuote;
	},

	/** Buy a modification for one car; the car must be parked at a depot. */
	fitMod: async (id: string, carId: string, mod: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryFitMod: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $carId: ID!, $mod: String!) {
				deliveryFitMod(id: $id, ownerToken: $ownerToken, carId: $carId, mod: $mod) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), carId, mod }
		);
		return d.deliveryFitMod;
	},

	/** Take a fitted modification off, paying the removal price. */
	removeMod: async (id: string, carId: string, mod: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryRemoveMod: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $carId: ID!, $mod: String!) {
				deliveryRemoveMod(id: $id, ownerToken: $ownerToken, carId: $carId, mod: $mod) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), carId, mod }
		);
		return d.deliveryRemoveMod;
	},

	/** Lease a class instead of buying it: a deposit now, a payment every month. */
	leaseCar: async (id: string, className: string, depotId = 'd_main'): Promise<Snapshot> => {
		const d = await mutate<{ deliveryLeaseCar: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $className: String!, $depotId: ID!) {
				deliveryLeaseCar(id: $id, ownerToken: $ownerToken, className: $className, depotId: $depotId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), className, depotId }
		);
		return d.deliveryLeaseCar;
	},

	/** Hand a leased vehicle back, paying the exit fee before its term ends. */
	endLease: async (id: string, carId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryEndLease: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $carId: ID!) {
				deliveryEndLease(id: $id, ownerToken: $ownerToken, carId: $carId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), carId }
		);
		return d.deliveryEndLease;
	},

	/** Put a car on a gig driver, or back on the payroll. */
	setGigDriver: async (id: string, carId: string, enabled: boolean): Promise<Snapshot> => {
		const d = await mutate<{ deliverySetGigDriver: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $carId: ID!, $enabled: Boolean!) {
				deliverySetGigDriver(id: $id, ownerToken: $ownerToken, carId: $carId, enabled: $enabled) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), carId, enabled }
		);
		return d.deliverySetGigDriver;
	},

	/** Enrol in or cancel the monthly insurance policy. */
	setInsurance: async (id: string, enabled: boolean): Promise<Snapshot> => {
		const d = await mutate<{ deliverySetInsurance: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $enabled: Boolean!) {
				deliverySetInsurance(id: $id, ownerToken: $ownerToken, enabled: $enabled) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), enabled }
		);
		return d.deliverySetInsurance;
	},

	/** Promise an order (true) or drop the promise (false), before pickup. */
	setOrderGuarantee: async (id: string, orderId: string, enabled: boolean): Promise<Snapshot> => {
		const d = await mutate<{ deliverySetOrderGuarantee: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $orderId: ID!, $enabled: Boolean!) {
				deliverySetOrderGuarantee(id: $id, ownerToken: $ownerToken, orderId: $orderId, enabled: $enabled) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), orderId, enabled }
		);
		return d.deliverySetOrderGuarantee;
	},

	/** Turn surge pricing on or off for one district. */
	setSurge: async (id: string, district: string, enabled: boolean): Promise<Snapshot> => {
		const d = await mutate<{ deliverySetSurge: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $district: String!, $enabled: Boolean!) {
				deliverySetSurge(id: $id, ownerToken: $ownerToken, district: $district, enabled: $enabled) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), district, enabled }
		);
		return d.deliverySetSurge;
	},

	/** Put a parked car on overtime for the current rush hour. */
	activateOvertime: async (id: string, carId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryActivateOvertime: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $carId: ID!) {
				deliveryActivateOvertime(id: $id, ownerToken: $ownerToken, carId: $carId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), carId }
		);
		return d.deliveryActivateOvertime;
	},

	/** Buy a kitchen at its current valuation. */
	buyBusiness: async (id: string, kitchenId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryBuyBusiness: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $kitchenId: ID!) {
				deliveryBuyBusiness(id: $id, ownerToken: $ownerToken, kitchenId: $kitchenId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), kitchenId }
		);
		return d.deliveryBuyBusiness;
	},

	/** Sell an owned kitchen at its current bid. */
	sellBusiness: async (id: string, kitchenId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliverySellBusiness: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $kitchenId: ID!) {
				deliverySellBusiness(id: $id, ownerToken: $ownerToken, kitchenId: $kitchenId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), kitchenId }
		);
		return d.deliverySellBusiness;
	},

	/** Set an owned kitchen's menu price as a percentage of the city base. */
	setMenuPrice: async (id: string, kitchenId: string, pricePct: number): Promise<Snapshot> => {
		const d = await mutate<{ deliverySetMenuPrice: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $kitchenId: ID!, $pct: Int!) {
				deliverySetMenuPrice(id: $id, ownerToken: $ownerToken, kitchenId: $kitchenId, pricePct: $pct) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), kitchenId, pct: pricePct }
		);
		return d.deliverySetMenuPrice;
	},

	/** Buy one extra preparation slot for an owned kitchen. */
	buyKitchenSlots: async (id: string, kitchenId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryBuyKitchenSlots: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $kitchenId: ID!) {
				deliveryBuyKitchenSlots(id: $id, ownerToken: $ownerToken, kitchenId: $kitchenId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), kitchenId }
		);
		return d.deliveryBuyKitchenSlots;
	},

	/** Authoritative quote; validity and price are never reconstructed in the browser. */
	buildQuote: async (id: string, kind: BuildKind, x: number, y: number): Promise<BuildQuote> => {
		const d = await post<{ buildQuote: BuildQuote }>(
			`query ($id: ID!, $kind: Delivery_BuildKind!, $x: Int!, $y: Int!) {
				delivery { buildQuote(id: $id, kind: $kind, x: $x, y: $y) { price valid reason } }
			}`,
			{ id, kind, x, y }
		);
		return d.buildQuote;
	},

	build: async (id: string, kind: BuildKind, x: number, y: number): Promise<Snapshot> => {
		const d = await mutate<{ deliveryBuild: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $kind: Delivery_BuildKind!, $x: Int!, $y: Int!) {
				deliveryBuild(id: $id, ownerToken: $ownerToken, kind: $kind, x: $x, y: $y) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), kind, x, y }
		);
		return d.deliveryBuild;
	},

	acceptContract: async (id: string, offerID: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryAcceptContract: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $offerID: ID!) {
				deliveryAcceptContract(id: $id, ownerToken: $ownerToken, offerID: $offerID) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), offerID }
		);
		return d.deliveryAcceptContract;
	},

	transferOrder: async (id: string, orderId: string, toCarId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryTransferOrder: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $orderId: ID!, $toCarId: ID!) {
				deliveryTransferOrder(id: $id, ownerToken: $ownerToken, orderId: $orderId, toCarId: $toCarId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), orderId, toCarId }
		);
		return d.deliveryTransferOrder;
	},

	sellCar: async (id: string, carId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliverySellCar: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $carId: ID!) {
				deliverySellCar(id: $id, ownerToken: $ownerToken, carId: $carId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), carId }
		);
		return d.deliverySellCar;
	},

	towCar: async (id: string, carId: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryTowCar: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String, $carId: ID!) {
				deliveryTowCar(id: $id, ownerToken: $ownerToken, carId: $carId) { ${SNAPSHOT_FIELDS} }
			}`,
			{ id, ownerToken: ownerTokenFor(id), carId }
		);
		return d.deliveryTowCar;
	},

	saveSession: async (id: string): Promise<Snapshot> => {
		const d = await mutate<{ deliverySaveSession: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String) { deliverySaveSession(id: $id, ownerToken: $ownerToken) { ${SNAPSHOT_FIELDS} } }`,
			{ id, ownerToken: ownerTokenFor(id) }
		);
		return d.deliverySaveSession;
	},

	/** Ends the run for good. Later mutations fail with GAME_OVER. */
	retire: async (id: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryRetire: Snapshot }>(
			`mutation ($id: ID!, $ownerToken: String) { deliveryRetire(id: $id, ownerToken: $ownerToken) { ${SNAPSHOT_FIELDS} } }`,
			{ id, ownerToken: ownerTokenFor(id) }
		);
		return d.deliveryRetire;
	},

	renameSession: async (id: string, displayName: string): Promise<Snapshot> => {
		const d = await mutate<{ deliveryRenameSession: Snapshot }>(
			`mutation ($id: ID!, $displayName: String!, $ownerToken: String) { deliveryRenameSession(id: $id, displayName: $displayName, ownerToken: $ownerToken) { ${SNAPSHOT_FIELDS} } }`,
			{ id, displayName, ownerToken: ownerTokenFor(id) }
		);
		return d.deliveryRenameSession;
	},

	deleteSession: async (id: string): Promise<boolean> => {
		const d = await mutate<{ deliveryDeleteSession: boolean }>(
			`mutation ($id: ID!, $ownerToken: String) { deliveryDeleteSession(id: $id, ownerToken: $ownerToken) }`,
			{ id, ownerToken: ownerTokenFor(id) }
		);
		if (d.deliveryDeleteSession) forgetOwnerTokens([id]);
		return d.deliveryDeleteSession;
	},

	/** Whether this browser may change the session; false means spectate. Never an error. */
	canPlay: async (id: string): Promise<boolean> => {
		const d = await post<{ canPlaySession: boolean }>(
			`query ($id: ID!, $ownerToken: String) { delivery { canPlaySession(id: $id, ownerToken: $ownerToken) } }`,
			{ id, ownerToken: ownerTokenFor(id) }
		);
		return d.canPlaySession;
	},

	/** Attaches this browser's guest sessions to the signed-in account. */
	claimSessions: async (claims: { sessionID: string; ownerToken: string }[]): Promise<{ sessionID: string; status: ClaimStatus }[]> => {
		const d = await mutate<{ deliveryClaimSessions: { sessionID: string; status: ClaimStatus }[] }>(
			`mutation ($claims: [Delivery_SessionClaimInput!]!) { deliveryClaimSessions(claims: $claims) { sessionID status } }`,
			{ claims }
		);
		return d.deliveryClaimSessions ?? [];
	}
};
