import { describe, expect, it } from 'vitest';
import type { TierView } from './api';
import { parseRules, type TierRule } from './rules';
import {
	councilCountdown, forcedTierFee, newlyAppliedTiers, nextTierRule, tierBuyReason, tierRequirements
} from './tiers';

const tier = (over: Partial<TierView> = {}): TierView => ({
	id: 't1', index: 1, title: 'Corner Charger', description: 'A new district.',
	licensePrice: 400, applied: false, appliedTick: 0, forced: false,
	eligible: true, unmet: [], councilDueTick: null, unlocks: [], ...over
});
const rule: TierRule = {
	id: 't1', title: 'Corner Charger', description: '', licensePrice: 400,
	minTick: 180, minDeliveries: 3, minReputation: 4.5, graceTicks: 100, feeShare: 0.5
};
const funds = { money: 400, creditLimit: 0, relaxedCredit: false, busy: false, runOver: false };

describe('council timing and fees', () => {
	it('has no progress bar for an unstarted or disabled clock', () => {
		expect(councilCountdown(null, 20, 100)).toBeNull();
		expect(councilCountdown(undefined, 20, 100)).toBeNull();
		expect(councilCountdown(120, 20, 0)).toBeNull();
	});

	it('clamps progress before the grace period and at or beyond the due tick', () => {
		expect(councilCountdown(250, 100, 100)).toEqual({ remaining: 150, elapsed: 0, total: 100 });
		expect(councilCountdown(250, 200, 100)).toEqual({ remaining: 50, elapsed: 50, total: 100 });
		expect(councilCountdown(250, 250, 100)).toEqual({ remaining: 0, elapsed: 100, total: 100 });
		expect(councilCountdown(250, 251, 100)).toEqual({ remaining: 0, elapsed: 100, total: 100 });
	});

	it('rounds fees half up like the engine, including free and full-price expansion', () => {
		expect(forcedTierFee(401, 0.5)).toBe(201);
		expect(forcedTierFee(400, 0)).toBe(0);
		expect(forcedTierFee(400, 1)).toBe(400);
		expect(forcedTierFee(0, 0.5)).toBe(0);
		expect(forcedTierFee(101, 0.333)).toBe(34);
	});
});

describe('tier requirements', () => {
	it('compares the unrounded threshold inclusively for all three requirements', () => {
		expect(tierRequirements(rule, 179, 2, 4.499).map((r) => r.met)).toEqual([false, false, false]);
		expect(tierRequirements(rule, 180, 3, 4.5).map((r) => r.met)).toEqual([true, true, true]);
		expect(tierRequirements({ ...rule, minTick: 0, minDeliveries: 0, minReputation: 0 }, 0, 0, 0)).toEqual([]);
	});

	it('uses authored absolute ticks, but procedural ticks relative to the previous applied tier', () => {
		const rules = {
			tiers: [rule], procedural: { minTicksInTier: 2400, graceTicks: 4800, feeShare: 0.5 },
			creditConfigured: true
		};
		const previous = tier({ id: 'old', index: 0, applied: true, appliedTick: 900 });
		expect(nextTierRule(tier(), [previous, tier()], rules)).toEqual(rule);
		const generated = tier({ id: 'procedural_0' });
		const result = nextTierRule(generated, [previous, generated], rules);
		expect(result?.minTick).toBe(3300);
		expect(result?.graceTicks).toBe(4800);
		expect(nextTierRule(generated, [generated], rules)).toBeNull();
		expect(nextTierRule(generated, [previous, generated], null)).toBeNull();
	});

	it('preserves free council fees and disabled council clocks from city config', () => {
		const rules = parseRules(JSON.stringify({
			tiers: [{ id: 't1', requires: { min_tick: 180 }, council_grace_ticks: 0, forced_fee_share: 0 }],
			procedural: { min_ticks_in_tier: 2400, council_grace_ticks: 4800, forced_fee_share: 0 },
			credit: { credit_base: 0 }
		}));
		expect(rules.tiers[0]).toMatchObject({ minTick: 180, minDeliveries: 0, graceTicks: 0, feeShare: 0 });
		expect(rules.procedural).toEqual({ minTicksInTier: 2400, graceTicks: 4800, feeShare: 0 });
		expect(rules.creditConfigured).toBe(true);
		expect(parseRules('{}').procedural).toBeNull();
	});
});

describe('tier purchase eligibility', () => {
	it('allows the exact cash plus credit boundary, including an already-negative balance', () => {
		expect(tierBuyReason(tier(), { ...funds, money: 399 })).toBe('Need $1 more cash or available credit.');
		expect(tierBuyReason(tier(), funds)).toBeNull();
		expect(tierBuyReason(tier(), { ...funds, money: -100, creditLimit: 500 })).toBeNull();
		expect(tierBuyReason(tier(), { ...funds, money: -101, creditLimit: 500 })).toBe('Need $1 more cash or available credit.');
	});

	it('waives the spending limit only for enabled relaxed credit, never requirements or run state', () => {
		expect(tierBuyReason(tier(), { ...funds, money: -1000, relaxedCredit: true })).toBeNull();
		const unavailable = tier({ eligible: false, unmet: ['needs tick 180 (now 5)'] });
		expect(tierBuyReason(unavailable, { ...funds, relaxedCredit: true })).toBe('needs tick 180 (now 5)');
		expect(tierBuyReason(tier(), { ...funds, runOver: true })).toBe('This run has ended.');
		expect(tierBuyReason(tier(), { ...funds, busy: true })).toBe('Waiting for the current action…');
		expect(tierBuyReason(tier({ eligible: false }), funds)).toBe('Tier requirements are not met yet.');
	});
});

describe('unlock transitions', () => {
	it('includes every newly applied tier across coalesced subscription frames without replaying history', () => {
		const start = tier({ id: 'start', index: 0, applied: true });
		const bought = tier({ applied: true, appliedTick: 100 });
		const forced = tier({ id: 't2', index: 2, applied: true, forced: true, appliedTick: 200 });
		const previous = [start, tier(), tier({ id: 't2', index: 2 })];
		expect(newlyAppliedTiers(previous, [start, bought, forced])).toEqual([bought, forced]);
		expect(newlyAppliedTiers([start, bought, forced], [start, bought, forced])).toEqual([]);
	});
});
