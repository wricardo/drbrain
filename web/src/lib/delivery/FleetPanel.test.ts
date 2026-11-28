import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import FleetPanel from './FleetPanel.svelte';
import type { CarView, Snapshot } from './api';

beforeEach(() => localStorage.clear());
afterEach(cleanup);

const cars: CarView[] = ['c1', 'c2'].map<CarView>((id, i) => ({
	id, name: `Van ${i + 1}`, className: 'van', x: 1, y: 1,
	battery: 20, maxBattery: 40, batteryPct: 50, capacity: 24, load: 0, freeBoxes: 24,
	cargo: [], state: 'IDLE', queuedMove: null, queuedMoves: [], lastReject: null,
	chargeDue: 0, purchasePrice: 600, resaleValue: i === 0 ? 217 : 360, stepCost: 1, stops: [], autoRun: false,
	cargoOrders: []
}));
const economy: NonNullable<Snapshot['economy']> = {
	dailyCostEstimate: 12, monthlyCostEstimate: 145, runwayMonths: 2.4, nextBillingTick: 120,
	wagePerDay: 8, maintenancePerDay: 4, rentPerMonth: 1, automationPerDay: 0, daysPerMonth: 12,
	carCosts: [{ carId: 'c1', name: 'Van 1', wagePerDay: 8, maintenancePerDay: 4, odometer: 900, saleValue: 217 }]
};
const props = { cars, selectedCarId: 'c1', assignedCarIds: new Set<string>() };

describe('FleetPanel operating costs', () => {
	it('shows current estimates, billing and cash runway and updates with a snapshot', async () => {
		const view = render(FleetPanel, { ...props, economy });
		expect(screen.getByText('Estimated operations: $12/day · $145/month')).toBeTruthy();
		expect(screen.getByText(/Cash runway: 2.4 months/)).toBeTruthy();
		expect(screen.getByText(/Billing boundary t120/)).toBeTruthy();
		expect(screen.getByText(/excludes future income and purchases/)).toBeTruthy();
		await view.rerender({ ...props, economy: { ...economy, monthlyCostEstimate: 200, runwayMonths: 1.2 } });
		expect(screen.getByText(/Cash runway: 1.2 months/)).toBeTruthy();
		expect(screen.getByText('Estimated operations: $12/day · $200/month')).toBeTruthy();
	});

	it('does not invent a runway for disabled or zero-cost economy', async () => {
		const view = render(FleetPanel, { ...props, economy: null });
		expect(screen.queryByText(/Estimated operations:/)).toBeNull();
		expect(screen.queryByText(/Cash runway:/)).toBeNull();
		await view.rerender({ ...props, economy: { ...economy, dailyCostEstimate: 0, monthlyCostEstimate: 0, runwayMonths: 0 } });
		expect(screen.getByText(/No operating costs estimated/)).toBeTruthy();
		expect(screen.queryByText(/Cash runway:/)).toBeNull();
	});

	it('confirms the actual depreciated sale quote before selling', async () => {
		const onSell = vi.fn();
		render(FleetPanel, { ...props, economy, onSell });
		await fireEvent.click(screen.getByRole('button', { name: 'Sell · +$217' }));
		expect(onSell).not.toHaveBeenCalled();
		expect(screen.getByText('Sell Van 1 for $217?')).toBeTruthy();
		expect(screen.getByText('Current sale quote; sale is final')).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Sell' }));
		expect(onSell).toHaveBeenCalledExactlyOnceWith('c1');
	});
});

it('explains vehicle access rejections', () => {
	render(FleetPanel, { ...props, cars: [{ ...cars[0], lastReject: 'RESTRICTED' }] });
	expect(screen.getByText(/this vehicle cannot enter that lane, terrain or district during peak hours/)).toBeTruthy();
});
