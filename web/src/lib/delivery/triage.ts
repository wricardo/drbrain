export type SatisfactionTone = 'green' | 'amber' | 'red' | 'churned' | 'unknown';

/** A churned relationship stays distinct from a merely unhappy customer. */
export function satisfactionTone(satisfaction: number | null, churned = false): SatisfactionTone {
	if (churned) return 'churned';
	if (satisfaction === null || !Number.isFinite(satisfaction)) return 'unknown';
	if (satisfaction >= 60) return 'green';
	return satisfaction >= 30 ? 'amber' : 'red';
}

/** Missing or unreadable config must never become an invented purchase price. */
export function winBackPriceFromConfig(raw: string | null): number | null {
	if (!raw) return null;
	try {
		const price: unknown = JSON.parse(raw)?.satisfaction?.win_back_price;
		return typeof price === 'number' && Number.isFinite(price) && price >= 0 ? price : null;
	} catch {
		return null;
	}
}
