import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
import Keyring from './Keyring.svelte';

afterEach(cleanup);

const ring = (keys: string[], doors: string[], keysHeld: string[]) =>
	render(Keyring, { map: { keys, doors }, state: { keysHeld } });

describe('Keyring', () => {
	it('marks the keys the run holds and counts the doors still locked', () => {
		ring(['a', 'b'], ['A', 'B'], ['a']);
		expect(screen.getByTestId('key-a').getAttribute('data-held')).toBe('true');
		expect(screen.getByTestId('key-b').getAttribute('data-held')).toBe('false');
		expect(screen.getByTestId('doors-locked').textContent).toContain('1 of 2 doors locked');
	});

	it('says every door is open once the keys are held, and renders nothing without locks', () => {
		ring(['a'], ['A'], ['a']);
		expect(screen.getByTestId('doors-locked').textContent).toContain('all 1 door open');
		cleanup();
		ring([], [], []);
		expect(screen.queryByTestId('keyring')).toBeNull();
	});

	it('describes held, missing and locked state for screen readers', () => {
		ring(['a', 'b'], ['A', 'B'], ['b']);
		expect(screen.getByTestId('keyring').getAttribute('aria-label')).toBe(
			'Keys: missing a, holding b. Doors: 1 of 2 locked.'
		);
	});
});
