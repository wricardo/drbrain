<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError, type CityInfo, type LeaderboardRow } from '$lib/delivery/api';
	import { pageTitle } from '$lib/delivery/brand';
	import { leaderboardFilters, leaderboardHref } from '$lib/delivery/leaderboard';
	import { unsignedSeed } from '$lib/delivery/operations';
	import { ownerTokenFor } from '$lib/delivery/ownerTokens';
	import Button from '@drbrain/ui/components/Button.svelte';
	import EmptyState from '@drbrain/ui/components/EmptyState.svelte';
	import Input from '@drbrain/ui/components/Input.svelte';
	import Skeleton from '@drbrain/ui/components/Skeleton.svelte';
	import { absoluteTime } from '@drbrain/ui/time';

	let cities = $state<CityInfo[]>([]);
	let catalogueReady = $state(false);
	let catalogueError = $state('');
	let rows = $state<LeaderboardRow[]>([]);
	let loading = $state(true);
	let error = $state('');
	let formError = $state('');
	let cityId = $state('');
	let mode = $state('STANDARD');
	let seed = $state('');
	let finishedOnly = $state(true);
	let limit = $state('20');
	let refresh = $state(0);
	const focusedSession = $derived(page.url.searchParams.get('session'));
	const focusedRow = $derived(rows.find((row) => row.sessionId === focusedSession));
	const seedError = $derived.by(() => {
		try { if (seed.trim()) unsignedSeed(seed.trim()); return ''; }
		catch (e) { return e instanceof Error ? e.message : String(e); }
	});

	async function loadCities() {
		catalogueError = '';
		try { cities = await api.cities(); }
		catch (e) { catalogueError = `City list unavailable: ${e instanceof Error ? e.message : String(e)}`; }
		finally { catalogueReady = true; }
	}
	onMount(() => { void loadCities(); });

	$effect(() => {
		if (!catalogueReady) return;
		const params = new URLSearchParams(page.url.search);
		const fallback = cities[0]?.id ?? '';
		refresh;
		cityId = params.get('city') ?? fallback;
		mode = params.get('mode') ?? 'STANDARD';
		seed = params.get('seed') ?? '';
		finishedOnly = params.get('finishedOnly') !== 'false';
		limit = params.get('limit') ?? '20';
		formError = '';
		error = '';
		rows = [];
		let cancelled = false;
		try {
			const filters = leaderboardFilters(params, fallback);
			limit = String(filters.limit);
			loading = true;
			void api.leaderboard(filters).then((data) => {
				if (!cancelled) rows = data;
			}).catch((e) => {
				if (!cancelled) error = e instanceof ApiError ? `${e.message} (${e.code})` : String(e);
			}).finally(() => { if (!cancelled) loading = false; });
		} catch (e) {
			error = e instanceof Error ? e.message : String(e);
			loading = false;
		}
		return () => { cancelled = true; };
	});

	async function applyFilters(event: SubmitEvent) {
		event.preventDefault();
		formError = '';
		try {
			const filters = leaderboardFilters(new URLSearchParams({ city: cityId, mode, seed, finishedOnly: String(finishedOnly), limit }));
			const href = leaderboardHref(filters, focusedSession ?? undefined);
			if (`${page.url.pathname}${page.url.search}` === href) refresh += 1;
			else await goto(href, { keepFocus: true, noScroll: true });
		} catch (e) { formError = e instanceof Error ? e.message : String(e); }
	}
</script>

<svelte:head>
	<title>{pageTitle('Leaderboard')}</title>
	<meta name="description" content="Compare Delivery runs by city, game mode and exact world seed." />
</svelte:head>

