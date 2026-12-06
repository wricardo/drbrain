<script lang="ts">
	import { getContextClient, queryStore, gql } from '@urql/svelte';
	import PageHeader from '@drbrain/ui/components/PageHeader.svelte';
	import Button from '@drbrain/ui/components/Button.svelte';
	import { onMount } from 'svelte';
	import { MAPS_QUERY, SESSIONS_QUERY, UPDATE_SESSION_MUTATION } from '$lib/tesla/queries';
	import { ownerTokenFor, ownsSession } from '$lib/tesla/sessionTokens';
	import { mapLabel as labelFor } from '$lib/tesla/maps';
	import {
		filterSessions,
		sessionStatus,
		statusCounts,
		type SessionSort,
		type StatusFilter,
	} from '$lib/tesla/sessions';
	import { absoluteTime, relativeTime } from '$lib/tesla/time';

	/** Rows added by each "Load more". */
	const PAGE = 25;

	const client = getContextClient();
	const sessionsResult = queryStore({ client, query: gql(SESSIONS_QUERY) });
	const mapsResult = queryStore({ client, query: gql(MAPS_QUERY) });
	const mapLabel = (mapId: string) => labelFor(mapId, $mapsResult?.data?.maps ?? []);

	type SessionCard = {
		id: string;
		displayName: string | null;
		mapName: string;
		battery: number;
		maxBattery: number;
		score: number;
		victory: boolean;
		gameOver: boolean;
		totalMoves: number;
		resetCount: number;
		lastActionAt: string;
		fogEnabled: boolean;
		fogRadius: number;
	};

	let sessionMap = $state<Map<string, SessionCard>>(new Map());
	let editingId = $state<string | null>(null);
	let editValue = $state('');

	$effect(() => {
		const data = $sessionsResult?.data?.sessions?.sessions;
		if (!data) return;
		const m = new Map<string, SessionCard>();
		for (const s of data) {
			m.set(s.id, {
				id: s.id,
				displayName: s.displayName ?? null,
				mapName: s.mapName,
				battery: s.gameState.battery,
				maxBattery: s.gameState.maxBattery,
				score: s.gameState.score,
				victory: s.gameState.victory,
				gameOver: s.gameState.gameOver,
				totalMoves: s.gameState.totalMoves,
				resetCount: s.gameState.resetCount,
				lastActionAt: s.lastActionAt,
				fogEnabled: s.gameState.fogEnabled,
				fogRadius: s.gameState.fogRadius,
			});
		}
		sessionMap = m;
	});

	function startEdit(s: SessionCard, e: MouseEvent) {
		e.preventDefault();
		e.stopPropagation();
		editingId = s.id;
		editValue = s.displayName ?? '';
	}

	async function commitEdit(id: string, e: Event) {
		e.preventDefault();
		const name = editValue.trim();
		if (name) {
			await client
				.mutation(gql(UPDATE_SESSION_MUTATION), {
					id,
					displayName: name,
					ownerToken: ownerTokenFor(id),
				})
				.toPromise();
			const s = sessionMap.get(id);
			if (s) {
				s.displayName = name;
				sessionMap = new Map(sessionMap);
			}
		}
		editingId = null;
	}

	function cancelEdit() {
		editingId = null;
	}

	function focusNameField(input: HTMLInputElement) {
		input.focus();
	}

	let pollInterval: ReturnType<typeof setInterval>;
	onMount(() => {
		// Force a fresh fetch whenever this page is entered via client-side navigation.
		sessionsResult.reexecute?.({ requestPolicy: 'network-only' });

		pollInterval = setInterval(() => {
			sessionsResult.reexecute?.({ requestPolicy: 'network-only' });
		}, 10_000);
		return () => clearInterval(pollInterval);
	});

	const sessions = $derived(Array.from(sessionMap.values()));

	let status = $state<StatusFilter>('all');
	let search = $state('');
	let sortBy = $state<SessionSort>('recent');
	let mapName = $state('');
	let pageSize = $state(PAGE);

	const counts = $derived(statusCounts(sessions));
	const mapOptions = $derived(
		[...new Set(sessions.map((s) => s.mapName))].sort((a, b) => mapLabel(a).localeCompare(mapLabel(b)))
	);
	const filtered = $derived(
		filterSessions(sessions, { status, search, sort: sortBy, mapLabel, mapName })
	);
	const visible = $derived(filtered.slice(0, pageSize));

	const statusFilters: { key: StatusFilter; label: string; title?: string }[] = [
		{ key: 'all', label: 'All' },
		{ key: 'playing', label: 'Playing' },
		{ key: 'won', label: 'Won' },
		{ key: 'lost', label: 'Lost', title: 'Crashed or out of battery' },
	];

	function setStatus(key: StatusFilter) {
		status = key;
		pageSize = PAGE;
	}

	function clearFilters() {
		status = 'all';
		search = '';
		mapName = '';
		pageSize = PAGE;
	}

	/** Ticks so relative times ("2m ago") stay current between polls. */
	let now = $state(Date.now());
	onMount(() => {
		const t = setInterval(() => (now = Date.now()), 30_000);
		return () => clearInterval(t);
	});

	const statusText: Record<string, string> = {
		playing: '🟢 Playing',
		won: '🏆 Won',
		lost: '💥 Lost',
	};
	const statusClass: Record<string, string> = {
		playing: 'text-[var(--db-accent)]',
		won: 'text-[var(--db-success)]',
		lost: 'text-[var(--db-danger)]',
	};

	function lostLabel(s: SessionCard): string {
		return s.battery <= 0 ? '🪫 Out of battery' : '💥 Crashed';
	}

	function stateText(s: SessionCard): string {
		return s.victory ? '🏆 Won' : s.gameOver ? lostLabel(s) : s.totalMoves === 0 ? 'Ready' : statusText.playing;
	}
