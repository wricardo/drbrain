import type { Snapshot, TierView } from './api';
import type { CityRules, TierRule } from './rules';

export type TierRules = Pick<CityRules, 'tiers' | 'procedural' | 'creditConfigured'>;
export type ModifierView = Snapshot['modifiers'][number];

/** Procedural requirements start at the previous tier's application tick. */
export function nextTierRule(tier: TierView, tiers: TierView[], rules: TierRules | null): TierRule | null {
	if (!rules) return null;
	const authored = rules.tiers.find((rule) => rule.id === tier.id);
	if (authored) return authored;
	const previous = tiers.find((value) => value.index === tier.index - 1 && value.applied);
	if (!rules.procedural || tier.index < rules.tiers.length || !previous) return null;
	return {
		id: tier.id, title: tier.title, description: tier.description,
		minTick: previous.appliedTick + rules.procedural.minTicksInTier,
		minDeliveries: 0, minReputation: 0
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

/** page is the manual page and anchor under /delivery/how-to-play. */
const mechanics: Record<string, { title: string; sentence: string; page: string }> = {
	charging_purchase: { title: 'Charger purchases', sentence: 'Buy roadside chargers to extend your fleet’s reach.', page: 'money#building' },
	decline: { title: 'Decline orders', sentence: 'Decline work before pickup to focus your fleet on orders it can finish.', page: 'orders#decline' },
	satisfaction: { title: 'Customer satisfaction', sentence: 'Reliable service keeps customers happy, while failures can make them leave.', page: 'customers#satisfaction' },
	district_rep: { title: 'District service', sentence: 'Recent outcomes in each district now affect its delivery pay.', page: 'customers#district-pay' },
	calendar: { title: 'Rush hours', sentence: 'Demand now follows the daily calendar, so position and charge around peaks.', page: 'customers#rush-hours' },
	economy: { title: 'Operating costs', sentence: 'Wages, maintenance and rent make idle fleet capacity a real expense.', page: 'money#operating' },
	credit: { title: 'Credit line', sentence: 'Purchases can use credit, but standard runs must cover debt and interest before bankruptcy.', page: 'money#credit' },
	kitchen_prep: { title: 'Kitchen preparation', sentence: 'Kitchens need time and free preparation slots before an order is ready to collect.', page: 'orders#preparation' },
	route_planner: { title: 'Route planning', sentence: 'Buy the route-planner licence for click-to-drive and the autopilot licence for per-car auto-run.', page: 'fleet#automation' },
	procedural: { title: 'Endless districts', sentence: 'Each further tier opens generated districts and can stack another ascension modifier.', page: 'city#endless' },
	bulk: { title: 'Bulk orders', sentence: 'Larger orders need a vehicle with enough cargo capacity.', page: 'orders#kinds' },
	express: { title: 'Express orders', sentence: 'Express deliveries trade tighter deadlines for higher pay.', page: 'orders#kinds' },
	vip: { title: 'VIP orders', sentence: 'Premium VIP work depends on strong customer satisfaction and district service.', page: 'orders#kinds' },
	cold_chain: { title: 'Cold-chain orders', sentence: 'Cold cargo must reach its destination before its spoil timer runs out.', page: 'orders#kinds' },
	scheduled: { title: 'Scheduled orders', sentence: 'Scheduled pickups require arriving within their announced pickup window.', page: 'orders#kinds' },
	batch: { title: 'Batch deliveries', sentence: 'Complete a group of kitchen pickups and drops on time to earn its batch bonus.', page: 'orders#kinds' },
	vehicle_access: { title: 'Vehicle access rules', sentence: 'Vehicle classes have different lane access, terrain restrictions and peak-hour bans.', page: 'fleet#access' },
	transfer: { title: 'Cargo transfer', sentence: 'Vehicles on the same depot can hand picked-up cargo to each other.', page: 'fleet#transfer' },
	infrastructure: { title: 'Infrastructure', sentence: 'Roads, bridges, depots and charging hubs can now be built.', page: 'money#building' },
	contracts: { title: 'Contracts', sentence: 'Monthly offers pay a bonus for meeting a target and a penalty for missing it.', page: 'events#contracts' },
	disruptions: { title: 'Disruptions', sentence: 'Storms, outages, closures, festivals and strikes are announced before they start.', page: 'events#disruptions' }
};

export function unlockHelp(mechanic: string) {
	const { page, ...detail } = mechanics[mechanic] ?? {
		title: mechanic.replaceAll('_', ' '),
		sentence: `The ${mechanic.replaceAll('_', ' ')} mechanic is now available in this city.`,
		page: 'city#mechanics'
	};
	return { ...detail, href: `/delivery/how-to-play/${page}` };
}

/** Do not replay old unlocks when opening a saved session or switching cities. */
export function newlyAppliedTiers(previous: TierView[], current: TierView[]): TierView[] {
	const appliedIds = new Set(previous.filter((tier) => tier.applied).map((tier) => tier.id));
	return current.filter((tier) => tier.applied && !appliedIds.has(tier.id));
}
