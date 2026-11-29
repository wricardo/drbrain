import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
import KitchensPanel from './KitchensPanel.svelte';
import type { KitchenEconomics } from './api';

afterEach(cleanup);

/** One kitchen's history, with the newest month carrying the live figures. */
function kitchen(id: string, latest: Partial<KitchenEconomics['months'][number]>, trailing: number): KitchenEconomics {
	return {
		kitchenId: id,
		trailingProfit: trailing,
		months: [
			{ index: 0, revenue: 0, foodCost: 0, waste: 0, opex: 180, orders: 0, profit: -180 },
			{ index: 1, revenue: 0, foodCost: 0, waste: 0, opex: 180, orders: 0, profit: -180, ...latest }
		]
	};
}

describe('KitchensPanel', () => {
	it('explains itself before the mechanic is unlocked', () => {
		render(KitchensPanel, { kitchens: [] });
		expect(screen.getByText(/appears once the business mechanic is unlocked/)).toBeTruthy();
	});

	it('ranks kitchens by trailing profit and shows both sides of the P&L', () => {
		render(KitchensPanel, {
			kitchens: [
				kitchen('k_poor', { revenue: 100, foodCost: 35, waste: 70, opex: 180, orders: 4, profit: -185 }, -182),
				kitchen('k_good', { revenue: 900, foodCost: 315, waste: 0, opex: 180, orders: 20, profit: 405 }, 112)
			],
			names: { k_poor: 'Corner Slice', k_good: 'Pizza Palace' }
		});

		const rows = screen.getAllByRole('row').slice(1); // drop the header
		expect(rows).toHaveLength(2);
		// The good kitchen sorts first: the panel answers "which is a business".
		expect(rows[0].textContent).toContain('Pizza Palace');
		expect(rows[1].textContent).toContain('Corner Slice');

		// A loss and a profit are both labelled, not merely coloured.
		expect(rows[0].textContent).toContain('$112');
		expect(rows[1].textContent).toContain('−$182');

		// Costs sit on a sub-line under the name, as negative money, so revenue
		// minus costs reads down a row without a seven-column table that clips.
		// Normalised because the template wraps the value onto its own line.
		const subline = (rows[1].textContent ?? '').replace(/\s+/g, ' ');
		expect(subline).toContain('food −$35');
		expect(subline).toContain('waste −$70');
		expect(subline).toContain('opex −$180');
	});

	it('falls back to the id when a name is missing rather than rendering nothing', () => {
		render(KitchensPanel, { kitchens: [kitchen('k_unmapped', {}, 0)] });
		expect(screen.getByText('k_unmapped')).toBeTruthy();
	});
});