</script>

<svelte:head>
	<title>Sessions · Tesla Road Trip · drbrain</title>
</svelte:head>

<div class="db-container py-8 space-y-5">
	<PageHeader
		title="Sessions"
		description="Watch an agent drive live, check its battery and route, or open a session to take the wheel."
	>
		{#snippet actions()}
			<span class="text-xs text-[var(--db-muted)]">Refreshes every 10 s</span>
			<Button variant="secondary" disabled={$sessionsResult.fetching} onclick={() => sessionsResult.reexecute?.({ requestPolicy: 'network-only' })}>Refresh</Button>
			<Button href="/tesla/multi" variant="secondary">Watch multiple</Button>
			<Button href="/tesla">New session</Button>
		{/snippet}
	</PageHeader>

	<div class="flex flex-wrap gap-1.5" role="group" aria-label="Filter by status">
		{#each statusFilters as tab (tab.key)}
			<button
				type="button"
				onclick={() => setStatus(tab.key)}
				aria-pressed={status === tab.key}
				title={tab.title}
				class="rounded-full border px-3 py-1.5 text-sm transition-colors {status === tab.key
					? 'border-[var(--db-solid)] bg-[var(--db-solid)] text-[var(--db-solid-ink)]'
					: 'border-[var(--db-line)] bg-[var(--db-surface)] text-[var(--db-ink)] hover:bg-[var(--db-tint)]'}"
			>
				{tab.label} <span class="tabular-nums opacity-75">({counts[tab.key]})</span>
			</button>
		{/each}
	</div>

	<form class="grid gap-3 sm:grid-cols-3" onsubmit={(e) => e.preventDefault()} aria-label="Filter sessions">
		<div>
			<label for="f-text" class="block text-sm font-medium text-[var(--db-ink)]">Search</label>
			<input
				id="f-text"
				type="search"
				bind:value={search}
				oninput={() => (pageSize = PAGE)}
				placeholder="Search name, id or map"
				class="db-input mt-1"
			/>
		</div>
		<div>
			<label for="f-map" class="block text-sm font-medium text-[var(--db-ink)]">Map</label>
			<select
				id="f-map"
				bind:value={mapName}
				onchange={() => (pageSize = PAGE)}
				class="db-input mt-1"
			>
				<option value="">All maps</option>
				{#each mapOptions as m (m)}
					<option value={m}>{mapLabel(m)}</option>
				{/each}
			</select>
		</div>
		<div>
			<label for="f-sort" class="block text-sm font-medium text-[var(--db-ink)]">Sort</label>
			<select
				id="f-sort"
				bind:value={sortBy}
				onchange={() => (pageSize = PAGE)}
				class="db-input mt-1"
			>
				<option value="recent">Last activity</option>
				<option value="moves">Most moves</option>
				<option value="parks">Most parks</option>
			</select>
		</div>
	</form>

	{#if $sessionsResult.error}
		<p role="alert" class="rounded-lg border border-[var(--db-danger)] px-3 py-2 text-sm text-[var(--db-danger)]">
			<strong>Could not load sessions.</strong> {$sessionsResult.error.message}
		</p>
	{/if}

	<p class="text-sm text-[var(--db-muted)]" role="status" aria-live="polite">
		{#if $sessionsResult.fetching && sessions.length === 0}
			Loading sessions…
		{:else}
			Showing {visible.length} of {filtered.length}{filtered.length !== sessions.length
				? ` matching (${sessions.length} loaded)`
				: ''}.
		{/if}
	</p>

	{#if !$sessionsResult.fetching && sessions.length === 0}
		<p class="rounded-[var(--db-radius)] border border-[var(--db-line)] bg-[var(--db-surface)] px-4 py-6 text-sm text-[var(--db-muted)]">
			No sessions yet — start one and watch it here live.
			<a href="/tesla" class="ml-2 inline-block rounded-full bg-[var(--db-solid)] px-4 py-1.5 font-semibold text-[var(--db-solid-ink)] hover:opacity-80">Start a session</a>
		</p>
	{:else if !$sessionsResult.fetching && filtered.length === 0}
		<p class="rounded-[var(--db-radius)] border border-[var(--db-line)] bg-[var(--db-surface)] px-4 py-6 text-sm text-[var(--db-muted)]">
			No sessions match these filters.
			<button
				type="button"
				class="ml-2 rounded-full bg-[var(--db-solid)] px-4 py-1.5 font-semibold text-[var(--db-solid-ink)] hover:opacity-80"
				onclick={clearFilters}>Clear filters</button
			>
		</p>
	{:else if visible.length > 0}
		<div class="db-panel min-w-0 max-w-full overflow-x-auto">
			<table class="w-full text-left text-sm">
				<caption class="sr-only">Sessions</caption>
				<thead class="bg-[var(--db-tint)] text-xs uppercase tracking-wide text-[var(--db-ink)]">
					<tr>
						<th scope="col" class="px-2 py-2 sm:px-4">Session</th>
						<th scope="col" class="hidden px-4 py-2 sm:table-cell">Map</th>
						<th scope="col" class="px-2 py-2 sm:px-4">Status</th>
						<th scope="col" class="hidden px-4 py-2 sm:table-cell">Battery</th>
						<th scope="col" class="hidden px-4 py-2 sm:table-cell">Progress</th>
						<th scope="col" class="hidden px-4 py-2 sm:table-cell">Last activity</th>
						<th scope="col" class="px-2 py-2 sm:px-4"><span class="sr-only">Links</span></th>
					</tr>
				</thead>
				<tbody class="divide-y divide-[var(--db-line)]">
					{#each visible as s (s.id)}
						{@const st = sessionStatus(s)}
						<tr>
							<td class="break-words px-2 py-2 font-medium sm:px-4">
								{#if editingId === s.id}
									<form onsubmit={(e) => commitEdit(s.id, e)} class="flex items-center gap-1">
										<input
											type="text"
											bind:value={editValue}
											onkeydown={(e) => e.key === 'Escape' && cancelEdit()}
											aria-label="Session name"
											class="w-32 border-b border-[var(--db-control)] bg-transparent px-1 text-sm outline-none focus:border-[var(--db-ink)]"
											use:focusNameField
										/>
										<button type="submit" aria-label="Save name" class="text-xs text-[var(--db-success)] hover:opacity-70">✓</button>
										<button type="button" aria-label="Cancel rename" onclick={cancelEdit} class="text-xs text-[var(--db-muted)] hover:text-[var(--db-ink)]">✕</button>
									</form>
								{:else}
									<span class="inline-flex flex-wrap items-baseline gap-x-1.5">
										<span class="truncate" title={`Session ${s.id}`}>{s.displayName ?? 'Unnamed session'}</span>
										<span class="font-mono text-xs text-[var(--db-muted)]">{s.id}</span>
										{#if ownsSession(s.id)}
											<button
												onclick={(e) => startEdit(s, e)}
												class="text-[var(--db-muted)] transition-colors hover:text-[var(--db-ink)]"
												title="Rename"
												aria-label="Rename session">✎</button
											>
										{/if}
									</span>
								{/if}
								<span class="mt-0.5 block text-xs text-[var(--db-muted)] sm:hidden">
									{mapLabel(s.mapName)} · {s.battery} / {s.maxBattery} battery · {s.score} parks · {s.totalMoves} moves
								</span>
							</td>
							<td class="hidden px-4 py-2 sm:table-cell">
								<span class="inline-flex flex-wrap items-center gap-1.5">
									<span>{mapLabel(s.mapName)}</span>
									{#if s.fogEnabled}
										<span class="rounded-full bg-[var(--db-accent-wash)] px-2 py-0.5 text-xs text-[var(--db-accent)]" title={`Fog radius ${s.fogRadius}`}>🌫 Fog r{s.fogRadius}</span>
									{/if}
								</span>
							</td>
							<td class="px-2 py-2 sm:px-4">
								<span class="text-xs font-medium {statusClass[st] ?? 'text-[var(--db-muted)]'}">{stateText(s)}</span>
							</td>
							<td class="hidden px-4 py-2 tabular-nums text-[var(--db-muted)] sm:table-cell">{s.battery} / {s.maxBattery}</td>
							<td class="hidden px-4 py-2 tabular-nums text-[var(--db-muted)] sm:table-cell">{s.score} parks · {s.totalMoves} moves · ↺ {s.resetCount}</td>
							<td class="hidden px-4 py-2 text-[var(--db-muted)] sm:table-cell" title={absoluteTime(s.lastActionAt)}>{relativeTime(s.lastActionAt, now)}</td>
							<td class="px-2 py-2 text-right sm:whitespace-nowrap sm:px-4">
								{#if !s.gameOver && ownsSession(s.id)}
									<a class="font-semibold text-[var(--db-ink)] underline" href="/tesla/watch/{s.id}">Play</a>
									<span aria-hidden="true" class="text-[var(--db-muted)]"> · </span>
								{/if}
								<a class="text-[var(--db-ink)] underline" href="/tesla/watch/{s.id}">Watch</a>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		{#if visible.length < filtered.length}
			<div class="flex justify-center">
				<button
					type="button"
					class="rounded-full border border-[var(--db-line)] bg-[var(--db-surface)] px-5 py-2 text-sm font-medium text-[var(--db-ink)] hover:bg-[var(--db-tint)]"
					onclick={() => (pageSize += PAGE)}>Load more ({filtered.length - visible.length} more)</button
				>
			</div>
		{/if}
	{/if}
</div>
