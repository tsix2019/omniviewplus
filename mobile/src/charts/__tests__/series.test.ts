import type { MetricSeries } from '@/api/types';

import { formatTick, rangeWindow, RANGE_KEYS, RANGE_MS, RANGE_REFRESH_MS } from '../ranges';
import {
  downsampleRows,
  formatValue,
  fromMetricSeries,
  isolatedPoints,
  MAX_CHART_POINTS,
  seriesStats,
  seriesTrend,
  SERIES_KEYS,
  toRows,
  uniqueSeriesIds,
  type ChartRow,
  type ChartSeries,
} from '../series';

describe('ranges', () => {
  it('ends the window now', () => {
    expect(rangeWindow('24h', 100_000_000)).toEqual({ from: 100_000_000 - 86_400_000, to: 100_000_000 });
    expect(RANGE_MS['30d']).toBe(30 * 86_400_000);
    expect(RANGE_KEYS).toEqual(['1h', '24h', '7d', '30d']);
  });

  it('refreshes short ranges only', () => {
    expect(RANGE_REFRESH_MS).toEqual({ '1h': 60_000, '24h': 300_000, '7d': false, '30d': false });
  });

  it('labels short ranges with the time and long ones with the date', () => {
    const ts = new Date(2026, 11, 10, 9, 5).getTime();
    expect(formatTick(ts, '1h')).toBe('09:05');
    expect(formatTick(ts, '24h')).toBe('09:05');
    expect(formatTick(ts, '7d')).toBe('12-10');
    expect(formatTick(ts, '30d')).toBe('12-10');
  });
});

describe('fromMetricSeries', () => {
  it('uses the average and sorts by time', () => {
    const list: MetricSeries[] = [
      {
        device_id: 1,
        metric: 'disk.usage',
        label: '/',
        points: [
          { ts: 2, avg: 20, max: 25 },
          { ts: 1, avg: 10, max: 15 },
        ],
      },
    ];
    expect(fromMetricSeries(list, (s) => s.label)).toEqual([
      {
        id: 'disk.usage|/',
        name: '/',
        points: [
          { ts: 1, value: 10 },
          { ts: 2, value: 20 },
        ],
      },
    ]);
  });
});

describe('toRows', () => {
  it('merges series by time and leaves gaps as null', () => {
    const series: ChartSeries[] = [
      { id: 'a', name: 'A', points: [{ ts: 1, value: 1 }, { ts: 3, value: 3 }] },
      { id: 'b', name: 'B', points: [{ ts: 2, value: 20 }, { ts: 3, value: 30 }] },
    ];
    const { rows, keys } = toRows(series);
    expect(keys).toEqual(['s0', 's1']);
    expect(rows.map((r) => [r.ts, r.s0, r.s1])).toEqual([
      [1, 1, null],
      [2, null, 20],
      [3, 3, 30],
    ]);
  });

  it('draws at most eight series', () => {
    const many: ChartSeries[] = Array.from({ length: 10 }, (_, i) => ({ id: `${i}`, name: `${i}`, points: [{ ts: 1, value: i }] }));
    expect(toRows(many).keys).toEqual([...SERIES_KEYS]);
  });

  // Preflight C7: a focused device reports every second, so an hour of raw points is 3600 per series.
  it('skips points without a finite value', () => {
    const series: ChartSeries[] = [
      {
        id: 'a',
        name: 'A',
        points: [
          { ts: 1, value: 1 },
          { ts: 2, value: Number.NaN },
          { ts: 3, value: null as unknown as number },
          { ts: 4, value: Number.POSITIVE_INFINITY },
        ],
      },
    ];
    expect(toRows(series).rows.map((r) => [r.ts, r.s0])).toEqual([[1, 1]]);
  });

  it('thins an hour of per-second points to the chart limit', () => {
    const points = Array.from({ length: 3600 }, (_, i) => ({ ts: i * 1000, value: i % 10 }));
    const { rows } = toRows([{ id: 'cpu', name: 'CPU', points }]);
    expect(rows.length).toBeLessThanOrEqual(MAX_CHART_POINTS);
    expect(rows.length).toBeGreaterThan(MAX_CHART_POINTS / 2);
    expect(rows[rows.length - 1].ts).toBe(3_599_000);
  });
});

