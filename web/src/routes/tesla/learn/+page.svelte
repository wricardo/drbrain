<script lang="ts">
	import Button from '@drbrain/ui/components/Button.svelte';
	import Hero from '@drbrain/ui/components/Hero.svelte';
	import MapThumb from '$lib/tesla/components/MapThumb.svelte';
	import { terrainGlyph } from '$lib/tesla/directional';
	import { tileClass, type MapLayout } from '$lib/tesla/maps';

	/** The shipped Easy Mode map, used for the worked example. */
	const exampleMap: MapLayout = {
		name: 'Easy Mode',
		description: 'Beginner-friendly layout with more superchargers.',
		gridSize: 10,
		maxBattery: 15,
		startingBattery: 15,
		layout: [
			'BBBBBBBBBB',
			'BRRRRSRRRB',
			'BRPRRRRPRB',
			'BRRRRRRRRB',
			'BSRHHHRRBB',
			'BRRHHHRRBB',
			'BRRRRRRRBB',
			'BRPRRRRPRB',
			'BRRRRSRRRB',
			'BBBBBBBBBB'
		],
		legend: [
			{ key: 'B', value: 'building' },
			{ key: 'H', value: 'home' },
			{ key: 'P', value: 'park' },
			{ key: 'R', value: 'road' },
			{ key: 'S', value: 'supercharger' },
			{ key: 'W', value: 'water' }
		],
		cellConfigs: []
	};

	const tiles: { type: string; name: string; text: string }[] = [
		{ type: 'home', name: 'Home', text: 'Where the car starts. Driving back onto it refills the battery to full.' },
		{ type: 'park', name: 'Park', text: 'Visit every park on the map to win. Driving back over one does nothing extra.' },
		{ type: 'supercharger', name: 'Supercharger', text: 'Refills the battery to full, exactly like home. The car does not start here, but it can end the run here safely.' },
		{ type: 'water', name: 'Water', text: 'Driving into it ends the run. Treat it like a wall you can see.' },
		{ type: 'building', name: 'Building', text: 'Also ends the run. The edge of the map does the same thing.' },
		{ type: 'road', name: 'Road', text: 'A normal cell: one move, one battery. Most of the map is road.' },
		{ type: 'oneway', name: 'One-way road', text: 'Custom maps can put arrows on a road. A move has to be allowed by both the cell you leave and the cell you enter; the wrong way is simply refused and costs no battery.' }
	];

	const firstRun: [string, string][] = [
		['Pick a map', 'Open Maps and press Start on a town. The start dialog lets you turn fog off to see the whole map — do that for your first game.'],
		['Drive', 'Use the arrow keys or the on-screen pad. Every move takes one battery.'],
		['Watch the battery', 'The number at the top is how many moves you have left. Half the puzzle is deciding when to go back to a charger.'],
		['Reset and retry', 'Press R twice (or use the end screen) to start the run over. Each reset is counted, but the town and its parks go back to the beginning.']
	];

	/** The verified tour of Easy Mode: leg, moves, battery at the end of the leg. */
	const tour: [string, string, string][] = [
		['Up the middle column to the charger below the top road', '4', 'Refilled to 15'],
		['Left, then down to the top-left park', '4', '11'],
		['Up, across the top road (passing the charger) and down to the top-right park', '7', 'Refilled on the way; 12 at the park'],
		['Up and left, back to the same charger', '3', 'Refilled to 15'],
		['Down through home to the middle road', '6', 'Refilled twice; 13'],
		['Left to the bottom-left park', '3', '10'],
		['Right along the bottom road to the last park', '5', '5 — won']
	];

	const controls: [string[], string][] = [
		[['↑', '↓', '←', '→'], 'Drive one cell. The on-screen pad works too.'],
		[['R'], 'Reset the run — press twice mid-run, once after it ended.'],
		[['?'], 'Show or hide the keyboard shortcuts.'],
		[['Esc'], 'Close a dialog; the board stays visible.']
	];

	const strategies: [string, string][] = [
		['Use clear corridors', 'Find rows and columns with no obstacles and treat them as highways between parks.'],
		['Charge early', 'Top up before the battery gets critical, and always know the distance to the nearest charger or home.'],
		['Keep a way back', 'A detour is only safe if the battery can still reach a charger. Count the moves back before you take the last park on a loop.'],
		['Don’t scout by crashing', 'Hitting water or a building ends the run. Read the tiles around the car before every move instead of bumping into things.'],
		['Respect one-way roads', 'A move has to be allowed by both the cell you leave and the cell you enter. Plan around the arrows rather than testing them.'],
		['Clear the map in sections', 'Finish one area before moving on, so you never drive across the whole town for a single park.'],
		['Check the preview first', 'The map card shows the whole layout before you start. A minute of looking saves a run.']
	];

	const aiSteps: [string, string][] = [
		['Read what it can see', 'It gets the car’s position, the battery, the parks still left and the tiles around it. In a fog session those nearby tiles are all it knows.'],
		['Plan a leg', 'It picks the next park or charger that the battery can actually reach, and a route that respects one-way roads.'],
		['Drive', 'It moves one cell at a time, or a short batch along a stretch of road it has already checked.'],
		['Recover', 'If a move is refused or the plan falls apart, it re-reads the board, drives to a charger or home, and carries on. If the run ends, it can reset and try a different plan.']
	];
