<script lang="ts">
	import { pageTitle } from '$lib/delivery/brand';
</script>

<svelte:head>
	<title>{pageTitle('Playing through an AI')}</title>
	<meta name="description" content="How an AI plays Delivery: what it sees, what it can do, how it prices decisions, the levers you can brief it on, and how to judge its management." />
</svelte:head>

<h1 class="page-title">Playing through an AI</h1>
<p class="lede">
	Delivery is designed to be played by an AI on your behalf. You own the company and set its direction; the AI is the
	management that runs it. This page explains how that management works, so you can brief it well and judge it fairly.
</p>

<section aria-labelledby="loop">
	<h2 id="loop">How an AI plays</h2>
	<p>An AI talks to the game through the same interface the app uses. A typical management cycle looks like this:</p>
	<ol>
		<li><strong>Read</strong> the whole company: map, vehicles, open orders, money, forecast, tiers and recent events.</li>
		<li><strong>Decide</strong> while the clock is paused. Nothing ages while paused, so thinking costs no game time.</li>
		<li><strong>Act</strong>: assign and refuse orders, plan routes, buy, sell, build, sign contracts.</li>
		<li><strong>Run the clock</strong> for a measured number of ticks, then pause and read again.</li>
	</ol>
	<p>
		The rhythm matters. Short clock runs mean closer control and more thinking per tick; long runs mean fewer decisions
		and more surprises. Early on, without driving automation, the AI also has to plan every vehicle's path tile by tile.
	</p>
</section>

<section aria-labelledby="sees">
	<h2 id="sees">What the AI can see</h2>
	<div class="cards">
		<div class="card"><h3>The map</h3><p>Every tile, kitchens with their preparation queues, customers, depots, chargers, closures and the fog still to be revealed.</p></div>
		<div class="card"><h3>The fleet</h3><p>Each vehicle's position, battery, cargo, queued route, last refused step, automation state, resale value and running costs.</p></div>
		<div class="card"><h3>The order queue</h3><p>Every open order's kind, boxes, kitchen, customer, ready time, deadline, ticks left, reward and current district pay share.</p></div>
		<div class="card"><h3>The books</h3><p>Cash, credit limit, interest, the cost forecast and runway, the full ledger, monthly statements and profit per vehicle.</p></div>
		<div class="card"><h3>The city's state</h3><p>Pressure, the tier ladder and what the next tier needs, active modifiers, district service, customer satisfaction and the daily calendar.</p></div>
		<div class="card"><h3>What is coming</h3><p>Announced disruptions, contract offers and active contracts, and the city's full configuration: every price, rate and threshold.</p></div>
	</div>
</section>

<section aria-labelledby="quotes">
	<h2 id="quotes">How the AI prices a decision</h2>
	<p>The game offers read-only quotes, so the AI can price a choice before committing to it:</p>
	<ul>
		<li><strong>Assignment quote:</strong> for one order on one vehicle, the on-time pay, the tiles to the kitchen and to the customer, the energy both legs burn and what it costs to buy back, the margin, the battery left afterwards, and the deadline the assignment would set.</li>
		<li><strong>Build quote:</strong> the current price of a building on a tile, and whether it is allowed there.</li>
		<li><strong>Licence offers:</strong> the price and daily fee of each automation licence.</li>
	</ul>
	<p>Every purchase that is too expensive is refused with the price named, and every refused action comes back with its reason.</p>
</section>

<section aria-labelledby="learning">
	<h2 id="learning">Where the AI learns the rules</h2>
	<p>
		The machine guide at <a class="db-text-link" href="/delivery/llms.txt">/delivery/llms.txt</a> holds the same rules as this
		manual with the exact interface: every query, every action and every number's meaning. An open city also carries a
		ready-made brief for that city that an AI chat can start from. The
		<a class="db-text-link" href="/graphql/playground">GraphQL playground</a> shows the full schema.
	</p>
</section>

<section aria-labelledby="levers">
	<h2 id="levers">The levers you can brief</h2>
	<p>
		An AI follows the brief it is given. These are the dimensions where a brief changes how the company is run; the
		<a class="db-text-link" href="/delivery/how-to-play/strategies">strategies page</a> explains the trade-off behind each.
	</p>
	<div class="table-wrap">
		<table>
			<thead><tr><th scope="col">Lever</th><th scope="col">The question it answers</th></tr></thead>
			<tbody>
				<tr><th scope="row">Goal</th><td>Highest score, longest survival, a particular tier, or a relaxed experiment?</td></tr>
				<tr><th scope="row">Service policy</th><td>How readily to refuse orders to protect reliability and district pay, versus chasing every payout.</td></tr>
				<tr><th scope="row">Margin policy</th><td>Whether to weigh energy and distance when choosing a vehicle, or simply send whatever arrives first.</td></tr>
				<tr><th scope="row">Fleet policy</th><td>How many vehicles, which classes, how soon to buy, when to sell idle ones.</td></tr>
				<tr><th scope="row">Risk and debt</th><td>How deep into credit to go, and how much runway to keep in reserve.</td></tr>
				<tr><th scope="row">Automation</th><td>When the licences are worth their daily fees.</td></tr>
				<tr><th scope="row">Network</th><td>Whether and where to build chargers, depots, roads, bridges and hubs.</td></tr>
				<tr><th scope="row">Contracts</th><td>Which bets to accept, if any.</td></tr>
				<tr><th scope="row">Events</th><td>How to prepare for announced disruptions and rush hours.</td></tr>
				<tr><th scope="row">Exit</th><td>When to retire to lock in the score.</td></tr>
				<tr><th scope="row">Reporting</th><td>What it should explain back: its reasoning, monthly results, the numbers it is watching.</td></tr>
			</tbody>
		</table>
	</div>
</section>

<section aria-labelledby="judging">
	<h2 id="judging">Judging the management</h2>
	<p>The company's own records show how well it is being run:</p>
	<ul>
		<li><strong>Expiries:</strong> orders that expired while vehicles sat idle or while the AI could have refused them point to weak triage.</li>
		<li><strong>Late deliveries:</strong> orders accepted that the fleet could not reach in time point to optimistic assignment.</li>
		<li><strong>Runway and cost forecast:</strong> a shrinking runway with idle vehicles means the fleet outgrew the work.</li>
		<li><strong>Profit per vehicle:</strong> vehicles that cost more than they earn are candidates for sale.</li>
		<li><strong>Charging and tows:</strong> heavy energy spend or repeated tows point to long empty drives or poor battery planning.</li>
		<li><strong>District pay and satisfaction:</strong> neglected districts pay less and order less; a pattern there is a policy problem, not bad luck.</li>
		<li><strong>Tier pace:</strong> a stalled ladder means pressure rising with nothing gained.</li>
	</ul>
	<p>Because a seed replays the same city, running two briefs on the same seed is the cleanest way to see which works better.</p>
</section>
