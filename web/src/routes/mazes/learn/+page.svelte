<script lang="ts">
	import Button from '@drbrain/ui/components/Button.svelte';
	import Hero from '@drbrain/ui/components/Hero.svelte';
	import AiPromptCard from '@drbrain/ui/components/AiPromptCard.svelte';
	import Cookie from '@drbrain/ui/components/Cookie.svelte';
	import MiniGrid from '$lib/mazes/components/MiniGrid.svelte';
	import { pageTitle } from '$lib/mazes/brand';
	import { PORTAL_COLORS } from '$lib/mazes/tower';
	import { buildGenericPrompt } from '$lib/mazes/prompt';
	import { SHORTCUTS } from '$lib/mazes/shortcuts';

	const origin = typeof window !== 'undefined' ? window.location.origin : '';
	const genericPrompt = $derived(buildGenericPrompt(origin));

	/** The shipped Ladder map: three short floors joined by stairs. */
	const example = {
		name: 'Ladder',
		levels: [
			['Sooo.', '...o.', '...oU', '.....', '.....'],
			['.U...', '.o...', '.oooD', '.....', '.....'],
			['.D...', '.o...', '.ooo.', '...o.', '...F.']
		]
	};

	const tiles: { glyph: string; name: string; text: string; swatch: string }[] = [
		{ glyph: 'o', name: 'Stone', text: 'Walkable floor. Almost everything you can stand on is stone.', swatch: 'background: var(--board-wall); color: var(--board-start-ink)' },
		{ glyph: '.', name: 'Void', text: 'Empty space. You cannot enter it, and the edge of a level blocks you the same way.', swatch: 'background: var(--board-tile-a)' },
		{ glyph: 'S', name: 'Start', text: 'Where the miner begins, always on the bottom level. Reset brings you back here.', swatch: 'background: var(--board-start); color: var(--board-start-ink)' },
		{ glyph: 'F', name: 'Finish', text: 'The cookie, always on the top level. Stepping on it wins the game.', swatch: 'background: #d9a066; color: #4a2c12' },
		{ glyph: '▲', name: 'Stairs up', text: 'A blue stamp. Stepping on it lifts you to the same spot one level up, where you land on the paired ▼.', swatch: 'background: var(--board-wall); color: var(--board-up)' },
		{ glyph: '▼', name: 'Stairs down', text: 'A red stamp. Stepping on it drops you to the same spot one level down, where you land on the paired ▲.', swatch: 'background: var(--board-wall); color: var(--board-down)' },
		{ glyph: '1–9', name: 'Portal', text: 'A coloured ring with a digit. Each digit appears exactly twice in the tower, always on the same level; stepping on one sends you to its twin. Only stairs change level.', swatch: 'background: var(--board-wall-edge); color: #3b82f6' },
		{ glyph: 'a–c', name: 'Key', text: 'Walk over it to pick it up; it stays with you for the rest of the run. One key opens every door with the same letter, on any floor, for good. The keyring under the tower shows what you hold.', swatch: 'background: var(--board-lock-a); color: var(--board-lock-a-ink)' },
		{ glyph: 'A–C', name: 'Door', text: 'A shut door is a wall: walking into it does nothing and costs no move. Once you hold its key it opens for good, and every door with that letter opens with it. Doors and their keys share a colour.', swatch: 'background: var(--board-lock-a); color: var(--board-lock-a-ink)' }
	];

	const firstRun: [string, string][] = [
		['Pick a tower', 'Open Mazes and start on an easy map. Map cards preview only the first floor — the rest is for you to discover.'],
		['Step', 'Use the arrow keys or WASD, tap the d-pad, or click a tile next to the miner. One step is one move.'],
		['Change floors', 'Walk onto a ▲ to climb and a ▼ to drop. Portals hop you across the floor you are on.'],
		['Reset and retry', 'Press R to go back to the start. Your attempts and best move count are kept.']
	];

	/** The verified route through Ladder: 17 moves. */
	const tour: [string, string, string, string][] = [
		['1', 'Right ×3, down ×2, right ×1', '6', 'The staircase at the far right'],
		['2', 'Land on stairs down, left ×3, up ×2', '5', 'The staircase at the top left'],
		['3 (top)', 'Land on stairs down, down ×2, right ×2, down ×2', '6', 'The cookie']
	];

	const controls: [string[], string][] = [
		[['←', '↑', '↓', '→'], SHORTCUTS[0][1]],
		[['W', 'A', 'S', 'D'], SHORTCUTS[1][1]],
		[['R'], SHORTCUTS[2][1]],
		[['?'], SHORTCUTS[3][1]],
		[['Esc'], SHORTCUTS[4][1]],
		[['Click'], 'Step onto a tile next to the miner.']
	];

	const strategies: [string, string][] = [
		['Probe for free', 'A blocked move is not counted, so bumping into a wall to see what is there never costs you.'],
		['Arrival is safe', 'Landing on paired stairs or a portal exit never triggers it. Step off and back on to use it again.'],
		['Stairs are two-way', 'Every ▲ has a ▼ at the same spot one level up, so wherever you can climb you can come back down from the spot you landed on.'],
		['Follow the pipe', 'On a level, a dotted line joins a portal to its twin when both are on it; a “?” badge means the twin is on a level you have not seen yet.'],
		['Use the tower', 'The tower shows every level, START at the bottom, FINISH on top and a “You are here” marker. Click a level you have already visited to look at it again without moving.'],
		['Write the route down', 'On multi-floor maps, note each staircase and portal as you find it. Re-reading your own notes beats re-walking a floor.'],
		['Beat par', 'Par is the shortest possible route. The result dialog compares your moves with it, and the session keeps your best.'],
		['Mind the budget', 'Reaching the move limit without finishing loses the game; reset and plan a shorter route.']
	];

	const aiSteps: [string, string][] = [
		['Read the map card', 'It sees the tower size, the move limit and the first floor. The other floors stay hidden until the miner gets there.'],
		['Explore and take notes', 'Every reply shows the floor the miner is on. The AI records the stairs and portals it finds and builds a map of the tower as it goes.'],
		['Drive', 'It sends one direction at a time, or a short run of moves that stops at the first blocked step.'],
		['Recover and retry', 'If a route fails or the move limit is close, it resets and tries a shorter plan. Attempts and best are kept on the session.']
	];
