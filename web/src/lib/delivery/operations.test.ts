import { describe, expect, it } from 'vitest';
import { automationPrices, moneyWithCredit, runwayTone, scoreBreakdown, seedLiteral, validateRule, type RuleDraft } from './operations';
import type { Snapshot } from './api';

const rule: RuleDraft = { priority: 0, enabled: true, kinds: [], districts: [], maxBoxes: 0, minPay: 0, classes: [], pick: 'NEAREST', autoDecline: false };
describe('economy display', () => {
	it('uses exact runway thresholds', () => {
		expect([0, .99, 1, 1.99, 2, 10].map(runwayTone)).toEqual(['red', 'red', 'amber', 'amber', 'green', 'green']);
	});
	it('formats debt and credit explicitly', () => expect(moneyWithCredit(-1240, 2000)).toBe('$-1,240 / credit $2,000'));
	it('scores with opening capital, resale, late and declined outcomes', () => {
		const snap = { tier: 2, startingMoney: 500, cars: [{ resaleValue: 170 }], ledger: { money: 400, deliveries: 7, lateDeliveries: 1, expiredOrders: 1, ordersSpoiled: 0, declinedOrders: 1 } } as unknown as Snapshot;
		expect(scoreBreakdown(snap)).toEqual({ tier: 2000, cash: 0, fleet: 170, service: 700 });
	});
	it('includes spoiled outcomes in service scoring without counting them as deliveries', () => {
		const snap = { tier: 0, startingMoney: 0, cars: [], ledger: { money: 0, deliveries: 1, lateDeliveries: 0, expiredOrders: 0, ordersSpoiled: 1, declinedOrders: 0 } } as unknown as Snapshot;
		expect(scoreBreakdown(snap).service).toBe(500);
	});
});
describe('exact unsigned seed literals', () => {
	it('preserves every bit through the signed GraphQL scalar', () => {
		expect(seedLiteral('18446744073709551615')).toBe('-1');
		expect(seedLiteral('9223372036854775808')).toBe('-9223372036854775808');
		expect(seedLiteral('9007199254740993')).toBe('9007199254740993');
	});
	it('rejects non-decimal input and overflow', () => {
		for (const value of ['-1', '1e3', '0) { injected }', '18446744073709551616']) expect(() => seedLiteral(value)).toThrow();
	});
});
describe('dispatcher form validation', () => {
	it('allows empty filters and unrestricted box count', () => expect(validateRule(rule)).toBeNull());
	it('rejects negative and fractional bounds', () => {
		for (const maxBoxes of [-1, 1.5, NaN]) expect(validateRule({ ...rule, maxBoxes })).not.toBeNull();
		for (const minPay of [-1, 1.5, Infinity]) expect(validateRule({ ...rule, minPay })).not.toBeNull();
	});
	it('rejects empty district/class names and invalid policies', () => {
		expect(validateRule({ ...rule, districts: [' '] })).not.toBeNull();
		expect(validateRule({ ...rule, classes: [''] })).not.toBeNull();
		expect(validateRule({ ...rule, pick: 'OTHER' as RuleDraft['pick'] })).not.toBeNull();
	});
	it('reads configured prices without inventing a fallback', () => {
		expect(automationPrices(null)).toBeNull();
		expect(automationPrices('{"automation":{"route_planner_price":10,"route_planner_per_day":2}}')?.route_planner_price).toBe(10);
	});
});
