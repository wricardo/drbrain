import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { buildSchema, parse, print, validate, type GraphQLSchema } from 'graphql';
import { api, SNAPSHOT_FIELDS } from './api';
import { subscribeToSession } from './subscribe';

/**
 * Every GraphQL document this client can send must validate against the schema
 * the server actually serves. Nothing else checks that: there is no codegen step
 * for documents (`graphql-types.ts` only types the *types*), so a field the
 * server dropped keeps compiling and only fails at runtime as
 * GRAPHQL_VALIDATION_FAILED on the first query a page makes. That is exactly how
 * `infrastructure.limits.chargers` (city schema v15) and the retired
 * `snapshot.rules` broke creating a session from the UI.
 *
 * The schema is read from the repo, so a schema change that forgets a document
 * fails here instead of in the browser.
 */
const schema: GraphQLSchema = buildSchema(
	readFileSync(resolve(process.cwd(), '../graph/schema.graphqls'), 'utf8')
);

/** Every operation text a run of the api produced. */
let sent: string[] = [];

/**
 * graphQLDocument reads the `query` of a request body. The body is JSON this
 * test wrote itself, but it still arrives as `unknown`, so the field is
 * narrowed rather than asserted.
 */
function graphQLDocument(body: BodyInit | null | undefined): string | undefined {
	if (typeof body !== 'string') return undefined;
	const parsed: unknown = JSON.parse(body);
	if (parsed && typeof parsed === 'object' && 'query' in parsed) {
		const query = parsed.query;
		return typeof query === 'string' ? query : undefined;
	}
	return undefined;
}

/**
 * A stand-in for any JSON shape: property reads, calls and element access all
 * return it, minus the hooks `await` and string coercion use. A method therefore
 * runs to the line that sends its document even though the response is a dummy.
 */
const anyValue: unknown = new Proxy(function () {}, {
	get(_target, prop) {
		if (prop === 'then' || prop === 'toJSON' || typeof prop === 'symbol') return undefined;
		if (prop === 'valueOf') return () => 0;
		if (prop === 'toString') return () => '';
		return anyValue;
	},
	apply() {
		return anyValue;
	}
});

beforeEach(() => {
	sent = [];
	localStorage.clear();
	vi.stubGlobal(
		'fetch',
		vi.fn(async (_url: string, init: RequestInit) => {
			const query = graphQLDocument(init.body);
			if (query) sent.push(query);
			const headers = (init.headers ?? {}) as Record<string, string>;
			if ((headers.Accept ?? '').includes('text/event-stream')) {
				return new Response('', { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
			}
			return new Response(JSON.stringify({ data: { delivery: anyValue, deliveryCreateSession: { session: anyValue, ownerToken: null } } }), {
				status: 200
			});
		})
	);
});
afterEach(() => vi.unstubAllGlobals());

/** Calls every api entry point once, then opens one subscription. */
async function exerciseEveryDocument(): Promise<void> {
	const calls: (() => unknown)[] = [
		() => api.health(),
		() => api.cityConfig('s'),
		() => api.cities(),
		() => api.city(),
		() => api.city('c'),
		() => api.sessions(),
		() => api.sessions({ sort: 'CREATED_AT', limit: 5, mine: true }),
		() => api.leaderboard({ cityId: 'c', mode: 'STANDARD', seed: '', finishedOnly: true, limit: 20 }),
		() => api.metricsHistory(['s']),
		() => api.fleetHistory(['s']),
		() => api.tickDurations(['s']),
		() => api.session('s'),
		() => api.replayInfo('s'),
		() => api.tickSnapshots('s'),
		() => api.carView('s', 'car'),
		() => api.events('s', 1),
		() => api.createSession(undefined, undefined, 'c'),
		() => api.createSession(undefined, '18446744073709551615', 'c'),
		() => api.createCity('c', '{}'),
		() => api.updateCity('c', '{}'),
		() => api.publishCity('c'),
		() => api.deleteCity('c'),
		() => api.validateCity('{}'),
		() => api.moveCar('s', 'car', ['NORTH']),
		() => api.setSpeed('s', 2),
		() => api.clearMoves('s', 'car'),
		() => api.assignOrder('s', 'o', 'car'),
		() => api.unassignOrder('s', 'o'),
		() => api.declineOrder('s', 'o'),
		() => api.winBackCustomer('s', 'c'),
		() => api.buyCar('s', 'scooter'),
		() => api.buildQuote('s', 'CHARGER', 1, 2),
		() => api.build('s', 'CHARGER', 1, 2),
		() => api.acceptContract('s', 'offer'),
		() => api.transferOrder('s', 'o', 'car'),
		() => api.sellCar('s', 'car'),
		() => api.towCar('s', 'car'),
		() => api.saveSession('s'),
		() => api.retire('s'),
		() => api.renameSession('s', 'name'),
		() => api.deleteSession('s'),
		() => api.canPlay('s'),
		() => api.claimSessions([{ sessionID: 's', ownerToken: 't' }]),
		() => api.buyLicense('s', 'ROUTE_PLANNER'),
		() => api.driveTo('s', 'car', 1, 2),
		() => api.setAutoRun('s', 'car', true),
		() => api.cancelDrive('s', 'car')
	];
	for (const call of calls) {
		try {
			await call();
		} catch {
			// The dummy response cannot satisfy every method, so a throw says
			// nothing about the document: it was recorded before the throw.
		}
	}
	// subscribeToSession calls fetch synchronously (its async body reaches the
	// request before the first await), so the request is already recorded.
	subscribeToSession('s', SNAPSHOT_FIELDS, { next: () => {}, closed: () => {} });
}

describe('delivery GraphQL documents', () => {
	it('every document the client sends validates against graph/schema.graphqls', async () => {
		await exerciseEveryDocument();
		expect(sent.length).toBeGreaterThanOrEqual(47);

		const failures: string[] = [];
		const reported = new Set<string>();
		for (const query of new Set(sent)) {
			for (const error of validate(schema, parse(query))) {
				// Many operations share one field selection, so report each message
				// once with the first document that shows it.
				if (reported.has(error.message)) continue;
				reported.add(error.message);
				failures.push(`${error.message}\n--- document ---\n${query.trim()}`);
			}
		}
		expect(failures).toEqual([]);
	});

	it('the subscription asks for exactly SNAPSHOT_FIELDS', async () => {
		await exerciseEveryDocument();
		const subscription = sent.find((q) => q.trimStart().startsWith('subscription'));
		expect(subscription).toBeDefined();

		const sub = parse(subscription!).definitions[0];
		if (sub.kind !== 'OperationDefinition') throw new Error('expected an operation definition');
		const root = sub.selectionSet.selections[0];
		if (root.kind !== 'Field' || !root.selectionSet) throw new Error('expected deliverySession with a selection');
		expect(root.name.value).toBe('deliverySession');

		// A stream that omitted a field the page renders would leave it undefined
		// only after the first pushed frame replaced the fetched snapshot, so the
		// two selections must stay identical.
		const expected = parse(`{ ${SNAPSHOT_FIELDS} }`).definitions[0];
		if (expected.kind !== 'OperationDefinition') throw new Error('expected an operation definition');
		expect(print(root.selectionSet)).toBe(print(expected.selectionSet));
	});
});
