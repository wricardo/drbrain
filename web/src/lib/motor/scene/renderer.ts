import { createBoardScene, hexColor, linear, type SceneTheme } from '$lib/board3d/scene';
import type { SceneEvents, SceneHandle } from '$lib/board3d/types';
import { blocked, FACING_DELTA, markers, terrain, token, trail, type MotorSceneView, type Placement } from './board';
import kitUrl from './motor-kit.glb?url';

const PORTALS = Array.from({ length: 9 }, (_, i) => `Portal_${i + 1}`);

export const PIECES = [
	'Floor_A',
	'Floor_B',
	'Rock',
	'Conveyor',
	'Mirror',
	...PORTALS,
	'Key',
	'DoorClosed',
	'DoorOpen',
	'Treat',
	'Trail',
	'Robot',
	'Ring'
];

export const THEMES: { light: SceneTheme; dark: SceneTheme } = {
	light: {
		sun: 2.6,
		sunColor: linear(1, 0.98, 0.95),
		sky: 0.45,
		skyColor: linear(0.86, 0.93, 0.92),
		ground: hexColor(0xeef7f3),
		albedo: linear(1, 1, 1)
	},
	dark: {
		sun: 1.3,
		sunColor: linear(0.7, 0.8, 0.75),
		sky: 0.55,
		skyColor: linear(0.32, 0.4, 0.38),
		ground: hexColor(0x0b1512),
		albedo: linear(0.46, 0.56, 0.53)
	}
};

function keyOf(placements: Placement[]): string {
	return placements.map((p) => `${p.piece}:${p.x},${p.y}:${p.turns ?? 0}:${p.tint ?? ''}`).join(';');
}

export async function createMotorScene(host: HTMLElement, events: SceneEvents): Promise<SceneHandle<MotorSceneView>> {
	const scene = await createBoardScene(
		host,
		{
			kitUrl,
			pieces: PIECES,
			tokenPiece: 'Robot',
			themes: THEMES,
			castShadow: /^(Rock|Mirror|Door|Key)/,
			glideSteps: 2,
			stepMs: 160,
			catchUpMs: 1000
		},
		events
	);

	let lastMapKey = '';
	let lastGrid = '';
	let terrainKey = '';
	let trailKey = '';
	let markersKey = '';
	let lastSteps = -1;
	let lastEvent: MotorSceneView['lastEvent'] = null;

	return {
		update(data) {
			const { map, vm, lastEvent: event } = data;
			const grid = `${map.width}x${map.height}`;
			const gridChanged = grid !== lastGrid;
			const mapKey = `${map.id}:${grid}:${map.start.x},${map.start.y}:${map.startFacing}:${map.layout.join('/')}`;
			const mapChanged = gridChanged || mapKey !== lastMapKey;
			if (gridChanged) {
				lastGrid = grid;
				scene.setGrid(map.width, map.height);
			}
			lastMapKey = mapKey;

			const openDoors = vm?.openDoors ?? [];
			const openKey = [...openDoors].sort().join(',');
			const nextTerrain = terrain(map, openDoors);
			const nextTerrainKey = `${mapKey}:${openKey}`;
			if (nextTerrainKey !== terrainKey) {
				terrainKey = nextTerrainKey;
				scene.setTerrain(nextTerrain);
			}

			const nextTrail = trail(vm);
			const nextTrailKey = keyOf(nextTrail);
			if (nextTrailKey !== trailKey) {
				trailKey = nextTrailKey;
				scene.setTrail(nextTrail);
			}

			const nextMarkers = markers(data);
			const nextMarkersKey = keyOf(nextMarkers);
			if (nextMarkersKey !== markersKey) {
				markersKey = nextMarkersKey;
				scene.setMarkers(nextMarkers);
			}

			const nextToken = token(data);
			const steps = vm?.steps ?? -1;
			const reset = steps === 0 && lastSteps > 0;
			scene.setToken({ ...nextToken, snap: mapChanged || reset });
			lastSteps = steps;

			if (blocked(data) && event !== lastEvent) {
				const facing = event?.facingAfter ?? vm?.facing;
				if (facing) {
					const delta = FACING_DELTA[facing];
					scene.bump(delta.x, delta.y);
				}
			}
			lastEvent = event;
		},
		setOverview: scene.setOverview,
		dispose: scene.dispose
	};
}