</script>

<svelte:head>
	<title>How it works · Tesla Road Trip · drbrain</title>
	<meta
		name="description"
		content="The Tesla Road Trip manual for players: what every tile does, how the battery shapes the route, the controls, and a worked tour of the Easy Mode map that visits all four parks."
	/>
</svelte:head>

<Hero
	label="Tesla Road Trip manual"
	title="How Tesla Road Trip"
	accent="works"
	description="One car, one battery and a town full of parks. Learn what every tile does, how the battery decides the route, then follow a small town from the front door to the last park."
	image="/art/tesla.webp"
>
	<Button href="/tesla/maps">Browse maps <span aria-hidden="true">→</span></Button>
	<Button href="#example" variant="secondary">See a worked example</Button>
</Hero>

<section id="game" aria-labelledby="game-h">
	<h2 id="game-h">The game</h2>
	<p>
		You start at home with a full battery and a map of roads, parks, chargers, water and buildings. Visit every park
		before the battery runs out. Chargers and home refill it, so the real puzzle is not the shortest line between
		parks: it is a tour where every detour still has enough charge to get back.
	</p>
	<p>
		Drive the car yourself with the arrow keys, or hand a session to an AI and watch it plan. Either way, a run ends
		the moment the last park is visited — or the moment the car crashes or runs dry.
	</p>

	<h3>Your first run</h3>
	<div class="cards">
		{#each firstRun as [title, desc], i}
			<div class="card">
				<h3>{i + 1}. {title}</h3>
				<p>{desc}</p>
			</div>
		{/each}
	</div>
</section>

<section id="example" aria-labelledby="example-h">
	<h2 id="example-h">A worked example</h2>
	<p>
		<strong>Easy Mode</strong> is a 10 × 10 town with 15 battery, four parks, three chargers and a home block in the
		middle. The car starts at the bottom-right corner of home and every move costs one battery.
	</p>
	<div class="mt-4 grid gap-4 sm:grid-cols-[minmax(0,18rem)_minmax(0,1fr)] sm:items-start">
		<MapThumb map={exampleMap} label="Easy Mode map: 10 by 10, four parks, three chargers and a home block in the middle" />
		<div class="prose-block">
			<p>
				The tempting route is to sweep around the outside. It doesn’t work: the gaps between parks are longer than
				15 battery. The tour that does work keeps returning to the middle column and the charger on it.
			</p>
			<p class="callout">
				Top up above home, take the two top parks, come back to the same charger, then run down the middle to the
				two bottom parks. The whole trip is <strong>32 moves</strong> and finishes with <strong>5 battery</strong>
				left — not because it is short, but because every leg ends near a charger.
			</p>
		</div>
	</div>

	<h3>What happens</h3>
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th scope="col">Leg</th><th scope="col">Moves</th><th scope="col">Battery</th></tr>
			</thead>
			<tbody>
				{#each tour as [leg, moves, battery]}
					<tr>
						<th scope="row" class="font-semibold text-body">{leg}</th>
						<td>{moves}</td>
						<td>{battery}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
	<p class="callout">
		The spare battery at the end is the lesson: the fastest-looking route is not the one that wins. Read the town,
		place the charge stops first, and the line between them mostly draws itself.
	</p>
</section>

<section id="tiles" aria-labelledby="tiles-h">
	<h2 id="tiles-h">Tiles</h2>
	<p>Every cell on the map is one tile. Most are road; the rest are what make each town a different problem.</p>
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th scope="col">Tile</th><th scope="col">Glyph</th><th scope="col">What it does</th></tr>
			</thead>
			<tbody>
				{#each tiles as tile}
					<tr>
						<th scope="row" class="whitespace-nowrap font-semibold text-body">
							<span
								class="mr-2 inline-flex h-5 w-5 items-center justify-center rounded-[3px] align-middle text-[10px] leading-none font-bold {tileClass(tile.type)} {tile.type === 'home' || tile.type === 'water'
									? 'text-white'
									: 'text-orange-500'}"
								aria-hidden="true">{tile.type === 'oneway' ? '→' : terrainGlyph(tile.type)}</span
							>{tile.name}
						</th>
						<td class="whitespace-nowrap font-mono text-xs">{tile.type === 'oneway' ? '→ ← ↑ ↓' : ''}</td>
						<td>{tile.text}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
</section>

<section id="rules" aria-labelledby="rules-h">
	<h2 id="rules-h">Rules</h2>
	<ul>
		<li><strong>Every move costs 1 battery.</strong> Landing on home or a supercharger refills the battery to full, even if the move that got you there emptied it.</li>
		<li><strong>Running dry ends the run.</strong> If the battery reaches 0 and the car is not on a home or charger, the game is over.</li>
		<li><strong>Crashing ends the run.</strong> Driving into water, a building or the edge of the map stops the game immediately. The crash itself costs no battery, but there is no undo — only a reset.</li>
		<li><strong>One-way roads can refuse a move.</strong> Moving against an arrow does nothing: the car stays put, no battery is spent, and the game continues.</li>
		<li><strong>Visit every park to win.</strong> The run ends the moment the last park is reached; the score is the number of parks visited.</li>
		<li><strong>One run, one direction.</strong> A run also ends if it spends more attempts than twice the number of cells on the map, so you cannot drive in circles forever. Refused moves count towards that cap.</li>
		<li><strong>Fog hides the town.</strong> In a fog session you only see the cells near the car; the rest of the map is discovered as you drive.</li>
	</ul>
	<p class="callout">
		Battery is the clock. Every decision is really “can I still get to a charger?” — parks are just where the clock
		gets paid.
	</p>
</section>

<section id="controls" aria-labelledby="keys-h">
	<h2 id="keys-h">Controls</h2>
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th scope="col">Key</th><th scope="col">Action</th></tr>
			</thead>
			<tbody>
				{#each controls as [keys, action]}
					<tr>
						<td class="whitespace-nowrap">
							{#each keys as k}
								<kbd class="mr-1 inline-flex h-6 min-w-6 items-center justify-center rounded-md border border-[var(--db-line)] bg-[var(--db-surface)] px-1.5 font-mono text-xs">{k}</kbd>
							{/each}
						</td>
						<td>{action}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
	<p>
		On the play screen, an arrow on the pad turns red with a warning when the tile in that direction would end the
		run: water, a building or the edge of the map. In fog sessions it only warns about tiles the car can currently
		see, so a quiet arrow is not a promise.
	</p>
</section>

<section id="tips" aria-labelledby="tips-h">
	<h2 id="tips-h">Tips</h2>
	<div class="cards">
		{#each strategies as [title, desc]}
			<div class="card">
				<h3>{title}</h3>
				<p>{desc}</p>
			</div>
		{/each}
	</div>
</section>

<section id="ai" aria-labelledby="ai-h">
	<h2 id="ai-h">Playing with an AI</h2>
	<p>
		Any session can be handed to an AI. It plays the same game you do — same battery, same roads, same crashes — and
		you can watch every move on the play screen. A run goes through four moves.
	</p>
	<div class="cards">
		{#each aiSteps as [title, desc], i}
			<div class="card">
				<h3>{i + 1}. {title}</h3>
				<p>{desc}</p>
			</div>
		{/each}
	</div>

	<h3>Hand over a session</h3>
	<p>
		Open a session and use the <strong>“Play with an AI”</strong> card: it copies a prompt with that session’s id and
		the exact calls to read the car and move it. Paste it into an AI chat that can make web requests and it takes the
		wheel. The play screen shows the resets, so you can see when it is starting over.
	</p>
	<p>
		Fog is the interesting version of this. With fog on, the AI only sees a few cells around the car, so it has to
		explore instead of planning the whole tour up front — a much better test of how it recovers. The full map is locked
		behind a password shown to the session owner, for people who want to see what the AI is missing.
	</p>
	<p>
		People who write their own agents can read the full rules in
		<a href="/tesla/llms.txt" target="_blank" rel="noreferrer" class="db-text-link">llms.txt</a>.
	</p>
	<p class="mt-4"><Button href="/tesla/maps">Pick a town <span aria-hidden="true">→</span></Button></p>
</section>
