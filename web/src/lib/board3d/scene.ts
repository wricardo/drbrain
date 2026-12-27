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
	Scene,
	Vector3,
	WebGLRenderer,
	type Material
} from 'three';
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js';
import type { SceneEvents } from './types';

/** A kit piece placed on the board. `turns` are counter-clockwise quarter turns from north. */
export type Placement = { piece: string; x: number; y: number; turns?: number; tint?: number; scale?: number };
/** Light and dark lighting/background. Kit albedo is fixed; the theme changes only the scene around it. */
export type SceneTheme = {
	sun: number;
	sunColor: Color;
	sky: number;
	skyColor: Color;
	/** Background and surrounding ground plane. */
	ground: Color;
	/** Multiplies every kit piece's vertex colour; dark themes dim the fixed kit albedo. */
	albedo: Color;
};
export type SceneConfig = {
	/** `?url` import of the Blender-built GLB. */
	kitUrl: string;
	/** Every piece name the game may place; loading fails when one is missing. */
	pieces: readonly string[];
	/** The piece drawn for the moving token (car, miner, robot). */
	tokenPiece: string;
	themes: { light: SceneTheme; dark: SceneTheme };
	/** Piece names that cast real shadows; the token always uses a blob shadow. */
	castShadow?: RegExp;
	/** Largest Manhattan distance the token glides in one update; anything further snaps. Default 1. */
	glideSteps?: number;
	/** Tile size in world units. Default 4. */
	tile?: number;
	/** Camera pitch from the horizon, in degrees. Default 65. */
	pitchDeg?: number;
	/** Below this many CSS px per tile the camera follows the token. Default 28. */
	followTilePx?: number;
	/** Tile glide duration in milliseconds. Default 160. */
	stepMs?: number;
	/** Long queues speed up so they finish about this quickly. Default 1000. */
	catchUpMs?: number;
};
export type TokenState = {
	x: number;
	y: number;
	/** Counter-clockwise quarter turns from north, in radians. */
	heading: number;
	scale?: number;
	dim?: boolean;
	/** Place the token immediately instead of gliding (new level, new map, reset). */
	snap?: boolean;
};
export type BoardScene = {
	setGrid(width: number, height: number): void;
	setTerrain(placements: Placement[]): void;
	setMarkers(placements: Placement[]): void;
	setTrail(placements: Placement[]): void;
	/** Null hides the token (remembered level, no play state yet). */
	setToken(token: TokenState | null): void;
	/** Short nudge in tile units (a rejected move). */
	bump(dx: number, dy: number): void;
	setOverview(on: boolean): void;
	dispose(): void;
};

/** Linear light colours. */
export const linear = (r: number, g: number, b: number) => new Color().setRGB(r, g, b);
/** sRGB hex → linear Color, the same conversion Three.js uses for material colours. */
export const hexColor = (hex: number) => new Color(hex);

const CHUNK = 25;
const CAMERA_DISTANCE = 300;
const SUN = new Vector3(0.55, -1, 0.35).normalize();
const NUDGE_MS = 260;
const NUDGE_TILES = 0.12;

/** The equivalent of `angle` nearest to `from`, so the token turns the short way. */
export function nearestAngle(from: number, angle: number): number {
	return angle + Math.round((from - angle) / (2 * Math.PI)) * 2 * Math.PI;
}

async function loadKit(url: string, pieces: readonly string[]): Promise<Map<string, BufferGeometry>> {
	const { scene } = await new GLTFLoader().loadAsync(url);
	const kit = new Map<string, BufferGeometry>();
	scene.traverse((node) => {
		if (!(node instanceof Mesh)) return;
		kit.set(node.name, node.geometry);
		(node.material as Material).dispose();
	});
	const missing = pieces.filter((name) => !kit.has(name));
	if (missing.length > 0) throw new Error(`The 3D artwork is incomplete (${missing.join(', ')})`);
	return kit;
}

type Step = { fromX: number; fromY: number; toX: number; toY: number; turnFrom: number; turnTo: number };

