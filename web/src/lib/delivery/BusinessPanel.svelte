<script lang="ts">
	import type { BusinessOffer } from '$lib/delivery/api';
	import Panel from '$lib/delivery/Panel.svelte';

	/**
	 * The kitchen market.
	 *
	 * One row per kitchen, ranked by trailing profit so the good businesses are
	 * first. Unowned kitchens offer a buy price; owned ones show what was put in,
	 * the bid, and the gain or loss selling now would realise — the only honest
	 * measure of whether the decision paid. Every price comes from the server;
	 * nothing here recomputes a valuation.
	 *
	 * The menu price is a bounded percentage of the city base. Both sides are
	 * shown on the control's own line ("more per box · fewer orders") because a
	 * one-sided price control would be a free-money button and a player must see
	 * that before using it.
	 */
	interface Props {
		businesses: BusinessOffer[];
		/** Kitchen display names, keyed by id, from the city view. */
		names?: Record<string, string>;
		/** The city's permitted menu band, as percentages of base. */
		priceBand?: { min: number; max: number };
		disabled?: boolean;
		onBuy?: (kitchenId: string) => void;
		onSell?: (kitchenId: string) => void;
		onSetPrice?: (kitchenId: string, pct: number) => void;
		onBuySlots?: (kitchenId: string) => void;
	}

	let { businesses, names = {}, priceBand = { min: 80, max: 150 }, disabled = false, onBuy, onSell, onSetPrice, onBuySlots }: Props =
		$props();

	const ranked = $derived([...businesses].sort((a, b) => b.trailingProfit - a.trailingProfit));
	const ownedCount = $derived(businesses.filter((b) => b.owned).length);

	function money(value: number): string {
		const sign = value < 0 ? '−' : '';
		return `${sign}$${Math.abs(value)}`;
	}

	function gainTone(value: number): string {
		if (value > 0) return 'text-[var(--color-money)]';
		if (value < 0) return 'text-[var(--color-danger)]';
		return 'text-muted';
	}
</script>

<Panel title="Kitchens for sale" summary="{ownedCount} of {businesses.length} owned">
	{#if businesses.length === 0}
		<p class="px-3 py-2 text-xs text-muted">Kitchen businesses appear once the business mechanic is unlocked.</p>
	{:else}
		<ul class="divide-y divide-edge">
			{#each ranked as b (b.kitchenId)}
				<li class="px-3 py-2" data-testid="business-row">
					<div class="flex items-baseline justify-between gap-2">
						<span class="min-w-0">
							<span class="text-xs font-medium text-body">{names[b.kitchenId] ?? b.kitchenId}</span>
							{#if b.owned}
								<span class="ml-1 rounded bg-[var(--db-accent)]/15 px-1 text-[10px] font-semibold text-[var(--db-accent)]">Owned</span>
							{/if}
							<span class="block text-[11px] text-faint">
								trailing {money(b.trailingProfit)} · last month {money(b.monthProfit)} · menu {b.priceMultiplierPct}%
							</span>
						</span>
						{#if b.owned}
							<span class="shrink-0 text-right">
								<span class="block text-xs text-body">bid {money(b.bid)}</span>
								<span class="block text-[11px] {gainTone(b.unrealisedGain)}">
									{#if b.unrealisedGain === 0}
										even · {money(b.costBasis)} in
									{:else}
										{b.unrealisedGain > 0 ? '+' : ''}{money(b.unrealisedGain)} vs {money(b.costBasis)} in
									{/if}
								</span>
							</span>
						{:else}
							<button
								type="button"
								class="min-h-11 shrink-0 rounded border border-[var(--color-money)]/50 px-2 text-xs text-[var(--color-money)] hover:bg-[var(--color-money)]/10"
								disabled={disabled}
								onclick={() => onBuy?.(b.kitchenId)}
							>
								Buy {money(b.ask)}
							</button>
						{/if}
					</div>

					{#if b.owned && onSetPrice}
						<div class="mt-1 flex flex-wrap items-center gap-2">
							<label class="flex min-h-11 items-center gap-1 text-[11px] text-muted">
								Menu price
								<input
									type="range"
									class="w-24"
									min={priceBand.min}
									max={priceBand.max}
									step="5"
									value={b.priceMultiplierPct}
									disabled={disabled}
									aria-label="Menu price for {names[b.kitchenId] ?? b.kitchenId}"
									onchange={(event) => onSetPrice(b.kitchenId, Number(event.currentTarget.value))}
								/>
								<span class="tabular-nums text-body">{b.priceMultiplierPct}%</span>
							</label>
							{#if onBuySlots}
								<button
									type="button"
									class="min-h-11 rounded border border-edge px-2 text-[11px] text-muted hover:bg-surface-muted"
									disabled={disabled}
									onclick={() => onBuySlots(b.kitchenId)}
								>
									+1 prep slot{b.extraSlots ? ` (${b.extraSlots})` : ''}
								</button>
							{/if}
							{#if onSell}
								<button
									type="button"
									class="min-h-11 rounded border border-edge px-2 text-[11px] text-muted hover:bg-surface-muted"
									disabled={disabled}
									onclick={() => onSell(b.kitchenId)}
								>
									Sell
								</button>
							{/if}
						</div>
						<p class="mt-0.5 text-[11px] text-faint">
							Higher price: more per box, fewer orders as customers pick cheaper kitchens. Lower price: the reverse.
						</p>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
</Panel>
