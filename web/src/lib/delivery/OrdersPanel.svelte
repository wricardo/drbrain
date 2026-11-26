<script lang="ts">
	import type { BatchView, OrderState, OrderView } from '$lib/delivery/api';
	import { deadlineTone } from '$lib/delivery/glyphs';
	import { formatCountdown, groupOrders, type OrderSort } from '$lib/delivery/orders';
	import Panel from '$lib/delivery/Panel.svelte';
	import Button from '@drbrain/ui/components/Button.svelte';
	import Modal from '@drbrain/ui/components/Modal.svelte';

	interface Props {
		orders: OrderView[];
		tick?: number;
		batches?: BatchView[];
		selectedCarId: string | null;
		/** Hold size of the selected car, used to explain an unassignable order. */
		selectedCarCapacity?: number | null;
		selectedOrderId?: string | null;
		onAssign?: (orderId: string) => void;
		onUnassign?: (orderId: string) => void;
		onSelectOrder?: (orderId: string) => void;
		onDecline?: (orderId: string) => void | Promise<void>;
		disabled?: boolean;
	}

	let {
		orders,
		tick = 0,
		batches = [],
		selectedCarId,
		selectedCarCapacity = null,
		selectedOrderId = null,
		onAssign,
		onUnassign,
		onSelectOrder,
		onDecline,
		disabled = false
	}: Props = $props();

	const open = $derived(
		orders.filter((o) => o.state === 'PENDING' || o.state === 'ASSIGNED' || o.state === 'PICKED_UP')
	);
	const finished = $derived(
		orders.filter((o) => (o.state === 'DONE' || o.state === 'EXPIRED' || o.state === 'DECLINED' || o.state === 'SPOILED') && (kindFilter === 'ALL' || o.kind === kindFilter))
	);
	let kindFilter = $state('ALL');
	let sort = $state<OrderSort>('deadline');
	const kinds = $derived([...new Set(orders.map((order) => order.kind))].sort());
	const filtered = $derived(open.filter((order) => kindFilter === 'ALL' || order.kind === kindFilter));
	const groups = $derived(groupOrders(filtered, sort));
	$effect(() => {
		if (kindFilter !== 'ALL' && !kinds.includes(kindFilter as OrderView['kind'])) kindFilter = 'ALL';
	});
	const batchById = $derived(new Map(batches.map((batch) => [batch.id, batch])));
	const kindHelp: Record<string, string> = {
		STANDARD: 'Normal pickup, deadline and delivery pay.',
		BULK: 'A larger order: reserve room for every box before assigning.',
		EXPRESS: 'Short deadline and premium pay. A late delivery loses the express premium and costs extra satisfaction.',
		VIP: 'Premium customer: on-time delivery improves satisfaction; expiry has a larger satisfaction penalty.',
		COLD: 'Deliver directly after pickup. Cold cargo cannot share its vehicle with other orders and spoils after its last safe tick.',
		SCHEDULED: 'Assignable now, but pickup cannot happen before its ready tick. Wait at the kitchen without a queued departure.',
		BATCH: 'Linked drops from one kitchen. Assign together to one vehicle; every drop on time earns a batch bonus.'
	};
	const kindIcon: Record<string, string> = {
		STANDARD: 'M3 3h10v10H3z M3 6h10 M8 3v3',
		BULK: 'M2 2h5v5H2z M9 2h5v5H9z M2 9h5v5H2z M9 9h5v5H9z',
		EXPRESS: 'M9 1 3 9h4l-1 6 7-9H9z',
		VIP: 'm8 1 2 4 5 .7-3.5 3.5.8 5L8 12l-4.3 2.2.8-5L1 5.7 6 5z',
		COLD: 'M8 1v14 M2 4l12 8 M2 12l12-8 M5 2l3 3 3-3 M5 14l3-3 3 3',
		SCHEDULED: 'M8 2a6 6 0 1 0 0 12 6 6 0 0 0 0-12 M8 4v4l3 2',
		BATCH: 'M1 2h6v5H1z M9 9h6v5H9z M3 9h3v3h3 M9 4h3v3'
	};

	let confirmingId = $state<string | null>(null);
	let declining = $state(false);
	let declineError = $state<string | null>(null);
	const confirming = $derived(orders.find((o) => o.id === confirmingId) ?? null);
	$effect(() => {
		if (confirmingId && confirming?.state !== 'ASSIGNED') confirmingId = null;
	});

	async function decline(order: OrderView) {
		if (!onDecline || disabled || declining || (order.state !== 'PENDING' && order.state !== 'ASSIGNED')) return;
		declining = true;
		declineError = null;
		try {
			await onDecline(order.id);
			confirmingId = null;
		} catch (error) {
			declineError = error instanceof Error ? error.message : String(error);
		} finally {
			declining = false;
		}
	}

	function requestDecline(order: OrderView) {
		if (!onDecline || disabled || declining) return;
		declineError = null;
		if (order.state === 'ASSIGNED') confirmingId = order.id;
		else if (order.state === 'PENDING') void decline(order);
	}

	function onKey(event: KeyboardEvent) {
		if (event.defaultPrevented || event.repeat || event.altKey || event.ctrlKey || event.metaKey || event.key.toLowerCase() !== 'x') return;
		if (event.target instanceof Element && event.target.closest('input, textarea, select, [contenteditable], dialog')) return;
		if (confirmingId || !onDecline || disabled || declining) return;
		const selected = filtered.find((order) => order.id === selectedOrderId);
		if (!selected || (selected.state !== 'PENDING' && selected.state !== 'ASSIGNED')) return;
		event.preventDefault();
		requestDecline(selected);
	}

	// Typed by the generated union, so adding an order state on the server
	// and regenerating makes this map fail to compile until it is handled.
	const stateBadge: Record<OrderState, { text: string; cls: string }> = {
		PENDING: { text: 'open', cls: 'bg-track text-body' },
		ASSIGNED: { text: 'ASSIGNED', cls: 'bg-[var(--color-charger)]/20 text-[var(--color-charger)]' },
		PICKED_UP: { text: 'CARRYING', cls: 'bg-[var(--color-customer)]/20 text-[var(--color-customer)]' },
		DONE: { text: 'delivered', cls: 'bg-[var(--color-money)]/20 text-[var(--color-money)]' },
		EXPIRED: { text: 'EXPIRED', cls: 'bg-[var(--color-danger)]/20 text-[var(--color-danger)]' },
		SPOILED: { text: 'SPOILED', cls: 'bg-[var(--db-danger)]/15 text-[var(--db-danger)]' },
		DECLINED: { text: 'DECLINED', cls: 'bg-track text-muted' }
	};
