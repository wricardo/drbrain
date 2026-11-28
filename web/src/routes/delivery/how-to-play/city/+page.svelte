<script lang="ts">
	import { pageTitle } from '$lib/delivery/brand';
</script>

<svelte:head>
	<title>{pageTitle('The city and its growth')}</title>
	<meta name="description" content="How a Delivery city is built: tiles, districts, traffic, the tier ladder, the mechanics each tier can unlock, pressure and the endless generated districts." />
</svelte:head>

<h1 class="page-title">The city and its growth</h1>
<p class="lede">
	A city is a grid of tiles that starts small and opens up as the run goes on. How it grows, and what each step switches
	on, sets the shape of the whole game.
</p>

<section aria-labelledby="tiles">
	<h2 id="tiles">Tiles</h2>
	<p>Every tile is one square. Vehicles move one tile per tick, up, down, left or right.</p>
	<div class="cards">
		<div class="card"><h3>Road</h3><p>The normal surface. A step costs the vehicle's battery per tile.</p></div>
		<div class="card"><h3>Ground</h3><p>Drivable but rough: each step costs extra battery. Some vehicle classes (typically trucks) may not enter it at all once vehicle access rules are on.</p></div>
		<div class="card"><h3>Bike lane</h3><p>A road only vehicles with lane access may use once vehicle access rules are on; for them it can be a shortcut.</p></div>
		<div class="card"><h3>Water and buildings</h3><p>Impassable. Bridges and demolition can turn them into road once building is unlocked.</p></div>
		<div class="card"><h3>Kitchen</h3><p>A restaurant with a menu. Assigned orders are collected here, automatically, once the food is ready.</p></div>
		<div class="card"><h3>House</h3><p>A customer's home. It shows as a waiting customer while it has an open order; cargo for it is delivered automatically on arrival.</p></div>
		<div class="card"><h3>Depot</h3><p>Home base: vehicles are bought here, any number can park, and it charges a limited number of vehicles at a time at the city's cheapest, fastest rate.</p></div>
		<div class="card"><h3>Charger</h3><p>A roadside charging point. Slower and usually dearer per unit than a depot, and it holds only a few vehicles.</p></div>
		<div class="card"><h3>Unexplored</h3><p>Fog over districts that have not opened yet. Impassable until a tier reveals it.</p></div>
		<div class="card"><h3>Closed street</h3><p>Temporary street works. No vehicle may enter (except classes that ignore closures), but a vehicle caught on one may always leave.</p></div>
	</div>
</section>

<section aria-labelledby="traffic">
	<h2 id="traffic">Traffic</h2>
	<p>
		A road tile holds one vehicle. Depots hold any number and chargers hold their capacity. A vehicle may follow another
		into a tile that one is leaving in the same tick, but two vehicles heading into each other both stay put. A parked
		vehicle in a one-lane street is a roadblock, which is why idle vehicles usually wait at a depot. Driving automation
		detours around a blocked tile after a few refused ticks and backs out of a deadlock.
	</p>
</section>

<section aria-labelledby="districts">
	<h2 id="districts">Districts</h2>
	<p>
		The map is divided into named districts. A district matters for three things: it opens as a unit when a tier reveals
		it, it keeps its own service record that sets how much its deliveries pay (see
		<a class="db-text-link" href="/delivery/how-to-play/customers#district-pay">district pay</a>), and disruptions,
		festivals, contracts and peak-hour vehicle bans are aimed at districts. Customers outside any named district belong to
		“core”.
	</p>
</section>

<section aria-labelledby="tiers">
	<h2 id="tiers">The tier ladder</h2>
	<p>
		Each city has a ladder of tiers. Tier 0 is the opening city. Every later tier has requirements, drawn from three:
	</p>
	<ul>
		<li><strong>Time:</strong> the run has reached a given tick.</li>
		<li><strong>Volume:</strong> the company has made a number of on-time deliveries.</li>
		<li><strong>Reputation:</strong> the city-wide reputation is at least a given level.</li>
	</ul>
	<p>
		A tier costs nothing and is not optional. It applies itself on the tick after its requirements are met, and only the
		next tier on the ladder can apply. The open city's tier panel lists the ladder and progress toward the next step.
	</p>
	<h3>What a tier can change</h3>
	<ul>
		<li>Reveal a district, pave roads or build bridges.</li>
		<li>Add kitchens, customers, chargers or depots, or add charging bays to a depot.</li>
		<li>Make a new vehicle class available to buy.</li>
		<li>Grant money.</li>
		<li>Switch on one or more mechanics (below).</li>
	</ul>
</section>

