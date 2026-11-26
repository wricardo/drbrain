<script lang="ts">
	import type { TierView } from '$lib/delivery/api';
	import Panel from '$lib/delivery/Panel.svelte';
	import Button from '@drbrain/ui/components/Button.svelte';
	import {
		councilCountdown, forcedTierFee, nextTierRule, tierBuyReason, tierRequirements, unlockHelp,
		type ModifierView, type TierRules
	} from './tiers';

	interface Props {
		tiers: TierView[];
		tick: number;
		money: number;
		deliveries?: number;
		reputation?: number;
		creditLimit?: number;
		mode?: string;
		rules?: TierRules | null;
		modifiers?: ModifierView[];
		busy?: boolean;
		runOver?: boolean;
		onBuy?: () => void;
	}

	let {
		tiers, tick, money, deliveries = 0, reputation = 0, creditLimit = 0, mode = 'STANDARD',
		rules = null, modifiers = [], busy = false, runOver = false, onBuy
	}: Props = $props();

	const history = $derived(tiers.filter((tier) => tier.applied));
	const current = $derived(history.at(-1));
	const next = $derived(tiers.find((tier) => !tier.applied));
	const rule = $derived(next ? nextTierRule(next, tiers, rules) : null);
	const requirements = $derived(rule ? tierRequirements(rule, tick, deliveries, reputation) : []);
	const countdown = $derived(next && rule ? councilCountdown(next.councilDueTick, tick, rule.graceTicks) : null);
	const dueIn = $derived(next?.councilDueTick != null ? Math.max(0, next.councilDueTick - tick) : null);
	const creditEnabled = $derived(creditLimit > 0 || Boolean(rules?.creditConfigured && history.some((tier) => tier.unlocks.includes('credit'))));
	const reason = $derived(next ? tierBuyReason(next, {
		money, creditLimit, relaxedCredit: mode === 'RELAXED' && creditEnabled, busy, runOver
	}) : null);
	const dollars = (value: number) => `$${value.toLocaleString('en-US')}`;
</script>

