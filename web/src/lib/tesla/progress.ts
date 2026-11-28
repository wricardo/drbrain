export type ProgressMetric = 'TOTAL_MOVES' | 'RESETS' | 'PARKS_SINCE_RESET' | 'MOVES_SINCE_RESET';

/** One session's sampled series, as the server returns it. */
export interface ProgressSeries {
	sessionId: string;
	points: { move: number; value: number }[];
}

/** A series shaped for the shared chart: the x axis is the run's move count. */
export interface ProgressSeriesInput {
	sessionId: string;
	cityId: string;
	points: { tick: number; value: number }[];
}

/** One chart in the progress set. */
export interface ProgressChart {
	metric: ProgressMetric;
	id: string;
	title: string;
	description: string;
	/**
	 * True when a reset drops the line back to zero (parks and moves within the
	 * current attempt), so the chart reads as "how this attempt went".
	 */
	perAttempt?: boolean;
}

/**
 * The three stored counters. The x axis is the total move count for all of
 * them, so a run's whole history stays on one scale and the attempt counters
 * show the restart as a vertical drop.
 */
export const PROGRESS_CHARTS: ProgressChart[] = [
	{
		metric: 'TOTAL_MOVES',
		id: 'total-moves',
		title: 'Total moves',
		description: 'Every attempt so far, cumulative. A reset restarts the attempt, not the numbering.'
	},
	{
		metric: 'MOVES_SINCE_RESET',
		id: 'moves-since-reset',
		title: 'Moves since reset',
		description: 'Attempts spent in the current attempt. A reset drops it back to zero.',
		perAttempt: true
	},
	{
		metric: 'PARKS_SINCE_RESET',
		id: 'parks-since-reset',
		title: 'Parks since reset',
		description: 'Parks collected in the current attempt. A reset drops it back to zero.',
		perAttempt: true
	},
	{
		metric: 'RESETS',
		id: 'resets',
		title: 'Resets',
		description: 'How many times the run was restarted, cumulative.'
	}
];

const countFormat = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 });

/** Whole-number label for both axes; every stored counter is an integer. */
export function formatProgressValue(value: number): string {
	return countFormat.format(Math.round(value));
}

/** Reshape a server series onto the shared chart's tick/value axis. */
export function toSeriesInput(rows: ProgressSeries[]): ProgressSeriesInput[] {
	return rows.map((row) => ({
		sessionId: row.sessionId,
		cityId: '',
		points: row.points.map((p) => ({ tick: p.move, value: p.value }))
	}));
}

/** Empty metric set, so a screen can render before its first fetch. */
export function emptyProgress(): Record<ProgressMetric, ProgressSeries[]> {
	return { TOTAL_MOVES: [], RESETS: [], PARKS_SINCE_RESET: [], MOVES_SINCE_RESET: [] };
}

/** The newest value across the series: what the chart is at right now. */
export function latestValue(rows: ProgressSeries[]): number {
	let max = 0;
	for (const row of rows) {
		const last = row.points[row.points.length - 1];
		if (last && last.value > max) max = last.value;
	}
	return max;
}

/** Highest move number any series reaches; the window's upper bound. */
export function latestMove(rows: ProgressSeries[]): number {
	let max = 0;
	for (const row of rows) {
		const last = row.points[row.points.length - 1];
		if (last && last.move > max) max = last.move;
	}
	return max;
}

/** Most sessions one overlay may select; matches the server's cap. */
export const MAX_PROGRESS_SESSIONS = 6;

/** The label used in the checklist and the chart legend. */
export function progressLabel(s: { id: string; displayName: string | null }): string {
	if (s.displayName) return s.displayName;
	return `Session ${s.id}`;
}
