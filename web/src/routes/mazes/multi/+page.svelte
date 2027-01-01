<script lang="ts">
	import { page } from '$app/stores';
	import { getContextClient } from '@urql/svelte';
	import { pageTitle } from '$lib/mazes/brand';
	import WatchCell from '$lib/mazes/components/WatchCell.svelte';
	import Button from '@drbrain/ui/components/Button.svelte';

	/** Session ids from ?ids=a,b,c (deduplicated, at most 12 boards). */
	const ids = [...new Set(($page.url.searchParams.get('ids') ?? '').split(',').map((s) => s.trim()).filter(Boolean))].slice(0, 12);
	const client = getContextClient();
</script>

<svelte:head><title>{pageTitle('Watch multiple')}</title></svelte:head>

<div class="db-container py-6">
	<div class="flex flex-wrap items-center justify-between gap-2">
		<div>
			<h1 class="text-xl font-semibold tracking-tight text-indigo-950">{ids.length === 0 ? 'Watch multiple sessions' : `Watching ${ids.length} ${ids.length === 1 ? 'session' : 'sessions'}`}</h1>
			<p class="mt-1 text-sm text-[var(--db-muted)]">Live read-only boards. Open one for the full view.</p>
		</div>
		<Button href="/mazes/sessions" variant="secondary">Change selection</Button>
	</div>
	{#if ids.length === 0}
		<p class="mt-6 rounded-xl border border-indigo-200 bg-white px-4 py-6 text-sm text-slate-600" data-testid="multi-empty">
			Pick sessions to watch on the Sessions page.
			<a href="/mazes/sessions" class="ml-2 inline-block rounded-lg bg-indigo-600 px-3 py-1.5 font-semibold text-white hover:bg-indigo-700">Open Sessions</a>
		</p>
	{:else}
		<div class="mt-5 grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
			{#each ids as id (id)}
				<WatchCell {id} {client} />
			{/each}
		</div>
	{/if}
</div>
