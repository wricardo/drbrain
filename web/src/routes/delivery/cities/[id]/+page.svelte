<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError, type CityView } from '$lib/delivery/api';
	import { canEditCity, canPlayCity, requiresAdminKey, statusLabel } from '$lib/delivery/cities';
	import {
		distinctGlyphs,
		formatPos,
		formatPrice,
		describeTierEffect,
		demandCurveRows,
		flattenSetting,
		itemName,
		otherSections,
		parseCityDetail,
		sectionLabel,
		siteNames,
		type CityDetailConfig
	} from '$lib/delivery/cityDetail';
	import { glyphStyle } from '$lib/delivery/glyphs';
	import { pageTitle } from '$lib/delivery/brand';
	import Button from '@drbrain/ui/components/Button.svelte';
	import EmptyState from '@drbrain/ui/components/EmptyState.svelte';
	import Skeleton from '@drbrain/ui/components/Skeleton.svelte';

	const id = $derived(page.params.id ?? '');

	let city = $state<CityView | null>(null);
	let config = $state<CityDetailConfig | null>(null);
	/** The server returned a config document the page could not read. */
	let configUnreadable = $state(false);
	let loading = $state(true);
	let error = $state<string | null>(null);
	let opening = $state(false);
	let loadSeq = 0;

	const sites = $derived(config ? siteNames(config) : new Map<string, string>());
	const glyphs = $derived(city ? distinctGlyphs(city.rows) : []);
	const classes = $derived(Object.entries(config?.car_classes ?? {}));
	const districts = $derived(Object.entries(config?.districts ?? {}));
	const items = $derived(Object.entries(config?.items ?? {}));
	const more = $derived(config ? otherSections(config) : []);

	function describe(e: unknown): string {
		return e instanceof ApiError ? `${e.message} (${e.code})` : String(e);
	}

	async function load(cityId: string) {
		const seq = ++loadSeq;
		loading = true;
		error = null;
		city = null;
		config = null;
		configUnreadable = false;
		try {
			const view = await api.city(cityId);
			if (seq !== loadSeq) return;
			if (!view) return;
			city = view;
			const raw = await api.cityConfig(view.id).catch(() => null);
			if (seq !== loadSeq) return;
			if (raw !== null) {
				config = parseCityDetail(raw);
				configUnreadable = config === null;
			}
		} catch (e) {
			if (seq === loadSeq) error = describe(e);
		} finally {
			if (seq === loadSeq) loading = false;
		}
	}

	async function play() {
		if (!city || opening || !canPlayCity(city)) return;
		opening = true;
		error = null;
		try {
			const session = await api.createSession(undefined, undefined, city.id);
			await goto(`/delivery?city=${encodeURIComponent(session.id)}`);
		} catch (e) {
			error = describe(e);
		} finally {
			opening = false;
		}
	}

	$effect(() => {
		void load(id);
	});

	function classFlags(cls: Record<string, unknown>): string {
		const flags: string[] = [];
		if (cls.requires_grant) flags.push('needs grant');
		if (cls.lane_access) flags.push('bike lanes');
		if (cls.ignores_closures) flags.push('ignores closures');
		const terrain = cls.restricted_terrain;
		if (Array.isArray(terrain) && terrain.length) flags.push(`no ${terrain.join(', ')}`);
		const banned = cls.peak_banned_districts;
		if (Array.isArray(banned) && banned.length) flags.push(`peak ban: ${banned.join(', ')}`);
		return flags.join(' · ') || '—';
	}

	function requirement(t: NonNullable<CityDetailConfig['tiers']>[number]): string {
		const r = t.requires ?? {};
		const parts: string[] = [];
		if (r.min_deliveries) parts.push(`${r.min_deliveries} deliveries`);
		if (r.min_reputation) parts.push(`reputation ${r.min_reputation}`);
		if (r.min_tick) parts.push(`tick ${r.min_tick}`);
		return parts.join(' · ') || 'Start';
	}
