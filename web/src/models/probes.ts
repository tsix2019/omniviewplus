import type { ProbeHistory } from '@/api/types'
import type { ChartSeries } from '@/charts/options'

export function probeSeries(h: ProbeHistory, names: { latency: string; success: string }): { latency: ChartSeries[]; success: ChartSeries[] } {
  return {
    latency: [{ name: names.latency, points: h.points.map((p) => [p.ts, p.total > 0 ? p.latency_ms : null]) }],
    success: [{ name: names.success, points: h.points.map((p) => [p.ts, p.total > 0 ? (100 * p.ok_count) / p.total : null]) }],
  }
}

export function availability(h: ProbeHistory): number | null {
  let ok = 0
  let total = 0
  for (const p of h.points) {
    ok += p.ok_count
    total += p.total
  }
  return total > 0 ? (100 * ok) / total : null
}
