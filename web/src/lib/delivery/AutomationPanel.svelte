<script lang="ts">
	import type { Snapshot } from './api';
	import Button from '@drbrain/ui/components/Button.svelte';
	import Panel from './Panel.svelte';
	type Licence = 'ROUTE_PLANNER' | 'AUTOPILOT';
	type Offer = Snapshot['licenseOffers'][number];
	let { snap, disabled, onBuy }: {
		snap: Snapshot; disabled: boolean;
		onBuy: (license: Licence) => void;
	} = $props();

	const BLURBS: Record<Licence, string> = {
		ROUTE_PLANNER: 'Click-to-drive: the server plans one route to a tile you pick. Avoids current closures, not traffic or future disruptions.',
		AUTOPILOT: 'Auto-run: assigning an order is the whole instruction. The car drives the pickup and delivery, charges when needed and returns to a depot. Which order goes to which car is still your decision.'
	};
	const NAMES: Record<Licence, string> = { ROUTE_PLANNER: 'Route planner', AUTOPILOT: 'Autopilot' };

	/** The first tier that unlocks automation and has not applied yet, if any. */
	const gatingTier = $derived(snap.tiers.find((tier) => !tier.applied && tier.unlocks.includes('route_planner')));

	/**
	 * Why a purchase is unavailable, in the same shape the Fleet and City tiers
	 * panels use: a disabled button plus one line of plain words naming what to
	 * do next. A disabled control with no stated reason is indistinguishable
	 * from a bug.
	 */
	function reasonFor(offer: Offer): string | null {
		if (gatingTier) return `Unlocked by tier ${gatingTier.index} · ${gatingTier.title}, which has not applied yet.`;
		if (offer.requires && !snap.licenses.includes(offer.requires)) {
			return 'Requires the route planner licence: the car needs somewhere to drive before it can drive itself there.';
		}
		if (snap.runOver) return 'This run has ended.';
		if (disabled) return 'Waiting for the current action…';
		if (snap.ledger.money < offer.price) {
			return `Costs $${offer.price.toLocaleString('en-US')} — you have $${snap.ledger.money.toLocaleString('en-US')}.`;
		}
		return null;
	}
</script>
<Panel title="Automation" summary="Route planner and autopilot licences">
	<div class="min-w-0 space-y-3 p-3 text-sm">
		{#if snap.licenseOffers.length === 0}
			<p class="text-xs text-muted">This city does not price automation.</p>
		{/if}
		{#each snap.licenseOffers as offer (offer.license)}
			{@const license = offer.license as Licence}
			{@const reason = offer.owned ? null : reasonFor(offer)}
			<div class="space-y-1">
				<div class="flex flex-wrap items-center justify-between gap-2">
					<span>
						{NAMES[license]}
						<small class="block text-muted">
							${offer.price.toLocaleString('en-US')} + ${offer.perDay.toLocaleString('en-US')}/day
						</small>
					</span>
					{#if offer.owned}
						<span class="text-[var(--db-success)]">Owned</span>
					{:else}
						<Button
							variant="secondary"
							disabled={Boolean(reason)}
							aria-describedby={`${offer.license}-reason`}
							onclick={() => onBuy(license)}>Buy {NAMES[license]}</Button
						>
					{/if}
				</div>
				{#if reason}
					<p id={`${offer.license}-reason`} class="text-xs text-muted">{reason}</p>
				{/if}
				<p class="text-xs text-muted">{BLURBS[license]}</p>
			</div>
		{/each}
	</div>
</Panel>
