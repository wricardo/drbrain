import { describe, expect, it } from 'vitest';
import type { OrderView } from './api';
import { formatCountdown, groupOrders, countOpenOrders } from './orders';

const order = (id: string, overrides: Partial<OrderView> = {}): OrderView => ({
	id, item: 'pizza', itemName: 'Pizza', quantity: 2, kind: 'STANDARD',
	kitchen: { id: 'k', name: 'Kitchen', x: 0, y: 0, chargeSlots: 0, queueLength: null, slots: null, satisfaction: null, churned: false, churnedUntil: null, district: null }, customer: { id, name: id, x: 0, y: 0, chargeSlots: 0, queueLength: null, slots: null, satisfaction: null, churned: false, churnedUntil: null, district: null },
	district: 'Harbour', payMultiplier: 1, state: 'PENDING', assignedCar: null,
	car: null, createdTick: 0, readyTick: 0, spoilTick: null, batchId: null, declinedTick: 0,
	deadlineTick: 50, ticksLeft: 50, reward: 20, paid: 0, late: false, guaranteed: false,
	...overrides
});

describe('countdown formatting', () => {
	it('preserves the inclusive deadline and distinguishes overdue ticks', () => {
		expect(formatCountdown(10)).toBe('10 ticks left');
		expect(formatCountdown(1)).toBe('1 tick left');
		expect(formatCountdown(0)).toBe('0 ticks left');
		expect(formatCountdown(-1)).toBe('overdue');
	});
	it('uses the same tick boundary for prep, scheduled pickup and spoil', () => {
		expect(formatCountdown(1, '')).toBe('1 tick');
		expect(formatCountdown(0, 'remaining')).toBe('0 ticks remaining');
		expect(formatCountdown(25 - 20, 'remaining')).toBe('5 ticks remaining');
	});
});

describe('order grouping and sorting', () => {
	it('groups non-adjacent batch members and sums only unpicked boxes', () => {
		const input = [
			order('a', { batchId: 'b1', kind: 'BATCH', quantity: 4 }),
			order('solo', { quantity: 1 }),
			order('b', { batchId: 'b1', kind: 'BATCH', quantity: 7 }),
			order('c', { batchId: 'b1', kind: 'BATCH', quantity: 3, state: 'PICKED_UP' })
		];
		const groups = groupOrders(input, 'deadline');
		expect(groups).toHaveLength(2);
		expect(groups[0]).toMatchObject({ id: 'batch:b1', batchId: 'b1', boxes: 11 });
		expect(groups[0].orders.map((o) => o.id)).toEqual(['a', 'b', 'c']);
		expect(groups[1]).toMatchObject({ id: 'order:solo', batchId: null, boxes: 1 });
		expect(input.map((o) => o.id)).toEqual(['a', 'solo', 'b', 'c']);
	});
	it('sorts batches as whole rows by earliest deadline or total pay', () => {
		const input = [
			order('solo', { reward: 60, deadlineTick: 30 }),
			order('late-drop', { batchId: 'b', reward: 40, deadlineTick: 50 }),
			order('early-drop', { batchId: 'b', reward: 30, deadlineTick: 10 })
		];
		expect(groupOrders(input, 'deadline').map((g) => g.id)).toEqual(['batch:b', 'order:solo']);
		expect(groupOrders(input, 'pay').map((g) => g.id)).toEqual(['batch:b', 'order:solo']);
	});
	it('sorts districts alphabetically and uses stable deadline/id ties', () => {
		const input = [order('z', { district: 'Zebra' }), order('b', { district: 'Alpha' }), order('a', { district: 'Alpha' })];
		expect(groupOrders(input, 'district').map((g) => g.id)).toEqual(['order:a', 'order:b', 'order:z']);
		expect(groupOrders([], 'pay')).toEqual([]);
	});
});

describe('live order counts by state', () => {
	it('buckets only the three live states and ignores history', () => {
		const input = [
			order('p1'),
			order('p2', { state: 'PENDING' }),
			order('a1', { state: 'ASSIGNED' }),
			order('c1', { state: 'PICKED_UP' }),
			order('c2', { state: 'PICKED_UP' }),
			order('d1', { state: 'DONE' }),
			order('e1', { state: 'EXPIRED' }),
			order('x1', { state: 'DECLINED' }),
			order('s1', { state: 'SPOILED' })
		];
		expect(countOpenOrders(input)).toEqual({ pending: 2, assigned: 1, carrying: 2, total: 5 });
	});
	it('counts nothing before the first order is raised', () => {
		expect(countOpenOrders([])).toEqual({ pending: 0, assigned: 0, carrying: 0, total: 0 });
	});
});
