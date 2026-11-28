/** Frame order follows docs/delivery-pixijs-asset-prompt.md. */
export function terrainFrame(glyph: string, x = 0, y = 0): number {
	if (/^[1-9]$/.test(glyph)) return 0;
	// Vary roofs deterministically without using or revealing hidden map data.
	if (glyph === 'B') return (x * 7 + y * 13) % 4 === 0 ? 7 : 6;
	return ({ '.': 0, ',': 4, '#': 5, B: 6, D: 8, C: 9, K: 10, H: 11, h: 11, L: 12, X: 13, '?': 14 } as Record<string, number>)[glyph] ?? 15;
}

export function vehicleFrame(car: { className: string; cargo: readonly unknown[]; state?: string }): number {
	const name = car.className.toLowerCase();
	const column = name.includes('bike') ? 1 : name.includes('truck') ? 3 : name.includes('van') ? 2 : 0;
	return column + (car.state === 'STRANDED' ? 8 : car.cargo.length ? 4 : 0);
}
