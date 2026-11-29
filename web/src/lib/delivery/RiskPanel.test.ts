import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import RiskPanel from './RiskPanel.svelte';
import type { RiskView } from './api';

afterEach(cleanup);

const risk: RiskView = {
	insurance: { premiumPerMonth: 140, coversTows: true, coversSpoil: true },
	guarantee: { bonusPct: 30, fineMultiplierPct: 200, satisfactionPenaltyPct: 200 },
	surge: { payBonusPct: 25, cooldownPct: 150, satisfactionDriftPct: 10 },
	overtime: { wageMultiplierPct: 200 },
	insured: false,
	insurancePremium: 140,
	surgedDistricts: []
};

describe('RiskPanel', () => {
	it('shows each lever with its cost beside its benefit', () => {
		render(RiskPanel, { risk, districts: ['core', 'harness'], onSetInsurance: vi.fn(), onSetSurge: vi.fn() });
		// Insurance: premium AND what it covers.
		expect(screen.getByTestId('risk-insurance').textContent).toContain('$140/month');
		expect(screen.getByTestId('risk-insurance').textContent).toContain('tows and spoil fines');
		// Guarantee: the bonus AND the doubled downside.
		const guarantee = screen.getByTestId('risk-guarantee').textContent ?? '';
		expect(guarantee).toContain('+30% pay on time');
		expect(guarantee).toContain('200%');
		// Surge: pay AND the cooldown cost.
		const surge = screen.getByTestId('risk-surge').textContent ?? '';
		expect(surge).toContain('+25% pay');
		expect(surge).toContain('150% cooldown');
		// Overtime: the multiplier.
		expect(screen.getByTestId('risk-overtime').textContent).toContain('200%');
	});

	it('enrols and cancels insurance', async () => {
		const onSetInsurance = vi.fn();
		const view = render(RiskPanel, { risk, onSetInsurance });
		const box = screen.getAllByRole('checkbox')[0] as HTMLInputElement;
		expect(box.checked).toBe(false);
		await fireEvent.click(box);
		expect(onSetInsurance).toHaveBeenCalledExactlyOnceWith(true);

		await view.rerender({ risk: { ...risk, insured: true }, onSetInsurance });
		expect((screen.getAllByRole('checkbox')[0] as HTMLInputElement).checked).toBe(true);
	});

	it('toggles surge per district and reflects the current set', async () => {
		const onSetSurge = vi.fn();
		render(RiskPanel, {
			risk: { ...risk, surgedDistricts: ['core'] },
			districts: ['core', 'harness'],
			onSetSurge
		});
		const boxes = screen.getAllByRole('checkbox');
		// Insurance is not rendered without its handler, so these are the districts.
		expect(boxes).toHaveLength(2);
		expect((boxes[0] as HTMLInputElement).checked).toBe(true);
		expect((boxes[1] as HTMLInputElement).checked).toBe(false);
		await fireEvent.click(boxes[1]);
		expect(onSetSurge).toHaveBeenCalledExactlyOnceWith('harness', true);
	});

	it('summarises cover in the heading so it is visible while collapsed', () => {
		const view = render(RiskPanel, { risk });
		expect(screen.getByText('no cover')).toBeTruthy();
		void view;
	});

	it('hides levers the city does not sell', () => {
		render(RiskPanel, { risk: { ...risk, insurance: null, guarantee: null, surge: null, overtime: null } });
		expect(screen.queryByTestId('risk-insurance')).toBeNull();
		expect(screen.queryByTestId('risk-guarantee')).toBeNull();
		expect(screen.queryByTestId('risk-surge')).toBeNull();
		expect(screen.queryByTestId('risk-overtime')).toBeNull();
	});
});
