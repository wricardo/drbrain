import { dimTint } from '$lib/board3d/tint';
import type { Direction, GameState, LevelView, MoveEvent } from '../types';
import { PORTAL_COLORS, tileKind } from '../tower';

export type Placement = { piece: string; x: number; y: number; turns?: number; tint?: number };

export type MazesSceneView = {
	/** The level to draw: the miner's own (live) or a remembered one. */
	view: LevelView;
	remembered: boolean;
	game: GameState;
	lastEvent: MoveEvent | null;
	bumpKey: number;
	/** Direction while replaying; null lets lastEvent decide, like the 2D board. */
	facing: Direction | null;
};

/** Counter-clockwise quarter turns from north. */
export const DIRECTION_RADIANS: Record<Direction, number> = {
	UP: 0,
	LEFT: Math.PI / 2,
	DOWN: Math.PI,
	RIGHT: (3 * Math.PI) / 2
};

const LOCK_TINT: Record<string, number> = { a: 0x0891b2, b: 0xe11d48, c: 0x4d7c0f };
const PORTAL_TINT: Record<string, number> = Object.fromEntries(
	Object.entries(PORTAL_COLORS).map(([glyph, color]) => [glyph, parseInt(color.ring.slice(1), 16)])
);

export function levelSize(rows: string[]): { width: number; height: number } {
	return { width: rows.reduce((width, row) => Math.max(width, row.length), 0), height: rows.length };
}

export function lockTint(letter: string): number {
	return LOCK_TINT[letter.toLowerCase()] ?? 0x5a3fa0;
}

/**
 * Kit pieces for the level. In Mazes `.` is void (not walkable), while `o` and every special
 * glyph are walkable tiles: only walkable cells get a floor tile, so void reads as a gap.
 */
export function terrain(view: LevelView, keysHeld: ReadonlySet<string>): Placement[] {
	const out: Placement[] = [];
	view.rows.forEach((row, y) =>
		[...row].forEach((glyph, x) => {
			const kind = tileKind(glyph);
			if (kind === 'void') return;
			out.push({ piece: (x + y) % 2 === 0 ? 'Floor_A' : 'Floor_B', x, y });
			switch (kind) {
				case 'stone':
					return;
				case 'start':
					out.push({ piece: 'Start', x, y });
					return;
				case 'finish':
					out.push({ piece: 'Finish', x, y });
					return;
				case 'up':
					out.push({ piece: 'StairsUp', x, y });
					return;
				case 'down':
					out.push({ piece: 'StairsDown', x, y });
					return;
				case 'portal':
					out.push({ piece: `Portal_${glyph}`, x, y, tint: PORTAL_TINT[glyph] ?? 0x94a3b8 });
					return;
				case 'key': {
					const tint = lockTint(glyph);
					out.push({ piece: 'Key', x, y, tint: keysHeld.has(glyph.toLowerCase()) ? dimTint(tint, 0.35) : tint });
					return;
				}
				case 'door': {
					const letter = glyph.toLowerCase();
					out.push({ piece: keysHeld.has(letter) ? 'DoorOpen' : 'DoorClosed', x, y, tint: lockTint(letter) });
					return;
				}
			}
		})
	);
	return out;
}

/** Trail dots on the viewed level; remembered levels keep the route the miner took through them. */
export function trail(view: LevelView, game: GameState): Placement[] {
	const seen = new Set<string>();
	const out: Placement[] = [];
	for (const p of game.path) {
		const key = `${p.level}:${p.x},${p.y}`;
		if (p.level !== view.level || seen.has(key)) continue;
		seen.add(key);
		out.push({ piece: 'Trail', x: p.x, y: p.y });
	}
	return out;
}

export function here(view: LevelView, game: GameState, remembered: boolean): boolean {
	return !remembered && game.pos.level === view.level;
}

/** True while the latest move was rejected and its bump should show. */
export function blocked(view: LevelView, game: GameState, remembered: boolean, lastEvent: MoveEvent | null): boolean {
	return here(view, game, remembered) && !!lastEvent && lastEvent.blocked && lastEvent.move === game.moves;
}

/** A red ring around the miner tile when the last move was rejected. */
export function markers(view: LevelView, game: GameState, remembered: boolean, lastEvent: MoveEvent | null): Placement[] {
	return blocked(view, game, remembered, lastEvent) ? [{ piece: 'Ring', x: game.pos.x, y: game.pos.y }] : [];
}

export type Token = { x: number; y: number; heading: number; scale: number };

/** The miner, hidden on a remembered level or when the viewed level is not the miner's. */
export function token(
	view: LevelView,
	game: GameState,
	remembered: boolean,
	lastEvent: MoveEvent | null,
	facing: Direction | null
): Token | null {
	if (!here(view, game, remembered)) return null;
	const face = facing ?? lastEvent?.direction ?? 'UP';
	const under = tileKind(view.rows[game.pos.y]?.[game.pos.x] ?? '.');
	const onStairs = under === 'up' || under === 'down';
	return { x: game.pos.x, y: game.pos.y, heading: DIRECTION_RADIANS[face], scale: onStairs ? 0.7 : 1 };
}
