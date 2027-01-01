<script lang="ts">
	import { lockTone } from '$lib/mazes/tower';
	import type { GameMap, GameState } from '$lib/mazes/types';

	let {
		map,
		state
	}: {
		/** Catalog letters: which keys and doors the map uses. */
		map: Pick<GameMap, 'keys' | 'doors'>;
		/** The run's held keys. */
		state: Pick<GameState, 'keysHeld'>;
	} = $props();

	const held = $derived(new Set((state.keysHeld ?? []).map((l) => l.toLowerCase())));
	const keys = $derived(map.keys ?? []);
	const doors = $derived(map.doors ?? []);
	const locked = $derived(doors.filter((d) => !held.has(d.toLowerCase())));
	const shown = $derived(keys.length > 0 || doors.length > 0);
	const label = $derived(
		`Keys: ${keys.length === 0 ? 'none on this map' : keys.map((k) => `${held.has(k) ? 'holding' : 'missing'} ${k}`).join(', ')}. ` +
			`Doors: ${doors.length === 0 ? 'none' : `${locked.length} of ${doors.length} locked`}.`
	);
</script>

<!-- Keys outlive the level you found them on, so the hidden board cannot show them: this does. -->
{#if shown}
	<div class="w-fit rounded-xl border border-indigo-200 bg-white p-2" data-testid="keyring" aria-label={label}>
		<p class="text-[10px] font-semibold uppercase tracking-widest text-indigo-900">Keys</p>
		<ul class="mt-1 flex flex-wrap items-center gap-1" aria-hidden="true">
			{#each keys as k (k)}
				{@const tone = lockTone(k)}
				{@const have = held.has(k)}
				<li
					class="flex h-6 w-6 items-center justify-center rounded-md border-2 text-xs font-bold"
					style={have
						? `background: ${tone.fill}; border-color: ${tone.fill}; color: ${tone.ink}`
						: `border-color: ${tone.fill}; border-style: dashed; color: ${tone.fill}`}
					data-testid="key-{k}"
					data-held={have}>{k}</li
				>
			{/each}
		</ul>
		<p class="mt-1 text-[11px] text-slate-600" data-testid="doors-locked">
			{#if doors.length === 0}
				no locked doors
			{:else if locked.length === 0}
				{doors.length === 1 ? 'door open' : `all ${doors.length} doors open`}
			{:else}
				{locked.length} of {doors.length} {doors.length === 1 ? 'door' : 'doors'} locked
			{/if}
		</p>
	</div>
{/if}
