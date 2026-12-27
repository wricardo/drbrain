import { describe, expect, it } from 'vitest';
import { nearestAngle, planMotion, stepDuration, trailStrip, turnsFor, type Move } from './motion';

/** An eastbound drive along row 0. */
const drive = (length: number): Move[] =>
	Array.from({ length }, (_, x) => ({ fromPosition: { x, y: 0 }, toPosition: { x: x + 1, y: 0 } }));
const everywhere = () => true;

describe('planMotion', () => {
	it('animates only the moves not drawn yet', () => {
		const moves = drive(3);
		expect(planMotion({ count: 2, resetCount: 0 }, { moves, resetCount: 0 }, everywhere, false)).toEqual([moves[2]]);
		expect(planMotion({ count: 0, resetCount: 0 }, { moves, resetCount: 0 }, everywhere, false)).toEqual(moves);
	});

	it('does nothing when the same update arrives twice', () => {
		expect(planMotion({ count: 3, resetCount: 0 }, { moves: drive(3), resetCount: 0 }, everywhere, false)).toEqual([]);
	});

	it.each([
		['on first load', null, 3, 0, false],
		['after a reset', { count: 3, resetCount: 0 }, 0, 1, false],
		['after a reset followed by as many moves', { count: 3, resetCount: 0 }, 3, 1, false],
		['past the bulk-move maximum', { count: 0, resetCount: 0 }, 51, 0, false],
		['when animation is off', { count: 2, resetCount: 0 }, 3, 0, true]
	])('snaps %s', (_, shown, count, resetCount, instant) => {
		expect(planMotion(shown, { moves: drive(count), resetCount }, everywhere, instant)).toBe('snap');
	});

	it('snaps rather than driving in from a tile fog has hidden again', () => {
		const visible = ({ x }: { x: number }) => x >= 2;
		expect(planMotion({ count: 0, resetCount: 0 }, { moves: drive(4), resetCount: 0 }, visible, false)).toBe('snap');
		expect(planMotion({ count: 3, resetCount: 0 }, { moves: drive(4), resetCount: 0 }, visible, false)).toHaveLength(1);
	});
});

describe('stepDuration', () => {
	it('finishes the largest queue in a few seconds and never dawdles', () => {
		expect(stepDuration(1)).toBe(160);
		let total = 0;
		for (let remaining = 50; remaining > 0; remaining--) total += stepDuration(remaining);
		expect(total).toBeLessThan(4000);
	});
});

describe('headings', () => {
	it('uses counter-clockwise quarter turns from north', () => {
		const from = { x: 5, y: 5 };
		expect([{ x: 5, y: 4 }, { x: 4, y: 5 }, { x: 5, y: 6 }, { x: 6, y: 5 }].map((to) => turnsFor(from, to))).toEqual([0, 1, 2, 3]);
	});

	it('turns from east to north through a quarter turn, not three', () => {
		const east = (3 * Math.PI) / 2;
		expect(nearestAngle(east, 0) - east).toBeCloseTo(Math.PI / 2);
	});
});

describe('trailStrip', () => {
	it.each([
		[{ x: 1, y: 1 }, { x: 2, y: 1 }],
		[{ x: 1, y: 1 }, { x: 1, y: 2 }]
	])('is the same strip driven either way', (a, b) => {
		const there = trailStrip({ fromPosition: a, toPosition: b });
		expect(trailStrip({ fromPosition: b, toPosition: a })).toEqual(there);
		// The strip runs from its tile towards the other one.
		const other = there.x === a.x && there.y === a.y ? b : a;
		expect(turnsFor(there, other)).toBe(there.turns);
	});
});
