import type { Snapshot } from './api';

export function runwayTone(months: number): 'green' | 'amber' | 'red' {
	return months >= 2 ? 'green' : months >= 1 ? 'amber' : 'red';
}
export function moneyWithCredit(cash: number, credit: number): string {
	return `$${cash.toLocaleString('en-US')} / credit $${credit.toLocaleString('en-US')}`;
}
// unsignedSeed validates the seed label a run travels under, and returns it
// unchanged. A seed names a world, so any text is valid; only blank and an
// oversized value are rejected, matching the server. Labels are strings on the
// wire because a uint64 does not survive a JavaScript Number (anything above
// 2^53 rounds) and because text seeds have no numeric form at all.
export function unsignedSeed(seed: string): string {
	const label = seed.trim();
	if (!label) throw new Error('Seed must not be blank.');
	if (label.length > 64) throw new Error('Seed must be at most 64 characters.');
	return label;
}
export function scoreBreakdown(s: Snapshot) {
	const terminal = s.ledger.deliveries + s.ledger.lateDeliveries + s.ledger.expiredOrders + s.ledger.ordersSpoiled + s.ledger.declinedOrders;
	return {
		tier: s.tier * 1000,
		cash: Math.floor(Math.max(0, s.ledger.money - s.startingMoney + s.cars.reduce((sum, car) => sum + car.resaleValue, 0)) / 100),
		fleet: s.cars.reduce((sum, car) => sum + car.resaleValue, 0),
		service: terminal ? Math.round(s.ledger.deliveries / terminal * 100) * 10 : 0
	};
}
