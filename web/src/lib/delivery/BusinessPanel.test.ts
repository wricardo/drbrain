import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import BusinessPanel from './BusinessPanel.svelte';
import type { BusinessOffer } from './api';

afterEach(cleanup);

function offer(id: string, over: Partial<BusinessOffer> = {}): BusinessOffer {
	return {
		kitchenId: id,
		owned: false,
		ask: 600,
		bid: 600,
		trailingProfit: 50,
		monthProfit: 50,
		priceMultiplierPct: 100,
		extraSlots: 0,
		costBasis: 0,
		unrealisedGain: 0,
		sector: 'pizza',
		listed: false,
		offerUntilTick: 0,
		...over
	};
}

describe('BusinessPanel', () => {
	it('explains itself when the city sells no businesses', () => {
		render(BusinessPanel, { businesses: [] });
		expect(screen.getByText(/appear once the business mechanic is unlocked/)).toBeTruthy();
	});

	it('ranks by trailing profit and offers a buy price for unowned kitchens', async () => {
		const onBuy = vi.fn();
		render(BusinessPanel, {
			businesses: [offer('k_bad', { ask: 80, trailingProfit: -20 }), offer('k_good', { ask: 900, trailingProfit: 300 })],
			names: { k_bad: 'Corner Slice', k_good: 'Pizza Palace' },
			onBuy
		});
		const rows = screen.getAllByTestId('business-row');
		expect(rows[0].textContent).toContain('Pizza Palace');
		expect(rows[1].textContent).toContain('Corner Slice');

		await fireEvent.click(screen.getByRole('button', { name: 'Buy $900' }));
		expect(onBuy).toHaveBeenCalledExactlyOnceWith('k_good');
	});

	it('shows an owned kitchen with its bid and the gain against what went in', () => {
		render(BusinessPanel, {
			businesses: [
				offer('k_owned', {
					owned: true,
					bid: 1400,
					costBasis: 1000,
					unrealisedGain: 400,
					priceMultiplierPct: 120,
					extraSlots: 1
				})
			],
			names: { k_owned: 'Pizza Palace' },
			// Actions render only when the caller can act: a spectator sees the
			// books without the controls.
			onSetPrice: vi.fn(),
			onBuySlots: vi.fn(),
			onSell: vi.fn()
		});
		const row = screen.getByTestId('business-row');
		expect(row.textContent).toContain('Owned');
		expect(row.textContent).toContain('bid $1400');
		// The realised figure is signed: a gain and a loss read differently.
		expect(row.textContent).toContain('+$400 vs $1000 in');
		// A sale at cost reads "even", not a meaningless "+$0".
		expect(row.textContent).not.toContain('+$0');
		expect(row.textContent).toContain('menu 120%');
		expect(screen.getByRole('button', { name: /\+1 prep slot \(1\)/ })).toBeTruthy();
	});

	it('states both sides of the menu price before the player moves it', async () => {
		const onSetPrice = vi.fn();
		render(BusinessPanel, {
			businesses: [offer('k_owned', { owned: true, priceMultiplierPct: 100 })],
			priceBand: { min: 80, max: 150 },
			onSetPrice
		});
		expect(screen.getByText(/more per box, fewer orders/)).toBeTruthy();
		expect(screen.getByText(/Lower price: the reverse/)).toBeTruthy();

		const slider = screen.getByRole('slider', { name: /Menu price/ }) as HTMLInputElement;
		expect(slider.min).toBe('80');
		expect(slider.max).toBe('150');
		await fireEvent.change(slider, { target: { value: '135' } });
		expect(onSetPrice).toHaveBeenCalledExactlyOnceWith('k_owned', 135);
	});

	it('reads a sale at cost as even rather than a zero gain', () => {
		render(BusinessPanel, {
			businesses: [offer('k_flat', { owned: true, bid: 500, costBasis: 500, unrealisedGain: 0 })],
			onSetPrice: vi.fn()
		});
		const row = screen.getByTestId('business-row');
		expect(row.textContent).toContain('even · $500 in');
		expect(row.textContent).not.toContain('+$0');
	});

	it('hides the buy control for kitchens already owned', () => {
		render(BusinessPanel, { businesses: [offer('k_owned', { owned: true })] });
		expect(screen.queryByRole('button', { name: /^Buy \$/ })).toBeNull();
	});
});
