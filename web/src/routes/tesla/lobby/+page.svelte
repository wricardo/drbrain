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

	let statusFilter = $state<StatusFilter>('all');
	let search = $state('');
	let sortBy = $state<SessionSort>('recent');

	const counts = $derived(statusCounts(sessions));
	const filtered = $derived(
		filterSessions(sessions, {
			status: statusFilter,
			search,
			sort: sortBy,
			mapLabel,
		}),
	);

	const filterTabs: { key: StatusFilter; label: string; title?: string }[] = [
		{ key: 'all', label: 'All' },
		{ key: 'playing', label: 'Playing' },
		{ key: 'won', label: 'Won' },
		{ key: 'lost', label: 'Lost', title: 'Crashed or out of battery' },
	];

	// Ticks so relative times ("2m ago") stay current between polls.
	let now = $state(Date.now());
	onMount(() => {
		const t = setInterval(() => (now = Date.now()), 30_000);
		return () => clearInterval(t);
	});

	function lostLabel(s: SessionCard): string {
		return s.battery <= 0 ? '🪫 Out of battery' : '💥 Crashed';
	}
</script>

<svelte:head>
	<title>Sessions · Tesla Road Trip · drbrain</title>
</svelte:head>

<div class="db-container pt-8 sm:pt-10">
	<PageHeader
		title="Sessions"
		description="Watch an agent drive live, check its battery and route, or open a session to take the wheel."
	>
		{#snippet actions()}
			<Button href="/tesla/multi" variant="secondary">Watch multiple</Button>
			<Button href="/tesla">New session</Button>
		{/snippet}
	</PageHeader>
</div>

<div class="db-container py-6">
	<div class="flex flex-wrap items-center gap-3 mb-6">
		<div
			class="inline-flex rounded-lg border border-[var(--db-line)] bg-[var(--db-surface)] p-1"
			role="group"
			aria-label="Filter by status"
		>
			{#each filterTabs as tab}
				<button
					type="button"
					onclick={() => (statusFilter = tab.key)}
					aria-pressed={statusFilter === tab.key}
					title={tab.title}
					class="text-sm px-4 py-1.5 rounded-lg transition-colors {statusFilter === tab.key
						? 'bg-[var(--db-solid)] text-[var(--db-solid-ink)]'
						: 'text-[var(--db-muted)] hover:bg-[var(--db-tint)]'}"
					>{tab.label}
					<span class="tabular-nums opacity-70">{counts[tab.key]}</span></button
				>
			{/each}
		</div>
		<input
			type="search"
			bind:value={search}
			placeholder="Search name, id or map"
			aria-label="Search sessions"
			class="flex-1 min-w-[12rem] max-w-sm rounded-lg border border-[var(--db-control)] bg-[var(--db-surface)] px-3 py-2 text-sm"
		/>
		<label class="flex items-center gap-2 text-sm text-[var(--db-muted)]">
			Sort
			<select
				bind:value={sortBy}
				class="rounded-lg border border-[var(--db-control)] bg-[var(--db-surface)] px-3 py-2 text-sm"
			>
				<option value="recent">Last activity</option>
				<option value="moves">Most moves</option>
				<option value="parks">Most parks</option>
			</select>
		</label>
		<p class="ml-auto text-sm text-[var(--db-muted)]">
			{filtered.length} of {sessions.length} · refreshes every 10 s
		</p>
		<Button variant="quiet" onclick={() => sessionsResult.reexecute?.({ requestPolicy: 'network-only' })}>Refresh</Button>
	</div>

	{#if $sessionsResult.fetching && sessions.length === 0}
		<div
			class="flex items-center justify-center py-24 text-[var(--db-muted)] bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)]"
		>
			<div class="text-center">
				<span class="text-4xl mb-4 block">🚗</span>
				<p class="text-lg">Loading sessions…</p>
			</div>
		</div>
	{:else if sessions.length === 0}
		<div
			class="flex flex-col items-center justify-center py-24 text-[var(--db-muted)] bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)]"
		>
			<span class="text-5xl mb-4">🚗</span>
			<p class="text-lg">No sessions yet — start one and watch it here live.</p>
			<Button href="/tesla" class="mt-6">New session</Button>
		</div>
	{:else if filtered.length === 0}
		<div
			class="flex flex-col items-center justify-center py-16 text-[var(--db-muted)] bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)]"
		>
			<p class="text-lg">No sessions match</p>
			<Button
				variant="secondary"
				class="mt-4"
				onclick={() => {
					statusFilter = 'all';
					search = '';
				}}>Clear filters</Button
			>
		</div>
	{:else}
		<div class="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-3 gap-4">
			{#each filtered as s (s.id)}
				<div
					class="relative bg-[var(--db-surface)] rounded-[var(--db-radius)] shadow-sm border border-[var(--db-line)] p-5 hover:shadow-md focus-within:shadow-md transition-shadow"
				>
					<div class="flex items-center justify-between mb-3">
						<div class="flex items-center gap-2 min-w-0">
							{#if editingId === s.id}
								<form onsubmit={(e) => commitEdit(s.id, e)} class="relative z-10 flex items-center gap-1">
									<input
										type="text"
										bind:value={editValue}
										onclick={(e) => e.stopPropagation()}
										onkeydown={(e) => e.key === 'Escape' && cancelEdit()}
										class="font-mono text-sm border-b border-[var(--db-control)] focus:border-[var(--db-ink)] outline-none px-1 w-32"
										use:focusNameField
									/>
									<button type="submit" aria-label="Save name" class="text-xs text-[var(--db-success)] hover:opacity-70"
										>✓</button
									>
									<button
										type="button"
										aria-label="Cancel rename"
										onclick={cancelEdit}
										class="text-xs text-[var(--db-muted)] hover:text-[var(--db-ink)]">✕</button
									>
								</form>
							{:else}
								<span class="text-sm text-[var(--db-ink)] truncate" title={`Session ${s.id}`}
									>{s.displayName ?? 'Unnamed session'}
									<span class="font-mono text-xs text-[var(--db-muted)]">{s.id}</span></span
								>
								{#if ownsSession(s.id)}
									<button
										onclick={(e) => startEdit(s, e)}
										class="relative z-10 text-[var(--db-muted)] hover:text-[var(--db-ink)] transition-colors flex-shrink-0"
										title="Rename"
										aria-label="Rename session">✎</button
									>
								{/if}
							{/if}
						</div>
						<div class="flex items-center gap-2 flex-shrink-0">
							{#if s.fogEnabled}
								<span
									class="text-xs text-[var(--db-accent)] bg-[var(--db-accent-wash)] rounded-full px-2 py-0.5"
									title={`Fog radius ${s.fogRadius}`}>🌫 Fog r{s.fogRadius}</span
								>
							{/if}
							<span
								class="text-xs text-[var(--db-muted)] bg-[var(--db-tint)] rounded-full px-2 py-0.5"
								title={s.mapName}>{mapLabel(s.mapName)}</span
							>
						</div>
					</div>
					<div class="mb-3">
						<div class="flex justify-between text-xs text-[var(--db-muted)] mb-1">
							<span>Battery</span><span>{s.battery} / {s.maxBattery}</span>
						</div>
						<div class="h-1.5 bg-[var(--db-tint)] rounded-full overflow-hidden">
							<div
								class="h-full rounded-full transition-all {s.battery / s.maxBattery > 0.5
									? 'bg-[var(--db-success)]'
									: s.battery / s.maxBattery > 0.25
										? 'bg-[var(--db-accent)]'
										: 'bg-[var(--db-danger)]'}"
								style="width: {Math.max(0, (s.battery / s.maxBattery) * 100)}%"
							></div>
						</div>
					</div>
					<div class="flex flex-wrap gap-3 text-xs text-[var(--db-muted)]">
						<span>{s.score} parks</span>
						<span>📍 {s.totalMoves} moves</span>
						<span>↺ {s.resetCount} resets</span>
						<span title={absoluteTime(s.lastActionAt)}>🕒 {relativeTime(s.lastActionAt, now)}</span>
						<span
							class="ml-auto font-medium {s.victory
								? 'text-[var(--db-success)]'
								: s.gameOver
									? 'text-[var(--db-danger)]'
									: 'text-[var(--db-muted)]'}"
						>
							{s.victory ? '🏆 Won' : s.gameOver ? lostLabel(s) : s.totalMoves === 0 ? 'Ready' : '🟢 Playing'}
						</span>
					</div>
					<div class="mt-4 text-right text-xs font-medium text-[var(--db-ink)]">
						<a
							href="/tesla/watch/{s.id}"
							class="hover:underline after:absolute after:inset-0 after:rounded-[var(--db-radius)]"
							>{sessionStatus(s) === 'playing' ? 'Play' : 'Watch'} →<span class="sr-only">
								{s.displayName ?? s.id}</span
							></a
						>
					</div>
				</div>
			{/each}
		</div>
	{/if}
</div>
