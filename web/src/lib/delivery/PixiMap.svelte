<script lang="ts">
	import { onMount } from 'svelte';
	import type { CarView, CityView } from './api';
	import type { Application, Container, GraphicsContext } from 'pixi.js';

	type MapCar = Pick<CarView, 'id' | 'className' | 'x' | 'y'> & { state?: CarView['state'] };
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
		const contexts = new Map<string, GraphicsContext>();
		const vehicles = new Map<string, {
			node: Container; targetX: number; targetY: number;
			fromX: number; fromY: number; started: number; duration: number;
		}>();
		let visibilityChanged = () => {};
		let motionChanged = () => {};

		void (async () => {
			const { Application, Container, Graphics, GraphicsContext, Color } = await import('pixi.js');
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
			let paletteKey = '';
			let palette: Record<string, number> = {};

			function readPalette() {
				const style = getComputedStyle(host);
				const names = ['map', 'road', 'road-marking', 'ground', 'water', 'building', 'roof-edge', 'depot', 'charger', 'kitchen', 'customer', 'ink', 'danger', 'warn', 'body', 'surface'];
				const values = names.map(name => style.getPropertyValue(`--color-${name}`).trim());
				const key = values.join('|');
				if (key === paletteKey) return;
				paletteKey = key;
				palette = Object.fromEntries(names.map((name, i) => [name, new Color(values[i]).toNumber()]));
				// Detach all users before destroying shared geometry.
				for (const node of terrain.removeChildren()) node.destroy();
				for (const vehicle of vehicles.values()) vehicle.node.destroy({ children: true });
				vehicles.clear();
				for (const context of contexts.values()) context.destroy();
				contexts.clear();
				terrainKey = '';
			}

			function terrainContext(glyph: string) {
				const ch = /^[1-9]$/.test(glyph) ? '.' : glyph;
				const key = `tile:${ch}`;
				let context = contexts.get(key);
				if (context) return context;
				context = new GraphicsContext();
				const color = palette[({ '.': 'road', ',': 'ground', '#': 'water', B: 'building', D: 'depot', C: 'charger', K: 'kitchen', H: 'customer', h: 'road', L: 'road', X: 'warn', '?': 'map' } as Record<string, string>)[ch] ?? 'map'];
				context.rect(0, 0, 32, 32).fill(color);
				const ink = palette.surface;
				if (ch === 'B') {
					context.rect(2, 2, 28, 28).stroke({ color: palette['roof-edge'], width: 1 });
					context.rect(7, 7, 18, 4).fill({ color: palette['roof-edge'], alpha: 0.5 });
				} else if (ch === '#') {
					context.moveTo(4, 11).lineTo(13, 9).lineTo(24, 11).moveTo(8, 23).lineTo(19, 21).lineTo(29, 23).stroke({ color: ink, alpha: 0.3, width: 1 });
				} else if (ch === 'H' || ch === 'h') {
					context.poly([6, 15, 16, 6, 26, 15]).stroke({ color: ch === 'h' ? palette.customer : ink, width: 2 });
					context.rect(9, 15, 14, 12).fill({ color: ch === 'h' ? palette.customer : ink, alpha: ch === 'h' ? 0.4 : 0.9 });
					context.rect(14, 20, 4, 7).fill(color);
				} else if (ch === 'C') {
					context.poly([18, 4, 9, 18, 16, 18, 13, 29, 24, 13, 17, 13]).fill(ink);
				} else if (ch === 'D') {
					context.poly([5, 13, 16, 5, 27, 13]).stroke({ color: ink, width: 2 });
					context.rect(7, 14, 18, 14).stroke({ color: ink, width: 2 });
					context.rect(12, 19, 8, 9).fill(ink);
				} else if (ch === 'K') {
					context.roundRect(7, 12, 18, 15, 3).fill(ink);
					context.circle(10, 10, 5).circle(16, 7, 5).circle(22, 10, 5).fill(ink);
					context.moveTo(11, 20).lineTo(21, 20).stroke({ color, width: 2 });
				} else if (ch === 'L') {
					context.moveTo(16, 3).lineTo(16, 29).stroke({ color: palette.charger, width: 3, alpha: 0.5 });
				} else if (ch === 'X' || ch === '?') {
					context.moveTo(3, 3).lineTo(29, 29).moveTo(3, 19).lineTo(13, 29).moveTo(19, 3).lineTo(29, 13).stroke({ color: palette['roof-edge'], width: 2, alpha: 0.6 });
				}
				contexts.set(key, context);
				return context;
			}

			function vehicleContext(car: MapCar) {
				const key = `car:${car.className}:${car.state === 'STRANDED'}`;
				let context = contexts.get(key);
				if (context) return context;
				context = new GraphicsContext();
				const narrow = /bike|scooter/i.test(car.className);
				const x = narrow ? 11 : 6;
				const width = narrow ? 10 : 20;
				context.roundRect(x - 2, 8, width + 4, 6, 2).roundRect(x - 2, 21, width + 4, 6, 2).fill(palette.ink);
				context.roundRect(x, 3, width, 26, 4).fill(car.state === 'STRANDED' ? palette.danger : palette.charger);
				context.roundRect(x + 2, 8, width - 4, 6, 1).fill(palette.road);
				context.rect(x + 2, 23, width - 4, 3).fill(palette['road-marking']);
				contexts.set(key, context);
				return context;
			}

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
				readPalette();
				instance.renderer.resize(city.width * tile, city.height * tile);
				instance.stage.scale.set(tile / 32);
				const key = `${city.width}:${city.height}:${city.rows.join('\n')}`;
				if (key !== terrainKey) {
					for (const node of terrain.removeChildren()) node.destroy();
					for (let y = 0; y < city.rows.length; y++) {
						for (let x = 0; x < city.rows[y].length; x++) {
							const node = new Graphics(terrainContext(city.rows[y][x]));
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
						const node = new Graphics(vehicleContext(car));
						node.position.set(car.x * 32, car.y * 32);
						fleet.addChild(node);
						vehicle = { node, targetX: car.x, targetY: car.y, fromX: car.x * 32, fromY: car.y * 32, started: now, duration: 0 };
						vehicles.set(car.id, vehicle);
					}
					(vehicle.node as InstanceType<typeof Graphics>).context = vehicleContext(car);
					const position = `${car.x},${car.y}`;
					vehicle.node.visible = !seen.has(position);
					seen.add(position);
					if (vehicle.targetX !== car.x || vehicle.targetY !== car.y) {
						const distance = Math.max(Math.abs(car.x - vehicle.targetX), Math.abs(car.y - vehicle.targetY));
						vehicle.fromX = vehicle.node.x;
						vehicle.fromY = vehicle.node.y;
						vehicle.targetX = car.x; vehicle.targetY = car.y;
						vehicle.started = now;
						vehicle.duration = motion.matches || document.hidden ? 0 : Math.min(moveMs * distance, 600);
					}
				}
				for (const [id, vehicle] of vehicles) {
					if (!ids.has(id)) { vehicle.node.destroy(); vehicles.delete(id); }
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
			for (const context of contexts.values()) context.destroy();
		};
	});
</script>

<div bind:this={host} class="pointer-events-none absolute inset-0" aria-hidden="true"></div>
