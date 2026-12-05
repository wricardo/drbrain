<script lang="ts">
	import PageHeader from '@drbrain/ui/components/PageHeader.svelte';
	import Button from '@drbrain/ui/components/Button.svelte';
	import { getContextClient, queryStore, gql } from '@urql/svelte';
	import { page } from '$app/stores';
	import { MAPS_QUERY } from '$lib/tesla/queries';
	import { fetchMapLayout } from '$lib/tesla/mapData';
	import { countTiles, mapStatusLabel, prettyMapName, type MapLayout, type MapSummary } from '$lib/tesla/maps';
	import { MapSessionStarter } from '$lib/tesla/mapStart.svelte';
	import { getMapEditKey } from '$lib/tesla/mapEditKeys';
	import { account } from '$lib/account/stores/account';
	import { buildEditWithAIPrompt, graphqlEndpointUrl } from '$lib/tesla/editWithAI';
	import EmptyState from '@drbrain/ui/components/EmptyState.svelte';
	import MapThumb from '$lib/tesla/components/MapThumb.svelte';

	const client = getContextClient();
	const mapsResult = queryStore({ client, query: gql(MAPS_QUERY) });

	const mapId = $derived(decodeURIComponent($page.params.id ?? ''));

	const summary = $derived<MapSummary | null>(
		($mapsResult?.data?.maps ?? []).find((m: MapSummary) => m.mapId === mapId) ?? null
	);

	const starter = new MapSessionStarter(client);

	// undefined = loading, null = failed.
	let layout = $state<MapLayout | null | undefined>(undefined);

	$effect(() => {
		const id = mapId;
		if (!id) return;
		layout = undefined;
		void fetchMapLayout(client, id).then((l) => (layout = l));
	});

	const displayName = $derived(prettyMapName(summary?.name || layout?.name || mapId));
	const gridSize = $derived(summary?.gridSize ?? layout?.gridSize ?? 0);
	const maxBattery = $derived(summary?.maxBattery ?? layout?.maxBattery ?? 0);
	const startingBattery = $derived(layout?.startingBattery ?? 0);
	const description = $derived(summary?.description || layout?.description || '');
	const statusLabel = $derived(summary ? mapStatusLabel(summary) : '');
	const ownedByMe = $derived(summary?.ownedByMe === true);
	const signedIn = $derived($account.me !== null);

	const stats = $derived.by(() => {
		if (!layout) return [];
		return [
			{ label: 'Parks', value: countTiles(layout, 'park'), icon: '🌳' },
			{ label: 'Chargers', value: countTiles(layout, 'supercharger'), icon: '⚡' },
			{ label: 'Homes', value: countTiles(layout, 'home'), icon: '⌂' },
			{ label: 'Obstacles', value: countTiles(layout, 'water') + countTiles(layout, 'building'), icon: '▨' }
		];
	});

	// Only report "not found" once both the map list and the layout lookup have resolved.
	const notFound = $derived(
		!$mapsResult.fetching && $mapsResult.error === undefined && layout === null && summary === null
	);

	// Legacy edit keys live in localStorage. Surface one on the page so the user
	// can see (and hand to an AI) the token that claims the map. Account-owned
	// maps need no token.
	const editKey = $derived(mapId ? getMapEditKey(mapId) : null);

	const aiPrompt = $derived(
		buildEditWithAIPrompt({
			map: {
				mapId,
				name: displayName,
				gridSize,
				maxBattery
			},
			editKey,
			owned: ownedByMe,
			apiUrl: graphqlEndpointUrl()
		})
	);

	let copied = $state<'idle' | 'link' | 'key' | 'prompt' | 'failed'>('idle');

	async function copyText(text: string, what: 'link' | 'key' | 'prompt') {
		try {
			await navigator.clipboard.writeText(text);
			copied = what;
		} catch {
			copied = 'failed';
		}
		setTimeout(() => (copied = 'idle'), 2500);
	}

	async function share() {
		await copyText($page.url.href, 'link');
	}
</script>

