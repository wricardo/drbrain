import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import Map from './Map.svelte';
import type { CarView, CityView, OrderView, Snapshot } from './api';

afterEach(cleanup);

it('shows carrying before assigned on a shared tile and clears the marker when neither applies', async () => {
	const city = { width: 2, height: 2, rows: ['1.', '..'], kitchens: [], customers: [], hiddenTiles: 0 } as unknown as CityView;
	const empty = { id: 'one', name: 'One', className: 'van', x: 0, y: 0, state: 'IDLE', cargo: [], cargoOrders: [] } as unknown as CarView;
	const loaded = { id: 'two', name: 'Two', className: 'van', x: 0, y: 0, state: 'CHARGING', cargo: ['order'] } as unknown as CarView;
	const assignedCarIds = new Set(['one']);
	const { rerender } = render(Map, { city, cars: [empty, loaded], orders: [], assignedCarIds, selectedCarId: null });

	const marker = screen.getAllByRole('button', { name: '2 cars at 0,0, One (assigned to an order), Two (carrying an order)' }).find((button) => button.tabIndex === 0)!;
	expect(marker.querySelector('.bg-amber-300')).not.toBeNull();
	await rerender({ city, cars: [empty, { ...loaded, cargo: [], cargoOrders: [] }], orders: [], assignedCarIds, selectedCarId: null });
	const assignedMarker = screen.getAllByRole('button', { name: '2 cars at 0,0, One (assigned to an order), Two' }).find((button) => button.tabIndex === 0)!;
	expect(assignedMarker.querySelector('.bg-sky-300')).not.toBeNull();
	await rerender({ city, cars: [empty, { ...loaded, cargo: [], cargoOrders: [] }], orders: [], assignedCarIds: new Set(), selectedCarId: null });
	const emptyMarker = screen.getAllByRole('button', { name: '2 cars at 0,0, One, Two' }).find((button) => button.tabIndex === 0)!;
	expect(emptyMarker.querySelector('.bg-amber-300, .bg-sky-300')).toBeNull();
});

it('marks both endpoints of active orders and clears them after completion', async () => {
	const city = {
		width: 3, height: 3, rows: ['KH?', '1..', '...'], hiddenTiles: 1,
		kitchens: [{ id: 'k', x: 0, y: 0 }, { id: 'hidden', x: 2, y: 0 }, { id: 'covered', x: 0, y: 1 }],
		customers: [{ id: 'c', x: 1, y: 0 }]
	} as unknown as CityView;
	const car = { id: 'one', name: 'One', className: 'van', x: 0, y: 1, state: 'IDLE', cargo: [], cargoOrders: [] } as unknown as CarView;
	const assigned = { id: 'a', state: 'ASSIGNED', kitchen: { id: 'k' }, customer: { id: 'c' } } as OrderView;
	const picked = { ...assigned, id: 'b', state: 'PICKED_UP' } as OrderView;
	const hidden = { ...assigned, id: 'h', kitchen: { id: 'hidden' } } as OrderView;
	const covered = { ...assigned, id: 'v', kitchen: { id: 'covered' } } as OrderView;
	const props = { city, cars: [car], assignedCarIds: new Set<string>(), selectedCarId: null };
	const { rerender } = render(Map, { ...props, orders: [assigned, picked, hidden, covered] });

	expect(screen.getByLabelText('Kitchen — pickup at 0,0, order picked up')).toBeTruthy();
	expect(screen.getByLabelText('Customer — waiting for a delivery at 1,0, order picked up')).toBeTruthy();
	expect(screen.getByLabelText('Unexplored — impassable at 2,0')).toBeTruthy();
	expect(screen.getByRole('button', { name: '1 car at 0,1, One; location: assigned, awaiting pickup' })).toBeTruthy();

	await rerender({ ...props, orders: [assigned, { ...picked, state: 'DONE' }, hidden] });
	expect(screen.getByLabelText('Kitchen — pickup at 0,0, assigned, awaiting pickup')).toBeTruthy();
	expect(screen.getByLabelText('Customer — waiting for a delivery at 1,0, assigned, awaiting pickup')).toBeTruthy();

	await rerender({ ...props, orders: [{ ...assigned, state: 'EXPIRED' }, { ...picked, state: 'DONE' }] });
	expect(screen.getByLabelText('Kitchen — pickup at 0,0')).toBeTruthy();
	expect(screen.getByLabelText('Customer — waiting for a delivery at 1,0')).toBeTruthy();
	await rerender({ ...props, orders: [{ ...picked, state: 'SPOILED' }] });
	expect(screen.getByLabelText('Kitchen — pickup at 0,0')).toBeTruthy();
	expect(screen.getByLabelText('Customer — waiting for a delivery at 1,0')).toBeTruthy();
});

