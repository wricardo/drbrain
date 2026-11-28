// The tier ladder behind a city, read from its config document so the tier
// panel can show what the next tier needs. Requirements mirror the engine's
// TierRequires (games/delivery/game/engine/tiers.go).

type Json = Record<string, unknown>;

export interface TierRule {
	id: string;
	title: string;
	description: string;
	minTick: number;
	minDeliveries: number;
	minReputation: number;
}

export interface CityRules {
	tiers: TierRule[];
	procedural: { minTicksInTier: number } | null;
	creditConfigured: boolean;
}

const obj = (v: unknown): Json => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Json) : {});
const arr = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);
const num = (v: unknown, fallback = 0): number => (typeof v === 'number' && Number.isFinite(v) ? v : fallback);
const str = (v: unknown, fallback = ''): string => (typeof v === 'string' ? v : fallback);

/** parseRules reads a city config document. It throws on text that is not a JSON object. */
export function parseRules(raw: string): CityRules {
	const parsed: unknown = JSON.parse(raw);
	if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
		throw new Error('city config is not an object');
	}
	const doc = obj(parsed);
	const procedural = doc.procedural ? obj(doc.procedural) : null;
	return {
		tiers: arr(doc.tiers).map((t): TierRule => {
			const tier = obj(t);
			const req = obj(tier.requires);
			return {
				id: str(tier.id),
				title: str(tier.title),
				description: str(tier.description),
				minTick: num(req.min_tick),
				minDeliveries: num(req.min_deliveries),
				minReputation: num(req.min_reputation)
			};
		}),
		procedural: procedural ? { minTicksInTier: num(procedural.min_ticks_in_tier) } : null,
		creditConfigured: Boolean(doc.credit)
	};
}
