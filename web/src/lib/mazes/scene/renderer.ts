import { createBoardScene, hexColor, linear, type SceneTheme } from '$lib/board3d/scene';
import type { SceneEvents, SceneHandle } from '$lib/board3d/types';
import { DIRECTION_DELTA } from '../tower';
import { blocked, levelSize, markers, terrain, token, trail, type MazesSceneView, type Placement } from './board';
import kitUrl from './mazes-kit.glb?url';

const PORTALS = Array.from({ length: 9 }, (_, i) => `Portal_${i + 1}`);

export const PIECES = [
	'Floor_A',
	'Floor_B',
	'Start',
	'Finish',
	'StairsUp',
	'StairsDown',
	...PORTALS,
	'Key',
	'DoorClosed',
	'DoorOpen',
	'Trail',
	'Miner',
	'Ring'
];

export const THEMES: { light: SceneTheme; dark: SceneTheme } = {
	light: {
		sun: 2.6,
		sunColor: linear(1, 0.97, 0.92),
		sky: 0.45,
		skyColor: linear(0.85, 0.88, 1),
		ground: hexColor(0xece4fb),
		albedo: linear(1, 1, 1)
	},
	dark: {
		sun: 1.3,
		sunColor: linear(0.72, 0.74, 1),
		sky: 0.55,
		skyColor: linear(0.35, 0.32, 0.62),
		ground: hexColor(0x0d0a1a),
		albedo: linear(0.52, 0.47, 0.7)
	}
};

function keyOf(placements: Placement[]): string {
	return placements.map((p) => `${p.piece}:${p.x},${p.y}:${p.turns ?? 0}:${p.tint ?? ''}`).join(';');
}

export async function createMazesScene(host: HTMLElement, events: SceneEvents): Promise<SceneHandle<MazesSceneView>> {
	const scene = await createBoardScene(
		host,
		{
			kitUrl,
			pieces: PIECES,
			tokenPiece: 'Miner',
			themes: THEMES,
			castShadow: /^(Finish|Stairs|Door|Portal_)/,
			stepMs: 120,
			catchUpMs: 800
		},
		events
	);

	let terrainKey = '';
	let trailKey = '';
	let markersKey = '';
	let gridKey = '';
	let lastLevel = -1;
	let lastRemembered = false;
	let lastBumpKey = 0;

	return {
		update(data) {
			const { view, remembered, game, lastEvent } = data;
			const { width, height } = levelSize(view.rows);
			const grid = `${width}x${height}`;
			const gridChanged = grid !== gridKey;
			const levelChanged = gridChanged || view.level !== lastLevel || remembered !== lastRemembered;
			if (gridChanged) {
				gridKey = grid;
				scene.setGrid(width, height);
			}

			const held = new Set(game.keysHeld.map((letter) => letter.toLowerCase()));
			const nextTerrain = terrain(view, held);
			const nextTerrainKey = `${view.level}:${view.rows.join('/')}:${[...held].sort().join(',')}`;
			if (nextTerrainKey !== terrainKey) {
				terrainKey = nextTerrainKey;
				scene.setTerrain(nextTerrain);
			}

			const nextTrail = trail(view, game);
			const nextTrailKey = keyOf(nextTrail);
			if (nextTrailKey !== trailKey) {
				trailKey = nextTrailKey;
				scene.setTrail(nextTrail);
			}

			const nextMarkers = markers(view, game, remembered, lastEvent);
			const nextMarkersKey = keyOf(nextMarkers);
			if (nextMarkersKey !== markersKey) {
				markersKey = nextMarkersKey;
				scene.setMarkers(nextMarkers);
			}

			const nextToken = token(view, game, remembered, lastEvent, data.facing);
			scene.setToken(nextToken ? { ...nextToken, snap: levelChanged } : null);

			if (blocked(view, game, remembered, lastEvent) && data.bumpKey !== lastBumpKey && data.bumpKey !== 0) {
				const direction = lastEvent?.direction;
				if (direction) {
					const delta = DIRECTION_DELTA[direction];
					scene.bump(delta.dx, delta.dy);
				}
			}
			lastBumpKey = data.bumpKey;
			lastLevel = view.level;
			lastRemembered = remembered;
		},
		setOverview: scene.setOverview,
		dispose: scene.dispose
	};
}
