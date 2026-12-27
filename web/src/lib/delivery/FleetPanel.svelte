<script lang="ts">
	import type { CarState, CarView, ModQuote, Snapshot } from '$lib/delivery/api';
	import { batteryTone } from '$lib/delivery/glyphs';
	import Panel from '$lib/delivery/Panel.svelte';
	import TransferCargo from './TransferCargo.svelte';

	interface Props {
		cars: CarView[];
		economy?: Snapshot['economy'];
		selectedCarId: string | null;
		assignedCarIds: ReadonlySet<string>;
		onSelect?: (id: string) => void;
		onTow?: (id: string) => void;
		/** Sells a car, banking its resale value. Omit for spectators. */
		onSell?: (id: string) => void;
		autoRunLicensed?: boolean;
		disabled?: boolean;
		onAutoRun?: (id: string, enabled: boolean) => void;
		onAutoRunAll?: (enabled: boolean) => void;
		depots?: Snapshot['city']['depots'];
		onTransfer?: (orderId: string, toCarId: string) => Promise<void>;
		buyable?: {
			cls: string;
			price: number;
			affordable: boolean;
			unlocked: boolean;
			capacity: number;
			maxBattery: number;
		}[];
		onBuy?: (cls: string) => void;
		/** Modification catalogue; empty until the mechanic unlocks. */
		mods?: Snapshot['vehicleModOffers'];
		/** Authoritative quote, so the panel never re-implements a fit rule. */
		onModQuote?: (carId: string, mod: string) => Promise<ModQuote>;
		onFitMod?: (carId: string, mod: string) => void;
		onRemoveMod?: (carId: string, mod: string) => void;
		/** Lease catalogue; empty until fleet_financing unlocks. */
		leaseOffers?: Snapshot['leaseOffers'];
		gigTerms?: Snapshot['gigTerms'];
		onLease?: (cls: string) => void;
		onEndLease?: (carId: string) => void;
		onSetGigDriver?: (carId: string, enabled: boolean) => void;
	}

	let {
		cars,
		economy = null,
		selectedCarId,
		assignedCarIds,
		onSelect,
		onTow,
		onSell,
		autoRunLicensed = false,
		disabled = false,
		onAutoRun,
		onAutoRunAll,
		depots = [],
		onTransfer,
		buyable = [],
		onBuy,
		mods = [],
		onModQuote,
		onFitMod,
		onRemoveMod,
		leaseOffers = [],
		gigTerms = null,
		onLease,
		onEndLease,
		onSetGigDriver
	}: Props = $props();

	const heading = $derived(
		`${cars.length} vehicle${cars.length === 1 ? '' : 's'}` +
			(economy ? ` · Est. $${economy.monthlyCostEstimate}/month` : '')
	);

	// Selling is irreversible and pays back less than the purchase price, so the
	// first click asks for confirmation in place rather than acting immediately.
	let confirmingSale = $state<string | null>(null);

	// The workshop is opt-in per car: the fit controls clutter every row, and a
	// mod is a rare decision compared with driving.
	let workshop = $state<string | null>(null);
	// Quotes are fetched per (car, mod) and kept so the price a player clicks is
	// the price the server quoted. Cleared when the car changes mods.
	let quotes = $state<Record<string, ModQuote>>({});
	let quoteError = $state<string | null>(null);

	function quoteKey(carId: string, mod: string): string {
		return carId + '|' + mod;
	}

	async function loadQuote(carId: string, mod: string) {
		if (!onModQuote) return;
		quoteError = null;
		try {
			const quote = await onModQuote(carId, mod);
			quotes[quoteKey(carId, mod)] = quote;
		} catch (error) {
			quoteError = error instanceof Error ? error.message : 'quote failed';
		}
	}

	function modName(id: string): string {
		return mods.find((m) => m.mod === id)?.name ?? id;
	}

	/**
	 * A fitted mod's removal price comes from the catalogue row. It is the same
	 * number the server charges, because the server derived the catalogue from
	 * the same config; the click still goes through the mutation, which is what
	 * actually pays it.
	 */
	function modPrice(id: string, field: 'removalPrice'): number {
		return mods.find((m) => m.mod === id)?.[field] ?? 0;
	}

	// Typed by the generated union: a new car state on the server breaks the
	// build here rather than silently rendering with no colour.
	const stateTone: Record<CarState, string> = {
		IDLE: 'text-muted',
		CARRYING: 'text-[var(--color-customer)]',
		CHARGING: 'text-[var(--color-charger)]',
		STRANDED: 'text-[var(--color-danger)]'
	};
</script>

<Panel
	title="Fleet"
	summary={heading}
	summaryClass={economy && economy.monthlyCostEstimate > 0 ? 'text-[var(--color-warn)]' : ''}
