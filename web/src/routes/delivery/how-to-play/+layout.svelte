<script lang="ts">
	import '@drbrain/ui/manual.css';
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
