<script lang="ts">
	import { pageTitle } from '$lib/delivery/brand';
</script>

<svelte:head>
	<title>{pageTitle('Strategies and trade-offs')}</title>
	<meta name="description" content="The real decisions in Delivery at every stage of a run, the trade-off behind each, and playstyles to try with your AI." />
</svelte:head>

<h1 class="page-title">Strategies and trade-offs</h1>
<p class="lede">
	Delivery has no single right way to play. Every lever trades one risk for another, and the best balance shifts as the
	city grows. This page lays out those trade-offs, so you can decide what kind of company you want your AI to run.
</p>

<section aria-labelledby="tension">
	<h2 id="tension">The core tension</h2>
	<ul>
		<li>There is always more work than the fleet can do, so every vehicle choice is also a choice of which orders go unserved.</li>
		<li>Every vehicle costs money each day it exists, and every tile it drives must be bought back as energy.</li>
		<li>Failures compound: they lower district pay and customer satisfaction, which lowers future income and demand, and a low reputation can stall the tier ladder.</li>
		<li>Pressure rises with time, so standing still is never safe, and costs eventually outgrow pay.</li>
	</ul>
</section>

<section aria-labelledby="phases">
	<h2 id="phases">What matters in each phase</h2>
	<div class="table-wrap">
		<table>
			<thead><tr><th scope="col">Phase</th><th scope="col">What decides success</th></tr></thead>
			<tbody>
				<tr><th scope="row">Opening</th><td>Clean routing and battery planning with one vehicle. Cash is scarce, so the first purchases (a second vehicle, a charger) are the biggest relative bets of the run.</td></tr>
				<tr><th scope="row">Growth</th><td>Matching capacity to demand before failures pile up: buying vehicles just ahead of need, refusing what cannot be served, and deciding when driving automation is worth its fee.</td></tr>
				<tr><th scope="row">Specialisation</th><td>Fleet mix for bulk and specialised cargo, network building, contract bets, and planning around rush hours and announced disruptions.</td></tr>
				<tr><th scope="row">Endless city</th><td>Margin control as costs climb faster than pay, adapting to each new modifier, and recognising the peak of the run.</td></tr>
			</tbody>
		</table>
	</div>
</section>

<section aria-labelledby="decisions">
	<h2 id="decisions">The decisions and their trade-offs</h2>
	<div class="cards">
		<div class="card">
			<h3>Which orders to take</h3>
			<p>Taking everything maximises income on paper but produces late and expired orders that cost fines, district pay and satisfaction. Refusing too readily wastes demand and still counts against reliability. The question is whether the fleet can deliver an order on time at a profit.</p>
		</div>
		<div class="card">
			<h3>Which vehicle takes an order</h3>
			<p>The nearest free vehicle is fastest, but not always cheapest: a far vehicle burns more energy, and a big vehicle burns more per tile and costs more per day. Giving one vehicle several orders that share a kitchen or a direction is the cheapest delivery of all.</p>
		</div>
		<div class="card">
			<h3>How big the fleet is</h3>
			<p>Too small, and orders expire, reputation falls and tiers stall. Too large, and wages and maintenance drain the runway while vehicles idle. Idle vehicles parked at a depot cost less but still cost.</p>
		</div>
		<div class="card">
			<h3>Which vehicles</h3>
			<p>Small vehicles are cheap to run and nimble; large ones carry bulk orders and batches but cost more per tile and per day, and may be barred from some terrain or districts. A mixed fleet covers more orders; a uniform one is simpler to run.</p>
		</div>
		<div class="card">
			<h3>Which stat to trade</h3>
			<p>Once a city sells modifications, each vehicle can be reshaped: more hold costs battery per step and bike lanes, more range costs hold and wage, faster charging costs money per unit and wear. The trade is the decision, and the right one depends on the work that vehicle actually does. A vehicle that never leaves the bike lanes should not take the tyres that bar them, and a vehicle that always loads to capacity should not trade hold for range. Fitting is a sunk cost: it lowers what a sale banks and removal does not refund the price.</p>
		</div>
		<div class="card">
			<h3>Where and when to charge</h3>
			<p>Depots are usually the cheapest and fastest energy but may be far from the work; chargers are closer but slower and dearer. Charging during quiet hours keeps vehicles free for peaks. A vehicle that runs dry costs a tow and the orders it was holding.</p>
		</div>
		<div class="card">
			<h3>How fast to climb</h3>
			<p>Tiers come when their requirements are met. Climbing quickly holds pressure down and earns the biggest score term, but every tier brings more demand and more rules at once. A reputation requirement can stall a company that cuts corners.</p>
		</div>
		<div class="card">
			<h3>How much debt to carry</h3>
			<p>Credit buys capacity before the cash exists, which can pay for itself many times over. It also charges interest every month, and in a standard run a deep hole at a monthly settlement ends the company.</p>
		</div>
		<div class="card">
			<h3>When to automate</h3>
			<p>Driving licences free the management from planning every step and let it focus on decisions, at a daily fee. The autopilot is imperfect: it ignores traffic and forecasts, so it does not always drive the way a careful planner would.</p>
		</div>
		<div class="card">
			<h3>Whether to build</h3>
			<p>Chargers near busy kitchens shorten empty drives; extra depots and hubs turn a sprawling city into a hub-and-spoke network where large vehicles feed small ones. Building is cheaper earlier, but extra depots and chargers pay rent every month.</p>
		</div>
		<div class="card">
			<h3>Which contracts to sign</h3>
			<p>A contract pays only if the fleet can honour it. A district volume target pulls vehicles toward one district; a kitchen exclusive forbids refusing its orders; a zero-expiry contract makes every refusal decision stricter.</p>
		</div>
		<div class="card">
			<h3>How to meet trouble</h3>
			<p>Disruptions are announced before they start. Repositioning, charging up before an outage and steering clear of a strike's kitchen turn a disruption into an inconvenience instead of a cascade of expiries.</p>
		</div>
		<div class="card">
			<h3>Which kitchens to buy</h3>
			<p>A kitchen is worth a multiple of what it earns, and owning one makes its monthly result yours: profit paid in, losses charged like rent. Buying when trailing profit is high means paying for the past; buying a cheap kitchen that is losing money means funding its losses until it turns. The menu price is your lever, and it cuts both ways: raising it earns more per box but sends customers to cheaper kitchens, so a rival nearby is what makes a price rise a decision rather than free margin.</p>
		</div>
		<div class="card">
			<h3>When to buy a kitchen</h3>
			<p>Prices cycle per sector, and the market pays less than it charges: a kitchen bought and sold in one month loses the spread. The market shows recent history, not the rule, so the question is whether this sector is below or above its usual multiple right now. Buying cheap and holding through the cycle is the play; chasing a sector at its peak is how a profitable kitchen becomes a bad deal.</p>
		</div>
		<div class="card">
			<h3>What to insure against</h3>
			<p>Insurance is a monthly premium against tow fees and fines, and a guarantee trades a bigger reward for a bigger penalty on one order. Both are bets: cover pays for itself only if the bad outcome actually happens, and a guarantee only if you can honour it. Take cover before an announced disruption, and promise deliveries on routes you have already planned.</p>
		</div>
		<div class="card">
			<h3>When to stop</h3>
			<p>Every company eventually hits the wall. Retiring while the business is healthy locks in the score; playing on risks the cash term and, in a standard run, bankruptcy.</p>
		</div>
	</div>
