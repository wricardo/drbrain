<script lang="ts">
	import { directionGlyph, hasDirections } from '$lib/tesla/directional';

	type Position = { x: number; y: number };
	type Cell = { type: string; visited: boolean; allowedDirections: string[] };

	let {
		size,
		large,
		cellAt,
		isPlayer,
		isTrail,
		crash,
		blocked,
		lost
	}: {
		size: number;
		large: boolean;
		/** Null when fog hides the tile. */
		cellAt: (x: number, y: number) => Cell | null;
		isPlayer: (x: number, y: number) => boolean;
		isTrail: (x: number, y: number) => boolean;
		crash: Position | null;
		blocked: Position | null;
		lost: boolean;
	} = $props();

	const indices = $derived<number[]>(Array.from({ length: size }, (_, i) => i));
	// Driving off the map has no tile to mark, so the car carries the crash instead.
	const crashTile = $derived(crash && crash.x >= 0 && crash.y >= 0 && crash.x < size && crash.y < size ? crash : null);

	function cellTextClass(cell: Cell): string {
		return cell.type === 'road' && hasDirections(cell) ? 'text-orange-500 font-bold' : '';
	}

	function cellColorClass(cell: Cell): string {
		switch (cell.type) {
			case 'home':
				return 'bg-red-500 border-red-200';
			case 'park':
				return cell.visited ? 'bg-emerald-800 border-emerald-700' : 'bg-emerald-500 border-emerald-200';
			case 'supercharger':
				return 'bg-yellow-400 border-yellow-200';
			case 'water':
				return 'bg-blue-400 border-blue-200';
			case 'building':
				return 'bg-slate-700 border-slate-600';
			default:
				return 'bg-white border-gray-100';
		}
	}

	// Glyphs keep tile types readable without relying on colour alone.
	function tileGlyph(cell: Cell): string {
		switch (cell.type) {
			case 'home':
				return '⌂';
			case 'park':
				return cell.visited ? '✓' : '🌳';
			case 'supercharger':
				return '⚡';
			case 'water':
				return '≈';
			default:
				return '';
		}
	}

	function tileGlyphClass(cell: Cell): string {
		switch (cell.type) {
			case 'home':
			case 'water':
				return 'text-white font-bold';
			case 'park':
				return cell.visited ? 'text-white font-bold' : '';
			default:
				return '';
		}
	}

	function cellLabel(cell: Cell | null, player: boolean): string {
		if (!cell) return player ? 'car' : 'hidden by fog';
		return `${player ? 'car on ' : ''}${cell.type}${cell.visited ? ', visited' : ''}`;
	}
</script>

<table
	class="game-board border-collapse"
	role="grid"
	aria-label="Game board"
	style={`--grid-size: ${size}; --board-width: ${large ? '92vw' : 'calc(100vw - 30rem)'}`}
>
	<tbody>
		{#each indices as y}
			<tr>
				{#each indices as x}
					{@const cell = cellAt(x, y)}
					{@const player = isPlayer(x, y)}
					{@const trail = isTrail(x, y)}
					{@const isCrash = crashTile?.x === x && crashTile?.y === y}
					{@const isBlocked = blocked?.x === x && blocked?.y === y}
					<td
						class="game-cell text-center border transition-colors
					{cell ? cellColorClass(cell) : 'bg-slate-300 border-slate-400'}
					{trail && !player ? 'ring-2 ring-inset ring-sky-300' : ''}
					{cell?.visited && !player && cell.type !== 'park' ? 'opacity-60' : ''}"
						class:crash-cell={isCrash}
						class:blocked-flash={isBlocked}
						role="gridcell"
						aria-label={cellLabel(cell, player)}
					>
						{#if player}
							{lost && !crashTile ? '💥' : '🚗'}
						{:else if isCrash}
							💥
						{:else if trail}
							<span class="text-sky-500 leading-none">•</span>
						{:else if cell && tileGlyph(cell)}
							<span class="leading-none {tileGlyphClass(cell)}">{tileGlyph(cell)}</span>
						{:else if cell && hasDirections(cell)}
							<span class={`leading-none ${cellTextClass(cell)}`}>{directionGlyph(cell.allowedDirections)}</span>
						{/if}
					</td>
				{/each}
			</tr>
		{/each}
	</tbody>
</table>

<style>
	.game-board {
		/* Floor shrinks with the grid so a 100x100 map stays inside the pane
		   instead of a 28px-per-cell board (~2800px) overflowing the page. */
		--cell-size: clamp(
			max(0.5rem, min(1.75rem, calc(var(--board-width) / var(--grid-size) * 0.75))),
			min(calc((var(--board-width) - 2rem) / var(--grid-size)), calc((100vh - 16rem) / var(--grid-size))),
			4.1rem
		);
		margin-inline: auto;
	}

	.game-cell {
		width: var(--cell-size);
		height: var(--cell-size);
		min-width: var(--cell-size);
		font-size: calc(var(--cell-size) * 0.52);
		line-height: 1;
	}

	.crash-cell {
		position: relative;
		z-index: 1;
		outline: 3px solid var(--db-danger);
		outline-offset: -3px;
		animation: crash-pulse 1s ease-in-out infinite;
	}

	.blocked-flash {
		position: relative;
		z-index: 1;
		outline: 3px solid var(--db-accent);
		outline-offset: -3px;
		animation: shake 0.35s ease-in-out;
	}

	@keyframes crash-pulse {
		50% {
			opacity: 0.55;
		}
	}

	@keyframes shake {
		0%,
		100% {
			transform: translateX(0);
		}
		25% {
			transform: translateX(-3px);
		}
		75% {
			transform: translateX(3px);
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.crash-cell,
		.blocked-flash {
			animation: none;
		}
	}

	/* Stacked layout below lg: the board gets the full width. */
	@media (max-width: 1023px) {
		.game-board {
			--cell-size: clamp(0.2rem, calc((100vw - 4rem) / var(--grid-size)), 3.25rem);
		}
	}
</style>
