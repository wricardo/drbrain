import { describe, expect, it } from 'vitest';
import type { SessionSummary } from './api';
import {
	emptyMetrics,
	fleetByClass,
	fleetClassLabel,
	fleetTotal,
	latestSeriesMax,
	latestSeriesTotal,
	latestSeriesValue,
	MAX_SESSIONS,
	DECISION_CHARTS,
	MONEY_CHARTS,
	OPERATING_CHARTS,
	ORDER_CHARTS,
	OVERVIEW_CHARTS,
	selectionFromParam,
	sessionLabel
} from './analytics';
import { formatDuration } from './analytics-format';

function save(id: string, overrides: Partial<SessionSummary> = {}): SessionSummary {
	return {
		id,
		createdAt: '2026-01-01T00:00:00Z',
		displayName: '',
		tick: 0,
		speed: 0,
		money: 0,
		reputation: 3,
		deliveries: 0,
		loaded: false,
		ownerDisplayName: 'Guest',
		ownerHandle: null,
		mine: false,
		...overrides
	} as SessionSummary;
}

describe('analytics labels', () => {
	it('names your city, a known owner, and a guest', () => {
		expect(sessionLabel(save('aaaaaaaaaaaa', { mine: true }))).toBe('Your city');
		expect(sessionLabel(save('aaaaaaaaaaaa', { ownerDisplayName: 'Ada' }))).toBe('Ada’s city');
		expect(sessionLabel(save('123456789abc'))).toBe('City …789abc');
	});

	it('prefers the session name over ownership and owner name', () => {
		expect(
			sessionLabel(save('aaaaaaaaaaaa', { displayName: 'Scooter only', mine: true }))
		).toBe('Scooter only');
		expect(
			sessionLabel(
				save('aaaaaaaaaaaa', { displayName: 'Van rush', ownerDisplayName: 'Ada' })
			)
		).toBe('Van rush');
	});

	it('selects nothing without a sessions parameter', () => {
		expect(selectionFromParam(null)).toEqual([]);
		expect(selectionFromParam('')).toEqual([]);
	});

	it('parses the sessions parameter, ignoring blanks and duplicates', () => {
		expect(selectionFromParam(' a, b ,,a,c ')).toEqual(['a', 'b', 'c']);
	});

	it('caps the parsed selection', () => {
		expect(selectionFromParam('a,b,c,d', 2)).toEqual(['a', 'b']);
		expect(selectionFromParam('a,b,c,d,e,f,g')).toHaveLength(MAX_SESSIONS);
	});
});

describe('analytics chart coverage', () => {
	it('charts every metric exactly once across the play-screen groups', () => {
		const metrics = [...OVERVIEW_CHARTS, ...ORDER_CHARTS, ...MONEY_CHARTS, ...OPERATING_CHARTS, ...DECISION_CHARTS].map(
			(c) => c.metric
		);
		expect([...metrics].sort()).toEqual(Object.keys(emptyMetrics()).sort());
		expect(new Set(metrics).size).toBe(metrics.length);
	});
});

describe('analytics headings', () => {
	it('sums counters but takes the highest latest value for levels', () => {
		const series = (a: number, b: number) => [
			{ sessionId: 's1', cityId: 'city', points: [{ tick: 1, value: a }] },
			{ sessionId: 's2', cityId: 'city', points: [{ tick: 1, value: b }] }
		];
		const total = {
			metric: 'DELIVERIES' as const,
			id: 'deliveries',
			title: 'Deliveries',
			description: ''
		};
		const level = { ...total, id: 'streak', metric: 'STREAK' as const, level: true };
		expect(latestSeriesTotal(series(3, 4))).toBe(7);
		expect(latestSeriesMax(series(3, 4))).toBe(4);
		expect(latestSeriesValue(total, series(3, 4))).toBe(7);
		expect(latestSeriesValue(level, series(3, 4))).toBe(4);
	});

	it('marks every per-tick level chart, and no cumulative counter', () => {
		const levels = [...OVERVIEW_CHARTS, ...ORDER_CHARTS, ...MONEY_CHARTS, ...OPERATING_CHARTS, ...DECISION_CHARTS]
			.filter((c) => c.level)
			.map((c) => c.metric)
			.sort();
		expect(levels).toEqual([
			'MONEY',
			'NET_WORTH',
			'ORDERS_CARRYING',
			'ORDERS_OPEN',
			'ORDERS_UNASSIGNED',
			'REPUTATION',
			'SCORE',
			'STREAK'
		]);
	});
});

describe('fleet census grouping', () => {
	it('labels the total and prettifies class keys', () => {
		expect(fleetClassLabel('')).toBe('All vehicles');
		expect(fleetClassLabel('scooter')).toBe('Scooter');
		expect(fleetClassLabel('cargo_bike')).toBe('Cargo bike');
	});

	it('splits the total from per-class series, sorted by class', () => {
		const rows = [
			{ sessionId: 's1', cityId: 'city', carClass: 'van', points: [{ tick: 1, value: 1 }] },
			{ sessionId: 's1', cityId: 'city', carClass: '', points: [{ tick: 1, value: 3 }] },
			{ sessionId: 's1', cityId: 'city', carClass: 'scooter', points: [{ tick: 1, value: 2 }] }
		];
		expect(fleetTotal(rows)).toEqual([
			{ sessionId: 's1', cityId: 'city', points: [{ tick: 1, value: 3 }] }
		]);
		const classes = fleetByClass(rows);
		expect(classes.map((c) => c.carClass)).toEqual(['scooter', 'van']);
		expect(classes[0].label).toBe('Scooter');
		expect(classes[1].series[0].points[0].value).toBe(1);
	});
});

describe('formatDuration', () => {
	it('formats seconds, minutes and hours compactly', () => {
		expect(formatDuration(0)).toBe('0s');
		expect(formatDuration(45.4)).toBe('45s');
		expect(formatDuration(65)).toBe('1m 05s');
		expect(formatDuration(3600)).toBe('1h 00m');
		expect(formatDuration(7325)).toBe('2h 02m');
	});

	it('never shows a negative duration', () => {
		expect(formatDuration(-12)).toBe('0s');
	});
});
