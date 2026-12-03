import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import OrdersPanel from './OrdersPanel.svelte';
import { api, type CarView, type OrderView, type Snapshot } from './api';

beforeEach(() => localStorage.clear());
afterEach(() => { cleanup(); vi.restoreAllMocks(); });

const order = {
	id: 'o1',
	item: 'pizza',
	itemName: 'Pizza',
	quantity: 19,
	kind: 'STANDARD',
	kitchen: { id: 'k1', name: 'Kitchen', x: 0, y: 0, chargeSlots: 0, queueLength: null, slots: null, satisfaction: null, churned: false, churnedUntil: null, district: null },
	customer: { id: 'c1', name: 'Customer', x: 1, y: 1, chargeSlots: 0, queueLength: null, slots: null, satisfaction: null, churned: false, churnedUntil: null, district: null },
	state: 'PENDING',
	assignedCar: null,
	createdTick: 0,
	readyTick: 0,
	spoilTick: null,
	batchId: null,
	declinedTick: 0,
	deadlineTick: 100,
	ticksLeft: 40,
	reward: 400,
	paid: 0,
	late: false,
	district: 'Harbour',
	payMultiplier: 0.82,
} as unknown as OrderView;

describe('OrdersPanel vehicle fit', () => {
	it('blocks an order that does not fit the selected car and explains why', async () => {
		const onAssign = vi.fn();
		render(OrdersPanel, {
			orders: [order],
			selectedCarId: 'car_1',
			selectedCarCapacity: 4,
			onAssign
		});
		const button = screen.getByRole('button', { name: /Needs a 19-box vehicle/ });
		expect((button as HTMLButtonElement).disabled).toBe(true);
		expect(screen.getByText(/selected car holds 4 boxes/)).toBeTruthy();
		await fireEvent.click(button);
		expect(onAssign).not.toHaveBeenCalled();
	});

	it('offers Assign when the selected vehicle has room', () => {
		render(OrdersPanel, {
			orders: [order],
			selectedCarId: 'car_2',
			selectedCarCapacity: 24,
			onAssign: vi.fn()
		});
		expect((screen.getByRole('button', { name: 'Assign' }) as HTMLButtonElement).disabled).toBe(false);
	});
});

it('keeps declined orders in history without offering assignment or calling them expired', () => {
	render(OrdersPanel, {
		orders: [{ ...order, state: 'DECLINED', declinedTick: 5 }],
		selectedCarId: 'car_1',
		selectedCarCapacity: 40,
		onAssign: vi.fn()
	});
	expect(screen.getByText(/No open orders/)).toBeTruthy();
	expect(screen.getByText('DECLINED')).toBeTruthy();
	expect(screen.queryByText('EXPIRED')).toBeNull();
	expect(screen.queryByRole('button', { name: 'Assign' })).toBeNull();
});

