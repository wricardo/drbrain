import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import Board from './Board.svelte';
import type { GameState, LevelView } from '../types';

afterEach(cleanup);

const view = (level = 0): LevelView => ({
	level,
	levelCount: 3,
	rows: ['So..', 'oUo.', '2..2'],
	portals: [
		{ glyph: '2', a: { level, x: 0, y: 2 }, b: { level, x: 3, y: 2 } },
		{ glyph: '2', a: { level, x: 3, y: 2 }, b: { level, x: 0, y: 2 } }
	],
	keys: [],
	doors: []
});

const game = (level: number, x: number, y: number, moves = 0): GameState => ({
	pos: { level, x, y }, moves, status: 'PLAYING', lossReason: null, path: [{ level: 0, x: 0, y: 0 }, { level, x, y }], keysHeld: []
});

/** One corridor: S, key a, door A, stone, stone. */
const lockView = (): LevelView => ({ level: 0, levelCount: 1, rows: ['SaAoo'], portals: [], keys: [], doors: [] });

describe('Board', () => {
	it('draws the visible level: tiles and one pipe for a portal pair', () => {
		render(Board, { view: view(), game: game(0, 1, 1) });
		expect(screen.getAllByTestId('tile-stone')).toHaveLength(3);
		expect(screen.getAllByTestId('hole')).toHaveLength(2);
		expect(screen.getAllByTestId('pipe')).toHaveLength(1);
		expect(screen.getByTestId('board').getAttribute('aria-label')).toMatch(/Level 1 of 3.*column 1, row 1/);
	});

	it('keeps the miner visible on a stairs tile and says how to use the stairs again', () => {
		render(Board, { view: view(), game: game(0, 1, 1) });
		const b = screen.getByTestId('board');
		expect(screen.getByTestId('miner-on-stairs')).toBeTruthy();
		expect(b.getAttribute('aria-label')).toMatch(/standing on the stairs up; step off and back on/);
		expect(screen.getByTestId('miner')).toBeTruthy();
	});

	it('does not mention stairs when standing on a stone', () => {
		render(Board, { view: view(), game: game(0, 0, 1) });
		expect(screen.queryByTestId('miner-on-stairs')).toBeNull();
		expect(screen.getByTestId('board').getAttribute('aria-label')).not.toMatch(/stairs/);
	});

	it('draws a remembered level read-only: no miner, no taps, labelled as remembered', () => {
		render(Board, { view: view(1), remembered: true, game: game(2, 1, 1), onmove: vi.fn() });
		expect(screen.queryByTestId('miner')).toBeNull();
		expect(screen.queryAllByTestId(/^tap-/)).toHaveLength(0);
		const b = screen.getByTestId('board');
		expect(b.getAttribute('aria-label')).toMatch(/Remembered from earlier/);
		expect(b.getAttribute('data-remembered')).toBe('true');
	});

	it('steps toward a clicked neighbouring tile', async () => {
		const onmove = vi.fn();
		render(Board, { view: view(), game: game(0, 1, 1), onmove });
		expect(screen.getAllByTestId(/^tap-/)).toHaveLength(4);
		await fireEvent.click(screen.getByTestId('tap-right'));
		await fireEvent.click(screen.getByTestId('tap-up'));
		expect(onmove.mock.calls.map((c) => c[0])).toEqual(['RIGHT', 'UP']);
	});

	it('draws a key and a shut door, then dims the key and opens the door once it is held', () => {
		render(Board, { view: lockView(), game: game(0, 0, 0) });
		expect(screen.getByTestId('key').getAttribute('data-letter')).toBe('a');
		expect(screen.getByTestId('key').getAttribute('data-spent')).toBe('false');
		expect(screen.getByTestId('door').getAttribute('data-letter')).toBe('A');
		expect(screen.getByTestId('door').getAttribute('data-open')).toBe('false');
		render(Board, { view: lockView(), game: { ...game(0, 0, 0), keysHeld: ['a'] } });
		const keys = screen.getAllByTestId('key');
		const doors = screen.getAllByTestId('door');
		expect(keys[keys.length - 1].getAttribute('data-spent')).toBe('true');
		expect(doors[doors.length - 1].getAttribute('data-open')).toBe('true');
	});

	it('flashes the bump outline only when the latest move was blocked', () => {
		const ev = { move: 2, direction: 'LEFT', from: { level: 0, x: 0, y: 0 }, stepped: { level: 0, x: 0, y: 0 }, to: { level: 0, x: 0, y: 0 }, blocked: true, via: 'NONE', collectedKey: null, status: 'PLAYING', lossReason: null } as const;
		const { unmount } = render(Board, { view: view(), game: game(0, 0, 0, 2), lastEvent: ev });
		expect(screen.getByTestId('bump')).toBeTruthy();
		unmount();
		render(Board, { view: view(), game: game(0, 0, 0, 3), lastEvent: ev });
		expect(screen.queryByTestId('bump')).toBeNull();
	});
});
