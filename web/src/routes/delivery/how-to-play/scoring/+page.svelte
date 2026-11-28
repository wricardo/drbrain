<script lang="ts">
	import { pageTitle } from '$lib/delivery/brand';
</script>

<svelte:head>
	<title>{pageTitle('Scoring and run modes')}</title>
	<meta name="description" content="How a Delivery run is scored, the standard and relaxed modes, how runs end, seeds and replays, saving and the leaderboard." />
</svelte:head>

<h1 class="page-title">Scoring and run modes</h1>
<p class="lede">A run is judged by how far the city got and how well the business was run on the way.</p>

<section aria-labelledby="score">
	<h2 id="score">The score</h2>
	<p class="formula">score = tier × 1,000
      + (cash − starting cash + fleet resale value) ÷ 100   (never below zero)
      + on-time percentage × 10</p>
	<ul>
		<li><strong>Tier</strong> is the biggest term: each tier is worth a thousand points. Reaching further outweighs hoarding cash.</li>
		<li><strong>Net worth</strong> counts cash made above the starting balance plus what the fleet would sell for, so turning cash into vehicles does not lower the score. Debt does not make it negative.</li>
		<li><strong>Reliability</strong> is on-time deliveries as a share of every order that finished: late, expired, declined and spoiled all count against it. A perfect record is worth about one tier.</li>
	</ul>
	<p>The score is live during a run and freezes when the run ends.</p>
</section>

<section aria-labelledby="modes">
	<h2 id="modes">Modes</h2>
	<div class="cards">
		<div class="card">
			<h3>Standard</h3>
			<p>The real game. Debt pays interest, and the run ends in bankruptcy if the balance stays below the credit limit after a monthly settlement.</p>
		</div>
		<div class="card">
			<h3>Relaxed</h3>
			<p>A sandbox. No interest and no bankruptcy, so the run never ends unless it is retired. Ranked separately.</p>
		</div>
	</div>
	<p>The mode is chosen when a city is started and never changes.</p>
</section>

<section aria-labelledby="ending">
	<h2 id="ending">How a run ends</h2>
	<ul>
		<li><strong>Bankruptcy</strong> (standard runs only) freezes the score at that moment.</li>
		<li><strong>Retiring</strong> ends the run for good and freezes the score. Because escalation beats every company eventually, the best scores usually come from retiring while the business is still healthy, before a collapse eats the cash term.</li>
	</ul>
	<p>A finished city stays readable for review, replay and analytics, but cannot be changed or resumed.</p>
</section>

<section aria-labelledby="leaderboard">
	<h2 id="leaderboard">The leaderboard</h2>
	<p>
		The <a class="db-text-link" href="/delivery/leaderboard">leaderboard</a> ranks runs by city and mode, optionally for one exact
		seed. Finished runs rank by default; unfinished runs can be included to compare live scores. Only public account names
		are shown.
	</p>
</section>

<section aria-labelledby="seeds">
	<h2 id="seeds">Seeds, replays and saving</h2>
	<ul>
		<li>Every run has a <strong>seed</strong>. The city, the seed and the decisions made determine everything that happens: two runs on the same seed start from the same random draws and grow the same generated districts, so any difference between them comes from the decisions. That makes seeds the fair way to compare two AIs or two strategies.</li>
		<li>Every tick of a run is recorded and can be <a class="db-text-link" href="/delivery/replay">replayed</a> and charted in <a class="db-text-link" href="/delivery/analytics">analytics</a>.</li>
		<li>Runs save automatically. A reloaded city comes back <strong>paused</strong> at the same tick, so nothing ages until the clock is started again.</li>
		<li>Only the holder of a city's owner token, or the account that created it, can change it. Everyone else can watch.</li>
	</ul>
</section>