</section>

<section aria-labelledby="styles">
	<h2 id="styles">Playstyles to try</h2>
	<p>Each is a coherent answer to the trade-offs above. None is best everywhere; trying them is how you learn a city.</p>
	<div class="table-wrap">
		<table>
			<thead><tr><th scope="col">Style</th><th scope="col">The idea</th><th scope="col">Where it shines</th><th scope="col">Where it breaks</th></tr></thead>
			<tbody>
				<tr><th scope="row">Careful operator</th><td>Refuse anything doubtful, keep a large runway, borrow little.</td><td>High reliability, strong district pay, rarely in danger.</td><td>Grows slowly; leaves demand and score on the table.</td></tr>
				<tr><th scope="row">Sprinter</th><td>Climb tiers as fast as possible, borrow to buy capacity, retire early.</td><td>Large tier term while pressure is still low.</td><td>Interest and fixed costs can outrun income before the payoff.</td></tr>
				<tr><th scope="row">Margin hawk</th><td>Small fleet, energy-aware assignment, batch whenever possible, sell idle vehicles.</td><td>High profit per vehicle and a long runway.</td><td>Thin capacity at peaks and when large orders arrive.</td></tr>
				<tr><th scope="row">Volume maximiser</th><td>Big fleet, take nearly everything.</td><td>Many deliveries and fast tier requirements.</td><td>Wages and energy balloon; failures erode pay and satisfaction.</td></tr>
				<tr><th scope="row">Network builder</th><td>Invest in depots, hubs and chargers; move cargo through transfers.</td><td>Large, sprawling cities and late-game bulk.</td><td>Heavy upfront spending and monthly rent before it pays back.</td></tr>
				<tr><th scope="row">Contract hunter</th><td>Shape the fleet around the most lucrative contracts each month.</td><td>Big bonuses when the fleet is reliable.</td><td>Penalties stack when a bet fails.</td></tr>
			</tbody>
		</table>
	</div>
</section>

<section aria-labelledby="experiments">
	<h2 id="experiments">Running fair experiments</h2>
	<ul>
		<li><strong>Same seed, different brief.</strong> Two runs on the same city and seed differ only by their decisions, so comparing them isolates the strategy.</li>
		<li><strong>Relaxed mode</strong> removes bankruptcy, which makes it a safe place to try an aggressive style and see how far it scales.</li>
		<li><strong>Replays and analytics</strong> show where a run turned: the month the runway collapsed, the tier where expiries jumped, the vehicle that never paid for itself.</li>
	</ul>
</section>
