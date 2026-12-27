import { dimTint } from '$lib/board3d/tint';
import { isUnlocked } from '../tiles';
import type { Facing, GameMap, Position, StepEvent, VMState } from '../types';

export type Placement = { piece: string; x: number; y: number; turns?: number; tint?: number };

export type MotorSceneView = {
	map: GameMap;
	vm: VMState | null;
	lastEvent: StepEvent | null;
};

/** Counter-clockwise quarter turns from north. */
export const FACING_TURNS: Record<Facing, number> = { UP: 0, LEFT: 1, DOWN: 2, RIGHT: 3 };
export const FACING_RADIANS: Record<Facing, number> = {
	UP: 0,
	LEFT: Math.PI / 2,
	DOWN: Math.PI,
	RIGHT: (3 * Math.PI) / 2
};
/** Row / column change of one step; y grows downward on the board. */
export const FACING_DELTA: Record<Facing, Position> = {
	UP: { x: 0, y: -1 },
	RIGHT: { x: 1, y: 0 },
	DOWN: { x: 0, y: 1 },
	LEFT: { x: -1, y: 0 }
};

const LOCK_TINT: Record<string, number> = { a: 0x0f766e, b: 0x15803d, c: 0x4d7c0f };

export function lockTint(letter: string): number {
	return LOCK_TINT[letter.toLowerCase()] ?? 0x5f6f69;
}

/** Kit pieces for the whole map, with keys and doors reflecting the run's open doors. */
export function terrain(map: GameMap, openDoors: readonly string[]): Placement[] {
	const out: Placement[] = [];
	for (let y = 0; y < map.height; y++) {
		for (let x = 0; x < map.width; x++) out.push({ piece: (x + y) % 2 === 0 ? 'Floor_A' : 'Floor_B', x, y });
	}
	for (const rock of map.rocks) out.push({ piece: 'Rock', x: rock.x, y: rock.y });
	for (const conveyor of map.conveyors) {
		out.push({ piece: 'Conveyor', x: conveyor.pos.x, y: conveyor.pos.y, turns: FACING_TURNS[conveyor.dir] });
	}
	for (const mirror of map.mirrors) {
		// The piece is a '/', from south-west to north-east; a backslash is the same piece turned 90°.
		out.push({ piece: 'Mirror', x: mirror.pos.x, y: mirror.pos.y, turns: mirror.slash ? 0 : 1 });
	}
	for (const key of map.keys) {
		const tint = lockTint(key.letter);
		out.push({ piece: 'Key', x: key.pos.x, y: key.pos.y, tint: isUnlocked(openDoors, key.letter) ? dimTint(tint, 0.35) : tint });
	}
	for (const door of map.doors) {
		out.push({
			piece: isUnlocked(openDoors, door.letter) ? 'DoorOpen' : 'DoorClosed',
			x: door.pos.x,
			y: door.pos.y,
			tint: lockTint(door.letter)
		});
	}
	for (const portal of map.portals) {
		out.push({ piece: `Portal_${/^[1-9]$/.test(portal.pair) ? portal.pair : '1'}`, x: portal.pos.x, y: portal.pos.y });
	}
	return out;
}

/** Trail dots: every tile the robot has visited, in order, once each. */
export function trail(vm: VMState | null): Placement[] {
	const seen = new Set<string>();
	const out: Placement[] = [];
	for (const p of vm?.visited ?? []) {
		const key = `${p.x},${p.y}`;
		if (seen.has(key)) continue;
		seen.add(key);
		out.push({ piece: 'Trail', x: p.x, y: p.y });
	}
	return out;
}

/** True while the latest step was blocked and its ring should show. */
export function blocked(view: Pick<MotorSceneView, 'vm' | 'lastEvent'>): boolean {
	return !!view.vm && !!view.lastEvent && view.lastEvent.blocked && view.lastEvent.step === view.vm.steps;
}

/** Remaining treats, plus the red ring on the robot tile while the latest step was blocked. */
export function markers(view: MotorSceneView): Placement[] {
	const out: Placement[] = (view.vm?.treatsRemaining ?? view.map.treats).map((p) => ({ piece: 'Treat', x: p.x, y: p.y }));
	if (blocked(view) && view.vm) out.push({ piece: 'Ring', x: view.vm.pos.x, y: view.vm.pos.y });
	return out;
}

export type Token = { x: number; y: number; heading: number };

/** The robot at its current (or start) tile, facing its current (or start) direction. */
export function token(view: Pick<MotorSceneView, 'map' | 'vm'>): Token {
	const pos = view.vm?.pos ?? view.map.start;
	const facing = view.vm?.facing ?? view.map.startFacing;
	return { x: pos.x, y: pos.y, heading: FACING_RADIANS[facing] };
}
