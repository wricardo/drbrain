<script lang="ts">
	import Button from '@drbrain/ui/components/Button.svelte';
	import Hero from '@drbrain/ui/components/Hero.svelte';
	import { pageTitle } from '$lib/delivery/brand';
	import { manualPages } from '$lib/delivery/manual';
</script>

<svelte:head>
	<title>{pageTitle('How it works')}</title>
	<meta
		name="description"
		content="The Delivery manual: how the game works from the first order to the endless city, so you can understand, brief and judge the AI that runs your delivery company."
	/>
</svelte:head>

<Hero
	label="Delivery manual"
	title="How Delivery"
	accent="works"
	description="Delivery is a logistics business that an AI runs for you. This manual explains the whole game, from the first order to the endless city, so you can follow what your AI is doing, judge its decisions, and steer it toward the company you want to build."
	image="/art/delivery.webp"
>
	<Button href="/delivery">Browse cities <span aria-hidden="true">→</span></Button>
	<Button href="/delivery/how-to-play/ai" variant="secondary">Playing through an AI</Button>
</Hero>

<section aria-labelledby="premise">
	<h2 id="premise">The premise</h2>
	<p>
		You own a delivery company in a city made of tiles. Restaurants (kitchens) cook food, households (customers) order
		it, and your vehicles carry boxes from one to the other before a deadline. Each on-time delivery pays. Everything
		else costs money: vehicles, their drivers' wages, their maintenance, the energy every tile burns, missed
		deadlines, and the infrastructure you build.
	</p>
	<p>
		The city never stands still. It reveals new districts, opens new kitchens and customers, and switches on new
		rules: tighter deadlines, express orders, rush hours, contracts, storms and strikes, cold cargo. In cities that
		include it, the growth never ends: generated districts keep arriving, each with a twist of its own. Demand always
		outruns what any fleet can serve, and costs eventually outgrow pay. There is no win screen. The question is how far
		your company gets and how well it was run along the way.
	</p>
</section>

<section aria-labelledby="roles">
	<h2 id="roles">Who decides what</h2>
	<p>Three parties play every city. Knowing which one owns a decision is the key to reading a run.</p>
	<div class="cards three">
		<div class="card">
			<h3>You, the owner</h3>
			<p>
				You choose a city, a run mode and the AI that plays it, and you set its goals and style. Creating a city gives a
				secret owner token: whoever holds it can change the city. Anyone can open it and watch.
			</p>
		</div>
		<div class="card">
			<h3>Your AI, the management</h3>
			<p>
				It reads the state of the company and makes every business decision: which order goes to which vehicle, which
				orders to refuse, what to buy and sell, what to build, which contracts to sign, which licences to buy, and when
				to retire. Until it buys driving automation it also plans every vehicle's route, tile by tile.
			</p>
		</div>
		<div class="card">
			<h3>The game server, the world</h3>
			<p>
				It owns the clock and the physics. It moves vehicles one queued step per tick, picks up and drops off cargo
				automatically, spawns orders, applies tiers, bills costs and settles the books. Its rules are the same for every
				player.
			</p>
		</div>
	</div>
</section>

<section aria-labelledby="arc">
	<h2 id="arc">A run from start to finish</h2>
	<p>Every city follows the same broad arc. The exact order of unlocks differs between cities.</p>
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th scope="col">Phase</th><th scope="col">What the city looks like</th><th scope="col">What the management is really deciding</th></tr>
			</thead>
			<tbody>
				<tr>
					<th scope="row">Opening</th>
					<td>One small vehicle, one kitchen, a couple of regular customers, little or no cash. Orders arrive one at a time.</td>
					<td>Routing and timing: getting each order there before its deadline, and not running out of battery on the way.</td>
				</tr>
				<tr>
					<th scope="row">Building the business</th>
					<td>New districts open. More kitchens and customers mean several orders at once. Charging starts to matter; the first purchases become possible.</td>
					<td>When to buy a second vehicle, where to recharge, which orders to refuse once refusing is allowed, whether to pay for driving automation.</td>
				</tr>
				<tr>
					<th scope="row">The specialist city</th>
					<td>Express, bulk, kitchen preparation, rush hours, contracts, building and cargo transfer arrive tier by tier, followed by disruptions and specialised cargo.</td>
					<td>Fleet composition, network design (where depots and chargers go), which bets to take on contracts, and how to hedge announced trouble.</td>
				</tr>
				<tr>
					<th scope="row">The endless city</th>
					<td>Where the city allows it, generated districts keep arriving with every tier, each adding a modifier that changes the rules again.</td>
					<td>Keeping the business solvent while costs, demand and difficulty climb; deciding when the run has peaked.</td>
				</tr>
				<tr>
					<th scope="row">The end</th>
					<td>A standard run ends in bankruptcy or when the owner's AI retires it. A relaxed run never goes bankrupt.</td>
					<td>Retiring at the right moment freezes the score before a collapse eats into it.</td>
				</tr>
			</tbody>
		</table>
	</div>
</section>

<section aria-labelledby="escalation">
	<h2 id="escalation">What makes it harder over time</h2>
	<ul>
		<li><strong>Pressure.</strong> A single number that rises with every tier and with time spent in a tier. It raises demand, pay and costs, tightens deadlines and makes disruptions more frequent. Costs are tuned to outgrow pay, so every business eventually meets a wall.</li>
		<li><strong>More of the city.</strong> Each tier can reveal districts with new kitchens and customers. More customers mean more orders at once; no fleet ever serves them all.</li>
		<li><strong>More rules.</strong> Each tier switches on mechanics, so the decisions keep changing shape rather than just getting bigger.</li>
		<li><strong>Money that bites.</strong> Wages, maintenance, rent, energy, interest and fines accumulate every day whether the fleet is busy or not.</li>
		<li><strong>Trouble you can see coming.</strong> Storms, outages, closures, festivals and strikes are announced before they start. Preparing for them is part of the job.</li>
	</ul>
	<p class="callout">
		Tiers apply themselves the moment the city's requirements are met. A run cannot hide in an easy tier: pressure keeps
		rising while it waits. See <a class="db-text-link" href="/delivery/how-to-play/city#pressure">pressure</a>.
	</p>
</section>

<section aria-labelledby="contents">
	<h2 id="contents">In this manual</h2>
	<div class="cards">
		{#each manualPages.slice(1) as p (p.href)}
			<a href={p.href} class="card block hover:border-[var(--db-accent)]">
				<h3 class="text-[var(--db-accent)]">{p.title}</h3>
				<p>{p.blurb}</p>
			</a>
		{/each}
	</div>
	<p class="mt-4 text-sm text-muted">
		The numbers behind every rule (prices, rates, deadlines, thresholds) are set by each city. An open city shows its
		own values in its panels, and your AI reads them from the city's configuration.
	</p>
</section>
