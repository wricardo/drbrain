import type { Contract, ContractOffer, Disruption } from './api';

export const BUILD_KINDS = [
	{ kind: 'ROAD', label: 'Road', glyph: '━' },
	{ kind: 'BRIDGE', label: 'Bridge', glyph: '═' },
	{ kind: 'DEPOT', label: 'Depot', glyph: 'D' },
	{ kind: 'CHARGING_HUB', label: 'Charging hub', glyph: 'H+' },
	{ kind: 'CHARGER', label: 'Charger', glyph: 'ϟ' }
] as const;
export type BuildKind = typeof BUILD_KINDS[number]['kind'];
export type BuildTile = { x: number; y: number };
export type BuildGhost = BuildTile & { kind: BuildKind; valid: boolean | null };

export function disruptionName(kind: string): string {
	return kind === 'closure' ? 'Street closure' : kind.charAt(0).toUpperCase() + kind.slice(1);
}

export function disruptionArea(disruption: Disruption): string {
	if (disruption.kitchen) return disruption.kitchen.name;
	if (disruption.kitchenID) return `Kitchen ${disruption.kitchenID}`;
	if (disruption.district) return disruption.district;
	if (!disruption.tiles.length) return 'Whole city';
	let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
	for (const tile of disruption.tiles) {
		minX = Math.min(minX, tile.x);
		minY = Math.min(minY, tile.y);
		maxX = Math.max(maxX, tile.x);
		maxY = Math.max(maxY, tile.y);
	}
	return `Area (${minX},${minY})–(${maxX},${maxY})`;
}

export function contractTitle(contract: ContractOffer): string {
	switch (contract.kind) {
		case 'district_volume': return `${contract.district}: ${contract.target} deliveries`;
		case 'kitchen_exclusive': return `Exclusive kitchen: ${contract.kitchen?.name ?? contract.kitchenID}`;
		case 'zero_expiry': return `Zero expiries for ${contract.target} ticks`;
		default: return contract.kind;
	}
}

export function contractTerms(contract: ContractOffer): string {
	switch (contract.kind) {
		case 'district_volume': return `At least ${Math.round(contract.minOnTimeRate * 100)}% on time. Bonus $${contract.bonus}; failure costs $${contract.penalty}.`;
		case 'kitchen_exclusive': return `Kitchen orders pay +20%. No declining; each decline or expiry costs $${contract.penaltyEach}.`;
		default: return `No order may expire during the window. Bonus $${contract.bonus}; failure costs $${contract.penalty}.`;
	}
}

export function contractProgress(contract: Contract, tick: number): { value: number; max: number; label: string } {
	if (contract.kind === 'district_volume') {
		const rate = contract.outcomes > 0 ? `${Math.round(contract.onTime / contract.outcomes * 100)}% on time` : 'no outcomes yet';
		return { value: Math.min(contract.delivered, contract.target), max: Math.max(1, contract.target), label: `${contract.delivered}/${contract.target} deliveries · ${rate}` };
	}
	const duration = Math.max(1, contract.endTick - contract.acceptedTick);
	return {
		value: Math.max(0, Math.min(duration, tick - contract.acceptedTick)), max: duration,
		label: `${Math.max(0, contract.endTick - tick)} ticks left · ${contract.failures} failure${contract.failures === 1 ? '' : 's'}`
	};
}
