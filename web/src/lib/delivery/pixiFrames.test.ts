import { describe, expect, it } from 'vitest';
import { terrainFrame, vehicleFrame } from './pixiFrames';

describe('Delivery atlas frame mapping', () => {
	it('maps each server glyph and obscured or unknown tiles', () => {
		expect(['.', ',', '#', 'B', 'D', 'C', 'K', 'H', 'h', 'L', 'X', '?', '1', '!'].map(glyph => terrainFrame(glyph)))
			.toEqual([0, 4, 5, 7, 8, 9, 10, 11, 11, 12, 13, 14, 0, 15]);
		expect(terrainFrame('B', 1, 0)).toBe(6);
	});
	it('selects class, cargo and stranded rows from snapshots', () => {
		expect(['scooter', 'cargo_bike', 'van', 'truck'].map(className => vehicleFrame({ className, cargo: [] }))).toEqual([0, 1, 2, 3]);
		expect(vehicleFrame({ className: 'van', cargo: ['order'] })).toBe(6);
		expect(vehicleFrame({ className: 'truck', cargo: ['order'], state: 'STRANDED' })).toBe(11);
	});
});
