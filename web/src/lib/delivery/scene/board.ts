import type { Placement } from '$lib/board3d/scene';

export type { Placement };

/**
 * Delivery's 3D board is an orthographic, north-up projection of the city grid at 65 degrees.
 * A tile's ground rectangle is always TILE wide and TILE * SIN tall in screen pixels, so the
 * existing HTML overlays (rings, badges, route, build preview) can be positioned with these
 * helpers and line up with the 3D tiles without reading the camera back.
 */
export const PITCH_DEG = 65;
export const PITCH = (PITCH_DEG * Math.PI) / 180;
export const SIN = Math.sin(PITCH);
export const COS = Math.cos(PITCH);
/** Tile edge in world units, matching `tools/asset_kit.py` (1 tile = 4 m). */
export const TILE_WORLD = 4;
/** Tallest kit piece in world units (Building_D is 4.7 m); matches the tallest piece in the GLB. */
export const MAX_PIECE_HEIGHT = 4.8;
/** Vertical allowance above the first tile row for building tops, in tile widths. */
export const TOP_PAD = (MAX_PIECE_HEIGHT * COS) / TILE_WORLD + 0.12;

export type Site = { x: number; y: number };
export type CitySites = { depots?: readonly Site[]; chargers?: readonly Site[]; kitchens?: readonly Site[]; customers?: readonly Site[] };

export type VehiclePiece = 'Van' | 'Truck' | 'Scooter' | 'Bike';
export const BUILDINGS = ['Building_A', 'Building_B', 'Building_C', 'Building_D', 'Building_E'] as const;
export const KIT_PIECES = [
	'Road',
	'Hidden',
	'RoadMark',
	'Lane',
	'LaneMark',
	'Ground',
	'Water',
	'Pavement',
	...BUILDINGS,
	'Depot',
	'Charger',
	'Kitchen',
	'House',
	'HouseIdle',
	'Works',
	'Van',
	'Truck',
	'Scooter',
	'Bike'
] as const;

/** Pixels above the first tile row reserved for buildings that rise behind it. */
export function boardTopPad(tile: number): number {
	return tile * TOP_PAD;
}

/** Ground rectangle height of one tile, in screen pixels. */
export function tileHeight(tile: number): number {
	return tile * SIN;
}

/** Top of a tile's ground rectangle, relative to the board box. */
export function tileTop(y: number, tile: number): number {
	return boardTopPad(tile) + y * tileHeight(tile);
}

/** The whole board box in CSS pixels. */
export function boardBox(width: number, height: number, tile: number): { width: number; height: number } {
	return { width: width * tile, height: boardTopPad(tile) + height * tileHeight(tile) };
}

/** Centre of a tile's ground rectangle, in board pixels. */
export function projectTile(x: number, y: number, tile: number): { x: number; y: number } {
	return { x: (x + 0.5) * tile, y: tileTop(y, tile) + tileHeight(tile) / 2 };
}

const DIGIT = /^[1-9]$/;

/**
 * Cars are drawn as digits 1-9 over their tile, hiding the terrain beneath. The snapshot still
 * names every site, so restoring the site glyph keeps the terrain stable while cars move.
 */
export function normalizeRows(rows: readonly string[], sites: CitySites = {}): string[] {
	const under = new Map<string, string>();
	for (const site of sites.chargers ?? []) under.set(`${site.x},${site.y}`, 'C');
	for (const site of sites.depots ?? []) under.set(`${site.x},${site.y}`, 'D');
	for (const site of sites.kitchens ?? []) under.set(`${site.x},${site.y}`, 'K');
	for (const site of sites.customers ?? []) under.set(`${site.x},${site.y}`, 'h');
	return rows.map((row, y) =>
		[...row]
			.map((ch, x) => (DIGIT.test(ch) ? (under.get(`${x},${y}`) ?? '.') : ch))
			.join('')
	);
}

function roadAt(rows: readonly string[], x: number, y: number): boolean {
	return rows[y]?.[x] === '.';
}

/** Turns for a straight road's centre marking: 0 north-south, 1 east-west. */
function markTurns(rows: readonly string[], x: number, y: number): number | null {
	const north = roadAt(rows, x, y - 1);
	const south = roadAt(rows, x, y + 1);
	const east = roadAt(rows, x + 1, y);
	const west = roadAt(rows, x - 1, y);
	if (north && south && !east && !west) return 0;
	if (east && west && !north && !south) return 1;
	return null;
}

/** Kit pieces for every revealed tile. Unexplored '?' and unknown glyphs produce nothing. */
export function terrain(rows: readonly string[]): Placement[] {
	const out: Placement[] = [];
	rows.forEach((row, y) =>
		[...row].forEach((ch, x) => {
			switch (ch) {
				case '.': {
					out.push({ piece: 'Road', x, y });
					const turns = markTurns(rows, x, y);
					if (turns !== null) out.push({ piece: 'RoadMark', x, y, turns });
					break;
				}
				case 'L':
					out.push({ piece: 'Lane', x, y }, { piece: 'LaneMark', x, y });
					break;
				case ',':
					out.push({ piece: 'Ground', x, y });
					break;
				case '#':
					out.push({ piece: 'Water', x, y });
					break;
				case 'B': {
					// Position only, so the skyline never leaks hidden map data.
					const key = (Math.imul(x, 73856093) ^ Math.imul(y, 19349663)) >>> 3;
					out.push({ piece: 'Pavement', x, y }, { piece: BUILDINGS[key % BUILDINGS.length], x, y });
					break;
				}
				case 'D':
					out.push({ piece: 'Depot', x, y });
					break;
				case 'C':
					out.push({ piece: 'Charger', x, y });
					break;
				case 'K':
					out.push({ piece: 'Kitchen', x, y });
					break;
				case 'H':
					out.push({ piece: 'House', x, y });
					break;
				case 'h':
					out.push({ piece: 'HouseIdle', x, y });
					break;
				case 'X':
					out.push({ piece: 'Works', x, y });
					break;
				case '?':
					out.push({ piece: 'Hidden', x, y });
					break;
				case ' ':
					break;
				default:
					// A digit should have been normalized already; treat any leftover as road.
					out.push({ piece: 'Road', x, y });
			}
		})
	);
	return out;
}

/** Which kit vehicle stands in for a car class; unknown classes fall back like the 2D sprites do. */
export function vehiclePiece(className: string): VehiclePiece {
	const name = className.toLowerCase();
	if (name.includes('bike')) return 'Bike';
	if (name.includes('truck')) return 'Truck';
	if (name.includes('van')) return 'Van';
	return 'Scooter';
}