{#snippet unlocks(tier: TierView)}
	{#if tier.unlocks.length}
		<ul class="space-y-2">
			{#each tier.unlocks as mechanic (mechanic)}
				{@const help = unlockHelp(mechanic)}
				<li>
					<a class="db-text-link font-medium" href={help.href}>{help.title}</a>
					<p class="mt-0.5 text-xs text-[var(--db-muted)]">{help.sentence}</p>
				</li>
			{/each}
		</ul>
	{:else}
		<p class="text-xs text-[var(--db-muted)]">No new mechanics at this tier; its city changes still apply.</p>
	{/if}
{/snippet}

<Panel title="City tiers" summary={current ? `Tier ${current.index}` : 'No tiers'}>
	<div class="space-y-4 break-words p-3 text-sm">
		{#if current}
			<section class="tier-card" aria-label="Current tier">
				<p class="db-kicker">Current · Tier {current.index}</p>
				<h3 class="mt-1 font-semibold">{current.title}</h3>
				<p class="mt-1 text-xs text-[var(--db-muted)]">{current.description}</p>
				<div class="mt-3">{@render unlocks(current)}</div>
			</section>
		{/if}
		{#if next}
			<section class="tier-card space-y-3" aria-label="Next tier">
				<header>
					<p class="db-kicker">Next · Tier {next.index}</p>
					<h3 class="mt-1 font-semibold">{next.title}</h3>
					<p class="mt-1 text-xs text-[var(--db-muted)]">{next.description}</p>
				</header>
				<div>
					<h4 class="mb-2 text-xs font-semibold">Unlocks</h4>
					{@render unlocks(next)}
				</div>
				<p class="font-semibold">Licence {dollars(next.licensePrice)}</p>
				<div>
					<h4 class="mb-2 text-xs font-semibold">Requirements</h4>
					<ul class="space-y-1 text-xs">
						{#if current}
							<li class="check met"><span aria-hidden="true">✓</span> <span>Met: tier {current.index} applied</span></li>
						{/if}
						{#each requirements as requirement (requirement.id)}
							<li class="check" class:met={requirement.met}>
								<span aria-hidden="true">{requirement.met ? '✓' : '○'}</span>
								<span>{requirement.met ? 'Met' : 'Needed'}: {requirement.label} {requirement.target} ({requirement.current} now)</span>
							</li>
						{/each}
						{#if next.eligible}
							<li class="check met"><span aria-hidden="true">✓</span> <span>All tier requirements met</span></li>
						{:else if requirements.length === 0}
							{#each next.unmet as unmet (unmet)}
								<li class="check"><span aria-hidden="true">○</span> <span>Needed: {unmet}</span></li>
							{/each}
						{/if}
					</ul>
				</div>
				<div class="space-y-1 text-xs text-[var(--db-muted)]">
					{#if dueIn !== null}
						<p class="font-medium text-[var(--db-ink)]">Council applies it in {dueIn} tick{dueIn === 1 ? '' : 's'} · tick {next.councilDueTick}</p>
						{#if countdown}
							<progress class="council-progress" value={countdown.elapsed} max={countdown.total} aria-label="Council grace period elapsed"></progress>
						{/if}
					{:else if rule?.graceTicks === 0}
						<p>The council will not force this tier.</p>
					{:else if rule}
						<p>Council countdown starts once requirements are met: {rule.graceTicks} ticks.</p>
					{:else}
						<p>Detailed council rules are unavailable.</p>
					{/if}
					{#if rule && rule.graceTicks > 0}
						<p>Forced expansion fee: <strong>{dollars(forcedTierFee(next.licensePrice, rule.feeShare))}</strong>, charged even if it takes you beyond available credit.</p>
					{/if}
				</div>
				{#if onBuy}
					<Button class="w-full" disabled={Boolean(reason)} aria-describedby="tier-buy-reason" onclick={onBuy}>Buy licence {dollars(next.licensePrice)}</Button>
					<p id="tier-buy-reason" class="text-xs text-[var(--db-muted)]">
						{reason ?? (mode === 'RELAXED' && creditEnabled ? 'Relaxed credit permits this purchase without a borrowing limit.' : `${dollars(money + creditLimit)} available including credit.`)}
					</p>
				{:else}
					<p class="text-xs text-[var(--db-muted)]">Only the session owner can buy a tier licence.</p>
				{/if}
			</section>
		{:else if tiers.length}
			<p class="text-xs text-[var(--db-muted)]">All available tiers are open.</p>
		{:else}
			<p class="text-xs text-[var(--db-muted)]">This city has no tier ladder.</p>
		{/if}
		<section aria-label="Active modifiers">
			<h3 class="mb-2 font-semibold">Active modifiers</h3>
			<ul class="space-y-2">
				{#each modifiers as modifier (modifier.id)}
					<li class="tier-card">
						<div class="flex flex-wrap items-baseline justify-between gap-1">
							<span class="font-medium">{modifier.title}</span>
							<span class="tabular-nums text-xs">{modifier.stacks} stack{modifier.stacks === 1 ? '' : 's'}</span>
						</div>
						<p class="mt-1 text-xs text-[var(--db-muted)]">{modifier.description}</p>
					</li>
				{:else}
					<li class="text-xs text-[var(--db-muted)]">No ascension modifiers yet.</li>
				{/each}
			</ul>
		</section>
		{#if history.length}
			<section aria-label="Tier history">
				<h3 class="mb-2 font-semibold">Tier history</h3>
				<ol class="space-y-2">
					{#each history.toReversed() as tier (tier.id)}
						<li>
							<p class="font-medium">Tier {tier.index} · {tier.title}</p>
							<p class="text-xs text-[var(--db-muted)]">{tier.index === 0 ? 'Starting tier' : tier.forced ? 'Forced by council' : 'Bought'} · tick {tier.appliedTick}</p>
						</li>
					{/each}
				</ol>
			</section>
		{/if}
	</div>
</Panel>

<style>
	.tier-card { min-width: 0; overflow-wrap: anywhere; border: 1px solid var(--db-line); border-radius: 10px; padding: .75rem; background: var(--db-surface); color: var(--db-ink); }
	.check { display: flex; gap: .4rem; color: var(--db-muted); }
	.met { color: var(--db-success); }
	.council-progress { width: 100%; height: .55rem; accent-color: var(--db-accent); }
</style>
