<script lang="ts">
	import type { Contract, ContractOffer } from './api';
	import { contractProgress, contractTerms, contractTitle } from './lateMechanics';
	import Panel from './Panel.svelte';
	import Button from '@drbrain/ui/components/Button.svelte';
	let { offers = [], active = [], history = [], tick, disabled = false, onAccept }: {
		offers?: ContractOffer[]; active?: Contract[]; history?: Contract[]; tick: number;
		disabled?: boolean; onAccept?: (offerID: string) => Promise<void>;
	} = $props();
	let pending = $state<string | null>(null);
	let error = $state<string | null>(null);
	async function accept(offer: ContractOffer) {
		// The offer window is half-open: [startTick, offerUntilTick), matching the engine's `Tick >= OfferUntilTick` rejection.
		if (!onAccept || disabled || pending || tick >= offer.offerUntilTick) return;
		const id = offer.id;
		pending = id;
		error = null;
		try { await onAccept(id); }
		catch (e) { error = e instanceof Error ? e.message : String(e); }
		finally { pending = null; }
	}
</script>

<Panel title="Contracts" summary={`${active.length} active`}>
	<div class="space-y-3 p-3 text-xs">
		{#if error}<p class="text-[var(--db-danger)]" role="alert">{error}</p>{/if}
		{#if !offers.length && !active.length}<p class="text-muted">No contracts available. Offers appear at month start when contracts are unlocked.</p>{/if}
		{#if offers.length}
			<h3 class="font-semibold text-body">Offers</h3>
			<ul class="space-y-2">
				{#each offers as offer (offer.id)}
					<li class="space-y-1 rounded border border-edge p-2">
						<h4 class="font-semibold text-body">{contractTitle(offer)}</h4>
						<p class="text-muted">{contractTerms(offer)}</p>
						<p class="text-muted">Window t{offer.startTick}–{offer.endTick} · {tick < offer.offerUntilTick ? `Accept within ${offer.offerUntilTick - tick} ticks` : 'Offer expired'}</p>
						{#if onAccept}<Button disabled={disabled || pending !== null || tick >= offer.offerUntilTick} onclick={() => accept(offer)}>{pending === offer.id ? 'Accepting…' : 'Accept contract'}</Button>{/if}
					</li>
				{/each}
			</ul>
		{/if}
		{#if active.length}
			<h3 class="font-semibold text-body">Active commitments</h3>
			<ul class="space-y-2">
				{#each active as contract (contract.id)}
					{@const progress = contractProgress(contract, tick)}
					<li class="space-y-1 rounded border border-edge p-2">
						<h4 class="font-semibold text-body">{contractTitle(contract)}</h4>
						<p class="text-muted">{contractTerms(contract)}</p>
						<progress class="h-2 w-full accent-[var(--db-accent)]" max={progress.max} value={progress.value} aria-label={contractTitle(contract)}></progress>
						<p class="text-muted">{progress.label}</p>
						<p class="text-muted">Window t{contract.startTick}–{contract.endTick} · settles in {Math.max(0, contract.endTick - tick)} ticks</p>
					</li>
				{/each}
			</ul>
		{/if}
		<details>
			<summary class="min-h-11 cursor-pointer py-3 font-semibold text-body">History ({history.length})</summary>
			{#if !history.length}<p class="text-muted">No settled contracts yet.</p>{/if}
			<ul class="space-y-2">
				{#each [...history].reverse() as contract (contract.id)}
					<li class="rounded border border-edge p-2">
						<strong>{contractTitle(contract)}</strong>
						<p class={contract.succeeded ? 'text-[var(--db-success)]' : 'text-[var(--db-danger)]'}>{contract.succeeded ? 'Succeeded' : 'Failed'} · settled t{contract.settledTick}</p>
						<p class="text-muted">{contract.delivered} delivered · {contract.onTime} on time · {contract.failures} failures</p>
					</li>
				{/each}
			</ul>
		</details>
	</div>
</Panel>
