import type { Direction } from '../crash';

export type Position = { x: number; y: number };
export type BoardCell = { type: string; id: string; allowedDirections?: string[] };
/** Row-major map; `null` is a tile the server has not shown us (fog). */
export type KnownCells = (BoardCell | null)[][];

export type TerrainPiece =
	| 'Road_Plain'
	| 'Road_Straight'
	| 'Road_Corner'
	| 'Road_Tee'
	| 'Road_Cross'
	| 'Road_End'
	| 'Arrow'
	| 'Home'
	| 'Charger'
	| 'Park'
	| 'Building_A'
	| 'Building_B'
	| 'Building_C'
	| 'Building_D'
	| 'Water';

/** `turns` are counter-clockwise quarter turns from north. */
export type Placement<P extends string = string> = { piece: P; x: number; y: number; turns: number };

export const TURNS: Record<Direction, number> = { UP: 0, LEFT: 1, DOWN: 2, RIGHT: 3 };
const CARDINAL_TURNS: Record<string, number> = { north: 0, west: 1, south: 2, east: 3 };

// Open sides of each unrotated road piece as north-east-south-west bits.
const ROADS: [TerrainPiece, number][] = [
	['Road_Straight', 0b1010],
	['Road_Corner', 0b1100],
	['Road_Tee', 0b1101],
	['Road_Cross', 0b1111],
	['Road_End', 0b1000]
];
const BUILDINGS: TerrainPiece[] = ['Building_A', 'Building_B', 'Building_C', 'Building_D', 'Building_A', 'Building_B', 'Building_C'];

/**
 * Places the fog window on the map. Off-map cells arrive as buildings, so everything
 * outside the map is dropped.
 */
export function windowCells(size: number, center: Position, nearby: BoardCell[][]): KnownCells {
	const cells: KnownCells = Array.from({ length: size }, () => new Array<BoardCell | null>(size).fill(null));
	const radius = (nearby.length - 1) / 2;
	nearby.forEach((row, iy) =>
		row.forEach((cell, ix) => {
			const x = center.x - radius + ix;
			const y = center.y - radius + iy;
			if (x >= 0 && y >= 0 && x < size && y < size) cells[y][x] = cell;
		})
	);
	return cells;
}

/** True or false when known; undefined when fog hides the tile. The map edge is a wall. */
function drivable(cells: KnownCells, x: number, y: number): boolean | undefined {
	const row = cells[y];
	if (!row || x < 0 || x >= row.length) return false;
	const cell = row[x];
	return cell ? cell.type !== 'building' && cell.type !== 'water' : undefined;
}

function road(cells: KnownCells, x: number, y: number): [TerrainPiece, number] {
	const sides = [drivable(cells, x, y - 1), drivable(cells, x + 1, y), drivable(cells, x, y + 1), drivable(cells, x - 1, y)];
	// A kerb next to a hidden tile would claim there is a wall.
	if (sides.includes(undefined)) return ['Road_Plain', 0];
	for (const dx of [-1, 1]) {
		for (const dy of [-1, 1]) {
			// Open asphalt: junctions on every tile would look like a grid of crossings.
			if (drivable(cells, x + dx, y) && drivable(cells, x, y + dy) && drivable(cells, x + dx, y + dy)) return ['Road_Plain', 0];
		}
	}
	const mask = sides.reduce((bits, open) => (bits << 1) | (open ? 1 : 0), 0);
	for (const [piece, base] of ROADS) {
		for (let turns = 0; turns < 4; turns++) {
			// A counter-clockwise turn moves the east side to the north.
			if ((((base << turns) | (base >> (4 - turns))) & 0b1111) === mask) return [piece, turns];
		}
	}
	return ['Road_Plain', 0];
}

/** Kit pieces for every known tile. Hidden tiles produce nothing. */
export function terrain(cells: KnownCells): Placement<TerrainPiece>[] {
	const out: Placement<TerrainPiece>[] = [];
	cells.forEach((row, y) =>
		row.forEach((cell, x) => {
			if (!cell) return;
			switch (cell.type) {
				case 'building': {
					// Depends on position only, so variety reveals nothing about the map.
					const key = (Math.imul(x, 73856093) ^ Math.imul(y, 19349663)) >>> 3;
					out.push({ piece: BUILDINGS[key % 7], x, y, turns: Math.floor(key / 7) % 4 });
					return;
				}
				case 'home':
					out.push({ piece: 'Home', x, y, turns: 0 });
					return;
				case 'supercharger':
					out.push({ piece: 'Charger', x, y, turns: 0 });
					return;
				case 'park':
					out.push({ piece: 'Park', x, y, turns: 0 });
					return;
				case 'water':
					out.push({ piece: 'Water', x, y, turns: 0 });
					return;
			}
			const directions = cell.allowedDirections ?? [];
			if (directions.length === 0) {
				const [piece, turns] = road(cells, x, y);
				out.push({ piece, x, y, turns });
				return;
			}
			out.push({ piece: 'Road_Plain', x, y, turns: 0 });
			for (const direction of directions) {
				if (direction in CARDINAL_TURNS) out.push({ piece: 'Arrow', x, y, turns: CARDINAL_TURNS[direction] });
			}
		})
	);
	return out;
}

/** A star on each known park, or a check mark once it has been visited. */
export function parkMarkers(cells: KnownCells, visited: ReadonlySet<string>): Placement<'ParkMarker' | 'ParkDone'>[] {
	const out: Placement<'ParkMarker' | 'ParkDone'>[] = [];
	cells.forEach((row, y) =>
		row.forEach((cell, x) => {
			if (cell?.type === 'park') out.push({ piece: visited.has(cell.id) ? 'ParkDone' : 'ParkMarker', x, y, turns: 0 });
		})
	);
	return out;
}
