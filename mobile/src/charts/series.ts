import type { MetricSeries } from '@/api/types';
import { DASH, formatLatency, formatPercent, formatRate } from '@/format/units';

/** Row keys of the chart data; a chart draws at most this many series. */
export const SERIES_KEYS = ['s0', 's1', 's2', 's3', 's4', 's5', 's6', 's7'] as const;

export type SeriesKey = (typeof SERIES_KEYS)[number];

/** One x position of the chart. victory-native needs a plain number x key and allows null y values (gaps). */
export type ChartRow = { ts: number } & Record<SeriesKey, number | null>;

/**
 * The most x positions a chart draws (preflight C7). A focused device reports every
 * second, so an hour of raw points is 3600 per series; a phone-wide chart cannot show
 * more than a few hundred.
 */
export const MAX_CHART_POINTS = 360;

export interface ChartPoint {
  ts: number;
  value: number;
}

export interface ChartSeries {
  id: string;
  name: string;
  points: ChartPoint[];
}

export type ChartUnit = 'percent' | 'rate' | 'ms';

export function fromMetricSeries(list: readonly MetricSeries[], nameFor: (series: MetricSeries) => string): ChartSeries[] {
  return list.map((series) => ({
    id: `${series.metric}|${series.label}`,
    name: nameFor(series),
    points: series.points.map((p) => ({ ts: p.ts, value: p.avg })).sort((a, b) => a.ts - b.ts),
  }));
}

function emptyRow(ts: number): ChartRow {
  return { ts, s0: null, s1: null, s2: null, s3: null, s4: null, s5: null, s6: null, s7: null };
}

/**
 * Thins rows to at most `maxRows` equal time buckets. Each bucket keeps the highest
 * value of every series so a short spike is not averaged away, and is stamped with
 * the newest time in it so the latest point keeps its time. A bucket where a series
 * has no value stays a gap.
 */
export function downsampleRows(rows: ChartRow[], keys: readonly SeriesKey[], maxRows = MAX_CHART_POINTS): ChartRow[] {
  if (rows.length <= maxRows) return rows;
  const first = rows[0].ts;
  const width = (rows[rows.length - 1].ts - first) / maxRows;
  const buckets: (ChartRow | undefined)[] = [];
  for (const row of rows) {
    const index = Math.min(maxRows - 1, Math.floor((row.ts - first) / width));
    const bucket = buckets[index] ?? emptyRow(row.ts);
    bucket.ts = Math.max(bucket.ts, row.ts);
    for (const key of keys) {
      const value = row[key];
      const current = bucket[key];
      if (value !== null && (current === null || value > current)) bucket[key] = value;
    }
    buckets[index] = bucket;
  }
  return buckets.filter((bucket): bucket is ChartRow => bucket !== undefined);
}

export function toRows(series: readonly ChartSeries[]): { rows: ChartRow[]; keys: SeriesKey[] } {
  const drawn = series.slice(0, SERIES_KEYS.length);
  const keys = SERIES_KEYS.slice(0, drawn.length);
  const byTs = new Map<number, ChartRow>();
  drawn.forEach((s, index) => {
    for (const point of s.points) {
      const row = byTs.get(point.ts) ?? emptyRow(point.ts);
      row[keys[index]] = point.value;
      byTs.set(point.ts, row);
    }
  });
  const rows = [...byTs.values()].sort((a, b) => a.ts - b.ts);
  return { rows: downsampleRows(rows, keys), keys };
}

export type Trend = 'up' | 'down' | 'steady';

function mean(values: readonly number[]): number {
  return values.reduce((a, b) => a + b, 0) / values.length;
}

/** Lowest and highest value, without spreading a long array into Math.min/Math.max. */
function extent(values: readonly number[]): { min: number; max: number } {
  let min = Infinity;
  let max = -Infinity;
  for (const value of values) {
    if (value < min) min = value;
    if (value > max) max = value;
  }
  return { min, max };
}

/**
 * The direction of a series over its range: the mean of its first quarter against the
 * mean of its last quarter. A change smaller than a fifth of the series' spread counts
 * as steady, so noise and a single spike are not reported as a trend.
 */
export function seriesTrend(values: readonly number[]): Trend {
  if (values.length < 2) return 'steady';
  const { min, max } = extent(values);
  const spread = max - min;
  if (spread === 0) return 'steady';
  const quarter = Math.ceil(values.length / 4);
  const change = mean(values.slice(-quarter)) - mean(values.slice(0, quarter));
  if (Math.abs(change) < spread / 5) return 'steady';
  return change > 0 ? 'up' : 'down';
}

export interface SeriesStats {
  name: string;
  min: number;
  avg: number;
  max: number;
  last: number;
  count: number;
  trend: Trend;
}

/** Statistics over every point of the series (not only the drawn ones). */
export function seriesStats(series: ChartSeries): SeriesStats | null {
  const values = series.points.map((p) => p.value);
  if (values.length === 0) return null;
  const { min, max } = extent(values);
  return {
    name: series.name,
    min,
    avg: mean(values),
    max,
    last: values[values.length - 1],
    count: values.length,
    trend: seriesTrend(values),
  };
}

export function formatValue(value: number | null, unit: ChartUnit): string {
  if (value === null) return DASH;
  if (unit === 'percent') return formatPercent(value);
  if (unit === 'rate') return formatRate(value);
  return formatLatency(value);
}
