import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it } from 'vitest';
import LedgerPanel from './LedgerPanel.svelte';
import type { CashEntryView, CashKind } from './api';

beforeEach(() => localStorage.clear());
afterEach(cleanup);

it('labels wages, maintenance and rent separately and preserves negative balances', () => {
	const kinds: CashKind[] = ['WAGE', 'MAINTENANCE', 'RENT'];
	const entries: CashEntryView[] = kinds.map((kind, i) => ({
		seq: i + 1, tick: 120, kind, category: 'OPERATIONS', amount: -10,
		balance: 15 - (i + 1) * 10, carId: i < 2 ? 'c1' : null,
		carName: i < 2 ? 'Van 1' : null, orderId: null, memo: ''
	}));
	render(LedgerPanel, { entries, money: -15 });
	const rows = screen.getAllByTestId('cash-entry');
	expect(rows.map((row) => row.textContent)).toEqual([
		expect.stringContaining('Driver wages'),
		expect.stringContaining('Vehicle maintenance'),
		expect.stringContaining('Property rent')
	]);
	expect(rows[0].textContent).toContain('Van 1');
	expect(rows[2].textContent).toContain('−$10');
	expect(rows[2].textContent).toContain('balance $-15');
});
