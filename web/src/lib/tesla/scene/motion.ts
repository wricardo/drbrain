import type { Placement, Position } from './board';

export type Move = { fromPosition: Position; toPosition: Position };

const STEP_MS = 160;
const CATCH_UP_MS = 1000;
/** The server's bulk-move maximum; a longer jump means we missed updates. */
const MAX_QUEUED = 50;

/**
 * Confirmed moves to animate, or 'snap' to place the car directly.
 * `shown` counts the moves of this attempt that are already drawn or queued.
 */
export function planMotion(
	shown: { count: number; resetCount: number } | null,
	next: { moves: Move[]; resetCount: number },
	isVisible: (position: Position) => boolean,
	instant: boolean
): Move[] | 'snap' {
	if (!shown || instant || shown.resetCount !== next.resetCount || next.moves.length < shown.count) return 'snap';
	const steps = next.moves.slice(shown.count);
	// In fog, driving in from a tile that is hidden again would show where it was.
	if (steps.length > MAX_QUEUED || steps.some((step) => !isVisible(step.fromPosition))) return 'snap';
	return steps;
}

/** Long queues speed up so the car catches up in about a second. */
export function stepDuration(remaining: number): number {
	return Math.min(STEP_MS, CATCH_UP_MS / remaining);
}

/** Counter-clockwise quarter turns from north for a one-tile step. */
export function turnsFor(from: Position, to: Position): number {
	if (to.x !== from.x) return to.x < from.x ? 1 : 3;
	return to.y > from.y ? 2 : 0;
}

/** The equivalent of `angle` nearest to `from`, so the car turns the short way. */
export function nearestAngle(from: number, angle: number): number {
	return angle + Math.round((from - angle) / (2 * Math.PI)) * 2 * Math.PI;
}

/** The strip between two tiles, identical for both driving directions. */
export function trailStrip({ fromPosition: from, toPosition: to }: Move): Placement<'Trail'> {
	const start = from.y > to.y || (from.y === to.y && from.x < to.x) ? from : to;
	const end = start === from ? to : from;
	return { piece: 'Trail', x: start.x, y: start.y, turns: turnsFor(start, end) };
}
