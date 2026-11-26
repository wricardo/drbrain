import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import TransferCargo from './TransferCargo.svelte';
import type { CarView, CityView, OrderView } from './api';

afterEach(cleanup);
const car = { id: 'source', name: 'Truck', x: 1, y: 1, cargo: ['cold', 'pending'], freeBoxes: 8 } as CarView;
const target = { id: 'target', name: 'Scooter', x: 1, y: 1, cargo: [], freeBoxes: 4 } as unknown as CarView;
const order = { id: 'cold', state: 'PICKED_UP', assignedCar: 'source', kind: 'COLD', quantity: 3, itemName: 'Ice cream', customerName: 'Harbour', spoilTick: 80 } as OrderView;
const depots = [{ id: 'depot', x: 1, y: 1 }] as CityView['depots'];
const props = { car, cars: [car, target], orders: [order, { ...order, id: 'pending', state: 'ASSIGNED' as const }], depots };

it('offers only picked-up cargo and another car parked at the same depot', () => {
	render(TransferCargo, { ...props, cars: [...props.cars, { ...target, id: 'away', name: 'Away', x: 2 }], onTransfer: vi.fn() });
	expect(screen.getAllByRole('option')).toHaveLength(2);
	expect(screen.getByRole('option', { name: 'Scooter · 4 free boxes' })).toBeTruthy();
	expect(screen.queryByRole('option', { name: /Away/ })).toBeNull();
	expect(screen.getByText(/Spoils after t80/)).toBeTruthy();
});

it('does not offer handoffs when cars share a road or are at different depots', async () => {
	const onTransfer = vi.fn();
	const view = render(TransferCargo, { ...props, depots: [], onTransfer });
	expect(screen.queryByRole('button', { name: 'Transfer cargo' })).toBeNull();
	await view.rerender({ ...props, cars: [car, { ...target, x: 2 }], onTransfer });
	expect(screen.queryByRole('button', { name: 'Transfer cargo' })).toBeNull();
	expect(screen.getByText(/park a second vehicle at the same depot/)).toBeTruthy();
});

it('surfaces backend reserved-space or cold-chain rejection and retains cargo for correction', async () => {
	const onTransfer = vi.fn().mockRejectedValue(new Error('Scooter already has an assigned order; cold cargo needs an empty vehicle'));
	render(TransferCargo, { ...props, onTransfer });
	await fireEvent.click(screen.getByRole('button', { name: 'Transfer cargo' }));
	expect(onTransfer).toHaveBeenCalledExactlyOnceWith('cold', 'target');
	expect((await screen.findByRole('alert')).textContent).toContain('cold cargo needs an empty vehicle');
	expect(screen.getByRole('combobox', { name: 'Picked-up cargo' })).toBeTruthy();
	expect(screen.getByText(/Spoils after t80/)).toBeTruthy();
});

it('removes the action when a fresh snapshot says the cargo has left', async () => {
	const onTransfer = vi.fn().mockResolvedValue(undefined);
	const view = render(TransferCargo, { ...props, onTransfer });
	await fireEvent.click(screen.getByRole('button', { name: 'Transfer cargo' }));
	await view.rerender({ ...props, car: { ...car, cargo: [] }, orders: [{ ...order, assignedCar: 'target' }], onTransfer });
	expect(screen.queryByRole('button', { name: 'Transfer cargo' })).toBeNull();
});
