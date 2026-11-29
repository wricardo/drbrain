<script lang="ts">
	import type { KitchenEconomics } from '$lib/delivery/api';
	import Panel from '$lib/delivery/Panel.svelte';

	/**
	 * Kitchen trading, read-only.
	 *
	 * Every figure comes from the server (`snapshot.kitchens`): revenue is
	 * recognised at pickup, waste is what never left the kitchen, and the
	 * trailing profit is the mean over the city's configured window. Showing
	 * those numbers is what makes the later decision — buy a kitchen or not —
	 * possible at all, so this panel is about evidence, not action.
	 *
	 * Four columns, with the cost breakdown on a sub-line under the name. Seven
	 * columns did not fit the panel and cut off the trailing profit, which is the
	 * one number the panel exists to show.
	 */
	interface Props {
		kitchens: KitchenEconomics[];
		/** Kitchen display names, keyed by id, from the city view. */
		names?: Record<string, string>;
	}

	let { kitchens, names = {} }: Props = $props();

	// Sorted by trailing profit: the question this panel answers is "which
	// kitchen is actually a good business", so the ranking is the useful order.
	const ranked = $derived([...kitchens].sort((a, b) => b.trailingProfit - a.trailingProfit));

	function tone(profit: number): string {
		if (profit > 0) return 'text-[var(--color-money)]';
		if (profit < 0) return 'text-[var(--color-danger)]';
		return 'text-muted';
	}

	function money(value: number): string {
		const sign = value < 0 ? '−' : '';
		return `${sign}$${Math.abs(value)}`;
	}
</script>

<Panel title="Kitchens" summary="{kitchens.length} trading">
	{#if kitchens.length === 0}
		<p class="px-3 py-2 text-xs text-muted">
			Kitchen trading appears once the business mechanic is unlocked.
		</p>
	{:else}
		<table class="w-full text-xs" data-testid="kitchen-economics">
			<caption class="sr-only">Kitchen revenue, costs and trailing profit, best business first</caption>
			<thead>
				<tr class="border-b border-edge text-left text-faint">
					<th scope="col" class="px-3 py-1 font-medium">Kitchen</th>
					<th scope="col" class="px-2 py-1 text-right font-medium">Boxes</th>
					<th scope="col" class="px-2 py-1 text-right font-medium">Revenue</th>
					<th scope="col" class="px-3 py-1 text-right font-medium">Trailing</th>
				</tr>
			</thead>
			<tbody>
				{#each ranked as k (k.kitchenId)}
					{@const latest = k.months[k.months.length - 1]}
					<tr class="border-b border-edge/50 align-top">
						<td class="px-3 py-1">
							<span class="block text-body">{names[k.kitchenId] ?? k.kitchenId}</span>
							<span class="block text-[11px] text-faint">
								food {money(-(latest?.foodCost ?? 0))} · waste {money(-(latest?.waste ?? 0))} · opex
								{money(-(latest?.opex ?? 0))}
							</span>
						</td>
						<td class="px-2 py-1 text-right tabular-nums text-muted">{latest?.orders ?? 0}</td>
						<td class="px-2 py-1 text-right tabular-nums text-money">{money(latest?.revenue ?? 0)}</td>
						<td class="px-3 py-1 text-right tabular-nums font-medium {tone(k.trailingProfit)}">
							{money(k.trailingProfit)}
						</td>
					</tr>
				{/each}
			</tbody>
		</table>
		<p class="px-3 py-2 text-[11px] text-faint">
			Newest month shown. Revenue is booked when food leaves the kitchen; an order that never left books its food
			as waste. Trailing is the mean monthly profit over the city's window.
		</p>
	{/if}
</Panel>
