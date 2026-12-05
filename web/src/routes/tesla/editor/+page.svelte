<script lang="ts">
	import { getContextClient, gql } from '@urql/svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/stores';
	import { onMount } from 'svelte';
	import { directionGlyph, standardDirectionalCellConfigs, directionalChars, terrainGlyph } from '$lib/tesla/directional';
	import uiAuthConfig from '$lib/tesla/config/ui-auth.json';
	import { forgetMapEditKey, getMapEditKey, setMapEditKey, mapSaveErrorMessage } from '$lib/tesla/mapEditKeys';
	import { CLAIM_MAP_MUTATION, MAP_QUERY, MAPS_QUERY, PUBLISH_MAP_MUTATION } from '$lib/tesla/queries';
	import { canEdit, isDraft, mapStatusLabel, type MapStatus } from '$lib/tesla/maps';
	import { account } from '$lib/account/stores/account';
	import Button from '@drbrain/ui/components/Button.svelte';

	type CellType = string;

	interface Config {
		mapId: string;
		name: string;
		description: string;
		builtin?: boolean;
		status?: MapStatus;
		ownedByMe?: boolean;
	}

	type LegendEntry = { key: string; value: string };
	type CellConfigEntry = { key: string; type: string; allowedDirections: string[] };

	interface MapConfig {
		name: string;
		description: string;
		gridSize: number;
		maxBattery: number;
		startingBattery: number;
		layout: string[];
		legend: LegendEntry[];
		cellConfigs: CellConfigEntry[];
	}

	const client = getContextClient();
	const mapQueryPassword = uiAuthConfig.uiMapPassword ?? '';

	const cellLabels: Record<string, string> = {
		R: 'Road',
		H: 'Home',
		P: 'Park',
		S: 'Supercharger',
		W: 'Water',
		B: 'Building',
		'|': 'North/South road',
		'-': 'East/West road',
		'^': 'North-only road',
		v: 'South-only road',
		'>': 'East-only road',
		'<': 'West-only road',
		J: 'North/East turn',
		L: 'North/West turn',
		'7': 'South/East turn',
		r: 'South/West turn'
	};

	const cellClasses: Record<string, string> = {
		R: 'bg-white',
		H: 'bg-red-500 ring-1 ring-red-200 text-white font-bold',
		P: 'bg-emerald-500',
		S: 'bg-yellow-400',
		W: 'bg-blue-400 text-white font-bold',
		B: 'bg-slate-700',
		'|': 'bg-white text-orange-500 font-bold',
		'-': 'bg-white text-orange-500 font-bold',
		'^': 'bg-white text-orange-500 font-bold',
		v: 'bg-white text-orange-500 font-bold',
		'>': 'bg-white text-orange-500 font-bold',
		'<': 'bg-white text-orange-500 font-bold',
		J: 'bg-white text-orange-500 font-bold',
		L: 'bg-white text-orange-500 font-bold',
		'7': 'bg-white text-orange-500 font-bold',
		r: 'bg-white text-orange-500 font-bold'
	};

	// Object keys sort integer-like keys ('7') first, so palette order is explicit.
	const terrainPaletteKeys = ['R', 'H', 'P', 'S', 'W', 'B'];
	const directionalPaletteKeys = ['|', '-', '^', 'v', '>', '<', 'J', 'L', '7', 'r'];
	const terrainTypeByChar: Record<string, string> = { H: 'home', P: 'park', S: 'supercharger', W: 'water' };

	const defaultLegend: LegendEntry[] = [
		{ key: 'R', value: 'road' },
		{ key: 'H', value: 'home' },
		{ key: 'P', value: 'park' },
		{ key: 'S', value: 'supercharger' },
		{ key: 'W', value: 'water' },
		{ key: 'B', value: 'building' }
	];

	let gridSize = $state(10);
	let gridData = $state<CellType[][]>([]);
	let currentTool = $state<CellType>('R');
	let currentCellConfigs = $state<CellConfigEntry[]>(standardDirectionalCellConfigs);
	let configs = $state<Config[]>([]);

	// Form fields
	let mapName = $state('');
	let description = $state('');
	let maxBattery = $state(20);
	let startingBattery = $state(20);

	// Stats
	let parkCount = $state(0);
	let homeCount = $state(0);
	let superchargerCount = $state(0);
	let obstacleCount = $state(0);

	// UI state
	let validationMessage = $state('');
	let validationType = $state<'error' | 'warning' | 'success' | ''>('');
	let isSaving = $state(false);
	let isValidating = $state(false);
	let isLoadingMap = $state(false);
	let isPublishing = $state(false);
	let isClaiming = $state(false);
	let selectedConfigId = $state('');
	let originalMapId = $state('');
	let duplicateSourceId = $state('');
	let isDuplicateMode = $state(false);
	let lastSavedMapId = $state('');
	let hasSavedMap = $state(false);
	/** Lifecycle metadata for the loaded map, kept in step with the server. */
	let loadedStatus = $state<MapStatus>('PUBLISHED');
	let loadedOwnedByMe = $state(false);
	let loadedBuiltin = $state(false);
	const isEditMode = $derived(Boolean(originalMapId));
	const builtinMapIds = $derived(new Set(configs.filter((c) => c.builtin).map((c) => c.mapId)));
	/** Every save and claim needs a signed-in player; the server answers UNAUTHENTICATED otherwise. */
	const signedIn = $derived($account.me !== null);
	const signInNext = $derived($page.url.pathname + $page.url.search);
	/** The one-time token of a legacy ownerless map, if this browser kept it. */
	const legacyEditKey = $derived(originalMapId ? getMapEditKey(originalMapId) : null);
	const editingBuiltin = $derived(isEditMode && (loadedBuiltin || builtinMapIds.has(originalMapId)));
	const ownsLoadedMap = $derived(isEditMode && loadedOwnedByMe);
	const legacyUnowned = $derived(isEditMode && !loadedBuiltin && !loadedOwnedByMe);
	const canEditLoaded = $derived(!isEditMode || canEdit({ builtin: loadedBuiltin, ownedByMe: loadedOwnedByMe }, legacyEditKey));
	const canSaveEdits = $derived(signedIn && canEditLoaded);
	const canPublishMap = $derived(
		isEditMode && !loadedBuiltin && loadedOwnedByMe && isDraft({ status: loadedStatus }) && !isDuplicateMode
	);
	const statusLabel = $derived(isEditMode ? mapStatusLabel({ status: loadedStatus }) : '');

	onMount(async () => {
		initializeGrid(gridSize);
		await loadAvailableConfigs();
		const requestedMap = $page.url.searchParams.get('map');
		const requestedDuplicate = ['1', 'true', 'yes'].includes(($page.url.searchParams.get('duplicate') ?? '').toLowerCase());
		if (requestedMap) {
			if (configs.some((config) => config.mapId === requestedMap)) {
				selectedConfigId = requestedMap;
				await loadSelectedConfig({ duplicate: requestedDuplicate });
			} else {
				validationType = 'error';
				validationMessage = `Could not find map "${requestedMap}". Starting a new map instead.`;
			}
		}
	});

	function suggestDuplicateName(sourceMapID: string) {
		const base = `${sourceMapID}_copy`;
		if (!mapExists(base)) return base;
		let suffix = 2;
		while (mapExists(`${base}_${suffix}`)) suffix++;
		return `${base}_${suffix}`;
	}

	function initializeGrid(size: number) {
		gridSize = size;
		gridData = Array(size)
			.fill(null)
			.map(() => Array(size).fill('R' as CellType));
		updateStats();
	}

	function paintCell(row: number, col: number) {
		gridData[row][col] = currentTool;
		gridData = gridData; // Trigger reactivity
		updateStats();
	}

	function fillGrid(type: CellType) {
		gridData = Array(gridSize)
			.fill(null)
			.map(() => Array(gridSize).fill(type));
		updateStats();
	}

	function clearGrid() {
		if (confirm('Clear all cells to roads?')) {
			fillGrid('R');
		}
	}

	function resizeGrid(event: Event) {
		const select = event.currentTarget as HTMLSelectElement;
		const newSize = parseInt(select.value, 10);
		if (newSize === gridSize) return;
		if (confirm(`Resize grid to ${newSize}x${newSize}? This will clear current data.`)) {
			initializeGrid(newSize);
		} else {
			// Revert the control: the select is not bound, so gridSize still matches gridData.
			select.value = String(gridSize);
		}
	}

	function updateStats() {
		parkCount = 0;
		homeCount = 0;
		superchargerCount = 0;
		obstacleCount = 0;

		for (let row = 0; row < gridSize; row++) {
			for (let col = 0; col < gridSize; col++) {
				const cell = gridData[row][col];
				if (cell === 'P') parkCount++;
				else if (cell === 'H') homeCount++;
				else if (cell === 'S') superchargerCount++;
				else if (cell === 'W' || cell === 'B') obstacleCount++;
			}
		}
	}

	function selectCellType(type: CellType) {
		currentTool = type;
	}

	function displayLabel(cell: CellType) {
		return cellLabels[cell] ?? 'Directional road';
	}

	function displayClass(cell: CellType) {
		return cellClasses[cell] ?? 'bg-white text-orange-500 font-bold';
	}

	function displayGlyph(cell: CellType) {
		if (directionalChars.has(cell)) {
			return directionGlyph(currentCellConfigs.find((entry) => entry.key === cell)?.allowedDirections ?? []);
		}
		return terrainGlyph(terrainTypeByChar[cell] ?? '');
	}

	function resetEditor() {
		selectedConfigId = '';
		originalMapId = '';
		duplicateSourceId = '';
		isDuplicateMode = false;
		lastSavedMapId = '';
		hasSavedMap = false;
		loadedStatus = 'PUBLISHED';
		loadedOwnedByMe = false;
		loadedBuiltin = false;
		mapName = '';
		description = '';
		maxBattery = 20;
		startingBattery = 20;
		currentTool = 'R';
		currentCellConfigs = standardDirectionalCellConfigs;
		initializeGrid(10);
		validationMessage = '';
		validationType = '';
		goto('/tesla/editor', { replaceState: true, noScroll: true });
	}

	function mapExists(mapId: string) {
		return configs.some((config) => config.mapId === mapId);
	}

	function saveAsNameChanged() {
		return mapName.trim() !== '' && mapName.trim() !== originalMapId;
	}

	function validateMap(options: { saveAsNew?: boolean } = {}): boolean {
		const errors: string[] = [];

		if (parkCount === 0) errors.push('At least 1 park required');
		if (homeCount === 0) errors.push('At least 1 home required');
		if (!mapName.trim()) errors.push('Map name is required');
		if (options.saveAsNew && isEditMode && !saveAsNameChanged()) {
			errors.push('Change the map name before using Save as new');
		}
		if (options.saveAsNew && mapName.trim() !== originalMapId && mapExists(mapName.trim())) {
			errors.push('A map with this name already exists');
		}

		if (errors.length > 0) {
			validationType = 'error';
			validationMessage = '❌ Validation Failed:\n' + errors.join('\n');
			return false;
		}

		validationType = 'success';
		validationMessage = '✅ Map is valid and ready to save!';
		return true;
	}

	function buildMapConfig(): MapConfig {
		const layout = gridData.map((row) => row.join(''));
		return {
			name: mapName,
			description,
			gridSize,
			maxBattery,
			startingBattery,
			layout,
			legend: defaultLegend,
			cellConfigs: currentCellConfigs
		};
	}

	/**
	 * Saves the form. Creating always makes a DRAFT owned by the signed-in
	 * player; updating keeps the owner and puts the map back into DRAFT. The
	 * legacy edit key is only sent for an ownerless map this browser created
	 * before accounts existed.
	 */
	async function persistMap(
		targetMapId: string,
		successMessage: string,
		mode: 'create' | 'update'
	): Promise<boolean> {
		if (!signedIn) {
			validationType = 'error';
			validationMessage = '❌ Sign in to save maps. Guest sessions can still play published maps.';
			return false;
		}
		isSaving = true;

		try {
			const CREATE_MAP = gql`
				mutation CreateMap($name: String!, $map: Tesla_GameMapInput!) {
					tesla {
						createMap(name: $name, map: $map) {
							name
							editKey
							builtin
							status
							ownedByMe
						}
					}
				}
			`;

			const UPDATE_MAP = gql`
				mutation UpdateMap($name: String!, $patch: Tesla_GameMapPatchInput!, $editKey: String) {
					tesla {
						updateMap(name: $name, patch: $patch, editKey: $editKey) {
							name
							builtin
							status
							ownedByMe
						}
					}
				}
			`;

			if (mode === 'update') {
				const result = await client
					.mutation(UPDATE_MAP, {
						name: targetMapId,
						patch: buildMapConfig(),
						editKey: legacyUnowned ? legacyEditKey : null
					})
					.toPromise();

				if (result.error) throw result.error;
				const updated = result.data?.updateMap;
				if (updated) {
					loadedStatus = updated.status;
					loadedOwnedByMe = updated.ownedByMe;
					loadedBuiltin = updated.builtin;
				}
			} else {
				const result = await client
					.mutation(CREATE_MAP, { name: targetMapId, map: buildMapConfig() })
					.toPromise();

				if (result.error) throw result.error;
				const created = result.data?.createMap;
				loadedStatus = created?.status ?? 'DRAFT';
				loadedOwnedByMe = created?.ownedByMe ?? true;
				loadedBuiltin = created?.builtin ?? false;

				// The server returns a key only for the legacy transfer path. Keep it
				// if it ever does; ownership no longer depends on it.
				const editKey = created?.editKey as string | undefined;
				if (editKey) setMapEditKey(targetMapId, editKey);
			}

			await loadAvailableConfigs();
			selectedConfigId = targetMapId;
			originalMapId = targetMapId;
			lastSavedMapId = targetMapId;
			hasSavedMap = true;
			validationType = 'success';
			validationMessage = successMessage;
			goto(`/tesla/editor?map=${encodeURIComponent(targetMapId)}`, { replaceState: true, noScroll: true });
			return true;
		} catch (error) {
			validationType = 'error';
			validationMessage = `❌ Error: ${mapSaveErrorMessage(error)}`;
			return false;
		} finally {
			isSaving = false;
		}
	}

	async function saveConfiguration() {
		if (!signedIn) {
			validationType = 'error';
			validationMessage = '❌ Sign in to save maps.';
			return;
		}
		if (!validateMap()) return;
		const targetMapId = isEditMode ? originalMapId : mapName.trim();
		await persistMap(
			targetMapId,
			isEditMode ? 'Draft saved. Publish it when it is ready.' : 'Map created as a draft. Publish it when it is ready.',
			isEditMode ? 'update' : 'create'
		);
	}

	async function saveAsNew() {
		if (!signedIn) {
			validationType = 'error';
			validationMessage = '❌ Sign in to save a copy of this map.';
			return;
		}
		if (!validateMap({ saveAsNew: true })) return;
		await persistMap(mapName.trim(), 'New map saved as a draft.', 'create');
	}

	/**
	 * Saves pending edits (publishing validates the stored map, not the form)
	 * and then moves the draft to PUBLISHED. The server refuses a map whose
	 * parks cannot all be reached.
	 */
	async function publishConfiguration() {
		if (!signedIn) {
			validationType = 'error';
			validationMessage = '❌ Sign in to publish maps.';
			return;
		}
		if (!validateMap()) return;
		if (isPublishing || isSaving) return;
		isPublishing = true;

		try {
			const targetMapId = isEditMode ? originalMapId : mapName.trim();
			const saved = await persistMap(targetMapId, 'Draft saved.', isEditMode ? 'update' : 'create');
			if (!saved) return;

			const result = await client.mutation(PUBLISH_MAP_MUTATION, { name: targetMapId }).toPromise();
			if (result.error) throw result.error;

			const published = result.data?.publishMap;
			if (!published) throw new Error('The server did not return the published map');
			loadedStatus = published.status;
			loadedOwnedByMe = published.ownedByMe;
			loadedBuiltin = published.builtin;
			await loadAvailableConfigs();

			validationType = 'success';
			validationMessage = `✅ Published “${targetMapId}”. Everyone can play it now.`;
		} catch (error) {
			validationType = 'error';
			validationMessage = `❌ Publish failed: ${mapSaveErrorMessage(error)}`;
		} finally {
			isPublishing = false;
		}
	}

	/**
	 * Attaches a legacy ownerless map to the signed-in account with the edit
	 * key this browser kept from before accounts existed. After this the map is
	 * owned, so the key is no longer needed and is forgotten.
	 */
	async function claimLegacyMap() {
		const key = legacyEditKey;
		const mapId = originalMapId;
		if (!signedIn || !key || !mapId || isClaiming) return;
		isClaiming = true;

		try {
			const result = await client.mutation(CLAIM_MAP_MUTATION, { name: mapId, editKey: key }).toPromise();
			if (result.error) throw result.error;

			const claimed = result.data?.claimMap;
			if (!claimed) throw new Error('The server did not return the claimed map');
			loadedStatus = claimed.status;
			loadedOwnedByMe = claimed.ownedByMe;
			loadedBuiltin = claimed.builtin;
			forgetMapEditKey(mapId);
			await loadAvailableConfigs();

			validationType = 'success';
			validationMessage = `✅ “${mapId}” is now yours. Edit and publish it whenever you like.`;
		} catch (error) {
			validationType = 'error';
			validationMessage = `❌ Claim failed: ${mapSaveErrorMessage(error)}`;
		} finally {
			isClaiming = false;
		}
	}

	async function validateWithSolver() {
		if (!validateMap()) return;
		isValidating = true;
		try {
			const VALIDATE_MAP = gql`
				mutation ValidateMap($map: Tesla_GameMapInput!) {
					tesla {
						validateMap(map: $map) {
							valid
							winnable
							message
							error
						}
					}
				}
			`;

			const result = await client.mutation(VALIDATE_MAP, { map: buildMapConfig() }).toPromise();
			if (result.error) throw result.error;

			const validation = result.data?.validateMap;
			if (!validation) throw new Error('No validation result returned');

			validationType = validation.valid ? 'success' : 'error';
			validationMessage = validation.valid
				? `✅ Solver validation passed: ${validation.message}`
				: `❌ Solver validation failed: ${validation.error ?? validation.message}`;
		} catch (error) {
			validationType = 'error';
			validationMessage = `❌ Error: ${error instanceof Error ? error.message : 'Unknown error'}`;
		} finally {
			isValidating = false;
		}
	}

	async function loadAvailableConfigs() {
		try {
			const result = await client.query(MAPS_QUERY, {}, { requestPolicy: 'network-only' }).toPromise();
			if (result.data?.maps) {
				configs = result.data.maps;
			}
		} catch (error) {
			console.error('Failed to load maps:', error);
		}
	}

	async function loadSelectedConfig(options: { duplicate?: boolean } = {}) {
		if (!selectedConfigId) {
			resetEditor();
			return;
		}

		isLoadingMap = true;
		hasSavedMap = false;
		try {
			const result = await client.query(MAP_QUERY, { name: selectedConfigId, password: mapQueryPassword || null }, { requestPolicy: 'network-only' }).toPromise();
			if (result.error) throw result.error;

			const map = result.data?.map;
			if (!map) throw new Error('Map not found');
			mapName = map.name;
			description = map.description;
			maxBattery = map.maxBattery;
			startingBattery = map.startingBattery;
			gridSize = map.gridSize;
			loadedBuiltin = Boolean(map.builtin);
			loadedOwnedByMe = Boolean(map.ownedByMe);
			loadedStatus = map.status ?? 'PUBLISHED';

			currentCellConfigs = map.cellConfigs?.length ? map.cellConfigs : standardDirectionalCellConfigs;
			gridData = map.layout.map((row: string) => row.split('') as CellType[]);
			if (options.duplicate) {
				originalMapId = '';
				duplicateSourceId = selectedConfigId;
				isDuplicateMode = true;
				mapName = suggestDuplicateName(selectedConfigId);
				lastSavedMapId = '';
				loadedBuiltin = false;
				loadedOwnedByMe = false;
				loadedStatus = 'DRAFT';
			} else {
				originalMapId = selectedConfigId;
				duplicateSourceId = '';
				isDuplicateMode = false;
				lastSavedMapId = selectedConfigId;
			}
			updateStats();

			validationType = 'success';
			validationMessage = options.duplicate
				? `Loaded ${selectedConfigId} as a duplicate draft. Save to create a new map.`
				: loadedOwnedByMe && isDraft({ status: loadedStatus })
					? `Loaded your draft ${map.name}. Publish it when it is ready.`
					: `Loaded ${map.name} for editing.`;
			goto(
				options.duplicate
					? `/tesla/editor?map=${encodeURIComponent(selectedConfigId)}&duplicate=1`
					: `/tesla/editor?map=${encodeURIComponent(selectedConfigId)}`,
				{ replaceState: true, noScroll: true }
			);
		} catch (error) {
			originalMapId = '';
			duplicateSourceId = '';
			isDuplicateMode = false;
			loadedBuiltin = false;
			loadedOwnedByMe = false;
			loadedStatus = 'PUBLISHED';
			validationType = 'error';
			validationMessage = `Error loading map: ${error instanceof Error ? error.message : 'Unknown error'}`;
		} finally {
			isLoadingMap = false;
		}
	}
