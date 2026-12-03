<script lang="ts">
	import type { RiskView } from '$lib/delivery/api';
	import Panel from '$lib/delivery/Panel.svelte';

	/**
	 * The risk levers.
	 *
	 * Four ways to buy certainty or sell upside, each shown with its cost beside
	 * its benefit: a one-sided control here would be a free upgrade, and the whole
	 * point is that every one of them can be the wrong call. Nothing is
	 * recomputed in the browser — the prices and percentages are the server's.
	 */
	interface Props {
		risk: RiskView;
		/** Districts that can be surged, for the toggles. */
		districts?: string[];
		disabled?: boolean;
		onSetInsurance?: (enabled: boolean) => void;
		onSetSurge?: (district: string, enabled: boolean) => void;
	}

	let { risk, districts = [], disabled = false, onSetInsurance, onSetSurge }: Props = $props();

	function isSurged(name: string): boolean {
		return risk.surgedDistricts.includes(name);
	}
</script>

<Panel title="Risk" summary={risk.insured ? 'insured' : 'no cover'}>
	<ul class="divide-y divide-edge">
		{#if risk.insurance && onSetInsurance}
			<li class="px-3 py-2" data-testid="risk-insurance">
				<label class="flex min-h-11 items-center justify-between gap-2">
					<span class="min-w-0">
						<span class="text-xs text-body">Insurance</span>
						<span class="block text-[11px] text-faint">
							${risk.insurance.premiumPerMonth}/month · covers
							{risk.insurance.coversTows ? 'tows' : ''}{risk.insurance.coversTows && risk.insurance.coversSpoil
								? ' and '
								: ''}{risk.insurance.coversSpoil ? 'spoil fines' : ''}
						</span>
					</span>
					<input
						type="checkbox"
						checked={risk.insured}
						disabled={disabled}
						onchange={(event) => onSetInsurance(event.currentTarget.checked)}
					/>
				</label>
			</li>
		{/if}

		{#if risk.guarantee}
			<li class="px-3 py-2" data-testid="risk-guarantee">
				<span class="block text-xs text-body">Guaranteed delivery</span>
				<span class="block text-[11px] text-faint">
					+{risk.guarantee.bonusPct}% pay on time; a failed promised order (late, expired, spoiled or declined)
					loses {risk.guarantee.satisfactionPenaltyPct}% of its usual satisfaction loss, and an expiry costs
					{risk.guarantee.fineMultiplierPct}% of its normal fine. Set it per order in the orders panel.
				</span>
			</li>
		{/if}

		{#if risk.overtime}
			<li class="px-3 py-2" data-testid="risk-overtime">
				<span class="block text-xs text-body">Rush-hour overtime</span>
				<span class="block text-[11px] text-faint">
					A parked car can be put to work during a peak at
					{risk.overtime.wageMultiplierPct}% of its day's wage.
				</span>
			</li>
		{/if}

		{#if risk.surge && onSetSurge && districts.length > 0}
			<li class="px-3 py-2" data-testid="risk-surge">
				<span class="block text-xs text-body">District surge</span>
				<span class="block text-[11px] text-faint">
					+{risk.surge.payBonusPct}% pay out of a district, at {risk.surge.cooldownPct}% cooldown (fewer orders)
					and a monthly satisfaction cost.
				</span>
				<ul class="mt-1 flex flex-wrap gap-1">
					{#each districts as district (district)}
						<li>
							<label class="flex min-h-11 items-center gap-1 rounded border border-edge px-2 text-[11px]">
								<input
									type="checkbox"
									checked={isSurged(district)}
									disabled={disabled}
									onchange={(event) => onSetSurge(district, event.currentTarget.checked)}
								/>
								{district}
							</label>
						</li>
					{/each}
				</ul>
			</li>
		{/if}
	</ul>
</Panel>
