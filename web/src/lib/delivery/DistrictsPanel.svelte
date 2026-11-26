<script lang="ts">
	import type { DistrictView } from '$lib/delivery/api';
	import Panel from '$lib/delivery/Panel.svelte';

	let { districts }: { districts: DistrictView[] } = $props();
</script>

<Panel title="Districts" summary="{districts.length} districts">
	{#if districts.length === 0}
		<p class="px-3 py-2 text-xs text-muted">No district service data yet.</p>
	{:else}
		<div class="px-3 py-2">
			<table class="w-full table-fixed text-left text-xs tabular-nums">
				<caption class="sr-only">Rolling district service rates, current pay and customer counts</caption>
				<thead class="text-muted">
					<tr>
						<th scope="col" class="w-[30%] pb-2 pr-2 font-medium">District</th>
						<th scope="col" class="w-[30%] pb-2 pr-2 font-medium">Service</th>
						<th scope="col" class="w-[17%] pb-2 pr-2 font-medium">Pay</th>
						<th scope="col" class="pb-2 text-right font-medium">Customers</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-edge">
					{#each districts as district (district.name)}
						<tr>
							<th scope="row" class="break-words py-2 pr-2 font-medium text-body">{district.name}</th>
							<td class="py-2 pr-2">
								<span>{Math.round(district.rate * 100)}%</span>
								<div class="mt-1 h-1.5 overflow-hidden rounded-full bg-track" role="meter" aria-label="{district.name} service rate" aria-valuemin="0" aria-valuemax="100" aria-valuenow={district.rate * 100}>
									<div class="h-full bg-[var(--db-accent)]" style="width: {Math.max(0, Math.min(100, district.rate * 100))}%"></div>
								</div>
							</td>
							<td class="py-2 pr-2">{Math.round(district.payMultiplier * 100)}%</td>
							<td class="py-2 text-right">{district.customers.length}</td>
						</tr>
					{/each}
				</tbody>
			</table>
			<p class="mt-2 text-[11px] text-muted">Service reflects recent order outcomes. Pay is the district’s current share of the quoted reward.</p>
		</div>
	{/if}
</Panel>