describe('order triage interactions', () => {
	it('declines a pending order through the mutation callback without confirmation', async () => {
		const mutation = vi.spyOn(api, 'declineOrder').mockResolvedValue({} as Snapshot);
		render(OrdersPanel, {
			orders: [order],
			selectedCarId: null,
			onDecline: async (id) => { await api.declineOrder('session-1', id); }
		});
		expect(screen.getByText('Harbour · pays 82%')).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Decline' }));
		expect(mutation).toHaveBeenCalledExactlyOnceWith('session-1', 'o1');
		expect(screen.queryByRole('dialog')).toBeNull();
	});

	it('requires confirmation for assigned orders and supports cancelling', async () => {
		const onDecline = vi.fn();
		render(OrdersPanel, { orders: [{ ...order, state: 'ASSIGNED', assignedCar: 'car_1' }], selectedCarId: 'car_1', onDecline });
		await fireEvent.click(screen.getByRole('button', { name: 'Decline' }));
		expect(screen.getByRole('dialog', { name: 'Decline assigned order?' })).toBeTruthy();
		expect(onDecline).not.toHaveBeenCalled();
		await fireEvent.click(screen.getByRole('button', { name: 'Keep order' }));
		expect(screen.queryByRole('dialog')).toBeNull();
		expect(onDecline).not.toHaveBeenCalled();
		await fireEvent.click(screen.getByRole('button', { name: 'Decline' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Decline order' }));
		expect(onDecline).toHaveBeenCalledExactlyOnceWith('o1');
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
	});

	it('uses x only for the selected order and ignores typing, modifiers and repeated keys', async () => {
		const onDecline = vi.fn();
		const selected = { ...order, id: 'selected' };
		const props = { orders: [order, selected], selectedCarId: null, selectedOrderId: 'selected', onDecline };
		const { container, rerender } = render(OrdersPanel, props);
		const input = document.createElement('input');
		container.append(input);
		await fireEvent.keyDown(input, { key: 'x' });
		await fireEvent.keyDown(window, { key: 'x', ctrlKey: true });
		await fireEvent.keyDown(window, { key: 'x', repeat: true });
		expect(onDecline).not.toHaveBeenCalled();
		await fireEvent.keyDown(window, { key: 'x' });
		expect(onDecline).toHaveBeenCalledExactlyOnceWith('selected');
		await rerender({ ...props, orders: [order, { ...selected, state: 'PICKED_UP' }] });
		await fireEvent.keyDown(window, { key: 'x' });
		expect(onDecline).toHaveBeenCalledTimes(1);
	});

	it('opens the same assigned confirmation from x without declining on a second x', async () => {
		const onDecline = vi.fn();
		render(OrdersPanel, { orders: [{ ...order, state: 'ASSIGNED' }], selectedCarId: null, selectedOrderId: 'o1', onDecline });
		await fireEvent.keyDown(window, { key: 'x' });
		expect(screen.getByRole('dialog')).toBeTruthy();
		await fireEvent.keyDown(window, { key: 'x' });
		expect(onDecline).not.toHaveBeenCalled();
	});

	it('blocks duplicate submissions and surfaces a recoverable decline error', async () => {
		const { promise, reject } = Promise.withResolvers<void>();
		const onDecline = vi.fn(() => promise);
		render(OrdersPanel, { orders: [order], selectedCarId: null, selectedOrderId: 'o1', onDecline });
		await fireEvent.click(screen.getByRole('button', { name: 'Decline' }));
		expect(screen.getByRole('button', { name: 'Decline' })).toBeDisabled();
		await fireEvent.keyDown(window, { key: 'x' });
		expect(onDecline).toHaveBeenCalledTimes(1);
		reject(new Error('locked: decline'));
		await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('locked: decline'));
		expect(screen.getByRole('button', { name: 'Decline' })).not.toBeDisabled();
	});

	it('closes a stale confirmation when a live frame finishes the order', async () => {
		const onDecline = vi.fn();
		const props = { orders: [{ ...order, state: 'ASSIGNED' as const }], selectedCarId: null, selectedOrderId: 'o1', onDecline };
		const { rerender } = render(OrdersPanel, props);
		await fireEvent.click(screen.getByRole('button', { name: 'Decline' }));
		await rerender({ ...props, orders: [{ ...order, state: 'DECLINED' }] });
		expect(screen.queryByRole('dialog')).toBeNull();
		await fireEvent.keyDown(window, { key: 'x' });
		expect(onDecline).not.toHaveBeenCalled();
	});

	it('offers no decline for carried orders, spectators or disabled sessions', async () => {
		const onDecline = vi.fn();
		const props = { orders: [order], selectedCarId: null, selectedOrderId: 'o1' };
		const { rerender } = render(OrdersPanel, props);
		await fireEvent.keyDown(window, { key: 'x' });
		expect(screen.queryByRole('button', { name: 'Decline' })).toBeNull();
		await rerender({ ...props, orders: [{ ...order, state: 'PICKED_UP' }], onDecline });
		expect(screen.queryByRole('button', { name: 'Decline' })).toBeNull();
		await rerender({ ...props, onDecline, disabled: true });
		expect(screen.getByRole('button', { name: 'Decline' })).toBeDisabled();
		await fireEvent.keyDown(window, { key: 'x' });
		expect(onDecline).not.toHaveBeenCalled();
	});
});

describe('specialized order presentation', () => {
	it('keeps spoiled orders terminal with a distinct outcome', () => {
		render(OrdersPanel, { orders: [{ ...order, kind: 'COLD', state: 'SPOILED', spoilTick: 25 }], selectedCarId: 'car', onAssign: vi.fn(), onDecline: vi.fn() });
		expect(screen.getByText('SPOILED')).toBeTruthy();
		expect(screen.getByText('1 completed')).toBeTruthy();
		expect(screen.getByText(/No open orders/)).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Assign' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Decline' })).toBeNull();
	});

	it('updates cold safe time through the inclusive last safe tick', async () => {
		const props = { orders: [{ ...order, kind: 'COLD' as const, state: 'PICKED_UP' as const, spoilTick: 25 }], selectedCarId: 'car' };
		const { rerender } = render(OrdersPanel, { ...props, tick: 20 });
		expect(screen.getByText(/Cold safe time: 5 ticks remaining/)).toBeTruthy();
		expect(screen.getByText(/no other cargo or new assignments/)).toBeTruthy();
		await rerender({ ...props, tick: 25 });
		expect(screen.getByText(/Cold safe time: 0 ticks remaining · deliver by tick 25 inclusive/)).toBeTruthy();
	});

	it('shows scheduled pickup waiting without disabling advance assignment', async () => {
		const props = { orders: [{ ...order, kind: 'SCHEDULED' as const, readyTick: 60 }], selectedCarId: 'car', selectedCarCapacity: 24, onAssign: vi.fn() };
		const { rerender } = render(OrdersPanel, { ...props, tick: 40 });
		expect(screen.getByText(/Pickup in 20 ticks · ready at tick 60/)).toBeTruthy();
		expect((screen.getByRole('button', { name: 'Assign' }) as HTMLButtonElement).disabled).toBe(false);
		await rerender({ ...props, tick: 60 });
		expect(screen.queryByText(/Pickup in/)).toBeNull();
	});

	it('groups batch members, checks summed boxes and assigns atomically through one member', async () => {
		const onAssign = vi.fn();
		const orders: OrderView[] = [
			{ ...order, id: 'first', kind: 'BATCH', batchId: 'b1', quantity: 6 },
			{ ...order, id: 'second', kind: 'BATCH', batchId: 'b1', quantity: 7 }
		];
		const props = { orders, batches: [{ id: 'b1', members: ['first', 'second'], delivered: 0, onTime: 0, bonus: 240 }], selectedCarId: 'car', onAssign };
		const { rerender } = render(OrdersPanel, { ...props, selectedCarCapacity: 12 });
		expect(screen.getByText('Batch b1 · 2 drops')).toBeTruthy();
		expect(screen.getByText('0/2 delivered · 0/2 on time')).toBeTruthy();
		expect(screen.getByText('On-time bonus: $240')).toBeTruthy();
		expect(screen.getByText(/Unassign or decline affects every member not yet picked up/)).toBeTruthy();
		for (const button of screen.getAllByRole('button', { name: 'Needs a 13-box vehicle' })) expect((button as HTMLButtonElement).disabled).toBe(true);
		await rerender({ ...props, selectedCarCapacity: 13 });
		await fireEvent.click(screen.getAllByRole('button', { name: 'Assign batch' })[0]);
		expect(onAssign).toHaveBeenCalledExactlyOnceWith('first', 'car');
	});
});

