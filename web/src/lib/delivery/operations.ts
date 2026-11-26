import type { Snapshot } from './api';

export function runwayTone(months: number): 'green' | 'amber' | 'red' {
	return months >= 2 ? 'green' : months >= 1 ? 'amber' : 'red';
}
export function moneyWithCredit(cash: number, credit: number): string {
	return `$${cash.toLocaleString('en-US')} / credit $${credit.toLocaleString('en-US')}`;
}
export function seedLiteral(seed: string): string {
	if (!/^\d+$/.test(seed)) throw new Error('Seed must be an unsigned decimal integer.');
	const n = BigInt(seed);
	if (n > (1n << 64n) - 1n) throw new Error('Seed exceeds 64 bits.');
	return BigInt.asIntN(64, n).toString();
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
export interface RuleDraft {
	id?: string; priority: number; enabled: boolean; kinds: string[]; districts: string[];
	maxBoxes: number; minPay: number; classes: string[]; pick: 'NEAREST' | 'LEAST_LOADED' | 'MOST_BATTERY'; autoDecline: boolean;
}
export function validateRule(rule: RuleDraft): string | null {
	if (!Number.isSafeInteger(rule.maxBoxes) || rule.maxBoxes < 0) return 'Maximum boxes must be a non-negative whole number (0 means any).';
	if (!Number.isSafeInteger(rule.minPay) || rule.minPay < 0) return 'Minimum pay must be a non-negative whole number.';
	if (!['NEAREST', 'LEAST_LOADED', 'MOST_BATTERY'].includes(rule.pick)) return 'Choose a vehicle selection policy.';
	if (rule.districts.some((value) => !value.trim()) || rule.classes.some((value) => !value.trim())) return 'Remove empty district or vehicle class names.';
	return null;
}
export interface AutomationPrices { route_planner_price: number; route_planner_per_day: number; dispatcher_price?: number; dispatcher_per_day?: number }
export function automationPrices(raw: string | null): AutomationPrices | null {
	try {
		const a = JSON.parse(raw ?? 'null')?.automation;
		if (!a || !Number.isSafeInteger(a.route_planner_price) || !Number.isSafeInteger(a.route_planner_per_day)) return null;
		return a;
	} catch { return null; }
}
