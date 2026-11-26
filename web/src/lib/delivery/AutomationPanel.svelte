<script lang="ts">
	import type { Snapshot } from './api';
	import { validateRule, type RuleDraft, type AutomationPrices } from './operations';
	import Panel from './Panel.svelte';
	let { snap, prices, loading, disabled, onBuy, onSave, onDelete, onReorder }: {
		snap: Snapshot; prices: AutomationPrices | null; loading: boolean; disabled: boolean;
		onBuy: (license: 'ROUTE_PLANNER' | 'DISPATCHER') => void;
		onSave: (rule: RuleDraft) => Promise<void>; onDelete: (id: string) => void; onReorder: (ids: string[]) => void;
	} = $props();
	const blank = (): RuleDraft => ({ priority: 0, enabled: true, kinds: [], districts: [], maxBoxes: 0, minPay: 0, classes: [], pick: 'NEAREST', autoDecline: false });
	let draft = $state<RuleDraft>(blank());
	let districtText = $state('');
	let classText = $state('');
	let validation = $state<string | null>(null);
	let editing = $state(false);
	const kinds = ['STANDARD', 'BULK', 'EXPRESS', 'COLD', 'SCHEDULED', 'BATCH', 'VIP'];
	function edit(rule?: Snapshot['rules'][number]) {
		draft = rule ? { id: rule.id, priority: rule.priority, enabled: rule.enabled, kinds: [...rule.kinds], districts: [...rule.districts], maxBoxes: rule.maxBoxes, minPay: rule.minPay, classes: [...rule.classes], pick: rule.pick, autoDecline: rule.autoDecline } : { ...blank(), priority: snap.rules.length };
		districtText = draft.districts.join(', '); classText = draft.classes.join(', '); validation = null; editing = true;
	}
	async function save() {
		const rule = { ...draft, districts: districtText.split(',').map(v => v.trim()).filter(Boolean), classes: classText.split(',').map(v => v.trim()).filter(Boolean) };
		validation = validateRule(rule); if (validation) return;
		try { await onSave(rule); editing = false; } catch (e) { validation = String(e); }
	}
	function move(index: number, delta: number) {
		const ids = snap.rules.map(r => r.id); [ids[index], ids[index + delta]] = [ids[index + delta], ids[index]]; onReorder(ids);
	}
