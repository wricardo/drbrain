import { describe, expect, it } from 'vitest';
import { describeError, lossReasonText } from './errors';

describe('describeError', () => {
	it('extracts extensions.code from urql CombinedError-like objects', () => {
		const d = describeError({
			graphQLErrors: [{ message: 'game is over', extensions: { code: 'SESSION_TERMINAL' } }]
		});
		expect(d.code).toBe('SESSION_TERMINAL');
		expect(d.message).toBe('game is over');
		expect(d.title).toMatch(/reset/i);
	});

	it('handles graphql-ws error arrays', () => {
		expect(describeError([{ message: 'nope', extensions: { code: 'NOT_FOUND' } }]).code).toBe('NOT_FOUND');
	});

	it('reports network errors without a code', () => {
		const d = describeError({ graphQLErrors: [], networkError: { message: 'Failed to fetch' } });
		expect(d).toMatchObject({ code: null, message: 'Check your connection and try again.' });
	});

	it('falls back for unknown codes and plain errors', () => {
		expect(describeError({ graphQLErrors: [{ message: 'x', extensions: { code: 'WEIRD' } }] }).title).toBe('That didn’t work');
		expect(describeError(new Error('boom')).message).toBe('boom');
	});

	it('explains the move-limit loss', () => {
		expect(lossReasonText('MOVE_LIMIT')).toMatch(/moves/);
		expect(lossReasonText(null)).toMatch(/finish/);
	});
});
