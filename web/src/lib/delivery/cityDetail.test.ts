import { describe, expect, it } from 'vitest';
import {
	demandCurveRows,
	describeTierEffect,
	distinctGlyphs,
	flattenSetting,
	formatPrice,
	otherSections,
	parseCityDetail,
	siteNames
} from './cityDetail';

describe('parseCityDetail', () => {
	it('reads an object and rejects anything else', () => {
		expect(parseCityDetail('{"name":"A"}')).toEqual({ name: 'A' });
		expect(parseCityDetail('[1]')).toBeNull();
		expect(parseCityDetail('null')).toBeNull();
		expect(parseCityDetail('{oops')).toBeNull();
	});
});

describe('otherSections', () => {
	it('lists only settings without a dedicated section, sorted', () => {
		const cfg = parseCityDetail('{"name":"A","kitchens":[],"economy":{"a":1},"automation":{},"layout":[]}')!;
		expect(otherSections(cfg).map((s) => s.key)).toEqual(['automation', 'economy']);
		expect(otherSections(cfg)[1].label).toBe('Economy');
	});
});

describe('siteNames', () => {
	it('labels every entity tile by position', () => {
		const cfg = parseCityDetail(
			'{"kitchens":[{"id":"k","name":"Pizza","pos":{"x":1,"y":2}}],"depots":[{"id":"d","pos":{"x":3,"y":4}}]}'
		)!;
		const sites = siteNames(cfg);
		expect(sites.get('1,2')).toBe('Pizza (kitchen)');
		expect(sites.get('3,4')).toBe('d (depot)');
	});
});

describe('map and price helpers', () => {
	it('keeps first-seen glyph order', () => {
		expect(distinctGlyphs(['.B.', 'KB,'])).toEqual(['.', 'B', 'K', ',']);
	});
	it('formats prices', () => {
		expect(formatPrice(0)).toBe('Free');
		expect(formatPrice(1200)).toBe('$1,200');
		expect(formatPrice(undefined)).toBe('—');
	});
});

describe('describeTierEffect', () => {
	it('names what each effect changes', () => {
		expect(describeTierEffect({ type: 'reveal_district', district: 'old_town' })).toBe('Reveals the old town district');
		expect(describeTierEffect({ type: 'pave_road', tiles: [{ x: 1, y: 1 }] })).toBe('Paves 1 tile');
		expect(describeTierEffect({ type: 'add_kitchen', entities: [{ id: 'k', name: 'Pharmacy' }, { id: 'j' }] })).toBe(
			'Adds kitchen: Pharmacy, j'
		);
		expect(describeTierEffect({ type: 'upgrade_depot', depot: 'd', charge_slots: 8 })).toBe('Upgrades depot d to 8 charge slots');
		expect(describeTierEffect({ type: 'grant_money', amount: 500 })).toBe('Grants $500');
		expect(describeTierEffect({ type: 'something_new' })).toBe('Something new');
	});
});

describe('flattenSetting', () => {
	it('turns nested settings into dotted leaf rows', () => {
		expect(flattenSetting({ a: { b: 1, c: [1, 2] }, d: true, e: {} })).toEqual([
			{ path: 'a.b', value: '1' },
			{ path: 'a.c', value: '1, 2' },
			{ path: 'd', value: 'yes' },
			{ path: 'e', value: '—' }
		]);
		expect(flattenSetting([{ x: 1 }, { x: 2 }], 'k').map((r) => r.path)).toEqual(['k[0].x', 'k[1].x']);
	});
});

describe('demandCurveRows', () => {
	it('maps day fractions to ticks and flags peaks', () => {
		const rows = demandCurveRows({ day_ticks: 120, peak_threshold: 1.8, demand_curve: [[0, 0.4], [0.3, 2.8]] });
		expect(rows).toEqual([
			{ at: '0%', tick: 0, multiplier: 0.4, peak: false },
			{ at: '30%', tick: 36, multiplier: 2.8, peak: true }
		]);
	});
});
