<script lang="ts">
	import type { Snippet } from 'svelte';
	/**
	 * Header for every inner page of a game (maps, sessions, leaderboard...).
	 * Title is a noun, description is one sentence, actions hold at most one primary button.
	 */
	let { title, description, actions, testid }: { title: string; description?: string; actions?: Snippet; testid?: string } = $props();
</script>

<header class="page-header">
	<div class="text">
		<h1 data-testid={testid}>{title}</h1>
		{#if description}<p>{description}</p>{/if}
	</div>
	{#if actions}<div class="actions">{@render actions()}</div>{/if}
</header>

<style>
	.page-header { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 1rem 1.5rem; }
	h1 { color: var(--db-ink); font-size: clamp(1.6rem, 2.6vw, 2.1rem); line-height: 1.1; font-weight: 690; letter-spacing: -.04em; }
	p { margin-top: .4rem; max-width: 60ch; color: var(--db-muted); line-height: 1.55; }
	.actions { display: flex; flex-wrap: wrap; gap: .6rem; }
</style>
