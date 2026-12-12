import type { LatestValue, MetricSeries, MetricsResponse, StreamMetrics } from '@/api/types'
import type { ChartSeries } from '@/charts/options'
import type { ValueUnit } from '@/utils/format'

export const RANGES = ['1h', '6h', '24h', '7d', '30d', '1y'] as const
export type RangeKey = (typeof RANGES)[number]

const HOUR = 3_600_000
export const RANGE_MS: Record<RangeKey, number> = {
  '1h': HOUR,
  '6h': 6 * HOUR,
  '24h': 24 * HOUR,
  '7d': 7 * 24 * HOUR,
  '30d': 30 * 24 * HOUR,
  '1y': 365 * 24 * HOUR,
}

export function rangeWindow(range: RangeKey, now: number): { from: number; to: number } {
  return { from: now - RANGE_MS[range], to: now }
}

// The metrics of the device page, one history request per chart group. The
// hub refuses a request above 300 series, and per-core, per-mount, per-disk
// and per-NIC series add up fast on big hosts; split this way a refusal costs
// one group of charts, not the whole history.
export const HISTORY_GROUPS = [
  { id: 'system', metrics: ['cpu.usage', 'mem.usage', 'load.1', 'load.5', 'load.15'] },
  { id: 'cores', metrics: ['cpu.core.usage'] },
  { id: 'net', metrics: ['net.rx_bps', 'net.tx_bps'] },
  { id: 'disk', metrics: ['disk.usage'] },
  { id: 'diskio', metrics: ['diskio.read_bps', 'diskio.write_bps'] },
  { id: 'busy', metrics: ['diskio.busy'] },
] as const satisfies ReadonlyArray<{ id: string; metrics: readonly string[] }>

// Every metric drawn on the device page.
export const HISTORY_METRICS: readonly string[] = HISTORY_GROUPS.flatMap((g) => g.metrics)

const collator = new Intl.Collator(undefined, { numeric: true })

export function latestValue(latest: LatestValue[], metric: string, label = ''): number | null {
  return latest.find((v) => v.metric === metric && v.label === label)?.value ?? null
}

export function latestLabels(latest: LatestValue[], metric: string): string[] {
  return [...new Set(latest.filter((v) => v.metric === metric && v.label !== '').map((v) => v.label))].sort(collator.compare)
}

export function applySamples(latest: LatestValue[], ev: StreamMetrics): LatestValue[] {
  const next = latest.slice()
  for (const s of ev.samples) {
    const i = next.findIndex((v) => v.metric === s.metric && v.label === s.label)
    const value: LatestValue = { metric: s.metric, label: s.label, ts: ev.ts, value: s.value }
    if (i >= 0) next[i] = value
    else next.push(value)
  }
  return next
}

// appendLive adds one live report to a raw-resolution history and keeps only
// the last windowMs. Metrics in skip (groups the hub refused as too many
// series) stay out, so their charts keep the notice instead of a partial line.
export function appendLive(
  resp: MetricsResponse, ev: StreamMetrics, deviceId: number, windowMs: number, skip: readonly string[] = [],
): MetricsResponse {
  const cutoff = ev.ts - windowMs
  const series = resp.series.map((s) => ({ ...s, points: s.points.slice() }))
  for (const sample of ev.samples) {
    if (!HISTORY_METRICS.includes(sample.metric) || skip.includes(sample.metric)) continue
    let s = series.find((x) => x.metric === sample.metric && x.label === sample.label)
    if (!s) {
      s = { device_id: deviceId, metric: sample.metric, label: sample.label, points: [] }
      series.push(s)
    }
    const last = s.points[s.points.length - 1]
    if (last && ev.ts <= last.ts) continue
    s.points.push({ ts: ev.ts, avg: sample.value, max: sample.value })
  }
  for (const s of series) s.points = s.points.filter((p) => p.ts >= cutoff)
  return { from: Math.max(resp.from, cutoff), to: ev.ts, series, next_cursor: null }
}

export interface HistoryChart {
  id: string
  title: { key: string; params?: Record<string, string> }
  unit: ValueUnit
  yMax?: number
  series: ChartSeries[]
  unsupported: boolean
  // tooMany: the hub refused this chart's series as too many to send.
  tooMany: boolean
}

