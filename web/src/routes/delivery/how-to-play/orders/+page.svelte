<script lang="ts">
	import { pageTitle } from '$lib/delivery/brand';
</script>

<svelte:head>
	<title>{pageTitle('Orders')}</title>
	<meta name="description" content="How Delivery orders appear, move through their life, get their deadlines and pay, and the rules of every order kind." />
</svelte:head>

<h1 class="page-title">Orders</h1>
<p class="lede">
	Everything the city wants arrives as an order: a customer, an item, a number of boxes, a kitchen to collect from and a
	deadline. Orders are the company's only income and its biggest source of trouble.
</p>

<section aria-labelledby="demand">
	<h2 id="demand">Where orders come from</h2>
	<ul>
		<li><strong>Customers order on their own clock.</strong> Each revealed customer has a cooldown with some randomness. After an order is delivered, expires or is refused, that customer rests before ordering again.</li>
		<li><strong>The city keeps a queue depth.</strong> It aims for a number of open orders proportional to how many customers are revealed. Pressure raises that number, and rush hours raise it further. Only a few orders can appear per tick, each from a different customer.</li>
		<li><strong>The fleet does not create work.</strong> Buying vehicles adds capacity, never demand. Opening districts is what adds demand.</li>
		<li><strong>The kitchen is fixed when the order appears:</strong> the nearest kitchen, by road, that cooks the item.</li>
		<li><strong>The city is never silent.</strong> The first order appears at once, and if nothing is open and nothing is being carried, a new order is raised after a short gap.</li>
	</ul>
	<p class="callout">Demand is designed to outrun supply. Some orders will always go unserved; the skill is choosing which.</p>
</section>

<section aria-labelledby="life">
	<h2 id="life">The life of an order</h2>
	<div class="table-wrap">
		<table>
			<thead><tr><th scope="col">State</th><th scope="col">Meaning</th><th scope="col">What it costs or pays</th></tr></thead>
			<tbody>
				<tr><th scope="row">Pending</th><td>Nobody has it. Its deadline is already running.</td><td>Nothing yet.</td></tr>
				<tr><th scope="row">Assigned</th><td>Reserved for one vehicle, which must collect it at the kitchen.</td><td>Holds space in that vehicle.</td></tr>
				<tr><th scope="row">Picked up</th><td>Aboard the vehicle, on its way to the customer.</td><td>Cannot be refused any more.</td></tr>
				<tr><th scope="row">Done</th><td>Delivered.</td><td>Full pay if on time, reduced pay if late.</td></tr>
				<tr><th scope="row">Expired</th><td>The deadline passed before delivery.</td><td>A cash fine and the worst service score.</td></tr>
				<tr><th scope="row">Declined</th><td>Deliberately refused before pickup.</td><td>No fine, but a partial service score and an unhappier customer.</td></tr>
				<tr><th scope="row">Spoiled</th><td>Cold cargo carried past its safe time.</td><td>Like an expiry: a fine and a failed service score.</td></tr>
			</tbody>
		</table>
	</div>
	<p>
		Pickup and dropoff are automatic: a vehicle standing on the kitchen with a ready, assigned order collects it, and a
		vehicle arriving at the customer with its cargo delivers it. Assignment is never automatic. No order leaves the
		pending queue unless the management gives it to a vehicle.
	</p>
</section>

<section aria-labelledby="capacity">
	<h2 id="capacity">Boxes and capacity</h2>
	<p>
		An order is a number of boxes and every vehicle holds a fixed number. A vehicle may hold several orders at once as
		long as the boxes it carries plus the boxes promised to its other assigned orders fit. An order larger than a vehicle
		can never be given to it. Small orders dominate early; larger sizes and bulk orders arrive as pressure rises, which is
		what eventually makes bigger vehicles necessary.
	</p>
</section>

