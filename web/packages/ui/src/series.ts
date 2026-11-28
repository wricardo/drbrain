export interface SeriesPointInput {
	/** Position on the shared x axis: a tick for a clocked game, a move for Tesla. */
	tick: number;
	value: number;
}

export interface SeriesInput {
	sessionId: string;
	/** Second grouping id (a delivery city); games without one pass "". */
	cityId: string;
	points: SeriesPointInput[];
}

export interface ChartPoint {
	tick: number;
	value: number;
}

export interface ChartTick {
	value: number;
	x: number;
	y: number;
	label: string;
}

export interface ChartSeries {
	sessionId: string;
	cityId: string;
	points: ChartPoint[];
	path: string;
	/** Set when the series has one point; the component draws a dot. */
	dot: { x: number; y: number } | null;
	last: ChartPoint | null;
	colorIndex: number;
}

export interface SeriesChartModel {
	width: number;
	height: number;
	plot: { left: number; top: number; width: number; height: number };
	xTicks: ChartTick[];
	yTicks: ChartTick[];
	series: ChartSeries[];
}

export interface SeriesChartOptions {
	width?: number;
	height?: number;
	/** Number of labelled grid lines per axis. */
	tickCount?: number;
}

const compactFormat = new Intl.NumberFormat('en-US', {
	notation: 'compact',
	maximumFractionDigits: 1
});

/**
 * Evenly spaced grid values across [min, max].
 *
 * When the range is a whole number of steps, the steps are integers: an axis
 * for an integer counter must not mark 1.25 and 2.5, because a reader cannot
 * tell which plateau a labelled line belongs to. A domain too small to divide
 * into `count` integer steps falls back to every integer in it.
 */
function ticks(min: number, max: number, count: number): number[] {
	const n = Math.max(2, Math.floor(count));
	if (min === max) return [min];
	const span = max - min;
	const integral = Number.isInteger(min) && Number.isInteger(max);
	if (integral && span <= 10) {
		// A small counter reads best at every value it can take.
		return Array.from({ length: span + 1 }, (_, i) => min + i);
	}
	const raw = span / (n - 1);
	const step = integral ? Math.max(1, Math.round(raw)) : raw;
	// Walk from min in whole steps and always include max, so the axis still
	// marks where the data ends. A step that lands within half a step of max is
	// dropped: it would sit on top of the max label ("28" beside "29").
	const out: number[] = [];
	const near = step / 2;
	for (let i = 0; i < n; i++) {
		const value = min + step * i;
		if (value > max) break;
		if (max - value < near && value !== min) break;
		out.push(value);
	}
	if (out[out.length - 1] !== max) out.push(max);
	return out;
}

/**
 * Keep one grid line per formatted label.
 *
 * A small or flat domain produces fractional grid lines whose labels collide
 * ("0" at 0 and 0.25, "1" at 0.5 and 1.0). The surviving line for a label is the
 * one nearest an integer, so "1" still marks 1.0 — collapsing to the first match
 * would pin "1" at 0.5 and misreport where the data ends.
 */
export function dedupeTickLabels(
	ticks: ChartTick[],
	format: (value: number) => string
): ChartTick[] {
	const best = new Map<string, ChartTick>();
	for (const tick of ticks) {
		const label = format(tick.value);
		const off = Math.abs(tick.value - Math.round(tick.value));
		const kept = best.get(label);
		if (!kept || off < Math.abs(kept.value - Math.round(kept.value))) best.set(label, tick);
	}
	return ticks.filter((tick) => best.get(format(tick.value)) === tick);
}

/**
 * Build the SVG geometry for an overlay indexed by a shared integer axis.
 *
 * The y axis always includes zero: hiding the baseline exaggerates small
 * movements. The x axis spans every selected session, so sessions played at
 * different times (or with different move counts) share one scale.
 */
export function buildSeriesChart(
	series: SeriesInput[],
	options: SeriesChartOptions = {}
): SeriesChartModel {
	const width = options.width ?? 960;
	const height = options.height ?? 360;
	const tickCount = options.tickCount ?? 5;
	const left = 68;
	const right = 16;
	const top = 16;
	const bottom = 36;
	const plot = { left, top, width: width - left - right, height: height - top - bottom };

	let minTick = 0;
	let maxTick = 0;
	let minValue = 0;
	let maxValue = 0;
	for (const s of series) {
		for (const p of s.points) {
			if (!Number.isFinite(p.tick) || !Number.isFinite(p.value)) continue;
			minTick = Math.min(minTick, p.tick);
			maxTick = Math.max(maxTick, p.tick);
			minValue = Math.min(minValue, p.value);
			maxValue = Math.max(maxValue, p.value);
		}
	}
	if (maxTick === minTick) maxTick = minTick + 1;
	if (maxValue === minValue) maxValue = minValue + Math.max(1, Math.abs(minValue) * 0.1);

	const x = (tick: number) => plot.left + ((tick - minTick) / (maxTick - minTick)) * plot.width;
	const y = (value: number) =>
		plot.top + plot.height - ((value - minValue) / (maxValue - minValue)) * plot.height;

	const xTicks = ticks(minTick, maxTick, tickCount).map((value) => ({
		value,
		x: x(value),
		y: plot.top + plot.height,
		label: compactFormat.format(Math.round(value))
	}));
	const yTicks = ticks(minValue, maxValue, tickCount).map((value) => ({
		value,
		x: plot.left,
		y: y(value),
		label: ''
	}));

	const chartSeries = series.map((s, index) => {
		const points = s.points.filter((p) => Number.isFinite(p.tick) && Number.isFinite(p.value));
		const path =
			points.length === 1
				? `M${x(points[0].tick).toFixed(2)} ${y(points[0].value).toFixed(2)} h0.01`
				: points
						.map((p, i) => `${i === 0 ? 'M' : 'L'}${x(p.tick).toFixed(2)} ${y(p.value).toFixed(2)}`)
						.join(' ');
		return {
			sessionId: s.sessionId,
			cityId: s.cityId,
			points,
			path,
			dot:
				points.length === 1
					? { x: x(points[0].tick), y: y(points[0].value) }
					: null,
			last: points.length > 0 ? points[points.length - 1] : null,
			colorIndex: index % 6
		};
	});

	return { width, height, plot, xTicks, yTicks, series: chartSeries };
}
