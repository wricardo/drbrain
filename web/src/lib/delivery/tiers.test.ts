import { describe, expect, it } from 'vitest';
import type { TierView } from './api';
import { parseRules, type TierRule } from './rules';
import { newlyAppliedTiers, nextTierRule, tierRequirements } from './tiers';

const tier = (over: Partial<TierView> = {}): TierView => ({
	id: 't1', index: 1, title: 'Corner Charger', description: 'A new district.',
	applied: false, appliedTick: 0,
	eligible: true, unmet: [], unlocks: [], ...over
});
const rule: TierRule = {
	id: 't1', title: 'Corner Charger', description: '',
	minTick: 180, minDeliveries: 3, minReputation: 4.5
};

describe('tier requirements', () => {
	it('compares the unrounded threshold inclusively for all three requirements', () => {
		expect(tierRequirements(rule, 179, 2, 4.499).map((r) => r.met)).toEqual([false, false, false]);
		expect(tierRequirements(rule, 180, 3, 4.5).map((r) => r.met)).toEqual([true, true, true]);
		expect(tierRequirements({ ...rule, minTick: 0, minDeliveries: 0, minReputation: 0 }, 0, 0, 0)).toEqual([]);
	});

	it('uses authored absolute ticks, but procedural ticks relative to the previous applied tier', () => {
		const rules = { tiers: [rule], procedural: { minTicksInTier: 2400 }, creditConfigured: true };
		const previous = tier({ id: 'old', index: 0, applied: true, appliedTick: 900 });
		expect(nextTierRule(tier(), [previous, tier()], rules)).toEqual(rule);
		const generated = tier({ id: 'procedural_0' });
		const result = nextTierRule(generated, [previous, generated], rules);
		expect(result?.minTick).toBe(3300);
		expect(result?.minDeliveries).toBe(0);
		expect(nextTierRule(generated, [generated], rules)).toBeNull();
		expect(nextTierRule(generated, [previous, generated], null)).toBeNull();
	});

	it('parses only the requirements a tier is gated on: nothing is priced', () => {
		const rules = parseRules(JSON.stringify({
			tiers: [{ id: 't1', requires: { min_tick: 180 } }],
			procedural: { min_ticks_in_tier: 2400 },
			credit: { credit_base: 0 }
		}));
		expect(rules.tiers[0]).toMatchObject({ minTick: 180, minDeliveries: 0, minReputation: 0 });
		expect(rules.procedural).toEqual({ minTicksInTier: 2400 });
		expect(rules.creditConfigured).toBe(true);
		expect(parseRules('{}').procedural).toBeNull();
	});
});

describe('unlock transitions', () => {
	it('includes every newly applied tier across coalesced subscription frames without replaying history', () => {
		const start = tier({ id: 'start', index: 0, applied: true });
		const applied = tier({ applied: true, appliedTick: 100 });
		const later = tier({ id: 't2', index: 2, applied: true, appliedTick: 200 });
		const previous = [start, tier(), tier({ id: 't2', index: 2 })];
		expect(newlyAppliedTiers(previous, [start, applied, later])).toEqual([applied, later]);
		expect(newlyAppliedTiers([start, applied, later], [start, applied, later])).toEqual([]);
	});
});
