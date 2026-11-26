import { describe, expect, it } from 'vitest';
import { satisfactionTone, winBackPriceFromConfig } from './triage';

describe('customer satisfaction ring thresholds', () => {
	it.each([
		[0, 'red'], [29.99, 'red'], [30, 'amber'], [59.99, 'amber'], [60, 'green'], [100, 'green']
	] as const)('renders %s as %s', (score, tone) => {
		expect(satisfactionTone(score)).toBe(tone);
	});

	it('uses the churned treatment regardless of the score', () => {
		for (const score of [null, 0, 30, 60, 100]) expect(satisfactionTone(score, true)).toBe('churned');
	});

	it('does not invent a relationship when satisfaction is disabled or unavailable', () => {
		expect(satisfactionTone(null)).toBe('unknown');
		expect(satisfactionTone(Number.NaN)).toBe('unknown');
	});
});

describe('authored win-back price', () => {
	it.each([0, 12.5, 200])('uses the actual configured price %s, including free win-back', (price) => {
		expect(winBackPriceFromConfig(JSON.stringify({ satisfaction: { win_back_price: price } }))).toBe(price);
	});

	it.each([null, '', 'invalid json', 'null', '{}', '{"satisfaction":{}}', '{"satisfaction":{"win_back_price":-1}}', '{"satisfaction":{"win_back_price":"20"}}'])('keeps an unavailable price unknown: %s', (raw) => {
		expect(winBackPriceFromConfig(raw)).toBeNull();
	});
});