</script>

<svelte:window onkeydown={onKey} />

{#snippet orderCard(o: OrderView, boxes: number)}
				{@const tooBigOrder = selectedCarCapacity !== null && boxes > selectedCarCapacity}
				<div
					class="border-l-2 transition-colors {o.id === selectedOrderId
						? 'border-[var(--db-accent)] bg-surface-muted'
						: 'border-transparent hover:bg-surface-muted'}"
				>
					<button
						type="button"
						class="w-full px-3 py-2 text-left"
						aria-pressed={o.id === selectedOrderId}
						onclick={() => onSelectOrder?.(o.id)}
					>
						<div class="flex items-baseline justify-between gap-2">
							<span class="text-sm text-body">
								{#if o.quantity > 1}
									<span class="text-[var(--color-warn)]">{o.quantity}×</span>
								{/if}
								{o.itemName}
								<span class="ml-1 inline-flex items-center gap-1 rounded bg-[var(--db-accent-wash)] px-1.5 py-0.5 text-[11px] font-semibold text-[var(--db-accent)]" title={kindHelp[o.kind] ?? 'Standard delivery'}>
									<svg class="h-3 w-3" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" aria-hidden="true"><path d={kindIcon[o.kind] ?? kindIcon.STANDARD} /></svg>{o.kind.toLowerCase()}
								</span>
							</span>
							<span class="rounded px-1.5 py-0.5 text-[11px] {stateBadge[o.state].cls}"
								>{stateBadge[o.state].text}</span
							>
						</div>

						<div class="mt-1 text-xs text-muted">
							<span class="text-[var(--color-kitchen)]">{o.kitchenName}</span>
							<span class="mx-1">→</span>
							<span class="text-[var(--color-customer)]">{o.customerName}</span>
						</div>
						<p class="mt-1 text-xs text-muted">{o.district} · pays {Math.round(o.payMultiplier * 100)}%</p>
						{#if o.kind === 'SCHEDULED' && o.readyTick > tick}
							<p class="mt-1 text-xs text-[var(--db-accent)]">Pickup in {formatCountdown(o.readyTick - tick, '')} · ready at tick {o.readyTick}. Assign now; wait at the kitchen.</p>
						{:else if o.state !== 'PICKED_UP' && o.readyTick > tick}
							<p class="mt-1 text-xs text-muted">Preparing · pickup in {formatCountdown(o.readyTick - tick, '')}</p>
						{/if}
						{#if o.kind === 'COLD'}
							<p class="mt-1 text-xs text-muted">Cold chain · direct delivery only; no other cargo or new assignments while carrying.</p>
							{#if o.state === 'PICKED_UP' && o.spoilTick !== null}
								<p class="mt-1 text-xs {deadlineTone(o.spoilTick - tick)}">Cold safe time: {formatCountdown(Math.max(0, o.spoilTick - tick), 'remaining')} · deliver by tick {o.spoilTick} inclusive</p>
							{/if}
						{/if}

						<div class="mt-1 flex items-center justify-between text-xs">
							<span class="text-[var(--color-money)]">${o.reward}</span>
							<span class={deadlineTone(o.ticksLeft)}>
								{formatCountdown(o.ticksLeft)}
							</span>
						</div>
					</button>

					{#if (o.state === 'PENDING' || o.state === 'ASSIGNED') && (onAssign || onUnassign || onDecline)}
						<div class="flex flex-wrap items-start gap-2 px-3 pb-2">
							{#if o.state === 'PENDING' && onAssign}
								<button
									type="button"
									class="min-h-11 w-full rounded bg-[var(--db-accent)] px-2 py-1.5 text-xs font-semibold text-white transition-colors hover:brightness-110 disabled:cursor-not-allowed disabled:bg-track disabled:text-faint"
									disabled={disabled || declining || !selectedCarId || tooBigOrder}
									onclick={() => {
										if (!tooBigOrder) onAssign(o.id);
									}}
									title={!selectedCarId
										? 'Select a car first'
										: tooBigOrder
											? `${o.batchId ? 'This batch' : 'This order'} needs ${boxes} boxes; the selected car holds ${selectedCarCapacity}`
											: o.batchId ? 'Assign the whole batch to the selected car' : 'Assign to the selected car'}
								>
									{!selectedCarId
										? 'Pick a car first'
										: tooBigOrder
											? `Needs a ${boxes}-box vehicle`
											: o.batchId ? 'Assign batch' : 'Assign'}
								</button>
								{#if tooBigOrder}
									<p class="mt-1 text-[11px] text-faint">
										The selected car holds {selectedCarCapacity} boxes. Buy a van or truck, or select a
										larger vehicle.
									</p>
								{/if}
							{:else if o.state === 'ASSIGNED' && onUnassign}
								<button
									type="button"
									class="min-h-11 w-full rounded border border-edge-strong px-2 py-1.5 text-xs text-muted hover:text-body"
									onclick={() => onUnassign(o.id)}
									disabled={disabled || declining}
								>
									{o.batchId ? 'Unassign batch' : 'Unassign'}
								</button>
							{/if}
							{#if onDecline}
								<Button variant="secondary" class="!w-full !text-xs" disabled={disabled || declining} onclick={() => requestDecline(o)}>
									{o.batchId ? 'Decline batch' : 'Decline'}
								</Button>
							{/if}
						</div>
					{/if}
				</div>
{/snippet}
<Panel
	title="Orders"
	summary="{open.length} open"
	bodyClass="max-h-72 overflow-y-auto"
	bodyLabel="Orders"
>
	<div class="space-y-2 border-b border-edge p-3">
		<div class="flex flex-wrap gap-1" role="group" aria-label="Filter orders by kind">
			{#each ['ALL', ...kinds] as kind (kind)}
				<button type="button" class="min-h-11 rounded-full border px-2 text-xs {kindFilter === kind ? 'border-[var(--db-accent)] bg-[var(--db-accent-wash)] text-[var(--db-accent)]' : 'border-edge text-muted'}" aria-pressed={kindFilter === kind} onclick={() => (kindFilter = kind)}>{kind === 'ALL' ? 'All kinds' : kind.toLowerCase()}</button>
			{/each}
		</div>
		<label class="flex min-h-11 items-center gap-2 text-xs text-muted">Sort orders
			<select class="db-input min-w-0 flex-1" bind:value={sort}>
				<option value="deadline">Deadline · soonest first</option>
				<option value="pay">Pay · highest first</option>
				<option value="district">District · A–Z</option>
			</select>
		</label>
	</div>
	{#if declineError && !confirmingId}
		<p class="px-3 py-2 text-xs text-[var(--db-danger)]" role="alert">{declineError}</p>
	{/if}
	{#if open.length === 0}
		<p class="p-3 text-xs text-faint">
			No open orders. The next customer request arrives on its own schedule.
		</p>
	{/if}
	{#if open.length > 0 && filtered.length === 0}<p class="p-3 text-xs text-muted">No open {kindFilter.toLowerCase()} orders. Choose another kind.</p>{/if}

		<ul class="divide-y divide-edge">
			{#each groups as group (group.id)}
				<li>
					{#if group.batchId}
						{@const batch = batchById.get(group.batchId)}
						<details open>
							<summary class="min-h-11 cursor-pointer bg-surface-muted px-3 py-2 text-xs">
								<span class="font-semibold text-body">Batch {group.batchId} · {batch?.members.length ?? group.orders.length} drops</span>
								{#if batch}<span class="mt-1 block text-muted">{batch.delivered}/{batch.members.length} delivered · {batch.onTime}/{batch.members.length} on time</span>{/if}
								{#if batch}<span class="mt-1 block font-medium text-[var(--color-money)]">On-time bonus: ${batch.bonus}{batch.onTime === batch.members.length ? ' earned' : ''}</span>{/if}
							</summary>
							<p class="px-3 py-2 text-xs text-muted">Assign any member to assign all remaining drops to one car. Unassign or decline affects every member not yet picked up. All drops on time earn a bonus.</p>
							<div class="divide-y divide-edge">
								{#each group.orders as o (o.id)}{@render orderCard(o, group.boxes)}{/each}
							</div>
						</details>
					{:else}
						{@render orderCard(group.orders[0], group.boxes)}
					{/if}
				</li>
			{/each}
		</ul>

		{#if finished.length > 0}
			<details class="border-t border-edge">
				<summary class="min-h-11 cursor-pointer px-3 py-2 text-xs text-faint hover:text-body">
					{finished.length} completed
				</summary>
				{#each batches as batch (batch.id)}
					<p class="px-3 py-2 text-xs text-muted">Batch {batch.id}: {batch.delivered}/{batch.members.length} delivered · {batch.onTime}/{batch.members.length} on time · ${batch.bonus} on-time bonus{batch.onTime === batch.members.length ? ' earned' : ''}</p>
				{/each}
				<ul class="divide-y divide-edge">
					{#each finished as o (o.id)}
						<li class="flex items-center justify-between gap-2 px-3 py-1.5 text-xs {o.state === 'DECLINED' ? 'text-muted' : ''}">
							<span class="text-faint">
								{#if o.quantity > 1}{o.quantity}× {/if}{o.itemName} → {o.customerName}
								<span class="mt-1 inline-flex items-center gap-1 text-[var(--db-accent)]"><svg class="h-3 w-3" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" aria-hidden="true"><path d={kindIcon[o.kind] ?? kindIcon.STANDARD} /></svg>{o.kind.toLowerCase()}{o.batchId ? ` · batch ${o.batchId}` : ''}</span>
								<span class="block">{o.district} · pays {Math.round(o.payMultiplier * 100)}%</span>
							</span>
							<span class={stateBadge[o.state].cls + ' rounded px-1.5 py-0.5 text-[11px]'}>
								{o.state === 'DONE' ? `+$${o.paid ?? o.reward}` : stateBadge[o.state].text}
							</span>
						</li>
					{/each}
				</ul>
			</details>
		{/if}
</Panel>

{#if confirming && confirming.state === 'ASSIGNED' && onDecline}
	<Modal title="Decline assigned order?" onclose={() => { if (!declining) confirmingId = null; }}>
		<p class="text-sm text-muted">
			Decline {confirming.itemName} for {confirming.customerName}? Its assigned car will no longer collect it.
			{#if confirming.batchId}This declines every member of batch {confirming.batchId} that has not been picked up, not just this drop.{/if}
		</p>
		{#if declineError}<p class="mt-2 text-sm text-[var(--db-danger)]" role="alert">{declineError}</p>{/if}
		<div class="mt-4 flex flex-wrap gap-2">
			<Button variant="secondary" disabled={declining} onclick={() => (confirmingId = null)}>Keep order</Button>
			<Button disabled={disabled || declining} onclick={() => { if (confirming) void decline(confirming); }}>{declining ? 'Declining…' : 'Decline order'}</Button>
		</div>
	</Modal>
{/if}
