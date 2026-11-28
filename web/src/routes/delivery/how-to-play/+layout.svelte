<script lang="ts">
	import { page } from '$app/state';
	import { manualPages } from '$lib/delivery/manual';

	let { children } = $props();

	const index = $derived(manualPages.findIndex((p) => p.href === page.url.pathname.replace(/\/$/, '')));
	const prev = $derived(index > 0 ? manualPages[index - 1] : null);
	const next = $derived(index >= 0 && index < manualPages.length - 1 ? manualPages[index + 1] : null);
</script>

<div class="db-container py-8">
	<div class="grid gap-8 lg:grid-cols-[15rem_minmax(0,1fr)]">
		<nav aria-label="Delivery manual" class="lg:sticky lg:top-4 lg:self-start">
			<p class="db-kicker mb-2">Delivery manual</p>
			<ul class="flex flex-wrap gap-2 lg:flex-col lg:gap-0.5">
				{#each manualPages as p, i (p.href)}
					<li>
						<a
							href={p.href}
							aria-current={i === index ? 'page' : undefined}
							class="block min-h-11 rounded-full border border-[var(--db-line)] bg-[var(--db-surface)] px-3 py-2.5 text-sm text-muted hover:text-body aria-[current=page]:border-[var(--db-accent)] aria-[current=page]:font-semibold aria-[current=page]:text-[var(--db-accent)] lg:rounded-lg lg:border-transparent lg:bg-transparent lg:py-2 lg:aria-[current=page]:bg-[var(--db-accent-wash)]"
							>{p.title}</a
						>
					</li>
				{/each}
			</ul>
		</nav>

		<article class="manual min-w-0">
			{@render children()}

			{#if prev || next}
				<nav aria-label="Previous and next page" class="mt-12 grid gap-3 sm:grid-cols-2">
					{#if prev}
						<a href={prev.href} class="db-panel block p-4 hover:border-[var(--db-accent)]">
							<span class="text-xs font-semibold tracking-wide text-muted uppercase">Previous</span>
							<span class="mt-1 block font-semibold">{prev.title}</span>
						</a>
					{:else}
						<span></span>
					{/if}
					{#if next}
						<a href={next.href} class="db-panel block p-4 text-right hover:border-[var(--db-accent)]">
							<span class="text-xs font-semibold tracking-wide text-muted uppercase">Next</span>
							<span class="mt-1 block font-semibold">{next.title}</span>
						</a>
					{/if}
				</nav>
			{/if}
		</article>
	</div>
</div>

<style>
	/* Prose rhythm shared by every manual page, so pages stay plain markup. */
	.manual :global(h1.page-title) {
		font-size: clamp(1.9rem, 3vw, 2.6rem);
		font-weight: 700;
		letter-spacing: -0.03em;
		line-height: 1.1;
	}
	.manual :global(p.lede) {
		margin-top: 0.75rem;
		max-width: 68ch;
		color: var(--db-muted);
		font-size: 1.05rem;
		line-height: 1.6;
	}
	.manual :global(section) {
		margin-top: 2.75rem;
		scroll-margin-top: 6rem;
	}
	.manual :global(section > h2) {
		font-size: 1.45rem;
		font-weight: 700;
		letter-spacing: -0.02em;
	}
	.manual :global(h3) {
		margin-top: 1.5rem;
		font-weight: 650;
	}
	.manual :global(section > p),
	.manual :global(section > ul),
	.manual :global(section > ol),
	.manual :global(.prose-block > p),
	.manual :global(.prose-block > ul) {
		margin-top: 0.65rem;
		max-width: 72ch;
		line-height: 1.65;
	}
	.manual :global(section > ul),
	.manual :global(.prose-block > ul) {
		list-style: disc;
		padding-left: 1.25rem;
	}
	.manual :global(section > ol) {
		list-style: decimal;
		padding-left: 1.25rem;
	}
	.manual :global(li + li) {
		margin-top: 0.35rem;
	}
	.manual :global(.cards) {
		margin-top: 1rem;
		display: grid;
		gap: 0.75rem;
	}
	@media (min-width: 640px) {
		.manual :global(.cards) {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
	@media (min-width: 1100px) {
		.manual :global(.cards.three) {
			grid-template-columns: repeat(3, minmax(0, 1fr));
		}
	}
	.manual :global(.card) {
		border: 1px solid var(--db-line);
		border-radius: var(--db-radius);
		background: var(--db-surface);
		padding: 1rem;
	}
	.manual :global(.card > h3) {
		margin-top: 0;
	}
	.manual :global(.card > p),
	.manual :global(.card > ul) {
		margin-top: 0.35rem;
		color: var(--db-muted);
		font-size: 0.925rem;
		line-height: 1.55;
	}
	.manual :global(.card > ul) {
		list-style: disc;
		padding-left: 1.1rem;
	}
	.manual :global(.formula) {
		margin-top: 0.75rem;
		overflow-x: auto;
		border: 1px solid var(--db-line);
		border-radius: var(--db-radius);
		background: var(--db-accent-wash);
		padding: 0.75rem 1rem;
		font-family: var(--db-mono, ui-monospace, monospace);
		font-size: 0.875rem;
		white-space: pre;
	}
	.manual :global(.table-wrap) {
		margin-top: 0.9rem;
		overflow-x: auto;
	}
	.manual :global(.table-wrap table) {
		width: 100%;
		min-width: 34rem;
		text-align: left;
		font-size: 0.9rem;
	}
	.manual :global(.table-wrap th),
	.manual :global(.table-wrap td) {
		padding: 0.5rem 1rem 0.5rem 0;
		vertical-align: top;
	}
	.manual :global(.table-wrap thead th) {
		color: var(--db-muted);
		font-size: 0.72rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}
	.manual :global(.table-wrap tbody tr) {
		border-top: 1px solid var(--db-line);
	}
	.manual :global(.table-wrap tbody td) {
		color: var(--db-muted);
	}
	.manual :global(.callout) {
		margin-top: 1rem;
		max-width: 72ch;
		border-left: 3px solid var(--db-accent);
		background: var(--db-accent-wash);
		border-radius: 0 var(--db-radius) var(--db-radius) 0;
		padding: 0.75rem 1rem;
		line-height: 1.6;
	}
	.manual :global(dl.terms) {
		margin-top: 1rem;
		display: grid;
		gap: 0.9rem;
	}
	.manual :global(dl.terms dt) {
		font-weight: 650;
	}
	.manual :global(dl.terms dd) {
		margin-top: 0.15rem;
		max-width: 72ch;
		color: var(--db-muted);
		line-height: 1.55;
	}
</style>
