<svelte:head>
	<title>Privacy Policy · Tesla Road Trip · drbrain</title>
</svelte:head>

<div class="bg-[var(--db-surface)] border-b border-[var(--db-line)]">
	<div class="db-container py-12">
		<p class="text-xs font-bold uppercase tracking-widest text-[var(--db-accent)] mb-4">Privacy</p>
		<h1 class="text-2xl font-semibold text-[var(--db-ink)] tracking-tight mb-4">Privacy Policy</h1>
		<p class="text-lg text-[var(--db-muted)]">
			How Tesla Road Trip handles data for gameplay, AI tooling, and diagnostics.
		</p>
	</div>
</div>

<div class="db-container py-10">
	<div
		class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-6 sm:p-8 space-y-8 text-sm text-[var(--db-muted)] leading-relaxed"
	>
		<section>
			<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-3">Overview</h2>
			<p>
				Tesla Road Trip is an educational game for testing AI agents with GraphQL and MCP tools. We keep data collection
				minimal and use gameplay data only to operate the app.
			</p>
		</section>

		<section>
			<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-3">Data we process</h2>
			<ul class="list-disc pl-5 space-y-2">
				<li>Game sessions, map names, moves, battery state, scores, and timestamps.</li>
				<li>Optional session display names entered by users.</li>
				<li>Basic server logs used for debugging and reliability.</li>
			</ul>
		</section>

		<section>
			<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-3">How data is used</h2>
			<p>
				Session data is used to run gameplay, restore active sessions after restarts, power live dashboards, and support
				AI clients through GraphQL and MCP endpoints.
			</p>
		</section>

		<section>
			<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-3">Third parties</h2>
			<p>
				The app may be action through hosting, tunneling, or AI-client infrastructure. Avoid entering secrets or
				personal information into session names, maps, prompts, or tool calls.
			</p>
		</section>

		<section>
			<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-3">Retention</h2>
			<p>
				Game sessions may be persisted so sessions survive restarts. Old or manually deleted sessions may be removed
				during maintenance.
			</p>
		</section>

		<section>
			<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-3">Contact</h2>
			<p>For privacy questions, open an issue on the project repository or contact the project maintainer.</p>
		</section>
	</div>
</div>