export async function createBoardScene(
	host: HTMLElement,
	config: SceneConfig,
	events: SceneEvents
): Promise<BoardScene> {
	const kit = await loadKit(config.kitUrl, [...config.pieces, config.tokenPiece]);
	function piece(name: string): BufferGeometry {
		const geometry = kit.get(name);
		if (!geometry) throw new Error(`Unknown 3D piece: ${name}`);
		return geometry;
	}

	const TILE = config.tile ?? 4;
	const PITCH = ((config.pitchDeg ?? 65) * Math.PI) / 180;
	const SIN = Math.sin(PITCH);
	const COS = Math.cos(PITCH);
	const GLIDE_STEPS = config.glideSteps ?? 1;
	const STEP_MS = config.stepMs ?? 160;
	const CATCH_UP_MS = config.catchUpMs ?? 1000;
	const FOLLOW_TILE_PX = config.followTilePx ?? 28;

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
	const tokenMaterial = new MeshLambertMaterial({ vertexColors: true });
	const groundMaterial = new MeshLambertMaterial();
	const shadeMaterial = new MeshBasicMaterial({ color: 0x000000, transparent: true, opacity: 0.3, depthWrite: false });

	const plane = new PlaneGeometry(1, 1).rotateX(-Math.PI / 2);
	const disc = new CircleGeometry(1, 24).rotateX(-Math.PI / 2);

	const ground = new Mesh(plane, groundMaterial);
	ground.position.y = -0.3;
	ground.receiveShadow = true;

	const terrainGroup = new Group();
	const markerGroup = new Group();
	const trailGroup = new Group();
	const token = new Group();
	const tokenBody = new Mesh(piece(config.tokenPiece), tokenMaterial);
	const tokenShade = new Mesh(disc, shadeMaterial);
	tokenShade.scale.set(0.9, 1, 1.45);
	tokenShade.position.y = 0.035;
	token.add(tokenBody, tokenShade);
	scene.add(ground, terrainGroup, markerGroup, trailGroup, token);

	let gridW = 0;
	let gridH = 0;
	let overview = false;
	let followable = false;
	let frame = 0;
	let disposed = false;

	// Logical target (where the token will be once queued steps finish) and the drawn pose.
	let logical: { x: number; y: number; angle: number } | null = null;
	const pose = { x: 0, y: 0, angle: 0, dx: 0, dy: 0 };
	let queue: Step[] = [];
	let step: (Step & { started: number; duration: number }) | null = null;
	let bump: { dx: number; dy: number; started: number } | null = null;
	let activeTheme: SceneTheme = config.themes.light;
	let tokenDim = false;

	const motionQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
	const isInstant = () => motionQuery.matches || document.hidden;

	const ease = (t: number) => t * t * (3 - 2 * t);
	const stepDuration = (remaining: number) => Math.min(STEP_MS, CATCH_UP_MS / Math.max(1, remaining));

	// ---- filling the board ----------------------------------------------------

	const matrix = new Matrix4();
	const scaleVector = new Vector3();
	const tintColor = new Color();

	function matrixFor({ x, y, turns = 0, scale = 1 }: Placement): Matrix4 {
		matrix.makeRotationY((turns * Math.PI) / 2);
		if (scale !== 1) {
			scaleVector.set(scale, scale, scale);
			matrix.scale(scaleVector);
		}
		return matrix.setPosition(x * TILE, 0, y * TILE);
	}

	function clear(group: Group) {
		for (const child of group.children) (child as InstancedMesh).dispose();
		group.clear();
	}

	/** One instanced mesh per piece per chunk, so off-screen parts of large boards are culled. */
	function fill(group: Group, placements: readonly Placement[]) {
		clear(group);
		if (placements.length === 0) return;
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
			const tinted = batch.some((p) => p.tint !== undefined);
			batch.forEach((placement, i) => {
				mesh.setMatrixAt(i, matrixFor(placement));
				if (tinted) mesh.setColorAt(i, tintColor.setHex(placement.tint ?? 0xffffff));
			});
			if (tinted && mesh.instanceColor) mesh.instanceColor.needsUpdate = true;
			mesh.castShadow = config.castShadow ? config.castShadow.test(name) : false;
			mesh.receiveShadow = true;
			group.add(mesh);
		}
		renderer.shadowMap.needsUpdate = true;
	}

	function setGrid(width: number, height: number) {
		if (width === gridW && height === gridH) return;
		gridW = width;
		gridH = height;
		const span = Math.max(gridW, gridH) * TILE;
		const midX = ((gridW - 1) / 2) * TILE;
		const midZ = ((gridH - 1) / 2) * TILE;
		ground.position.set(midX, -0.3, midZ);
		ground.scale.set(span + 1200, 1, span + 1200);

		const reach = span * Math.SQRT1_2 + 4;
		sun.target.position.set(midX, 0, midZ);
		sun.position.copy(sun.target.position).addScaledVector(SUN, -(reach + 10));
		Object.assign(sun.shadow.camera, { left: -reach, right: reach, top: reach, bottom: -reach, near: 1, far: 2 * reach + 20 });
		sun.shadow.camera.updateProjectionMatrix();
		renderer.shadowMap.needsUpdate = true;
		requestDraw();
	}

	function applyTheme() {
		activeTheme = document.documentElement.classList.contains('dark') ? config.themes.dark : config.themes.light;
		sun.intensity = activeTheme.sun;
		sun.color.copy(activeTheme.sunColor);
		sky.intensity = activeTheme.sky * Math.PI;
		sky.color.copy(activeTheme.skyColor);
		sky.groundColor.copy(sky.color);
		groundMaterial.color.copy(activeTheme.ground);
		scene.background = activeTheme.ground;
		kitMaterial.color.copy(activeTheme.albedo);
		tokenMaterial.color.copy(activeTheme.albedo).multiplyScalar(tokenDim ? 0.4 : 1);
		requestDraw();
	}

	// ---- camera ---------------------------------------------------------------

	function frameCamera() {
		const { width, height } = renderer.domElement;
		const ratio = renderer.getPixelRatio();
		const [w, h] = [width / ratio, height / ratio];
		if (!w || !h || !gridW || !gridH) return;
		const fit = Math.min(w / (gridW + 1), h / ((gridH + 1) * SIN));
		if (fit < FOLLOW_TILE_PX !== followable) {
			followable = !followable;
			events.followable(followable);
		}
		const following = followable && !overview;
		const perPixel = TILE / (following ? FOLLOW_TILE_PX : fit);
		const [halfW, halfH] = [(w / 2) * perPixel, (h / 2) * perPixel];
		Object.assign(camera, { left: -halfW, right: halfW, top: halfH, bottom: -halfH });
		camera.updateProjectionMatrix();

		const midX = ((gridW - 1) / 2) * TILE;
		const midZ = ((gridH - 1) / 2) * TILE;
		const clamp = (value: number, mid: number, slack: number) => Math.max(mid - slack, Math.min(mid + slack, value));
		const slackX = Math.max(0, ((gridW + 1) / 2) * TILE - halfW);
		const slackZ = Math.max(0, ((gridH + 1) / 2) * TILE - halfH / SIN);
		const x = following ? clamp(pose.x * TILE, midX, slackX) : midX;
		const z = following ? clamp(pose.y * TILE, midZ, slackZ) : midZ;
		camera.position.set(x, SIN * CAMERA_DISTANCE, z + COS * CAMERA_DISTANCE);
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

	// ---- token motion ---------------------------------------------------------

	function snapTo(next: TokenState) {
		queue = [];
		step = null;
		bump = null;
		logical = { x: next.x, y: next.y, angle: next.heading };
		Object.assign(pose, { x: next.x, y: next.y, angle: next.heading, dx: 0, dy: 0 });
		events.settled?.();
	}

	function beginStep(started: number) {
		const next = queue.shift()!;
		step = { ...next, started, duration: stepDuration(queue.length + 1) };
	}

	function advance(now: number) {
		if (!step && queue.length > 0) beginStep(now);
		while (step) {
			// Frame timestamps can predate the event that started the step.
			const t = Math.max(0, (now - step.started) / step.duration);
			if (t < 1) {
				pose.x = step.fromX + (step.toX - step.fromX) * t;
				pose.y = step.fromY + (step.toY - step.fromY) * t;
				pose.angle = step.turnFrom + (step.turnTo - step.turnFrom) * ease(Math.min(1, t / 0.45));
				break;
			}
			Object.assign(pose, { x: step.toX, y: step.toY, angle: step.turnTo });
			step = null;
			if (queue.length > 0) beginStep(now);
			else events.settled?.();
		}
		if (bump) {
			const t = Math.max(0, Math.min(1, (now - bump.started) / NUDGE_MS));
			const reach = NUDGE_TILES * Math.sin(Math.PI * t);
			pose.dx = bump.dx * reach;
			pose.dy = bump.dy * reach;
			if (t === 1) {
				bump = null;
				pose.dx = 0;
				pose.dy = 0;
			}
		}
	}

	function setToken(next: TokenState | null) {
		token.visible = !!next;
		if (!next) return;
		token.scale.setScalar(next.scale ?? 1);
		tokenDim = !!next.dim;
		tokenMaterial.color.copy(activeTheme.albedo).multiplyScalar(tokenDim ? 0.4 : 1);
		if (!logical || next.snap || isInstant()) {
			snapTo(next);
			requestDraw();
			return;
		}
		const dx = next.x - logical.x;
		const dy = next.y - logical.y;
		const distance = Math.abs(dx) + Math.abs(dy);
		if (distance > GLIDE_STEPS) {
			snapTo(next);
			requestDraw();
			return;
		}
		const turnTo = nearestAngle(logical.angle, next.heading);
		if (distance === 0 && Math.abs(turnTo - logical.angle) < 1e-6) return;
		queue.push({
			fromX: logical.x,
			fromY: logical.y,
			toX: next.x,
			toY: next.y,
			turnFrom: logical.angle,
			turnTo
		});
		logical = { x: next.x, y: next.y, angle: turnTo };
		requestDraw();
	}

	// ---- drawing --------------------------------------------------------------

	function draw(now = performance.now()) {
		if (frame) cancelAnimationFrame(frame);
		frame = 0;
		if (disposed) return;
		advance(now);
		token.position.set((pose.x + pose.dx) * TILE, 0, (pose.y + pose.dy) * TILE);
		token.rotation.y = pose.angle;
		frameCamera();
		if (gridW && gridH) renderer.render(scene, camera);
		if (step || bump || queue.length > 0) requestDraw();
	}

	function requestDraw() {
		if (!frame && !disposed) frame = requestAnimationFrame(draw);
	}

	const catchUp = () => {
		if (!isInstant() || !logical) return;
		queue = [];
		step = null;
		bump = null;
		Object.assign(pose, { x: logical.x, y: logical.y, angle: logical.angle, dx: 0, dy: 0 });
		requestDraw();
		events.settled?.();
	};

	// ---- lifecycle ------------------------------------------------------------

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
		setGrid: (width, height) => {
			setGrid(width, height);
			requestDraw();
		},
		setTerrain: (placements) => {
			fill(terrainGroup, placements);
			requestDraw();
		},
		setMarkers: (placements) => {
			fill(markerGroup, placements);
			requestDraw();
		},
		setTrail: (placements) => {
			fill(trailGroup, placements);
			requestDraw();
		},
		setToken(token) {
			setToken(token);
			requestDraw();
		},
		bump(dx, dy) {
			if (!logical || isInstant()) return;
			bump = { dx, dy, started: performance.now() };
			requestDraw();
		},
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
			clear(trailGroup);
			for (const geometry of [...kit.values(), plane, disc]) geometry.dispose();
			for (const material of [kitMaterial, tokenMaterial, groundMaterial, shadeMaterial]) material.dispose();
			sun.dispose();
			renderer.dispose();
			// Browsers cap live contexts; do not wait for garbage collection.
			renderer.forceContextLoss();
			canvas.remove();
		}
	};
}
