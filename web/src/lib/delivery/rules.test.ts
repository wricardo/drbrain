import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { parseRules } from './rules';

describe('parseRules', () => {
	it('reads the shipped ladder from tier 0', () => {
		const shipped = parseRules(readFileSync(resolve(process.cwd(), '../games/delivery/maps/saopaulo.json'), 'utf8'));
		expect(shipped.tiers.length).toBeGreaterThan(1);
		expect(shipped.tiers[0].minTick).toBe(0);
	});

	it('rejects a document that is not an object', () => {
		expect(() => parseRules('[]')).toThrow();
		expect(() => parseRules('nope')).toThrow();
	});
});
