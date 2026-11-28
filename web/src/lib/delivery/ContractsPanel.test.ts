import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import ContractsPanel from './ContractsPanel.svelte';
import ForecastStrip from './ForecastStrip.svelte';
import type { Contract, ContractOffer, Disruption } from './api';
import { contractProgress } from './lateMechanics';

afterEach(cleanup);
const offer: ContractOffer = {
	id: 'offer', kind: 'district_volume', month: 1, startTick: 0, endTick: 120,
	offerUntilTick: 24, district: 'Harbour', kitchenID: '', kitchen: null, target: 5,
	minOnTimeRate: 0.8, bonus: 90, penalty: 40, penaltyEach: 0
};
const active: Contract = {
	...offer, acceptedTick: 12, delivered: 6, onTime: 4, outcomes: 8,
	failures: 1, settled: false, succeeded: false, settledTick: 0
};

it('closes acceptance at the exclusive window boundary and does not submit an expired offer', async () => {
	const onAccept = vi.fn();
	const props = { offers: [offer], tick: 23, onAccept };
	const view = render(ContractsPanel, props);
	expect(screen.getByText(/Accept within 1 ticks/)).toBeTruthy();
	await view.rerender({ ...props, tick: 24 });
	expect(screen.getByText(/Offer expired/)).toBeTruthy();
	expect((screen.getByRole('button', { name: 'Accept contract' }) as HTMLButtonElement).disabled).toBe(true);
	await fireEvent.click(screen.getByRole('button', { name: 'Accept contract' }));
	expect(onAccept).not.toHaveBeenCalled();
});

it('retains the offer and penalty terms when the server refuses acceptance', async () => {
	const onAccept = vi.fn().mockRejectedValue(new Error('at most 2 active contracts are allowed'));
	render(ContractsPanel, { offers: [offer], tick: 1, onAccept });
	await fireEvent.click(screen.getByRole('button', { name: 'Accept contract' }));
	expect((await screen.findByRole('alert')).textContent).toContain('at most 2 active contracts');
	expect(screen.getByText(/Bonus \$90; failure costs \$40/)).toBeTruthy();
	expect(screen.getByRole('button', { name: 'Accept contract' })).toBeTruthy();
});

it('renders actual outcome rate even when the volume target is exceeded', () => {
	render(ContractsPanel, { active: [active], tick: 30 });
	const progress = screen.getByRole('progressbar') as HTMLProgressElement;
	expect(progress.value).toBe(5);
	expect(progress.max).toBe(5);
	expect(screen.getByText('6/5 deliveries · 50% on time')).toBeTruthy();
	expect(screen.getByText(/settles in 90 ticks/)).toBeTruthy();
});

it('bases timed progress on acceptance without negative or overflowing progress', () => {
	const contract = { ...active, kind: 'zero_expiry', acceptedTick: 20, endTick: 30 };
	expect(contractProgress(contract, 15)).toEqual({ value: 0, max: 10, label: '15 ticks left · 1 failure' });
	expect(contractProgress(contract, 40)).toEqual({ value: 10, max: 10, label: '0 ticks left · 1 failure' });
});

it('shows exclusive kitchen penalties and settled contract history without offering acceptance to spectators', async () => {
	render(ContractsPanel, {
		offers: [{ ...offer, kind: 'kitchen_exclusive', kitchenID: 'k_market', penaltyEach: 17 }],
		history: [{ ...active, settled: true, settledTick: 120, succeeded: false }], tick: 125
	});
	expect(screen.getByText(/each decline or expiry costs \$17/)).toBeTruthy();
	expect(screen.queryByRole('button', { name: 'Accept contract' })).toBeNull();
	await fireEvent.click(screen.getByText('History (1)'));
	expect(screen.getByText('Failed · settled t120')).toBeTruthy();
});

it('shows forecast countdowns, affected areas, and the transition to active', async () => {
	const storm: Disruption = { id: 'storm', kind: 'storm', announceTick: 1, startTick: 20, endTick: 40, district: 'Harbour', kitchenID: '', kitchen: null, tiles: [{ x: 1, y: 2 }] };
	const strike: Disruption = { ...storm, id: 'strike', kind: 'strike', startTick: 15, kitchenID: 'k_market', district: '',
		kitchen: { id: 'k_market', name: "Market Kitchen", x: 3, y: 0, chargeSlots: 0, queueLength: null, slots: null, satisfaction: null, churned: false, churnedUntil: null, district: null } };
	const view = render(ForecastStrip, { forecast: [storm, strike], tick: 10 });
	expect(screen.getAllByRole('listitem')[0].textContent).toContain('Strike in 5 ticks');
	expect(screen.getByText(/Market Kitchen/)).toBeTruthy();
	expect(screen.getByText(/Storm in 10 ticks/)).toBeTruthy();
	await view.rerender({ forecast: [], active: [storm], tick: 25 });
	expect(screen.getByText(/ends in 15 ticks/)).toBeTruthy();
	expect(screen.queryByText(/Storm in/)).toBeNull();
});
