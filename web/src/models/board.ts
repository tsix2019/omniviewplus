import { withQuery } from '@/api/query'
import type { MetricsResponse } from '@/api/types'
import type { ChartSeries } from '@/charts/options'
import type { ValueUnit } from '@/utils/format'
import { RANGES, rangeWindow, type RangeKey } from './metrics'

export interface BoardMetric {
  metric: string
  key: string
  unit: ValueUnit
  // total: compare the unlabelled total (label=""); otherwise every label.
  total: boolean
  yMax?: number
}

export const BOARD_METRICS: readonly BoardMetric[] = [
  { metric: 'cpu.usage', key: 'cpu', unit: 'percent', total: true, yMax: 100 },
  { metric: 'mem.usage', key: 'mem', unit: 'percent', total: true, yMax: 100 },
  { metric: 'disk.usage', key: 'disk', unit: 'percent', total: false, yMax: 100 },
  { metric: 'load.1', key: 'load', unit: 'number', total: true },
  { metric: 'net.rx_bps', key: 'rx', unit: 'bps', total: true },
  { metric: 'net.tx_bps', key: 'tx', unit: 'bps', total: true },
  { metric: 'diskio.read_bps', key: 'read', unit: 'bps', total: false },
  { metric: 'diskio.write_bps', key: 'write', unit: 'bps', total: false },
  { metric: 'diskio.busy', key: 'busy', unit: 'percent', total: false, yMax: 100 },
]

export function boardMetric(name: string): BoardMetric {
  return BOARD_METRICS.find((m) => m.metric === name) ?? BOARD_METRICS[0]!
}

export function boardPath(m: BoardMetric, devices: number[], range: RangeKey, now: number): string {
  const { from, to } = rangeWindow(range, now)
  return withQuery('/api/v1/metrics', {
    metric: m.metric,
    label: m.total ? '' : undefined,
    device: devices.length > 0 ? devices : undefined,
    from,
    to,
  })
}

const collator = new Intl.Collator(undefined, { numeric: true })

function seriesName(deviceName: string, label: string): string {
  return label === '' ? deviceName : `${deviceName} · ${label}`
}

export function boardSeries(resp: MetricsResponse, name: (id: number) => string): ChartSeries[] {
  return resp.series
    .map((s) => ({ name: seriesName(name(s.device_id), s.label), points: s.points.map((p) => [p.ts, p.avg] as [number, number]) }))
    .sort((a, b) => collator.compare(a.name, b.name))
}

export interface RankRow {
  key: string
  device_id: number
  name: string
  label: string
  latest: number | null
  avg: number | null
  max: number | null
}

export function rankRows(resp: MetricsResponse, name: (id: number) => string): RankRow[] {
  return resp.series
    .map((s) => {
      const n = s.points.length
      return {
        key: `${s.device_id}:${s.label}`,
        device_id: s.device_id,
        name: name(s.device_id),
        label: s.label,
        latest: n > 0 ? s.points[n - 1]!.avg : null,
        avg: n > 0 ? s.points.reduce((a, p) => a + p.avg, 0) / n : null,
        max: n > 0 ? Math.max(...s.points.map((p) => p.max)) : null,
      }
    })
    .sort((a, b) => {
      if (a.latest === null) return b.latest === null ? 0 : 1
      if (b.latest === null) return -1
      return b.latest - a.latest
    })
}

export interface BoardQuery {
  metric: string
  range: RangeKey
  devices: number[]
}

function first(v: unknown): string {
  if (Array.isArray(v)) return typeof v[0] === 'string' ? v[0] : ''
  return typeof v === 'string' ? v : ''
}

export function parseBoardQuery(q: Record<string, unknown>): BoardQuery {
  const range = first(q.range)
  return {
    metric: boardMetric(first(q.metric)).metric,
    range: (RANGES as readonly string[]).includes(range) ? (range as RangeKey) : '1h',
    devices: first(q.devices)
      .split(',')
      .map((s) => Number(s))
      .filter((n) => Number.isInteger(n) && n > 0),
  }
}

export function boardQueryToRoute(b: BoardQuery): Record<string, string> {
  const out: Record<string, string> = { metric: b.metric, range: b.range }
  if (b.devices.length > 0) out.devices = b.devices.join(',')
  return out
}
