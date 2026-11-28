<script lang="ts">
	import { pageTitle } from '$lib/delivery/brand';
</script>

<svelte:head>
	<title>{pageTitle('Disruptions and contracts')}</title>
	<meta name="description" content="Delivery's announced disruptions (closures, storms, outages, festivals, strikes) and its monthly contracts: what each does and how they are scored." />
</svelte:head>

<h1 class="page-title">Disruptions and contracts</h1>
<p class="lede">
	Late in a run the city stops being predictable. Disruptions are trouble announced in advance; contracts are bets the
	company may choose to take on its own reliability.
</p>

<section aria-labelledby="disruptions">
	<h2 id="disruptions">Disruptions</h2>
	<p>
		Once disruptions are unlocked, the city schedules them, more often as pressure rises. Each appears in the
		<strong>forecast</strong> before it starts, with its area and start and end ticks, so the company can prepare. It has no
		effect until it starts and ends on schedule.
	</p>
	<div class="table-wrap">
		<table>
			<thead><tr><th scope="col">Disruption</th><th scope="col">Effect while active</th></tr></thead>
			<tbody>
				<tr><th scope="row">Street closure</th><td>A stretch of road is closed for works. No vehicle may enter (unless its class ignores closures); routes and deadlines lengthen around it.</td></tr>
				<tr><th scope="row">Storm</th><td>Driving in the affected area burns more battery, especially on ground.</td></tr>
				<tr><th scope="row">Power outage</th><td>The affected depots or chargers stop charging.</td></tr>
				<tr><th scope="row">Festival</th><td>A district orders more, and more of it is express.</td></tr>
				<tr><th scope="row">Kitchen strike</th><td>A kitchen stops cooking and releasing food, and no new orders are routed to it. Deadlines are not extended.</td></tr>
			</tbody>
		</table>
	</div>
	<p>Different kinds can start at different tiers. Closures always keep the road network connected.</p>
</section>

<section aria-labelledby="contracts">
	<h2 id="contracts">Contracts</h2>
	<p>
		Once contracts are unlocked, a few offers arrive each month. Each must be accepted within its offer window, only a
		limited number can be active at once, and each settles automatically: a <strong>bonus</strong> if its terms are met, a
		<strong>penalty</strong> if not. Bonuses and penalties grow with pressure. Progress counts only outcomes after
		acceptance.
	</p>
	<div class="cards three">
		<div class="card">
			<h3>District volume</h3>
			<p>Deliver a target number of orders in one district before the contract ends, at or above a minimum on-time rate.</p>
		</div>
		<div class="card">
			<h3>Kitchen exclusive</h3>
			<p>Every delivery from one kitchen pays extra, but its orders cannot be declined and each one that expires costs a penalty.</p>
		</div>
		<div class="card">
			<h3>Zero expiry</h3>
			<p>Let no order expire for a set period.</p>
		</div>
	</div>
	<p class="callout">
		A contract is a bet on the fleet's own capacity. Accepting one changes what the right decision is for every order it
		touches, for as long as it runs.
	</p>
</section>
