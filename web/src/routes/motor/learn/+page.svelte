<script lang="ts">
	import Button from '@drbrain/ui/components/Button.svelte';
	import Hero from '@drbrain/ui/components/Hero.svelte';
	import AiPromptCard from '@drbrain/ui/components/AiPromptCard.svelte';
	import Cookie from '@drbrain/ui/components/Cookie.svelte';
	import MiniGrid from '$lib/motor/components/MiniGrid.svelte';
	import { pageTitle } from '$lib/motor/brand';
	import { instructionMeta } from '$lib/motor/instructions';
	import { buildGenericPrompt } from '$lib/motor/prompt';
	import type { Instruction } from '$lib/motor/types';

	const instructions: { ins: Instruction; text: string }[] = [
		{ ins: 'MOVE_FORWARD', text: 'Move one cell in the direction the robot faces. Rocks and the edge of the board stop the move, but the step is still used up. Landing on a treat collects it.' },
		{ ins: 'TURN_LEFT', text: 'Turn 90° counter-clockwise on the spot.' },
		{ ins: 'TURN_RIGHT', text: 'Turn 90° clockwise on the spot.' },
		{ ins: 'CALL_SUB_1', text: 'Go off and run subroutine 1, then come back to the slot after this one. Calls 2 to 10 work the same way on maps that give you that many subs.' },
		{ ins: 'EMPTY', text: 'An empty slot does nothing and costs nothing: the robot skips straight past it.' }
	];

	/** Every layout glyph a map can use, in player language. */
	const tileLegend: [string, string, string][] = [
		['.', 'Floor', 'Plain ground. Nothing happens beyond the move itself.'],
		['#', 'Rock', 'Cannot be entered. The board edge is a wall too.'],
		['*', 'Treat', 'Collect it by moving onto it. Collect every treat to win.'],
		['^ > v <', 'Start', 'Where the robot starts, and which way it faces.'],
		['U D L R', 'Conveyor', 'After you move onto it, you are carried one extra cell in that direction — up, down, left or right — in the same step. If that extra cell is a rock, the board edge or a closed door, you stay put.'],
		['/', 'Slash mirror', 'Arriving turns you 90°: right becomes up, up becomes right, down becomes left, left becomes down.'],
		['\\', 'Backslash mirror', 'Arriving turns you 90° the other way: right becomes down, down becomes right, up becomes left, left becomes up.'],
		['a b c', 'Key', 'Walk over it to pick it up. It opens every matching door for the rest of the run. A key is not needed to win.'],
		['A B C', 'Door', 'Solid like a rock until its key (the same letter, lower case) has been collected.'],
		['1 … 9', 'Portal', 'Each digit appears on exactly two cells. Arriving on one teleports you to its twin in the same step.']
	];

	/** A shipped easy map, used to show a real board, program and trace. */
	const example = {
		name: 'Turn Challenge',
		layout: [
			'..........',
			'........*.',
			'..###.....',
			'..........',
			'..........',
			'..........',
			'..........',
			'..........',
			'.>......*.',
			'..........'
		],
		main: [
			'MOVE_FORWARD', 'MOVE_FORWARD', 'MOVE_FORWARD', 'MOVE_FORWARD',
			'MOVE_FORWARD', 'MOVE_FORWARD', 'MOVE_FORWARD', 'TURN_LEFT', 'CALL_SUB_1'
		] as Instruction[],
		subs: [
			['MOVE_FORWARD', 'MOVE_FORWARD', 'MOVE_FORWARD', 'MOVE_FORWARD', 'CALL_SUB_2'],
			['MOVE_FORWARD', 'MOVE_FORWARD', 'MOVE_FORWARD']
		] as Instruction[][]
	};

	const firstRun: [string, string][] = [
		['Pick a map', 'Start with an easy one. The board shows where the robot begins, which way it faces, and where the treats are.'],
		['Fill the tape', 'Drop instructions into the empty slots: forward, left, right, and calls to the subroutines the map gives you.'],
		['Press Run', 'The robot follows the tape one instruction at a time. Use Step to go slower and Back to rewind a step.'],
		['Fix and retry', 'If the robot gets stuck or the tape runs out, change the program and run it again. Every attempt is kept on the session.']
	];

	const aiSteps: [string, string][] = [
		['Read the board', 'It looks at the layout, where the robot starts, where the treats are, how long each tape is and what limits the map sets.'],
		['Plan the route', 'It turns the route into straight runs and turns, then looks for the parts that repeat.'],
		['Write the program', 'It fills the tape slots, using subroutines when a run repeats. Saving a program puts the robot back at the start.'],
		['Watch and correct', 'It plays the program, sees where the robot ended up, and fixes whatever went wrong before trying again.']
	];

	const strategies: [string, string][] = [
		['Sketch the route first', 'List each straight run and turn from the start to the treats before touching the tape. Patterns are much easier to see on paper than in slots.'],
		['Package what repeats', 'A row, a U-turn or a “walk then turn” unit that appears twice belongs in a subroutine.'],
		['Let subs call subs', 'A subroutine may call a different one (just not one that is already running), so a 3-move sub can feed a 9-move sub, which feeds an 18-move sub.'],
		['Mirror images share a core', 'Left and right versions of a manoeuvre can both call the same inner sub and differ only in the turns around it.'],
		['Walls are free', 'A move into a rock or off the board costs a step but does nothing else, so an over-long run of forward moves is safe when a wall will stop it.'],
		['Let the end of a unit set up the next', 'Design a unit so it leaves the robot facing where the next unit begins, then repeat the unit.'],
		['Use recursion for “until it stops”', 'On recursion maps a sub whose last slot calls itself repeats until a wall, the step limit, the call-depth limit or the win ends it.'],
		['Count your slots', 'Compare the slots you have with the length of the route. If the route is far longer than the slots could ever run without nesting, nesting or recursion is the point of the map.']
	];

	const keys: [string, string][] = [
		['F', 'Move forward'],
		['L / R', 'Turn left / right'],
		['1 2 3 4 5 6 7 8 9 0', 'Call subroutine 1 / 2 / 3 / 4 / 5 / 6 / 7 / 8 / 9 / 10'],
		['Backspace', 'Clear the slot'],
		['Arrow keys', 'Move between slots'],
		['Ctrl+Z / Ctrl+Shift+Z', 'Undo / redo a program edit'],
		['Ctrl+Enter', 'Run, or pause while running'],
		['S (no slot focused)', 'Step once'],
		['B (no slot focused)', 'Go back one step'],
		['R (no slot focused)', 'Reset the robot to the start'],
		['?', 'Show the keyboard shortcuts'],
		['Esc', 'Close a menu or dialog']
	];

	const origin = typeof window !== 'undefined' ? window.location.origin : '';
	const genericPrompt = $derived(buildGenericPrompt(origin));
