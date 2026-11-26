<script lang="ts">
	import { api, type BuildQuote, type Snapshot } from './api';
	import { BUILD_KINDS, type BuildKind, type BuildTile } from './lateMechanics';
	import Button from '@drbrain/ui/components/Button.svelte';
	let { snap, kind = $bindable(null), tile = $bindable(null), validity = $bindable(null), disabled = false, onBuild }: {
		snap: Snapshot; kind?: BuildKind | null; tile?: BuildTile | null; validity?: boolean | null;
		disabled?: boolean; onBuild: (kind: BuildKind, x: number, y: number) => Promise<void>;
	} = $props();
	const availableKinds = $derived(BUILD_KINDS.filter(option => snap.infrastructure.allowedKinds.includes(option.kind)));
	$effect(() => {
		if (kind && !snap.infrastructure.allowedKinds.includes(kind)) { kind = null; tile = null; }
	});
	let quote = $state<BuildQuote | null>(null);
	let loading = $state(false);
	let submitting = $state(false);
	let error = $state<string | null>(null);
	let x = $state(0);
	let y = $state(0);
	$effect(() => {
		if (tile) { x = tile.x; y = tile.y; }
	});
	$effect(() => {
		// Same-tick purchases can change affordability; the full snapshot is the quote revision.
		const current = snap;
		const selectedKind = kind;
		const selectedTile = tile;
		let cancelled = false;
		quote = null;
		validity = null;
		error = null;
		loading = Boolean(selectedKind && selectedTile);
		if (!selectedKind || !selectedTile) return;
		void api.buildQuote(current.id, selectedKind, selectedTile.x, selectedTile.y).then(result => {
			if (!cancelled) { quote = result; validity = result.valid; }
		}).catch(e => {
			if (!cancelled) error = e instanceof Error ? e.message : String(e);
		}).finally(() => { if (!cancelled) loading = false; });
		return () => { cancelled = true; };
	});
	async function build() {
		if (!kind || !tile || !quote?.valid || loading || disabled || submitting) return;
		submitting = true;
		try { await onBuild(kind, tile.x, tile.y); tile = null; }
		catch (e) { error = e instanceof Error ? e.message : String(e); }
		finally { submitting = false; }
	}
</script>

<section class="db-panel min-w-0 space-y-2 p-3" aria-label="Infrastructure build mode">
	<h2 class="text-sm font-semibold text-body">Build infrastructure</h2>
	<div class="flex flex-wrap gap-1" role="group" aria-label="Build kind">
		{#each availableKinds as option (option.kind)}
			<Button variant={kind === option.kind ? 'primary' : 'secondary'} disabled={disabled || submitting} aria-pressed={kind === option.kind} onclick={() => { kind = kind === option.kind ? null : option.kind; tile = null; }}>{option.label}</Button>
		{/each}
	</div>
	{#if !availableKinds.length}<p class="text-xs text-muted">Infrastructure building is not unlocked in this city.</p>{/if}
	{#if kind}
		<p class="text-xs text-muted">Click a tile to preview. Building replaces click-to-drive until you exit. Prices and placement rules come from the server.</p>
		<form class="flex flex-wrap items-end gap-2" onsubmit={(event) => { event.preventDefault(); if (Number.isInteger(x) && Number.isInteger(y)) tile = { x, y }; }}>
			<label class="text-xs text-muted">Tile X<input class="db-input mt-1 block w-20" type="number" min="0" max={snap.city.width - 1} step="1" required bind:value={x} /></label>
			<label class="text-xs text-muted">Tile Y<input class="db-input mt-1 block w-20" type="number" min="0" max={snap.city.height - 1} step="1" required bind:value={y} /></label>
			<Button variant="secondary" type="submit" disabled={disabled || submitting}>Preview tile</Button>
			<Button variant="quiet" disabled={submitting} onclick={() => { kind = null; tile = null; }}>Exit build mode</Button>
		</form>
		{#if tile}
			<div class="space-y-2 rounded border border-edge bg-surface-muted p-2 text-sm">
				<p>Preview at ({tile.x},{tile.y}){quote ? ` · $${quote.price}` : ''}</p>
				{#if loading}<p class="text-muted">Checking price and placement…</p>
				{:else if quote}<p class={quote.valid ? 'text-[var(--db-success)]' : 'text-[var(--db-danger)]'}>{quote.valid ? 'Valid placement' : quote.reason}</p>{/if}
				{#if error}<p class="text-[var(--db-danger)]" role="alert">{error}</p>{/if}
				<Button disabled={disabled || submitting || loading || !quote?.valid} onclick={build}>{submitting ? 'Building…' : quote ? `Build for $${quote.price}` : 'Build'}</Button>
			</div>
		{/if}
	{/if}
</section>
