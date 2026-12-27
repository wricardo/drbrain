import {
	BufferGeometry,
	CircleGeometry,
	Color,
	DirectionalLight,
	Group,
	HemisphereLight,
	InstancedMesh,
	Matrix4,
	Mesh,
	MeshBasicMaterial,
	MeshLambertMaterial,
	OrthographicCamera,
	PCFShadowMap,
	PlaneGeometry,
	RingGeometry,
	Scene,
	Vector3,
	WebGLRenderer,
	type Material
} from 'three';
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js';
import { parkMarkers, terrain, type KnownCells, type Placement, type Position } from './board';
import { nearestAngle, planMotion, stepDuration, trailStrip, turnsFor, type Move } from './motion';
import kitUrl from './tesla-kit.glb?url';

/** Confirmed server state. The scene animates towards it and never predicts. */
export type BoardView = {
	cells: KnownCells;
	visited: ReadonlySet<string>;
	car: Position;
	/** Successful moves since the last reset. */
	moves: Move[];
	totalMoves: number;
	resetCount: number;
	crash: Position | null;
	/** Tile that just rejected a move, while its warning shows. */
	blocked: Position | null;
	outOfBattery: boolean;
};

export type BoardScene = {
	update(view: BoardView): void;
	setOverview(on: boolean): void;
	dispose(): void;
};

export type BoardSceneEvents = {
	/** Everything up to this total move count has finished animating. */
	settled(totalMoves: number): void;
	/** Whether the map is too large to show whole at a readable tile size. */
	followable(on: boolean): void;
	contextLost(): void;
};

const TILE = 4;
const PITCH = (65 * Math.PI) / 180;
const FOLLOW_TILE_PX = 28;
const CHUNK = 25;
const CAMERA_DISTANCE = 300;
const LUNGE_MS = 220;
const NUDGE_MS = 260;
const PULSE_MS = 450;
const LUNGE_TILES = 0.17;
// Above the tallest piece (2.25 m), so nothing covers the warning.
const HAZARD_HEIGHT = 2.6;
const SUN = new Vector3(0.55, -1, 0.35).normalize();

// Linear light colours.
const rgb = (r: number, g: number, b: number) => new Color().setRGB(r, g, b);
const THEMES = {
	light: { sun: 2.4, sunColor: rgb(1, 0.94, 0.84), sky: 0.38, skyColor: rgb(0.8, 0.86, 1), ground: rgb(0.62, 0.3, 0.16), hidden: 0xc3bbb6 },
	dark: { sun: 1.4, sunColor: rgb(0.62, 0.72, 1), sky: 0.6, skyColor: rgb(0.3, 0.36, 0.62), ground: rgb(0.1, 0.055, 0.04), hidden: 0x4a4850 }
};

const SHADOW_CASTERS = /^(Building_|Home|Charger|Park$|ParkMarker)/;
const PIECES = [
	'Road_Plain', 'Road_Straight', 'Road_Corner', 'Road_Tee', 'Road_Cross', 'Road_End', 'Arrow', 'Home', 'Charger', 'Park',
	'ParkMarker', 'ParkDone', 'Building_A', 'Building_B', 'Building_C', 'Building_D', 'Water', 'Trail', 'Hazard', 'Car'
];

async function loadKit(): Promise<Map<string, BufferGeometry>> {
	const { scene } = await new GLTFLoader().loadAsync(kitUrl);
	const kit = new Map<string, BufferGeometry>();
	scene.traverse((node) => {
		if (!(node instanceof Mesh)) return;
		kit.set(node.name, node.geometry);
		(node.material as Material).dispose();
	});
	const missing = PIECES.filter((piece) => !kit.has(piece));
	if (missing.length > 0) throw new Error(`The 3D artwork is incomplete (${missing.join(', ')})`);
	return kit;
}

