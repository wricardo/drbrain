<script lang="ts">
	import { onMount } from 'svelte';
	import type { BoardScene, BoardView } from './renderer';

	let {
		view,
		onsettled,
		onerror
	}: {
		/** Null until the first map data arrives. */
		view: BoardView | null;
		onsettled: (totalMoves: number) => void;
		onerror: (message: string) => void;
	} = $props();

	let host: HTMLDivElement;
	let scene = $state.raw<BoardScene | null>(null);
	let followable = $state(false);
	let overview = $state(false);

	$effect(() => {
		if (view) scene?.update(view);
	});
	$effect(() => scene?.setOverview(overview));

	onMount(() => {
		let disposed = false;
		void (async () => {
			// Lazy so the Three.js chunk (~158 KB gzip) is not downloaded when the 2D board is chosen.
			const { createBoardScene } = await import('./renderer');
			if (disposed) return;
			const created = await createBoardScene(host, {
				settled: (totalMoves) => onsettled(totalMoves),
				followable: (on) => (followable = on),
				contextLost: () => onerror('The 3D board lost access to the graphics card.')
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

<div class="board-3d">
	<div bind:this={host} class="canvas" aria-hidden="true" data-testid="board-3d"></div>
	{#if !scene || !view}
		<p class="absolute inset-0 grid place-items-center text-sm text-[var(--db-muted)]">Loading the 3D board…</p>
	{:else if followable}
		<button
			type="button"
			onclick={() => (overview = !overview)}
			class="absolute right-2 top-2 min-h-11 rounded-lg border border-[var(--db-control)] bg-[var(--db-surface)] px-3 text-xs font-medium text-[var(--db-ink)] hover:bg-[var(--db-tint)] focus-visible:outline-2 focus-visible:outline-[var(--db-focus)]"
			>{overview ? 'Follow the car' : 'Whole map'}</button
		>
	{/if}
</div>

<style>
	.board-3d {
		position: relative;
		width: 100%;
		aspect-ratio: 1.08;
		min-height: 16rem;
		max-height: calc(100dvh - 9rem);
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
