<script lang="ts">
	import type { BoardMode } from './mode';

	let { mode, onchange }: { mode: BoardMode; onchange: (mode: BoardMode) => void } = $props();

	const options = [
		{ mode: '3d', label: '3D', hint: '3D board' },
		{ mode: '2d', label: '2D', hint: '2D board, described for screen readers' }
	] as const;
</script>

<div class="inline-flex overflow-hidden rounded-lg border border-[var(--db-control)]" role="group" aria-label="Board view">
	{#each options as option (option.mode)}
		<button
			type="button"
			aria-pressed={mode === option.mode}
			aria-label={option.hint}
			onclick={() => onchange(option.mode)}
			class="min-h-11 min-w-14 px-4 text-sm font-medium transition-colors focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--db-focus)] {mode ===
			option.mode
				? 'bg-[var(--db-solid)] text-[var(--db-solid-ink)]'
				: 'bg-[var(--db-surface)] text-[var(--db-ink)] hover:bg-[var(--db-tint)]'}">{option.label}</button
		>
	{/each}
</div>
