<script lang="ts">
	import type { Snapshot } from './api';
	import Panel from './Panel.svelte';
	let { snap }: { snap: Snapshot } = $props();
	const economy = $derived(snap.economy);
	const curve = $derived(snap.calendar?.curve ?? []);
	const maximum = $derived(Math.max(1, ...curve.map(point => point[1])));
</script>
<Panel title="Economy" summary={economy ? `$${economy.monthlyCostEstimate}/month` : 'Locked or disabled'}>
	{#if economy}
		<div class="overflow-x-auto p-3 text-sm tabular-nums">
			<table class="w-full text-left"><caption class="sr-only">Estimated recurring costs</caption><thead><tr><th>Cost</th><th>Daily</th><th>Monthly</th></tr></thead><tbody>
				{#each [['Wages', economy.wagePerDay], ['Maintenance', economy.maintenancePerDay], ['Automation', economy.automationPerDay]] as [name, cost]}
					<tr><th class="font-normal">{name}</th><td>${cost}</td><td>${Number(cost) * economy.daysPerMonth}</td></tr>
				{/each}
				<tr><th class="font-normal">Rent</th><td>—</td><td>${economy.rentPerMonth}</td></tr>
				<tr><th class="font-normal">Interest</th><td>—</td><td>${snap.interestDueEstimate}</td></tr>
			</tbody></table>
			<p class="my-2 text-xs text-muted">Estimates exclude future income and purchases. Next bill: tick {economy.nextBillingTick}.</p>
			<table class="w-full text-left text-xs"><caption class="text-left font-semibold">Per-vehicle costs and sale quotes</caption><thead><tr><th>Vehicle</th><th>Wage/day</th><th>Maint./day</th><th>Steps</th><th>Sale</th></tr></thead><tbody>
				{#each economy.carCosts as cost (cost.carId)}<tr><th class="font-normal">{snap.cars.find(c => c.id === cost.carId)?.name ?? cost.carId}</th><td>${cost.wagePerDay}</td><td>${cost.maintenancePerDay}</td><td>{cost.odometer}</td><td>${cost.saleValue}</td></tr>{/each}
			</tbody></table>
			<p class="mt-2 text-xs text-muted">Sell vehicles with confirmation in Fleet below.</p>
		</div>
	{/if}
	{#if snap.calendar}
		<div class="p-3"><p class="text-xs text-muted">Today's demand · {snap.calendar.multiplier.toFixed(2)}× now</p>
			<svg viewBox="0 0 240 60" class="w-full" role="img" aria-label="Daily demand curve with current time marker">
				<polyline fill="none" stroke="var(--db-accent)" stroke-width="2" points={curve.map(point => `${point[0] * 240},${55 - point[1] / maximum * 50}`).join(' ')} />
				<line x1={snap.calendar.timeOfDay * 240} x2={snap.calendar.timeOfDay * 240} y1="0" y2="60" stroke="var(--db-danger)" stroke-dasharray="3 2" />
			</svg><p class="flex justify-between text-xs text-muted"><span>00:00</span><span>12:00</span><span>24:00</span></p>
		</div>
	{/if}
</Panel>