describe('stranded cars', () => {
	// Kitchen (K) with the customer (H) across a short road, so the client can
	// price a route to each car.
	const city = { width: 6, height: 5, rows: ['WWWWWW', 'WKRHRW', 'WRRRRW', 'WRRRRW', 'WWWWWW'] };
	const stranded = {
		id: 'car_1', name: 'Car 1', x: 1, y: 1, battery: 0, stepCost: 1,
		capacity: 24, load: 0, cargo: [], state: 'STRANDED'
	} as unknown as CarView;
	const healthy = {
		id: 'car_2', name: 'Car 2', x: 2, y: 2, battery: 18, stepCost: 1,
		capacity: 24, load: 0, cargo: [], state: 'IDLE'
	} as unknown as CarView;

	it('disables a stranded candidate and says why', async () => {
		const onAssign = vi.fn();
		render(OrdersPanel, { orders: [order], cars: [stranded, healthy], city, tick: 0, selectedCarId: 'car_2', onAssign });
		const stuck = screen.getByTitle('Car 1 is stranded; tow it to a depot before assigning work');
		expect((stuck as HTMLButtonElement).disabled).toBe(true);
		expect(screen.getByText(/stranded · tow it to a depot first/)).toBeTruthy();
		await fireEvent.click(stuck);
		expect(onAssign).not.toHaveBeenCalled();
		expect((screen.getByTitle('Assign Pizza to Car 2') as HTMLButtonElement).disabled).toBe(false);
	});

	it('blocks the selected-car fallback when that car is stranded', async () => {
		const onAssign = vi.fn();
		render(OrdersPanel, { orders: [order], cars: [stranded], selectedCarId: 'car_1', selectedCarCapacity: 24, onAssign });
		const button = screen.getByRole('button', { name: 'Car is stranded' });
		expect((button as HTMLButtonElement).disabled).toBe(true);
		expect(screen.getByText(/Tow it to a depot first/)).toBeTruthy();
		await fireEvent.click(button);
		expect(onAssign).not.toHaveBeenCalled();
	});
});

