<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { GameMap, StepEvent, VMState } from '$lib/motor/types';
	import Grid from './Grid.svelte';
	import TileLegend from './TileLegend.svelte';
	import Board3D from '$lib/motor/scene/Board3D.svelte';
	import type { MotorSceneView } from '$lib/motor/scene/board';
	import BoardModeToggle from '$lib/board3d/BoardModeToggle.svelte';
	import { readBoardMode, saveBoardMode, type BoardMode } from '$lib/board3d/mode';

	/**
	 * The board column shared by /play, /watch and /map, so a map looks the same before and
	 * after Play and the three pages cannot drift apart.
	 *
	 * pinned: the play-page treatment — on phones the board sticks to the top while the controls
	 * and the program scroll under it, and the legend/description move below the program. Pages
	 * that repeat them further down pass pinned and re-render the description/legend there.
	 * vm null draws the map's start state (a map nobody has played yet).
	 */
	let {
		map,
		vm = null,
		lastEvent = null,
		pinned = false,
		legend = true,
		description = true,
		children
	}: {
		map: GameMap;
		vm?: VMState | null;
		lastEvent?: StepEvent | null;
		pinned?: boolean;
		legend?: boolean;
		description?: boolean;
		children?: Snippet;
	} = $props();

	// Only a very tall map is capped (50vh) on phones so the program panel keeps room; it always fills the column width.
	const pinnedClasses =
		'min-w-0 space-y-3 max-lg:sticky max-lg:top-0 max-lg:z-30 max-lg:-mx-4 max-lg:border-b max-lg:border-indigo-200 max-lg:px-4 max-lg:py-1 max-lg:bg-[var(--page-bg)] sm:max-lg:-mx-6 sm:max-lg:px-6 lg:sticky lg:top-4 lg:self-start';
	const plainClasses = 'space-y-3 lg:sticky lg:top-4 lg:self-start';

	// 3D is the default; a saved 2D choice or a WebGL failure shows the SVG grid.
	const BOARD_KEY = 'drbrain-motor.board';
	let boardMode = $state<BoardMode>(readBoardMode(BOARD_KEY));
	let board3dError = $state<string | null>(null);
	const show3d = $derived(boardMode === '3d' && !board3dError);

	function chooseBoard(mode: BoardMode) {
		boardMode = mode;
		board3dError = null;
		saveBoardMode(BOARD_KEY, mode);
	}

	const sceneView = $derived<MotorSceneView>({ map, vm, lastEvent });
</script>

<section aria-label="Board" class={pinned ? pinnedClasses : plainClasses}>
	<div class="mx-auto space-y-2">
		<div class="flex flex-wrap items-center gap-3 text-xs text-[var(--db-muted)]">
			<BoardModeToggle mode={show3d ? '3d' : '2d'} onchange={chooseBoard} />
			{#if board3dError}
				<p role="status">{board3dError} Showing the 2D board instead.</p>
			{/if}
		</div>
		{#if show3d}
			<Board3D data={sceneView} onerror={(message) => (board3dError = message)} />
		{:else}
			<div class="max-lg:max-w-[min(100%,calc(50vh*var(--ar)))]" style="--ar: {map.width / map.height}">
				<Grid {map} {vm} {lastEvent} />
			</div>
		{/if}
	</div>
	{#if description}
		<p class="text-sm text-slate-600 {pinned ? 'max-lg:hidden' : ''}">{map.description}</p>
	{/if}
	{#if legend}
		<div class={pinned ? 'max-lg:hidden' : ''}><TileLegend {map} /></div>
	{/if}
	{@render children?.()}
</section>
