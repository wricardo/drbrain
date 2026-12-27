import { describe, expect, it } from 'vitest';
import type { GameState, LevelView, MoveEvent } from '../types';
import { DIRECTION_RADIANS, blocked, levelSize, lockTint, markers, terrain, token, trail } from './board';
import { dimTint } from '$lib/board3d/tint';

const view = (over: Partial<LevelView> = {}): LevelView => ({
	level: 0,
	levelCount: 2,
	rows: ['So.F', 'oaA2', 'oU2D'],
	portals: [],
	keys: [],
	doors: [],
	...over
});

const game = (over: Partial<GameState> = {}): GameState => ({
	pos: { level: 0, x: 1, y: 1 },
	moves: 3,
	status: 'PLAYING',
	lossReason: null,
	path: [
		{ level: 0, x: 0, y: 0 },
		{ level: 0, x: 1, y: 0 },
		{ level: 0, x: 1, y: 1 }
	],
	keysHeld: [],
	...over
});

const blockedEvent: MoveEvent = {
	move: 3,
	direction: 'LEFT',
	from: { level: 0, x: 1, y: 1 },
	stepped: { level: 0, x: 1, y: 1 },
	to: { level: 0, x: 1, y: 1 },
	blocked: true,
	via: 'NONE',
	collectedKey: null,
	status: 'PLAYING',
	lossReason: null
};

describe('level sizing', () => {
	it('takes the widest row and the row count', () => {
		expect(levelSize(['So..', 'oUo.', '2..2'])).toEqual({ width: 4, height: 3 });
		expect(levelSize(['S.'])).toEqual({ width: 2, height: 1 });
	});
});

describe('terrain', () => {
	it('paints a checked floor for walkable tiles only and one piece per special tile', () => {
		const pieces = terrain(view(), new Set());
		const at = (x: number, y: number) =>
			pieces
				.filter((p) => p.x === x && p.y === y)
				.map((p) => p.piece)
				.sort();

		expect(at(0, 0)).toEqual(['Floor_A', 'Start']);
		expect(at(1, 0)).toEqual(['Floor_B']);
		expect(at(2, 0)).toEqual([]);
		expect(at(3, 0)).toEqual(['Finish', 'Floor_B']);
		expect(at(1, 1)).toEqual(['Floor_A', 'Key']);
		expect(at(2, 1)).toEqual(['DoorClosed', 'Floor_B']);
		expect(at(3, 1)).toEqual(['Floor_A', 'Portal_2']);
		expect(at(1, 2)).toEqual(['Floor_B', 'StairsUp']);
		expect(at(3, 2)).toEqual(['Floor_B', 'StairsDown']);
		expect(pieces.filter((p) => p.piece === 'Floor_A' || p.piece === 'Floor_B')).toHaveLength(11);
	});

	it('tints portals by their digit and locks by their letter', () => {
		const pieces = terrain(view(), new Set());
		expect(pieces.find((p) => p.piece === 'Portal_2')?.tint).toBe(0xfacc15);
		expect(pieces.find((p) => p.piece === 'Key')?.tint).toBe(lockTint('a'));
		expect(pieces.find((p) => p.piece === 'DoorClosed')?.tint).toBe(lockTint('a'));
	});

	it('dims a held key and opens its matching door', () => {
		const pieces = terrain(view(), new Set(['a']));
		expect(pieces.find((p) => p.piece === 'Key')?.tint).toBe(dimTint(lockTint('a'), 0.35));
		expect(pieces.some((p) => p.piece === 'DoorOpen' && p.x === 2 && p.y === 1)).toBe(true);
		expect(pieces.some((p) => p.piece === 'DoorClosed')).toBe(false);
	});
});

describe('trail and miner', () => {
	it('dedupes the path onto the viewed level only', () => {
		const path = [
			{ level: 0, x: 0, y: 0 },
			{ level: 0, x: 0, y: 0 },
			{ level: 0, x: 1, y: 0 },
			{ level: 1, x: 2, y: 2 }
		];
		expect(trail(view(), game({ path }))).toEqual([
			{ piece: 'Trail', x: 0, y: 0 },
			{ piece: 'Trail', x: 1, y: 0 }
		]);
		expect(trail(view({ level: 1, rows: ['..'] }), game({ path }))).toEqual([{ piece: 'Trail', x: 2, y: 2 }]);
	});

	it('shows the miner with its heading, scaled on stairs, and hides it on remembered levels', () => {
		const player = token(view(), game(), false, null, null);
		expect(player).toEqual({ x: 1, y: 1, heading: DIRECTION_RADIANS.UP, scale: 1 });
		const onStairs = token(view(), game({ pos: { level: 0, x: 1, y: 2 } }), false, null, 'LEFT');
		expect(onStairs).toEqual({ x: 1, y: 2, heading: DIRECTION_RADIANS.LEFT, scale: 0.7 });
		expect(token(view(), game(), true, null, null)).toBeNull();
		expect(token(view({ level: 1, rows: ['..'] }), game(), false, null, null)).toBeNull();
	});
});

describe('blocked moves', () => {
	it('rings the miner only while the latest move was rejected', () => {
		expect(blocked(view(), game(), false, blockedEvent)).toBe(true);
		expect(markers(view(), game(), false, blockedEvent)).toEqual([{ piece: 'Ring', x: 1, y: 1 }]);
		expect(markers(view(), game({ moves: 5 }), false, blockedEvent)).toEqual([]);
		expect(markers(view(), game(), true, blockedEvent)).toEqual([]);
	});
});
