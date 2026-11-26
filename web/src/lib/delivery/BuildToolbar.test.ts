import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import BuildToolbar from './BuildToolbar.svelte';
import { api, type BuildQuote, type Snapshot } from './api';

const snap = {
	id: 's', tick: 10, city: { width: 6, height: 4 },
	infrastructure: {
		enabled: true,
		allowedKinds: ['ROAD', 'BRIDGE', 'DEPOT', 'CHARGING_HUB', 'CHARGER'],
		prices: { charger: 150, roadGround: 30, roadDemolish: 150, bridge: 250, depot: 1200, chargingHub: 400 },
		limits: { chargers: 6, hubLevels: 3 }
	}
} as Snapshot;
afterEach(() => { cleanup(); vi.restoreAllMocks(); });

it('does not invent a price or permit purchase while the quote is loading', async () => {
	const { promise, resolve } = Promise.withResolvers<BuildQuote>();
	vi.spyOn(api, 'buildQuote').mockReturnValue(promise);
	const onBuild = vi.fn().mockResolvedValue(undefined);
	render(BuildToolbar, { snap, kind: 'ROAD', tile: { x: 1, y: 2 }, onBuild });
	expect(screen.getByText('Checking price and placement…')).toBeTruthy();
	expect((screen.getByRole('button', { name: 'Build' }) as HTMLButtonElement).disabled).toBe(true);
	resolve({ price: 0, valid: true, reason: '' });
	await fireEvent.click(await screen.findByRole('button', { name: 'Build for $0' }));
	expect(onBuild).toHaveBeenCalledExactlyOnceWith('ROAD', 1, 2);
});

it('ignores an old tile quote that arrives after a newer invalid quote', async () => {
	const old = Promise.withResolvers<BuildQuote>();
	vi.spyOn(api, 'buildQuote')
		.mockReturnValueOnce(old.promise)
		.mockResolvedValueOnce({ price: 83, valid: false, reason: 'reserved for future city site' });
	const onBuild = vi.fn();
	const view = render(BuildToolbar, { snap, kind: 'DEPOT', tile: { x: 1, y: 1 }, onBuild });
	await view.rerender({ snap, kind: 'DEPOT', tile: { x: 2, y: 1 }, onBuild });
	await screen.findByText('reserved for future city site');
	old.resolve({ price: 12, valid: true, reason: '' });
	await waitFor(() => expect(screen.queryByRole('button', { name: 'Build for $12' })).toBeNull());
	expect((screen.getByRole('button', { name: 'Build for $83' }) as HTMLButtonElement).disabled).toBe(true);
	expect(onBuild).not.toHaveBeenCalled();
});

it('requotes same-tick state changes rather than trusting a formerly affordable price', async () => {
	vi.spyOn(api, 'buildQuote').mockResolvedValueOnce({ price: 100, valid: true, reason: '' })
		.mockResolvedValueOnce({ price: 101, valid: false, reason: 'not enough money' });
	const onBuild = vi.fn();
	const tile = { x: 1, y: 1 };
	const view = render(BuildToolbar, { snap, kind: 'BRIDGE', tile, onBuild });
	await screen.findByText('Valid placement');
	await view.rerender({ snap: { ...snap, ledger: { money: 1 } } as Snapshot, kind: 'BRIDGE', tile, onBuild });
	await screen.findByText('not enough money');
	expect((screen.getByRole('button', { name: 'Build for $101' }) as HTMLButtonElement).disabled).toBe(true);
});

it('retains the chosen tile and shows a real build rejection', async () => {
	vi.spyOn(api, 'buildQuote').mockResolvedValue({ price: 63, valid: true, reason: '' });
	const onBuild = vi.fn().mockRejectedValue(new Error('a car is standing on (1,2)'));
	render(BuildToolbar, { snap, kind: 'CHARGER', tile: { x: 1, y: 2 }, onBuild });
	await fireEvent.click(await screen.findByRole('button', { name: 'Build for $63' }));
	expect((await screen.findByRole('alert')).textContent).toContain('a car is standing on (1,2)');
	expect(screen.getByText('Preview at (1,2) · $63')).toBeTruthy();
});

it('fails closed when the quote request fails and supports keyboard tile entry', async () => {
	const quote = vi.spyOn(api, 'buildQuote').mockRejectedValue(new Error('Quote unavailable'));
	render(BuildToolbar, { snap, kind: 'ROAD', onBuild: vi.fn() });
	await fireEvent.input(screen.getByLabelText('Tile X'), { target: { value: '3' } });
	await fireEvent.input(screen.getByLabelText('Tile Y'), { target: { value: '2' } });
	await fireEvent.submit(screen.getByRole('button', { name: 'Preview tile' }).closest('form')!);
	expect((await screen.findByRole('alert')).textContent).toContain('Quote unavailable');
	expect(quote).toHaveBeenCalledWith('s', 'ROAD', 3, 2);
	expect((screen.getByRole('button', { name: 'Build' }) as HTMLButtonElement).disabled).toBe(true);
});

it('does not overwrite a coordinate draft when a live snapshot refreshes the quote', async () => {
	vi.spyOn(api, 'buildQuote').mockResolvedValue({ price: 30, valid: true, reason: '' });
	const onBuild = vi.fn();
	const tile = { x: 1, y: 1 };
	const view = render(BuildToolbar, { snap, kind: 'ROAD', tile, onBuild });
	await screen.findByText('Valid placement');
	await fireEvent.input(screen.getByLabelText('Tile X'), { target: { value: '4' } });
	await view.rerender({ snap: { ...snap, tick: 11 }, kind: 'ROAD', tile, onBuild });
	await screen.findByText('Valid placement');
	const input = screen.getByLabelText('Tile X') as HTMLInputElement;
	expect(input.value).toBe('4');
});

it('uses server-allowed kinds, including charger-only cities with network building disabled', async () => {
	const onBuild = vi.fn();
	const infrastructure = { ...snap.infrastructure, enabled: false, allowedKinds: [] };
	const view = render(BuildToolbar, { snap: { ...snap, infrastructure }, onBuild });
	expect(screen.getByText('Infrastructure building is not unlocked in this city.')).toBeTruthy();
	expect(screen.queryByRole('button', { name: 'Road', exact: true })).toBeNull();
	await view.rerender({ snap: { ...snap, infrastructure: { ...infrastructure, allowedKinds: ['CHARGER'] } }, onBuild });
	expect(screen.getByRole('button', { name: 'Charger', exact: true })).toBeTruthy();
	expect(screen.queryByRole('button', { name: 'Road', exact: true })).toBeNull();
});
