import {
	BoxGeometry,
	BufferGeometry,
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
	Raycaster,
	Scene,
	Vector2,
	Vector3,
	WebGLRenderer,
	type Material
} from 'three';
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js';
import {
	COS,
	KIT_PIECES,
	SIN,
	TILE_WORLD,
	boardTopPad,
	normalizeRows,
	terrain,
	vehiclePiece,
	type CitySites,
	type Placement,
	type VehiclePiece
} from './board';
import kitUrl from './delivery-kit.glb?url';

export type DeliveryCar = {
	id: string;
	className: string;
	x: number;
	y: number;
	cargo: readonly unknown[];
	state?: string;
};

export type DeliveryCity = { width: number; height: number; rows: readonly string[] } & CitySites;

/** Everything the city scene draws. HTML badges and rings sit above the canvas, aligned by the board helpers. */
export type DeliveryView = {
	city: DeliveryCity;
	cars: readonly DeliveryCar[];
	/** CSS pixels per tile for this layout, shared with the DOM overlays. */
	tile: number;
	/** Car glide duration from the page, in milliseconds. */
	moveMs: number;
	/** Tooltip text for a tile under the pointer. */
	describe: (x: number, y: number) => string;
};

export type DeliverySceneEvents = {
	/** A map tile was clicked; the page decides whether it drives, builds or selects. */
	click(x: number, y: number): void;
	contextLost(): void;
};

export type DeliveryScene = {
	update(view: DeliveryView): void;
	dispose(): void;
};

const linear = (r: number, g: number, b: number) => new Color().setRGB(r, g, b);
const hex = (value: string) => new Color(value);

/** Lighting and backdrop for each theme; the kit keeps its painted colours and is dimmed for night. */
const THEMES = {
	light: {
		sun: 2.5,
		sunColor: linear(1, 0.95, 0.86),
		sky: 0.5,
		skyColor: linear(0.82, 0.88, 1),
		background: hex('#e2e8f0'),
		base: hex('#b9c7da'),
		hiddenTile: hex('#ced9e8'),
		albedo: new Color(1, 1, 1)
	},
	dark: {
		sun: 1.05,
		sunColor: linear(0.62, 0.72, 1),
		sky: 0.52,
		skyColor: linear(0.3, 0.38, 0.68),
		background: hex('#131d2f'),
		base: hex('#142136'),
		hiddenTile: hex('#20314e'),
		albedo: linear(0.36, 0.44, 0.62)
	}
};

const CAMERA_DISTANCE = 400;
const SUN = new Vector3(0.55, -1, 0.35).normalize();
const MAX_GLIDE_MS = 600;
const CAST_SHADOW = /^(Building_|Depot$|Charger$|Kitchen$|House)/;
const PICKABLE = /^(Building_|Depot$|Charger$|Kitchen$|House|Works$)/;

async function loadKit(): Promise<Map<string, BufferGeometry>> {
	const { scene } = await new GLTFLoader().loadAsync(kitUrl);
	const kit = new Map<string, BufferGeometry>();
	scene.traverse((node) => {
		if (!(node instanceof Mesh)) return;
		kit.set(node.name, node.geometry);
		(node.material as Material).dispose();
	});
	const missing = KIT_PIECES.filter((piece) => !kit.has(piece));
	if (missing.length > 0) throw new Error(`The 3D city artwork is incomplete (${missing.join(', ')})`);
	return kit;
}

function headingFor(dx: number, dy: number): number {
	// The models face north; north is 0, east is -PI/2, south is PI, west is PI/2.
	return Math.atan2(-dx, -dy);
}

/** The equivalent of `angle` nearest to `from`, so a car turns the short way. */
function nearestAngle(from: number, angle: number): number {
	return angle + Math.round((from - angle) / (2 * Math.PI)) * 2 * Math.PI;
}

const ease = (t: number) => t * t * (3 - 2 * t);

type Vehicle = {
	group: Group;
	body: Mesh;
	material: MeshLambertMaterial;
	piece: VehiclePiece;
	/** Target tile and drawn position, in tile coordinates. */
	x: number;
	y: number;
	fromX: number;
	fromY: number;
	drawnX: number;
	drawnY: number;
	started: number;
	duration: number;
	heading: number;
	fromHeading: number;
	toHeading: number;
	visible: boolean;
	stranded: boolean;
};