</script>

<svelte:head>
	<title>{pageTitle('How it works')}</title>
	<meta
		name="description"
		content="The Motor Programming manual for players: how the robot works, what every instruction and tile does, the rules, the controls, and a worked example map you can follow step by step."
	/>
</svelte:head>

<Hero
	label="Motor Programming manual"
	title="How Motor"
	accent="works"
	description="You don't drive the robot — you write it a program. Learn the board, every instruction and the rules, then follow one small map from the first move to the last treat."
	image="/art/motor.webp"
>
	<Button href="/motor">Browse maps <span aria-hidden="true">→</span></Button>
	<Button href="#example" variant="secondary">See a worked example</Button>
</Hero>

<section id="game" aria-labelledby="game-h">
	<h2 id="game-h">The game</h2>
	<p>
		Fill the tape slots with instructions, press <strong>Run</strong>, and watch the robot follow your program one
		instruction at a time. It wins the moment it collects the last treat
		<svg viewBox="-16 -16 32 32" class="inline h-5 w-5 align-text-bottom" role="img" aria-label="treat"><Cookie cx={0} cy={0} /></svg>.
		It is a puzzle about patterns: the tapes are short, so winning is about noticing what repeats and reusing it with
		subroutines. You can build programs with clicks or drag and drop, or hand the same session to an AI and watch it
		play.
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
	<h3>Plan the route first</h3>
	<p>
		Before you fill a slot, trace the robot's path with your eyes or a finger: start, every treat, and the turns
		between them. Then write it as a list of moves — “7 forwards, turn left, 7 forwards” — instead of guessing one
		instruction at a time.
	</p>
	<p>
		That list shows you the shape of the puzzle. If the same chunk of moves shows up twice, that chunk is a
		subroutine, and it only needs writing once. When a map feels impossible, it is usually because the route is longer
		than the tapes and you haven't found the chunk yet.
	</p>
</section>

