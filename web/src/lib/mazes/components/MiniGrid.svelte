<script lang="ts">
	import { isLockGlyph, lockTone, portalColor, tileKind } from '$lib/mazes/tower';

	let {
		rows,
		levelCount = 1,
		label = '',
		fit = false
	}: {
		rows: string[];
		levelCount?: number;
		label?: string;
		/** Fit inside a square parent (map cards): wide maps fill its width, tall ones its height. */
		fit?: boolean;
	} = $props();

	const width = $derived(rows.reduce((w, r) => Math.max(w, r.length), 0));
	const height = $derived(rows.length);
	// In a square parent, a width of (w/h)% makes a tall grid exactly as high as the square.
	const fitWidth = $derived(width >= height ? 100 : (100 * width) / Math.max(1, height));
</script>

<div class="relative {fit ? '' : 'w-full max-w-[200px]'}" style={fit ? `width: ${fitWidth}%` : undefined}>
	<div
		class="grid gap-px overflow-hidden rounded-md bg-indigo-200 p-px"
		style="aspect-ratio: {width || 1} / {height || 1}; grid-template-columns: repeat({width}, minmax(0, 1fr)); grid-template-rows: repeat({height}, minmax(0, 1fr))"
		role="img"
		aria-label={label || `Map preview of level 1: ${width} by ${height}, ${levelCount} ${levelCount === 1 ? 'level' : 'levels'}`}
	>
		{#each rows as row, y (y)}
			{#each { length: width } as _, x (x)}
				{@const g = row[x] ?? '.'}
				{@const kind = tileKind(g)}
				<!-- Colours come from the board palette (lib/mazes/app.css), so a thumbnail reads as
				     the same maze: lavender walls, a violet start, green up / red down stairs. -->
				<div
					class="flex items-center justify-center rounded-sm text-[7px] font-bold leading-none"
					style={kind === 'portal'
						? `background: var(--board-wall-edge); color: ${portalColor(g).ring}; --tw-ring-color: ${portalColor(g).ring}`
						: isLockGlyph(g)
							? `background: ${lockTone(g).fill}; color: ${lockTone(g).ink}`
						: kind === 'start'
							? 'background: var(--board-start); color: var(--board-start-ink)'
							: kind === 'finish'
								? 'background: #d9a066'
								: kind === 'up'
									? 'background: var(--board-wall); color: var(--board-up)'
									: kind === 'down'
										? 'background: var(--board-wall); color: var(--board-down)'
										: kind === 'void'
											? 'background: var(--board-tile-a)'
											: 'background: var(--board-wall)'}
					aria-hidden="true"
				>
					{kind === 'up' ? '▲' : kind === 'down' ? '▼' : kind === 'portal' || kind === 'start' || isLockGlyph(g) ? g : ''}
				</div>
			{/each}
		{/each}
	</div>
	{#if levelCount > 1}
		<span class="absolute -bottom-2 right-1 rounded-full bg-indigo-600 px-1.5 py-0.5 text-[10px] font-semibold text-white" data-testid="level-count"
			>{levelCount} levels</span
		>
	{/if}
</div>