</script>

<svelte:head>
	<title>{pageTitle('How it works')}</title>
	<meta
		name="description"
		content="The Mazes manual for players: the tiles, the tower of floors, how stairs and portals work, the controls, and a worked route through the three-floor Ladder map."
	/>
</svelte:head>

<Hero
	label="Mazes manual"
	title="How Mazes"
	accent="works"
	description="Climb a tower of maze floors and reach the cookie on the top floor. Learn what every tile does, how stairs and portals move you between floors, then follow a three-floor tower from START to FINISH."
	image="/art/mazes.webp"
>
	<Button href="/mazes">Browse towers <span aria-hidden="true">→</span></Button>
	<Button href="#example" variant="secondary">See a worked example</Button>
</Hero>

<section id="game" aria-labelledby="game-h">
	<h2 id="game-h">The game</h2>
	<p>
		You steer the miner through a tower of floors, one tile per move, from START to the cookie
		<svg viewBox="-16 -16 32 32" class="inline h-5 w-5 align-text-bottom" role="img" aria-label="cookie"><Cookie cx={0} cy={0} /></svg>
		at FINISH. The tower is wrapped in <strong>fog</strong>: you only see the floor you stand on, so you map it by
		exploring. Stairs and portals are how you get between floors. The move limit is finite, and <em>par</em> tells you
		the best possible score.
	</p>
	<p>
		You play with the keyboard, the d-pad or clicks. Any run can also be handed to an AI and watched live — the same
		fog applies to it.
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
		<strong>Ladder</strong> is three small floors joined by a staircase at one end of each. START is at the top-left of
		the bottom floor; the cookie is near the bottom of the top floor.
	</p>
	<div class="cards three mt-4">
		{#each example.levels as rows, i}
			<div class="card">
				<h3>{i + 1 === example.levels.length ? 'Top floor' : i === 0 ? 'Bottom floor' : `Floor ${i + 1}`}</h3>
				<div class="mt-2 max-w-48"><MiniGrid {rows} label={`Ladder, floor ${i + 1}`} /></div>
			</div>
		{/each}
	</div>
	<p class="mt-4">
		The route climbs three times and never backtracks: across the first floor to its staircase, left and up across the
		second, then down and right to the cookie. That is <strong>17 moves</strong> in total.
	</p>

	<h3>What happens</h3>
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th scope="col">Floor</th><th scope="col">Route</th><th scope="col">Moves</th><th scope="col">Where you end</th></tr>
			</thead>
			<tbody>
				{#each tour as [floor, route, moves, end]}
					<tr>
						<th scope="row" class="whitespace-nowrap font-semibold text-body">{floor}</th>
						<td>{route}</td>
						<td>{moves}</td>
						<td>{end}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
	<p class="callout">
		Notice the landing rule: when you arrive on stairs you do <strong>not</strong> bounce to the next floor. The
		staircase only fires when you step onto it, so each hop is one clean move and never chains into another.
	</p>
</section>

<section id="tiles" aria-labelledby="tiles-h">
	<h2 id="tiles-h">Tiles</h2>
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
								class="mr-2 inline-flex h-5 w-5 items-center justify-center rounded-[3px] align-middle text-[10px] leading-none font-bold"
								style={tile.swatch}
								aria-hidden="true">{tile.glyph === '1–9' ? '1' : tile.glyph}</span
							>{tile.name}
						</th>
						<td class="whitespace-nowrap font-mono text-xs">{tile.glyph}</td>
						<td>{tile.text}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
	<p class="mt-3 flex flex-wrap items-center gap-2 text-sm">
		Portal colours:
		{#each Object.entries(PORTAL_COLORS) as [digit, c] (digit)}
			<span
				class="inline-flex h-7 w-7 items-center justify-center rounded-full border-[3px] text-xs font-bold"
				style="border-color: {c.ring}; background: {c.hole}; color: {c.ring}"
				title="{digit}: {c.name}">{digit}</span
			>
		{/each}
	</p>
</section>

<section id="rules" aria-labelledby="rules-h">
	<h2 id="rules-h">Rules</h2>
	<h3>Fog of the tower</h3>
	<ul>
		<li>The board shows <strong>only the floor you stand on</strong>. Nothing about the other floors is shown — not even to spectators — until the miner gets there.</li>
		<li>START is always on the <strong>bottom</strong> floor and FINISH on the <strong>top</strong> one, as the tower beside the board shows. The map card on the home page previews only the first floor.</li>
		<li>The page remembers the floors the miner has visited. Click one in the tower to look at it again; it is dimmed and labelled <em>remembered</em>. Reloading the page forgets them.</li>
	</ul>
	<h3>Moves, stairs, portals and limits</h3>
	<ul>
		<li>Every successful move is counted. A move into void or off the edge is <strong>blocked</strong>: nothing changes and it is <strong>not counted</strong>.</li>
		<li>Taking stairs or a portal is still one move. The tile you stepped on and the tile you land on are both added to your trail.</li>
		<li>Arriving on stairs or a portal does <strong>not</strong> trigger it. Step off and back on to use it again. Effects never chain into a second hop on the same move.</li>
		<li>You <strong>win</strong> when you step on FINISH, even on the very last allowed move. If you reach the move limit without finishing, you <strong>lose</strong>. Reset puts you back at the start and keeps your attempts and best score.</li>
		<li><strong>Par</strong> is the length of the shortest winning route, worked out by the game. Your best result so far is shown next to it.</li>
	</ul>
</section>

<section id="controls" aria-labelledby="keys-h">
	<h2 id="keys-h">Controls</h2>
	<p>Keyboard play works anywhere on the play page except while typing in a text field. On touch screens use the d-pad in the Controls panel.</p>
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
		The tower beside the board lists every floor with a “You are here” marker and the START (bottom) and FINISH (top)
		labels. Click a floor you have already visited to look at it again (read-only, marked remembered); the board jumps
		back to the miner on your next move.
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
		Any run can be handed to an AI. It sees exactly what you see — the floor the miner is on, and nothing else — so
		watching it play is also a look at how an agent explores and keeps notes. A run goes through four moves.
	</p>
	<div class="cards">
		{#each aiSteps as [title, desc], i}
			<div class="card">
				<h3>{i + 1}. {title}</h3>
				<p>{desc}</p>
			</div>
		{/each}
	</div>

	<h3>Hand over a run</h3>
	<p>
		Open a session and use the <strong>“Play with an AI”</strong> card: the copied prompt includes the session id, the
		floor the miner is on and the exact calls to move it. Paste it into an AI chat that can make web requests and it
		takes over; you can still watch every move. The generic prompt below lets an agent pick a tower and start its own
		run.
	</p>
	<div class="mt-3">
		<AiPromptCard
			prompt={genericPrompt}
			title="Prompt for any AI agent"
			blurb="Paste it into an AI chat that can make web requests. It will read the rules, create a session and play to win."
		/>
	</div>
	<p class="mt-3">
		People who write their own agents can read the full rules in
		<a href="/mazes/llms.txt" target="_blank" rel="noreferrer" class="db-text-link">llms.txt</a>.
	</p>
	<p class="mt-4"><Button href="/mazes">Pick a tower <span aria-hidden="true">→</span></Button></p>
</section>