// p4-03 amendment (Task 10): series of one chart may come from different sources.
describe('series of different sources in one chart', () => {
  it('joins a slower series across the rows of a faster one', () => {
    // A reports every second, B every five seconds at other times.
    const a = Array.from({ length: 11 }, (_, i) => ({ ts: i * 1000, value: 10 }));
    const b = [500, 5500, 10_500].map((ts, i) => ({ ts, value: 20 + i * 10 }));
    const { rows } = toRows([
      { id: 'a', name: 'A', points: a },
      { id: 'b', name: 'B', points: b },
    ]);
    // Inside each series' own time span no row is left empty, so no line breaks.
    expect(rows.filter((r) => r.ts <= 10_000).every((r) => r.s0 !== null)).toBe(true);
    expect(rows.filter((r) => r.ts >= 500 && r.ts <= 10_500).every((r) => r.s1 !== null)).toBe(true);
    // The filled values lie on the straight line between the real points.
    expect(rows.find((r) => r.ts === 3000)?.s1).toBeCloseTo(25);
    expect(rows.find((r) => r.ts === 500)?.s0).toBe(10);
    // Outside its span a series stays empty.
    expect(rows.find((r) => r.ts === 0)?.s1).toBeNull();
    expect(rows.find((r) => r.ts === 10_500)?.s0).toBeNull();
  });

  it('keeps a real gap of a series empty', () => {
    const a = [0, 1000, 2000, 20_000, 21_000, 22_000].map((ts) => ({ ts, value: 1 }));
    const b = Array.from({ length: 23 }, (_, i) => ({ ts: i * 1000, value: 2 }));
    const { rows } = toRows([
      { id: 'a', name: 'A', points: a },
      { id: 'b', name: 'B', points: b },
    ]);
    expect(rows.filter((r) => r.ts > 2000 && r.ts < 20_000).every((r) => r.s0 === null)).toBe(true);
    expect(rows.every((r) => r.s1 === 2)).toBe(true);
  });

  it('gives every series its own id even when two sources share one', () => {
    const series: ChartSeries[] = [
      { id: 'cpu.usage|', name: 'nas', points: [] },
      { id: 'cpu.usage|', name: 'pi', points: [] },
      { id: 'cpu.usage|#2', name: 'router', points: [] },
      { id: 'mem.usage|', name: 'nas', points: [] },
    ];
    const ids = uniqueSeriesIds(series).map((s) => s.id);
    expect(new Set(ids).size).toBe(4);
    expect(ids[0]).toBe('cpu.usage|');
    expect(ids[3]).toBe('mem.usage|');
    // Unique ids come back as the same array.
    const unique = series.slice(3);
    expect(uniqueSeriesIds(unique)).toBe(unique);
  });
});

function row(ts: number, s0: number | null, s1: number | null = null): ChartRow {
  return { ts, s0, s1, s2: null, s3: null, s4: null, s5: null, s6: null, s7: null };
}

describe('downsampleRows', () => {
  it('keeps short data as it is', () => {
    const rows = [row(1, 1), row(2, 2)];
    expect(downsampleRows(rows, ['s0'], 4)).toBe(rows);
  });

  it('keeps the highest value of each time bucket so spikes survive', () => {
    const rows = [row(0, 1, 5), row(1, 9, null), row(2, 2, 4), row(3, 3, 1), row(4, 1, null), row(5, 2, null)];
    const out = downsampleRows(rows, ['s0', 's1'], 3);
    expect(out.map((r) => [r.ts, r.s0, r.s1])).toEqual([
      // Each bucket is stamped with its newest time, so the newest point keeps its time.
      [1, 9, 5],
      [3, 3, 4],
      [5, 2, null],
    ]);
  });

  it('ignores values that are not finite numbers', () => {
    const rows = [row(0, Number.NaN), row(1, 3), row(2, 1), row(3, Number.NaN), row(4, 1), row(5, 2)];
    expect(downsampleRows(rows, ['s0'], 3).map((r) => r.s0)).toEqual([3, 1, 2]);
  });

  it('keeps a gap where a whole bucket has no value', () => {
    const rows = [row(0, 1), row(1, 1), row(2, null), row(3, null), row(4, 1), row(5, 1)];
    expect(downsampleRows(rows, ['s0'], 3).map((r) => r.s0)).toEqual([1, null, 1]);
  });
});