it('shows assigned fleet numbers until pickup at kitchens and delivery at customers', async () => {
	const city = {
		width: 3, height: 3, rows: ['KH.', '...', '...'], hiddenTiles: 0,
		kitchens: [{ id: 'k', x: 0, y: 0 }], customers: [{ id: 'c', x: 1, y: 0 }]
	} as unknown as CityView;
	const cars = [
		{ id: 'one', name: 'One', className: 'van', x: 0, y: 1, state: 'IDLE', cargo: [], cargoOrders: [] },
		{ id: 'two', name: 'Two', className: 'van', x: 1, y: 1, state: 'IDLE', cargo: [], cargoOrders: [] }
	] as unknown as CarView[];
	const one = { id: 'a', state: 'ASSIGNED', assignedCar: 'one', kitchen: { id: 'k' }, customer: { id: 'c' } } as OrderView;
	const two = { ...one, id: 'b', assignedCar: 'two' } as OrderView;
	const props = { city, cars, assignedCarIds: new Set(['one', 'two']), selectedCarId: null };
	const { rerender } = render(Map, { ...props, orders: [two, one] });
	expect(screen.getByLabelText('Kitchen — pickup at 0,0, assigned, awaiting pickup, fleet 1, 2')).toBeTruthy();
	expect(screen.getByLabelText('Customer — waiting for a delivery at 1,0, assigned, awaiting pickup, fleet 1, 2')).toBeTruthy();
	expect(screen.getAllByText('1,2')).toHaveLength(2);

	await rerender({ ...props, orders: [{ ...one, state: 'PICKED_UP' }, two] });
	expect(screen.getByLabelText('Kitchen — pickup at 0,0, order picked up, fleet 2')).toBeTruthy();
	expect(screen.getByLabelText('Customer — waiting for a delivery at 1,0, order picked up, fleet 1, 2')).toBeTruthy();

	await rerender({ ...props, orders: [{ ...one, state: 'DONE' }, { ...two, state: 'PICKED_UP' }] });
	expect(screen.getByLabelText('Kitchen — pickup at 0,0, order picked up')).toBeTruthy();
	expect(screen.getByLabelText('Customer — waiting for a delivery at 1,0, order picked up, fleet 2')).toBeTruthy();

	await rerender({ ...props, orders: [{ ...one, state: 'DONE' }, { ...two, state: 'DONE' }] });
	expect(screen.getByLabelText('Kitchen — pickup at 0,0')).toBeTruthy();
	expect(screen.getByLabelText('Customer — waiting for a delivery at 1,0')).toBeTruthy();
});

it('marks unassigned customers red, even when another order is in transit', async () => {
	const city = {
		width: 3, height: 3, rows: ['KH?', '1..', '...'], hiddenTiles: 1,
		kitchens: [{ id: 'k', x: 0, y: 0 }],
		customers: [{ id: 'c', x: 1, y: 0 }, { id: 'hidden', x: 2, y: 0 }, { id: 'covered', x: 0, y: 1 }]
	} as unknown as CityView;
	const car = { id: 'one', name: 'One', className: 'van', x: 0, y: 1, state: 'IDLE', cargo: [], cargoOrders: [] } as unknown as CarView;
	const pending = { id: 'a', state: 'PENDING', assignedCar: null, kitchen: { id: 'k' }, customer: { id: 'c' } } as OrderView;
	const hidden = { ...pending, id: 'h', customer: { id: 'hidden' } };
	const covered = { ...pending, id: 'v', customer: { id: 'covered' } };
	const props = { city, cars: [car], assignedCarIds: new Set<string>(), selectedCarId: null };
	const { container, rerender } = render(Map, { ...props, orders: [pending, hidden, covered] });
	const dots = () => container.querySelectorAll('div[aria-hidden="true"].z-30 > span.bg-red-500');
	expect(screen.getByLabelText('Customer — waiting for a delivery at 1,0, unassigned order')).toBeTruthy();
	expect(screen.getByLabelText('Kitchen — pickup at 0,0')).toBeTruthy();
	expect(screen.getByLabelText('Unexplored — impassable at 2,0')).toBeTruthy();
	expect(screen.getByRole('button', { name: '1 car at 0,1, One; location: unassigned order' })).toBeTruthy();
	expect(dots()).toHaveLength(2);

	const picked = { ...pending, id: 'b', state: 'PICKED_UP', assignedCar: 'one' } as OrderView;
	await rerender({ ...props, orders: [picked, pending] });
	expect(screen.getByLabelText('Customer — waiting for a delivery at 1,0, order picked up, unassigned order, fleet 1')).toBeTruthy();
	expect(dots()).toHaveLength(1);

	await rerender({ ...props, orders: [{ ...pending, state: 'ASSIGNED', assignedCar: 'one' }] });
	expect(screen.getByLabelText('Customer — waiting for a delivery at 1,0, assigned, awaiting pickup, fleet 1')).toBeTruthy();
	expect(dots()).toHaveLength(0);
});

