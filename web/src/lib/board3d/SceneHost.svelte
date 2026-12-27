<script lang="ts" generics="V">
	import { onMount } from 'svelte';
	import type { SceneEvents, SceneHandle } from './types';

	let {
		view,
		load,
		onerror,
		onsettled,
		aspect = 1.08,
		maxHeight = 'calc(100dvh - 9rem)',
		overviewLabel = 'Whole map',
		followLabel = 'Follow the car',
		testid = 'board-3d'
	}: {
		/** Null until the first map data arrives. */
		view: V | null;
		load: (host: HTMLElement, events: SceneEvents) => Promise<SceneHandle<V>>;
		onerror: (message: string) => void;
		onsettled?: () => void;
		/** Board width / height, used to reserve the right space before the canvas starts. */
		aspect?: number;
		maxHeight?: string;
		overviewLabel?: string;
		followLabel?: string;
		testid?: string;
	} = $props();

	let host: HTMLDivElement;
	let scene = $state.raw<SceneHandle<V> | null>(null);
	let followable = $state(false);
	let overview = $state(false);

	$effect(() => {
		if (view !== null) scene?.update(view);
	});
	$effect(() => scene?.setOverview(overview));

	onMount(() => {
		let disposed = false;
		void (async () => {
			const created = await load(host, {
				followable: (on) => (followable = on),
				contextLost: () => onerror('The 3D board lost access to the graphics card.'),
				settled: () => onsettled?.()
			});
			if (disposed) created.dispose();
			else scene = created;
		})().catch((error) => {
			console.error('3D board failed', error);
			if (!disposed) onerror('The 3D board could not start in this browser.');
		});
		return () => {
			disposed = true;
			scene?.dispose();
		};
	});
</script>

<div class="board-3d" style="--board-aspect: {aspect}; --board-max-h: {maxHeight};">
	<div bind:this={host} class="canvas" aria-hidden="true" data-testid={testid}></div>
	{#if !scene || view === null}
		<p class="absolute inset-0 grid place-items-center text-sm text-[var(--db-muted)]">Loading the 3D board…</p>
	{:else if followable}
		<button
			type="button"
			onclick={() => (overview = !overview)}
			aria-pressed={overview}
			class="absolute right-2 top-2 min-h-11 rounded-lg border border-[var(--db-control)] bg-[var(--db-surface)] px-3 text-xs font-medium text-[var(--db-ink)] hover:bg-[var(--db-tint)] focus-visible:outline-2 focus-visible:outline-[var(--db-focus)]"
			>{overview ? followLabel : overviewLabel}</button
		>
	{/if}
</div>

<style>
	.board-3d {
		position: relative;
		width: 100%;
		max-width: min(100%, calc(var(--board-max-h) * var(--board-aspect)));
		aspect-ratio: var(--board-aspect);
		min-height: 16rem;
		max-height: var(--board-max-h);
		margin-inline: auto;
		overflow: hidden;
		border-radius: var(--db-radius);
		background: var(--db-tint);
	}

	/* Out of flow, so the canvas can never hold its container open while shrinking. */
	.canvas {
		position: absolute;
		inset: 0;
		pointer-events: none;
	}
</style>
