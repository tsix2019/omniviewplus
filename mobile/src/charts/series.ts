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

/** A point the chart can use: a finite time and a finite value (NaN, Infinity and null are skipped). */
function usable(point: ChartPoint): boolean {
  return Number.isFinite(point.ts) && Number.isFinite(point.value);
}

/** The usable points of a series in time order. */
function usablePoints(series: ChartSeries): ChartPoint[] {
  return series.points.filter(usable).sort((a, b) => a.ts - b.ts);
}

function emptyRow(ts: number): ChartRow {
  return { ts, s0: null, s1: null, s2: null, s3: null, s4: null, s5: null, s6: null, s7: null };
}

/**
 * Thins rows to at most `maxRows` equal time buckets. Each bucket keeps the highest
 * value of every series so a short spike is not averaged away, and is stamped with
 * the newest time in it so the latest point keeps its time. A bucket where a series
 * has no finite value stays a gap.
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
      if (value !== null && Number.isFinite(value) && (current === null || value > current)) bucket[key] = value;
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
      if (!usable(point)) continue;
      const row = byTs.get(point.ts) ?? emptyRow(point.ts);
      row[keys[index]] = point.value;
      byTs.set(point.ts, row);
    }
  });
  const rows = [...byTs.values()].sort((a, b) => a.ts - b.ts);
  bridgeCadence(rows, keys);
  return { rows: downsampleRows(rows, keys), keys };
}

/**
 * How many times longer than the series' neighbouring intervals an interval may be
 * and still be its normal cadence; a longer one is a real gap (the agent was away).
 */
export const GAP_FACTOR = 3;

/**
 * Series of one chart may be sampled at other rates or times (another source, or a
 * per-second report next to a per-minute one). Rows exist wherever any series has a
 * point, and with connectMissingData={false} a line breaks at every row where its own
 * series has none, so the slower series would draw as dots (p4-03 amendment, Task 8
 * review M3). Such a row gets the value on the straight line between the series'
 * points around it, which draws exactly the segment a connected line would; the
 * statistics and "Show data" still use the real points only. A real gap stays empty:
 * an interval more than GAP_FACTOR times the longer of its neighbouring intervals, or
 * any interval of a series with only two points (its cadence is unknown).
 */
function bridgeCadence(rows: ChartRow[], keys: readonly SeriesKey[]): void {
  for (const key of keys) {
    const at: number[] = [];
    rows.forEach((row, index) => {
      if (row[key] !== null) at.push(index);
    });
    for (let k = 0; k + 1 < at.length; k += 1) {
      const from = at[k];
      const to = at[k + 1];
      if (to - from < 2) continue;
      const span = rows[to].ts - rows[from].ts;
      const before = k > 0 ? rows[from].ts - rows[at[k - 1]].ts : 0;
      const after = k + 2 < at.length ? rows[at[k + 2]].ts - rows[to].ts : 0;
      const usual = Math.max(before, after);
      if (usual <= 0 || span > GAP_FACTOR * usual) continue;
      const start = rows[from][key] as number;
      const end = rows[to][key] as number;
      for (let i = from + 1; i < to; i += 1) {
        rows[i][key] = start + ((end - start) * (rows[i].ts - rows[from].ts)) / span;
      }
    }
  }
}

/**
 * Series with distinct ids: the chart keys its legend and text lines by id, and two
 * sources (or two devices) can name a series the same way. A repeated id gets "#2",
 * "#3" and so on. Returns the same array when the ids are already distinct.
 */
export function uniqueSeriesIds(series: readonly ChartSeries[]): readonly ChartSeries[] {
  if (new Set(series.map((s) => s.id)).size === series.length) return series;
  const used = new Set<string>();
  return series.map((s) => {
    let id = s.id;
    for (let n = 2; used.has(id); n += 1) id = `${s.id}#${n}`;
    used.add(id);
    return id === s.id ? s : { ...s, id };
  });
}

/**
 * Points with a value but no drawn neighbour on either side. A line with
 * connectMissingData={false} draws nothing for them (a lone first point, or a point
 * between two gaps), so the chart marks them with a dot.
 */
export function isolatedPoints<P extends { yValue: number | null | undefined }>(points: readonly P[]): P[] {
  const drawn = (p: P | undefined) => p !== undefined && typeof p.yValue === 'number' && Number.isFinite(p.yValue);
  return points.filter((p, i) => drawn(p) && !drawn(points[i - 1]) && !drawn(points[i + 1]));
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

/** Fewer points than this always read as steady: a handful of samples is mostly noise. */
export const MIN_TREND_POINTS = 8;

/**
 * The direction of a series over its range (values in time order): the mean of its
 * first quarter against the mean of its last quarter. The change must reach a fifth of
 * the series' spread, so noise and a single spike are not a trend, and 2% of its mean
 * size, so a tiny drift on a flat series (disk 50.0% to 50.2%) is not either.
 */
export function seriesTrend(values: readonly number[]): Trend {
  if (values.length < MIN_TREND_POINTS) return 'steady';
  const { min, max } = extent(values);
  const spread = max - min;
  if (spread === 0) return 'steady';
  const quarter = Math.ceil(values.length / 4);
  const change = mean(values.slice(-quarter)) - mean(values.slice(0, quarter));
  if (Math.abs(change) < Math.max(spread / 5, Math.abs(mean(values)) * 0.02)) return 'steady';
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

/** Statistics over every usable point of the series (not only the drawn ones), in time order. */
export function seriesStats(series: ChartSeries): SeriesStats | null {
  const values = usablePoints(series).map((p) => p.value);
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
