import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import Map from './Map.svelte';
import type { CarView, CityView, Disruption } from './api';

afterEach(cleanup);
const city = {
	width: 4, height: 2, rows: ['DC?K', '....'], hiddenTiles: 1,
	depots: [{ id: 'd', x: 0, y: 0 }], chargers: [{ id: 'c', x: 1, y: 0 }],
	kitchens: [{ id: 'k', x: 3, y: 0, queueLength: 0, slots: 0 }], customers: []
} as unknown as CityView;
const base = { city, cars: [], orders: [], selectedCarId: null, assignedCarIds: new Set<string>() };
const storm: Disruption = { id: 'storm', kind: 'storm', announceTick: 1, startTick: 10, endTick: 30, district: 'Harbour', kitchenID: '', kitchen: null, tiles: [{ x: 0, y: 1 }, { x: 2, y: 0 }] };

it('draws authoritative storm/festival footprints but does not reveal fog or persist ended effects', async () => {
	const festival = { ...storm, id: 'festival', kind: 'festival', tiles: [{ x: 1, y: 1 }] };
	const view = render(Map, { ...base, disruptions: [storm, festival] });
	expect(screen.getByRole('img', { name: 'Storm at 0,1, ends t30' })).toBeTruthy();
	expect(screen.queryByRole('img', { name: 'Storm at 2,0, ends t30' })).toBeNull();
	expect(screen.getByRole('img', { name: 'Festival at 1,1, ends t30' })).toBeTruthy();
	await view.rerender({ ...base, disruptions: [] });
	expect(screen.queryByRole('img', { name: /Storm at/ })).toBeNull();
	expect(screen.queryByRole('img', { name: /Festival at/ })).toBeNull();
});

it('marks outages only on affected charging sites and marks the striking kitchen by identity', () => {
	const outage = { ...storm, id: 'outage', kind: 'outage', tiles: [{ x: 0, y: 0 }, { x: 1, y: 0 }, { x: 0, y: 1 }] };
	// The strike carries its kitchen: no city scan, and the overlay lands on the
	// kitchen's own tile rather than on the empty tiles list.
	const strike = { ...storm, id: 'strike', kind: 'strike', kitchenID: 'k', tiles: [],
		kitchen: { id: 'k', name: 'Kitchen', x: 3, y: 0, chargeSlots: 0, queueLength: 0, slots: 0, satisfaction: null, churned: false, churnedUntil: null, district: null } };
	render(Map, { ...base, disruptions: [outage, strike] });
	expect(screen.getByRole('img', { name: 'Outage at 0,0, ends t30' })).toBeTruthy();
	expect(screen.getByRole('img', { name: 'Outage at 1,0, ends t30' })).toBeTruthy();
	expect(screen.queryByRole('img', { name: 'Outage at 0,1, ends t30' })).toBeNull();
	expect(screen.getByRole('img', { name: 'Strike at 3,0, ends t30' })).toBeTruthy();
});

it('lets build mode target blocked terrain without accidentally driving or selecting a car', async () => {
	const onBuildTile = vi.fn();
	const onDriveTo = vi.fn();
	const onSelectCar = vi.fn();
	const cars = [{ id: 'car', name: 'Van', className: 'van', x: 0, y: 0, cargo: [] }] as unknown as CarView[];
	render(Map, { ...base, cars, onBuildTile, onDriveTo, onSelectCar, buildGhost: { kind: 'ROAD', x: 2, y: 0, valid: false } });
	await fireEvent.click(screen.getByRole('button', { name: 'Unexplored — impassable at 2,0' }));
	await fireEvent.click(screen.getByRole('button', { name: '1 car at 0,0, Van' }));
	expect(onBuildTile.mock.calls).toEqual([[2, 0], [0, 0]]);
	expect(onDriveTo).not.toHaveBeenCalled();
	expect(onSelectCar).not.toHaveBeenCalled();
	expect(screen.getByRole('img', { name: 'Build preview: ROAD at 2,0, invalid' })).toBeTruthy();
});
