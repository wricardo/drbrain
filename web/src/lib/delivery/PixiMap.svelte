<script lang="ts">
	import { onMount } from 'svelte';
	import type { CarView, CityView } from './api';
	import type { Application, Container, Spritesheet, Sprite } from 'pixi.js';
	import { terrainFrame, vehicleFrame } from './pixiFrames';

	type MapCar = Pick<CarView, 'id' | 'className' | 'x' | 'y' | 'cargo'> & { state?: CarView['state'] };
	let { city, cars, tile, moveMs, onready, onerror }: {
		city: CityView; cars: MapCar[]; tile: number; moveMs: number;
		onready: () => void; onerror: (message: string) => void;
	} = $props();
	let host: HTMLDivElement;
	let refresh: (() => void) | undefined;
	$effect(() => { city; cars; tile; moveMs; refresh?.(); });

	onMount(() => {
		let disposed = false;
		let app: Application | undefined;
		let frame = 0;
		let observer: MutationObserver | undefined;
		const motion = window.matchMedia('(prefers-reduced-motion: reduce)');
		const vehicles = new Map<string, {
			node: Container; sprite: Sprite; targetX: number; targetY: number;
			fromX: number; fromY: number; started: number; duration: number;
		}>();
		let visibilityChanged = () => {};
		let motionChanged = () => {};

		void (async () => {
			const { Application, Container, Sprite, Assets } = await import('pixi.js');
			const [lightSheet, darkSheet, vehicleSheet] = await Promise.all([
				Assets.load<Spritesheet>('/assets/delivery/terrain-light/spritesheet.json'),
				Assets.load<Spritesheet>('/assets/delivery/terrain-dark/spritesheet.json'),
				Assets.load<Spritesheet>('/assets/delivery/vehicles/spritesheet.json')
			]);
			for (const [sheet, count] of [[lightSheet, 16], [darkSheet, 16], [vehicleSheet, 12]] as const) {
				for (let i = 0; i < count; i++) if (!sheet.textures[`frame_${i}`]) throw new Error('Incomplete Delivery artwork atlas');
			}
			if (disposed) return;
			const instance = new Application();
			await instance.init({
				preference: 'webgl', autoStart: false, sharedTicker: false,
				width: city.width * tile, height: city.height * tile,
				resolution: Math.min(window.devicePixelRatio || 1, 2),
				autoDensity: true, antialias: true, backgroundAlpha: 0
			});
			if (disposed) { instance.destroy(true, { children: true }); return; }
			app = instance;
			host.appendChild(instance.canvas);
			instance.canvas.setAttribute('aria-hidden', 'true');
			instance.canvas.addEventListener('webglcontextlost', contextLost);
			const terrain = new Container();
			const fleet = new Container();
			instance.stage.eventMode = 'none';
			instance.stage.addChild(terrain, fleet);
			let terrainKey = '';
			let themeKey = '';

			function draw(now: number) {
				frame = 0;
				let moving = false;
				for (const vehicle of vehicles.values()) {
					const progress = motion.matches || document.hidden || vehicle.duration === 0 ? 1 : Math.min(1, (now - vehicle.started) / vehicle.duration);
					vehicle.node.position.set(
						vehicle.fromX + (vehicle.targetX * 32 - vehicle.fromX) * progress,
						vehicle.fromY + (vehicle.targetY * 32 - vehicle.fromY) * progress
					);
					moving ||= progress < 1;
				}
				instance.render();
				if (moving && !disposed) frame = requestAnimationFrame(draw);
			}

			refresh = () => {
				if (disposed) return;
				const dark = document.documentElement.classList.contains('dark');
				const nextTheme = dark ? 'dark' : 'light';
				if (nextTheme !== themeKey) { themeKey = nextTheme; terrainKey = ''; }
				const sheet = dark ? darkSheet : lightSheet;
				if (instance.screen.width !== city.width * tile || instance.screen.height !== city.height * tile) {
					instance.renderer.resize(city.width * tile, city.height * tile);
				}
				instance.stage.scale.set(tile / 32);
				// Car digits overlay roads; moving them must not rebuild terrain.
				const key = `${city.width}:${city.height}:${city.rows.join('\n').replace(/[1-9]/g, '.')}`;
				if (key !== terrainKey) {
					for (const node of terrain.removeChildren()) node.destroy();
					for (let y = 0; y < city.rows.length; y++) {
						for (let x = 0; x < city.rows[y].length; x++) {
							const node = new Sprite(sheet.textures[`frame_${terrainFrame(city.rows[y][x], x, y)}`]);
							node.anchor.set(0);
							node.position.set(x * 32, y * 32);
							terrain.addChild(node);
						}
					}
					terrainKey = key;
				}
				const now = performance.now();
				const seen = new Set<string>();
				const ids = new Set<string>();
				for (const car of cars) {
					const glyph = city.rows[car.y]?.[car.x];
					if (!glyph || glyph === '?') continue;
					ids.add(car.id);
					let vehicle = vehicles.get(car.id);
					if (!vehicle) {
						const node = new Container();
						const sprite = new Sprite(vehicleSheet.textures[`frame_${vehicleFrame(car)}`]);
						sprite.anchor.set(0);
						sprite.position.set(2, 2);
						sprite.width = 28; sprite.height = 28;
						node.addChild(sprite);
						node.position.set(car.x * 32, car.y * 32);
						fleet.addChild(node);
						vehicle = { node, sprite, targetX: car.x, targetY: car.y, fromX: car.x * 32, fromY: car.y * 32, started: now, duration: 0 };
						vehicles.set(car.id, vehicle);
					}
					vehicle.sprite.texture = vehicleSheet.textures[`frame_${vehicleFrame(car)}`];
					const position = `${car.x},${car.y}`;
					vehicle.node.visible = !seen.has(position);
					seen.add(position);
					if (vehicle.targetX !== car.x || vehicle.targetY !== car.y) {
						const distance = Math.abs(car.x - vehicle.targetX) + Math.abs(car.y - vehicle.targetY);
						vehicle.fromX = vehicle.node.x;
						vehicle.fromY = vehicle.node.y;
						vehicle.targetX = car.x; vehicle.targetY = car.y;
						vehicle.started = now;
						// No route history: never animate a shortcut through buildings.
						vehicle.duration = motion.matches || document.hidden || distance !== 1 ? 0 : Math.min(moveMs, 600);
					}
				}
				for (const [id, vehicle] of vehicles) {
					if (!ids.has(id)) { vehicle.node.destroy({ children: true }); vehicles.delete(id); }
				}
				if (frame) cancelAnimationFrame(frame);
				draw(now);
			};
			visibilityChanged = () => refresh?.();
			motionChanged = () => refresh?.();
			document.addEventListener('visibilitychange', visibilityChanged);
			motion.addEventListener('change', motionChanged);
			observer = new MutationObserver(() => refresh?.());
			observer.observe(document.documentElement, { attributes: true, attributeFilter: ['class', 'data-game'] });
			refresh();
			onready();
		})().catch(error => {
			if (!disposed) onerror(error instanceof Error ? error.message : String(error));
		});
		function contextLost() { if (!disposed) onerror('The GPU context was lost. Switch to Current map to continue.'); }
		return () => {
			disposed = true;
			refresh = undefined;
			if (frame) cancelAnimationFrame(frame);
			observer?.disconnect();
			document.removeEventListener('visibilitychange', visibilityChanged);
			motion.removeEventListener('change', motionChanged);
			if (app) {
				app.canvas.removeEventListener('webglcontextlost', contextLost);
				app.destroy(true, { children: true });
			}
		};
	});
</script>

<div bind:this={host} class="pointer-events-none absolute inset-0" aria-hidden="true"></div>