export async function createBoardScene(host: HTMLElement, events: BoardSceneEvents): Promise<BoardScene> {
	const kit = await loadKit();
	const piece = (name: string) => kit.get(name)!;

	const renderer = new WebGLRenderer({ antialias: true });
	renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
	renderer.shadowMap.enabled = true;
	renderer.shadowMap.type = PCFShadowMap;
	renderer.shadowMap.autoUpdate = false;
	const canvas = renderer.domElement;
	canvas.style.display = 'block';
	host.appendChild(canvas);

	const scene = new Scene();
	const camera = new OrthographicCamera(-1, 1, 1, -1, 1, 2 * CAMERA_DISTANCE + 100);
	const sky = new HemisphereLight();
	const sun = new DirectionalLight();
	sun.castShadow = true;
	sun.shadow.mapSize.set(2048, 2048);
	sun.shadow.normalBias = 0.06;
	scene.add(sky, sun, sun.target);

	const kitMaterial = new MeshLambertMaterial({ vertexColors: true });
	const carMaterial = new MeshLambertMaterial({ vertexColors: true });
	const groundMaterial = new MeshLambertMaterial();
	const hiddenMaterial = new MeshLambertMaterial();
	const shadeMaterial = new MeshBasicMaterial({ color: 0x000000, transparent: true, opacity: 0.3, depthWrite: false });
	const pulseMaterial = new MeshBasicMaterial({ color: 0xfff1a8, transparent: true, depthWrite: false });

	const plane = new PlaneGeometry(1, 1).rotateX(-Math.PI / 2);
	const disc = new CircleGeometry(1, 24).rotateX(-Math.PI / 2);
	const ring = new RingGeometry(1.5, 1.85, 40).rotateX(-Math.PI / 2);

	const ground = new Mesh(plane, groundMaterial);
	ground.receiveShadow = true;
	// Tiles fog hides are one flat slab, below water level: nothing about them reaches the scene.
	const hidden = new Mesh(plane, hiddenMaterial);
	hidden.receiveShadow = true;
	const terrainGroup = new Group();
	const markerGroup = new Group();
	const car = new Group();
	const carBody = new Mesh(piece('Car'), carMaterial);
	const carShade = new Mesh(disc, shadeMaterial);
	carShade.scale.set(0.95, 1, 1.62);
	carShade.position.y = 0.035;
	car.add(carBody, carShade);
	const hazard = new Mesh(piece('Hazard'), kitMaterial);
	hazard.visible = false;
	const pulse = new Mesh(ring, pulseMaterial);
	pulse.position.y = 0.05;
	pulse.visible = false;
	scene.add(ground, hidden, terrainGroup, markerGroup, car, hazard, pulse);

	let view: BoardView | null = null;
	let size = 0;
	let overview = false;
	let followable = false;
	let frame = 0;
	let disposed = false;

	// Animation state. `drawn` counts moves whose trail is on the board; `queue` holds the rest.
	let drawn = 0;
	let queue: Move[] = [];
	let step: { move: Move; started: number; duration: number; turnFrom: number; turnTo: number } | null = null;
	let bump: { kind: 'nudge' | 'lunge'; dx: number; dy: number; started: number; turnFrom: number; turnTo: number } | null = null;
	let pulseStarted: number | null = null;
	let crashed = false;
	let visited: ReadonlySet<string> = new Set();
	let trail: InstancedMesh | null = null;
	const trailKeys = new Set<string>();
	const pose = { x: 0, y: 0, angle: 0, dx: 0, dy: 0 };

	const motionQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
	const isInstant = () => motionQuery.matches || document.hidden;

	// ---- building the board ---------------------------------------------------

	const matrix = new Matrix4();
	function matrixFor({ x, y, turns }: Placement): Matrix4 {
		return matrix.makeRotationY((turns * Math.PI) / 2).setPosition(x * TILE, 0, y * TILE);
	}

	function clear(group: Group) {
		for (const child of group.children) (child as InstancedMesh).dispose();
		group.clear();
	}

	/** One instanced mesh per piece per chunk, so off-screen parts of large maps are culled. */
	function fill(group: Group, placements: Placement[]) {
		clear(group);
		const batches = new Map<string, Placement[]>();
		for (const placement of placements) {
			const key = `${placement.piece}:${Math.floor(placement.x / CHUNK)}:${Math.floor(placement.y / CHUNK)}`;
			const batch = batches.get(key);
			if (batch) batch.push(placement);
			else batches.set(key, [placement]);
		}
		for (const batch of batches.values()) {
			const name = batch[0].piece;
			const mesh = new InstancedMesh(piece(name), kitMaterial, batch.length);
			batch.forEach((placement, i) => mesh.setMatrixAt(i, matrixFor(placement)));
			mesh.castShadow = SHADOW_CASTERS.test(name);
			mesh.receiveShadow = true;
			group.add(mesh);
		}
		renderer.shadowMap.needsUpdate = true;
	}

	function setSize(next: number) {
		size = next;
		const middle = ((size - 1) / 2) * TILE;
		const span = size * TILE;
		ground.position.set(middle, -0.3, middle);
		ground.scale.set(span + 1200, 1, span + 1200);
		hidden.position.set(middle, -0.27, middle);
		hidden.scale.set(span, 1, span);

		const reach = span * Math.SQRT1_2 + 4;
		sun.target.position.set(middle, 0, middle);
		sun.position.copy(sun.target.position).addScaledVector(SUN, -(reach + 10));
		Object.assign(sun.shadow.camera, { left: -reach, right: reach, top: reach, bottom: -reach, near: 1, far: 2 * reach + 20 });
		sun.shadow.camera.updateProjectionMatrix();

		if (trail) {
			scene.remove(trail);
			trail.dispose();
		}
		trail = new InstancedMesh(piece('Trail'), kitMaterial, Math.max(1, 2 * size * (size - 1)));
		trail.count = 0;
		trail.frustumCulled = false;
		trail.receiveShadow = true;
		scene.add(trail);
		trailKeys.clear();
	}

	function drawTrail(move: Move) {
		const strip = trailStrip(move);
		const key = `${strip.x},${strip.y},${strip.turns}`;
		if (!trail || trailKeys.has(key)) return;
		trailKeys.add(key);
		trail.setMatrixAt(trail.count++, matrixFor(strip));
		trail.instanceMatrix.needsUpdate = true;
	}

	function showVisited(next: ReadonlySet<string>) {
		if (!view || (next.size === visited.size && [...next].every((id) => visited.has(id)))) return;
		visited = next;
		fill(markerGroup, parkMarkers(view.cells, visited));
	}

	function placeHazard(target: Position | null) {
		hazard.visible = !!target && !!view;
		if (!target || !view) return;
		// Raised, then shifted south so it still appears on the boundary between the two tiles.
		hazard.position.set(
			((view.car.x + target.x) / 2) * TILE,
			HAZARD_HEIGHT,
			((view.car.y + target.y) / 2) * TILE + HAZARD_HEIGHT / Math.tan(PITCH)
		);
	}

	function applyTheme() {
		const theme = document.documentElement.classList.contains('dark') ? THEMES.dark : THEMES.light;
		sun.intensity = theme.sun;
		sun.color.copy(theme.sunColor);
		sky.intensity = theme.sky * Math.PI;
		sky.color.copy(theme.skyColor);
		sky.groundColor.copy(sky.color);
		groundMaterial.color.copy(theme.ground);
		hiddenMaterial.color.set(theme.hidden);
		scene.background = theme.ground;
		requestDraw();
	}

	// ---- camera ---------------------------------------------------------------

	function frameCamera() {
		const { width, height } = renderer.domElement;
		const ratio = renderer.getPixelRatio();
		const [w, h] = [width / ratio, height / ratio];
		if (!w || !h || !size) return;
		const fit = Math.min(w / (size + 1), h / ((size + 1) * Math.sin(PITCH)));
		if (fit < FOLLOW_TILE_PX !== followable) {
			followable = !followable;
			events.followable(followable);
		}
		const following = followable && !overview;
		const perPixel = TILE / (following ? FOLLOW_TILE_PX : fit);
		const [halfW, halfH] = [(w / 2) * perPixel, (h / 2) * perPixel];
		Object.assign(camera, { left: -halfW, right: halfW, top: halfH, bottom: -halfH });
		camera.updateProjectionMatrix();

		const middle = ((size - 1) / 2) * TILE;
		const clamp = (value: number, half: number) => {
			const slack = Math.max(0, ((size + 1) / 2) * TILE - half);
			return Math.max(middle - slack, Math.min(middle + slack, value));
		};
		const x = following ? clamp(pose.x * TILE, halfW) : middle;
		const z = following ? clamp(pose.y * TILE, halfH / Math.sin(PITCH)) : middle;
		camera.position.set(x, Math.sin(PITCH) * CAMERA_DISTANCE, z + Math.cos(PITCH) * CAMERA_DISTANCE);
		camera.lookAt(x, 0, z);
	}

	function resize() {
		const { clientWidth, clientHeight } = host;
		if (!clientWidth || !clientHeight) return;
		renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
		renderer.setSize(clientWidth, clientHeight);
		// Resizing clears the canvas, so draw before the browser paints.
		draw();
	}

	// ---- motion ---------------------------------------------------------------

	const ease = (t: number) => t * t * (3 - 2 * t);

	function beginStep(started: number) {
		const move = queue.shift()!;
		const turnTo = nearestAngle(pose.angle, (turnsFor(move.fromPosition, move.toPosition) * Math.PI) / 2);
		step = { move, started, duration: stepDuration(queue.length + 1), turnFrom: pose.angle, turnTo };
	}

	function finishStep(move: Move, angle: number) {
		Object.assign(pose, { x: move.toPosition.x, y: move.toPosition.y, angle });
		drawTrail(move);
		drawn++;
		const cell = view?.cells[move.toPosition.y]?.[move.toPosition.x];
		if (cell?.type === 'park' && view?.visited.has(cell.id)) showVisited(new Set([...visited, cell.id]));
	}

	function startBump(kind: 'nudge' | 'lunge', from: Position, to: Position, started: number) {
		const facing = nearestAngle(pose.angle, (turnsFor(from, to) * Math.PI) / 2);
		bump = { kind, dx: to.x - from.x, dy: to.y - from.y, started, turnFrom: pose.angle, turnTo: kind === 'lunge' ? facing : pose.angle };
	}

	/** Runs once the car has caught up with the server; may start the crash lunge. */
	function settle(now: number, arrived: boolean) {
		if (!view) return;
		showVisited(view.visited);
		carMaterial.color.setScalar(view.outOfBattery ? 0.4 : 1);
		if (view.crash && !crashed) {
			crashed = true;
			startBump('lunge', view.car, view.crash, now);
			return;
		}
		if (bump?.kind === 'lunge') return;
		const type = view.cells[view.car.y]?.[view.car.x]?.type;
		if (arrived && (type === 'home' || type === 'supercharger')) pulseStarted = now;
		events.settled(view.totalMoves);
	}

	function advance(now: number) {
		while (step) {
			// Frame timestamps can predate the event that started the step.
			const t = Math.max(0, (now - step.started) / step.duration);
			if (t < 1) {
				const { fromPosition: from, toPosition: to } = step.move;
				pose.x = from.x + (to.x - from.x) * t;
				pose.y = from.y + (to.y - from.y) * t;
				pose.angle = step.turnFrom + (step.turnTo - step.turnFrom) * ease(Math.min(1, t / 0.45));
				break;
			}
			const { move, started, duration, turnTo } = step;
			finishStep(move, turnTo);
			step = null;
			if (queue.length > 0) beginStep(started + duration);
			else settle(now, true);
		}
		if (bump) {
			const t = Math.max(0, Math.min(1, (now - bump.started) / (bump.kind === 'lunge' ? LUNGE_MS : NUDGE_MS)));
			const reach = bump.kind === 'lunge' ? LUNGE_TILES * t * t : 0.1 * Math.sin(Math.PI * t);
			pose.dx = bump.dx * reach;
			pose.dy = bump.dy * reach;
			pose.angle = bump.turnFrom + (bump.turnTo - bump.turnFrom) * ease(t);
			if (t === 1) {
				const { kind } = bump;
				bump = null;
				if (kind === 'lunge') {
					placeHazard(view?.crash ?? null);
					settle(now, false);
				}
			}
		}
		if (pulseStarted !== null) {
			const t = Math.max(0, (now - pulseStarted) / PULSE_MS);
			pulse.visible = t < 1;
			if (t >= 1) pulseStarted = null;
			else {
				pulse.position.set(pose.x * TILE, 0.05, pose.y * TILE);
				pulse.scale.setScalar(0.5 + 0.65 * ease(t));
				pulseMaterial.opacity = 1 - t;
			}
		}
	}

	/** Places everything at the confirmed state with no animation. */
	function snap(next: BoardView) {
		queue = [];
		step = null;
		bump = null;
		pulseStarted = null;
		pulse.visible = false;
		trailKeys.clear();
		if (trail) trail.count = 0;
		next.moves.forEach(drawTrail);
		drawn = next.moves.length;
		const last = next.moves.at(-1);
		const facing = next.crash
			? turnsFor(next.car, next.crash)
			: last
				? turnsFor(last.fromPosition, last.toPosition)
				: 0;
		crashed = !!next.crash;
		Object.assign(pose, {
			x: next.car.x,
			y: next.car.y,
			angle: (facing * Math.PI) / 2,
			dx: next.crash ? (next.crash.x - next.car.x) * LUNGE_TILES : 0,
			dy: next.crash ? (next.crash.y - next.car.y) * LUNGE_TILES : 0
		});
		placeHazard(next.crash ?? next.blocked);
		settle(performance.now(), false);
	}

	// ---- drawing --------------------------------------------------------------

	function draw(now = performance.now()) {
		if (frame) cancelAnimationFrame(frame);
		frame = 0;
		if (disposed) return;
		advance(now);
		car.position.set((pose.x + pose.dx) * TILE, 0, (pose.y + pose.dy) * TILE);
		car.rotation.y = pose.angle;
		frameCamera();
		if (view) renderer.render(scene, camera);
		if (step || bump || pulseStarted !== null) requestDraw();
	}

	function requestDraw() {
		if (!frame && !disposed) frame = requestAnimationFrame(draw);
	}

	function update(next: BoardView) {
		const previous = view;
		view = next;
		if (next.cells.length !== size) setSize(next.cells.length);
		const planned = planMotion(
			previous ? { count: drawn + (step ? 1 : 0) + queue.length, resetCount: previous.resetCount } : null,
			next,
			({ x, y }) => !!next.cells[y]?.[x],
			isInstant()
		);
		if (next.cells !== previous?.cells) {
			fill(terrainGroup, terrain(next.cells));
			fill(markerGroup, parkMarkers(next.cells, visited));
			hidden.visible = next.cells.some((row) => row.includes(null));
		}
		if (planned === 'snap') snap(next);
		else {
			queue.push(...planned);
			const now = performance.now();
			if (!step && queue.length > 0) {
				if (bump?.kind === 'nudge') bump = null;
				pose.dx = pose.dy = 0;
				beginStep(now);
			} else if (!step) settle(now, false);
		}
		if (next.blocked !== previous?.blocked && !next.crash) {
			placeHazard(next.blocked);
			if (next.blocked && !step && !isInstant()) startBump('nudge', next.car, next.blocked, performance.now());
		}
		requestDraw();
	}

	// ---- lifecycle ------------------------------------------------------------

	const catchUp = () => {
		if (view && isInstant() && (step || bump)) {
			snap(view);
			requestDraw();
		}
	};
	const contextLost = () => events.contextLost();
	const resizeObserver = new ResizeObserver(resize);
	const themeObserver = new MutationObserver(applyTheme);
	resizeObserver.observe(host);
	themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] });
	document.addEventListener('visibilitychange', catchUp);
	motionQuery.addEventListener('change', catchUp);
	canvas.addEventListener('webglcontextlost', contextLost);
	applyTheme();
	resize();

	return {
		update,
		setOverview(on) {
			overview = on;
			requestDraw();
		},
		dispose() {
			disposed = true;
			if (frame) cancelAnimationFrame(frame);
			resizeObserver.disconnect();
			themeObserver.disconnect();
			document.removeEventListener('visibilitychange', catchUp);
			motionQuery.removeEventListener('change', catchUp);
			canvas.removeEventListener('webglcontextlost', contextLost);
			clear(terrainGroup);
			clear(markerGroup);
			trail?.dispose();
			for (const geometry of [...kit.values(), plane, disc, ring]) geometry.dispose();
			for (const material of [kitMaterial, carMaterial, groundMaterial, hiddenMaterial, shadeMaterial, pulseMaterial]) material.dispose();
			sun.dispose();
			renderer.dispose();
			// Browsers cap live contexts; do not wait for garbage collection.
			renderer.forceContextLoss();
			canvas.remove();
		}
	};
}