<div class="db-container space-y-6 py-8">
	<header class="space-y-2">
		<p class="db-kicker">Delivery</p>
		<h1 class="text-3xl font-semibold tracking-tight">Leaderboard</h1>
		<p class="max-w-2xl text-[var(--db-muted)]">Compare runs in the same city and mode. Choose an exact seed for the same starting world. Finished runs are shown by default.</p>
	</header>

	<form class="db-panel space-y-4 p-4" onsubmit={applyFilters} aria-label="Leaderboard filters">
		<div class="grid min-w-0 gap-4 sm:grid-cols-2 lg:grid-cols-4">
			<div class="min-w-0 space-y-1">
				<label for="leaderboard-city" class="block text-sm font-semibold">City</label>
				<select id="leaderboard-city" class="db-input w-full" bind:value={cityId} required>
					<option value="" disabled>Choose a city</option>
					{#if cityId && !cities.some((city) => city.id === cityId)}<option value={cityId}>{cityId}</option>{/if}
					{#each cities as city (city.id)}<option value={city.id}>{city.name}</option>{/each}
				</select>
			</div>
			<div class="space-y-1">
				<label for="leaderboard-mode" class="block text-sm font-semibold">Mode</label>
				<select id="leaderboard-mode" class="db-input w-full" bind:value={mode}>
					<option value="STANDARD">Standard</option><option value="RELAXED">Relaxed</option>
				</select>
			</div>
			<div class="min-w-0 space-y-1">
				<label for="leaderboard-seed" class="block text-sm font-semibold">Seed (optional)</label>
				<Input id="leaderboard-seed" class="w-full min-w-0" type="text" inputmode="numeric" bind:value={seed} placeholder="All seeds" aria-invalid={!!seedError} aria-describedby="leaderboard-seed-help" />
				<p id="leaderboard-seed-help" class="text-xs text-[var(--db-muted)]">{seedError || 'Unsigned 64-bit decimal; leave blank for all seeds.'}</p>
			</div>
			<div class="space-y-1">
				<label for="leaderboard-limit" class="block text-sm font-semibold">Rows</label>
				<select id="leaderboard-limit" class="db-input w-full" bind:value={limit}>
					{#if !['20', '50', '100'].includes(limit)}<option value={limit}>{limit}</option>{/if}
					<option value="20">Top 20</option><option value="50">Top 50</option><option value="100">Top 100</option>
				</select>
			</div>
		</div>
		<div class="flex flex-wrap items-center justify-between gap-3">
			<label class="flex min-h-11 items-center gap-2 text-sm"><input type="checkbox" bind:checked={finishedOnly} /> Finished runs only</label>
			<Button type="submit" disabled={!catalogueReady || !!seedError}>Apply filters</Button>
		</div>
		{#if formError}<p role="alert" class="text-sm text-[var(--db-danger)]">{formError}</p>{/if}
	</form>

	{#if catalogueError}
		<div class="db-panel flex flex-wrap items-center justify-between gap-3 p-4 text-sm" role="alert"><p>{catalogueError}</p><Button variant="secondary" onclick={() => void loadCities()}>Retry city list</Button></div>
	{/if}
	{#if loading}
		<Skeleton label="Loading leaderboard…" height="15rem" />
	{:else if error}
		<div class="db-panel space-y-3 p-5" role="alert"><h2 class="font-semibold">Could not load the leaderboard</h2><p>{error}</p><Button variant="secondary" onclick={() => refresh += 1}>Try again</Button></div>
	{:else}
		{#if focusedSession}
			<p class="text-sm" role="status">{#if focusedRow}This run is ranked #{focusedRow.rank} in these results.{:else}This run is not in these results. Only the top {limit} matching saved runs are shown; a recent result may take an autosave to appear.{/if}</p>
		{/if}
		{#if rows.length === 0}
			<EmptyState title="No matching runs yet" description="Try another city, mode or seed, or include unfinished runs."><Button href="/delivery" variant="secondary">Start a run</Button></EmptyState>
		{:else}
			<p class="text-sm text-[var(--db-muted)]" role="status">{rows.length} {rows.length === 1 ? 'run' : 'runs'} · Highest score first. Ties are ordered by creation time, then session ID. Saved results can lag behind a live run.</p>
			<!-- svelte-ignore a11y_no_noninteractive_tabindex (A labelled scroll region must be keyboard-focusable.) -->
			<div class="db-panel overflow-x-auto" role="region" aria-label="Leaderboard results, scroll for all columns" tabindex="0">
				<table class="w-full text-left text-sm">
					<caption class="sr-only">Delivery runs ranked by score for the selected city, mode and seed</caption>
					<thead class="border-b border-[var(--db-line)] text-xs text-[var(--db-muted)]"><tr>
						<th scope="col" class="p-3">Rank</th><th scope="col" class="p-3">Run / public account</th><th scope="col" class="p-3">Seed</th><th scope="col" class="p-3 text-right">Tier</th><th scope="col" class="p-3 text-right" aria-sort="descending">Score</th><th scope="col" class="p-3">End reason</th><th scope="col" class="p-3 text-right">End tick</th><th scope="col" class="p-3">Created</th>
					</tr></thead>
					<tbody class="divide-y divide-[var(--db-line)]">
						{#each rows as row (row.sessionId)}
							<tr class={row.sessionId === focusedSession ? 'bg-[var(--db-accent-wash)]' : ''}>
								<td class="p-3 font-semibold">#{row.rank}{#if row.sessionId === focusedSession}<span class="block text-xs font-normal">This run</span>{/if}</td>
								<td class="min-w-48 max-w-80 break-words p-3">
									<a class="db-text-link inline-flex min-h-11 items-center font-semibold" href={`/delivery?city=${encodeURIComponent(row.sessionId)}`} title={ownerTokenFor(row.sessionId) ? 'Open your run' : 'Watch this run'}>{row.displayName || `Run …${row.sessionId.slice(-6)}`}</a>
									<span class="block text-xs text-[var(--db-muted)]">{row.sessionId}</span>
									<span class="block text-xs text-[var(--db-muted)]">{row.accountName || 'Guest / private account'}</span>
								</td>
								<td class="whitespace-nowrap p-3 font-mono text-xs">{row.seed}</td>
								<td class="p-3 text-right">{row.tier}</td><td class="p-3 text-right font-semibold">{row.score.toLocaleString('en-US')}</td>
								<td class="whitespace-nowrap p-3">{row.endReason || 'In progress'}</td><td class="p-3 text-right">{row.endTick ?? '—'}</td>
								<td class="whitespace-nowrap p-3"><time datetime={row.createdAt}>{absoluteTime(row.createdAt)}</time></td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	{/if}
</div>