<section aria-labelledby="deadlines">
	<h2 id="deadlines">Deadlines</h2>
	<p>A deadline is a quote of how long the job should take, with some slack:</p>
	<p class="formula">window = approach tiles × approach slack + delivery tiles × deadline slack + remaining kitchen preparation</p>
	<ul>
		<li><strong>Approach</strong> is the drive to the kitchen; <strong>delivery</strong> is kitchen to customer. Both follow the roads and account for closed streets.</li>
		<li><strong>Deadline slack</strong> comes from pressure and shrinks as the run goes on. <strong>Approach slack</strong> is set by the city and is usually small, so the approach is quoted at about the time it takes. Cities may instead apply the deadline slack to both legs.</li>
		<li>When an order appears, the approach is measured from the depot. When it is <strong>first assigned</strong>, the deadline is re-quoted from the chosen vehicle's position, but only ever extended, never shortened. Later reassignments keep it, so shuffling an order between vehicles cannot buy time.</li>
		<li>The order kind can multiply the window; express in particular is much tighter. Short jobs get a minimum window.</li>
	</ul>
	<p>With a small approach slack, a farther vehicle gets a slightly longer quote, but roughly only the extra ticks it needs, not extra slack.</p>
</section>

<section aria-labelledby="pay">
	<h2 id="pay">What an order pays</h2>
	<p class="formula">reward = item price × reward multiplier × (bulk base + bulk per box × boxes) + distance bonus × delivery tiles</p>
	<ul>
		<li>The reward multiplier follows pressure. The per-box price falls as orders grow, so big orders are good jobs without making small ones worthless.</li>
		<li>The distance bonus pays for the kitchen-to-customer leg only. Driving to the kitchen is never paid, and it burns energy.</li>
		<li>Some kinds multiply the reward; express, cold, scheduled and VIP typically pay a premium.</li>
		<li>On delivery the reward is scaled by the customer's <a class="db-text-link" href="/delivery/how-to-play/customers#district-pay">district pay share</a>, and by an exclusive kitchen contract's bonus where one applies. On time, a happy customer may add a tip.</li>
		<li>Late delivery pays a reduced share of the reward (an express order also loses its premium). No tip.</li>
		<li>Expiry costs a fine equal to a share of the item's price.</li>
	</ul>
</section>

<section aria-labelledby="decline">
	<h2 id="decline">Declining</h2>
	<p>
		Once declining is unlocked, a pending or assigned order may be refused before pickup. Declining has no cash fine,
		but it counts as a partial service failure in the district's record and the score, and it lowers that customer's
		satisfaction. Expiry is worse on every count, so an order that cannot be delivered is cheaper refused than
		abandoned. Orders from a kitchen under an exclusive contract cannot be declined.
	</p>
</section>

<section aria-labelledby="preparation">
	<h2 id="preparation">Kitchen preparation</h2>
	<p>
		Once preparation is unlocked, food takes time. Each kitchen cooks a limited number of orders at once and queues the
		rest, so a busy kitchen's food is ready later. Every order shows the tick its food will be ready. A vehicle that
		arrives early waits on the kitchen and collects the food automatically when it is ready; one that leaves early leaves
		empty. Deadlines include the remaining preparation time.
	</p>
</section>

<section aria-labelledby="kinds">
	<h2 id="kinds">Order kinds</h2>
	<p>Every order has a kind. Only standard orders exist at first; the others appear once their mechanic is unlocked, and become more common as pressure rises.</p>
	<div class="cards">
		<div class="card"><h3>Standard</h3><p>The ordinary order: a few boxes, normal deadline and pay.</p></div>
		<div class="card"><h3>Bulk</h3><p>Many boxes. Only large vehicles can carry the biggest ones. Slightly looser deadline.</p></div>
		<div class="card"><h3>Express</h3><p>A much tighter deadline for premium pay. Late delivery loses the premium and hurts satisfaction more. Offered only where district service is good enough.</p></div>
		<div class="card"><h3>Cold chain</h3><p>Needs an empty vehicle. While aboard, no other cargo and no new assignments for that vehicle. Once collected it must arrive within a safe time or it spoils.</p></div>
		<div class="card"><h3>Scheduled</h3><p>Booked ahead: can be assigned early but not collected before its ready time. Its deadline is a fixed window after that, whoever takes it.</p></div>
		<div class="card"><h3>Batch</h3><p>Several drops from one kitchen to different customers that move as one: one vehicle takes them all. Each drop pays normally, and delivering every drop on time earns a bonus.</p></div>
		<div class="card"><h3>VIP</h3><p>High pay from demanding customers. Offered only to satisfied customers in well-served districts, a few at a time, with bigger effects on satisfaction either way.</p></div>
	</div>
</section>