</script>

<svelte:head>
	<title>Editor · Tesla Road Trip · drbrain</title>
</svelte:head>

<div class="bg-[var(--db-surface)] border-b border-[var(--db-line)]">
	<div class="db-container py-4">
		<div class="flex items-center justify-between gap-4">
			<div>
				<div class="flex flex-wrap items-center gap-2 mb-1">
					{#if statusLabel}
						<span
							class={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
								statusLabel === 'Draft' ? 'bg-amber-100 text-amber-900' : 'bg-[var(--db-tint)] text-[var(--db-success)]'
							}`}
							data-testid="editor-status"
						>{statusLabel}</span>
					{/if}
				</div>
				<h1 class="text-2xl font-semibold text-[var(--db-ink)] tracking-tight">
					{isEditMode ? `Edit ${mapName || originalMapId}` : isDuplicateMode ? `Duplicate ${duplicateSourceId}` : 'Map editor'}
				</h1>
			</div>
			<div class="flex flex-wrap gap-3">
				<Button variant="secondary" onclick={resetEditor}>New map</Button>
				<Button href="/tesla/maps" variant="secondary">View maps</Button>
			</div>
		</div>
	</div>
</div>

{#if $account.loaded && !signedIn}
	<div class="db-container pt-6" data-testid="editor-signin-hint">
		<div class="flex flex-wrap items-center justify-between gap-3 rounded-[var(--db-radius)] border border-[var(--db-line)] bg-[var(--db-surface)] px-5 py-4 shadow-sm">
			<p class="text-sm text-[var(--db-ink)]">
				You are not signed in. Sign in to create, edit and publish maps. You can still validate a layout and play published maps.
			</p>
			<Button href={`/signin?next=${encodeURIComponent(signInNext)}`} variant="secondary">Sign in</Button>
		</div>
	</div>
{/if}

<div class="db-container py-10">
	<div class="grid grid-cols-1 lg:grid-cols-[1fr_400px] gap-6 items-start">
		<section class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-6">
			<div class="flex flex-col sm:flex-row sm:items-start sm:justify-between gap-4 mb-6">
				<div>
					<h2 class="text-lg font-semibold text-[var(--db-ink)]">Grid layout</h2>
					<p class="text-sm text-[var(--db-muted)] mt-0.5">{isLoadingMap ? 'Loading selected map…' : 'Click or press Enter on cells to paint with the selected terrain.'}</p>
				</div>
				<div class="flex flex-wrap gap-2">
					{#if isEditMode}
						<span class="shrink-0 text-[11px] text-[var(--db-muted)] bg-[var(--db-tint)] rounded-full px-2 py-1">Editing {originalMapId}</span>
					{:else if isDuplicateMode}
						<span class="shrink-0 text-[11px] text-[var(--db-muted)] bg-[var(--db-tint)] rounded-full px-2 py-1">Duplicating {duplicateSourceId}</span>
					{/if}
					<span class="shrink-0 text-[11px] text-[var(--db-muted)] bg-[var(--db-tint)] rounded-full px-2 py-1">{gridSize}×{gridSize}</span>
				</div>
			</div>

			{#if isLoadingMap}
				<div class="rounded-[var(--db-radius)] bg-[var(--db-page)] border border-[var(--db-line)] p-8 mb-6 text-center text-sm text-[var(--db-muted)]">Loading map…</div>
			{:else}
			<div class="overflow-x-auto rounded-[var(--db-radius)] bg-[var(--db-page)] p-3 border border-[var(--db-line)] mb-6">
				<div class="grid gap-px min-w-fit w-fit mx-auto bg-gray-300 border border-gray-300" style={`grid-template-columns: repeat(${gridSize}, 2rem);`} role="group" aria-label="Editable map grid">
					{#each gridData as row, rowIdx}
						{#each row as cell, colIdx}
							<button
								type="button"
								onclick={() => paintCell(rowIdx, colIdx)}
								class={`w-8 h-8 text-sm cursor-pointer hover:ring-2 hover:ring-inset hover:ring-[var(--db-muted)] focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-[var(--db-ink)] transition-all flex items-center justify-center ${displayClass(cell)}`}
								aria-label={`${displayLabel(cell)} at row ${rowIdx + 1}, column ${colIdx + 1}`}
								title={displayLabel(cell)}
							>
								{displayGlyph(cell)}
								<span class="sr-only">{displayLabel(cell)}</span>
							</button>
						{/each}
					{/each}
				</div>
			</div>
			{/if}

			<div class="flex items-center gap-4 pt-4 border-t border-[var(--db-line)]">
				<div class="w-40">
					<label for="gridSize" class="text-xs font-semibold text-[var(--db-ink)] mb-1.5 block">Grid size</label>
					<select
						id="gridSize"
						value={gridSize}
						onchange={resizeGrid}
						class="w-full border border-[var(--db-control)] rounded-lg px-3 py-2.5 text-sm bg-[var(--db-surface)] focus:outline-none focus:border-[var(--db-ink)]"
					>
						{#if ![5, 8, 10, 15, 20, 25, 30, 40, 50, 75, 100].includes(gridSize)}
							<option value={gridSize}>{gridSize}×{gridSize}</option>
						{/if}
						<option value={5}>5×5</option>
						<option value={8}>8×8</option>
						<option value={10}>10×10</option>
						<option value={15}>15×15</option>
						<option value={20}>20×20</option>
						<option value={25}>25×25</option>
						<option value={30}>30×30</option>
						<option value={40}>40×40</option>
						<option value={50}>50×50</option>
						<option value={75}>75×75</option>
						<option value={100}>100×100</option>
					</select>
				</div>
				<div class="flex-1 flex justify-end">
					<button type="button" onclick={clearGrid} class="border border-[var(--db-danger)] bg-[var(--db-surface)] text-[var(--db-danger)] text-sm px-4 py-2.5 rounded-lg hover:bg-[var(--db-tint)] transition-colors">Clear all</button>
				</div>
			</div>

			<div class="grid grid-cols-2 sm:grid-cols-4 gap-3 mt-4 pt-4 border-t border-[var(--db-line)]">
				<div class="p-3 bg-[var(--db-tint)] rounded-xl"><div class="text-xs text-[var(--db-muted)] mb-1">Parks</div><div class="text-2xl font-semibold text-[var(--db-ink)]">{parkCount}</div></div>
				<div class="p-3 bg-[var(--db-tint)] rounded-xl"><div class="text-xs text-[var(--db-muted)] mb-1">Homes</div><div class="text-2xl font-semibold text-[var(--db-ink)]">{homeCount}</div></div>
				<div class="p-3 bg-[var(--db-tint)] rounded-xl"><div class="text-xs text-[var(--db-muted)] mb-1">Chargers</div><div class="text-2xl font-semibold text-[var(--db-ink)]">{superchargerCount}</div></div>
				<div class="p-3 bg-[var(--db-tint)] rounded-xl"><div class="text-xs text-[var(--db-muted)] mb-1">Obstacles</div><div class="text-2xl font-semibold text-[var(--db-ink)]">{obstacleCount}</div></div>
			</div>

			{#if validationMessage}
				<div
					role={validationType === 'error' ? 'alert' : 'status'}
					class={`mt-4 px-5 py-4 rounded-[var(--db-radius)] text-sm whitespace-pre-line ${
						validationType === 'error'
							? 'bg-[var(--db-tint)] border border-[var(--db-danger)] text-[var(--db-danger)]'
							: validationType === 'warning'
							  ? 'bg-yellow-50 border border-yellow-100 text-yellow-700'
							  : 'bg-[var(--db-tint)] border border-[var(--db-success)] text-[var(--db-success)]'
					}`}
				>
					{validationMessage}
					{#if hasSavedMap && validationType === 'success'}
						<div class="mt-3 flex flex-wrap gap-2 whitespace-normal">
							<a href={`/tesla/maps`} class="border border-[var(--db-success)] bg-[var(--db-surface)] text-[var(--db-success)] text-xs px-3 py-1.5 rounded-full hover:bg-[var(--db-tint)] transition-colors">View maps</a>
							<a href={`/tesla/maps/${encodeURIComponent(lastSavedMapId)}`} class="border border-[var(--db-success)] bg-[var(--db-surface)] text-[var(--db-success)] text-xs px-3 py-1.5 rounded-full hover:bg-[var(--db-tint)] transition-colors">Open map</a>
						</div>
					{/if}
				</div>
			{/if}
		</section>

		<aside class="space-y-6">
			<section class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-6">
				<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-1">Cell palette</h2>
				<p class="text-sm text-[var(--db-muted)] mb-4">Selected: <span class="font-medium text-[var(--db-ink)]">{cellLabels[currentTool]}</span></p>
				<div class="grid grid-cols-2 gap-2">
					{#each terrainPaletteKeys as type}
						{@render paletteButton(type)}
					{/each}
				</div>
				<h3 class="text-xs font-semibold uppercase tracking-widest text-[var(--db-muted)] mt-5 mb-2">Directional roads</h3>
				<div class="grid grid-cols-2 gap-2">
					{#each directionalPaletteKeys as type}
						{@render paletteButton(type)}
					{/each}
				</div>
			</section>

			<section class="bg-[var(--db-surface)] rounded-[var(--db-radius)] border border-[var(--db-line)] shadow-sm p-6">
				<h2 class="text-lg font-semibold text-[var(--db-ink)] mb-1">{isEditMode ? 'Edit configuration' : 'Configuration'}</h2>
				<p class="text-sm text-[var(--db-muted)] mb-5">
					{#if isEditMode}
						Saving changes keeps {originalMapId} as a draft. Change the name and use Save as new to duplicate.
					{:else if isDuplicateMode}
						This is a duplicate draft of {duplicateSourceId}. Save map will create a new map.
					{:else}
						New maps are created as your draft. You can play a draft until you publish it.
					{/if}
				</p>
				{#if !signedIn}
					<div class="mb-4 rounded-xl border border-[var(--db-line)] bg-[var(--db-page)] px-4 py-3 text-xs text-[var(--db-ink)]" data-testid="editor-save-gate">
						<span class="font-semibold">Sign in to save.</span>
						Map authoring belongs to an account so only you can edit and publish your maps.
					</div>
				{:else if editingBuiltin}
					<div class="mb-4 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs text-amber-900">
						<span class="font-semibold">Built-in map.</span>
						Built-in maps can only be changed by an administrator. Use
						<span class="font-semibold">Save as new</span> to keep this layout as your own editable map.
					</div>
				{:else if legacyUnowned && legacyEditKey}
					<div class="mb-4 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs text-amber-900" data-testid="editor-claim">
						<span class="font-semibold">Legacy map.</span>
						This map was created before accounts, and this browser still holds its edit key.
						Claim it to edit and publish it under your account.
						<Button
							variant="secondary"
							class="mt-2"
							onclick={claimLegacyMap}
							disabled={isClaiming || !signedIn}
						>{isClaiming ? 'Claiming…' : 'Claim this map'}</Button>
					</div>
				{:else if legacyUnowned}
					<div class="mb-4 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs text-amber-900">
						<span class="font-semibold">Not editable here.</span>
						This map belongs to another player, or it predates accounts and this browser has no edit key for
						it. Use <span class="font-semibold">Save as new</span> to make your own copy.
					</div>
				{:else if ownsLoadedMap}
					<div class="mb-4 rounded-xl border border-[var(--db-line)] bg-[var(--db-page)] px-4 py-3 text-xs text-[var(--db-ink)]" data-testid="editor-owned">
						<span class="font-semibold">Your map.</span>
						{#if isDraft({ status: loadedStatus })}
							Only you can see this draft. Publish it when the layout is ready for everyone.
						{:else}
							Published and playable by everyone. Saving an edit puts it back into draft until you publish again.
						{/if}
					</div>
				{/if}
				<div class="space-y-4">
					<div>
						<label for="mapName" class="block text-xs font-semibold text-[var(--db-ink)] mb-1.5">Map name *</label>
						<input id="mapName" bind:value={mapName} type="text" placeholder="e.g., custom_maze" class="w-full border border-[var(--db-control)] rounded-lg px-3 py-2.5 text-sm bg-[var(--db-surface)] focus:outline-none focus:border-[var(--db-ink)]" />
						<p class="text-xs text-[var(--db-muted)] mt-1">Use a stable lowercase identifier with underscores.</p>
					</div>

					<div>
						<label for="description" class="block text-xs font-semibold text-[var(--db-ink)] mb-1.5">Description</label>
						<input id="description" bind:value={description} type="text" placeholder="e.g., A challenging maze layout" class="w-full border border-[var(--db-control)] rounded-lg px-3 py-2.5 text-sm bg-[var(--db-surface)] focus:outline-none focus:border-[var(--db-ink)]" />
					</div>

					<div class="grid grid-cols-2 gap-3">
						<div>
							<label for="maxBattery" class="block text-xs font-semibold text-[var(--db-ink)] mb-1.5">Max battery</label>
							<input id="maxBattery" bind:value={maxBattery} type="number" min="10" max="100" class="w-full border border-[var(--db-control)] rounded-lg px-3 py-2.5 text-sm bg-[var(--db-surface)] focus:outline-none focus:border-[var(--db-ink)]" />
						</div>

						<div>
							<label for="startingBattery" class="block text-xs font-semibold text-[var(--db-ink)] mb-1.5">Starting battery</label>
							<input id="startingBattery" bind:value={startingBattery} type="number" min="10" max="100" class="w-full border border-[var(--db-control)] rounded-lg px-3 py-2.5 text-sm bg-[var(--db-surface)] focus:outline-none focus:border-[var(--db-ink)]" />
						</div>
					</div>

					<Button onclick={saveConfiguration} disabled={isSaving || isPublishing || isLoadingMap || isValidating || !canSaveEdits} class="w-full mt-2" data-testid="save-map">
						{isSaving ? 'Saving…' : isEditMode ? 'Save draft' : 'Create draft'}
					</Button>
					{#if canPublishMap}
						<Button
							class="w-full"
							onclick={publishConfiguration}
							disabled={isSaving || isPublishing || isLoadingMap || isValidating}
							data-testid="publish-map"
						>{isPublishing ? 'Publishing…' : 'Publish'}</Button>
					{/if}
					<Button variant="secondary" onclick={validateWithSolver} disabled={isSaving || isPublishing || isLoadingMap || isValidating} class="w-full">
						{isValidating ? 'Validating…' : 'Validate solvable'}
					</Button>
					{#if isEditMode}
						<Button variant="secondary" onclick={saveAsNew} disabled={isSaving || isPublishing || isLoadingMap || isValidating || !signedIn} class="w-full">
							Save as new
						</Button>
					{/if}
				</div>
			</section>
		</aside>
	</div>
</div>

{#snippet paletteButton(type: string)}
	<button
		type="button"
		onclick={() => selectCellType(type as CellType)}
		aria-pressed={currentTool === type}
		class={`p-3 rounded-lg text-sm font-medium transition-all border ${
			currentTool === type
				? 'border-[var(--db-ink)] bg-[var(--db-tint)] text-[var(--db-ink)] shadow-sm'
				: 'border-[var(--db-line)] bg-[var(--db-surface)] text-[var(--db-muted)] hover:border-[var(--db-ink)] hover:text-[var(--db-ink)]'
		}`}
	>
		<span class={`flex items-center justify-center h-7 w-7 rounded-md mx-auto mb-2 border border-[var(--db-line)] ${displayClass(type as CellType)}`}>{displayGlyph(type as CellType)}</span>
		<span class="text-xs">{cellLabels[type]}</span>
	</button>
{/snippet}
