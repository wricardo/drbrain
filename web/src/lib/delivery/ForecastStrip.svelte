<script lang="ts">
	import type { Disruption } from './api';
	import { disruptionArea, disruptionName } from './lateMechanics';
	let { forecast = [], active = [], tick }: { forecast?: Disruption[]; active?: Disruption[]; tick: number } = $props();
	const upcoming = $derived([...forecast].sort((a, b) => a.startTick - b.startTick || a.id.localeCompare(b.id)));
</script>

{#if upcoming.length || active.length}
	<section class="db-panel min-w-0 px-3 py-2" aria-label="Disruption forecast">
		<h2 class="text-xs font-semibold text-body">City forecast</h2>
		<ul class="mt-1 flex flex-wrap gap-2 text-xs">
			{#each active as disruption (disruption.id)}
				<li class="max-w-full rounded border border-amber-700 bg-amber-50 px-2 py-1 text-amber-950">
					<strong>{disruptionName(disruption.kind)} active</strong> · {disruptionArea(disruption)} · ends in {Math.max(0, disruption.endTick - tick)} ticks
				</li>
			{/each}
			{#each upcoming as disruption (disruption.id)}
				<li class="max-w-full rounded border border-edge bg-surface-muted px-2 py-1 text-body">
					<strong>{disruptionName(disruption.kind)} in {Math.max(0, disruption.startTick - tick)} ticks</strong> · {disruptionArea(disruption)} · t{disruption.startTick}–{disruption.endTick}
				</li>
			{/each}
		</ul>
	</section>
{/if}