it('filters by observed kind and sorts visible orders by deadline, pay and district', async () => {
	render(OrdersPanel, {
		orders: [
			{ ...order, id: 'cold', itemName: 'Medicine', kind: 'COLD', reward: 60, deadlineTick: 30, district: 'Zulu' },
			{ ...order, id: 'scheduled', itemName: 'Lunch', kind: 'SCHEDULED', reward: 80, deadlineTick: 50, district: 'Alpha' }
		],
		selectedCarId: null
	});
	const before = (a: string, b: string) => Boolean(screen.getByText(a).compareDocumentPosition(screen.getByText(b)) & Node.DOCUMENT_POSITION_FOLLOWING);
	expect(before('Medicine', 'Lunch')).toBe(true);
	await fireEvent.change(screen.getByRole('combobox', { name: 'Sort orders' }), { target: { value: 'pay' } });
	expect(before('Lunch', 'Medicine')).toBe(true);
	await fireEvent.change(screen.getByRole('combobox', { name: 'Sort orders' }), { target: { value: 'district' } });
	expect(before('Lunch', 'Medicine')).toBe(true);
	await fireEvent.click(screen.getByRole('button', { name: 'cold' }));
	expect(screen.getByText('Medicine')).toBeTruthy();
	expect(screen.queryByText('Lunch')).toBeNull();
	expect(screen.getByRole('button', { name: 'cold' })).toHaveAttribute('aria-pressed', 'true');
	await fireEvent.click(screen.getByRole('button', { name: 'All kinds' }));
	expect(screen.getByText('Lunch')).toBeTruthy();
});

it('offers a single expandable batch summary and explains atomic decline', async () => {
	const onDecline = vi.fn();
	const orders: OrderView[] = [
		{ ...order, id: 'a', kind: 'BATCH', batchId: 'batch', state: 'ASSIGNED', quantity: 2 },
		{ ...order, id: 'b', kind: 'BATCH', batchId: 'batch', state: 'ASSIGNED', quantity: 2 }
	];
	render(OrdersPanel, { orders, selectedCarId: 'car', batches: [{ id: 'batch', members: ['a', 'b'], delivered: 0, onTime: 0, bonus: 24 }], onDecline });
	const summary = screen.getByText('Batch batch · 2 drops').closest('summary')!;
	expect(summary.closest('details')).toHaveAttribute('open');
	expect(summary).toHaveTextContent('On-time bonus: $24');
	await fireEvent.click(screen.getAllByRole('button', { name: 'Decline batch' })[0]);
	expect(screen.getByText(/This declines every member of batch batch/)).toBeTruthy();
	await fireEvent.click(screen.getByRole('button', { name: 'Decline order' }));
	expect(onDecline).toHaveBeenCalledExactlyOnceWith('a');
});
