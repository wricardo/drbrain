import { describe, expect, it } from 'vitest';
import { moneyWithCredit, runwayTone, scoreBreakdown, unsignedSeed } from './operations';
import type { Snapshot } from './api';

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
describe('exact seed labels', () => {
	it('accepts any text, so a word names a world as well as a number', () => {
		expect(unsignedSeed('7')).toBe('7');
		expect(unsignedSeed('euaeuaeu')).toBe('euaeuaeu');
		expect(unsignedSeed('18446744073709551615')).toBe('18446744073709551615');
		// Trimmed, never mangled: the trimmed form is what the server stores.
		expect(unsignedSeed('  rush hour  ')).toBe('rush hour');
	});
	it('rejects only what cannot name a world', () => {
		for (const value of ['', '   ', 'x'.repeat(65)]) expect(() => unsignedSeed(value)).toThrow();
	});
});