<section aria-labelledby="mechanics">
	<h2 id="mechanics">Mechanics a tier can switch on</h2>
	<p>
		Each mechanic adds a decision rather than just bigger numbers. Cities choose which tiers unlock which mechanics, so
		the order varies; a city may also leave some out entirely.
	</p>
	<div class="table-wrap">
		<table>
			<thead><tr><th scope="col">Mechanic</th><th scope="col">What it changes</th><th scope="col">Read more</th></tr></thead>
			<tbody>
				<tr><th scope="row">Operating costs</th><td>Daily wages, maintenance and monthly rent start billing.</td><td><a class="db-text-link" href="/delivery/how-to-play/money#operating">Money</a></td></tr>
				<tr><th scope="row">Credit</th><td>Purchases may take the balance below zero, down to a credit limit; debt pays interest.</td><td><a class="db-text-link" href="/delivery/how-to-play/money#credit">Money</a></td></tr>
				<tr><th scope="row">Charger purchases</th><td>The company may buy roadside chargers.</td><td><a class="db-text-link" href="/delivery/how-to-play/money#building">Money</a></td></tr>
				<tr><th scope="row">Declining</th><td>Orders can be refused before pickup instead of being left to expire.</td><td><a class="db-text-link" href="/delivery/how-to-play/orders#decline">Orders</a></td></tr>
				<tr><th scope="row">Customer satisfaction</th><td>Each customer remembers its service: happy ones tip and order more, unhappy ones leave.</td><td><a class="db-text-link" href="/delivery/how-to-play/customers#satisfaction">Customers</a></td></tr>
				<tr><th scope="row">District pay</th><td>Each district's recent service sets the share of the reward its deliveries pay.</td><td><a class="db-text-link" href="/delivery/how-to-play/customers#district-pay">Customers</a></td></tr>
				<tr><th scope="row">Route planner</th><td>A licence to send a vehicle to a tile without planning each step.</td><td><a class="db-text-link" href="/delivery/how-to-play/fleet#automation">Vehicles</a></td></tr>
				<tr><th scope="row">Express orders</th><td>Short deadlines, premium pay, harsher penalties when late.</td><td><a class="db-text-link" href="/delivery/how-to-play/orders#kinds">Orders</a></td></tr>
				<tr><th scope="row">Kitchen preparation</th><td>Food takes time to cook, and kitchens cook only so many orders at once.</td><td><a class="db-text-link" href="/delivery/how-to-play/orders#preparation">Orders</a></td></tr>
				<tr><th scope="row">Bulk orders</th><td>Large box counts that only big vehicles can carry.</td><td><a class="db-text-link" href="/delivery/how-to-play/orders#kinds">Orders</a></td></tr>
				<tr><th scope="row">Vehicle access</th><td>Bike lanes, terrain bans and peak-hour district bans per vehicle class.</td><td><a class="db-text-link" href="/delivery/how-to-play/fleet#access">Vehicles</a></td></tr>
				<tr><th scope="row">Rush hours</th><td>A daily demand curve with peaks and troughs.</td><td><a class="db-text-link" href="/delivery/how-to-play/customers#rush-hours">Customers</a></td></tr>
				<tr><th scope="row">Contracts</th><td>Monthly offers that pay a bonus for meeting a target and charge a penalty for missing it.</td><td><a class="db-text-link" href="/delivery/how-to-play/events#contracts">Events</a></td></tr>
				<tr><th scope="row">Infrastructure</th><td>Roads, bridges, depots and charging hubs can be built.</td><td><a class="db-text-link" href="/delivery/how-to-play/money#building">Money</a></td></tr>
				<tr><th scope="row">Cargo transfer</th><td>Two vehicles on the same depot can hand cargo over: hub-and-spoke delivery.</td><td><a class="db-text-link" href="/delivery/how-to-play/fleet#transfer">Vehicles</a></td></tr>
				<tr><th scope="row">Disruptions</th><td>Announced storms, outages, closures, festivals and kitchen strikes.</td><td><a class="db-text-link" href="/delivery/how-to-play/events#disruptions">Events</a></td></tr>
				<tr><th scope="row">Cold chain, scheduled, batch, VIP</th><td>Specialised cargo with its own rules.</td><td><a class="db-text-link" href="/delivery/how-to-play/orders#kinds">Orders</a></td></tr>
				<tr><th scope="row">Generated districts</th><td>After the authored ladder, every further tier adds a generated district and a modifier.</td><td><a class="db-text-link" href="#endless">Below</a></td></tr>
			</tbody>
		</table>
	</div>
</section>

<section aria-labelledby="pressure">
	<h2 id="pressure">Pressure</h2>
	<p>Pressure is the single dial behind the difficulty curve:</p>
	<p class="formula">pressure = current tier + growth rate × months spent in this tier</p>
	<p>
		It rises with each tier and keeps rising with time inside a tier, even after the last authored tier. When a tier
		applies, the time part resets, so a city that climbs quickly holds pressure lower than one that stalls. Pressure
		drives six curves, each a straight line clamped between a floor and a ceiling:
	</p>
	<div class="table-wrap">
		<table>
			<thead><tr><th scope="col">Curve</th><th scope="col">As pressure rises</th></tr></thead>
			<tbody>
				<tr><th scope="row">Orders per customer</th><td>More open orders per revealed customer: the queue gets deeper.</td></tr>
				<tr><th scope="row">Customer cooldown</th><td>Customers re-order sooner.</td></tr>
				<tr><th scope="row">Deadline slack</th><td>Deadlines get tighter relative to the drive they require.</td></tr>
				<tr><th scope="row">Reward multiplier</th><td>Orders pay more.</td></tr>
				<tr><th scope="row">Cost multiplier</th><td>Wages, maintenance, rent, licence fees and building prices rise, typically faster than pay.</td></tr>
				<tr><th scope="row">Disruption rate</th><td>Disruptions become more frequent.</td></tr>
			</tbody>
		</table>
	</div>
	<p>Larger order sizes and the mix of order kinds also follow pressure.</p>
</section>

<section aria-labelledby="endless">
	<h2 id="endless">The endless city</h2>
	<p>
		Some cities continue past their authored ladder. Each further tier waits a minimum time after the previous one, then
		adds a generated district at the edge of the map, connected to the existing roads, with its own kitchens, customers
		and usually a charger. The map grows outward; existing coordinates never move. Generation depends only on the run's seed and
		the tier number, so a replay produces the same districts.
	</p>
	<h3>Ascension modifiers</h3>
	<p>
		Every generated tier also adds a modifier drawn from the city's pool: a change to a pressure curve, to how often an
		order kind appears, to kitchen preparation time or to how easily customers leave. The pool is shuffled per seed and
		used up before any modifier repeats; repeats stack. The open city lists active modifiers and their stack counts.
		From here on, the rules the company learned early no longer hold, and the management has to keep re-reading them.
	</p>
</section>
