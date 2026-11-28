import { describe, expect, it } from 'vitest';
import { buildSchema, parse, validate } from 'graphql';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { PROGRESS_QUERY } from './queries';
import {
	emptyProgress,
	formatProgressValue,
	latestMove,
	latestValue,
	PROGRESS_CHARTS,
	toSeriesInput,
	type ProgressSeries
} from './progress';

const rows: ProgressSeries[] = [
	{
		sessionId: 'ab12',
		points: [
			{ move: 0, value: 0 },
			{ move: 40, value: 3 },
			// The engine keeps TotalMoves climbing across a reset while the
			// attempt counter drops back to zero on the marker row.
			{ move: 41, value: 0 },
			{ move: 90, value: 2 }
		]
	},
	{ sessionId: 'cd34', points: [{ move: 0, value: 1 }] }
];

describe('tesla progress helpers', () => {
	it('reshapes a server series onto the shared tick axis, keeping the reset dip', () => {
		const [first] = toSeriesInput(rows);
		expect(first.sessionId).toBe('ab12');
		expect(first.points).toEqual([
			{ tick: 0, value: 0 },
			{ tick: 40, value: 3 },
			{ tick: 41, value: 0 },
			{ tick: 90, value: 2 }
		]);
	});

	it('reads the newest level and the window bound across sessions', () => {
		expect(latestValue(rows)).toBe(2);
		expect(latestMove(rows)).toBe(90);
		expect(latestValue([])).toBe(0);
		expect(latestMove([])).toBe(0);
	});

	it('offers a cumulative total-moves series beside the per-attempt ones', () => {
		// TOTAL_MOVES is the axis value itself: it must climb past a reset while
		// MOVES_SINCE_RESET returns to zero at the same move.
		expect(PROGRESS_CHARTS.map((c) => c.metric)).toContain('TOTAL_MOVES');
		const total = PROGRESS_CHARTS.find((c) => c.metric === 'TOTAL_MOVES')!;
		expect(total.perAttempt).toBeFalsy();
	});

	it('formats whole counters and starts every metric empty', () => {
		expect(formatProgressValue(1234.4)).toBe('1,234');
		expect(emptyProgress()).toEqual({ TOTAL_MOVES: [], RESETS: [], PARKS_SINCE_RESET: [], MOVES_SINCE_RESET: [] });
	});
});

describe('progress query', () => {
	// The query is hand-written: nothing else checks it against the schema, so a
	// renamed field would fail only in the browser.
	it('validates against the canonical schema', () => {
		const schema = buildSchema(
			readFileSync(resolve(process.cwd(), '../graph/schema.graphqls'), 'utf8')
		);
		expect(validate(schema, parse(PROGRESS_QUERY))).toEqual([]);
	});
});
