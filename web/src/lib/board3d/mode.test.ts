import { describe, expect, it } from 'vitest';
import { readBoardMode, saveBoardMode } from './mode';

describe('board mode', () => {
	it('defaults to 3D and remembers 2D per key', () => {
		localStorage.clear();
		expect(readBoardMode('key')).toBe('3d');
		saveBoardMode('key', '2d');
		expect(readBoardMode('key')).toBe('2d');
		expect(readBoardMode('other')).toBe('3d');
		saveBoardMode('key', '3d');
		expect(readBoardMode('key')).toBe('3d');
	});
});
