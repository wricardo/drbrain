<script lang="ts">
	import { getContextClient, queryStore, gql } from '@urql/svelte';
	import { goto } from '$app/navigation';
	import { MAPS_QUERY } from '$lib/tesla/queries';
	import { isDraft, prettyMapName, sortMaps, type MapLayout, type MapSummary } from '$lib/tesla/maps';
	import { fetchMapLayout } from '$lib/tesla/mapData';
	import { createGameSession } from '$lib/tesla/createSession';
	import PageHeader from '@drbrain/ui/components/PageHeader.svelte';
	import Button from '@drbrain/ui/components/Button.svelte';
	import MapCard from '$lib/tesla/components/MapCard.svelte';

	const client = getContextClient();
	const mapsResult = queryStore({ client, query: gql(MAPS_QUERY) });

	const maps = $derived<MapSummary[]>(sortMaps($mapsResult?.data?.maps ?? []));
	const draftCount = $derived(maps.filter((m) => isDraft(m)).length);

	// undefined = loading, null = failed.
	let previews = $state<Record<string, MapLayout | null>>({});
	const requested = new Set<string>();
	$effect(() => {
		for (const m of maps) {
			if (requested.has(m.mapId)) continue;
			requested.add(m.mapId);
			void fetchMapLayout(client, m.mapId).then((p) => (previews[m.mapId] = p));
		}
	});
	const loadingPreviews = $derived(maps.some((m) => !(m.mapId in previews)));

	let search = $state('');
	const visible = $derived.by(() => {
		const q = search.trim().toLowerCase();
		return maps.filter((m) => !q || `${prettyMapName(m.name)} ${m.name} ${m.mapId} ${m.description}`.toLowerCase().includes(q));
	});

	// Play starts a session straight away with the default settings (fog on, default move delay).
	let starting = $state(false);
	let startingId = $state('');
	let createError = $state('');

	async function play(map: MapSummary) {
		if (starting) return;
		starting = true;
		startingId = map.mapId;
		createError = '';
		try {
			const id = await createGameSession(client, { mapID: map.mapId });
			goto(`/tesla/watch/${id}`);
		} catch (err) {
			createError = err instanceof Error ? err.message : 'Could not create the session';
		} finally {
			starting = false;
			startingId = '';
		}
	}
</script>

<svelte:head>
	<title>Maps · Tesla Road Trip · drbrain</title>
</svelte:head>

<div class="db-container pt-8 sm:pt-10">
	<PageHeader
		title="Maps"
		description={draftCount > 0
			? 'Drafts first, then smallest to largest. Only you can see or play your drafts. Play starts a session on the map.'
			: 'Smallest to largest. Play starts a session on the map.'}
	>
		{#snippet actions()}<Button href="/tesla/editor" variant="secondary">New map</Button>{/snippet}
	</PageHeader>
</div>

<div class="db-container py-6">
	<div class="flex flex-wrap items-center justify-between gap-4 mb-4">
		<p class="text-sm text-[var(--db-muted)]">
				{visible.length}{visible.length === maps.length ? '' : ` of ${maps.length}`} maps{#if loadingPreviews} · loading previews…{/if}
		</p>
		<input
			type="search"
			bind:value={search}
			placeholder="Search name or description"
			aria-label="Search maps"
			class="min-w-[16rem] rounded-lg border border-[var(--db-control)] bg-[var(--db-surface)] px-3 py-2 text-sm"
		/>
	</div>

	<div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-gray-600 mb-6">
		<span class="inline-flex items-center gap-1"><span class="inline-flex h-4 w-4 items-center justify-center rounded-sm bg-red-500 text-white text-[10px] font-bold leading-none">⌂</span>Home</span>
		<span class="inline-flex items-center gap-1"><span class="inline-flex h-4 w-4 items-center justify-center rounded-sm bg-emerald-500 text-[9px] leading-none">🌳</span>Park</span>
		<span class="inline-flex items-center gap-1"><span class="inline-flex h-4 w-4 items-center justify-center rounded-sm bg-yellow-400 text-[9px] leading-none">⚡</span>Charger</span>
		<span class="inline-flex items-center gap-1"><span class="inline-flex h-4 w-4 items-center justify-center rounded-sm bg-blue-400 text-white text-[10px] font-bold leading-none">≈</span>Water</span>
		<span class="inline-flex items-center gap-1"><span class="h-4 w-4 rounded-sm bg-slate-700"></span>Blocked</span>
	</div>

	{#if $mapsResult.fetching && maps.length === 0}
		<p class="py-16 text-center text-[var(--db-muted)]" role="status">Loading maps…</p>
	{:else if $mapsResult.error}
		<div class="rounded-2xl border border-red-200 bg-red-50 px-5 py-4 text-sm text-red-700">
			Could not load maps: {$mapsResult.error.message}
		</div>
	{:else if visible.length === 0}
		<div class="rounded-2xl border border-[#e8e8e8] bg-white py-16 text-center text-gray-500">
			<p class="text-lg font-light">No maps match “{search}”</p>
			<button type="button" onclick={() => (search = '')} class="mt-4 bg-[#393c41] text-white text-sm px-5 py-2.5 rounded-full hover:bg-black transition-colors">Clear search</button>
		</div>
	{:else}
		<div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-5">
			{#each visible as map (map.mapId)}
				<MapCard
					{map}
					preview={previews[map.mapId] ?? undefined}
					previewError={previews[map.mapId] === null}
					busy={startingId === map.mapId}
					onplay={play}
				/>
			{/each}
		</div>
	{/if}
</div>

{#if createError}
	<p class="db-container pb-6 text-sm text-[var(--db-danger)]" role="alert">{createError}</p>
{/if}
