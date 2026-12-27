<script lang="ts">
	import SceneHost from '$lib/board3d/SceneHost.svelte';
	import type { SceneEvents, SceneHandle } from '$lib/board3d/types';
	import { levelSize, type MazesSceneView } from './board';

	let { data, onerror }: { data: MazesSceneView | null; onerror: (message: string) => void } = $props();

	// Three.js (~158 KB gzip) must stay out of the bundle until 3D is actually shown;
	// a static import here would load it for 2D players too.
	const load = (host: HTMLElement, events: SceneEvents): Promise<SceneHandle<MazesSceneView>> =>
		import('./renderer').then((m) => m.createMazesScene(host, events));

	const aspect = $derived.by(() => {
		if (!data) return 1;
		const { width, height } = levelSize(data.view.rows);
		return (width || 1) / Math.max(1, height);
	});
</script>

<SceneHost view={data} {load} {onerror} {aspect} maxHeight="calc(100dvh - 13rem)" followLabel="Follow the miner" />
