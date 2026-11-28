import type { OrderView } from './api';

export type OrderSort = 'deadline' | 'pay' | 'district';
export interface OrderGroup {
	id: string;
	batchId: string | null;
	orders: OrderView[];
	boxes: number;
}

export interface OpenOrderCounts {
	/** Raised by a customer, no car yet. */
	pending: number;
	/** Car promised, boxes still at the kitchen. */
	assigned: number;
	/** Boxes on a car. */
	carrying: number;
	total: number;
}

/**
 * Counts the live orders by lifecycle state. `openOrders` is the only order list
 * a live client reads, so every row here is PENDING, ASSIGNED or PICKED_UP;
 * anything else is ignored rather than guessed into a bucket.
 */
export function countOpenOrders(orders: OrderView[]): OpenOrderCounts {
	let pending = 0;
	let assigned = 0;
	let carrying = 0;
	for (const order of orders) {
		if (order.state === 'PENDING') pending++;
		else if (order.state === 'ASSIGNED') assigned++;
		else if (order.state === 'PICKED_UP') carrying++;
	}
	return { pending, assigned, carrying, total: pending + assigned + carrying };
}

/** Tick zero is still on time; the next tick is overdue. */
export function formatCountdown(ticks: number, suffix = 'left'): string {
	if (ticks < 0) return 'overdue';
	return `${ticks} tick${ticks === 1 ? '' : 's'}${suffix ? ` ${suffix}` : ''}`;
}

/** Sorting whole groups keeps linked drops together even when their deadlines differ. */
export function groupOrders(orders: OrderView[], sort: OrderSort): OrderGroup[] {
	const groups = new Map<string, OrderGroup>();
	for (const order of orders) {
		const id = order.batchId ? `batch:${order.batchId}` : `order:${order.id}`;
		let group = groups.get(id);
		if (!group) {
			group = { id, batchId: order.batchId, orders: [], boxes: 0 };
			groups.set(id, group);
		}
		group.orders.push(order);
		if (order.state === 'PENDING' || order.state === 'ASSIGNED') group.boxes += order.quantity;
	}
	const compareOrders = (a: OrderView, b: OrderView) => {
		const difference = sort === 'pay' ? b.reward - a.reward : sort === 'district' ? a.district.localeCompare(b.district) : a.deadlineTick - b.deadlineTick;
		return difference || a.deadlineTick - b.deadlineTick || a.id.localeCompare(b.id);
	};
	const result = [...groups.values()];
	for (const group of result) group.orders.sort(compareOrders);
	return result.sort((a, b) => {
		if (sort === 'pay') {
			const pay = b.orders.reduce((sum, order) => sum + order.reward, 0) - a.orders.reduce((sum, order) => sum + order.reward, 0);
			if (pay) return pay;
		}
		return compareOrders(a.orders[0], b.orders[0]);
	});
}
