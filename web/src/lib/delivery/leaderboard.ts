import type { Delivery_Mode } from '../graphql-types';
import { unsignedSeed } from './operations';

export const LEADERBOARD_LIMIT = 100;
export interface LeaderboardFilters {
	cityId: string;
	mode: Delivery_Mode;
	seed: string;
	finishedOnly: boolean;
	limit: number;
}

export function leaderboardFilters(params: URLSearchParams, defaultCity = ''): LeaderboardFilters {
	const cityId = (params.get('city') ?? defaultCity).trim();
	const mode = params.get('mode') ?? 'STANDARD';
	const seed = (params.get('seed') ?? '').trim();
	const finished = params.get('finishedOnly') ?? 'true';
	const limit = params.get('limit') ?? '20';
	if (!cityId) throw new Error('Choose a city.');
	if (mode !== 'STANDARD' && mode !== 'RELAXED') throw new Error('Choose Standard or Relaxed mode.');
	if (seed) unsignedSeed(seed);
	if (finished !== 'true' && finished !== 'false') throw new Error('Finished only must be true or false.');
	if (!/^\d+$/.test(limit) || BigInt(limit) < 1n) throw new Error('Limit must be a positive whole number.');
	return { cityId, mode, seed, finishedOnly: finished === 'true', limit: Number(BigInt(limit) > BigInt(LEADERBOARD_LIMIT) ? LEADERBOARD_LIMIT : BigInt(limit)) };
}

export function leaderboardHref(filters: LeaderboardFilters, sessionId?: string): string {
	const params = new URLSearchParams({ city: filters.cityId, mode: filters.mode });
	if (filters.seed) params.set('seed', filters.seed);
	params.set('finishedOnly', String(filters.finishedOnly));
	params.set('limit', String(filters.limit));
	if (sessionId) params.set('session', sessionId);
	// The URL and the query share validation, including the unsigned seed boundary.
	const valid = leaderboardFilters(params);
	params.set('limit', String(valid.limit));
	return `/delivery/leaderboard?${params}`;
}
