import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it } from 'vitest';
import DistrictsPanel from './DistrictsPanel.svelte';
import type { DistrictView } from './api';

beforeEach(() => localStorage.clear());
afterEach(cleanup);

const districts: DistrictView[] = [
	{ name: 'Harbour', rate: 0.7, payMultiplier: 0.82, outcomes: 10, customers: ['a', 'b'] },
	{ name: 'core', rate: 0.9, payMultiplier: 0.94, outcomes: 0, customers: [] }
];

it('shows real district service bars, pay percentages and customer counts without inventing trends', async () => {
	const { rerender } = render(DistrictsPanel, { districts });
	const harbour = screen.getByRole('rowheader', { name: 'Harbour' }).closest('tr')!;
	expect(within(harbour).getByText('82%')).toBeTruthy();
	expect(within(harbour).getByText('2')).toBeTruthy();
	expect(screen.getByRole('meter', { name: 'Harbour service rate' })).toHaveAttribute('aria-valuenow', '70');
	expect(screen.getByRole('meter', { name: 'core service rate' })).toHaveAttribute('aria-valuenow', '90');
	expect(screen.queryByText(/↑|↓|↔/)).toBeNull();
	await rerender({ districts: [{ ...districts[0], rate: 0.5, payMultiplier: 0.7, customers: ['a', 'b', 'c'] }] });
	expect(screen.getByRole('meter', { name: 'Harbour service rate' })).toHaveAttribute('aria-valuenow', '50');
	expect(screen.getByText('70%')).toBeTruthy();
	expect(screen.getByText('3')).toBeTruthy();
	expect(screen.queryByRole('rowheader', { name: 'core' })).toBeNull();
});

it('uses the shared keyboard-accessible collapse control and gives an empty state', async () => {
	render(DistrictsPanel, { districts: [] });
	expect(screen.getByText('No district service data yet.')).toBeTruthy();
	const toggle = screen.getByRole('button', { name: /Districts/ });
	await fireEvent.click(toggle);
	expect(toggle).toHaveAttribute('aria-expanded', 'false');
	await fireEvent.click(toggle);
	expect(toggle).toHaveAttribute('aria-expanded', 'true');
	expect(screen.getByText('No district service data yet.')).toBeTruthy();
});
