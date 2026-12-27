import { describe, expect, it } from 'vitest';
import { parkMarkers, terrain, windowCells, type BoardCell, type KnownCells } from './board';

const TYPES: Record<string, string> = { R: 'road', B: 'building', W: 'water', H: 'home', P: 'park', S: 'supercharger' };

/** `?` is a tile hidden by fog. */
function cells(...rows: string[]): KnownCells {
	return rows.map((row, y) => [...row].map((char, x) => (char === '?' ? null : { type: TYPES[char], id: char === 'P' ? `p${x}${y}` : '' })));
}
const at = (map: KnownCells, x: number, y: number) =>
	terrain(map)
		.filter((tile) => tile.x === x && tile.y === y)
		.map(({ piece, turns }) => `${piece}/${turns}`);

describe('terrain', () => {
	it.each([
		['north-south', ['BRB', 'BRB', 'BRB'], 'Road_Straight/0'],
		['east-west', ['BBB', 'RRR', 'BBB'], 'Road_Straight/1'],
		['north-east corner', ['BRB', 'BRR', 'BBB'], 'Road_Corner/0'],
		['north-west corner', ['BRB', 'RRB', 'BBB'], 'Road_Corner/1'],
		['south-west corner', ['BBB', 'RRB', 'BRB'], 'Road_Corner/2'],
		['south-east corner', ['BBB', 'BRR', 'BRB'], 'Road_Corner/3'],
		['tee closed to the south', ['BRB', 'RRR', 'BBB'], 'Road_Tee/0'],
		['tee closed to the west', ['BRB', 'BRR', 'BRB'], 'Road_Tee/3'],
		['crossing', ['BRB', 'RRR', 'BRB'], 'Road_Cross/0'],
		['dead end open to the west', ['BBB', 'RRB', 'BBB'], 'Road_End/1'],
		['next to drivable landmarks', ['BHB', 'BRB', 'BSB'], 'Road_Straight/0'],
		['beside water', ['WRW', 'WRW', 'WRW'], 'Road_Straight/0'],
		['open asphalt', ['BRR', 'BRR', 'BBB'], 'Road_Plain/0']
	])('draws %s', (_, rows, want) => {
		expect(at(cells(...rows), 1, 1)).toEqual([want]);
	});

	it('treats the map edge as a wall', () => {
		expect(at(cells('RR', 'BB'), 0, 0)).toEqual(['Road_End/3']);
	});

	it('claims no kerb next to a hidden tile and draws nothing for it', () => {
		const map = cells('?RB', 'BRB', 'B?B');
		expect(at(map, 1, 1)).toEqual(['Road_Plain/0']);
		expect(at(map, 1, 2)).toEqual([]);
		expect(terrain(map)).toHaveLength(7);
	});

	it('paints one arrow per allowed direction on unmarked road', () => {
		const map = cells('BRB', 'BRB', 'BRB');
		(map[1][1] as BoardCell).allowedDirections = ['south', 'east'];
		expect(at(map, 1, 1)).toEqual(['Road_Plain/0', 'Arrow/2', 'Arrow/3']);
	});

	it('draws an unknown tile type as road', () => {
		const map = cells('BRB', 'BRB', 'BRB');
		(map[1][1] as BoardCell).type = 'bridge';
		expect(at(map, 1, 1)).toEqual(['Road_Straight/0']);
	});
});

describe('windowCells', () => {
	it('places the window on the map and drops off-map cells', () => {
		const nearby = [
			['B', 'B', 'B'],
			['B', 'H', 'R'],
			['B', 'R', 'W']
		].map((row) => row.map((char) => ({ type: TYPES[char], id: '' })));
		const map = windowCells(3, { x: 0, y: 0 }, nearby);
		expect(map.map((row) => row.map((cell) => cell?.type ?? null))).toEqual([
			['home', 'road', null],
			['road', 'water', null],
			[null, null, null]
		]);
	});
});

describe('parkMarkers', () => {
	it('marks only known parks, by visited id', () => {
		expect(parkMarkers(cells('PB', '?P'), new Set(['p11'])).map(({ piece, x, y }) => [piece, x, y])).toEqual([
			['ParkMarker', 0, 0],
			['ParkDone', 1, 1]
		]);
	});
});
