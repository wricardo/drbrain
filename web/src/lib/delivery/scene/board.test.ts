import { describe, expect, it } from 'vitest';
import { boardBox, boardTopPad, normalizeRows, projectTile, SIN, terrain, tileHeight, tileTop, vehiclePiece, type Placement } from './board';

const piecesAt = (map: Placement[], x: number, y: number) =>
	map.filter((tile) => tile.x === x && tile.y === y).map(({ piece, turns }) => (turns === undefined ? piece : `${piece}/${turns}`));

describe('normalizeRows', () => {
	it('restores the site under a car digit and falls back to road', () => {
		const rows = ['1D2', 'K3.', 'hC?'];
		const sites = {
			depots: [{ x: 0, y: 0 }],
			kitchens: [{ x: 0, y: 1 }],
			chargers: [{ x: 2, y: 0 }],
			customers: [{ x: 0, y: 2 }]
		};
		expect(normalizeRows(rows, sites)).toEqual(['DDC', 'K..', 'hC?']);
	});

	it('keeps unexplored tiles and unknown glyphs untouched', () => {
		expect(normalizeRows(['?B,X', '1h..'])).toEqual(['?B,X', '.h..']);
	});
});

describe('terrain', () => {
	it('maps every revealed glyph to its kit pieces', () => {
		const rows = ['DCKH', 'hL,#', 'B.X?'];
		const map = terrain(rows);
		expect(piecesAt(map, 0, 0)).toEqual(['Depot']);
		expect(piecesAt(map, 1, 0)).toEqual(['Charger']);
		expect(piecesAt(map, 2, 0)).toEqual(['Kitchen']);
		expect(piecesAt(map, 3, 0)).toEqual(['House']);
		expect(piecesAt(map, 0, 1)).toEqual(['HouseIdle']);
		expect(piecesAt(map, 1, 1)).toEqual(['Lane', 'LaneMark']);
		expect(piecesAt(map, 3, 1)).toEqual(['Water']);
		expect(piecesAt(map, 0, 2)).toEqual(['Pavement', 'Building_A']);
		expect(piecesAt(map, 2, 2)).toEqual(['Works']);
		expect(piecesAt(map, 3, 2)).toEqual(['Hidden']);
	});

	it('puts centre markings only on straight road runs', () => {
		const map = terrain(['B.B', 'B.B', 'B.B', 'B.B', 'BBB', 'BBB', 'BBBBBBB', '.......', 'BBBBBBB']);
		expect(piecesAt(map, 1, 0)).toEqual(['Road']);
		expect(piecesAt(map, 1, 1)).toEqual(['Road', 'RoadMark/0']);
		expect(piecesAt(map, 1, 2)).toEqual(['Road', 'RoadMark/0']);
		expect(piecesAt(map, 1, 3)).toEqual(['Road']);
		expect(piecesAt(map, 0, 7)).toEqual(['Road']);
		expect(piecesAt(map, 1, 7)).toEqual(['Road', 'RoadMark/1']);
		expect(piecesAt(map, 3, 7)).toEqual(['Road', 'RoadMark/1']);
		expect(piecesAt(map, 6, 7)).toEqual(['Road']);
		// A corner and a crossing are left unmarked.
		const corner = terrain(['B.B', 'B..', 'BBB']);
		expect(piecesAt(corner, 1, 1)).toEqual(['Road']);
		const crossing = terrain(['B.B', 'B.B', '...', 'B.B', 'B.B']);
		expect(piecesAt(crossing, 1, 2)).toEqual(['Road']);
	});

	it('picks building variants from position only, so they never reveal hidden data', () => {
		const once = terrain(Array(6).fill('BBBBBB'));
		const twice = terrain(Array(6).fill('BBBBBB'));
		expect(once).toEqual(twice);
		const variants = new Set(once.filter((p) => p.piece.startsWith('Building')).map((p) => p.piece));
		expect(variants.size).toBeGreaterThan(2);
	});
});

describe('geometry', () => {
	it('projects a tile rectangle with the same maths the overlays use', () => {
		const tile = 20;
		const box = boardBox(34, 25, tile);
		expect(box.width).toBe(680);
		expect(box.height).toBeCloseTo(boardTopPad(tile) + 25 * tile * SIN, 6);
		expect(tileTop(0, tile)).toBeCloseTo(boardTopPad(tile), 6);
		expect(tileTop(2, tile) - tileTop(1, tile)).toBeCloseTo(tileHeight(tile), 6);
		expect(projectTile(0, 0, tile)).toEqual({ x: 10, y: boardTopPad(tile) + tileHeight(tile) / 2 });
		expect(projectTile(3, 4, tile).x).toBe(70);
	});
});

describe('vehiclePiece', () => {
	it.each([
		['scooter', 'Scooter'],
		['van', 'Van'],
		['truck', 'Truck'],
		['cargo_bike', 'Bike'],
		['bike', 'Bike'],
		['future-class', 'Scooter']
	])('draws %s as %s', (className, piece) => {
		expect(vehiclePiece(className)).toBe(piece);
	});
});
