<script lang="ts">
	import type { MarketListing, SectorHistory } from '$lib/delivery/api';
	import Panel from '$lib/delivery/Panel.svelte';

	/**
	 * The market: what is for sale this month, and where each sector's multiple is.
	 *
	 * The formula is deliberately not published. What a player gets is the
	 * observed history — the multiples the market has already quoted — and has to
	 * read the cycle from it. That is the decision this panel exists to support,
	 * so the sparkline is the point of the panel rather than decoration.
	 *
	 * Offers lapse: the countdown is in ticks, and the deadline is exclusive, so
	 * a listing at 0 ticks is gone on the next tick rather than buyable at it.
	 */
	interface Props {
		listings: MarketListing[];
		history: SectorHistory[];
		/** Kitchen display names, keyed by id, from the city view. */
		names?: Record<string, string>;
		/** Current tick, for the offer countdown. */
		tick: number;
		disabled?: boolean;
		onBuy?: (kitchenId: string) => void;
	}

	let { listings, history, names = {}, tick, disabled = false, onBuy }: Props = $props();

	/** A sparkline path for one series across the given width and height. */
	function sparkPath(values: number[]): string {
		if (values.length < 2) return '';
		const lo = Math.min(...values);
		const hi = Math.max(...values);
		const span = hi - lo || 1;
		return values
			.map((v, i) => {
				const x = (i / (values.length - 1)) * 100;
				const y = 30 - ((v - lo) / span) * 26;
				return `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`;
			})
			.join(' ');
	}

	function multipleTone(values: number[]): string {
		if (values.length < 2) return 'text-muted';
		const latest = values[values.length - 1];
		const mean = values.reduce((a, b) => a + b, 0) / values.length;
		if (latest > mean * 1.02) return 'text-[var(--color-warn)]';
		if (latest < mean * 0.98) return 'text-[var(--color-money)]';
		return 'text-muted';
	}

	function reading(values: number[]): string {
		if (values.length < 2) return 'no history';
		const latest = values[values.length - 1];
		const mean = values.reduce((a, b) => a + b, 0) / values.length;
		if (latest > mean * 1.02) return 'dear: a bad month to buy';
		if (latest < mean * 0.98) return 'cheap: a good month to buy';
		return 'near its average';
	}
</script>

<Panel title="Market" summary="{listings.length} for sale">
	{#if history.length > 0}
		<ul class="divide-y divide-edge border-b border-edge" aria-label="Sector valuation cycles">
			{#each history as h (h.sector)}
				<li class="flex items-center gap-3 px-3 py-1.5" data-testid="sector-row">
					<span class="min-w-0 flex-1">
						<span class="block text-xs text-body">{h.sector}</span>
						<span class="block text-[11px] text-faint">{reading(h.months)}</span>
					</span>
					<svg viewBox="0 0 100 32" class="h-8 w-24 shrink-0" role="img" aria-label="{h.sector} multiple over {h.months.length} months">
						<path d={sparkPath(h.months)} fill="none" stroke="currentColor" stroke-width="1.5" class={multipleTone(h.months)} />
					</svg>
					<span class="w-10 shrink-0 text-right text-xs tabular-nums text-muted">
						{(h.months[h.months.length - 1] ?? 1).toFixed(2)}×
					</span>
				</li>
			{/each}
		</ul>
	{/if}

	{#if listings.length === 0}
		<p class="px-3 py-2 text-xs text-muted">Nothing is listed this month. Prices still move; wait for a seller.</p>
	{:else}
		<ul class="divide-y divide-edge">
			{#each listings as l (l.kitchenId)}
				<li class="flex items-baseline justify-between gap-2 px-3 py-2" data-testid="listing-row">
					<span class="min-w-0">
						<span class="text-xs text-body">{names[l.kitchenId] ?? l.kitchenId}</span>
						<span class="block text-[11px] text-faint">
							{l.sector} · offer closes in {Math.max(0, l.offerUntilTick - tick)} ticks
						</span>
					</span>
					<button
						type="button"
						class="min-h-11 shrink-0 rounded border border-[var(--color-money)]/50 px-2 text-xs text-[var(--color-money)] hover:bg-[var(--color-money)]/10"
						disabled={disabled}
						onclick={() => onBuy?.(l.kitchenId)}
					>
						Buy ${l.ask}
					</button>
				</li>
			{/each}
		</ul>
	{/if}
</Panel>