<section id="example" aria-labelledby="example-h">
	<h2 id="example-h">A worked example</h2>
	<p>
		<strong>Turn Challenge</strong> is one of the shipped easy maps. The robot starts at the bottom left facing right.
		Two treats: one straight ahead, one directly above it.
	</p>
	<div class="mt-4 grid gap-4 sm:grid-cols-[minmax(0,16rem)_minmax(0,1fr)] sm:items-start">
		<div class="max-w-64"><MiniGrid layout={example.layout} label={`${example.name} map`} /></div>
		<div class="prose-block">
			<p>
				The route is: <strong>7 moves right</strong>, <strong>turn left</strong>, then <strong>7 moves up</strong>.
				The main tape has 10 slots and each sub 5, so writing every move on the main tape does not fit — and that is
				the lesson. Seven moves fill most of a tape, and the second run has the same length, so it belongs in a
				subroutine.
			</p>
			<p class="callout">
				The subs are short: four moves, then a call to a second sub that holds the last three. The main tape only
				needs the first run, the turn and one call.
			</p>
		</div>
	</div>

	<h3>Main tape</h3>
	<div class="mt-2 flex flex-wrap gap-1.5" aria-label="Main tape program">
		{#each example.main as ins, i}
			{@const meta = instructionMeta(ins)}
			<span class="flex h-9 w-9 items-center justify-center rounded-md border-2 text-sm font-bold {meta.classes}" title={meta.label} aria-label={`Slot ${i + 1}: ${meta.label}`}>{meta.glyph}</span>
		{/each}
	</div>

	<div class="cards">
		{#each example.subs as tape, s}
			<div class="card">
				<h3>Subroutine {s + 1}</h3>
				<div class="mt-2 flex flex-wrap gap-1.5" aria-label={`Subroutine ${s + 1} program`}>
					{#each tape as ins, i}
						{@const meta = instructionMeta(ins)}
						<span class="flex h-9 w-9 items-center justify-center rounded-md border-2 text-sm font-bold {meta.classes}" title={meta.label} aria-label={`Slot ${i + 1}: ${meta.label}`}>{meta.glyph}</span>
					{/each}
				</div>
			</div>
		{/each}
	</div>

	<h3>What happens</h3>
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th scope="col">Steps</th><th scope="col">Instruction</th><th scope="col">Board</th></tr>
			</thead>
			<tbody>
				<tr><th scope="row">1–7</th><td>Move forward ×7</td><td>Right from the start to the first treat at (8, 8).</td></tr>
				<tr><th scope="row">8</th><td>Turn left</td><td>Now facing up, back toward the second treat.</td></tr>
				<tr><th scope="row">9–12</th><td>Sub 1: move forward ×4</td><td>Up to row 4. Sub 1 then calls sub 2.</td></tr>
				<tr><th scope="row">13–15</th><td>Sub 2: move forward ×3</td><td>Up to (8, 1): the last treat, so the run is won.</td></tr>
			</tbody>
		</table>
	</div>
	<p class="callout">
		Try it on the real board: open the map named <strong>Level 2 - Turn Challenge</strong> and rebuild this program slot by slot. The trace
		above tells you where you should be after each step.
	</p>
</section>

<section id="instructions" aria-labelledby="ins-h">
	<h2 id="ins-h">Instructions</h2>
	<p>Every tape slot holds one instruction. Subroutine calls only appear on maps that give you that many subs.</p>
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th scope="col">Slot</th><th scope="col">Instruction</th><th scope="col">What it does</th></tr>
			</thead>
			<tbody>
				{#each instructions as { ins, text } (ins)}
					{@const meta = instructionMeta(ins)}
					<tr>
						<td><span class="flex h-9 w-9 items-center justify-center rounded-md border-2 font-bold {meta.classes}" aria-hidden="true">{meta.glyph}</span></td>
						<th scope="row" class="font-semibold text-body">{meta.label}{meta.key ? ` (${meta.key})` : ''}</th>
						<td>{text}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
</section>

<section id="tiles" aria-labelledby="tiles-h">
	<h2 id="tiles-h">Board tiles</h2>
	<p>
		Most cells are plain floor, but maps can add tiles that move the robot for you. At most <strong>one</strong> tile
		effect happens per step: a carry, a mirror turn or a teleport — never two in a row. Treats and keys are collected
		on the cell you finish the step on. A step that carries, turns or teleports the robot still costs only one step.
	</p>
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th scope="col">Glyph</th><th scope="col">Tile</th><th scope="col">Effect</th></tr>
			</thead>
			<tbody>
				{#each tileLegend as [glyph, name, text]}
					<tr>
						<td class="whitespace-nowrap font-mono font-semibold text-body"><code>{glyph}</code></td>
						<th scope="row" class="font-semibold text-body">{name}</th>
						<td>{text}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
</section>

<section id="rules" aria-labelledby="rules-h">
	<h2 id="rules-h">Rules</h2>
	<h3>Tapes, steps and limits</h3>
	<ul>
		<li>The <strong>main tape</strong> runs left to right. Each map also gives you 0–10 <strong>subroutine tapes</strong>; slot counts differ per map.</li>
		<li>Every instruction the robot executes (including a blocked move or a call) is one <strong>step</strong>. Empty slots are free.</li>
		<li>
			You <strong>win</strong> when no treats remain — even on the very last allowed step. You <strong>lose</strong> if
			you run out of steps, if the main tape ends with treats left, or if the calls nest deeper than the map allows.
		</li>
		<li>Changing the program puts the robot back at the start. While a run is playing the tapes are locked; pause first.</li>
		<li>
			You can <strong>Step</strong> one instruction at a time, or <strong>Back</strong> one step (key <kbd>B</kbd>) to
			replay backwards. The slot with the solid green ring is the next instruction; a lime ring marks a call that is
			waiting for its subroutine to return; a yellow inner ring shows what just ran.
		</li>
	</ul>
	<h3>Subroutines and recursion</h3>
	<p>
		A call runs that subroutine from its first slot. When the sub reaches its end, the robot returns to the slot right
		after the call and carries on. There is no separate call-stack panel: the rings on the tapes show which tape is
		running and which calls are waiting.
	</p>
	<p>
		On most maps recursion is <strong>not allowed</strong>: a call to the subroutine that is already running, or to
		any subroutine already waiting to return, does nothing — but the step is still used. A sub calling a
		<em>different</em> sub that isn't already running is fine.
	</p>
	<p>
		Maps with a <span class="rounded-full bg-lime-100 px-2 py-0.5 text-xs text-lime-800">recursion</span> badge allow a
		sub to call itself. That lets a tiny program repeat work: for example <code>sub1 = [Forward, Call 1]</code> walks
		forward until something stops it. How deep it can go is set by the map's call-depth limit and by the step limit;
		the last call still counts until the sub finishes.
	</p>
</section>

<section id="controls" aria-labelledby="keys-h">
	<h2 id="keys-h">Controls</h2>
	<p class="mt-2">
		Click a slot (or press Enter on it) to pick an instruction from a menu. Focus a slot (Tab) to use shortcuts.
		Typing an instruction key fills the slot and moves to the next one.
	</p>
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th scope="col">Key</th><th scope="col">Action</th></tr>
			</thead>
			<tbody>
				{#each keys as [k, d]}
					<tr>
						<td><kbd class="rounded border border-[var(--db-line)] bg-[var(--db-surface)] px-1.5 py-0.5 font-mono text-xs">{k}</kbd></td>
						<td>{d}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
	<p>
		You can also drag instructions from the palette to a slot, or drag one slot onto another to swap them. Hold
		Alt/Option to copy instead, hold Shift to reorder within a tape (the slots in between shift over), or drop a slot
		on Erase to clear it.
	</p>
</section>

<section id="tips" aria-labelledby="strat-h">
	<h2 id="strat-h">Tips</h2>
	<div class="cards">
		{#each strategies as [title, desc]}
			<div class="card">
				<h3>{title}</h3>
				<p>{desc}</p>
			</div>
		{/each}
	</div>
	<p class="callout">
		{example.name} is a good first read of the pattern: a long run that repeats is exactly what a subroutine is for.
		Once its trace makes sense, pick the next map and do the same on paper.
	</p>
	<p class="mt-4"><Button href="/motor">Pick a map <span aria-hidden="true">→</span></Button></p>
</section>

<section id="ai" aria-labelledby="ai-h">
	<h2 id="ai-h">Playing with an AI</h2>
	<p>
		You can hand any session to an AI and watch it play. It sees the whole board and tries programs against the same
		rules you do; a run it solves goes through four moves.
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
		Open a session and use the <strong>“Play with an AI”</strong> card: the copied prompt includes that session's map,
		tape lengths and the exact steps to take, so the AI plays the run you are looking at. To let an AI choose its own
		map and start fresh, copy this prompt:
	</p>
	<div class="mt-3">
		<AiPromptCard
			prompt={genericPrompt}
			blurb="Paste it into an AI chat that can make web requests. It will read the rules, start a session and play to win."
		/>
	</div>
	<p class="mt-3">
		People who write their own agents can read the full rules in
		<a href="/motor/llms.txt" target="_blank" rel="noreferrer" class="db-text-link">llms.txt</a>.
	</p>
</section>
