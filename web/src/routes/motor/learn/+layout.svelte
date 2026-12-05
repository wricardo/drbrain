<script lang="ts">
	import '@drbrain/ui/manual.css';
	import { onMount } from 'svelte';
	import { manualSections } from '$lib/motor/manual';

	let { children } = $props();

	/** Anchor id of the section currently in view, for the sidebar highlight. */
	let active = $state<string | null>('game');

	onMount(() => {
		const sections = Array.from(document.querySelectorAll<HTMLElement>('article.manual section[id]'));
		if (!sections.length || typeof IntersectionObserver === 'undefined') return;

		const visible = new Map<string, number>();
		const observer = new IntersectionObserver(
			(entries) => {
				for (const entry of entries) {
					const id = entry.target.id;
					if (entry.isIntersecting) visible.set(id, entry.intersectionRatio);
					else visible.delete(id);
				}
				const best = [...visible.entries()].sort((a, b) => b[1] - a[1])[0];
				if (best) active = best[0];
			},
			{ rootMargin: '-20% 0px -55% 0px', threshold: [0, 0.25, 0.5, 1] }
		);
		for (const section of sections) observer.observe(section);
		return () => observer.disconnect();
	});
</script>

<div class="db-container py-8">
	<div class="grid gap-8 lg:grid-cols-[15rem_minmax(0,1fr)]">
		<nav aria-label="Motor Programming manual" class="lg:sticky lg:top-4 lg:self-start">
			<p class="db-kicker mb-2">Motor Programming manual</p>
			<ul class="flex flex-wrap gap-2 lg:flex-col lg:gap-0.5">
				{#each manualSections as s (s.id)}
					<li>
						<a
							href="#{s.id}"
							aria-current={active === s.id ? 'location' : undefined}
							class="block min-h-11 rounded-full border border-[var(--db-line)] bg-[var(--db-surface)] px-3 py-2.5 text-sm text-muted hover:text-body aria-[current=location]:border-[var(--db-accent)] aria-[current=location]:font-semibold aria-[current=location]:text-[var(--db-accent)] lg:rounded-lg lg:border-transparent lg:bg-transparent lg:py-2 lg:aria-[current=location]:bg-[var(--db-accent-wash)]"
							>{s.label}</a
						>
					</li>
				{/each}
			</ul>
		</nav>

		<article class="manual min-w-0">
			{@render children()}
		</article>
	</div>
</div>
