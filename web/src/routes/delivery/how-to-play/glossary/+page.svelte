<script lang="ts">
	import { pageTitle } from '$lib/delivery/brand';

	const terms: [string, string][] = [
		['Approach', 'The drive from a vehicle (or, for a new order, the depot) to the order’s kitchen. Unpaid, and quoted with little deadline slack.'],
		['Ascension modifier', 'A rule change added by every generated tier: a pressure curve, an order kind’s frequency, kitchen preparation time or how easily customers leave. Repeats stack.'],
		['Assignment', 'Giving an order to a vehicle. The only way an order leaves the pending queue, and always the management’s decision.'],
		['Assignment quote', 'A read-only price of one order on one vehicle: pay, energy, its cost, margin, battery left and the deadline it would set.'],
		['Autopilot', 'A licence that lets vehicles drive their assigned work and charge by themselves. Requires the route planner.'],
		['Batch', 'Several linked drops from one kitchen that one vehicle takes together, with a bonus when all arrive on time.'],
		['Battery per tile', 'Energy a vehicle class burns for each step. Bigger vehicles usually burn more.'],
		['Bay', 'A depot charging slot. A depot charges only as many vehicles at once as it has bays.'],
		['Box', 'The unit of order size and vehicle capacity.'],
		['Churn', 'A customer whose satisfaction fell too low stops ordering for a long period.'],
		['Cold chain', 'Cargo that needs an empty vehicle and spoils if carried too long.'],
		['Contract', 'A monthly bet: a bonus for meeting a target, a penalty for missing it.'],
		['Credit limit', 'How far below zero purchases may take the balance. Grows with each tier.'],
		['Deadline slack', 'How generous deadlines are relative to the drive. Shrinks as pressure rises.'],
		['Decline', 'Refusing an order before pickup. No fine, but a partial service failure.'],
		['Depot', 'Home base where vehicles are bought, parked and charged at the city’s best rate.'],
		['Disruption', 'An announced closure, storm, outage, festival or kitchen strike.'],
		['District', 'A named area of the map with its own service record and pay share.'],
		['District pay share', 'The share of an order’s reward a delivery in that district pays, set by the district’s recent service.'],
		['Energy', 'Battery, bought at depots and chargers and burned by driving.'],
		['Expiry', 'An order whose deadline passed undelivered: a fine and a full service failure.'],
		['Forecast', 'The list of disruptions announced but not yet started.'],
		['Generated district', 'A district added beyond a city’s authored ladder, one per further tier, in cities that allow it.'],
		['Kitchen', 'Where food is cooked and collected. Each order’s kitchen is fixed when the order appears.'],
		['Ledger', 'Every money movement, tagged by vehicle and order, rolled up into monthly statements.'],
		['Mechanic', 'A rule a tier can switch on, such as declining, express orders or contracts.'],
		['Owner token', 'The secret given when a city is started. Whoever holds it can change the city.'],
		['Pressure', 'The difficulty dial: tier plus time spent in the current tier. Drives demand, pay, costs, deadlines and disruptions.'],
		['Ready time', 'The tick a kitchen finishes cooking an order. It cannot be collected earlier.'],
		['Relaxed', 'A run mode with no interest and no bankruptcy.'],
		['Reputation', 'The city-wide average of recent service scores. Some tiers require a minimum.'],
		['Retire', 'Ending a run for good and freezing its score.'],
		['Route planner', 'A licence that lets a vehicle be sent to a tile without planning each step.'],
		['Runway', 'How many months current cash lasts against current costs, ignoring future income.'],
		['Satisfaction', 'A customer’s 0–100 opinion of the company. Raises or lowers how often it orders and whether it tips.'],
		['Seed', 'The random source of a run. Same city and seed means any difference comes from decisions.'],
		['Service score', 'What each finished order adds to the service records: full for on time, partial for late or declined, none for expired or spoiled.'],
		['Standard', 'The normal run mode, which can end in bankruptcy.'],
		['Stranded', 'A vehicle with no battery and no reachable charging tile. Only a tow brings it back.'],
		['Tick', 'One step of game time. Every vehicle moves at most one tile per tick.'],
		['Tier', 'A rung of the city’s growth ladder. Applies itself when its requirements are met.'],
		['Transfer', 'Handing picked-up cargo between two vehicles on the same depot.']
	];
</script>

<svelte:head>
	<title>{pageTitle('Glossary')}</title>
	<meta name="description" content="Every term used by Delivery and its AI players, defined in one place." />
</svelte:head>

<h1 class="page-title">Glossary</h1>
<p class="lede">The words the game, its panels and its AI players use, in alphabetical order.</p>

<dl class="terms">
	{#each terms as [term, definition] (term)}
		<div>
			<dt>{term}</dt>
			<dd>{definition}</dd>
		</div>
	{/each}
</dl>
