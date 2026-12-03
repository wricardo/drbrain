<script lang="ts">
	import { pageTitle } from '$lib/delivery/brand';
</script>

<svelte:head>
	<title>{pageTitle('Vehicles and energy')}</title>
	<meta name="description" content="Delivery vehicle classes, battery and paid charging, movement and traffic rules, vehicle access, cargo transfer and driving automation." />
</svelte:head>

<h1 class="page-title">Vehicles and energy</h1>
<p class="lede">
	The fleet is the company's only way to turn orders into money, and it costs money every day it exists and every tile
	it drives.
</p>

<section aria-labelledby="classes">
	<h2 id="classes">Vehicle classes</h2>
	<p>
		A city defines its vehicle classes (for example a scooter, a cargo bike, a van and a truck). The run usually starts
		with one small vehicle; larger classes become available as tiers apply. Every class is a trade-off between six
		numbers:
	</p>
	<div class="table-wrap">
		<table>
			<thead><tr><th scope="col">Property</th><th scope="col">What it means in play</th></tr></thead>
			<tbody>
				<tr><th scope="row">Capacity</th><td>Boxes it can hold at once. Decides which orders it can take and how many it can batch.</td></tr>
				<tr><th scope="row">Battery</th><td>Energy it can store. Together with battery per tile it sets the range between charges.</td></tr>
				<tr><th scope="row">Battery per tile</th><td>Energy each step burns. Bigger vehicles typically burn more per tile, so every trip costs more to buy back.</td></tr>
				<tr><th scope="row">Price</th><td>Paid once at a depot. Part of it comes back on resale, less the more it has driven.</td></tr>
				<tr><th scope="row">Wage</th><td>Paid daily once operating costs are on, at a reduced share while parked at a depot.</td></tr>
				<tr><th scope="row">Maintenance</th><td>Paid for each day the vehicle moved, growing with its total mileage.</td></tr>
			</tbody>
		</table>
	</div>
	<p>
		There is no cap on fleet size; money is the only limit. A vehicle cannot be sold while it carries cargo or holds an
		assignment, and the last vehicle can never be sold.
	</p>
</section>

<section aria-labelledby="energy">
	<h2 id="energy">Energy is paid for</h2>
	<p>
		Every step burns the vehicle's battery per tile, plus a surcharge on rough ground and more during storms. Battery is
		restored only by standing on a depot or a charger, and both sell that energy:
	</p>
	<div class="cards">
		<div class="card">
			<h3>Depot</h3>
			<p>The fastest and usually cheapest energy. Charges a limited number of vehicles per tick (its bays); the rest wait their turn. Charging hubs add bays.</p>
		</div>
		<div class="card">
			<h3>Charger</h3>
			<p>Out in the city, so closer to the work, but slower and usually dearer per unit, and it holds only a few vehicles.</p>
		</div>
	</div>
	<p>
		Charging is billed by the energy actually delivered and written to the ledger once, when the vehicle fills up or
		drives off. A city may make either source free, but in general <strong>every tile driven must be bought back</strong>.
		That makes distance a cost: a far vehicle and a big vehicle are dearer to send than a near small one, even though the
		order pays the same. Battery already in a vehicle is not free either; it was bought and will need replacing. Charging
		stays owed even when the company is out of cash.
	</p>
	<p>
		Charging also costs time. A vehicle charging is a vehicle not delivering, and a power outage stops a depot or charger
		from charging at all.
	</p>
</section>

