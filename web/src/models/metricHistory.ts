import type { LatestValue } from '@/models/capabilities'
import type { LineSeries } from '@/models/chartOptions'
import { withQuery } from '@/api/query'
import { rangeWindow, type RangeKey } from '@/models/metrics'
import { apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'

export type MetricsResponse = Schemas['MetricsResponse']

// fetchDeviceHistory loads the history of one metric of a device. Without a
// label every label of the metric is returned as its own series.
export function fetchDeviceHistory(
  deviceId: number,
  metric: string,
  range: RangeKey,
  label?: string,
  now: number = Date.now(),
): Promise<MetricsResponse> {
  const { from, to } = rangeWindow(range, now)
  return apiFetch<MetricsResponse>('GET', withQuery(`/api/v1/devices/${deviceId}/metrics`, { metric, label, from, to }))
}

export function toLineSeries(
  res: MetricsResponse,
  stat: 'avg' | 'max',
  nameOf: (s: Schemas['MetricSeries']) => string,
): LineSeries[] {
  return res.series.map((s) => ({ name: nameOf(s), points: s.points.map((p) => [p.ts, p[stat]] as [number, number]) }))
}

export function valuesByLabel(latest: LatestValue[], metric: string): Array<{ label: string; value: number }> {
  return latest
    .filter((v) => v.metric === metric)
    .map((v) => ({ label: v.label, value: v.value }))
    .sort((a, b) => a.label.localeCompare(b.label))
}

export function valueOf(latest: LatestValue[], metric: string, label: string): number | undefined {
  return latest.find((v) => v.metric === metric && v.label === label)?.value
}

export function labelsOf(latest: LatestValue[], prefix: string): string[] {
  return [...new Set(latest.filter((v) => v.metric.startsWith(prefix)).map((v) => v.label))].sort((a, b) => a.localeCompare(b))
}