</script>

<svelte:head>
	<title>{pageTitle(city?.name ?? 'City')}</title>
</svelte:head>

{#snippet settingRows(list: { path: string; value: string }[])}
	<div class="overflow-x-auto">
		<table class="w-full text-left text-sm">
			<tbody>
				{#each list as row (row.path)}
					<tr class="border-t border-edge first:border-t-0">
						<th scope="row" class="py-1 pr-4 align-top font-mono text-xs font-normal text-muted">{row.path}</th>
						<td class="py-1 break-words">{row.value}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/snippet}

<div class="db-container py-8">
	<p class="mb-4 text-sm"><a class="db-text-link" href="/delivery/cities">← All cities</a></p>

	{#if error}
		<p class="mb-4 rounded-lg border border-[var(--db-danger)]/40 bg-[var(--db-danger)]/10 px-4 py-3 text-sm text-[var(--db-danger)]" role="alert">
			{error}
		</p>
	{/if}

	{#if loading}
		<div class="grid gap-3">
			<Skeleton label="Loading city…" />
			<Skeleton label="Loading city…" />
		</div>
	{:else if !city}
		{#if !error}
			<EmptyState title="City not found" description="It may not exist, or it is another player’s draft.">
				<Button href="/delivery/cities" variant="secondary">Browse cities</Button>
			</EmptyState>
		{:else}
			<EmptyState title="Could not load this city" description="Try loading it again.">
				<Button variant="secondary" onclick={() => load(id)}>Retry</Button>
			</EmptyState>
		{/if}
	{:else}
		<header class="mb-6 flex flex-wrap items-end justify-between gap-4">
			<div class="min-w-0">
				<p class="db-kicker">Delivery city</p>
				<div class="flex flex-wrap items-center gap-2">
					<h1 class="text-3xl font-bold tracking-tight">{city.name}</h1>
					<span
						class="rounded border px-2 py-0.5 text-[11px] font-semibold {city.status === 'PUBLISHED'
							? 'border-[var(--db-success)] text-[var(--db-success)]'
							: 'border-edge-strong text-muted'}"
					>
						{statusLabel(city.status)}
					</span>
					{#if city.ownedByMe}
						<span class="rounded bg-[var(--db-accent)]/15 px-1.5 py-0.5 text-[11px] font-semibold text-[var(--db-accent)]">Your city</span>
					{:else if city.builtin}
						<span class="rounded border border-edge-strong px-2 py-0.5 text-[11px] font-semibold text-muted">Built in</span>
					{/if}
				</div>
				<p class="mt-1 font-mono text-xs text-faint">{city.id}</p>
			</div>
			<div class="flex flex-wrap items-center gap-2">
				<Button disabled={opening || !canPlayCity(city)} onclick={play}>{opening ? 'Opening…' : 'Play this city'}</Button>
				{#if canEditCity(city)}
					<Button href={`/delivery/editor?id=${encodeURIComponent(city.id)}`} variant="quiet">
						{requiresAdminKey(city) ? 'Admin edit' : 'Edit'}
					</Button>
				{/if}
			</div>
		</header>

		<section class="db-panel mb-6 p-4" aria-labelledby="overview">
			<h2 id="overview" class="mb-3 text-lg font-bold tracking-tight">Overview</h2>
			<dl class="grid grid-cols-2 gap-x-6 gap-y-3 text-sm sm:grid-cols-3 lg:grid-cols-4">
				<div><dt class="text-xs text-muted">Size</dt><dd class="font-semibold">{city.width} × {city.height} tiles</dd></div>
				<div><dt class="text-xs text-muted">Kitchens</dt><dd class="font-semibold">{city.kitchens.length}</dd></div>
				<div><dt class="text-xs text-muted">Customers</dt><dd class="font-semibold">{config?.customers?.length ?? '—'}</dd></div>
				<div><dt class="text-xs text-muted">Depots</dt><dd class="font-semibold">{city.depots.length}</dd></div>
				<div><dt class="text-xs text-muted">Chargers</dt><dd class="font-semibold">{city.chargers.length}</dd></div>
				<div><dt class="text-xs text-muted">Depot charge rate</dt><dd class="font-semibold">{city.charging.depotRate}/tick · {formatPrice(city.charging.depotPricePerTick)}</dd></div>
				<div><dt class="text-xs text-muted">Charger rate</dt><dd class="font-semibold">{city.charging.chargerRate}/tick · {formatPrice(city.charging.chargerPricePerTick)}</dd></div>
				{#if config}
					<div><dt class="text-xs text-muted">Starting money</dt><dd class="font-semibold">{formatPrice(config.starting_money)}</dd></div>
					<div><dt class="text-xs text-muted">Items</dt><dd class="font-semibold">{items.length}</dd></div>
					<div><dt class="text-xs text-muted">Vehicle classes</dt><dd class="font-semibold">{classes.length}</dd></div>
					<div><dt class="text-xs text-muted">Districts</dt><dd class="font-semibold">{districts.length}</dd></div>
					<div><dt class="text-xs text-muted">Tiers</dt><dd class="font-semibold">{config.tiers?.length ?? 0}</dd></div>
					<div><dt class="text-xs text-muted">Tick length</dt><dd class="font-semibold">{config.tick_ms ?? '—'} ms</dd></div>
					<div><dt class="text-xs text-muted">Ticks per month</dt><dd class="font-semibold">{config.ticks_per_month ?? '—'}</dd></div>
				{/if}
			</dl>
		</section>

		<section class="db-panel mb-6 p-4" aria-labelledby="map">
			<h2 id="map" class="mb-3 text-lg font-bold tracking-tight">Map</h2>
			<div class="max-h-[70vh] overflow-auto rounded-lg border border-edge">
				<div
					class="grid w-max"
					role="img"
					aria-label={`Map of ${city.name}, ${city.width} by ${city.height} tiles`}
					style={`grid-template-columns: repeat(${city.width}, 18px)`}
				>
					{#each city.rows as row, y (y)}
						{#each [...row] as ch, x (x)}
							{@const site = sites.get(`${x},${y}`)}
							<span
								class="flex h-[18px] w-[18px] items-center justify-center text-[10px] font-bold {glyphStyle(ch).cls}"
								title={site ? `${site} ${formatPos({ x, y })}` : undefined}
							>
								{#if 'KDCHh'.includes(ch)}{ch.toUpperCase()}{/if}
							</span>
						{/each}
					{/each}
				</div>
			</div>
			<ul class="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted">
				{#each glyphs as ch (ch)}
					<li class="flex items-center gap-1.5">
						<span class="inline-block h-3 w-3 rounded-sm border border-edge {glyphStyle(ch).cls}" aria-hidden="true"></span>
						{glyphStyle(ch).label}
					</li>
				{/each}
			</ul>
		</section>

		{#if configUnreadable}
			<p class="mb-6 text-sm text-muted">The detailed configuration for this city could not be read.</p>
		{:else if !config}
			<p class="mb-6 text-sm text-muted">The detailed configuration is unavailable. The map and facilities above come from the rendered city.</p>
		{/if}

		<section class="db-panel mb-6 p-4" aria-labelledby="kitchens">
			<h2 id="kitchens" class="mb-3 text-lg font-bold tracking-tight">Kitchens</h2>
			{#if config?.kitchens}
				<div class="overflow-x-auto">
					<table class="w-full text-left text-sm">
						<thead class="text-xs text-muted">
							<tr><th class="py-1 pr-4">Name</th><th class="pr-4">Position</th><th class="pr-4">Menu (prep ticks)</th><th>Slots</th></tr>
						</thead>
						<tbody>
							{#each config.kitchens as k (k.id)}
								<tr class="border-t border-edge align-top">
									<td class="py-1.5 pr-4 font-semibold">{k.name}<span class="block font-mono text-xs font-normal text-faint">{k.id}</span></td>
									<td class="pr-4">{formatPos(k.pos)}</td>
									<td class="pr-4">
										{(k.menu ?? []).map((m) => `${itemName(config?.items, m)}${k.prep_ticks?.[m] !== undefined ? ` (${k.prep_ticks[m]})` : ''}`).join(', ') || '—'}
									</td>
									<td class="pr-4">{k.slots ?? '—'}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{:else}
				<ul class="text-sm">
					{#each city.kitchens as k (k.id)}
						<li>{k.name} · {formatPos(k)} · {k.slots} slots</li>
					{/each}
				</ul>
			{/if}
		</section>

		<section class="db-panel mb-6 p-4" aria-labelledby="customers">
			<h2 id="customers" class="mb-3 text-lg font-bold tracking-tight">Customers</h2>
			{#if config?.customers}
				<div class="overflow-x-auto">
					<table class="w-full text-left text-sm">
						<thead class="text-xs text-muted">
							<tr><th class="py-1 pr-4">Name</th><th class="pr-4">Position</th><th class="pr-4">Wants</th><th class="pr-4">Order every (ticks)</th><th>Jitter</th></tr>
						</thead>
						<tbody>
							{#each config.customers as c (c.id)}
								<tr class="border-t border-edge align-top">
									<td class="py-1.5 pr-4 font-semibold">{c.name}<span class="block font-mono text-xs font-normal text-faint">{c.id}</span></td>
									<td class="pr-4">{formatPos(c.pos)}</td>
									<td class="pr-4">{(c.demands ?? []).map((d) => itemName(config?.items, d)).join(', ') || '—'}</td>
									<td class="pr-4">{c.order_interval_ticks ?? '—'}</td>
									<td>{c.jitter_ticks ?? '—'}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{:else}
				<p class="text-sm text-muted">Customers appear as houses on the map; their demands need the detailed configuration.</p>
			{/if}
		</section>

		<div class="mb-6 grid gap-6 lg:grid-cols-2">
			<section class="db-panel p-4" aria-labelledby="depots">
				<h2 id="depots" class="mb-3 text-lg font-bold tracking-tight">Depots</h2>
				{#if city.depots.length === 0}
					<p class="text-sm text-muted">No depots.</p>
				{:else}
					<ul class="text-sm">
						{#each city.depots as d (d.id)}
							{@const slots = config?.depots?.find((x) => x.id === d.id)?.charge_slots}
							<li class="border-t border-edge py-1.5 first:border-t-0">
								<span class="font-semibold">{d.name}</span> · {formatPos(d)}{slots !== undefined ? ` · ${slots} charge slots` : ''}
							</li>
						{/each}
					</ul>
				{/if}
			</section>
			<section class="db-panel p-4" aria-labelledby="chargers">
				<h2 id="chargers" class="mb-3 text-lg font-bold tracking-tight">Chargers</h2>
				{#if city.chargers.length === 0}
					<p class="text-sm text-muted">No standalone chargers at the start.</p>
				{:else}
					<ul class="text-sm">
						{#each city.chargers as c (c.id)}
							{@const cfg = config?.chargers?.find((x) => x.id === c.id)}
							<li class="border-t border-edge py-1.5 first:border-t-0">
								<span class="font-semibold">{c.name}</span> · {formatPos(c)}{cfg?.capacity !== undefined ? ` · capacity ${cfg.capacity}` : ''}{cfg?.rate ? ` · ${cfg.rate}/tick` : ''}{cfg?.price_per_tick != null ? ` · ${formatPrice(cfg.price_per_tick)}/tick` : ''}
							</li>
						{/each}
					</ul>
				{/if}
			</section>
		</div>

		{#if config}
			{#if config.initial_cars?.length}
				<section class="db-panel mb-6 p-4" aria-labelledby="start-fleet">
					<h2 id="start-fleet" class="mb-3 text-lg font-bold tracking-tight">Starting fleet</h2>
					<ul class="text-sm">
						{#each config.initial_cars as car, i (i)}
							<li class="border-t border-edge py-1.5 first:border-t-0">
								<span class="font-semibold">{car.name}</span> · {car.class} · starts at {formatPos(car.pos)}
							</li>
						{/each}
					</ul>
				</section>
			{/if}

			{#if classes.length}
				<section class="db-panel mb-6 p-4" aria-labelledby="classes">
					<h2 id="classes" class="mb-3 text-lg font-bold tracking-tight">Vehicle classes</h2>
					<div class="overflow-x-auto">
						<table class="w-full text-left text-sm">
							<thead class="text-xs text-muted">
								<tr>
									<th class="py-1 pr-4">Class</th><th class="pr-4">Price</th><th class="pr-4">Capacity</th><th class="pr-4">Battery</th>
									<th class="pr-4">Step cost</th><th class="pr-4">Wage/day</th><th class="pr-4">Upkeep/day</th><th class="pr-4">Lifespan (steps)</th><th>Notes</th>
								</tr>
							</thead>
							<tbody>
								{#each classes as [name, cls] (name)}
									<tr class="border-t border-edge align-top">
										<td class="py-1.5 pr-4 font-semibold">{name}</td>
										<td class="pr-4">{formatPrice(cls.price)}</td>
										<td class="pr-4">{cls.capacity ?? '—'}</td>
										<td class="pr-4">{cls.max_battery ?? '—'}</td>
										<td class="pr-4">{cls.step_cost ?? '—'}</td>
										<td class="pr-4">{formatPrice(cls.wage_per_day ?? 0)}</td>
										<td class="pr-4">{formatPrice(cls.maintenance_per_day ?? 0)}</td>
										<td class="pr-4">{cls.aging_steps ?? '—'}</td>
										<td class="text-xs text-muted">{classFlags(cls)}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				</section>
			{/if}

			{#if items.length}
				<section class="db-panel mb-6 p-4" aria-labelledby="items">
					<h2 id="items" class="mb-3 text-lg font-bold tracking-tight">Items</h2>
					<ul class="flex flex-wrap gap-2 text-sm">
						{#each items as [key, label] (key)}
							<li class="rounded border border-edge px-2 py-0.5">{label} <span class="font-mono text-xs text-faint">{key}</span></li>
						{/each}
					</ul>
				</section>
			{/if}

			{#if districts.length}
				<section class="db-panel mb-6 p-4" aria-labelledby="districts">
					<h2 id="districts" class="mb-3 text-lg font-bold tracking-tight">Districts</h2>
					<ul class="grid gap-3 text-sm sm:grid-cols-2">
						{#each districts as [name, d] (name)}
							<li class="rounded-lg border border-edge p-3">
								<p class="font-semibold">{sectionLabel(name)}{d.hidden ? ' · hidden until unlocked' : ' · open from the start'}</p>
								{#if d.description}<p class="mt-1 text-muted">{d.description}</p>{/if}
								{#if d.rects?.length}
									<p class="mt-1 font-mono text-xs text-faint">
										{d.rects.map((r) => `[${r.join(', ')}]`).join(' ')}
									</p>
								{/if}
							</li>
						{/each}
					</ul>
				</section>
			{/if}

			{#if config.orders || config.order_kinds}
				<section class="db-panel mb-6 p-4" aria-labelledby="orders">
					<h2 id="orders" class="mb-3 text-lg font-bold tracking-tight">Orders</h2>
					{#if config.order_kinds}
						<div class="mb-4 overflow-x-auto">
							<table class="w-full text-left text-sm">
								<thead class="text-xs text-muted">
									<tr>
										<th class="py-1 pr-4">Kind</th><th class="pr-4">Mechanic</th><th class="pr-4">Size</th><th class="pr-4">Pay ×</th>
										<th class="pr-4">Deadline ×</th><th>Spawn weight (at pressure p)</th>
									</tr>
								</thead>
								<tbody>
									{#each Object.entries(config.order_kinds) as [kind, k] (kind)}
										{@const w = k.weight}
										<tr class="border-t border-edge align-top">
											<td class="py-1.5 pr-4 font-semibold">{sectionLabel(kind)}</td>
											<td class="pr-4">{k.mechanic ? sectionLabel(k.mechanic) : '—'}</td>
											<td class="pr-4">{k.min_size ?? '—'}–{k.max_size ?? '—'}</td>
											<td class="pr-4">{k.pay_mult ?? '—'}</td>
											<td class="pr-4">{k.deadline_mult ?? '—'}</td>
											<td>
												{#if w}{w.base} {(w.per_p ?? 0) < 0 ? '−' : '+'} {Math.abs(w.per_p ?? 0)}·p, clamped {w.min}–{w.max}{:else}—{/if}
											</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					{/if}
					{#if config.orders}
						{@render settingRows(flattenSetting(config.orders))}
					{/if}
				</section>
			{/if}

			{#if config.calendar}
				<section class="db-panel mb-6 p-4" aria-labelledby="calendar">
					<h2 id="calendar" class="mb-1 text-lg font-bold tracking-tight">Daily demand</h2>
					<p class="mb-3 text-sm text-muted">
						A day lasts {config.calendar.day_ticks ?? '—'} ticks. Demand at or above ×{config.calendar.peak_threshold ?? '—'} counts as a peak.
					</p>
					<div class="overflow-x-auto">
						<table class="w-full text-left text-sm">
							<thead class="text-xs text-muted">
								<tr><th class="py-1 pr-4">Time of day</th><th class="pr-4">Tick</th><th>Demand</th></tr>
							</thead>
							<tbody>
								{#each demandCurveRows(config.calendar) as row (row.at)}
									<tr class="border-t border-edge">
										<td class="py-1.5 pr-4">{row.at}</td>
										<td class="pr-4">{row.tick ?? '—'}</td>
										<td class={row.peak ? 'font-semibold' : ''}>×{row.multiplier}{row.peak ? ' · peak' : ''}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				</section>
			{/if}

			{#if config.tiers?.length}
				<section class="db-panel mb-6 p-4" aria-labelledby="tiers">
					<h2 id="tiers" class="mb-3 text-lg font-bold tracking-tight">Growth tiers</h2>
					<ol class="text-sm">
						{#each config.tiers as t, i (t.id)}
							<li class="border-t border-edge py-2 first:border-t-0">
								<p class="font-semibold">{i + 1}. {t.title ?? t.id} <span class="text-xs font-normal text-muted">· {requirement(t)}</span></p>
								{#if t.description}<p class="mt-0.5 text-muted">{t.description}</p>{/if}
								{#if t.effects?.length}
									<ul class="mt-1 list-disc pl-5 text-xs">
										{#each t.effects as effect, n (n)}
											<li>{describeTierEffect(effect)}</li>
										{/each}
									</ul>
								{/if}
								{#if t.unlocks?.length}<p class="mt-0.5 text-xs text-muted">Unlocks: {t.unlocks.join(', ')}</p>{/if}
							</li>
						{/each}
					</ol>
				</section>
			{/if}

			{#if more.length}
				<section class="db-panel mb-6 p-4" aria-labelledby="more">
					<h2 id="more" class="mb-3 text-lg font-bold tracking-tight">More settings</h2>
					<div class="grid gap-2">
						{#each more as s (s.key)}
							<details class="rounded-lg border border-edge px-3 py-2">
								<summary class="cursor-pointer text-sm font-semibold">{s.label}</summary>
								{@render settingRows(flattenSetting(s.value))}
							</details>
						{/each}
					</div>
				</section>
			{/if}
		{/if}
	{/if}
</div>
