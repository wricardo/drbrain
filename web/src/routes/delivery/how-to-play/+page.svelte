<script lang="ts">
	import { onMount } from 'svelte';
	import { api, ApiError, type CityInfo } from '$lib/delivery/api';
	import { pageTitle } from '$lib/delivery/brand';
	import {
		districtPayShare,
		expiryFine,
		formatDuration,
		parseRules,
		quotedReward,
		ticksToSeconds,
		type CityRules,
		type CurveRule
	} from '$lib/delivery/rules';
	import Button from '@drbrain/ui/components/Button.svelte';
	import Hero from '@drbrain/ui/components/Hero.svelte';
	import Skeleton from '@drbrain/ui/components/Skeleton.svelte';

	const toc: [string, string][] = [
		['overview', 'In one minute'],
		['first-run', 'First five minutes'],
		['actions', 'What you can do'],
		['clock', 'The clock'],
		['map', 'The map'],
		['orders', 'Orders'],
		['cars', 'Cars and battery'],
		['money', 'Money'],
		['reputation', 'Reputation'],
		['growth', 'Tiers and growth'],
		['fleet', 'Growing the fleet'],
		['runs', 'Modes and saving'],
		['automation', 'Economy and automation'],
		['tips', 'Tips'],
		['api', 'Play over the API']
	];

	/** A haul long enough to show the distance bonus without dominating the reward. */
	const EXAMPLE_TILES = 10;

	let cities = $state<CityInfo[]>([]);
	let cityId = $state('');
	let rules = $state<CityRules | null>(null);
	let loading = $state(true);
	let error = $state<string | null>(null);
	let requestSeq = 0;

	function message(e: unknown): string {
		return e instanceof ApiError ? e.message : e instanceof Error ? e.message : String(e);
	}

	async function loadRules(id: string) {
		const seq = ++requestSeq;
		loading = true;
		error = null;
		try {
			const raw = await api.cityConfig(id);
			if (seq !== requestSeq) return;
			if (!raw) throw new Error(`city ${id} has no readable config`);
			rules = parseRules(raw);
		} catch (e) {
			if (seq !== requestSeq) return;
			rules = null;
			error = message(e);
		} finally {
			if (seq === requestSeq) loading = false;
		}
	}

	async function init() {
		loading = true;
		error = null;
		try {
			cities = await api.cities();
		} catch (e) {
			error = message(e);
			loading = false;
			return;
		}
		const pick = cities.find((c) => c.id === 'saopaulo') ?? cities[0];
		if (!pick) {
			error = 'No cities are available on this server.';
			loading = false;
			return;
		}
		cityId = pick.id;
		await loadRules(pick.id);
	}

	onMount(() => void init());

	const usd = (n: number) => `$${n.toLocaleString('en-US')}`;
	const pct = (n: number) => `${Math.round(n * 100)}%`;
	const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
	const curveText = (c: CurveRule) => `clamp(${c.base} + (${c.perP}) × P, ${c.min}, ${c.max})`;

	const first = $derived(rules?.items[0] ?? null);
	const biggest = $derived(rules ? Math.max(0, ...rules.cars.map((c) => c.capacity)) : 0);
	const sizes = $derived.by(() => {
		if (!rules) return [];
		const fromKinds = rules.orderSizes.map((s) => s.maxSize).filter((n) => n > 0);
		const unique = [...new Set(fromKinds)].sort((a, b) => a - b).slice(0, 4);
		return unique.length > 0 ? unique : [1, 10, 40];
	});

	const apiExample = $derived(`# 1. Start a city. Save the id and the ownerToken: only the token can drive it.
mutation {
  deliveryCreateSession(cityId: "${cityId || 'saopaulo'}") {
    ownerToken
    session { id tick paused openOrders { id itemName quantity ticksLeft reward } }
  }
}

# 2. Give an order to a car, then queue its route one step at a time.
mutation {
  deliveryAssignOrder(id: "SESSION_ID", orderId: "ord_1", carId: "car_1", ownerToken: "TOKEN") { tick }
  a: deliveryMoveCar(id: "SESSION_ID", carId: "car_1", direction: NORTH, ownerToken: "TOKEN") { id }
  b: deliveryMoveCar(id: "SESSION_ID", carId: "car_1", direction: NORTH, ownerToken: "TOKEN") { id }
}

# 3. Let the clock run for 10 ticks, then read the result.
mutation {
  deliveryWaitUntil(id: "SESSION_ID", ticks: 10, ownerToken: "TOKEN") {
    tick ledger { money reputation deliveries expiredOrders }
  }
}`);
</script>

<svelte:head>
	<title>{pageTitle('How to play')}</title>
	<meta
		name="description"
		content="How to play Delivery: assign orders, drive your cars, keep the city supplied and grow your fleet. Every rule and the money behind it."
	/>
</svelte:head>