const relationship = (id: string, x: number, satisfaction: number, churned = false): Snapshot['customers'][number] => ({
	id, name: id, x, y: 0, chargeSlots: 0, queueLength: null, slots: null, satisfaction, churned, churnedUntil: churned ? 150 : null, district: null
});
const triageCustomers = [
	relationship('Good', 0, 60),
	relationship('Middle', 1, 30),
	relationship('Bad', 2, 29),
	relationship('Gone', 3, 10, true),
	relationship('Hidden', 4, 10, true)
];
const triageCity = { width: 5, height: 1, rows: ['hhhh?'], kitchens: [], customers: [], hiddenTiles: 1 } as unknown as CityView;
const triageProps = {
	city: triageCity, cars: [], orders: [], assignedCarIds: new Set<string>(), selectedCarId: null,
	customers: triageCustomers, tick: 100, winBackPrice: 75, money: 100
};

it('renders satisfaction rings on idle houses, keeps churn dashed and never leaks hidden customers', () => {
	const { container } = render(Map, triageProps);
	expect(container.querySelector('[data-satisfaction="green"]')).toHaveClass('border-emerald-700');
	expect(container.querySelector('[data-satisfaction="amber"]')).toHaveClass('border-amber-600');
	expect(container.querySelector('[data-satisfaction="red"]')).toHaveClass('border-red-700');
	expect(screen.getByLabelText(/Good — satisfaction 60\/100/)).toBeTruthy();
	const churned = screen.getByRole('button', { name: 'Win back Gone — churned, returns in 50 ticks' });
	expect(churned).toHaveClass('border-dashed', 'border-slate-500');
	expect(churned).toHaveAttribute('title', 'Gone — churned, returns in 50 ticks');
	expect(screen.queryByRole('button', { name: /Win back Hidden/ })).toBeNull();
});

