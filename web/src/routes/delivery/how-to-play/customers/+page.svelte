<script lang="ts">
	import { pageTitle } from '$lib/delivery/brand';
</script>

<svelte:head>
	<title>{pageTitle('Customers and reputation')}</title>
	<meta name="description" content="How Delivery measures service: outcome scores, reputation, district pay, customer satisfaction, tips, churn, win-backs and rush hours." />
</svelte:head>

<h1 class="page-title">Customers and reputation</h1>
<p class="lede">
	Every finished order leaves a mark on three records: the city's reputation, its district's service rate and the
	customer's own satisfaction. Together they decide how much future work pays and how much of it arrives.
</p>

<section aria-labelledby="outcomes">
	<h2 id="outcomes">Service outcomes</h2>
	<p>Each order ends in one outcome, and each outcome earns a service score. The usual scores are:</p>
	<div class="table-wrap">
		<table>
			<thead><tr><th scope="col">Outcome</th><th scope="col">Service score</th></tr></thead>
			<tbody>
				<tr><th scope="row">On time</th><td>Full marks</td></tr>
				<tr><th scope="row">Late</th><td>Half marks</td></tr>
				<tr><th scope="row">Declined</th><td>Half marks</td></tr>
				<tr><th scope="row">Expired</th><td>Zero</td></tr>
				<tr><th scope="row">Spoiled</th><td>Zero</td></tr>
			</tbody>
		</table>
	</div>
	<p>Cities can tune these scores. Records are rolling windows of recent outcomes, so a bad spell fades as good work replaces it.</p>
</section>

<section aria-labelledby="reputation">
	<h2 id="reputation">Reputation</h2>
	<p>
		Reputation is the city-wide average service score over a recent window, shown on a star-like scale. It does not set
		pay by itself. It matters because tiers can require a minimum reputation: a company that fails too much stops the city
		from growing, while pressure keeps climbing.
	</p>
</section>

<section aria-labelledby="district-pay">
	<h2 id="district-pay">District pay</h2>
	<p>
		Once district pay is unlocked, each district keeps its own rolling service rate, and every delivery to a customer in
		that district pays a share of its reward:
	</p>
	<p class="formula">pay share = floor + (1 − floor) × district service rate</p>
	<p>
		The floor keeps poorly served districts paying something. A district with no history starts at the city's initial
		rate. Neglecting a district therefore lowers the pay of every future order there; serving it well raises it. Express
		and VIP orders are only offered where district service is good enough.
	</p>
</section>

<section aria-labelledby="satisfaction">
	<h2 id="satisfaction">Customer satisfaction</h2>
	<p>Once satisfaction is unlocked, every customer carries a score from 0 to 100 that starts at a neutral value.</p>
	<ul>
		<li>On-time delivery raises it. Late, declined, expired and spoiled orders lower it, failures most of all.</li>
		<li>It drifts slowly back toward neutral over time.</li>
		<li><strong>Order frequency:</strong> satisfied customers order more often, unhappy ones less often.</li>
		<li><strong>Tips:</strong> an on-time delivery to a customer above neutral earns a tip, larger the happier the customer.</li>
		<li><strong>Churn:</strong> a customer that falls below a threshold stops ordering for a long period, then returns at a modest score.</li>
		<li><strong>Win-back:</strong> a churned customer can be brought back immediately for a fee.</li>
	</ul>
	<p>
		Satisfaction compounds. A well-served neighbourhood orders more, tips more and pays more; a neglected one dries up.
		A churned customer is one fewer source of orders until it returns, which relieves an overloaded fleet and starves a
		growing one.
	</p>
</section>

<section aria-labelledby="rush-hours">
	<h2 id="rush-hours">Rush hours</h2>
	<p>
		Once the calendar is unlocked, each day follows a demand curve. At peaks the city asks for more orders and customers
		re-order sooner; in troughs it is quiet. The next peak is always known in advance. Troughs are when a fleet can
		recharge and reposition; peaks are when capacity, not cash, is the limit. Some vehicle classes may be banned from
		certain districts during peaks.
	</p>
</section>
