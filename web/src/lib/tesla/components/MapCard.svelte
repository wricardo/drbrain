<script lang="ts">
	import Button from '@drbrain/ui/components/Button.svelte';
	import MapThumb from './MapThumb.svelte';
	import { countTiles, isDraft, prettyMapName, type MapLayout, type MapSummary } from '$lib/tesla/maps';

	let {
		map,
		preview = undefined,
		previewError = false,
		busy = false,
		onplay
	}: {
		map: MapSummary;
		preview?: MapLayout;
		previewError?: boolean;
		busy?: boolean;
		onplay: (map: MapSummary) => void;
	} = $props();

	const name = $derived(prettyMapName(map.name || map.mapId));
	const parks = $derived(preview ? countTiles(preview, 'park') : null);
</script>

<article class="db-panel flex h-full flex-col gap-3 p-4" data-testid="map-card">
	{#if preview}
		<MapThumb map={preview} label={`Preview of ${name}`} />
	{:else if previewError}
		<div class="aspect-square w-full rounded-xl bg-[var(--db-tint)] flex items-center justify-center text-xs text-[var(--db-danger)] p-4 text-center">Could not load preview</div>
	{:else}
		<div class="aspect-square w-full rounded-xl bg-[var(--db-tint)] animate-pulse"></div>
	{/if}
	<div class="min-w-0">
		<h3 class="truncate text-lg font-semibold tracking-tight">
			<a
				href={`/tesla/maps/${encodeURIComponent(map.mapId)}`}
				title={`Open ${name}`}
				class="hover:text-[var(--db-accent)] hover:underline underline-offset-2 transition-colors"
			>{name}</a>
		</h3>
		<p class="text-sm text-[var(--db-muted)] leading-relaxed line-clamp-2 min-h-[2.5rem]">{map.description}</p>
	</div>
	<div class="flex flex-wrap gap-1.5 text-xs">
		{#if map.ownedByMe}
			<span class="rounded-full bg-[var(--db-accent-wash)] text-[var(--db-accent)] px-2 py-0.5 font-medium" data-testid="map-yours">Your map</span>
		{/if}
		{#if isDraft(map)}
			<span class="rounded-full bg-[var(--db-tint)] text-[var(--db-muted)] px-2 py-0.5 font-medium" data-testid="map-draft">Draft</span>
		{:else if map.builtin === false}
			<span class="rounded-full bg-[var(--db-tint)] text-[var(--db-success)] px-2 py-0.5" data-testid="map-published">Published</span>
		{/if}
		<span class="rounded-full bg-[var(--db-tint)] text-[var(--db-ink)] px-2 py-0.5">{map.gridSize}×{map.gridSize}</span>
		<span class="rounded-full bg-[var(--db-tint)] text-[var(--db-success)] px-2 py-0.5">🌳 {parks ?? '…'} parks</span>
		<span class="rounded-full bg-[var(--db-tint)] text-[var(--db-ink)] px-2 py-0.5">🔋 ≤ {map.maxBattery} battery</span>
	</div>
	{#if isDraft(map)}
		<p class="text-xs text-[var(--db-muted)]">Only you can see this draft. Play it as often as you like, then publish it.</p>
	{/if}
	<div class="mt-auto">
		<Button class="w-full" onclick={() => onplay(map)} disabled={busy}
			>{busy ? 'Starting…' : 'Play'}</Button
		>
	</div>
</article>