>
	{#if autoRunLicensed}<label class="flex min-h-11 items-center gap-2 px-3 text-sm"><input type="checkbox" checked={cars.length > 0 && cars.every(car => car.autoRun)} disabled={disabled || !onAutoRunAll} onchange={(event) => onAutoRunAll?.(event.currentTarget.checked)} />Auto-run all vehicles</label>{/if}
	{#if economy}
		<div class="space-y-1 border-b border-edge px-3 py-2 text-xs text-muted">
			<p>Estimated operations: ${economy.dailyCostEstimate}/day · ${economy.monthlyCostEstimate}/month</p>
			<p>
				{#if economy.monthlyCostEstimate > 0}
					Cash runway: {economy.runwayMonths.toFixed(1)} months
				{:else}
					No operating costs estimated
				{/if}
				· Billing boundary t{economy.nextBillingTick}
			</p>
			<p class="text-faint">Current fleet and pressure; excludes future income and purchases.</p>
		</div>
	{/if}
	<ul class="divide-y divide-edge">
		{#each cars as car, i (car.id)}
			<li>
				<button
					type="button"
					class="flex w-full flex-col gap-1 px-3 py-2 text-left transition-colors hover:bg-surface-muted {car.id ===
					selectedCarId
						? 'bg-surface-muted'
						: ''}"
					onclick={() => onSelect?.(car.id)}
					aria-pressed={car.id === selectedCarId}
				>
					<div class="flex items-baseline justify-between gap-2">
						<span class="flex items-baseline gap-2">
							<span class="relative inline-flex h-4 w-4 items-center justify-center rounded-[2px] bg-[#1e1b4b] text-[11px] font-bold text-white {car.cargo.length ? 'drop-shadow-[0_0_4px_#f59e0b]' : assignedCarIds.has(car.id) ? 'drop-shadow-[0_0_4px_#0284c7]' : ''}">
								{i + 1}
								{#if car.cargo.length || assignedCarIds.has(car.id)}<span class="absolute -top-0.5 -left-0.5 h-1.5 w-1.5 rounded-full ring-1 {car.cargo.length ? 'bg-amber-300 ring-amber-900' : 'bg-sky-300 ring-sky-900'}" aria-hidden="true"></span>{/if}
							</span>
							<span class="text-sm font-medium text-body">{car.name}</span>
							<span class="text-xs text-faint">{car.className}</span>
						</span>
						<span class="text-xs font-medium {stateTone[car.state] ?? ''}">{car.state}</span>
					</div>

					<div class="flex items-center gap-2">
						<div class="h-1.5 flex-1 overflow-hidden rounded-full bg-track">
							<div
								class="h-full rounded-full bg-current {batteryTone(car.batteryPct)}"
								style="width: {car.batteryPct}%"
							></div>
						</div>
						<span class="text-xs {batteryTone(car.batteryPct)}"
							>{car.battery}/{car.maxBattery}</span
						>
					</div>

					<div class="flex items-center justify-between text-xs text-faint">
						<span>
							at ({car.x},{car.y})
							{#if car.tows > 0}
								<span title="Tow history raises the rest period after the next recall">· towed {car.tows}×</span>
							{/if}
							{#if car.chargeDue > 0}
								<span class="text-[var(--color-warn)]">· ${car.chargeDue} due</span>
							{/if}
						</span>
						<span>
							{#if car.load > 0}
								carrying {car.load}/{car.capacity} boxes
							{:else}
								{assignedCarIds.has(car.id) ? 'assigned · ' : ''}empty · {car.capacity} box{car.capacity === 1 ? '' : 'es'}
							{/if}
						</span>
					</div>

					{#if car.towCooldownTicks > 0}
						<div class="text-xs text-[var(--color-warn)]">
							Resting at the depot after a tow · {car.towCooldownTicks} tick{car.towCooldownTicks === 1 ? '' : 's'} to go
							<span class="text-faint">— the car may not move, but it can still charge</span>
						</div>
					{/if}

					{#if car.lastReject}
						<div class="text-xs text-[var(--color-warn)]">
							last move rejected: {car.lastReject}
							{#if car.lastReject === 'OCCUPIED'}
								<span class="text-faint">— another car holds that tile; it may move next tick</span>
							{:else if car.lastReject === 'CLOSED'}
								<span class="text-faint">— street works; wait it out</span>
							{:else if car.lastReject === 'BLOCKED'}
								<span class="text-faint">— water, building or unexplored; drive around</span>
							{:else if car.lastReject === 'RESTRICTED'}
								<span class="text-faint">— this vehicle cannot enter that lane, terrain or district during peak hours; choose another route or vehicle</span>
							{:else if car.lastReject === 'NO_BATTERY'}
								<span class="text-faint">— charge up</span>
							{:else if car.lastReject === 'TOWED'}
								<span class="text-faint">— resting at the depot after a tow; the queued move waits</span>
							{/if}
						</div>
					{/if}
				</button>
				{#if autoRunLicensed}<label class="flex min-h-11 items-center gap-2 px-3 text-sm"><input type="checkbox" checked={car.autoRun} disabled={disabled || !onAutoRun} onchange={(event) => onAutoRun?.(car.id, event.currentTarget.checked)} />Auto-run {car.name}</label>{/if}
				{#if onTransfer}<TransferCargo {car} {cars} {depots} {disabled} {onTransfer} />{/if}

				{#if car.gigNoShow}
					<div class="px-3 pb-1 text-xs text-[var(--color-warn)]">
						Gig driver did not turn up today; the car stays parked until the next day.
					</div>
				{/if}
				{#if car.lease || (gigTerms && onSetGigDriver)}
					<div class="flex flex-wrap items-center gap-2 px-3 pb-2 text-xs">
						{#if car.lease}
							<span class="text-muted">
								Leased · ${car.lease?.monthly}/month ·
								{#if car.lease && car.lease.endTick > 0}term ends t{car.lease.endTick}{/if}
							</span>
							{#if onEndLease}
								<button
									type="button"
									class="min-h-11 rounded border border-edge px-2 text-muted hover:bg-surface-muted"
									disabled={disabled}
									onclick={() => onEndLease(car.id)}
								>
									End lease · exit ${car.lease?.exitFee}
								</button>
							{/if}
						{:else if gigTerms && onSetGigDriver}
							<label class="flex min-h-11 items-center gap-2">
								<input
									type="checkbox"
									checked={car.gig}
									disabled={disabled}
									onchange={(event) => onSetGigDriver(car.id, event.currentTarget.checked)}
								/>
								Gig driver · {gigTerms.paySharePct}% per delivery, no wage
							</label>
						{/if}
					</div>
				{/if}

				{#if mods.length > 0 && (onFitMod || onRemoveMod)}
					<div class="px-3 pb-2">
						<button
							type="button"
							class="min-h-9 w-full rounded border border-edge px-2 py-1 text-xs text-muted hover:bg-surface-muted"
							aria-expanded={workshop === car.id}
							onclick={() => (workshop = workshop === car.id ? null : car.id)}
						>
							{car.mods.length ? `Mods (${car.mods.length})` : 'Fit a mod'}
						</button>
						{#if workshop === car.id}
							<div class="mt-1 rounded border border-edge p-2" data-testid="workshop">
								{#if car.mods.length > 0}
									<ul class="mb-2 flex flex-col gap-1">
										{#each car.mods as id (id)}
											<li class="flex items-center justify-between gap-2">
												<span class="text-xs text-body">{modName(id)}</span>
												{#if onRemoveMod}
													<button
														type="button"
														class="min-h-9 rounded border border-edge px-2 text-xs text-muted hover:bg-surface-muted"
														disabled={disabled}
														onclick={() => {
															quotes = {};
															onRemoveMod(car.id, id);
														}}
													>
														Remove · ${modPrice(id, 'removalPrice')}
													</button>
												{/if}
											</li>
										{/each}
									</ul>
								{/if}
								<ul class="flex flex-col gap-1.5">
									{#each mods.filter((m) => !car.mods.includes(m.mod) && (m.classes.length === 0 || m.classes.includes(car.className))) as m (m.mod)}
										{@const key = quoteKey(car.id, m.mod)}
										{@const quote = quotes[key]}
										<li class="border-t border-edge pt-1">
											<div class="flex items-start justify-between gap-2">
												<span class="min-w-0">
													<span class="text-xs text-body">{m.name}</span>
													<span class="block text-[11px] text-faint">{m.description}</span>
													<span class="block text-[11px] text-muted">{m.effects.join(' · ')}</span>
												</span>
												<button
													type="button"
													class="min-h-11 shrink-0 rounded border border-[var(--color-money)]/50 px-2 text-xs text-[var(--color-money)] hover:bg-[var(--color-money)]/10"
													disabled={disabled}
													onclick={() => {
														quotes = {};
														onFitMod?.(car.id, m.mod);
													}}
												>
													${m.price}
												</button>
											</div>
											<button
												type="button"
												class="mt-0.5 min-h-11 rounded border border-edge px-2 text-[11px] text-muted hover:bg-surface-muted"
												onclick={() => loadQuote(car.id, m.mod)}
											>
												Check fit
											</button>
											{#if quote}
												<p class="text-[11px] {quote.valid ? 'text-[var(--color-money)]' : 'text-[var(--color-warn)]'}">
													{#if quote.valid}
														Fits · hold {quote.capacity} · {quote.maxBattery}⚡ · {quote.stepCost}⚡/step · resale ${quote.resaleAfter}
													{:else}
														{quote.reason}
													{/if}
												</p>
											{/if}
										</li>
									{/each}
								</ul>
								{#if quoteError}<p class="mt-1 text-[11px] text-[var(--color-warn)]">{quoteError}</p>{/if}
							</div>
						{/if}
					</div>
				{/if}

				{#if car.state === 'STRANDED' && onTow}
					<div class="px-3 pb-2">
						<button
							type="button"
							class="min-h-11 w-full rounded border border-[var(--color-danger)]/50 px-2 py-1 text-xs text-[var(--color-danger)] hover:bg-[var(--color-danger)]/10"
							onclick={() => onTow(car.id)}
						>
							Tow to depot
						</button>
					</div>
				{/if}

				{#if onSell && cars.length > 1 && car.cargo.length === 0 && !assignedCarIds.has(car.id)}
					<div class="px-3 pb-2">
						{#if confirmingSale === car.id}
							<div class="flex items-center justify-between gap-2 rounded border border-[var(--color-money)]/40 bg-[var(--color-money)]/5 px-2 py-1">
								<span class="text-xs text-body">
									Sell {car.name} for ${car.resaleValue}?
									<span class="block text-[11px] text-faint">Current sale quote; sale is final</span>
								</span>
								<span class="flex shrink-0 gap-1">
									<button
										type="button"
										class="min-h-9 rounded border border-[var(--color-money)]/50 px-2 text-xs text-[var(--color-money)] hover:bg-[var(--color-money)]/10"
										onclick={() => {
											confirmingSale = null;
											onSell(car.id);
										}}
									>
										Sell
									</button>
									<button
										type="button"
										class="min-h-9 rounded border border-edge px-2 text-xs text-muted hover:bg-surface-muted"
										onclick={() => (confirmingSale = null)}
									>
										Cancel
									</button>
								</span>
							</div>
						{:else}
							<button
								type="button"
								class="min-h-9 w-full rounded border border-edge px-2 py-1 text-xs text-muted hover:bg-surface-muted"
								onclick={() => (confirmingSale = car.id)}
							>
								Sell · +${car.resaleValue}
							</button>
						{/if}
					</div>
				{/if}
			</li>
		{/each}
	</ul>

	{#if onBuy && buyable.length > 0}
		<div class="border-t border-edge p-3">
			<h3 class="mb-2 text-[11px] font-semibold tracking-wide text-muted uppercase">Buy a car</h3>
			<ul class="flex flex-col gap-1.5">
				{#each buyable as b (b.cls)}
					{@const reason = b.affordable ? '' : b.unlocked ? `Costs $${b.price} — not enough money yet` : `${b.cls} is not unlocked yet`}
					<li>
						<div class="flex items-center justify-between gap-2">
							<span class="text-xs">
								<span class="text-body">{b.cls}</span>
								<span class="ml-1 text-faint">
									{b.capacity} slot{b.capacity === 1 ? '' : 's'} · {b.maxBattery}⚡
								</span>
							</span>
							<button
								type="button"
								class="min-h-11 min-w-11 rounded border px-2 py-1 text-xs transition-colors {b.affordable
									? 'border-[var(--color-money)]/50 text-[var(--color-money)] hover:bg-[var(--color-money)]/10'
									: 'cursor-not-allowed border-edge text-faint'}"
								disabled={!b.affordable}
								aria-describedby={reason ? `buy-reason-${b.cls}` : undefined}
								onclick={() => onBuy(b.cls)}
							>
								${b.price}
							</button>
						</div>
						{#if onLease}
							{@const lease = leaseOffers.find((o) => o.className === b.cls)}
							{#if lease}
								<div class="mt-0.5 flex items-baseline justify-between gap-2">
									<span class="text-[11px] text-faint">
										or lease: ${lease.deposit} down, ${lease.monthly}/month, {lease.termMonths}-month term
									</span>
									<button
										type="button"
										class="min-h-11 shrink-0 rounded border px-2 py-1 text-xs transition-colors {lease.affordable
											? 'border-[var(--db-accent)]/50 text-[var(--db-accent)] hover:bg-[var(--db-accent)]/10'
											: 'cursor-not-allowed border-edge text-faint'}"
										disabled={!lease.affordable || !lease.unlocked}
										onclick={() => onLease(b.cls)}
									>
										Lease ${lease.deposit}
									</button>
								</div>
							{/if}
						{/if}
						{#if reason}
							<p id="buy-reason-{b.cls}" class="mt-0.5 text-xs text-muted">{reason}</p>
						{/if}
					</li>
				{/each}
			</ul>
		</div>
	{/if}
</Panel>