<svelte:head>
	<title>{notFound ? 'Map not found' : `${displayName} · Tesla Road Trip · drbrain`}</title>
	{#if !notFound && description}
		<meta name="description" content={description} />
	{/if}
</svelte:head>

<div class="db-container pt-8 sm:pt-10">
	<a href="/tesla/maps" class="db-text-link text-sm">← All maps</a>
	{#if notFound}
		<div class="mt-4">
			<EmptyState title="Map not found" description="There is no map called “{mapId}”. It may have been renamed or deleted.">
				<Button href="/tesla/maps" variant="secondary">Browse maps</Button>
			</EmptyState>
		</div>
	{:else}
		<div class="mt-4">
			{#if statusLabel || ownedByMe}
				<div class="mb-2 flex flex-wrap items-center gap-2">
					{#if statusLabel}
						<span
							class={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
								statusLabel === 'Draft' ? 'bg-[var(--db-tint)] text-[var(--db-muted)]' : 'bg-[var(--db-tint)] text-[var(--db-success)]'
							}`}
							data-testid="map-status">{statusLabel}</span
						>
					{/if}
					{#if ownedByMe}
						<span class="db-kicker rounded-full bg-[var(--db-accent-wash)] px-2 py-0.5" data-testid="map-yours">Your map</span>
					{/if}
				</div>
			{/if}
			<PageHeader title={displayName} description={description || undefined}>
				{#snippet actions()}
					<Button variant="secondary" onclick={share}>
						{copied === 'link' ? 'Link copied' : copied === 'failed' ? 'Copy failed' : 'Copy link'}
					</Button>
					<Button onclick={() => starter.start(mapId)} disabled={starter.starting || layout === undefined}>
						{starter.starting ? 'Starting…' : 'Play this map'}
					</Button>
				{/snippet}
			</PageHeader>
			{#if statusLabel === 'Draft'}
				<p class="mt-3 text-sm text-[var(--db-muted)]">Draft: only you can see and play this map. Publish it when the layout is ready.</p>
			{/if}
		</div>
	{/if}
</div>

{#if !notFound}
	<div class="db-container py-6">
		{#if $mapsResult.fetching && layout === undefined}
			<div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
				<div class="aspect-square w-full rounded-[var(--db-radius)] bg-[var(--db-surface)] border border-[var(--db-line)] animate-pulse"></div>
				<div class="h-64 rounded-[var(--db-radius)] bg-[var(--db-surface)] border border-[var(--db-line)] animate-pulse"></div>
			</div>
		{:else}
			<div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
				<section class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-4 sm:p-6">
					{#if layout}
						<MapThumb map={layout} label={`Layout of ${displayName}`} />
					{:else}
						<div class="aspect-square w-full rounded-xl bg-[var(--db-tint)] flex items-center justify-center text-sm text-[var(--db-danger)] p-6 text-center">
							The layout for this map could not be loaded.
						</div>
					{/if}
				</section>

				<aside class="space-y-6">
					<section class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-6">
						<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-4">Details</h2>
						<dl class="space-y-2 text-sm">
							<div class="flex items-baseline justify-between gap-3">
								<dt class="text-[var(--db-muted)]">Grid</dt>
								<dd class="text-[var(--db-ink)] tabular-nums">{gridSize ? `${gridSize}×${gridSize}` : '—'}</dd>
							</div>
							<div class="flex items-baseline justify-between gap-3">
								<dt class="text-[var(--db-muted)]">Battery</dt>
								<dd class="text-[var(--db-ink)] tabular-nums">{startingBattery || '—'} / {maxBattery || '—'}</dd>
							</div>
							<div class="flex items-baseline justify-between gap-3">
								<dt class="text-[var(--db-muted)]">Map ID</dt>
								<dd class="text-[var(--db-ink)] font-mono text-xs">{mapId}</dd>
							</div>
						</dl>
						{#if stats.length}
							<div class="mt-4 grid grid-cols-2 gap-2">
								{#each stats as stat}
									<div class="rounded-xl bg-[var(--db-tint)] px-3 py-2">
										<p class="text-[11px] text-[var(--db-muted)]">{stat.icon} {stat.label}</p>
										<p class="text-base font-medium text-[var(--db-ink)] tabular-nums">{stat.value}</p>
									</div>
								{/each}
							</div>
						{/if}
					</section>

					<section class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-6">
						<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-4">Legend</h2>
						<ul class="space-y-1.5 text-xs text-[var(--db-muted)]">
							<li class="flex items-center gap-2"><span class="h-4 w-4 rounded-sm bg-red-500"></span>Home — charge to full</li>
							<li class="flex items-center gap-2"><span class="h-4 w-4 rounded-sm bg-emerald-500"></span>Park — visit them all to win</li>
							<li class="flex items-center gap-2"><span class="h-4 w-4 rounded-sm bg-yellow-400"></span>Supercharger — partial charge</li>
							<li class="flex items-center gap-2"><span class="h-4 w-4 rounded-sm bg-blue-400"></span>Water — impassable</li>
							<li class="flex items-center gap-2"><span class="h-4 w-4 rounded-sm bg-slate-700"></span>Blocked — impassable</li>
						</ul>
					</section>

					<section class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-6">
						<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-2">Share this map</h2>
						<p class="text-xs text-[var(--db-muted)]">
							{#if statusLabel === 'Draft'}
								This draft is visible only to you. Publish it before sharing; this link will work for everyone then.
							{:else}
								Send this page's link and your friend can start a session on {displayName} straight away.
							{/if}
						</p>
						<Button variant="secondary" class="mt-4 w-full" onclick={share}
							>{copied === 'link' ? 'Link copied ✓' : copied === 'failed' ? 'Copy failed' : 'Copy link'}</Button
						>
					</section>

					<section class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-6" data-testid="edit-key-section">
						<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-2">{ownedByMe ? 'Your map' : 'Legacy edit key'}</h2>
						{#if ownedByMe}
							<p class="text-xs text-[var(--db-muted)]">
								{displayName} belongs to your account. Open the editor to change it; no edit key is needed.
								Saving an edit puts the map back into draft until you publish it again.
							</p>
							<Button href={`/tesla/editor?map=${encodeURIComponent(mapId)}`} variant="secondary" class="mt-4">
								Edit this map
							</Button>
						{:else if summary?.builtin}
							<p class="text-xs text-[var(--db-muted)]">
								{displayName} ships with the server. Only an administrator can change it; use the editor to save
								your own copy instead.
							</p>
						{:else if editKey}
							<p class="text-xs text-[var(--db-muted)]">
								This map was created before accounts existed. The key below claims it to your account and still
								authorizes edits until it is claimed. Keep it if you want to claim the map later.
							</p>
							<div class="mt-3 flex items-start gap-2">
								<code class="flex-1 min-w-0 break-all rounded-xl bg-[var(--db-tint)] px-3 py-2 text-xs text-[var(--db-ink)] font-mono" data-testid="edit-key-value">{editKey}</code>
								<Button
									variant="secondary"
									class="shrink-0"
									onclick={() => copyText(editKey, 'key')}
								>{copied === 'key' ? 'Copied ✓' : 'Copy'}</Button>
							</div>
							<Button href={`/tesla/editor?map=${encodeURIComponent(mapId)}`} variant="secondary" class="mt-4">
								Claim in the editor
							</Button>
						{:else}
							<p class="text-xs text-[var(--db-muted)]">
								{#if $account.loaded && !signedIn}
									Sign in to check whether this map belongs to you; otherwise it belongs to another player, or
									it predates accounts and can only be claimed by the browser that created it.
								{:else}
									This map belongs to another player, or it predates accounts and this browser has no legacy
									key for it. Only its creator can change it; use the editor to save your own copy instead.
								{/if}
							</p>
						{/if}
					</section>

					<section class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-6" data-testid="edit-with-ai-section">
						<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-2">Edit with AI</h2>
						<p class="text-xs text-[var(--db-muted)]">
							Copy this prompt into an AI agent. It includes the GraphQL endpoint and this map's id.
							{#if ownedByMe}
								It explains that saving needs your signed-in account's bearer token.
							{:else if editKey}
								It includes the legacy edit key, so the agent can claim or edit the map.
							{:else}
								It tells the agent to ask you for the legacy edit key before saving.
							{/if}
						</p>
						<Button variant="primary" class="mt-4 w-full" onclick={() => copyText(aiPrompt, 'prompt')}
							>{copied === 'prompt' ? 'Prompt copied ✓' : 'Copy AI prompt'}</Button
						>
						<details class="mt-3">
							<summary class="cursor-pointer text-xs text-[var(--db-muted)] hover:text-[var(--db-ink)]">Preview prompt</summary>
							<pre class="mt-2 max-h-64 overflow-auto rounded-xl bg-[var(--db-tint)] p-3 text-[11px] leading-relaxed text-[var(--db-ink)] whitespace-pre-wrap" data-testid="ai-prompt-preview">{aiPrompt}</pre>
						</details>
					</section>
				</aside>
			</div>
		{/if}
	</div>
{/if}

{#if starter.error}
	<p class="db-container pb-6 text-sm text-[var(--db-danger)]" role="alert">{starter.error}</p>
{/if}
