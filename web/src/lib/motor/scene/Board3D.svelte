<script lang="ts">
	import SceneHost from '$lib/board3d/SceneHost.svelte';
	import type { SceneEvents, SceneHandle } from '$lib/board3d/types';
	import type { MotorSceneView } from './board';

	let {
		data,
		onerror,
		maxHeight = 'min(calc(100dvh - 12rem), 60vh)'
	}: {
		data: MotorSceneView;
		onerror: (message: string) => void;
		maxHeight?: string;
	} = $props();

	// Three.js (~158 KB gzip) must stay out of the bundle until 3D is actually shown;
	// a static import here would load it for 2D players too.
	const load = (host: HTMLElement, events: SceneEvents): Promise<SceneHandle<MotorSceneView>> =>
		import('./renderer').then((m) => m.createMotorScene(host, events));

	const aspect = $derived((data.map.width || 1) / Math.max(1, data.map.height));
</script>

<SceneHost view={data} {load} {onerror} {aspect} {maxHeight} followLabel="Follow the robot" />