export type SeriesNamer = (metric: string, label: string) => string

export function buildHistoryCharts(
  resp: MetricsResponse | null, unsupported: readonly string[], name: SeriesNamer, tooMany: readonly string[] = [],
): HistoryChart[] {
  const all: MetricSeries[] = resp?.series ?? []
  const find = (metric: string, label: string) => all.find((s) => s.metric === metric && s.label === label)
  const toSeries = (s: MetricSeries): ChartSeries => ({ name: name(s.metric, s.label), points: s.points.map((p) => [p.ts, p.avg]) })
  const pick = (...pairs: Array<[string, string]>): ChartSeries[] =>
    pairs.flatMap(([m, l]) => {
      const s = find(m, l)
      return s ? [toSeries(s)] : []
    })
  const labels = (...metrics: string[]): string[] =>
    [...new Set(all.filter((s) => metrics.includes(s.metric) && s.label !== '').map((s) => s.label))].sort(collator.compare)
  const no = (metric: string) => unsupported.includes(metric)
  const many = (metric: string) => tooMany.includes(metric)

  const charts: HistoryChart[] = [
    { id: 'cpu', title: { key: 'device.chart.cpu' }, unit: 'percent', yMax: 100, series: pick(['cpu.usage', '']), unsupported: no('cpu.usage'), tooMany: many('cpu.usage') },
    { id: 'mem', title: { key: 'device.chart.memory' }, unit: 'percent', yMax: 100, series: pick(['mem.usage', '']), unsupported: no('mem.usage'), tooMany: many('mem.usage') },
    {
      id: 'load', title: { key: 'device.chart.load' }, unit: 'number',
      series: pick(['load.1', ''], ['load.5', ''], ['load.15', '']), unsupported: no('load.1'), tooMany: many('load.1'),
    },
    {
      id: 'net', title: { key: 'device.chart.network' }, unit: 'bps',
      series: pick(['net.rx_bps', ''], ['net.tx_bps', '']), unsupported: no('net.rx_bps'), tooMany: many('net.rx_bps'),
    },
    {
      id: 'cores', title: { key: 'device.chart.cores' }, unit: 'percent', yMax: 100,
      series: labels('cpu.core.usage').flatMap((l) => pick(['cpu.core.usage', l])), unsupported: no('cpu.core.usage'), tooMany: many('cpu.core.usage'),
    },
    {
      id: 'disk', title: { key: 'device.chart.diskUsage' }, unit: 'percent', yMax: 100,
      series: labels('disk.usage').flatMap((l) => pick(['disk.usage', l])), unsupported: no('disk.usage'), tooMany: many('disk.usage'),
    },
  ]
  for (const nic of labels('net.rx_bps', 'net.tx_bps')) {
    charts.push({
      id: `nic:${nic}`, title: { key: 'device.chart.nic', params: { name: nic } }, unit: 'bps',
      series: pick(['net.rx_bps', nic], ['net.tx_bps', nic]), unsupported: false, tooMany: false,
    })
  }
  for (const disk of labels('diskio.read_bps', 'diskio.write_bps')) {
    charts.push({
      id: `io:${disk}`, title: { key: 'device.chart.diskIo', params: { name: disk } }, unit: 'bps',
      series: pick(['diskio.read_bps', disk], ['diskio.write_bps', disk]), unsupported: false, tooMany: false,
    })
  }
  // Without their series the per-disk charts cannot be listed; one stands in.
  if (many('diskio.read_bps')) charts.push({ id: 'io', title: { key: 'device.chart.diskIoAll' }, unit: 'bps', series: [], unsupported: false, tooMany: true })
  const busy = labels('diskio.busy')
  if (busy.length > 0 || no('diskio.busy') || many('diskio.busy')) {
    charts.push({
      id: 'busy', title: { key: 'device.chart.diskBusy' }, unit: 'percent', yMax: 100,
      series: busy.flatMap((l) => pick(['diskio.busy', l])), unsupported: no('diskio.busy'), tooMany: many('diskio.busy'),
    })
  }
  return charts
}
