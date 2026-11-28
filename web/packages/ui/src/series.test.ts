import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
import SeriesChart from './components/SeriesChart.svelte';
import { buildSeriesChart, dedupeTickLabels, type SeriesInput } from './series';

afterEach(cleanup);

const series: SeriesInput[] = [
	{
		sessionId: 'alpha',
		cityId: 'city',
		points: [
			{ tick: 0, value: 0 },
			{ tick: 100, value: 150 },
			{ tick: 200, value: 90 }
		]
	},
	{
		sessionId: 'beta',
		cityId: 'saopaulo',
		points: [
			{ tick: 0, value: 10 },
			{ tick: 250, value: 300 }
		]
	}
];

describe('buildSeriesChart', () => {
	it('spans every session on one tick axis and includes the zero baseline', () => {
		const chart = buildSeriesChart(series);
		expect(chart.series).toHaveLength(2);
		expect(chart.xTicks[0].value).toBe(0);
		expect(chart.xTicks.at(-1)?.value).toBe(250);
		expect(chart.yTicks.some((tick) => tick.value === 0)).toBe(true);
		expect(chart.xTicks[0].x).toBeLessThan(chart.xTicks.at(-1)!.x);
		expect(chart.series[0].path).toMatch(/^M/);
		expect(chart.series[0].last?.value).toBe(90);
		expect(chart.series[1].last?.value).toBe(300);
	});

	it('marks a single point for a visible dot', () => {
		const chart = buildSeriesChart([
			{ sessionId: 'one', cityId: 'city', points: [{ tick: 0, value: 0 }] }
		]);
		expect(chart.series[0].dot).not.toBeNull();
	});
});

describe('SeriesChart', () => {
	it('draws one path per session and names them in the legend', () => {
		render(SeriesChart, {
			series,
			labels: { alpha: 'Alpha city', beta: 'Beta city' },
			formatValue: (v) => String(Math.round(v))
		});
		expect(screen.getByTestId('series-chart')).toBeTruthy();
		expect(screen.getAllByTestId('series-legend')).toHaveLength(2);
		expect(screen.getByText('Alpha city')).toBeTruthy();
		expect(screen.getByText('Beta city')).toBeTruthy();
		expect(screen.getAllByText('300').length).toBeGreaterThan(0);
	});

	it('explains an empty window instead of drawing axes', () => {
		render(SeriesChart, { series: [] });
		expect(screen.getByText('No data in this window.')).toBeTruthy();
		expect(screen.queryByTestId('series-chart')).toBeNull();
	});

	it('marks integer grid lines on an integer domain', () => {
		// Resets 0→5 used to produce 0, 1.25, 2.5, 3.75, 5: the labels rounded to
		// "0, 1, 3, 4, 5" and the plateaus matched no labelled line at all.
		const chart = buildSeriesChart([
			{ sessionId: 'one', cityId: '', points: [{ tick: 0, value: 0 }, { tick: 78, value: 5 }] }
		]);
		const values = dedupeTickLabels(chart.yTicks, (v) => String(Math.round(v))).map((t) => t.value);
		expect(values).toEqual([0, 1, 2, 3, 4, 5]);
		expect(values.every(Number.isInteger)).toBe(true);
		// Every line stays inside the domain, and the top one is the maximum.
		expect(values.every((v) => v >= 0 && v <= 5)).toBe(true);
		expect(values[values.length - 1]).toBe(5);
	});

	it('keeps a wide integer domain inside its range with no duplicates', () => {
		const chart = buildSeriesChart([
			{ sessionId: 'one', cityId: '', points: [{ tick: 0, value: 0 }, { tick: 78, value: 29 }] }
		]);
		const values = dedupeTickLabels(chart.yTicks, (v) => String(Math.round(v))).map((t) => t.value);
		expect(values[values.length - 1]).toBe(29);
		expect(values.every((v) => v >= 0 && v <= 29)).toBe(true);
		expect(new Set(values).size).toBe(values.length);
		// A step landing next to the maximum would print "28" over "29".
		expect(values.some((v) => v !== 29 && 29 - v < 3)).toBe(false);
	});

	it('labels each y grid line once, at the integer it names', () => {
		// A 0→1 counter gives fractional grid lines (0, 0.25, 0.5, 0.75, 1). The
		// axis must show "1" once and at 1.0: collapsing to the first match would
		// pin it at 0.5, understating where the data ends.
		const ticks = buildSeriesChart([
			{ sessionId: 'one', cityId: '', points: [{ tick: 0, value: 0 }, { tick: 16, value: 1 }] }
		]).yTicks;
		const label = (v: number) => String(Math.round(v));
		const kept = dedupeTickLabels(ticks, label);
		expect(kept.map((t) => t.value)).toEqual([0, 1]);
		expect(kept.every((t) => Number.isInteger(t.value))).toBe(true);
		// The line kept for a label is the one nearest that integer value.
		expect(new Set(kept.map((t) => label(t.value))).size).toBe(kept.length);
	});
});
