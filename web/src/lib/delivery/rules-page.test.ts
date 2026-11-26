import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import HowToPlay from '../../routes/delivery/how-to-play/+page.svelte';
import { api, type CityInfo } from './api';

beforeEach(() => localStorage.clear());
afterEach(() => { cleanup(); vi.restoreAllMocks(); });

it('shows authored operating rates and resale and switches to a city without operating costs', async () => {
	vi.spyOn(api, 'cities').mockResolvedValue([
		{ id: 'costs', name: 'Working City' }, { id: 'free', name: 'Free City' }
	] as CityInfo[]);
	vi.spyOn(api, 'cityConfig').mockImplementation(async (id) => JSON.stringify({
		name: id === 'costs' ? 'Working City' : 'Free City',
		ticks_per_month: 1200,
		car_classes: { van: { capacity: 24, max_battery: 80, price: 600, wage_per_day: 17, maintenance_per_day: 9, aging_steps: 5000 } },
		...(id === 'costs' ? { order_kinds: { standard: {}, cold: {}, scheduled: {}, batch: {} } } : {}),
		...(id === 'costs' ? { economy: {
			parked_wage_share: 0.25, depot_rent_per_month: 40, charger_rent_per_month: 12,
			resale_share: 0.6, resale_floor: 0.2, resale_life_factor: 4, billing_day_ticks: 120
		} } : {})
	}));
	render(HowToPlay);
	const table = await screen.findByRole('table', { name: 'Car classes in Working City' });
	expect(within(table).getByText('$360')).toBeTruthy();
	expect(within(table).getByText('$17')).toBeTruthy();
	expect(within(table).getByText('$9')).toBeTruthy();
	expect(screen.getByText(/a car at a depot pays 25%/)).toBeTruthy();
	expect(screen.getByText(/Maintenance is billed only if the car moved/)).toBeTruthy();
	expect(screen.getByText(/Monthly property rent is \$40/)).toBeTruthy();
	expect(screen.getByText(/pickup happens automatically while/)).toBeTruthy();
	expect(screen.getByText('Specialized orders in this city')).toBeTruthy();
	expect(screen.getByText(/delivery on the displayed last safe tick is allowed/)).toBeTruthy();
	expect(screen.getByText(/Assigning one assigns the whole batch/)).toBeTruthy();
	await fireEvent.change(screen.getByRole('combobox'), { target: { value: 'free' } });
	const free = await screen.findByRole('table', { name: 'Car classes in Free City' });
	expect(within(free).getByText('$420')).toBeTruthy();
	expect(within(free).getAllByText('disabled')).toHaveLength(2);
	expect(screen.getByText(/This city has no operating-cost configuration/)).toBeTruthy();
	expect(screen.queryByText('Specialized orders in this city')).toBeNull();
});
