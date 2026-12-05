<script lang="ts">
	import Button from '@drbrain/ui/components/Button.svelte';

	let {
		won,
		title,
		detail,
		moves,
		parks,
		totalParks,
		battery,
		maxBattery,
		resets,
		nextMapName = null,
		resetting = false,
		startingNext = false,
		nextError = null,
		onreset,
		onnext,
		onclose
	}: {
		won: boolean;
		title: string;
		detail: string;
		moves: number;
		parks: number;
		totalParks: number;
		battery: number;
		maxBattery: number;
		resets: number;
		nextMapName?: string | null;
		resetting?: boolean;
		startingNext?: boolean;
		nextError?: string | null;
		onreset: () => void;
		onnext: () => void;
		onclose: () => void;
	} = $props();

	let dialog = $state<HTMLDivElement | null>(null);
	$effect(() => {
		dialog?.querySelector<HTMLElement>('[data-variant="primary"]')?.focus();
	});
</script>

<div
	class="fixed inset-0 z-40 flex items-center justify-center bg-black/40 p-4"
	role="presentation"
	onclick={(e) => e.target === e.currentTarget && onclose()}
>
	<div
		bind:this={dialog}
		role="dialog"
		aria-modal="true"
		aria-labelledby="result-title"
		class="relative w-full max-w-md rounded-[var(--db-radius-lg)] bg-[var(--db-surface)] border border-[var(--db-line)] p-6 shadow-[var(--db-shadow-raised)] text-center"
		data-testid="result-modal"
	>
		<button
			type="button"
			onclick={onclose}
			class="absolute right-4 top-3 text-[var(--db-muted)] hover:text-[var(--db-ink)]"
			aria-label="Close and keep the board visible">✕</button
		>
		<h2 id="result-title" class="text-2xl font-semibold {won ? 'text-[var(--db-success)]' : 'text-[var(--db-danger)]'}">
			{title}
		</h2>
		<p class="mt-2 text-sm text-[var(--db-muted)]">{detail}</p>
		<dl class="mt-5 grid grid-cols-4 gap-2 text-center">
			<div class="rounded-[var(--db-radius)] bg-[var(--db-page)] px-2 py-2">
				<dt class="text-[11px] text-[var(--db-muted)]">Parks</dt>
				<dd class="text-base font-medium text-[var(--db-ink)]">
					{parks} / {totalParks}
				</dd>
			</div>
			<div class="rounded-[var(--db-radius)] bg-[var(--db-page)] px-2 py-2">
				<dt class="text-[11px] text-[var(--db-muted)]">Moves</dt>
				<dd class="text-base font-medium text-[var(--db-ink)]">{moves}</dd>
			</div>
			<div class="rounded-[var(--db-radius)] bg-[var(--db-page)] px-2 py-2">
				<dt class="text-[11px] text-[var(--db-muted)]">Battery</dt>
				<dd class="text-base font-medium text-[var(--db-ink)]">
					{battery} / {maxBattery}
				</dd>
			</div>
			<div class="rounded-[var(--db-radius)] bg-[var(--db-page)] px-2 py-2">
				<dt class="text-[11px] text-[var(--db-muted)]">Resets</dt>
				<dd class="text-base font-medium text-[var(--db-ink)]">{resets}</dd>
			</div>
		</dl>
		<div class="mt-6 flex flex-wrap justify-center gap-2">
			<Button variant="primary" onclick={onreset} disabled={resetting}>{resetting ? 'Resetting…' : 'Try again'}</Button>
			<Button
				variant="secondary"
				onclick={onnext}
				disabled={!nextMapName || startingNext}
				title={nextMapName ? `Start a new session on ${nextMapName}` : 'No other map available'}
				>{startingNext ? 'Starting…' : 'Next map'}</Button
			>
			<Button variant="secondary" href="/tesla/maps">All maps</Button>
		</div>
		{#if nextMapName}
			<p class="mt-3 text-xs text-[var(--db-muted)]">Next map: {nextMapName}</p>
		{/if}
		{#if nextError}
			<p class="mt-2 text-xs text-[var(--db-danger)]">{nextError}</p>
		{/if}
	</div>
</div>
