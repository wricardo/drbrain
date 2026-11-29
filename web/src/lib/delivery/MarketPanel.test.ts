import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import MarketPanel from './MarketPanel.svelte';
import type { MarketListing, SectorHistory } from './api';

afterEach(cleanup);

const history: SectorHistory[] = [
	{ sector: 'pizza', firstMonth: 0, months: [1.0, 1.2, 1.35] },
	{ sector: 'sushi', firstMonth: 0, months: [1.2, 1.0, 0.8] }
];

const listings: MarketListing[] = [
	{ kitchenId: 'k_pizza', sector: 'pizza', ask: 900, offerUntilTick: 1200 }
];

describe('MarketPanel', () => {
	it('reads each sector cycle so a player does not need the formula', () => {
		render(MarketPanel, { listings, history, tick: 600, names: { k_pizza: 'Pizza Palace' } });
		const rows = screen.getAllByTestId('sector-row');
		expect(rows).toHaveLength(2);
		// Rising above its mean reads dear; falling below reads cheap.
		expect(rows[0].textContent).toContain('dear');
		expect(rows[1].textContent).toContain('cheap');
		// The latest multiple is shown as a number beside the sparkline.
		expect(rows[0].textContent).toContain('1.35×');
	});

	it('draws a sparkline per sector', () => {
		render(MarketPanel, { listings, history, tick: 600 });
		const spark = screen.getByRole('img', { name: /pizza multiple over 3 months/ });
		// Two or more points produce a path: a single point would draw nothing.
		expect(spark.querySelector('path')?.getAttribute('d')).toContain('L');
	});

	it('shows a countdown and buys a listing', async () => {
		const onBuy = vi.fn();
		render(MarketPanel, { listings, history, tick: 600, onBuy });
		const row = screen.getByTestId('listing-row');
		expect(row.textContent).toContain('offer closes in 600 ticks');
		await fireEvent.click(screen.getByRole('button', { name: 'Buy $900' }));
		expect(onBuy).toHaveBeenCalledExactlyOnceWith('k_pizza');
	});

	it('never shows a negative countdown', () => {
		render(MarketPanel, {
			listings: [{ kitchenId: 'k_late', sector: 'pizza', ask: 100, offerUntilTick: 10 }],
			history,
			tick: 600
		});
		expect(screen.getByTestId('listing-row').textContent).toContain('offer closes in 0 ticks');
		expect(screen.getByTestId('listing-row').textContent).not.toContain('-');
	});

	it('says plainly when nothing is listed rather than showing an empty panel', () => {
		render(MarketPanel, { listings: [], history, tick: 600 });
		expect(screen.getByText(/Nothing is listed this month/)).toBeTruthy();
	});
});
