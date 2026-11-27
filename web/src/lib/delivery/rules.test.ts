import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { districtPayShare, expiryFine, formatDuration, parseRules, quotedReward, ticksToSeconds } from './rules';

// The shipped city is the fixture: if its numbers move, the page moves with
// them, and these assertions pin the formulas to the engine's own worked
// example (spawn.go rewardFor: pizza base 40, 6-tile haul, pressure 0).
const shipped = parseRules(
	readFileSync(resolve(process.cwd(), '../games/delivery/maps/saopaulo.json'), 'utf8')
);

describe('parseRules', () => {
	it('reads the shipped city', () => {
		expect(shipped.cars.map((c) => c.id)).toEqual(['scooter', 'cargo_bike', 'van', 'truck']);
		expect(shipped.tiers.length).toBeGreaterThan(1);
		expect(shipped.tiers[0].licensePrice).toBe(0);
		expect(shipped.items.every((i) => i.label !== '' && i.reward > 0)).toBe(true);
	});

	it('shows only authored order kinds in the human rules', () => {
		expect(parseRules('{}').orderKinds).toEqual([]);
		expect(parseRules('{"order_kinds":{"standard":{},"cold":{},"batch":{}}}').orderKinds).toEqual(['standard', 'cold', 'batch']);
	});

	it('reads pressure settings and all six curves', () => {
		const curve = { base: 1, per_p: -0.1, min: 0.25, max: 2 };
		const r = parseRules(JSON.stringify({
			pressure: {
				alpha_per_month: 0.15,
				bands_full_p: 6,
				max_spawns_per_tick: 3,
				curves: Object.fromEntries([
					'target_per_customer', 'cooldown_scale', 'deadline_slack',
					'reward_multiplier', 'cost_multiplier', 'disruption_rate'
				].map((name) => [name, curve]))
			}
		}));
		expect(r.pressureAlphaPerMonth).toBe(0.15);
		expect(r.bandsFullP).toBe(6);
		expect(r.maxSpawnsPerTick).toBe(3);
		expect(Object.keys(r.curves)).toEqual([
			'targetPerCustomer', 'cooldownScale', 'deadlineSlack',
			'rewardMultiplier', 'costMultiplier', 'disruptionRate'
		]);
		for (const parsed of Object.values(r.curves)) {
			expect(parsed).toEqual({ base: 1, perP: -0.1, min: 0.25, max: 2 });
		}
	});

	it('reads optional district reputation and calendar settings', () => {
		const r = parseRules(JSON.stringify({
			reputation: { window: 50, global_window: 100, initial_rate: 0.9, pay_floor: 0.4,
				scores: { on_time: 1, late: 0.5, declined: 0.5, expired: 0, spoiled: 0 } },
			calendar: { day_ticks: 240, demand_curve: [[0, 0.4], [0.5, 2.5], [1, 0.4]] }
		}));
		expect(r.reputation).toEqual({
			window: 50, globalWindow: 100, initialRate: 0.9, payFloor: 0.4,
			scores: { onTime: 1, late: 0.5, declined: 0.5, expired: 0, spoiled: 0 }
		});
		expect(r.calendar).toEqual({ dayTicks: 240, peakThreshold: 2, curve: [[0, 0.4], [0.5, 2.5], [1, 0.4]] });
		expect(parseRules('{}').reputation).toBeNull();
		expect(parseRules('{}').calendar).toBeNull();
	});

	it('reads configured operating costs, aging and zero-mileage resale', () => {
		const r = parseRules(JSON.stringify({
			economy: {
				parked_wage_share: 0.25, depot_rent_per_month: 40, charger_rent_per_month: 12,
				resale_share: 0.6, resale_floor: 0.2, resale_life_factor: 4, billing_day_ticks: 120
			},
			car_classes: {
				tiny: { capacity: 2, price: 101, wage_per_day: 3, maintenance_per_day: 2, aging_steps: 500 },
				van: { capacity: 24, price: 600, wage_per_day: 12, maintenance_per_day: 5, aging_steps: 9000 }
			}
		}));
		expect(r.economy).toEqual({
			parkedWageShare: 0.25, depotRentPerMonth: 40, chargerRentPerMonth: 12,
			resaleShare: 0.6, resaleFloor: 0.2, resaleLifeFactor: 4, billingDayTicks: 120
		});
		expect(r.cars[0]).toMatchObject({ resale: 60, wagePerDay: 3, maintenancePerDay: 2, agingSteps: 500 });
		expect(r.cars[1]).toMatchObject({ resale: 360, wagePerDay: 12, maintenancePerDay: 5, agingSteps: 9000 });
	});

	it('keeps operating costs optional and honors an explicitly zero resale share', () => {
		const legacy = parseRules(JSON.stringify({ car_classes: { van: { price: 601 } } }));
		expect(legacy.economy).toBeNull();
		expect(legacy.cars[0]).toMatchObject({ resale: 420, wagePerDay: 0, maintenancePerDay: 0 });
		const free = parseRules(JSON.stringify({
			economy: { resale_share: 0, parked_wage_share: 0 },
			car_classes: { van: { price: 601 } }
		}));
		expect(free.cars[0].resale).toBe(0);
		expect(free.economy?.parkedWageShare).toBe(0);
	});

	it('rejects a document that is not an object', () => {
		expect(() => parseRules('[]')).toThrow();
		expect(() => parseRules('nope')).toThrow();
	});
});