describe('isolatedPoints', () => {
  const p = (yValue: number | null) => ({ yValue });

  it('finds points with no drawn neighbour', () => {
    expect(isolatedPoints([p(1)])).toEqual([p(1)]);
    expect(isolatedPoints([p(1), p(2), p(null), p(4), p(null), p(6), p(7)])).toEqual([p(4)]);
    expect(isolatedPoints([p(null), p(2), p(null)])).toEqual([p(2)]);
    expect(isolatedPoints([p(1), p(2)])).toEqual([]);
    expect(isolatedPoints([])).toEqual([]);
  });
});

describe('seriesTrend', () => {
  it('compares the start of the range with the end', () => {
    expect(seriesTrend([10, 20, 30, 40, 50, 60, 70, 80])).toBe('up');
    expect(seriesTrend([80, 70, 60, 50, 40, 30, 20, 10])).toBe('down');
  });

  it('calls short series steady', () => {
    expect(seriesTrend([10, 20, 30, 40, 50, 60, 70])).toBe('steady');
  });

  it('calls a change that is tiny next to the values steady', () => {
    // Spread 0.2 on a mean of 50: a fifth of the spread would count, 2% of the mean does not.
    expect(seriesTrend([50, 50, 50.05, 50.05, 50.1, 50.1, 50.15, 50.2])).toBe('steady');
  });

  it('calls noise and a single spike steady', () => {
    expect(seriesTrend([40, 45, 38, 44, 41, 39, 46, 40])).toBe('steady');
    expect(seriesTrend([10, 10, 10, 1000, 10, 10, 10, 11])).toBe('steady');
    expect(seriesTrend([5, 5, 5])).toBe('steady');
    expect(seriesTrend([5])).toBe('steady');
  });
});

describe('seriesStats', () => {
  it('summarizes a series', () => {
    expect(
      seriesStats({ id: 'a', name: 'CPU', points: [{ ts: 1, value: 10 }, { ts: 2, value: 30 }, { ts: 3, value: 20 }] }),
    ).toEqual({ name: 'CPU', min: 10, avg: 20, max: 30, last: 20, count: 3, trend: 'steady' });
    expect(seriesStats({ id: 'a', name: 'CPU', points: [] })).toBeNull();
  });

  it('reads the latest value and the trend in time order', () => {
    const points = [8, 1, 7, 2, 6, 3, 5, 4].map((ts) => ({ ts, value: ts * 10 }));
    expect(seriesStats({ id: 'a', name: 'A', points })).toMatchObject({ last: 80, trend: 'up' });
  });

  it('skips points without a finite value', () => {
    const points = [
      { ts: 1, value: 10 },
      { ts: 2, value: Number.NaN },
      { ts: 3, value: 30 },
      { ts: 4, value: null as unknown as number },
    ];
    expect(seriesStats({ id: 'a', name: 'A', points })).toEqual({
      name: 'A',
      min: 10,
      avg: 20,
      max: 30,
      last: 30,
      count: 2,
      trend: 'steady',
    });
    expect(seriesStats({ id: 'a', name: 'A', points: [{ ts: 1, value: Number.NaN }] })).toBeNull();
  });

  it('uses every point, not only the drawn ones', () => {
    const points = Array.from({ length: 3600 }, (_, i) => ({ ts: i, value: i === 1234 ? -5 : 1 }));
    expect(seriesStats({ id: 'a', name: 'A', points })).toMatchObject({ min: -5, max: 1, count: 3600 });
  });
});

describe('formatValue', () => {
  it('formats by unit with the panel units', () => {
    expect(formatValue(12.345, 'percent')).toBe('12.3%');
    // Rates use binary units, the same as the web panel (p4-03 Task 2 fix).
    expect(formatValue(1_500_000, 'rate')).toBe('1.4 MiB/s');
    expect(formatValue(1500, 'ms')).toBe('1.5 s');
    expect(formatValue(null, 'ms')).toBe('—');
  });
});
