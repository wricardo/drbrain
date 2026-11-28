<script lang="ts">
	import { pageTitle } from '$lib/delivery/brand';
</script>

<svelte:head>
	<title>{pageTitle('Money')}</title>
	<meta name="description" content="Delivery's economy: income, operating costs, energy, the ledger and monthly statements, credit, interest, bankruptcy, resale and building." />
</svelte:head>

<h1 class="page-title">Money</h1>
<p class="lede">
	Money is how the game keeps score along the way. A company that delivers a lot but spends more than it earns will
	not last, and a standard run that runs out of credit ends.
</p>

<section aria-labelledby="flows">
	<h2 id="flows">Where money comes from and goes</h2>
	<div class="cards">
		<div class="card">
			<h3>Money in</h3>
			<ul>
				<li>Deliveries, on time or late, scaled by district pay.</li>
				<li>Tips from satisfied customers.</li>
				<li>Batch bonuses and contract bonuses.</li>
				<li>Money granted by some tiers.</li>
				<li>Vehicle sales.</li>
			</ul>
		</div>
		<div class="card">
			<h3>Money out</h3>
			<ul>
				<li>Vehicles, buildings and automation licences.</li>
				<li>Operating costs: wages, maintenance, rent and licence fees.</li>
				<li>Energy: every charge at a depot or charger.</li>
				<li>Fines for expired and spoiled orders, and contract penalties.</li>
				<li>Tows, and fees to win back customers who left.</li>
				<li>Interest on debt.</li>
			</ul>
		</div>
	</div>
	<p>The company starts with the city's starting cash, sometimes nothing at all. That opening balance is never counted as income.</p>
</section>

<section aria-labelledby="operating">
	<h2 id="operating">Operating costs</h2>
	<p>Once operating costs are unlocked, the company pays to exist, busy or idle:</p>
	<ul>
		<li><strong>Wages</strong> are billed every day for every vehicle. A vehicle parked at a depot when the bill is drawn pays only a reduced share.</li>
		<li><strong>Maintenance</strong> is billed for each day a vehicle moved, and grows with its total mileage: old, heavily used vehicles cost more to keep.</li>
		<li><strong>Rent</strong> is billed monthly for every depot beyond the first and every charger the company built.</li>
		<li><strong>Licence fees</strong> for driving automation are billed daily once a licence is owned.</li>
	</ul>
	<p>
		All of these scale with pressure. The company's forecast shows the daily and monthly cost estimate, the next billing
		tick and the <strong>runway</strong>: how many months the current cash lasts against current costs, ignoring future
		income. Recurring bills are owed in full even when cash is short; they can push the balance below zero.
	</p>
</section>

<section aria-labelledby="ledger">
	<h2 id="ledger">The ledger and monthly statements</h2>
	<p>
		Every dollar that moves is a ledger row, tagged with the vehicle and order it belongs to. Rows roll up into monthly
		statements with income and expenses by category: delivery income, rewards, order fines, operations, charging, tows,
		vehicle purchases, vehicle sales, building and other. The same rows add up to a profit and loss for each vehicle,
		which shows which vehicles earn their keep. This history is what a good management reads before deciding to buy,
		sell or change course.
	</p>
</section>

<section aria-labelledby="credit">
	<h2 id="credit">Credit, interest and bankruptcy</h2>
	<p>Once credit is unlocked, the company may borrow:</p>
	<ul>
		<li>The <strong>credit limit</strong> is a base amount plus a further amount for every tier reached.</li>
		<li>Purchases may take the balance below zero, down to minus the credit limit.</li>
		<li>At each month boundary, a negative balance pays <strong>interest</strong> on the debt.</li>
		<li>
			In a <strong>standard</strong> run, if the balance is still below minus the credit limit after the monthly
			settlement, the company is <strong>bankrupt</strong> and the run ends. A bankruptcy-risk warning appears while the
			estimated monthly costs would breach the limit.
		</li>
		<li>In a <strong>relaxed</strong> run there is no interest and no bankruptcy.</li>
	</ul>
	<p>Without credit, purchases need cash on hand. Recurring bills and energy are still owed and can still take the balance negative.</p>
</section>

<section aria-labelledby="resale">
	<h2 id="resale">Resale</h2>
	<p>
		A sold vehicle returns a share of what was paid for it, shrinking with mileage down to a floor. Vehicles the city gave
		the company for free sell for nothing. Any open charging bill is settled from the sale.
	</p>
</section>

<section aria-labelledby="building">
	<h2 id="building">Building the network</h2>
	<p>Once building is unlocked the company can change the map permanently:</p>
	<div class="table-wrap">
		<table>
			<thead><tr><th scope="col">Build</th><th scope="col">What it does</th></tr></thead>
			<tbody>
				<tr><th scope="row">Charger</th><td>A new charging point on open road or ground. Billed monthly rent. Some cities allow chargers before the rest of building unlocks.</td></tr>
				<tr><th scope="row">Road</th><td>Turns ground into road, or demolishes a building into road for a higher price: a shortcut.</td></tr>
				<tr><th scope="row">Bridge</th><td>Crosses water where both sides are passable.</td></tr>
				<tr><th scope="row">Depot</th><td>A second home base on a road tile: vehicles can be bought, parked and charged there. Billed monthly rent.</td></tr>
				<tr><th scope="row">Charging hub</th><td>Adds bays to an existing depot, up to a limit, so more vehicles charge at once.</td></tr>
			</tbody>
		</table>
	</div>
	<p>
		Builds must be on revealed tiles and keep everything reachable, and cannot sit on a tile a future tier or an announced
		closure needs. Prices rise with pressure, so building early is cheaper. Every build can be quoted for price and
		validity before it is paid for.
	</p>
</section>