describe('quotedReward', () => {
	const r = parseRules(
		JSON.stringify({
			orders: {
				reward_base: { pizza: 40 },
				reward_bulk_base: 0.6,
				reward_bulk_per_box: 0.4,
				distance_bonus_per_tile: 3
			},
			pressure: {
				alpha_per_month: 0.15,
				bands_full_p: 6,
				max_spawns_per_tick: 3,
				curves: {
					reward_multiplier: { base: 1, per_p: 0.125, min: 1, max: 1.25 }
				}
			}
		})
	);
	const pizza = r.items[0];

	it('matches the engine worked example', () => {
		expect(quotedReward(r, pizza, 1, 6)).toBe(58);
		expect(quotedReward(r, pizza, 10, 6)).toBe(202);
		expect(quotedReward(r, pizza, 40, 6)).toBe(682);
	});

	it('scales continuously with pressure and clamps at both bounds', () => {
		expect(quotedReward(r, pizza, 1, 0, 1)).toBe(45);
		expect(quotedReward(r, pizza, 1, 0, 2)).toBe(50);
		expect(quotedReward(r, pizza, 1, 0, 9)).toBe(50);
		expect(quotedReward(r, pizza, 1, 0, -1)).toBe(40);
	});

	it('fines a flat share of the base reward', () => {
		expect(expiryFine(parseRules(JSON.stringify({ orders: { reward_base: { pizza: 45 }, expire_fine_divisor: 4 } })), { id: 'pizza', label: 'Pizza', reward: 45 })).toBe(11);
	});
});

describe('districtPayShare', () => {
	it('interpolates from the configured floor to full pay', () => {
		expect(districtPayShare(0, 0.4)).toBe(0.4);
		expect(districtPayShare(0.5, 0.4)).toBeCloseTo(0.7);
		expect(districtPayShare(0.9, 0.4)).toBeCloseTo(0.94);
		expect(districtPayShare(1, 0.4)).toBe(1);
		expect(districtPayShare(0.5, 0.2)).toBeCloseTo(0.6);
	});
});

describe('time', () => {
	it('converts ticks at the city tick rate', () => {
		expect(ticksToSeconds(shipped, 10)).toBe((10 * shipped.tickMs) / 1000);
		expect(formatDuration(45)).toBe('45 s');
		expect(formatDuration(360)).toBe('6.0 min');
		expect(formatDuration(1800)).toBe('30 min');
	});
});
