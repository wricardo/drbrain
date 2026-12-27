<script lang="ts">
	import { onMount } from 'svelte';
	import type { DeliveryCar, DeliveryCity, DeliveryScene } from './renderer';

	let {
		city,
		cars,
		tile,
		moveMs,
		describe,
		onready,
		onerror,
		ontileclick
	}: {
		city: DeliveryCity;
		cars: readonly DeliveryCar[];
		tile: number;
		moveMs: number;
		describe: (x: number, y: number) => string;
		onready: () => void;
		onerror: (message: string) => void;
		ontileclick: (x: number, y: number) => void;
	} = $props();

	let host: HTMLDivElement;
	let scene = $state.raw<DeliveryScene | null>(null);

	const view = $derived({ city, cars, tile, moveMs, describe });

	$effect(() => {
		scene?.update(view);
	});

	onMount(() => {
		let disposed = false;
		void (async () => {
			// Three.js (~160 KB gzip) stays out of the bundle until 3D is actually shown;
			// a static import here would ship it to 2D tiles and PixiJS players too.
			const { createDeliveryScene } = await import('./renderer');
			if (disposed) return;
			const created = await createDeliveryScene(host, {
				click: (x, y) => ontileclick(x, y),
				contextLost: () => onerror('The 3D city lost access to the graphics card.')
			});
			if (disposed) {
				created.dispose();
				return;
			}
			scene = created;
			onready();
		})().catch((error) => {
			console.error('3D city failed', error);
			if (!disposed) onerror('The 3D city could not start in this browser.');
		});
		return () => {
			disposed = true;
			scene?.dispose();
			scene = null;
		};
	});
</script>

<div bind:this={host} class="absolute inset-0" data-testid="city-3d"></div>
