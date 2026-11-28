import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import AutomationPanel from './AutomationPanel.svelte';
import type { Snapshot } from './api';

function snapFixture(overrides: Partial<Snapshot> = {}): Snapshot {
	return {
		licenses: [],
		ledger: { money: 1000 },
		runOver: false,
		tiers: [],
		licenseOffers: [
			{ license: 'ROUTE_PLANNER', price: 800, perDay: 8, owned: false, requires: null },
			{ license: 'AUTOPILOT', price: 1200, perDay: 12, owned: false, requires: 'ROUTE_PLANNER' }
		],
		...overrides
	} as Snapshot;
}
afterEach(() => { cleanup(); vi.restoreAllMocks(); });

// The whole bug behind licenseOffers: a price must be readable before it is
// spent, without a separate city-config fetch.
it('shows both licence prices and fees from the snapshot', () => {
	render(AutomationPanel, { snap: snapFixture(), disabled: false, onBuy: vi.fn() });
	expect(screen.getByText('$800 + $8/day')).toBeTruthy();
	expect(screen.getByText('$1,200 + $12/day')).toBeTruthy();
});

it('says the autopilot needs the route planner rather than hiding it', () => {
	render(AutomationPanel, { snap: snapFixture(), disabled: false, onBuy: vi.fn() });
	expect(screen.getByText(/Requires the route planner licence/)).toBeTruthy();
});

it('names the shortfall instead of offering an unaffordable buy', () => {
	const snap = snapFixture({ ledger: { money: 100 } as Snapshot['ledger'] });
	render(AutomationPanel, { snap, disabled: false, onBuy: vi.fn() });
	expect(screen.getByText(/Costs \$800 — you have \$100/)).toBeTruthy();
});

it('marks an owned licence and hides its buy button', async () => {
	const onBuy = vi.fn();
	const snap = snapFixture({
		licenses: ['ROUTE_PLANNER'],
		licenseOffers: [
			{ license: 'ROUTE_PLANNER', price: 800, perDay: 8, owned: true, requires: null },
			{ license: 'AUTOPILOT', price: 1200, perDay: 12, owned: false, requires: 'ROUTE_PLANNER' }
		]
	} as Partial<Snapshot>);
	render(AutomationPanel, { snap, disabled: false, onBuy });
	expect(screen.getByText('Owned')).toBeTruthy();
	expect(screen.queryByRole('button', { name: 'Buy Route planner' })).toBeNull();
	await fireEvent.click(screen.getByRole('button', { name: 'Buy Autopilot' }));
	expect(onBuy).toHaveBeenCalledExactlyOnceWith('AUTOPILOT');
});

it('says so when the city prices no automation', () => {
	render(AutomationPanel, { snap: snapFixture({ licenseOffers: [] }), disabled: false, onBuy: vi.fn() });
	expect(screen.getByText('This city does not price automation.')).toBeTruthy();
});