it('offers the authored price on a churned home and submits only after the purchase click', async () => {
	const onWinBack = vi.fn();
	render(Map, { ...triageProps, onWinBack });
	await fireEvent.click(screen.getByRole('button', { name: /^Win back Gone/ }));
	expect(screen.getByRole('dialog', { name: 'Win back Gone?' })).toBeTruthy();
	expect(onWinBack).not.toHaveBeenCalled();
	await fireEvent.click(screen.getByRole('button', { name: 'Win back ($75)' }));
	expect(onWinBack).toHaveBeenCalledExactlyOnceWith('Gone');
	await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

it('updates the return countdown from live ticks and closes an offer when the customer returns', async () => {
	const props = { ...triageProps, onWinBack: vi.fn() };
	const { rerender } = render(Map, props);
	await fireEvent.click(screen.getByRole('button', { name: /^Win back Gone/ }));
	await rerender({ ...props, tick: 120 });
	expect(screen.getByText('Gone — churned, returns in 30 ticks.')).toBeTruthy();
	await rerender({ ...props, customers: triageCustomers.map((customer) => ({ ...customer, churned: false, churnedUntil: null })) });
	expect(screen.queryByRole('dialog')).toBeNull();
});

it('keeps the price unknown while loading or unavailable, and blocks unaffordable purchases', async () => {
	const onWinBack = vi.fn();
	const props = { ...triageProps, onWinBack };
	const { rerender } = render(Map, { ...props, winBackPrice: null, winBackPriceLoading: true });
	await fireEvent.click(screen.getByRole('button', { name: /^Win back Gone/ }));
	expect(screen.getByRole('status')).toHaveTextContent('Loading win-back price');
	expect(screen.getByRole('button', { name: 'Win back' })).toBeDisabled();
	expect(screen.queryByRole('button', { name: /Win back \(\$/ })).toBeNull();
	await rerender({ ...props, winBackPrice: null, winBackPriceLoading: false, winBackPriceError: 'Could not load price.' });
	expect(screen.getByRole('status')).toHaveTextContent('Could not load price.');
	expect(screen.getByRole('button', { name: 'Win back' })).toBeDisabled();
	await rerender({ ...props, money: 74 });
	expect(screen.getByText('Not enough cash to win this customer back.')).toBeTruthy();
	expect(screen.getByRole('button', { name: 'Win back ($75)' })).toBeDisabled();
	expect(onWinBack).not.toHaveBeenCalled();
});

it('supports closing without payment, read-only viewers and disabled actions', async () => {
	const { rerender } = render(Map, triageProps);
	await fireEvent.click(screen.getByRole('button', { name: /^Win back Gone/ }));
	expect(screen.getByText('This city is read-only.')).toBeTruthy();
	expect(screen.queryByRole('button', { name: 'Win back ($75)' })).toBeNull();
	await fireEvent.click(screen.getByRole('button', { name: 'Not now' }));
	expect(screen.queryByRole('dialog')).toBeNull();
	const onWinBack = vi.fn();
	await rerender({ ...triageProps, onWinBack, disabled: true });
	await fireEvent.click(screen.getByRole('button', { name: /^Win back Gone/ }));
	expect(screen.getByRole('button', { name: 'Win back ($75)' })).toBeDisabled();
	expect(onWinBack).not.toHaveBeenCalled();
});

it('prevents duplicate win-back requests and keeps a failed purchase recoverable', async () => {
	const { promise, reject } = Promise.withResolvers<void>();
	const onWinBack = vi.fn(() => promise);
	render(Map, { ...triageProps, onWinBack });
	await fireEvent.click(screen.getByRole('button', { name: /^Win back Gone/ }));
	await fireEvent.click(screen.getByRole('button', { name: 'Win back ($75)' }));
	expect(screen.getByRole('button', { name: 'Winning back…' })).toBeDisabled();
	expect(onWinBack).toHaveBeenCalledTimes(1);
	reject(new Error('Insufficient funds'));
	await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Insufficient funds'));
	expect(screen.getByRole('button', { name: 'Win back ($75)' })).not.toBeDisabled();
});

it('renders revealed lanes with a distinct icon, accessible description and conditional legend', async () => {
	const city = { width: 2, height: 1, rows: ['L.'], kitchens: [], customers: [], hiddenTiles: 0 } as unknown as CityView;
	const props = { city, cars: [], orders: [], assignedCarIds: new Set<string>(), selectedCarId: null };
	const { rerender } = render(Map, props);
	expect(screen.getByLabelText('Bike lane — requires a vehicle with lane access at 0,0')).toBeTruthy();
	expect(screen.getByText('bike lane · lane-access vehicles only')).toBeTruthy();
	await rerender({ ...props, city: { ...city, rows: ['..'] } });
	expect(screen.queryByText('bike lane · lane-access vehicles only')).toBeNull();
});

it('shows kitchen queue and slot indicators and updates them without leaking hidden kitchens', async () => {
	const city = {
		width: 2, height: 1, rows: ['K?'], customers: [], hiddenTiles: 1,
		kitchens: [{ id: 'k', name: 'Cafe', x: 0, y: 0, queueLength: 3, slots: 2 }, { id: 'hidden', name: 'Hidden', x: 1, y: 0, queueLength: 8, slots: 4 }]
	} as unknown as CityView;
	const props = { city, cars: [], orders: [], assignedCarIds: new Set<string>(), selectedCarId: null };
	const { rerender } = render(Map, props);
	expect(screen.getByRole('img', { name: 'Cafe: 3 preparing / 2 slots' })).toBeTruthy();
	expect(screen.getByText('Cafe: 3 preparing / 2 slots')).toBeTruthy();
	expect(screen.queryByText(/Hidden: 8 preparing/)).toBeNull();
	await rerender({ ...props, city: { ...city, kitchens: [{ ...city.kitchens[0], queueLength: 0 }] } });
	expect(screen.getByRole('img', { name: 'Cafe: 0 preparing / 2 slots' })).toBeTruthy();
});
