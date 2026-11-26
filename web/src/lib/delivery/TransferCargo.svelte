<script lang="ts">
	import type { CarView, CityView, OrderView } from './api';
	import Button from '@drbrain/ui/components/Button.svelte';
	let { car, cars, orders, depots, disabled = false, onTransfer }: {
		car: CarView; cars: CarView[]; orders: OrderView[]; depots: CityView['depots'];
		disabled?: boolean; onTransfer: (orderId: string, toCarId: string) => Promise<void>;
	} = $props();
	const atDepot = $derived(depots.some(depot => depot.x === car.x && depot.y === car.y));
	const targets = $derived(atDepot ? cars.filter(target => target.id !== car.id && target.x === car.x && target.y === car.y) : []);
	const cargo = $derived(orders.filter(order => order.state === 'PICKED_UP' && order.assignedCar === car.id && car.cargo.includes(order.id)));
	let orderId = $state('');
	let toCarId = $state('');
	let pending = $state(false);
	let error = $state<string | null>(null);
	const selectedOrder = $derived(cargo.find(order => order.id === orderId) ?? cargo[0]);
	const selectedTarget = $derived(targets.find(target => target.id === toCarId) ?? targets[0]);
	async function transfer() {
		if (disabled || pending || !selectedOrder || !selectedTarget) return;
		pending = true;
		error = null;
		try { await onTransfer(selectedOrder.id, selectedTarget.id); }
		catch (e) { error = e instanceof Error ? e.message : String(e); }
		finally { pending = false; }
	}
</script>

{#if cargo.length}
	<div class="space-y-2 border-t border-edge px-3 py-2 text-xs" aria-label={`Transfer cargo from ${car.name}`}>
		{#if targets.length}
			<label class="block text-muted">Picked-up cargo
				<select class="db-input mt-1 w-full" value={selectedOrder?.id} onchange={event => orderId = event.currentTarget.value} disabled={disabled || pending}>
					{#each cargo as order (order.id)}<option value={order.id}>{order.itemName} · {order.quantity} boxes → {order.customerName}</option>{/each}
				</select>
			</label>
			<label class="block text-muted">Receiving vehicle
				<select class="db-input mt-1 w-full" value={selectedTarget?.id} onchange={event => toCarId = event.currentTarget.value} disabled={disabled || pending}>
					{#each targets as target (target.id)}<option value={target.id}>{target.name} · {target.freeBoxes} free boxes</option>{/each}
				</select>
			</label>
			<p class="text-muted">The server checks reserved capacity and cold-chain rules. Delivery and spoil deadlines never reset.</p>
			{#if selectedOrder?.kind === 'COLD'}<p class="text-muted">Cold cargo: use an empty vehicle with no other assignments. Spoils after t{selectedOrder.spoilTick}.</p>{/if}
			{#if error}<p class="text-[var(--db-danger)]" role="alert">{error}</p>{/if}
			<Button variant="secondary" disabled={disabled || pending} onclick={transfer}>{pending ? 'Transferring…' : 'Transfer cargo'}</Button>
		{:else}
			<p class="text-muted">To transfer picked-up cargo, park a second vehicle at the same depot.</p>
		{/if}
	</div>
{/if}
