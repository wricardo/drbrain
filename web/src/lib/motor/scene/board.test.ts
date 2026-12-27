import { describe, expect, it } from 'vitest';
import type { GameMap, StepEvent, VMState } from '../types';
import { blocked, FACING_RADIANS, FACING_TURNS, lockTint, markers, terrain, token, trail } from './board';
import { dimTint } from '$lib/board3d/tint';

const map = (over: Partial<GameMap> = {}): GameMap => ({
	id: 'tiles',
	name: 'Tiles',
	description: '',
	difficulty: 'easy',
	builtin: false,
	status: 'PUBLISHED',
	ownedByMe: false,
	width: 4,
	height: 2,
	layout: ['>U/*', '....'],
	start: { x: 0, y: 0 },
	startFacing: 'RIGHT',
	rocks: [],
	treats: [{ x: 3, y: 0 }],
	conveyors: [{ pos: { x: 1, y: 0 }, dir: 'UP' }],
	mirrors: [{ pos: { x: 2, y: 0 }, slash: true }],
	keys: [{ pos: { x: 0, y: 1 }, letter: 'a' }],
	doors: [{ pos: { x: 1, y: 1 }, letter: 'A' }],
	portals: [
		{ pos: { x: 2, y: 1 }, pair: '1' },
		{ pos: { x: 3, y: 1 }, pair: '1' }
	],
	mainTapeLength: 3,
	subTapeLengths: [],
	maxSteps: 50,
	maxCallDepth: 4,
	allowRecursion: false,
	...over
});

const vm = (over: Partial<VMState> = {}): VMState => ({
	pos: { x: 0, y: 0 },
	facing: 'RIGHT',
	treatsRemaining: [{ x: 3, y: 0 }],
	callStack: [{ tape: -1, pc: 0 }],
	steps: 0,
	status: 'READY',
	lossReason: null,
	visited: [],
	openDoors: [],
	...over
});

const blockedEvent: StepEvent = {
	step: 1,
	instruction: 'MOVE_FORWARD',
	tapeIndex: -1,
	slotIndex: 0,
	from: { x: 0, y: 0 },
	to: { x: 0, y: 0 },
	facingBefore: 'RIGHT',
	facingAfter: 'RIGHT',
	blocked: true,
	callBlocked: false,
	pushed: false,
	pushBlocked: false,
	mirrored: false,
	collectedKey: null,
	teleported: null,
	collected: null,
	callStack: [{ tape: -1, pc: 1 }],
	status: 'RUNNING',
	lossReason: null
};

describe('motor terrain', () => {
	it('paints checked floors and every special tile', () => {
		const pieces = terrain(map({ rocks: [{ x: 0, y: 0 }], doors: [], keys: [] }), []);
		const at = (x: number, y: number) =>
			pieces
				.filter((p) => p.x === x && p.y === y)
				.map((p) => p.piece)
				.sort();
		expect(at(0, 0)).toEqual(['Floor_A', 'Rock']);
		expect(at(1, 0)).toEqual(['Conveyor', 'Floor_B']);
		expect(at(2, 0)).toEqual(['Floor_A', 'Mirror']);
		expect(at(2, 1)).toEqual(['Floor_B', 'Portal_1']);
		expect(pieces.filter((p) => p.piece === 'Floor_A' || p.piece === 'Floor_B')).toHaveLength(8);
	});

	it('rotates conveyors and mirrors to their direction', () => {
		const pieces = terrain(
			map({
				conveyors: [
					{ pos: { x: 0, y: 0 }, dir: 'UP' },
					{ pos: { x: 1, y: 0 }, dir: 'LEFT' },
					{ pos: { x: 2, y: 0 }, dir: 'DOWN' },
					{ pos: { x: 3, y: 0 }, dir: 'RIGHT' }
				],
				mirrors: [
					{ pos: { x: 0, y: 1 }, slash: true },
					{ pos: { x: 1, y: 1 }, slash: false }
				]
			}),
			[]
		);
		expect(pieces.filter((p) => p.piece === 'Conveyor').map((p) => p.turns)).toEqual([
			FACING_TURNS.UP,
			FACING_TURNS.LEFT,
			FACING_TURNS.DOWN,
			FACING_TURNS.RIGHT
		]);
		expect(pieces.filter((p) => p.piece === 'Mirror').map((p) => p.turns)).toEqual([0, 1]);
	});

	it('opens a door and dims its key once the key is held', () => {
		const before = terrain(map(), []);
		expect(before.find((p) => p.piece === 'DoorClosed')?.tint).toBe(lockTint('a'));
		expect(before.find((p) => p.piece === 'Key')?.tint).toBe(lockTint('a'));
		const after = terrain(map(), ['a']);
		expect(after.some((p) => p.piece === 'DoorOpen' && p.tint === lockTint('a'))).toBe(true);
		expect(after.some((p) => p.piece === 'DoorClosed')).toBe(false);
		expect(after.find((p) => p.piece === 'Key')?.tint).toBe(dimTint(lockTint('a'), 0.35));
	});

	it('numbers portals 1-9 and falls back for an unknown pair', () => {
		const pieces = terrain(map({ portals: [{ pos: { x: 0, y: 0 }, pair: '9' }, { pos: { x: 1, y: 0 }, pair: 'x' }] }), []);
		expect(pieces.filter((p) => p.piece.startsWith('Portal_')).map((p) => p.piece)).toEqual(['Portal_9', 'Portal_1']);
	});
});

describe('motor trail, markers and robot', () => {
	it('dedupes visited positions', () => {
		expect(trail(vm({ visited: [{ x: 0, y: 0 }, { x: 1, y: 0 }, { x: 1, y: 0 }] }))).toEqual([
			{ piece: 'Trail', x: 0, y: 0 },
			{ piece: 'Trail', x: 1, y: 0 }
		]);
	});

	it('draws remaining treats and a bump ring only for a blocked step', () => {
		expect(markers({ map: map(), vm: vm(), lastEvent: null })).toEqual([{ piece: 'Treat', x: 3, y: 0 }]);
		const view = { map: map(), vm: vm({ steps: 1 }), lastEvent: blockedEvent };
		expect(blocked(view)).toBe(true);
		expect(markers(view)).toContainEqual({ piece: 'Ring', x: 0, y: 0 });
		expect(blocked({ vm: vm({ steps: 2 }), lastEvent: blockedEvent })).toBe(false);
		expect(markers({ map: map({ treats: [] }), vm: vm({ treatsRemaining: [] }), lastEvent: null })).toEqual([]);
	});

	it('places the robot at the start with the start facing, or at the VM position', () => {
		expect(token({ map: map(), vm: null })).toEqual({ x: 0, y: 0, heading: FACING_RADIANS.RIGHT });
		expect(token({ map: map(), vm: vm({ pos: { x: 2, y: 1 }, facing: 'LEFT' }) })).toEqual({
			x: 2,
			y: 1,
			heading: FACING_RADIANS.LEFT
		});
	});
});