<section aria-labelledby="movement">
	<h2 id="movement">Movement</h2>
	<ul>
		<li>Commands do not move a vehicle; they queue steps. Each tick, every vehicle takes at most one queued step, and all vehicles move together. A vehicle can have up to 64 steps queued.</li>
		<li>A step that cannot be taken is refused and spent, not retried; the vehicle stays put and reports why. A refused step costs no battery. The exception is <strong>towed</strong>: a resting vehicle keeps its queued step and resumes when the rest ends.</li>
		<li>Reasons a step is refused: <strong>blocked</strong> (water, building, fog), <strong>off grid</strong>, <strong>closed</strong> (street works), <strong>restricted</strong> (the vehicle's class may not enter), <strong>no battery</strong>, <strong>occupied</strong> (another vehicle holds the tile), <strong>towed</strong> (resting after a recall).</li>
		<li>A vehicle with no battery and no reachable charging tile is <strong>stranded</strong>. A stranded vehicle cannot be given new orders until it is towed; a flat vehicle standing on a charger is charging, not stranded, and can still take work. A tow returns it to the nearest depot for a fee that grows with distance. Orders it had been assigned but not yet collected go back to the unassigned pool so another vehicle can take them; cargo already aboard stays aboard and is delivered from the depot. The car then rests for a cooldown before it may drive again; each tow that car has already had lengthens the next rest, so towing is a rescue, not a cheap teleport. It can still charge at the depot while it rests.</li>
	</ul>
</section>

<section aria-labelledby="access">
	<h2 id="access">Vehicle access rules</h2>
	<p>Once vehicle access is unlocked, classes differ in where they may drive:</p>
	<ul>
		<li><strong>Bike lanes</strong> are open only to classes with lane access.</li>
		<li><strong>Restricted terrain:</strong> some classes may not enter certain terrain, typically heavy vehicles on ground.</li>
		<li><strong>Peak bans:</strong> some classes may not enter a district during rush hour.</li>
		<li><strong>Ignoring closures:</strong> some light classes may ride through street works.</li>
	</ul>
	<p>A vehicle may always leave a tile that becomes restricted under it. Deadlines are quoted without regard to the vehicle class, so picking a suitable vehicle is part of the assignment decision.</p>
</section>

<section aria-labelledby="transfer">
	<h2 id="transfer">Cargo transfer</h2>
	<p>
		Once transfer is unlocked, an order that has been picked up can be handed from one vehicle to another while both
		stand on the same depot. The transfer is instant and free and changes no deadline. The receiver needs room for the
		whole order beside what it already carries or has promised, and cold cargo cannot share a vehicle. This is what makes
		hub-and-spoke delivery possible: a large vehicle hauls many boxes to a satellite depot, and small vehicles fan out
		from there.
	</p>
</section>

<section aria-labelledby="mods">
	<h2 id="mods">Vehicle modifications</h2>
	<p>
		Once a city unlocks vehicle modifications, a vehicle can be fitted at a depot with changes from the city's
		catalogue. Every modification trades one thing for another; there is no free upgrade, and that trade is the
		decision. Fitting costs money, raises nothing about the vehicle for free and lowers what a sale will bank;
		removing one costs a removal fee and never refunds the purchase price.
	</p>
	<p>A vehicle must be parked at a depot with an empty hold to be modified, so no modification can be swapped mid-route.</p>
	<div class="table-wrap">
		<table>
			<thead><tr><th scope="col">Modification</th><th scope="col">Gain</th><th scope="col">Cost</th></tr></thead>
			<tbody>
				<tr><th scope="row">Cargo rack</th><td>Half again the hold</td><td>One more battery per step, no bike lanes</td></tr>
				<tr><th scope="row">Extended battery</th><td>Half again the range</td><td>A quarter of the hold, a dearer driver</td></tr>
				<tr><th scope="row">Fast-charge port</th><td>Charges twice as fast</td><td>Dearer energy per unit, faster wear</td></tr>
				<tr><th scope="row">Insulated box</th><td>Cold cargo may share the hold</td><td>Less hold, higher handling cost</td></tr>
				<tr><th scope="row">Off-road tyres</th><td>Rough ground costs no extra battery</td><td>No bike lanes, more maintenance</td></tr>
			</tbody>
		</table>
	</div>
	<p>
		The numbers above are the shipped catalogue's shape; each city prices its own. A quote before fitting reports the
		price, both sides of the trade, the statistics after fitting and what a sale would then bank, so the choice can be
		made on real numbers rather than on the benefit alone.
	</p>
</section>

<section aria-labelledby="financing">
	<h2 id="financing">Buying, leasing and drivers</h2>
	<p>
		Once fleet financing is unlocked, a vehicle can be bought outright, leased, or bought and put on a gig driver.
		Each is a different shape of cost, not a different price.
	</p>
	<div class="cards">
		<div class="card">
			<h3>Buy or lease</h3>
			<p>
				Buying is a large payment today and an asset that can be sold later. Leasing is a smaller deposit plus a
				payment every month for a fixed term, and nothing to sell: a leased vehicle has no resale value and must be
				handed back rather than sold. Ending a lease before its term costs an exit fee; after it, the vehicle simply
				goes back. Over a full term a lease costs at least what the vehicle would have cost to buy, so it buys time and
				liquidity, not a discount.
			</p>
		</div>
		<div class="card">
			<h3>Salary or a gig driver</h3>
			<p>
				A vehicle on the payroll pays a wage every day, moved or parked. A gig driver takes no wage and costs nothing
				while the vehicle waits, but keeps a share of every delivery paid &mdash; and on some days simply does not turn
				up, so that vehicle cannot move at all. Use gig drivers for spare capacity, and salaried ones for the work a
				deadline depends on.
			</p>
		</div>
	</div>
	<p class="callout">
		Which vehicles are leased, and which drivers are gig workers, is a per-vehicle decision and survives a save. The
		daily cost estimate includes lease payments; the ledger shows every one as its own row.
	</p>
</section>

<section aria-labelledby="automation">
	<h2 id="automation">Driving automation</h2>
	<p>
		Without automation the management plans every vehicle's route tile by tile. Two licences, bought once for the whole
		fleet and billed a daily fee after that, take driving off its hands:
	</p>
	<div class="cards">
		<div class="card">
			<h3>Route planner</h3>
			<p>Send a vehicle to a tile and the server plans the path. It respects closures, ignores other vehicles and forecasts, replans after a refused step, and detours around a vehicle that stays in the way.</p>
		</div>
		<div class="card">
			<h3>Autopilot</h3>
			<p>Requires the route planner. The vehicle drives its assigned work by itself: to the kitchen, then the customer, stopping to charge when the next leg would not leave enough battery to reach a charging tile. Cities can make it pick where to charge by price and time rather than distance. When its work is done it waits where it is or returns to the nearest depot, as the city decides.</p>
		</div>
	</div>
	<p class="callout">
		Automation drives; it never decides. Which order goes to which vehicle, which orders to refuse, and every purchase
		stay with the management at every tier. The autopilot is deliberately imperfect: it does not plan around traffic or
		announced disruptions.
	</p>
</section>
