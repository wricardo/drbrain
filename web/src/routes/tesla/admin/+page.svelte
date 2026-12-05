<script lang="ts">
	import PageHeader from '@drbrain/ui/components/PageHeader.svelte';
	import { getContextClient, queryStore, gql } from '@urql/svelte';
	import { onMount } from 'svelte';
	import { SESSIONS_QUERY } from '$lib/tesla/queries';

	const DELETE_SESSION = `
		mutation DeleteSession($id: ID!) {
			tesla {
				deleteSession(id: $id) { message }
			}
		}
	`;

	const client = getContextClient();
	const sessionsResult = queryStore({ client, query: gql(SESSIONS_QUERY) });

	type Session = { id: string; mapName: string };
	let sessions = $state<Session[]>([]);
	let deleting = $state<Set<string>>(new Set());
	let nukingAll = $state(false);
	let confirmNuke = $state(false);
	let errorMessage = $state('');

	onMount(() => {
		const u = sessionsResult.subscribe((r) => {
			const d = r?.data?.sessions?.sessions;
			if (d) sessions = d;
		});
		return u;
	});

	async function deleteSession(id: string) {
		errorMessage = '';
		deleting.add(id);
		deleting = new Set(deleting);
		const result = await client.mutation(gql(DELETE_SESSION), { id }).toPromise();
		if (result.error) errorMessage = result.error.message;
		deleting.delete(id);
		deleting = new Set(deleting);
		sessionsResult.reexecute?.({ requestPolicy: 'network-only' });
	}

	async function nukeAll() {
		if (!confirmNuke) {
			confirmNuke = true;
			return;
		}
		nukingAll = true;
		confirmNuke = false;
		errorMessage = '';
		const ids = sessions.map((s) => s.id);

		for (const id of ids) {
			const result = await client.mutation(gql(DELETE_SESSION), { id }).toPromise();
			if (result.error) {
				errorMessage = `Failed deleting ${id}: ${result.error.message}`;
				break;
			}
			sessions = sessions.filter((s) => s.id !== id);
		}

		nukingAll = false;
		sessionsResult.reexecute?.({ requestPolicy: 'network-only' });
	}
</script>

<svelte:head>
	<title>Admin · Tesla Road Trip · drbrain</title>
</svelte:head>

<div class="db-container py-8">
	<div class="mb-6">
		<PageHeader title="Admin" description="{sessions.length} active {sessions.length === 1 ? 'session' : 'sessions'}.">
			{#snippet actions()}
				<button
					type="button"
					onclick={nukeAll}
					disabled={nukingAll || sessions.length === 0}
					class="db-button"
					data-variant={confirmNuke ? 'primary' : 'secondary'}
					style:background={confirmNuke ? 'var(--db-danger)' : undefined}
				>
					{#if nukingAll}
						Deleting…
					{:else if confirmNuke}
						Confirm: delete all {sessions.length} sessions
					{:else}
						Delete all sessions
					{/if}
				</button>
			{/snippet}
		</PageHeader>
	</div>

	{#if errorMessage}
		<div
			class="mb-4 rounded-lg border border-[var(--db-danger)]/40 bg-[var(--db-danger)]/10 px-4 py-3 text-sm text-[var(--db-danger)]"
		>
			{errorMessage}
		</div>
	{/if}

	{#if sessions.length === 0}
		<div class="text-center py-20 text-[var(--db-muted)]">
			<p class="text-lg">No sessions</p>
		</div>
	{:else}
		<div
			class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] divide-y divide-[var(--db-line)] shadow-sm overflow-hidden"
		>
			{#each sessions as s (s.id)}
				<div class="flex items-center justify-between px-5 py-3">
					<div class="flex items-center gap-3">
						<span class="font-mono text-sm text-[var(--db-ink)]">{s.id}</span>
						<span class="text-xs text-[var(--db-muted)] bg-[var(--db-tint)] rounded-full px-2 py-0.5">{s.mapName}</span>
					</div>
					<div class="flex items-center gap-3">
						<a
							href="/tesla/watch/{s.id}"
							class="text-xs text-[var(--db-muted)] hover:text-[var(--db-ink)] transition-colors">Watch</a
						>
						<button
							onclick={() => deleteSession(s.id)}
							disabled={deleting.has(s.id)}
							class="text-xs px-3 py-1 rounded-lg border border-[var(--db-danger)] text-[var(--db-danger)] hover:bg-[var(--db-danger)]/10 transition-colors disabled:opacity-40"
						>
							{deleting.has(s.id) ? 'Deleting…' : 'Delete'}
						</button>
					</div>
				</div>
			{/each}
		</div>
	{/if}
</div>
