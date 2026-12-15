<script lang="ts">
	import { onMount } from 'svelte';
	import { getContextClient } from '@urql/svelte';
	import { unwrap } from '@drbrain/ui/graphql';
	import { describeError } from '@drbrain/ui/errors';
	import Button from '@drbrain/ui/components/Button.svelte';
	import EmptyState from '@drbrain/ui/components/EmptyState.svelte';
	import Skeleton from '@drbrain/ui/components/Skeleton.svelte';
	import { ACCESS_KEYS_QUERY, CREATE_ACCESS_KEY_MUTATION, REVOKE_ACCESS_KEY_MUTATION } from '$lib/account/queries';
	import type { AccessKey, CreateAccessKeyResult } from '$lib/account/types';

	const client = getContextClient();
	const field = 'db-input mt-1';

	let keys = $state<AccessKey[]>([]);
	let loading = $state(true);
	let loadError = $state('');

	let name = $state('');
	let expires = $state('');
	let busy = $state(false);
	let createError = $state('');
	let createdToken = $state<string | null>(null);
	let copied = $state(false);

	let revokeId = $state<string | null>(null);
	let revoking = $state(false);
	let revokeError = $state('');

	async function load() {
		loading = true;
		loadError = '';
		try {
			const data = await unwrap<{ account: { accessKeys: AccessKey[] } }>(client.query(ACCESS_KEYS_QUERY, {}));
			keys = data.account.accessKeys;
		} catch (err) {
			loadError = describeError(err).message || 'Could not load access keys.';
		} finally {
			loading = false;
		}
	}

	onMount(load);

	async function create(e: SubmitEvent) {
		e.preventDefault();
		if (busy || !name.trim()) return;
		let expiresAt: string | null = null;
		if (expires) {
			const when = new Date(expires);
			if (Number.isNaN(when.getTime())) {
				createError = 'Enter a valid expiry time.';
				return;
			}
			expiresAt = when.toISOString();
		}
		busy = true;
		createError = '';
		copied = false;
		try {
			const data = await unwrap<{ account: { createAccessKey: CreateAccessKeyResult } }>(
				client.mutation(CREATE_ACCESS_KEY_MUTATION, { name: name.trim(), expiresAt })
			);
			const result = data.account.createAccessKey;
			keys = [result.accessKey, ...keys];
			createdToken = result.token;
			name = '';
			expires = '';
		} catch (err) {
			createError = describeError(err).message || 'Could not create the access key.';
		} finally {
			busy = false;
		}
	}

	async function copyToken() {
		if (!createdToken) return;
		try {
			await navigator.clipboard.writeText(createdToken);
			copied = true;
		} catch {
			// Clipboard access can be denied; the key is still visible above.
		}
	}

	async function revoke(id: string) {
		if (revoking) return;
		revoking = true;
		revokeError = '';
		try {
			await unwrap(client.mutation(REVOKE_ACCESS_KEY_MUTATION, { id }));
			keys = keys.filter((key) => key.id !== id);
			revokeId = null;
		} catch (err) {
			revokeError = describeError(err).message || 'Could not revoke the access key.';
		} finally {
			revoking = false;
		}
	}

	function formatDate(value: string | null): string {
		return value ? new Date(value).toLocaleString() : 'Never';
	}
</script>

