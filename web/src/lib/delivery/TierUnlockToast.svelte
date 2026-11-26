<script lang="ts">
	import { untrack } from 'svelte';
	import type { TierView } from './api';
	import { newlyAppliedTiers, unlockHelp } from './tiers';
	import Toast from '@drbrain/ui/components/Toast.svelte';

	let { sessionId, tiers }: { sessionId: string; tiers: TierView[] } = $props();
	let observedSession = '';
	let previous: TierView[] = [];
	let notices = $state<TierView[]>([]);

	$effect(() => {
		if (sessionId === observedSession) {
			const applied = newlyAppliedTiers(previous, tiers);
			if (applied.length) notices = [...untrack(() => notices), ...applied];
		} else {
			notices = [];
		}
		observedSession = sessionId;
		previous = tiers;
	});
</script>

{#each notices as tier (tier.id)}
	<section class="rounded-lg border border-[var(--db-line)] bg-[var(--db-tint)] pb-3" aria-label="Tier unlocked">
		<Toast
			message={`Tier ${tier.index}: ${tier.title} ${tier.forced ? 'was applied by the council' : 'is now open'}. ${tier.description}`}
			onclose={() => notices = notices.filter((notice) => notice.id !== tier.id)}
		/>
		<div class="space-y-2 px-4 text-sm">
			{#each tier.unlocks as mechanic (mechanic)}
				{@const help = unlockHelp(mechanic)}
				<p>{help.sentence} <a class="db-text-link" href={help.href}>Help: {help.title}</a></p>
			{:else}
				<p>This tier’s city changes are now active. <a class="db-text-link" href="/delivery/how-to-play#growth">Help: tiers and growth</a></p>
			{/each}
		</div>
	</section>
{/each}
