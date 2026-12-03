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
	mods: [], lease: null, gig: false, gigNoShow: false, overtime: false, cargoOrders: [],
	tows: 0, towCooldownTicks: 0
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

describe('FleetPanel vehicle mods', () => {
	const mods: Snapshot['vehicleModOffers'] = [
		{
			mod: 'cargo_rack',
			name: 'Cargo rack',
			description: 'Half again the hold for a battery unit per step.',
			price: 350,
			removalPrice: 100,
			classes: [],
			excludes: [],
			effects: ['+50% hold size', '+1 battery per step', 'cannot use bike lanes']
		}
	];

	it('is hidden until the city sells a modification', () => {
		render(FleetPanel, { ...props, onFitMod: vi.fn() });
		expect(screen.queryByRole('button', { name: 'Fit a mod' })).toBeNull();
	});

	// Every car row has its own workshop toggle, so tests address the first.
	function openFirstWorkshop() {
		return fireEvent.click(screen.getAllByRole('button', { name: 'Fit a mod' })[0]);
	}

	it('shows both sides of the trade before the player pays', async () => {
		render(FleetPanel, { ...props, mods, onFitMod: vi.fn() });
		await openFirstWorkshop();
		expect(screen.getByTestId('workshop')).toBeTruthy();
		// The drawback is shown, not just the benefit: it is the decision.
		expect(screen.getByText(/\+50% hold size · \+1 battery per step · cannot use bike lanes/)).toBeTruthy();
	});

	it('fits a quoted mod and reports a refusal from the server', async () => {
		const onFitMod = vi.fn();
		const onModQuote = vi
			.fn()
			.mockResolvedValueOnce({
				mod: 'cargo_rack', price: 350, valid: false, reason: 'Van 1 must be parked at a depot to be modified',
				effects: [], resaleAfter: 0, capacity: 0, maxBattery: 0, stepCost: 0
			})
			.mockResolvedValueOnce({
				mod: 'cargo_rack', price: 350, valid: true, reason: '',
				effects: [], resaleAfter: 217, capacity: 36, maxBattery: 40, stepCost: 2
			});
		render(FleetPanel, { ...props, mods, onFitMod, onModQuote });
		await openFirstWorkshop();

		await fireEvent.click(screen.getAllByRole('button', { name: 'Check fit' })[0]);
		await vi.waitFor(() => expect(screen.getByText(/must be parked at a depot/)).toBeTruthy());

		await fireEvent.click(screen.getAllByRole('button', { name: 'Check fit' })[0]);
		await vi.waitFor(() => expect(screen.getByText(/resale \$217/)).toBeTruthy());

		await fireEvent.click(screen.getAllByRole('button', { name: '$350' })[0]);
		expect(onFitMod).toHaveBeenCalledExactlyOnceWith('c1', 'cargo_rack');
	});

	it('lists fitted mods with a removal price', async () => {
		const onRemoveMod = vi.fn();
		render(FleetPanel, {
			...props,
			mods,
			onRemoveMod,
			cars: [{ ...cars[0], mods: ['cargo_rack'], capacity: 36, stepCost: 2 }]
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Mods (1)' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Remove · $100' }));
		expect(onRemoveMod).toHaveBeenCalledExactlyOnceWith('c1', 'cargo_rack');
	});
});

describe('FleetPanel fleet financing', () => {
	const leaseOffers: Snapshot['leaseOffers'] = [
		{
			className: 'van', deposit: 120, monthly: 168, termMonths: 3, exitFee: 120,
			unlocked: true, affordable: true
		}
	];
	const buyable = [{ cls: 'van', price: 600, affordable: true, unlocked: true, capacity: 24, maxBattery: 40 }];

	it('offers a lease beside the purchase, with its terms and exit fee', async () => {
		const onLease = vi.fn();
		// The buy area (and therefore the lease beside it) renders only for a
		// player who can buy, so the test supplies that handler too.
		render(FleetPanel, { ...props, buyable, leaseOffers, onLease, onBuy: vi.fn() });
		expect(screen.getByText(/or lease: \$120 down, \$168\/month, 3-month term/)).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Lease $120' }));
		expect(onLease).toHaveBeenCalledExactlyOnceWith('van');
	});

	it('shows a leased car with its monthly bill and exit fee, and returns it', async () => {
		const onEndLease = vi.fn();
		render(FleetPanel, {
			...props,
			onEndLease,
			cars: [{ ...cars[0], lease: { startTick: 0, monthly: 168, termMonths: 3, endTick: 1800, exitFee: 120 } }]
		});
		expect(screen.getByText(/Leased · \$168\/month/)).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'End lease · exit $120' }));
		expect(onEndLease).toHaveBeenCalledExactlyOnceWith('c1');
	});

	it('toggles a gig driver and explains an absent one', async () => {
		const onSetGigDriver = vi.fn();
		const gigTerms = { paySharePct: 15, noShowChancePct: 10 };
		const view = render(FleetPanel, { ...props, gigTerms, onSetGigDriver });
		await fireEvent.click(screen.getAllByRole('checkbox')[0]);
		expect(onSetGigDriver).toHaveBeenCalledExactlyOnceWith('c1', true);

		await view.rerender({
			...props,
			gigTerms,
			onSetGigDriver,
			cars: [{ ...cars[0], gig: true, gigNoShow: true }]
		});
		expect(screen.getByText(/did not turn up today/)).toBeTruthy();
	});
});

it('explains vehicle access rejections', () => {
	render(FleetPanel, { ...props, cars: [{ ...cars[0], lastReject: 'RESTRICTED' }] });
	expect(screen.getByText(/this vehicle cannot enter that lane, terrain or district during peak hours/)).toBeTruthy();
});