{#snippet h2(id: string, title: string, lede?: string)}
	<header class="mb-4">
		<h2 {id} class="scroll-mt-24 text-2xl font-bold tracking-tight">{title}</h2>
		{#if lede}<p class="mt-1 max-w-2xl text-muted">{lede}</p>{/if}
	</header>
{/snippet}

{#snippet pending(what: string)}
	{#if loading}
		<Skeleton label="Loading the numbers…" height="6rem" />
	{:else if error}
		<p class="rounded-lg border border-[var(--db-line)] p-3 text-sm text-muted" role="status">
			The {what} could not be loaded ({error}). The rules above still apply.
			<button type="button" class="db-text-link" onclick={() => (cityId ? loadRules(cityId) : init())}>Retry</button>
		</p>
	{/if}
{/snippet}

<div class="db-container space-y-8 py-8">
	<Hero
		label="Delivery"
		title="How to"
		accent="play"
		description="You run a fleet of delivery cars in a growing city. Match orders to cars, drive them tile by tile, keep customers happy and earn enough to grow."
		image="/art/delivery.webp"
	>
		<Button href="/delivery">Start a city <span aria-hidden="true">→</span></Button>
		<Button href="#money" variant="secondary">See how the money works</Button>
	</Hero>
	<section class="db-panel space-y-3 p-4" aria-labelledby="automation">
		<h2 id="automation" class="text-xl font-semibold">Economy and automation</h2>
		<p>Watch cash, credit and runway in the run header. Green runway is at least two months; amber is one to two; red is under one. Economy estimates list wages, maintenance, automation, rent and interest, excluding future income. Sell idle vehicles from Fleet to reduce costs.</p>
		<p>Standard runs can go bankrupt at month end; relaxed runs have no interest or bankruptcy. A warning appears when projected bills would breach credit. The results screen freezes the final score and offers another run with the exact same seed. Score combines tier × 1,000, positive net capital in hundreds of dollars (including fleet resale), and the on-time percentage × 10. Declined orders count against service.</p>
		<p>The <a class="db-text-link" href="/delivery/leaderboard">leaderboard</a> compares saved runs by city and mode, with an optional exact seed. Finished runs are shown by default; include unfinished runs to compare live scores. “See where you rank” in the run results opens the same-city, same-mode, same-seed board and highlights your run if it is in the top 100. Only public account names are displayed, and recent results can lag until autosave.</p>
		<p>When unlocked, buy the route-planner licence in Automation. Select a car and click a map tile to drive there. Press <kbd>g</kbd> or use Click-to-drive to toggle that mode; numbered circles are stops and the line is the queued route. Cancel route also stops auto-run. Manual driving remains available.</p>
		<p>Assignment is yours: which order goes to which car, and whether a car charges before driving, is the decision the game is about. The autopilot licence, bought after the route planner, makes assigning the whole instruction — the car is switched to auto-run and drives the pickup, then the delivery, diverting to a charger when the next leg would not leave enough battery to reach one afterwards. An order shown with a car that cannot make the deadline is worth refusing.</p>
		<p>A car that finishes its last order keeps auto-run on and waits at the nearest depot, so the next order you give it starts moving at once. Fleet has per-car and all-vehicle auto-run toggles and <kbd>r</kbd> toggles the selected car; switching a car off hands it back to you for manual driving, which is also what tow, Cancel route and any manual step do. The planner considers current closures, not traffic or future disruptions. Licence purchase prices and recurring daily fees come from the selected city's configuration.</p>
	</section>

	<div class="grid gap-8 lg:grid-cols-[14rem_minmax(0,1fr)]">
		<nav aria-label="On this page" class="lg:sticky lg:top-4 lg:self-start">
			<ul class="flex flex-wrap gap-2 lg:flex-col lg:gap-0.5">
				{#each toc as [id, label] (id)}
					<li>
						<a
							href={`#${id}`}
							class="block min-h-11 rounded-full border border-[var(--db-line)] bg-[var(--db-surface)] px-3 py-2.5 text-sm text-muted hover:text-body lg:rounded-lg lg:border-transparent lg:bg-transparent lg:py-2"
							>{label}</a
						>
					</li>
				{/each}
			</ul>
		</nav>

		<div class="min-w-0 space-y-10">
			<!-- City picker: every number below comes from this city's config. -->
			<section class="db-panel flex flex-wrap items-center justify-between gap-3 p-4" aria-label="City used for the numbers">
				<p class="max-w-xl text-sm text-muted">
					Prices, rewards and timings on this page are read from the city's own configuration, so they match the
					city you play. Rules that do not depend on the city are stated without numbers.
				</p>
				<label class="text-sm">
					<span class="text-xs font-semibold tracking-wide text-muted uppercase">Show numbers for</span>
					<select
						class="db-input mt-1 block"
						bind:value={cityId}
						disabled={cities.length === 0}
						onchange={() => loadRules(cityId)}
					>
						{#each cities as c (c.id)}
							<option value={c.id}>{c.name}</option>
						{/each}
					</select>
				</label>
			</section>

			<section aria-labelledby="overview">
				{@render h2('overview', 'The game in one minute')}
				<div class="grid gap-3 sm:grid-cols-3">
					{#each [['1', 'Pick an order', 'Customers ask for boxes of food. Each order names a kitchen to collect from, a customer to deliver to, and a deadline.'], ['2', 'Drive it there', 'Give the order to a car, then steer the car one tile at a time. It picks up at the kitchen and drops off at the customer by itself.'], ['3', 'Get paid, grow', 'On-time deliveries pay cash and build reputation. Spend the cash on bigger cars and chargers while the city grows around you.']] as [n, title, text] (n)}
						<div class="db-panel p-4">
							<p class="flex h-8 w-8 items-center justify-center rounded-full bg-[var(--db-accent-wash)] font-bold text-[var(--db-accent)]" aria-hidden="true">{n}</p>
							<h3 class="mt-3 font-semibold">{title}</h3>
							<p class="mt-1 text-sm text-muted">{text}</p>
						</div>
					{/each}
				</div>
				<p class="mt-4 max-w-2xl text-muted">
					There is no win screen. You keep a city running for as long as you like: deliver on time, avoid wasted trips,
					and add capacity before the queue outgrows your fleet. The city keeps getting busier, so standing still means
					falling behind.
				</p>
			</section>

			<section aria-labelledby="first-run">
				{@render h2('first-run', 'Your first five minutes', 'A new city starts paused, so you can read the screen without losing anything.')}
				<ol class="space-y-3">
					{#each [['Look around', 'The map shows kitchens, houses, your depot and chargers. The orders panel lists what customers want. Nothing moves yet.'], ['Select a car', 'Press C to cycle cars, or click one in the fleet panel. You start with the cars the city gives you, usually one small scooter and no money.'], ['Assign an order', 'Choose an order the selected car can carry. Clicking an order outlines its kitchen and customer on the map. If the car cannot carry it, the panel says why.'], ['Queue the route', 'Press W A S D or the arrow keys (or the on-screen pad) to queue steps toward the kitchen, then on to the customer. Queuing does not move anything yet.'], ['Start the clock', 'Pick 1×, 2× or 4× in the header. Every car now takes one queued step per tick. Pause with P whenever you need to think.'], ['Collect your first pay', 'Drive onto the kitchen and the order is picked up. Drive onto the customer and it is delivered. The money shows in the ledger straight away.']] as [title, text], i (title)}
						<li class="db-panel flex gap-3 p-4">
							<span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-[var(--db-accent-wash)] font-bold text-[var(--db-accent)]" aria-hidden="true">{i + 1}</span>
							<div>
								<h3 class="font-semibold">{title}</h3>
								<p class="mt-0.5 text-sm text-muted">{text}</p>
							</div>
						</li>
					{/each}
				</ol>
			</section>

			<section aria-labelledby="actions">
				{@render h2('actions', 'Everything you can do', 'The whole game is these actions. The app has a control for each one; the API mutation is listed for agents and scripts.')}
				<div class="overflow-x-auto">
					<table class="w-full min-w-[40rem] text-left text-sm">
						<caption class="sr-only">Player actions, where to find them in the app and the matching API mutation</caption>
						<thead class="text-xs tracking-wide text-muted uppercase">
							<tr>
								<th scope="col" class="py-2 pr-4">Action</th>
								<th scope="col" class="py-2 pr-4">In the app</th>
								<th scope="col" class="py-2 pr-4">Mutation</th>
								<th scope="col" class="py-2">What it does</th>
							</tr>
						</thead>
						<tbody class="divide-y divide-[var(--db-line)]">
							{#each [['Start a city', 'Play button on the start screen', 'deliveryCreateSession', 'Opens a new run, paused. Choose a city and a mode.'], ['Run the clock', '1× 2× 4× / pause (P)', 'deliverySetSpeed', 'Speed 0 pauses; 1, 2 or 4 runs the clock.'], ['Advance exactly N ticks', 'API only', 'deliveryWaitUntil', 'Runs the clock for N ticks, then returns the state. Best for scripts.'], ['Give an order to a car', 'Assign on an order', 'deliveryAssignOrder', 'Reserves the order for that car if its boxes fit. With the licence owned this also starts auto-run, so the car drives the pickup and delivery.'], ['Take an order back', 'Unassign on an order', 'deliveryUnassignOrder', 'Frees an order that has not been picked up.'], ['Queue a step', 'W A S D, arrows, or the pad', 'deliveryMoveCar', 'Adds one step (north, south, east or west) to the car\'s queue.'], ['Clear the queue', 'clear next to the queue count', 'deliveryClearMoves', 'Drops the car\'s queued steps when the plan went stale.'], ['Buy a car', 'Buy a car in the fleet panel', 'deliveryBuyCar', 'Pays list price and parks the new car at a depot.'], ['Sell a car', 'Sell on an empty car', 'deliverySellCar', 'Returns the current sale quote shown in the fleet panel.'], ['Buy the next tier', 'Buy licence in the tiers panel', 'deliveryBuyTier', 'Pays the licence and grows the city now, if its requirements are met.'], ['Build infrastructure', 'Build toolbar → choose a kind → click a tile → confirm', 'deliveryBuild', 'Road, bridge, depot, charging hub or charger. The preview reads delivery.buildQuote for the current price and exact validity reason.'], ['Accept a contract', 'Accept contract in Contracts', 'deliveryAcceptContract', 'Commits to the displayed target and penalties before the offer countdown ends.'], ['Transfer cargo', 'Transfer cargo in Fleet', 'deliveryTransferOrder', 'Hands picked-up cargo to another vehicle at the same depot. The server enforces reserved space and cold-chain rules; deadlines do not reset.'], ['Rescue a stranded car', 'Tow to depot', 'deliveryTowCar', 'Returns the car to a depot for a fee.'], ['Save', 'Automatic; explicit with deliverySaveSession', 'deliverySaveSession', 'Writes the run to the server now.'], ['End the run', 'Retire', 'deliveryRetire', 'Ends the run for good; the city becomes read-only.']] as [action, app, mutation, what] (mutation)}
								<tr>
									<th scope="row" class="py-2 pr-4 font-semibold">{action}</th>
									<td class="py-2 pr-4 text-muted">{app}</td>
									<td class="py-2 pr-4"><code class="text-xs">{mutation}</code></td>
									<td class="py-2 text-muted">{what}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
				<p class="mt-3 text-sm text-muted">The forecast strip below the run header names each announced disruption's area and countdown. Storms tint affected tiles blue; festivals glow pink; an outage marks charging sites with ϟ× and a strike marks its kitchen with ⏸. The Contracts panel shows acceptance windows, active progress and settled history. To choose a build tile without a pointer, enter its X and Y in the build toolbar.</p>
				<p class="mt-3 text-sm text-muted">
					Only the person who created a city can drive it. Everyone else can open it and watch.
				</p>
			</section>

			<section aria-labelledby="clock">
				{@render h2('clock', 'The clock', 'Time moves in ticks, and only the clock moves the world.')}
				<ul class="max-w-2xl list-disc space-y-2 pl-5 text-muted">
					<li>A new or reloaded city is <strong class="text-body">paused</strong>. Orders do not age and cars do not move until you pick a speed.</li>
					<li>Your commands only <strong class="text-body">queue intent</strong>. Each tick, every car takes at most one queued step and all cars resolve together.</li>
					<li>You can queue up to 64 steps per car, then run the clock. A step that is rejected is spent, not retried, so check the car and clear the queue if a plan goes wrong.</li>
					<li>There is no manual tick in the app. Use pause, queue what you want, then resume. The API's <code class="text-xs">deliveryWaitUntil</code> advances an exact number of ticks.</li>
				</ul>
				{#if rules}
					<p class="mt-3 text-sm text-muted">
						In {rules.name}, one tick is {rules.tickMs} ms at 1×, so a month of {rules.ticksPerMonth} ticks lasts about
						{formatDuration(ticksToSeconds(rules, rules.ticksPerMonth))} at 1× and a quarter of that at 4×.
					</p>
				{/if}
			</section>

			<section aria-labelledby="map">
				{@render h2('map', 'The map', 'A grid of tiles. What a tile is decides whether a car can enter and what it costs.')}
				<div class="grid gap-3 sm:grid-cols-2">
					{#each [['Road', 'The normal way around. One step costs one battery.'], ['Ground', 'Drivable but rougher: costs one extra battery per step.'], ['Water and buildings', 'Impassable. A step into one is rejected and costs nothing.'], ['Kitchen', 'Where an assigned order is picked up once its preparation is ready.'], ['House or customer', 'Where an order is delivered. Drive onto it carrying the order.'], ['Depot', 'Home base. Charging is free, any number of cars can park, and parked wages use the configured reduced share when operating costs are enabled.'], ['Charger', 'Restores battery away from the depot, for a small fee per tick. Holds a limited number of cars.'], ['Unexplored tile', 'Hidden districts are impassable until a tier reveals them.'], ['Closed street (X)', 'Street works. Cars cannot enter, but a car already on the tile can drive off.']] as [name, text] (name)}
						<div class="db-panel p-3">
							<h3 class="text-sm font-semibold">{name}</h3>
							<p class="mt-0.5 text-sm text-muted">{text}</p>
						</div>
					{/each}
				</div>
				<p class="mt-3 max-w-2xl text-sm text-muted">
					Two cars cannot share a road tile, except at a depot. A car may follow another into a tile that car just
					left, but two cars facing each other both stay put until one of you reverses. A parked car in a one-lane
					street is a roadblock, so park idle cars at the depot.
				</p>
			</section>

			<section aria-labelledby="orders">
				{@render h2('orders', 'Orders', 'Everything the city asks for arrives as an order.')}
				<div class="grid gap-3 md:grid-cols-2">
					<div class="db-panel p-4">
						<h3 class="font-semibold">Life of an order</h3>
						<ol class="mt-2 space-y-1.5 text-sm text-muted">
							<li><strong class="text-body">Pending.</strong> A customer wants boxes of an item. Nobody owns it yet and its deadline is running.</li>
							<li><strong class="text-body">Assigned.</strong> You gave it to a car. The car must drive to the kitchen and wait if preparation is unfinished.</li>
							<li><strong class="text-body">Picked up.</strong> The car is at the kitchen, the order is ready and all its boxes fit.</li>
							<li><strong class="text-body">Done.</strong> The car reached the customer. You are paid, on time or late.</li>
							<li><strong class="text-body">Expired.</strong> The deadline passed and it was never delivered. You pay a fine and lose reputation.</li>
						</ol>
						<p class="mt-3 text-sm text-muted">
							When kitchen preparation is enabled, <code class="text-xs">readyTick</code> is the earliest pickup tick.
							Kitchens prepare orders in their configured parallel slots; their queue and slot counts show congestion.
							Arrive with the order assigned and stop on the kitchen until ready: pickup happens automatically while
							the car waits. A queued departure still runs, so do not drive away before the boxes are aboard.
							Preparation waiting is included in deadline estimates.
							Use the order-kind chips to filter the queue and the sort menu for earliest deadline, highest pay or district.
							Batch rows expand to show their linked drops and authoritative on-time bonus.
						</p>
						{#if rules?.orderKinds.includes('cold')}
							<p class="mt-3 text-sm text-muted"><strong class="text-body">Spoiled.</strong> Cold cargo becomes terminal after its last safe tick. It earns nothing, incurs an order fine and counts as a failed service outcome separately from expiry.</p>
						{/if}
					</div>
					<div class="db-panel p-4">
						<h3 class="font-semibold">Boxes and capacity</h3>
						<p class="mt-2 text-sm text-muted">
							An order is a number of <strong class="text-body">boxes</strong>, and a car holds a fixed number of boxes.
							A car can carry several orders at once as long as their boxes fit together. An order bigger than the
							car can never be assigned to it, so large orders need a bigger vehicle.
						</p>
						<p class="mt-2 text-sm text-muted">
							Bigger orders appear as the session goes on. Small orders come first; larger ones switch on later, so
							you meet them about when you can afford the vehicle to carry them.
						</p>
					</div>
					{#if rules?.orderKinds.some((kind) => ['express', 'vip', 'cold', 'scheduled', 'batch'].includes(kind))}
						<div class="db-panel p-4">
							<h3 class="font-semibold">Specialized orders in this city</h3>
							<p class="mt-2 text-sm text-muted">These kinds appear only when configured and unlocked. The order badge identifies the rule; standard orders keep their normal behavior.</p>
							<ul class="mt-2 space-y-2 text-sm text-muted">
								{#if rules.orderKinds.includes('express')}<li><strong class="text-body">Express:</strong> a tighter deadline and premium pay. Late delivery loses the express premium and costs extra satisfaction.</li>{/if}
								{#if rules.orderKinds.includes('vip')}<li><strong class="text-body">VIP:</strong> premium customers reward on-time service, but expiry causes a larger satisfaction loss.</li>{/if}
								{#if rules.orderKinds.includes('cold')}<li><strong class="text-body">Cold chain:</strong> use an empty vehicle and deliver directly. No other cargo or new assignments while carrying. The spoil countdown starts at pickup; delivery on the displayed last safe tick is allowed, but the following tick spoils it.</li>{/if}
								{#if rules.orderKinds.includes('scheduled')}<li><strong class="text-body">Scheduled:</strong> assign ahead of time, then wait at the kitchen until <code>readyTick</code>. Clear queued departures so the car does not leave before pickup. Its deadline follows the pickup window rather than announcement time.</li>{/if}
								{#if rules.orderKinds.includes('batch')}<li><strong class="text-body">Batch:</strong> linked drops from one kitchen go to one car. Assigning one assigns the whole batch and requires room for the summed boxes. Unassigning or declining a member affects all members not picked up. Deliver every drop on time for the configured batch bonus; each drop still pays normally.</li>{/if}
							</ul>
						</div>
					{/if}
					<div class="db-panel p-4">
						<h3 class="font-semibold">Deadlines</h3>
						<p class="mt-2 text-sm text-muted">
							When an order appears, its deadline is the drive from the depot to the kitchen to the customer, multiplied
							by a slack factor. When you assign it, the deadline is recomputed from where the car actually is, so you
							are not punished for an order that appeared while your fleet was busy. Assigning can only
							<em>extend</em> a deadline, never shorten the one you were quoted.
						</p>
						<p class="mt-2 text-sm text-muted">A closed street lengthens the route, and the deadline with it.</p>
					</div>
					<div class="db-panel p-4">
						<h3 class="font-semibold">How orders arrive</h3>
						<p class="mt-2 text-sm text-muted">
							Every customer raises orders on its own cooldown, with a little randomness. The queue also has a target
							depth that grows with the number of customers the city has opened, not with how many cars you own. Buying
							a car adds throughput; it never creates work.
						</p>
						<p class="mt-2 text-sm text-muted">
							The very first order always arrives immediately, and the game raises a new one if the city would otherwise
							go quiet.
						</p>
					</div>
				</div>
				{#if rules}
					<p class="mt-3 text-sm text-muted">
						In {rules.name}, pressure P = tier + {rules.pressureAlphaPerMonth} × ticks spent in this tier / {rules.ticksPerMonth}.
						It keeps rising while you wait, even after the last tier. Buying a tier resets its time term.
						The queue target is max(1, round(visible customers × {curveText(rules.curves.targetPerCustomer)})),
						with no separate hard cap. Up to {rules.maxSpawnsPerTick} ordinary orders can appear per tick,
						each from a distinct eligible customer.
					</p>
					<p class="mt-2 text-sm text-muted">
						Each curve clamps a linear value between its minimum and maximum.
						Customer cooldowns and jitter are scaled by {curveText(rules.curves.cooldownScale)}, with a 1-tick floor.
						Deadline slack is {curveText(rules.curves.deadlineSlack)}.
						Operating wages, maintenance and property rent scale with the cost curve
						{curveText(rules.curves.costMultiplier)} when the economy mechanic is enabled.
						The disruption curve {curveText(rules.curves.disruptionRate)} sets how many
						disruptions are expected per forecasting window.
					</p>
					{#if rules.orderSizes.length > 0}
						<div class="mt-3 overflow-x-auto">
							<table class="w-full min-w-[22rem] text-left text-sm">
								<caption class="mb-1 text-left text-xs font-semibold tracking-wide text-muted uppercase">Order sizes by kind</caption>
								<thead class="text-xs text-muted">
									<tr><th scope="col" class="py-1 pr-4">Boxes</th><th scope="col" class="py-1">Needs a car holding at least</th></tr>
								</thead>
								<tbody class="divide-y divide-[var(--db-line)]">
									{#each rules.orderSizes as s (`${s.minSize}-${s.maxSize}`)}
										<tr>
											<td class="py-1 pr-4">{s.minSize}–{s.maxSize}</td>
											<td class="py-1">{s.maxSize} boxes</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					{/if}
				{:else}
					{@render pending('order numbers')}
				{/if}
			</section>

			<section aria-labelledby="cars">
				{@render h2('cars', 'Cars, battery and charging', 'Every step spends battery. Plan routes that end near a charger.')}
				<div class="grid gap-3 md:grid-cols-2">
					<div class="db-panel p-4">
						<h3 class="font-semibold">Battery</h3>
						<p class="mt-2 text-sm text-muted">
							A step costs one battery on road and more on ground. A car that cannot afford a step refuses it
							(<code class="text-xs">NO_BATTERY</code>) and stays where it is. Rejected steps cost nothing, and the car
							reports why in its last-reject field.
						</p>
					</div>
					<div class="db-panel p-4">
						<h3 class="font-semibold">Charging</h3>
						<p class="mt-2 text-sm text-muted">
							Drive onto a depot or charger and the car charges while it stays. Depots are free. Chargers away from the
							depot bill a small fee for the energy actually delivered, rounded up, and settle as one line in the
							ledger when the car leaves or fills. Fast chargers are quicker and dearer.
						</p>
					</div>
					<div class="db-panel p-4">
						<h3 class="font-semibold">Stranded cars</h3>
						<p class="mt-2 text-sm text-muted">
							A car with no battery and no way to reach a charger is <strong class="text-body">stranded</strong>. Tow
							it to the depot. The fee grows with distance, and it is capped at what you have, so you can always
							recover a car even when you are broke.
						</p>
					</div>
					<div class="db-panel p-4">
						<h3 class="font-semibold">Why a move is rejected</h3>
						<ul class="mt-2 space-y-1 text-sm text-muted">
							<li><code class="text-xs">BLOCKED</code> water, a building or an unexplored tile.</li>
							<li><code class="text-xs">CLOSED</code> street works on that tile.</li>
							<li><code class="text-xs">OCCUPIED</code> another car is there and has not moved on.</li>
							<li><code class="text-xs">NO_BATTERY</code> not enough charge for the step.</li>
							<li><code class="text-xs">OFF_GRID</code> the step leaves the map.</li>
						</ul>
					</div>
				</div>
				{#if rules}
					<p class="mt-3 text-sm text-muted">
						In {rules.name}: depots restore {rules.depotRate} battery per tick for free, standalone chargers
						{rules.chargerRate} per tick at {usd(rules.chargerPricePerTick)} per tick.
						Build prices and limits live in infrastructure rules. Select a kind and tile in the build toolbar
						for the server's current price, unlock status and placement reason; confirm only a valid preview.
						A tow costs {usd(rules.towFeePerTile)} per tile of distance, at least {usd(rules.towFeeMin)}.
					</p>
				{/if}
			</section>

			<section aria-labelledby="money">
				{@render h2('money', 'Money', 'Cash comes from deliveries. Everything else spends it.')}
				<div class="grid gap-3 md:grid-cols-2">
					<div class="db-panel p-4">
						<h3 class="font-semibold">Money in</h3>
						<ul class="mt-2 space-y-1.5 text-sm text-muted">
							<li><strong class="text-body">On-time delivery.</strong> The quoted reward, scaled by the customer's district service rate when enabled.</li>
							<li><strong class="text-body">Late delivery.</strong> The district-adjusted reward at a reduced late share.</li>
							<li><strong class="text-body">Grants.</strong> Some tiers give money.</li>
						</ul>
					</div>
					<div class="db-panel p-4">
						<h3 class="font-semibold">Money out</h3>
						<ul class="mt-2 space-y-1.5 text-sm text-muted">
							<li><strong class="text-body">Cars</strong> and <strong class="text-body">chargers</strong> you buy.</li>
							<li><strong class="text-body">Operating costs:</strong> daily driver wages and moved-day maintenance, plus monthly property rent when enabled.</li>
							<li><strong class="text-body">Charging</strong> away from the depot, and <strong class="text-body">tows</strong>.</li>
							<li><strong class="text-body">Fines</strong> for orders that expire.</li>
							<li><strong class="text-body">Tier licences</strong> and council fees.</li>
						</ul>
					</div>
				</div>

				<h3 class="mt-6 font-semibold">How a reward is worked out</h3>
				<p class="mt-1 max-w-2xl text-sm text-muted">
					<strong class="text-body">Quoted reward</strong> = item base price × pressure reward multiplier × (bulk base + bulk per box × boxes) + distance
					bonus × route tiles. The price per box falls as orders get bigger, so a full truck is a good job without
					making small orders pointless. What you collect is the quoted reward × the customer's
					<a class="db-text-link" href="#reputation">district pay share</a>; a late delivery also applies the late share.
				</p>
				{#if rules && first}
					<div class="mt-3 overflow-x-auto">
						<table class="w-full min-w-[26rem] text-left text-sm">
							<caption class="mb-1 text-left text-xs font-semibold tracking-wide text-muted uppercase">
								Quoted reward for {first.label} over a {EXAMPLE_TILES}-tile haul in {rules.name}
							</caption>
							<thead class="text-xs text-muted">
								<tr><th scope="col" class="py-1 pr-4">Boxes</th><th scope="col" class="py-1 pr-4">Reward</th><th scope="col" class="py-1">Per box</th></tr>
							</thead>
							<tbody class="divide-y divide-[var(--db-line)]">
								{#each sizes.filter((n) => biggest === 0 || n <= biggest) as n (n)}
									{@const reward = quotedReward(rules, first, n, EXAMPLE_TILES)}
									<tr><td class="py-1 pr-4">{n}</td><td class="py-1 pr-4">{usd(reward)}</td><td class="py-1">{usd(Math.round(reward / n))}</td></tr>
								{/each}
							</tbody>
						</table>
					</div>
					<div class="mt-4 overflow-x-auto">
						<table class="w-full min-w-[26rem] text-left text-sm">
							<caption class="mb-1 text-left text-xs font-semibold tracking-wide text-muted uppercase">Base price and expiry fine by item</caption>
							<thead class="text-xs text-muted">
								<tr><th scope="col" class="py-1 pr-4">Item</th><th scope="col" class="py-1 pr-4">Base price</th><th scope="col" class="py-1">Fine if it expires</th></tr>
							</thead>
							<tbody class="divide-y divide-[var(--db-line)]">
								{#each rules.items as item (item.id)}
									<tr><td class="py-1 pr-4">{item.label}</td><td class="py-1 pr-4">{usd(item.reward)}</td><td class="py-1">{usd(expiryFine(rules, item))}</td></tr>
								{/each}
							</tbody>
						</table>
					</div>
					<ul class="mt-3 max-w-2xl list-disc space-y-1 pl-5 text-sm text-muted">
						<li>The reward multiplier follows pressure: {curveText(rules.curves.rewardMultiplier)}. The examples above use P = 0.</li>
						<li>The distance bonus is {usd(rules.distanceBonusPerTile)} per tile of the kitchen-to-customer route.</li>
						<li>A late delivery pays {pct(rules.latePayMultiplier)} of the quoted reward.</li>
						<li>You start with {usd(rules.startingMoney)}.</li>
					</ul>
				{:else}
					{@render pending('reward numbers')}
				{/if}

				<h3 class="mt-6 font-semibold">The ledger</h3>
				<p class="mt-1 max-w-2xl text-sm text-muted">
					Every dollar that moves is a row in the ledger with the car it belongs to. The monthly statement groups
					rows into delivery income, rewards, order fines, operating costs, charging, tows, car purchases, car sales and
					builds. Wages, maintenance and rent have separate cash-entry labels within operating costs. Your starting
					balance is shown but never counted as income. Recurring operating bills remain owed even when cash runs
					short and can take the balance below zero; voluntary purchases still require enough cash.
				</p>
			</section>

			<section aria-labelledby="reputation">
				{@render h2('reputation', 'Reputation and district service', 'Reputation summarizes recent service city-wide. Each district has its own pay rate.')}
				<p class="max-w-2xl text-sm text-muted">
					Every settled order contributes a service score to a rolling window. On-time jobs score 1,
					late and declined jobs 0.5, expired and spoiled jobs 0 under the standard rules.
					The displayed reputation is the city-wide mean × the city's maximum reputation.
					Older results leave the window, so a bad spell is recoverable.
				</p>
				{#if rules?.reputation}
					<p class="mt-3 max-w-2xl text-sm text-muted">
						In {rules.name}, each district retains {rules.reputation.window} outcomes and the city-wide
						aggregate retains {rules.reputation.globalWindow}. An empty district starts at
						{pct(rules.reputation.initialRate)} service. Configured outcome scores are
						{rules.reputation.scores.onTime} on time, {rules.reputation.scores.late} late,
						{rules.reputation.scores.declined} declined, {rules.reputation.scores.expired} expired,
						and {rules.reputation.scores.spoiled} spoiled.
					</p>
					<p class="mt-3 max-w-2xl text-sm text-muted">
						Once district reputation is unlocked, pay share =
						{pct(rules.reputation.payFloor)} + (100% − {pct(rules.reputation.payFloor)}) × district service rate.
						An empty window therefore quotes {pct(districtPayShare(rules.reputation.initialRate, rules.reputation.payFloor))} pay.
						The floor keeps deliveries paying even after poor service. Customers outside named districts
						belong to “core”. Read each order's current pay share rather than deriving it from global reputation.
					</p>
				{:else}
					<p class="mt-3 max-w-2xl text-sm text-muted">
						District-based pay is not configured for this city. Orders pay their full quoted share before
						lateness; aggregate reputation still tracks the last 100 outcomes using the standard scores above.
					</p>
				{/if}
				<p class="mt-3 max-w-2xl text-sm text-muted">
					When a daily calendar is configured and unlocked, rush hours increase demand and shorten customer
					cooldowns; quieter hours are useful for charging and repositioning. The calendar snapshot reports
					the day, time of day, multiplier and next peak tick.
					{#if rules?.calendar}
						This city's day lasts {rules.calendar.dayTicks} ticks; a multiplier of
						{rules.calendar.peakThreshold} or above counts as peak demand.
					{/if}
				</p>
			</section>

			<section aria-labelledby="growth">
				{@render h2('growth', 'Tiers and the growing city', 'The city climbs a ladder of tiers. Each tier opens something new and makes the game harder.')}
				<div class="grid gap-3 md:grid-cols-2">
					<div class="db-panel p-4">
						<h3 class="font-semibold">What a tier does</h3>
						<p class="mt-2 text-sm text-muted">
							A tier can reveal a district, pave roads, add kitchens, customers, chargers or depot bays, license a
							car class, or grant money. It applies all at once or not at all, and it is refused if it
							would leave any kitchen or customer unreachable.
						</p>
						<p class="mt-2 text-sm text-muted">
							Tiers contribute to pressure alongside time spent in the current tier. Its curves set demand,
							rewards and deadlines; street works keep their own tier gate and schedule.
						</p>
					</div>
					<div class="db-panel p-4">
						<h3 class="font-semibold">Pull or be pushed</h3>
						<p class="mt-2 text-sm text-muted">
							Only the next tier can be bought, once its requirements are met (a minimum tick, deliveries or
							reputation). Buying it is your choice: buy when your fleet is keeping up and you have cash to spare.
						</p>
						<p class="mt-2 text-sm text-muted">
							If you wait, the council applies it anyway after a grace period and charges a fee. A tier with a long grace period posts a warning in the
							activity feed first. A tier with no grace period is never forced.
						</p>
					</div>
				</div>
				{#if rules && rules.tiers.length > 0}
					<div class="mt-3 overflow-x-auto">
						<table class="w-full min-w-[34rem] text-left text-sm">
							<caption class="mb-1 text-left text-xs font-semibold tracking-wide text-muted uppercase">The ladder in {rules.name}</caption>
							<thead class="text-xs text-muted">
								<tr>
									<th scope="col" class="py-1 pr-3">Tier</th>
									<th scope="col" class="py-1 pr-3">Opens</th>
									<th scope="col" class="py-1 pr-3">Licence</th>
									<th scope="col" class="py-1 pr-3">Available</th>
									<th scope="col" class="py-1">Council</th>
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--db-line)]">
								{#each rules.tiers as t, i (t.id)}
									{@const req = [t.minTick > 0 ? `tick ${t.minTick}` : '', t.minDeliveries > 0 ? plural(t.minDeliveries, 'delivery', 'deliveries') : '', t.minReputation > 0 ? `reputation ${t.minReputation}` : ''].filter(Boolean)}
									<tr>
										<td class="py-1.5 pr-3 font-semibold">{i}. {t.title || t.id}</td>
										<td class="max-w-xs py-1.5 pr-3 text-muted">{t.description}</td>
										<td class="py-1.5 pr-3">{t.licensePrice === 0 ? 'free' : usd(t.licensePrice)}</td>
										<td class="py-1.5 pr-3">{i === 0 ? 'from the start' : req.length ? req.join(', ') : 'immediately'}</td>
										<td class="py-1.5 text-muted">{t.graceTicks > 0 ? `after ${plural(t.graceTicks, 'tick')}${t.licensePrice > 0 ? `, fee ${usd(Math.round(t.licensePrice * t.feeShare))}` : ''}` : 'never forced'}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
					{#if rules.tiers.length > 1 && rules.tiers.slice(1).every((t) => t.licensePrice === 0)}
						<p class="mt-2 max-w-2xl text-sm text-muted">
							Every tier here is free and the council applies each one almost as soon as it becomes available, so
							this city grows on a fixed schedule. Your job is to have the fleet ready for each step.
						</p>
					{/if}
					<p class="mt-2 max-w-2xl text-sm text-muted">
						<strong class="text-body">Forecast disruptions.</strong> Announced street closures, storms, outages,
						festivals and kitchen strikes show their affected area and start/end ticks in the forecast.
						Closure safety keeps the road network connected. Use the countdown to reposition the fleet before a disruption starts.
					</p>
				{:else if !rules}
					{@render pending('tier ladder')}
				{/if}
			</section>

			<section aria-labelledby="fleet">
				{@render h2('fleet', 'Growing the fleet', 'More cars carry more orders at once. Bigger cars carry bigger orders.')}
				{#if rules}
					<div class="overflow-x-auto">
						<table class="w-full min-w-[30rem] text-left text-sm">
							<caption class="sr-only">Car classes in {rules.name}</caption>
							<thead class="text-xs tracking-wide text-muted uppercase">
								<tr>
									<th scope="col" class="py-2 pr-4">Car</th>
									<th scope="col" class="py-2 pr-4">Boxes</th>
									<th scope="col" class="py-2 pr-4">Battery</th>
									<th scope="col" class="py-2 pr-4">Price</th>
									<th scope="col" class="py-2 pr-4">New sale value</th>
									<th scope="col" class="py-2 pr-4">Base wage/day</th>
									<th scope="col" class="py-2">Base maintenance/day</th>
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--db-line)]">
								{#each rules.cars as c (c.id)}
									<tr>
										<th scope="row" class="py-2 pr-4 font-semibold capitalize">{c.id}</th>
										<td class="py-2 pr-4">{c.capacity}</td>
										<td class="py-2 pr-4">{c.maxBattery}</td>
										<td class="py-2 pr-4">{usd(c.price)}</td>
										<td class="py-2 pr-4">{usd(c.resale)}</td>
										<td class="py-2 pr-4">{rules.economy ? usd(c.wagePerDay) : 'disabled'}</td>
										<td class="py-2">{rules.economy ? usd(c.maintenancePerDay) : 'disabled'}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
					{#if rules.economy}
						<h3 class="mt-5 font-semibold">Operating costs and the billing calendar</h3>
						<ul class="mt-2 max-w-2xl list-disc space-y-2 pl-5 text-sm text-muted">
							<li>These costs start only when the economy mechanic is unlocked. The table shows class base rates before pressure, parking and mileage.</li>
							<li>Daily wages are rounded up after multiplying by pressure costs. At the billing tick, a car at a depot pays {pct(rules.economy.parkedWageShare)} of its base wage before that multiplier; other cars pay the full rate.</li>
							<li>Maintenance is billed only if the car moved during that billing day, even if it has since parked. Its rate is base maintenance × (1 + odometer / aging steps) × pressure costs, rounded up. Each class has its own aging-step scale: {rules.cars.map((c) => `${c.id}: ${c.agingSteps}`).join('; ')}.</li>
							<li>Monthly property rent is {usd(rules.economy.depotRentPerMonth)} for each depot after the first, plus {usd(rules.economy.chargerRentPerMonth)} for each player-built charger. The combined rent is pressure-scaled and rounded up; authored chargers do not count.</li>
							<li>Wages and maintenance settle after movement at day boundaries. When the city's calendar is configured and unlocked, its day length sets billing{rules.calendar ? ` (${rules.calendar.dayTicks} ticks)` : ''}; otherwise the configured billing day is {rules.economy.billingDayTicks} ticks. Rent settles every {rules.ticksPerMonth} ticks, and both bills apply when boundaries coincide.</li>
							<li>Once unlocked, resale is floor(paid price × {rules.economy.resaleShare} × max({rules.economy.resaleFloor}, 1 − odometer / (aging steps × {rules.economy.resaleLifeFactor}))). Without the economy mechanic, resale is 70% of the paid price, rounded down. Always use the fleet panel's current sale quote.</li>
							<li>The fleet panel estimates daily wages and maintenance and monthly costs including rent, at current pressure and mileage. Away-from-depot cars are assumed to keep working; maintenance already incurred today still counts after parking. Cash runway is non-negative cash divided by that monthly estimate, not an income forecast. No costs means no runway estimate, not infinite cash.</li>
						</ul>
					{:else}
						<p class="mt-3 text-sm text-muted">This city has no operating-cost configuration. Wages, maintenance and rent are disabled, and resale is 70% of the paid price, rounded down.</p>
					{/if}
				{:else}
					{@render pending('car classes')}
				{/if}
				<ul class="mt-3 max-w-2xl list-disc space-y-1.5 pl-5 text-sm text-muted">
					<li>Money is the only limit. The depot parks any number of cars, and there is no fleet-size cap.</li>
					<li>Park idle cars at a depot to clear roads and use the configured parked wage share. Parking does not erase maintenance already earned by moving that day.</li>
					<li>Selling uses the car's current quote, including mileage depreciation when enabled. You cannot sell a car that is carrying cargo or holding an assigned order, or your last car.</li>
					<li>Buy capacity when orders expire because no car can carry or reach them. Do not buy it when idle cars already hold enough free boxes.</li>
				</ul>
			</section>

			<section aria-labelledby="runs">
				{@render h2('runs', 'Modes, saving and ending a run')}
				<ul class="max-w-2xl list-disc space-y-2 pl-5 text-muted">
					<li><strong class="text-body">Standard</strong> is the default. <strong class="text-body">Relaxed</strong> is the sandbox: it never ends by bankruptcy. You choose the mode when you start, and it never changes.</li>
					<li><strong class="text-body">Retire</strong> ends a run for good. The city stays readable but cannot be driven or resumed.</li>
					<li>Progress is saved automatically in the background while the clock runs, and the cities button saves before it returns to the list. Reloading a city brings it back <strong class="text-body">paused</strong>, at the same tick, with the same tiers.</li>
					<li>Everything is deterministic from the city, the seed and your actions, so a replay of the same choices plays out the same way.</li>
				</ul>
			</section>

			<section aria-labelledby="tips">
				{@render h2('tips', 'Tips')}
				<div class="grid gap-3 sm:grid-cols-2">
					{#each [['Plan before you run', 'Pause, assign, queue every car\'s route, then start the clock. Thinking is free while paused.'], ['Chain stops', 'A car with spare boxes can take a second order on the way. One trip, two payouts.'], ['Never let a car run dry', 'Route through a charger before the battery gets low, not after. A stranded car costs a tow and the orders it was holding.'], ['Park idle cars', 'Idle cars on the road block traffic. Depots always have room and use the configured parked wage share when operating costs are enabled.'], ['Take the tight deadlines first', 'The orders panel shows ticks left. Serve the ones that expire soonest, unless a long one pays far more.'], ['Grow ahead of demand', 'The queue depth follows the city, not your fleet. Add a car before the next tier opens, not after orders start expiring.'], ['Protect reputation', 'A single expiry costs more than a late delivery. A late order still pays; an expired one costs a fine and lowers every later payout.'], ['Check the reason', 'When a car stops, read its reject reason. Most stalls are a closed street, a full tile or an empty battery.']] as [title, text] (title)}
						<div class="db-panel p-4">
							<h3 class="font-semibold">{title}</h3>
							<p class="mt-1 text-sm text-muted">{text}</p>
						</div>
					{/each}
				</div>
			</section>

			<section aria-labelledby="api">
				{@render h2('api', 'Play over the API', 'Everything the app does goes through one GraphQL endpoint, so scripts and AI agents can play the same game.')}
				<p class="max-w-2xl text-sm text-muted">
					Mutations are flat root fields, so several in one request run in the order you write them. Queries live under
					<code class="text-xs">delivery</code>. Send the owner token you received at creation with every command.
				</p>
				<pre class="db-panel mt-3 overflow-x-auto p-4 text-xs leading-relaxed"><code>{apiExample}</code></pre>
				<p class="mt-3 text-sm text-muted">
					Read the machine-oriented guide at <a class="db-text-link" href="/delivery/llms.txt">/delivery/llms.txt</a>, or try
					queries in the <a class="db-text-link" href="/graphql/playground">GraphQL playground</a>.
				</p>
			</section>

			<div class="db-panel flex flex-wrap items-center justify-between gap-3 p-5">
				<p class="font-semibold">Ready to run a city?</p>
				<Button href="/delivery">Start playing <span aria-hidden="true">→</span></Button>
			</div>
		</div>
	</div>
</div>