<section class="access-panel db-panel space-y-4" data-testid="access-keys-panel" aria-labelledby="access-keys-title">
	<div>
		<h2 id="access-keys-title" class="text-xl font-bold tracking-tight">Access keys</h2>
		<p class="mt-1 text-sm text-slate-700">Use an access key as <code>Authorization: Bearer &lt;token&gt;</code> in scripts and API clients.</p>
	</div>

	{#if loading}
		<Skeleton label="Loading access keys…" />
	{:else if loadError}
		<p class="text-sm text-rose-700" role="alert" data-testid="access-keys-error">{loadError}</p>
	{:else}
		{#if createdToken}
			<div class="space-y-2 rounded-lg border border-indigo-300 bg-indigo-50 p-3" data-testid="new-access-key" role="status">
				<p class="text-sm font-medium text-indigo-950">Copy this key now. It will not be shown again.</p>
				<code class="block break-all rounded bg-white px-2 py-1 text-sm text-indigo-950" data-testid="new-access-key-token">{createdToken}</code>
				<div class="flex flex-wrap items-center gap-2">
					<Button variant="secondary" onclick={copyToken}>Copy</Button>
					<Button
						variant="quiet"
						onclick={() => {
							createdToken = null;
							copied = false;
						}}>Dismiss</Button
					>
					<span class="text-sm text-emerald-700" role="status" aria-live="polite">{copied ? 'Copied.' : ''}</span>
				</div>
			</div>
		{/if}

		<div class="access-layout">
		<form class="space-y-3" onsubmit={create} data-testid="create-access-key-form">
			<div>
				<label for="ak-name" class="block text-sm font-medium text-indigo-950">Name</label>
				<input id="ak-name" class={field} maxlength="64" required bind:value={name} data-testid="access-key-name" />
			</div>
			<div>
				<label for="ak-expires" class="block text-sm font-medium text-indigo-950">Expires (optional)</label>
				<input id="ak-expires" type="datetime-local" class={field} bind:value={expires} data-testid="access-key-expires" />
			</div>
			<Button type="submit" disabled={busy || !name.trim()}>{busy ? 'Creating…' : 'Create access key'}</Button>
			{#if createError}<p class="text-sm text-rose-700" role="alert" data-testid="create-key-error">{createError}</p>{/if}
		</form>

		<div class="access-existing">
		{#if keys.length === 0}
			<EmptyState title="No access keys" description="Create a key for scripts and API clients." />
		{:else}
			<ul class="space-y-2">
				{#each keys as key (key.id)}
					<li class="rounded-lg border border-slate-200 p-3" data-testid="access-key-row-{key.id}">
						<div class="flex flex-wrap items-start justify-between gap-2">
							<div>
								<p class="font-semibold text-indigo-950">{key.name}</p>
								<p class="text-sm text-slate-600"><code>{key.prefix}…</code></p>
								<p class="text-xs text-slate-600">Created {formatDate(key.createdAt)} · Expires {formatDate(key.expiresAt)} · Last used {formatDate(key.lastUsedAt)}</p>
							</div>
							{#if revokeId !== key.id}
								<Button
									variant="secondary"
									onclick={() => {
										revokeId = key.id;
										revokeError = '';
									}}>Revoke {key.name}</Button
								>
							{/if}
						</div>
						{#if revokeId === key.id}
							<div class="mt-2 space-y-2 rounded-lg border border-rose-300 bg-rose-50 p-3" role="group" aria-label="Confirm revoke {key.name}">
								<p class="text-sm text-rose-900">Revoke “{key.name}”? Requests using it will start failing immediately.</p>
								<div class="flex flex-wrap gap-2">
									<Button onclick={() => revoke(key.id)} disabled={revoking}>{revoking ? 'Revoking…' : 'Revoke key'}</Button>
									<Button
										variant="secondary"
										onclick={() => {
											revokeId = null;
											revokeError = '';
										}}>Cancel</Button
									>
								</div>
								{#if revokeError}<p class="text-sm text-rose-800" role="alert" data-testid="revoke-key-error">{revokeError}</p>{/if}
							</div>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
		</div>
		</div>
	{/if}
</section>

<style>
	.access-panel { padding: clamp(1.15rem, 3vw, 1.7rem); }
	.access-layout { display: grid; grid-template-columns: minmax(0, 0.8fr) minmax(0, 1.2fr); align-items: start; gap: 1.5rem; }
	.access-existing { min-width: 0; }
	@media (max-width: 720px) { .access-layout { grid-template-columns: 1fr; } }
</style>
