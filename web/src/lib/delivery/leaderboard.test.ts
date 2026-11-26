import { describe, expect, it } from 'vitest';
import { leaderboardFilters, leaderboardHref } from './leaderboard';
import { seedLiteral } from './operations';

const parse = (query: string, fallback = '') => leaderboardFilters(new URLSearchParams(query), fallback);

describe('leaderboard URL filters', () => {
	it('defaults to standard, finished runs and twenty rows in the selected city', () => {
		expect(parse('', 'city')).toEqual({ cityId: 'city', mode: 'STANDARD', seed: '', finishedOnly: true, limit: 20 });
	});
	it('round trips mode, exact seed, unfinished runs and the focused session', () => {
		const filters = parse('city=São+Paulo%2Ftest&mode=RELAXED&seed=18446744073709551615&finishedOnly=false&limit=50');
		const url = new URL(leaderboardHref(filters, 'run/1'), 'https://example.test');
		expect(leaderboardFilters(url.searchParams)).toEqual(filters);
		expect(url.searchParams.get('session')).toBe('run/1');
		expect(url.searchParams.get('seed')).toBe('18446744073709551615');
	});
	it.each([
		['0', '0'], ['9007199254740993', '9007199254740993'],
		['9223372036854775807', '9223372036854775807'],
		['9223372036854775808', '-9223372036854775808'], ['18446744073709551615', '-1']
	])('keeps seed %s exact through URL and signed GraphQL transport', (seed, literal) => {
		const filters = parse(`city=city&seed=${seed}`);
		const roundTrip = new URL(leaderboardHref(filters), 'https://example.test');
		expect(roundTrip.searchParams.get('seed')).toBe(seed);
		expect(seedLiteral(leaderboardFilters(roundTrip.searchParams).seed)).toBe(literal);
	});
	it('caps even extremely large positive limits without numeric rounding', () => {
		for (const limit of ['101', '9999999999999999999999999999999']) {
			expect(parse(`city=city&limit=${limit}`).limit).toBe(100);
		}
		expect(parse('city=city&limit=1').limit).toBe(1);
	});
	it.each(['-1', '1.5', '1e3', '18446744073709551616', '1) { injected }'])('rejects invalid seed %s', (seed) => {
		expect(() => parse(new URLSearchParams({ city: 'city', seed }).toString())).toThrow();
	});
	it.each(['city=', 'city=city&mode=OTHER', 'city=city&finishedOnly=0', 'city=city&limit=0', 'city=city&limit=-1', 'city=city&limit=1.5', 'city=city&limit=Infinity'])('rejects invalid filters %s', (query) => {
		expect(() => parse(query)).toThrow();
	});
	it('treats a blank seed as all seeds, not zero', () => {
		expect(parse('city=city&seed=').seed).toBe('');
		expect(parse('city=city&seed=0').seed).toBe('0');
	});
});