</script>
<Panel title="Automation" summary="Licences and dispatcher policies">
	{#if validation && !editing}<p role="alert" class="p-3 text-sm text-[var(--db-danger)]">{validation}</p>{/if}
	<div class="min-w-0 space-y-3 p-3 text-sm">
		{#if loading}<p role="status">Loading licence prices…</p>{:else if !prices}<p class="text-muted">Automation unavailable for this city.</p>{/if}
		{#each [{ key: 'ROUTE_PLANNER' as const, label: 'Route planner', price: prices?.route_planner_price, fee: prices?.route_planner_per_day }, { key: 'DISPATCHER' as const, label: 'Dispatcher', price: prices?.dispatcher_price, fee: prices?.dispatcher_per_day }] as license}
			<div class="flex flex-wrap items-center justify-between gap-2"><span>{license.label}<small class="block text-muted">{license.price === undefined ? 'Not configured' : `$${license.price} + $${license.fee}/day`}</small></span>
				{#if snap.licenses.includes(license.key)}<span>Owned</span>{:else}<button class="min-h-11 rounded border border-edge px-3" disabled={disabled || license.price === undefined || snap.ledger.money < license.price || !snap.tiers.some(t => t.applied && t.unlocks.includes(license.key === 'ROUTE_PLANNER' ? 'route_planner' : 'dispatcher')) && snap.tiers.length > 0} onclick={() => onBuy(license.key)}>Buy {license.label}</button>{/if}
			</div>
		{/each}
		<p class="text-xs text-muted">Planner avoids current closures, not traffic or future disruptions. Dispatcher assigns; auto-run drives. Locked licences require their city tier.</p>
		{#if snap.licenses.includes('DISPATCHER')}
			<h3 class="font-semibold">Dispatcher rules (first match wins)</h3>
			{#each snap.rules as rule, i (rule.id)}
				<div class="rounded border border-edge p-2"><div class="flex flex-wrap items-center gap-2"><strong>Rule {i + 1}</strong><label><input type="checkbox" checked={rule.enabled} disabled={disabled} onchange={() => { void onSave({ id: rule.id, priority: rule.priority, enabled: !rule.enabled, kinds: rule.kinds, districts: rule.districts, maxBoxes: rule.maxBoxes, minPay: rule.minPay, classes: rule.classes, pick: rule.pick, autoDecline: rule.autoDecline }).catch((e) => { validation = String(e); }); }} /> Enabled</label>
				<button class="min-h-11 px-2" disabled={disabled || i === 0} onclick={() => move(i, -1)} aria-label={`Move rule ${i + 1} up`}>↑</button><button class="min-h-11 px-2" disabled={disabled || i === snap.rules.length - 1} onclick={() => move(i, 1)} aria-label={`Move rule ${i + 1} down`}>↓</button><button class="min-h-11 px-2 underline" disabled={disabled} onclick={() => edit(rule)}>Edit</button><button class="min-h-11 px-2 underline" disabled={disabled} onclick={() => onDelete(rule.id)}>Delete</button></div>
				<p class="break-words text-xs text-muted">{rule.kinds.join(', ') || 'All kinds'} · {rule.districts.join(', ') || 'All districts'} · {rule.pick} · {rule.assignedThisMonth} assigned / {rule.declinedThisMonth} declined this month</p></div>
			{:else}<p class="text-muted">No rules. Orders remain yours to assign.</p>{/each}
			<button class="min-h-11 rounded border border-edge px-3" disabled={disabled} onclick={() => edit()}>Add rule</button>
			{#if editing}<form class="min-w-0 space-y-3 rounded border border-edge p-3" onsubmit={(e) => { e.preventDefault(); void save(); }}>
				<fieldset disabled={disabled} class="min-w-0 space-y-2"><legend class="font-semibold">{draft.id ? 'Edit rule' : 'New rule'}</legend>
				<fieldset><legend>Kinds (none = any)</legend><div class="flex flex-wrap gap-2">{#each kinds as kind}<label class="flex min-h-11 items-center gap-1 text-xs"><input type="checkbox" value={kind} bind:group={draft.kinds} />{kind}</label>{/each}</div></fieldset>
				<label class="block">Districts, comma separated<input class="db-input w-full min-w-0" bind:value={districtText} /></label>
				<label class="block">Vehicle classes, comma separated<input class="db-input w-full min-w-0" bind:value={classText} /></label>
				<label class="block">Maximum boxes (0 = any)<input class="db-input w-full" type="number" min="0" step="1" bind:value={draft.maxBoxes} /></label>
				<label class="block">Minimum pay<input class="db-input w-full" type="number" min="0" step="1" bind:value={draft.minPay} /></label>
				<label class="block">Choose vehicle<select class="db-input w-full" bind:value={draft.pick}><option value="NEAREST">Nearest</option><option value="LEAST_LOADED">Least loaded</option><option value="MOST_BATTERY">Most battery</option></select></label>
				<label class="flex min-h-11 items-center gap-2"><input type="checkbox" bind:checked={draft.autoDecline} />Automatically decline matching orders</label>
				{#if validation}<p role="alert" class="text-[var(--db-danger)]">{validation}</p>{/if}
				<button class="min-h-11 rounded border border-edge px-3" type="submit">Save rule</button><button class="min-h-11 px-3" type="button" onclick={() => editing = false}>Cancel</button>
				</fieldset></form>{/if}
		{/if}
	</div>
</Panel>