export async function createDeliveryScene(host: HTMLElement, events: DeliverySceneEvents): Promise<DeliveryScene> {
	const kit = await loadKit();
	const piece = (name: string) => kit.get(name)!;

	const renderer = new WebGLRenderer({ antialias: true });
	renderer.shadowMap.enabled = true;
	renderer.shadowMap.type = PCFShadowMap;
	renderer.shadowMap.autoUpdate = false;
	const canvas = renderer.domElement;
	canvas.style.cssText = 'position:absolute;inset:0;display:block;width:100%;height:100%;cursor:pointer;';
	canvas.setAttribute('aria-hidden', 'true');
	host.appendChild(canvas);

	const scene = new Scene();
	const camera = new OrthographicCamera(-1, 1, 1, -1, 1, 2 * CAMERA_DISTANCE + 200);
	const sky = new HemisphereLight();
	const sun = new DirectionalLight();
	sun.castShadow = true;
	sun.shadow.mapSize.set(2048, 2048);
	sun.shadow.normalBias = 0.06;
	scene.add(sky, sun, sun.target);

	const kitMaterial = new MeshLambertMaterial({ vertexColors: true });
	const baseMaterial = new MeshLambertMaterial();
	const hiddenMaterial = new MeshLambertMaterial();
	// The whole city sits on one slab; unexplored '?' tiles show it through as clean fog.
	const base = new Mesh(new BoxGeometry(1, 1, 1), baseMaterial);
	base.receiveShadow = true;
	scene.add(base);

	const terrainGroup = new Group();
	scene.add(terrainGroup);

	const shadowGeometry = new BoxGeometry(1, 1, 1);
	const shadowMaterial = new MeshBasicMaterial({ color: 0x000000, transparent: true, opacity: 0.22, depthWrite: false });

	const vehicles = new Map<string, Vehicle>();
	let pickables: { mesh: InstancedMesh; tiles: [number, number][] }[] = [];
	let pickMap = new Map<InstancedMesh, [number, number][]>();

	let view: DeliveryView | null = null;
	let theme = THEMES.light;
	let tilePx = 0;
	let cityW = 0;
	let cityH = 0;
	let terrainKey = '';
	let frame = 0;
	let disposed = false;
	let lastW = 0;
	let lastH = 0;
	let lastDpr = 0;

	const motionQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
	const isInstant = () => motionQuery.matches || document.hidden;

	// ---- theme ----------------------------------------------------------------

	function paintVehicle(v: Vehicle) {
		if (v.stranded) v.material.color.setRGB(theme.albedo.r, theme.albedo.g * 0.35, theme.albedo.b * 0.35);
		else v.material.color.copy(theme.albedo);
	}

	function applyTheme() {
		theme = document.documentElement.classList.contains('dark') ? THEMES.dark : THEMES.light;
		sun.intensity = theme.sun;
		sun.color.copy(theme.sunColor);
		sky.intensity = theme.sky * Math.PI;
		sky.color.copy(theme.skyColor);
		sky.groundColor.copy(theme.skyColor);
		baseMaterial.color.copy(theme.base);
		hiddenMaterial.color.copy(theme.hiddenTile);
		scene.background = theme.background;
		kitMaterial.color.copy(theme.albedo);
		for (const v of vehicles.values()) paintVehicle(v);
		requestDraw();
	}

	// ---- terrain --------------------------------------------------------------

	const matrix = new Matrix4();

	function matrixFor({ x, y, turns = 0 }: Placement): Matrix4 {
		return matrix.makeRotationY((turns * Math.PI) / 2).setPosition(x * TILE_WORLD, 0, y * TILE_WORLD);
	}

	function clear(group: Group) {
		for (const child of group.children) (child as InstancedMesh).dispose();
		group.clear();
	}

	function fillTerrain(placements: Placement[]) {
		clear(terrainGroup);
		pickables = [];
		pickMap = new Map();
		const batches = new Map<string, Placement[]>();
		for (const placement of placements) {
			const batch = batches.get(placement.piece);
			if (batch) batch.push(placement);
			else batches.set(placement.piece, [placement]);
		}
		for (const [name, batch] of batches) {
			// Unexplored tiles take their shade from the active theme, not the kit's painted colour.
			const mesh = new InstancedMesh(piece(name), name === 'Hidden' ? hiddenMaterial : kitMaterial, batch.length);
			batch.forEach((placement, i) => mesh.setMatrixAt(i, matrixFor(placement)));
			mesh.castShadow = CAST_SHADOW.test(name);
			mesh.receiveShadow = true;
			terrainGroup.add(mesh);
			if (PICKABLE.test(name)) {
				const tiles = batch.map(({ x, y }) => [x, y] as [number, number]);
				pickMap.set(mesh, tiles);
				pickables.push({ mesh, tiles });
			}
		}
		renderer.shadowMap.needsUpdate = true;
	}

	// ---- camera and layout ----------------------------------------------------

	function applyLayout(force: boolean) {
		if (!tilePx || !cityW || !cityH) return;
		const rect = host.getBoundingClientRect();
		const w = Math.max(1, rect.width || 1);
		const h = Math.max(1, rect.height || 1);
		const dpr = Math.min(window.devicePixelRatio || 1, 2);
		if (force || w !== lastW || h !== lastH || dpr !== lastDpr) {
			lastW = w;
			lastH = h;
			lastDpr = dpr;
			renderer.setPixelRatio(dpr);
			renderer.setSize(w, h, false);
		}
		// Screen pixels per world unit; the tile rectangle is tilePx wide and tilePx * SIN tall.
		const scale = tilePx / TILE_WORLD;
		Object.assign(camera, {
			left: -w / (2 * scale),
			right: w / (2 * scale),
			top: h / (2 * scale),
			bottom: -h / (2 * scale),
			near: 1,
			far: 2 * CAMERA_DISTANCE + 200
		});
		camera.updateProjectionMatrix();

		const midX = ((cityW - 1) / 2) * TILE_WORLD;
		const midZ = ((cityH - 1) / 2) * TILE_WORLD;
		const topPad = boardTopPad(tilePx);
		const targetZ = midZ - topPad / (2 * scale * SIN);
		camera.position.set(midX, SIN * CAMERA_DISTANCE, targetZ + COS * CAMERA_DISTANCE);
		camera.lookAt(midX, 0, targetZ);

		const span = Math.max(cityW, cityH) * TILE_WORLD;
		const reach = span * 0.78 + 10;
		sun.target.position.set(midX, 0, midZ);
		sun.position.copy(sun.target.position).addScaledVector(SUN, -(reach + 20));
		Object.assign(sun.shadow.camera, { left: -reach, right: reach, top: reach, bottom: -reach, near: 1, far: 2 * reach + 60 });
		sun.shadow.camera.updateProjectionMatrix();
		renderer.shadowMap.needsUpdate = true;
		requestDraw();
	}

	// ---- pointer --------------------------------------------------------------

	const raycaster = new Raycaster();
	const pointer = new Vector2();

	function tileAt(clientX: number, clientY: number): { x: number; y: number } | null {
		if (!cityW || !cityH) return null;
		const rect = canvas.getBoundingClientRect();
		if (!rect.width || !rect.height) return null;
		pointer.set(((clientX - rect.left) / rect.width) * 2 - 1, -((clientY - rect.top) / rect.height) * 2 + 1);
		raycaster.setFromCamera(pointer, camera);
		// Tall pieces first: clicking a roof picks the tile it stands on, not the ground behind it.
		const hits = raycaster.intersectObjects(pickables.map((p) => p.mesh), false);
		for (const hit of hits) {
			const tiles = pickMap.get(hit.object as InstancedMesh);
			if (tiles && hit.instanceId !== undefined) return { x: tiles[hit.instanceId][0], y: tiles[hit.instanceId][1] };
		}
		const { origin, direction } = raycaster.ray;
		if (Math.abs(direction.y) < 1e-6) return null;
		const t = -origin.y / direction.y;
		if (t < 0) return null;
		const x = Math.floor((origin.x + direction.x * t) / TILE_WORLD + 0.5);
		const y = Math.floor((origin.z + direction.z * t) / TILE_WORLD + 0.5);
		if (x < 0 || y < 0 || x >= cityW || y >= cityH) return null;
		return { x, y };
	}

	let hoverKey = '';
	function onPointerMove(event: PointerEvent) {
		if (event.pointerType === 'touch') return;
		const tile = tileAt(event.clientX, event.clientY);
		const key = tile ? `${tile.x},${tile.y}` : '';
		if (key === hoverKey) return;
		hoverKey = key;
		canvas.title = tile && view ? view.describe(tile.x, tile.y) : '';
	}

	function onPointerLeave() {
		hoverKey = '';
		canvas.title = '';
	}

	function onClick(event: MouseEvent) {
		const tile = tileAt(event.clientX, event.clientY);
		if (tile) events.click(tile.x, tile.y);
	}

	// ---- vehicles -------------------------------------------------------------

	function addVehicle(car: DeliveryCar): Vehicle {
		const material = new MeshLambertMaterial({ vertexColors: true });
		const pieceName = vehiclePiece(car.className);
		const body = new Mesh(piece(pieceName), material);
		const group = new Group();
		const shade = new Mesh(shadowGeometry, shadowMaterial);
		shade.scale.set(1.5, 0.02, 2.9);
		shade.position.y = 0.03;
		group.add(body, shade);
		group.position.set(car.x * TILE_WORLD, 0, car.y * TILE_WORLD);
		scene.add(group);
		const vehicle: Vehicle = {
			group,
			body,
			material,
			piece: pieceName,
			x: car.x,
			y: car.y,
			fromX: car.x,
			fromY: car.y,
			drawnX: car.x,
			drawnY: car.y,
			started: 0,
			duration: 0,
			heading: 0,
			fromHeading: 0,
			toHeading: 0,
			visible: true,
			stranded: false
		};
		paintVehicle(vehicle);
		return vehicle;
	}

	function removeVehicle(v: Vehicle) {
		scene.remove(v.group);
		v.material.dispose();
	}

	const snapVehicle = (v: Vehicle, x: number, y: number, heading: number) => {
		Object.assign(v, {
			x,
			y,
			fromX: x,
			fromY: y,
			drawnX: x,
			drawnY: y,
			heading,
			fromHeading: heading,
			toHeading: heading,
			started: 0,
			duration: 0
		});
	};

	function reconcile(next: DeliveryView) {
		const rows = next.city.rows;
		const now = performance.now();
		const instant = isInstant() || next.moveMs <= 0;
		const atTile = new Map<string, DeliveryCar[]>();
		for (const car of next.cars) {
			const glyph = rows[car.y]?.[car.x];
			if (!glyph || glyph === '?') continue;
			const key = `${car.x},${car.y}`;
			const list = atTile.get(key);
			if (list) list.push(car);
			else atTile.set(key, [car]);
		}
		const seen = new Set<string>();
		for (const car of next.cars) {
			seen.add(car.id);
			let v = vehicles.get(car.id);
			if (!v) {
				v = addVehicle(car);
				vehicles.set(car.id, v);
			}
			const glyph = rows[car.y]?.[car.x];
			// Fog hides cars, and cars sharing a tile draw only the first, matching the 2D map.
			const first = !!glyph && glyph !== '?' && atTile.get(`${car.x},${car.y}`)?.[0]?.id === car.id;
			const wasVisible = v.visible;
			v.visible = first;
			v.group.visible = first;
			if (!first) continue;

			const pieceName = vehiclePiece(car.className);
			if (pieceName !== v.piece) {
				v.body.geometry = piece(pieceName);
				v.piece = pieceName;
			}
			const stranded = car.state === 'STRANDED';
			if (stranded !== v.stranded) {
				v.stranded = stranded;
				paintVehicle(v);
			}
			if (!wasVisible) {
				const heading = car.x !== v.x || car.y !== v.y ? headingFor(car.x - v.x, car.y - v.y) : v.heading;
				snapVehicle(v, car.x, car.y, heading);
				continue;
			}
			if (car.x === v.x && car.y === v.y) continue;
			const dx = car.x - v.x;
			const dy = car.y - v.y;
			const distance = Math.abs(dx) + Math.abs(dy);
			const turnTo = nearestAngle(v.heading, headingFor(dx, dy));
			if (instant || distance !== 1) {
				// No route history: never glide a shortcut across a city block.
				snapVehicle(v, car.x, car.y, turnTo);
				continue;
			}
			v.fromX = v.drawnX;
			v.fromY = v.drawnY;
			v.x = car.x;
			v.y = car.y;
			v.fromHeading = v.heading;
			v.toHeading = turnTo;
			v.started = now;
			v.duration = Math.min(next.moveMs, MAX_GLIDE_MS);
		}
		for (const [id, v] of vehicles) {
			if (seen.has(id)) continue;
			removeVehicle(v);
			vehicles.delete(id);
		}
	}

	function advance(now: number): boolean {
		let moving = false;
		for (const v of vehicles.values()) {
			if (!v.visible) continue;
			if (v.x !== v.fromX || v.y !== v.fromY) {
				const t = Math.max(0, Math.min(1, (now - v.started) / Math.max(1, v.duration)));
				v.drawnX = v.fromX + (v.x - v.fromX) * t;
				v.drawnY = v.fromY + (v.y - v.fromY) * t;
				v.heading = v.fromHeading + (v.toHeading - v.fromHeading) * ease(Math.min(1, t / 0.5));
				if (t >= 1) {
					v.drawnX = v.x;
					v.drawnY = v.y;
					v.heading = v.toHeading;
					v.fromX = v.x;
					v.fromY = v.y;
				} else {
					moving = true;
				}
			}
			v.group.position.set(v.drawnX * TILE_WORLD, 0, v.drawnY * TILE_WORLD);
			v.group.rotation.y = v.heading;
		}
		return moving;
	}

	// ---- drawing --------------------------------------------------------------

	function draw(now = performance.now()) {
		if (frame) cancelAnimationFrame(frame);
		frame = 0;
		if (disposed) return;
		const moving = advance(now);
		renderer.render(scene, camera);
		if (moving) requestDraw();
	}

	function requestDraw() {
		if (!frame && !disposed) frame = requestAnimationFrame(draw);
	}

	function update(next: DeliveryView) {
		view = next;
		const { width, height } = next.city;
		const sizeChanged = width !== cityW || height !== cityH;
		const tileChanged = next.tile !== tilePx;
		cityW = width;
		cityH = height;
		tilePx = next.tile;
		if (sizeChanged) {
			base.scale.set(width * TILE_WORLD, 1, height * TILE_WORLD);
			base.position.set(((width - 1) / 2) * TILE_WORLD, -0.6, ((height - 1) / 2) * TILE_WORLD);
		}
		if (sizeChanged || tileChanged) applyLayout(true);

		const normalized = normalizeRows(next.city.rows, next.city);
		const key = `${width}:${height}:` + normalized.join('\n');
		if (key !== terrainKey) {
			terrainKey = key;
			fillTerrain(terrain(normalized));
		}
		reconcile(next);
		requestDraw();
	}

	// ---- lifecycle ------------------------------------------------------------

	const catchUp = () => {
		if (!isInstant()) return;
		for (const v of vehicles.values()) {
			v.drawnX = v.x;
			v.drawnY = v.y;
			v.fromX = v.x;
			v.fromY = v.y;
			v.heading = v.toHeading;
			v.duration = 0;
		}
		requestDraw();
	};
	const contextLost = () => events.contextLost();
	const resizeObserver = new ResizeObserver(() => {
		applyLayout(false);
		requestDraw();
	});
	const themeObserver = new MutationObserver(applyTheme);
	canvas.addEventListener('click', onClick);
	canvas.addEventListener('pointermove', onPointerMove);
	canvas.addEventListener('pointerleave', onPointerLeave);
	canvas.addEventListener('webglcontextlost', contextLost);
	document.addEventListener('visibilitychange', catchUp);
	motionQuery.addEventListener('change', catchUp);
	resizeObserver.observe(host);
	themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] });
	applyTheme();

	return {
		update,
		dispose() {
			disposed = true;
			if (frame) cancelAnimationFrame(frame);
			resizeObserver.disconnect();
			themeObserver.disconnect();
			document.removeEventListener('visibilitychange', catchUp);
			motionQuery.removeEventListener('change', catchUp);
			canvas.removeEventListener('click', onClick);
			canvas.removeEventListener('pointermove', onPointerMove);
			canvas.removeEventListener('pointerleave', onPointerLeave);
			canvas.removeEventListener('webglcontextlost', contextLost);
			clear(terrainGroup);
			for (const v of vehicles.values()) removeVehicle(v);
			vehicles.clear();
			base.geometry.dispose();
			shadowGeometry.dispose();
			for (const geometry of kit.values()) geometry.dispose();
			for (const material of [kitMaterial, baseMaterial, hiddenMaterial, shadowMaterial]) material.dispose();
			sun.dispose();
			renderer.dispose();
			// Browsers cap live contexts; do not wait for garbage collection.
			renderer.forceContextLoss();
			canvas.remove();
		}
	};
}
