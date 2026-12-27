/** Darkens a 0xRRGGBB tint, used for spent keys and other faded pieces. */
export function dimTint(tint: number, factor: number): number {
	const channel = (shift: number) => Math.round(((tint >> shift) & 255) * factor);
	return (channel(16) << 16) | (channel(8) << 8) | channel(0);
}
