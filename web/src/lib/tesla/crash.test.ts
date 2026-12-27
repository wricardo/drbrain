import { describe, expect, it } from 'vitest';
import { crashDirections, crashSite, crashWarning, isOlderState, lossReason } from './crash';

// 3x3 map: water above the car, building to the right, road elsewhere.
const grid = [
	['road', 'water', 'road'],
	['road', 'road', 'building'],
	['road', 'road', 'road']
].map((row) => row.map((type) => ({ type })));
const cellAt = (x: number, y: number) => grid[y]?.[x];

describe('crashDirections', () => {
	it('flags water and buildings next to the car', () => {
		expect(crashDirections({ x: 1, y: 1 }, cellAt, 3)).toEqual({ UP: 'water', RIGHT: 'building' });
	});

	it('flags the map edge when the size is known', () => {
		expect(crashDirections({ x: 0, y: 2 }, cellAt, 3)).toEqual({ DOWN: 'edge', LEFT: 'edge' });
	});

	it('never flags tiles the client cannot see', () => {
		expect(crashDirections({ x: 1, y: 1 }, () => undefined, null)).toEqual({});
		expect(crashDirections(null, cellAt, 3)).toEqual({});
	});

	it('describes the warning', () => {
		expect(crashWarning('building')).toBe('would crash into building');
		expect(crashWarning('edge')).toBe('would crash off the edge of the map');
	});
});

describe('lossReason', () => {
	const lost = (message: string, battery = 5) => ({ gameOver: true, victory: false, battery, message });
	const crash = 'You crashed into a wall! Game Over! [Hit: boundary at (3,-1)]';

	it('tells the three ways to lose apart', () => {
		expect(lossReason(lost(crash))).toBe('crash');
		expect(lossReason(lost('Stranded with no battery! Game Over!', 0))).toBe('battery');
		expect(lossReason(lost('Max move attempts exceeded! Game Over! [used 451 moves, limit 450]'))).toBe('limit');
	});

	it('is null while running or won', () => {
		expect(lossReason({ ...lost(crash), gameOver: false })).toBeNull();
		expect(lossReason({ ...lost(''), victory: true })).toBeNull();
	});

	it('finds crashes past the north and west edges', () => {
		expect(crashSite(crash)).toEqual({ x: 3, y: -1 });
		expect(crashSite("Can't move there! [direction up not allowed]")).toBeNull();
	});
});

describe('isOlderState', () => {
	it('drops late updates but accepts repeats and resets', () => {
		const current = { totalMoves: 8, resetCount: 1 };
		expect(isOlderState({ totalMoves: 7, resetCount: 1 }, current)).toBe(true);
		expect(isOlderState({ totalMoves: 8, resetCount: 0 }, current)).toBe(true);
		expect(isOlderState(current, current)).toBe(false);
		expect(isOlderState({ totalMoves: 8, resetCount: 2 }, current)).toBe(false);
		expect(isOlderState(current, null)).toBe(false);
	});
});
