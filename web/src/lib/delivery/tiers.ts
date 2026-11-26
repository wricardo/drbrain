import type { Snapshot, TierView } from './api';
import type { CityRules, TierRule } from './rules';

export type TierRules = Pick<CityRules, 'tiers' | 'procedural' | 'creditConfigured'>;
export type ModifierView = Snapshot['modifiers'][number];

/** Procedural requirements start at the previous purchase, not at tick zero. */
export function nextTierRule(tier: TierView, tiers: TierView[], rules: TierRules | null): TierRule | null {
	if (!rules) return null;
	const authored = rules.tiers.find((rule) => rule.id === tier.id);
	if (authored) return authored;
	const previous = tiers.find((value) => value.index === tier.index - 1 && value.applied);
	if (!rules.procedural || tier.index < rules.tiers.length || !previous) return null;
	return {
		id: tier.id, title: tier.title, description: tier.description, licensePrice: tier.licensePrice,
		minTick: previous.appliedTick + rules.procedural.minTicksInTier,
		minDeliveries: 0, minReputation: 0,
		graceTicks: rules.procedural.graceTicks, feeShare: rules.procedural.feeShare
	};
}

export function tierRequirements(rule: TierRule, tick: number, deliveries: number, reputation: number) {
	return [
		{ id: 'tick', label: 'Reach tick', target: rule.minTick, current: tick },
		{ id: 'deliveries', label: 'On-time deliveries', target: rule.minDeliveries, current: deliveries },
		{ id: 'reputation', label: 'Reputation', target: rule.minReputation, current: reputation }
	].filter((requirement) => requirement.target > 0)
		.map((requirement) => ({ ...requirement, met: requirement.current >= requirement.target }));
}

export function councilCountdown(dueTick: number | null | undefined, tick: number, graceTicks: number) {
	if (dueTick == null || graceTicks <= 0) return null;
	const remaining = Math.max(0, dueTick - tick);
	const elapsed = Math.min(graceTicks, Math.max(0, graceTicks - remaining));
	return { remaining, elapsed, total: graceTicks };
}

/** Same non-negative half-up rounding and price cap as stepCouncil. */
export function forcedTierFee(price: number, share: number): number {
	return Math.min(price, Math.round(price * share));
}

export function tierBuyReason(tier: TierView, options: {
	money: number; creditLimit: number; relaxedCredit: boolean; busy: boolean; runOver: boolean;
}): string | null {
	if (options.runOver) return 'This run has ended.';
	if (options.busy) return 'Waiting for the current action…';
	if (!tier.eligible) return tier.unmet.join('; ') || 'Tier requirements are not met yet.';
	const available = options.money + options.creditLimit;
	if (!options.relaxedCredit && available < tier.licensePrice) {
		return `Need $${(tier.licensePrice - available).toLocaleString('en-US')} more cash or available credit.`;
	}
	return null;
}

const mechanics: Record<string, { title: string; sentence: string; section: string }> = {
	charging_purchase: { title: 'Charger purchases', sentence: 'Buy roadside chargers to extend your fleet’s reach.', section: 'cars' },
	decline: { title: 'Decline orders', sentence: 'Decline work before pickup to focus your fleet on orders it can finish.', section: 'orders' },
	satisfaction: { title: 'Customer satisfaction', sentence: 'Reliable service keeps customers happy, while failures can make them leave.', section: 'reputation' },
	district_rep: { title: 'District service', sentence: 'Recent outcomes in each district now affect its delivery pay.', section: 'reputation' },
	calendar: { title: 'Rush hours', sentence: 'Demand now follows the daily calendar, so position and charge around peaks.', section: 'clock' },
	economy: { title: 'Operating costs', sentence: 'Wages, maintenance and rent make idle fleet capacity a real expense.', section: 'money' },
	credit: { title: 'Credit line', sentence: 'Purchases can use credit, but standard runs must cover debt and interest before bankruptcy.', section: 'money' },
	kitchen_prep: { title: 'Kitchen preparation', sentence: 'Kitchens need time and free preparation slots before an order is ready to collect.', section: 'orders' },
	route_planner: { title: 'Route planning', sentence: 'Buy a route-planner licence to use click-to-drive and per-car auto-run.', section: 'automation' },
	dispatcher: { title: 'Dispatcher rules', sentence: 'Buy a dispatcher licence to assign or decline orders with ordered rules.', section: 'automation' },
	procedural: { title: 'Endless districts', sentence: 'Each further tier opens generated districts and can stack another ascension modifier.', section: 'growth' },
	bulk: { title: 'Bulk orders', sentence: 'Larger orders need a vehicle with enough cargo capacity.', section: 'orders' },
	express: { title: 'Express orders', sentence: 'Express deliveries trade tighter deadlines for higher pay.', section: 'orders' },
	vip: { title: 'VIP orders', sentence: 'Premium VIP work depends on strong customer satisfaction and district service.', section: 'orders' },
	cold_chain: { title: 'Cold-chain orders', sentence: 'Cold cargo must reach its destination before its spoil timer runs out.', section: 'orders' },
	scheduled: { title: 'Scheduled orders', sentence: 'Scheduled pickups require arriving within their announced pickup window.', section: 'orders' },
	batch: { title: 'Batch deliveries', sentence: 'Complete a group of kitchen pickups and drops on time to earn its batch bonus.', section: 'orders' },
	vehicle_access: { title: 'Vehicle access rules', sentence: 'Vehicle classes have different lane access, terrain restrictions and peak-hour bans.', section: 'cars' }
};

export function unlockHelp(mechanic: string) {
	const detail = mechanics[mechanic] ?? {
		title: mechanic.replaceAll('_', ' '),
		sentence: `The ${mechanic.replaceAll('_', ' ')} mechanic is now available in this city.`,
		section: 'growth'
	};
	return { ...detail, href: `/delivery/how-to-play#${detail.section}` };
}

/** Do not replay old unlocks when opening a saved session or switching cities. */
export function newlyAppliedTiers(previous: TierView[], current: TierView[]): TierView[] {
	const appliedIds = new Set(previous.filter((tier) => tier.applied).map((tier) => tier.id));
	return current.filter((tier) => tier.applied && !appliedIds.has(tier.id));
}
